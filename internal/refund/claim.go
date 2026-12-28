package refund

import (
	"fmt"
	"regexp"
	"strings"
)

// Heads splits an amount by tax head. Cess is not handled by this tool.
type Heads struct {
	IGST Paise `json:"igst"`
	CGST Paise `json:"cgst"`
	SGST Paise `json:"sgst"` // State or Union territory tax
}

// Total is IGST + CGST + SGST.
func (h Heads) Total() Paise { return h.IGST + h.CGST + h.SGST }

// Plus adds two splits.
func (h Heads) Plus(o Heads) Heads { return Heads{h.IGST + o.IGST, h.CGST + o.CGST, h.SGST + o.SGST} }

// Minus subtracts a split.
func (h Heads) Minus(o Heads) Heads { return Heads{h.IGST - o.IGST, h.CGST - o.CGST, h.SGST - o.SGST} }

// Neg flips the sign, for credit notes.
func (h Heads) Neg() Heads { return Heads{-h.IGST, -h.CGST, -h.SGST} }

// Category of an inward supply, as Statement 1A asks.
type Category string

const (
	Inputs        Category = "inputs"
	InputServices Category = "input-services"
	CapitalGoods  Category = "capital-goods"
)

// DocType of an inward or outward document.
type DocType string

const (
	Invoice     DocType = "invoice"
	DebitNote   DocType = "debit-note"
	CreditNote  DocType = "credit-note"
	BillOfEntry DocType = "bill-of-entry" // imports: inward only
)

// sign is -1 for a credit note, which reduces value, tax and credit.
func (d DocType) sign() int64 {
	if d == CreditNote {
		return -1
	}
	return 1
}

// Inward is one document of an inward supply on which credit was availed.
// Amounts are entered as the document shows them; a credit note is entered
// as positive figures and counted as a reduction.
type Inward struct {
	Category         Category `json:"category"`
	SupplierGSTIN    string   `json:"supplierGstin"`
	SupplierName     string   `json:"supplierName"`
	DocType          DocType  `json:"docType"`
	DocNo            string   `json:"docNo"`
	DocDate          string   `json:"docDate"`
	PortCode         string   `json:"portCode"`
	HSN              string   `json:"hsn"`
	Rate             Rate     `json:"rate"`
	RateNotification string   `json:"rateNotification"`
	Taxable          Paise    `json:"taxable"`
	Tax              Heads    `json:"tax"`
	Blocked          bool     `json:"blocked"` // credit not available under section 17(5)
	// AvailedPeriod is the GSTR-3B return period in which the credit was taken.
	AvailedPeriod string `json:"availedPeriod"`
	// AvailedOn is the day that GSTR-3B was filed: the day the credit was availed.
	// The tool needs it for input services and capital goods.
	AvailedOn    string `json:"availedOn"`
	GSTR2BPeriod string `json:"gstr2bPeriod"`
	// Reversal is, for capital goods only, the credit reversed under the Act or
	// Rules that is attributable to the months in the relevant period.
	Reversal Heads `json:"reversal"`
}

// Outward is one document of an inverted-rated outward supply: a supply taxed
// below the rate on the inputs. Other supplies belong only in the adjusted
// total turnover.
type Outward struct {
	DocType          DocType `json:"docType"`
	DocNo            string  `json:"docNo"`
	DocDate          string  `json:"docDate"`
	HSN              string  `json:"hsn"`
	Taxable          Paise   `json:"taxable"`
	Rate             Rate    `json:"rate"`
	RateNotification string  `json:"rateNotification"`
	InterState       bool    `json:"interState"`
}

// Tax is the tax payable on the line, value x rate rounded half up to the
// paisa: IGST for an inter-State supply, else half each to CGST and SGST.
func (o Outward) Tax() Heads {
	if o.InterState {
		return Heads{IGST: TaxOn(o.Taxable, o.Rate)}
	}
	half := halfTaxOn(o.Taxable, o.Rate)
	return Heads{CGST: half, SGST: half}
}

// Signed is the line's value and tax with a credit note counted negative.
func (o Outward) Signed() (Paise, Heads) {
	t := o.Tax()
	if o.DocType == CreditNote {
		return -o.Taxable, t.Neg()
	}
	return o.Taxable, t
}

// FormulaBasis is the operator's reading of which rule 89(5) applies to a
// claim for months before 1 November 2026 filed on or after that day. No
// circular settles it for the 2026 change; Circular 181/13/2022 applied the
// 2022 change by filing date.
type FormulaBasis string

const (
	BasisUnset      FormulaBasis = ""
	BasisFilingDate FormulaBasis = "filing-date" // the new formula, as Circular 181/13/2022 did in 2022
	BasisPeriod     FormulaBasis = "period"      // the formula in force during the months claimed
)

// Confirmations are the facts the tool cannot see in the figures. The pack
// stays a DRAFT until each is ticked.
type Confirmations struct {
	// NotExcluded: the outward goods or services are not notified as excluded from inverted-duty refund
	// under section 54(3), and are not nil-rated or fully exempt.
	NotExcluded bool `json:"notExcluded"`
	// NotSameGoods: the accumulation is not from the same goods bought at one rate and sold at a lower
	// rate after a rate change (Circular 135/05/2020 para 3.2, as substituted by Circular 173/05/2022).
	NotSameGoods bool `json:"notSameGoods"`
	// ReturnsFiled: every GSTR-1 and GSTR-3B due by the filing date has been filed (Circular 125/44/2019 para 6).
	ReturnsFiled bool `json:"returnsFiled"`
}

// Claim is one refund application being prepared. It is a working draft and
// can be changed freely until it is recorded as filed; from then on the
// figures filed are kept in the filing entry of the claim record.
type Claim struct {
	ID         string       `json:"id"`
	Label      string       `json:"label"`
	PeriodFrom string       `json:"periodFrom"`
	PeriodTo   string       `json:"periodTo"`
	FilingDate string       `json:"filingDate"` // planned or actual date of filing RFD-01
	Basis      FormulaBasis `json:"basis"`
	// Adjusted total turnover, as Statement 1 columns 3a, 3b and 3c: excluding exempt supplies.
	ATTNonZero      Paise         `json:"attNonZero"`
	ATTZeroGoods    Paise         `json:"attZeroGoods"`
	ATTZeroServices Paise         `json:"attZeroServices"`
	LedgerEnd       Heads         `json:"ledgerEnd"`      // electronic credit ledger at the end of the period, after its GSTR-3B
	LedgerAtFiling  Heads         `json:"ledgerAtFiling"` // electronic credit ledger on the day of filing
	ReturnDueDate   string        `json:"returnDueDate"`  // GSTR-3B due date of the earliest month: the relevant date
	Confirm         Confirmations `json:"confirm"`
	Inward          []Inward      `json:"inward"`
	Outward         []Outward     `json:"outward"`
}

// ATT is the adjusted total turnover: 3a + 3b + 3c.
func (c Claim) ATT() Paise { return c.ATTNonZero + c.ATTZeroGoods + c.ATTZeroServices }

// ---------- typed input, parsed once at the boundary ----------

// InwardInput is an inward line as typed in the form or a CSV row.
type InwardInput struct {
	Category, SupplierGSTIN, SupplierName, DocType, DocNo, DocDate, PortCode string
	HSN, Rate, RateNotification, Taxable, IGST, CGST, SGST                   string
	Blocked                                                                  string
	AvailedPeriod, AvailedOn, GSTR2BPeriod                                   string
	RevIGST, RevCGST, RevSGST                                                string
}

// OutwardInput is an outward line as typed.
type OutwardInput struct {
	DocType, DocNo, DocDate, HSN, Taxable, Rate, RateNotification, InterState string
}

var gstinShape = regexp.MustCompile(`^\d{2}[A-Z]{5}\d{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)

// GSTINCheckDigit is the 15th character the GSTIN check-digit scheme expects
// for the first 14; "" when the shape is wrong.
func GSTINCheckDigit(g string) string {
	const set = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if len(g) < 14 {
		return ""
	}
	sum := 0
	for i := 0; i < 14; i++ {
		v := strings.IndexByte(set, g[i])
		if v < 0 {
			return ""
		}
		p := v * (1 + i%2)
		sum += p/36 + p%36
	}
	return string(set[(36-sum%36)%36])
}

// NormGSTIN uppercases and strips spaces.
func NormGSTIN(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), "")) }

// NormDocNo is the comparison key for a document number: case, spaces and
// punctuation removed, so "INV/001" and "inv-001" are the same document.
func NormDocNo(s string) string {
	var b strings.Builder
	for _, c := range strings.ToUpper(s) {
		if (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func yes(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "n", "no", "false", "0":
		return false, nil
	case "y", "yes", "true", "1":
		return true, nil
	}
	return false, fmt.Errorf("%q is not yes or no", s)
}

func docType(s string, inward bool) (DocType, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "invoice", "inv":
		return Invoice, nil
	case "debit-note", "debit note", "dn":
		return DebitNote, nil
	case "credit-note", "credit note", "cn":
		return CreditNote, nil
	case "bill-of-entry", "bill of entry", "boe", "be":
		if inward {
			return BillOfEntry, nil
		}
	}
	return "", fmt.Errorf("%q is not a document type: use invoice, debit-note or credit-note%s", s, map[bool]string{true: " or bill-of-entry", false: ""}[inward])
}

func amount(label, s string) (Paise, error) {
	p, err := ParsePaise(s)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", label, err)
	}
	return p, nil
}

// Parse validates an inward line on its own. Checks that need the claim
// (period, duplicates) happen in Compute.
func (in InwardInput) Parse() (Inward, error) {
	var out Inward
	var err error
	switch strings.ToLower(strings.TrimSpace(in.Category)) {
	case "inputs", "input", "goods":
		out.Category = Inputs
	case "input-services", "input services", "services", "service":
		out.Category = InputServices
	case "capital-goods", "capital goods":
		out.Category = CapitalGoods
	default:
		return out, fmt.Errorf("category %q: use inputs, input-services or capital-goods", in.Category)
	}
	if out.DocType, err = docType(in.DocType, true); err != nil {
		return out, err
	}
	out.DocNo = strings.TrimSpace(in.DocNo)
	if out.DocNo == "" {
		return out, fmt.Errorf("a document number is needed")
	}
	d, err := ParseDate(in.DocDate)
	if err != nil {
		return out, fmt.Errorf("document date: %w", err)
	}
	out.DocDate = Day(d)
	out.SupplierGSTIN = NormGSTIN(in.SupplierGSTIN)
	if out.DocType != BillOfEntry {
		if !gstinShape.MatchString(out.SupplierGSTIN) {
			return out, fmt.Errorf("supplier GSTIN %q is not 15 characters in the GSTIN pattern", in.SupplierGSTIN)
		}
	}
	out.SupplierName = strings.TrimSpace(in.SupplierName)
	out.PortCode = strings.ToUpper(strings.TrimSpace(in.PortCode))
	out.HSN = strings.TrimSpace(in.HSN)
	if out.Rate, err = ParseRate(in.Rate); err != nil {
		return out, err
	}
	out.RateNotification = strings.TrimSpace(in.RateNotification)
	if err := CheckRate(out.Rate, d, out.RateNotification); err != nil {
		return out, err
	}
	if out.Taxable, err = amount("taxable value", in.Taxable); err != nil {
		return out, err
	}
	if out.Tax.IGST, err = amount("IGST", in.IGST); err != nil {
		return out, err
	}
	if out.Tax.CGST, err = amount("CGST", in.CGST); err != nil {
		return out, err
	}
	if out.Tax.SGST, err = amount("SGST/UTGST", in.SGST); err != nil {
		return out, err
	}
	if out.Tax.Total() == 0 {
		return out, fmt.Errorf("document %s carries no tax: there is no credit on it to claim", out.DocNo)
	}
	if out.Blocked, err = yes(in.Blocked); err != nil {
		return out, fmt.Errorf("blocked under 17(5): %w", err)
	}
	m, err := ParseMonth(in.AvailedPeriod)
	if err != nil {
		return out, fmt.Errorf("return period in which the credit was taken: %w", err)
	}
	out.AvailedPeriod = m.String()
	on, err := optDate(in.AvailedOn)
	if err != nil {
		return out, fmt.Errorf("credit availed on: %w", err)
	}
	if !on.IsZero() && on.Before(m.First()) {
		return out, fmt.Errorf("credit availed on %s, before its return period %s began", Day(on), m)
	}
	out.AvailedOn = Day(on)
	if out.Category != Inputs && on.IsZero() {
		return out, fmt.Errorf("for %s, the day the credit was availed (the day that GSTR-3B was filed) is needed: the formula depends on it", out.Category)
	}
	b, err := optMonth(in.GSTR2BPeriod)
	if err != nil {
		return out, fmt.Errorf("GSTR-2B period: %w", err)
	}
	if b >= 0 {
		out.GSTR2BPeriod = b.String()
	}
	if out.Category == CapitalGoods {
		if out.Reversal.IGST, err = amount("IGST reversed", in.RevIGST); err != nil {
			return out, err
		}
		if out.Reversal.CGST, err = amount("CGST reversed", in.RevCGST); err != nil {
			return out, err
		}
		if out.Reversal.SGST, err = amount("SGST reversed", in.RevSGST); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Parse validates an outward line on its own.
func (in OutwardInput) Parse() (Outward, error) {
	var out Outward
	var err error
	if out.DocType, err = docType(in.DocType, false); err != nil {
		return out, err
	}
	out.DocNo = strings.TrimSpace(in.DocNo)
	if out.DocNo == "" {
		return out, fmt.Errorf("a document number is needed")
	}
	d, err := ParseDate(in.DocDate)
	if err != nil {
		return out, fmt.Errorf("document date: %w", err)
	}
	out.DocDate = Day(d)
	out.HSN = strings.TrimSpace(in.HSN)
	if out.Taxable, err = amount("taxable value", in.Taxable); err != nil {
		return out, err
	}
	if out.Taxable == 0 {
		return out, fmt.Errorf("document %s has no taxable value", out.DocNo)
	}
	if out.Rate, err = ParseRate(in.Rate); err != nil {
		return out, err
	}
	if out.Rate == 0 {
		return out, fmt.Errorf("document %s is at nil rate: nil-rated and fully exempt supplies are not inverted-rated supplies (section 54(3)); leave them out", out.DocNo)
	}
	if hasRate(concessional, out.Rate) {
		return out, fmt.Errorf("%s is the concessional rate for supplies to merchant exporters: that claim is category (f) of RFD-01 with Statement 1B, which this tool does not build", out.Rate)
	}
	out.RateNotification = strings.TrimSpace(in.RateNotification)
	if err := CheckRate(out.Rate, d, out.RateNotification); err != nil {
		return out, err
	}
	if out.InterState, err = yes(in.InterState); err != nil {
		return out, fmt.Errorf("inter-State: %w", err)
	}
	return out, nil
}
