package refund

import (
	"fmt"
	"math/big"
	"time"
)

// Issue is something the operator must know about the claim. An "error"
// blocks the pack; a "warn" must be read; a "note" explains.
type Issue struct {
	Level  string `json:"level"`
	Where  string `json:"where,omitempty"`
	Text   string `json:"text"`
	Source string `json:"source,omitempty"`
}

// LineCheck says what happened to one inward line under each formula.
type LineCheck struct {
	Index    int    `json:"index"`
	DocNo    string `json:"docNo"`
	Category string `json:"category"`
	Old      Heads  `json:"old"`    // counted in Net ITC under the 2022 formula
	New      Heads  `json:"new"`    // counted in Net ITC under the 2026 formula
	InITC    Heads  `json:"inItc"`  // counted in "ITC availed on inputs and input services"
	OldWhy   string `json:"oldWhy"` // why it is left out, or how it counts
	NewWhy   string `json:"newWhy"`
	CGMonths int    `json:"cgMonths,omitempty"`
}

// Working is the formula worked through for one version of rule 89(5).
type Working struct {
	Formula    string   `json:"formula"` // "2022" or "2026"
	Title      string   `json:"title"`
	Text       string   `json:"text"`
	Source     string   `json:"source"`
	Turnover   Paise    `json:"turnover"`
	TaxPayable Heads    `json:"taxPayable"`
	ATT        Paise    `json:"att"`
	NetITC     Heads    `json:"netItc"`
	ITCInSvc   Heads    `json:"itcInputsServices"`
	Share      Paise    `json:"share"`     // turnover x Net ITC / ATT, rounded down
	Deduction  Paise    `json:"deduction"` // what is taken off, rounded down
	Max        Paise    `json:"max"`       // maximum refund, rounded down; may be negative
	Steps      []string `json:"steps"`
}

// Result is everything the interface and the pack show for a claim.
type Result struct {
	Errors       []Issue     `json:"errors"`
	Warnings     []Issue     `json:"warnings"`
	Lines        []LineCheck `json:"lines"`
	Old          *Working    `json:"old"`
	New          *Working    `json:"new"`
	Unsettled    bool        `json:"unsettled"`
	Applies      string      `json:"applies"` // "2022", "2026" or "" until the operator chooses
	MaxRefund    Paise       `json:"maxRefund"`
	Claimable    Paise       `json:"claimable"`
	LimitedBy    string      `json:"limitedBy"`
	Debit        Heads       `json:"debit"`
	Draft        bool        `json:"draft"`
	DraftReasons []string    `json:"draftReasons"`
	TimeLimit    string      `json:"timeLimit"`
	Form         string      `json:"form"`
}

// Chosen is the working of the formula that applies, or nil.
func (r Result) Chosen() *Working {
	switch r.Applies {
	case "2022":
		return r.Old
	case "2026":
		return r.New
	}
	return nil
}

type checker struct{ r *Result }

func (k checker) err(where, f string, a ...any) {
	k.r.Errors = append(k.r.Errors, Issue{Level: "error", Where: where, Text: fmt.Sprintf(f, a...)})
}
func (k checker) warn(where, src, f string, a ...any) {
	k.r.Warnings = append(k.r.Warnings, Issue{Level: "warn", Where: where, Text: fmt.Sprintf(f, a...), Source: src})
}
func (k checker) note(where, src, f string, a ...any) {
	k.r.Warnings = append(k.r.Warnings, Issue{Level: "note", Where: where, Text: fmt.Sprintf(f, a...), Source: src})
}

var oldFormulaFrom = day(2022, time.July, 5)

// Compute works a claim through rule 89(5). It never stops at the first
// problem: it reports every one it can see, and computes what it can.
func Compute(c Claim, s Settings) Result {
	r := Result{Errors: []Issue{}, Warnings: []Issue{}, Lines: []LineCheck{}, DraftReasons: []string{}}
	k := checker{&r}

	from, err1 := ParseMonth(c.PeriodFrom)
	to, err2 := ParseMonth(c.PeriodTo)
	filed, err3 := ParseDate(c.FilingDate)
	if err1 != nil || err2 != nil || err3 != nil {
		for _, e := range []error{err1, err2, err3} {
			if e != nil {
				k.err("claim", "%v", e)
			}
		}
		k.err("claim", "the claim needs its first month, last month and filing date before anything can be worked out")
		return finish(r, c, s)
	}
	if to < from {
		k.err("claim", "the period ends (%s) before it starts (%s)", to, from)
		return finish(r, c, s)
	}
	if from.FinancialYear() != to.FinancialYear() {
		k.err("claim", "a claim cannot spread across financial years: %s is in FY %d-%02d and %s in FY %d-%02d (Circular 125/44/2019-GST, para 8)",
			from.Label(), from.FinancialYear(), (from.FinancialYear()+1)%100, to.Label(), to.FinancialYear(), (to.FinancialYear()+1)%100)
	}
	if !filed.After(to.Last()) {
		k.err("claim", "the filing date %s is not after the period ends on %s: a refund is claimed after the returns for the period are filed", Day(filed), Day(to.Last()))
	}
	if filed.Before(oldFormulaFrom) {
		k.err("claim", "applications filed before 5 July 2022 used an earlier formula that this tool does not carry")
	}

	// Which rule 89(5) applies.
	newFrom := MonthOf(NewFormulaFrom)
	switch {
	case filed.Before(NewFormulaFrom):
		r.Applies = "2022"
	case from >= newFrom:
		r.Applies = "2026"
	default:
		r.Unsettled = true
		switch c.Basis {
		case BasisFilingDate:
			r.Applies = "2026"
		case BasisPeriod:
			if to >= newFrom {
				k.err("claim", "this claim covers months on both sides of 1 November 2026. Read by period, no single formula applies to it: file the months up to October 2026 as one claim and November 2026 onward as another")
			} else {
				r.Applies = "2022"
			}
		}
		k.warn("claim", SrcCirc181, "NOT SETTLED: this claim is for months before 1 November 2026 but is filed on or after that day. No circular found says which rule 89(5) applies. In 2022, Circular 181/13/2022-GST applied the new formula to applications filed on or after its start date; the 2026 notification says nothing. Both results are shown below. Choose the reading you and your adviser rely on.")
	}
	if from < newFrom && to >= newFrom {
		k.warn("claim", SrcNotif05, "the period straddles 1 November 2026: input-service credit availed before that day is left out of Net ITC under the 2026 formula")
	}
	if !filed.Before(NewRFD01From) {
		r.Form = "FORM GST RFD-01 as substituted from 1 December 2026 (Notification 05/2026-CT, para 58)"
	} else {
		r.Form = "the FORM GST RFD-01 in use before 1 December 2026: this pack follows the form substituted from 1 December 2026, so check every heading against the form you file"
	}

	// Outward supplies: the inverted-rated supply.
	var turnover Paise
	var taxPayable Heads
	maxInput := Rate(-1)
	for _, in := range c.Inward {
		m, err := ParseMonth(in.AvailedPeriod)
		if err == nil && in.Category == Inputs && !in.Blocked && m >= from && m <= to && in.Rate > maxInput {
			maxInput = in.Rate
		}
	}
	seenOut := map[string]int{}
	for i, o := range c.Outward {
		where := fmt.Sprintf("outward line %d (%s)", i+1, o.DocNo)
		d, err := ParseDate(o.DocDate)
		if err != nil {
			k.err(where, "%v", err)
			continue
		}
		if m := MonthOf(d); m < from || m > to {
			k.err(where, "dated %s, outside the period %s to %s", o.DocDate, from, to)
		}
		key := string(o.DocType) + "|" + NormDocNo(o.DocNo)
		if j, dup := seenOut[key]; dup {
			k.err(where, "the same document as outward line %d (numbers compared without case, spaces or punctuation)", j+1)
		}
		seenOut[key] = i
		if maxInput >= 0 && o.Rate >= maxInput {
			k.err(where, "taxed at %s, not below the highest rate on the inputs counted (%s): it is not an inverted-rated supply. Leave it out here and count it only in adjusted total turnover", o.Rate, maxInput)
		}
		for _, in := range c.Inward {
			if in.Category == Inputs && in.Rate > o.Rate && SameGoods(in.HSN, o.HSN) {
				k.warn(where, SrcCirc135and173, "HSN %s is sold at %s and the same heading (%s, invoice %s) was bought at %s. If this is the same goods taxed at different rates at different times, for example stock bought before a rate cut, that credit is not refundable (Circular 135/05/2020 para 3.2, as substituted by Circular 173/05/2022). It stays refundable where the lower output rate comes from a concessional notification at the same time.", o.HSN, o.Rate, in.HSN, in.DocNo, in.Rate)
				break
			}
		}
		v, t := o.Signed()
		turnover += v
		taxPayable = taxPayable.Plus(t)
	}
	if len(c.Outward) > 0 && maxInput < 0 {
		k.err("inward", "no inputs (goods) are counted in this period, so nothing shows the inputs are taxed above the output: an inverted duty structure is not shown")
	}
	if len(c.Outward) == 0 {
		k.err("outward", "no inverted-rated outward supplies are entered")
	} else if turnover <= 0 {
		k.err("outward", "the inverted-rated turnover comes to ₹%s after credit notes: there is nothing to work a refund on", turnover)
	}

	att := c.ATT()
	if att <= 0 {
		k.err("claim", "adjusted total turnover is needed (Statement 1 columns 3a, 3b and 3c, from GSTR-3B Table 3.1, excluding exempt supplies)")
	} else if turnover > att {
		k.err("claim", "the inverted-rated turnover ₹%s is more than the adjusted total turnover ₹%s: adjusted total turnover includes it, so one of the two is wrong", turnover, att)
	}

	// Inward supplies: what counts in Net ITC under each formula.
	var netOld, netNew, itcInSvc Heads
	seenIn := map[string]int{}
	for i, in := range c.Inward {
		lc, ok := checkInward(k, i, in, c, from, to, filed, seenIn)
		r.Lines = append(r.Lines, lc)
		if ok {
			netOld, netNew, itcInSvc = netOld.Plus(lc.Old), netNew.Plus(lc.New), itcInSvc.Plus(lc.InITC)
		}
	}
	if len(c.Inward) == 0 {
		k.err("inward", "no inward documents are entered: Net ITC would be nil")
	}

	if att > 0 && turnover > 0 && turnover <= att {
		if r.Applies == "2022" || r.Unsettled {
			r.Old = workOld(turnover, taxPayable, att, netOld, itcInSvc)
		}
		if r.Applies == "2026" || r.Unsettled {
			r.New = workNew(turnover, taxPayable, att, netNew, itcInSvc)
		}
	}

	if w := r.Chosen(); w != nil {
		if w.Max <= 0 {
			k.warn("result", "", "the tax payable on the inverted-rated supplies (₹%s) takes up the whole share of Net ITC (₹%s): this formula gives no refund for the period", w.TaxPayable.Total(), w.Share)
		}
		r.MaxRefund = w.Max
		pos := w.Max
		if pos < 0 {
			pos = 0
		}
		r.Claimable, r.LimitedBy = pos, "the rule 89(5) formula"
		if e := c.LedgerEnd.Total(); e < r.Claimable {
			r.Claimable, r.LimitedBy = e, "the electronic credit ledger balance at the end of the period"
		}
		if f := c.LedgerAtFiling.Total(); f < r.Claimable {
			r.Claimable, r.LimitedBy = f, "the electronic credit ledger balance on the filing day"
		}
		if r.Claimable < pos {
			k.warn("result", SrcCirc125, "the ledger limits the claim to ₹%s, less than the formula's ₹%s: the refund is the least of the formula amount and the two ledger balances (Circular 125/44/2019-GST, para 37)", r.Claimable, pos)
		}
		if c.LedgerEnd.Total() == 0 || c.LedgerAtFiling.Total() == 0 {
			k.warn("result", "", "a credit ledger balance is entered as nil, which makes the claimable amount nil. If you have not typed the balances yet, the nil here is not a finding")
		}
		debit, err := DebitOrder(r.Claimable, c.LedgerAtFiling)
		if err != nil {
			k.err("result", "%v", err)
		}
		r.Debit = debit
		for _, h := range []struct {
			n string
			v Paise
		}{{"IGST", debit.IGST}, {"CGST", debit.CGST}, {"SGST/UTGST", debit.SGST}} {
			if h.v > 0 && h.v < MinRefundPerHead {
				k.warn("result", SrcCirc125, "%s share of the refund is ₹%s, under ₹1,000: section 54(14) pays no refund below ₹1,000, and the limit is applied to each tax head separately (Circular 125/44/2019-GST, para 60)", h.n, h.v)
			}
		}
		if r.Applies == "2026" && netNew.Total() != netOld.Total() {
			k.warn("pack", SrcNotif05, "Declaration A of the new RFD-01 still has you declare that the claim does not include credit on input services or capital goods, while the substituted rule 89(5) counts eligible input services (and, from April 2027, capital goods). Settle with your adviser how to sign it before filing")
		}
	}

	// Time limit, section 54(1).
	if rd, err := optDate(c.ReturnDueDate); err != nil {
		k.err("claim", "GSTR-3B due date: %v", err)
	} else if rd.IsZero() {
		k.warn("claim", "", "the time limit is not checked: enter the GSTR-3B due date of the earliest month in the claim")
	} else if !rd.After(from.Last()) {
		k.err("claim", "the GSTR-3B due date %s is not after the month it is for (%s) ends", Day(rd), from)
	} else {
		limit := rd.AddDate(s.TimeLimitYears, 0, 0)
		r.TimeLimit = Day(limit)
		if filed.After(limit) {
			k.err("claim", "filed %s, after the time limit %s (%d years from the relevant date %s, section 54(1), check current rules): the earliest months may be out of time", Day(filed), Day(limit), s.TimeLimitYears, Day(rd))
		}
	}
	return finish(r, c, s)
}

func finish(r Result, c Claim, s Settings) Result {
	if len(r.Errors) > 0 {
		r.DraftReasons = append(r.DraftReasons, fmt.Sprintf("%d problem(s) to fix in the figures", len(r.Errors)))
	}
	if r.Unsettled && r.Applies == "" {
		r.DraftReasons = append(r.DraftReasons, "choose which rule 89(5) you rely on for this claim (not settled)")
	}
	if !c.Confirm.NotExcluded {
		r.DraftReasons = append(r.DraftReasons, "confirm the outward supplies are not notified as excluded from refund and are not nil-rated or exempt")
	}
	if !c.Confirm.NotSameGoods {
		r.DraftReasons = append(r.DraftReasons, "confirm the credit did not build up from the same goods taxed lower after a rate change")
	}
	if !c.Confirm.ReturnsFiled {
		r.DraftReasons = append(r.DraftReasons, "confirm every GSTR-1 and GSTR-3B due by the filing date is filed")
	}
	if !s.Confirmed {
		r.DraftReasons = append(r.DraftReasons, "confirm the time-limit and order-day figures in Rules and settings")
	}
	r.Draft = len(r.DraftReasons) > 0
	return r
}

func checkInward(k checker, i int, in Inward, c Claim, from, to Month, filed time.Time, seen map[string]int) (LineCheck, bool) {
	lc := LineCheck{Index: i, DocNo: in.DocNo, Category: string(in.Category)}
	where := fmt.Sprintf("inward line %d (%s)", i+1, in.DocNo)
	m, err := ParseMonth(in.AvailedPeriod)
	if err != nil {
		k.err(where, "%v", err)
		return lc, false
	}
	docDate, err := ParseDate(in.DocDate)
	if err != nil {
		k.err(where, "%v", err)
		return lc, false
	}
	key := NormGSTIN(in.SupplierGSTIN) + "|" + string(in.DocType) + "|" + NormDocNo(in.DocNo)
	if j, dup := seen[key]; dup {
		k.err(where, "the same document as inward line %d (same supplier, type and number, compared without case, spaces or punctuation)", j+1)
		return lc, false
	}
	seen[key] = i
	if docDate.After(m.Last()) {
		k.err(where, "dated %s but its credit is shown as taken in %s, before the document existed", in.DocDate, m)
	}
	if in.DocType != BillOfEntry {
		if want := GSTINCheckDigit(in.SupplierGSTIN); want != "" && want != in.SupplierGSTIN[14:] {
			k.warn(where, "", "supplier GSTIN %s fails its check digit (expected %s at the end): probably a typing error", in.SupplierGSTIN, want)
		}
	}
	if in.Rate > 0 {
		exp := TaxOn(in.Taxable, in.Rate)
		if d := in.Tax.Total() - exp; d > 100 || d < -100 {
			k.warn(where, "", "tax typed ₹%s, but %s of ₹%s is ₹%s: check the figures", in.Tax.Total(), in.Rate, in.Taxable, exp)
		}
	}
	if in.Tax.IGST != 0 && (in.Tax.CGST != 0 || in.Tax.SGST != 0) {
		k.warn(where, "", "carries both IGST and CGST/SGST: one document is normally one or the other")
	}
	if in.Tax.CGST != in.Tax.SGST {
		k.warn(where, "", "CGST ₹%s and SGST ₹%s differ: they are normally equal halves", in.Tax.CGST, in.Tax.SGST)
	}
	tax := in.Tax
	if in.DocType == CreditNote {
		tax = tax.Neg()
	}
	if in.Blocked {
		lc.OldWhy, lc.NewWhy = "left out: credit blocked under section 17(5)", "left out: credit blocked under section 17(5)"
		return lc, true
	}
	inPeriod := m >= from && m <= to
	if in.Category != CapitalGoods && !inPeriod {
		why := fmt.Sprintf("left out: credit taken in %s, outside the relevant period %s to %s", m, from, to)
		lc.OldWhy, lc.NewWhy = why, why
		return lc, true
	}
	on, _ := optDate(in.AvailedOn)
	switch in.Category {
	case Inputs:
		lc.Old, lc.New, lc.InITC = tax, tax, tax
		lc.OldWhy, lc.NewWhy = "counted: inputs", "counted: inputs"
	case InputServices:
		lc.InITC = tax
		lc.OldWhy = "left out of Net ITC (inputs only before 1 November 2026); counted in ITC on inputs and input services"
		switch {
		case on.IsZero():
			k.err(where, "input services need the day the credit was availed")
			lc.NewWhy = "left out: day the credit was availed is missing"
		case on.Before(EligibleServicesFrom):
			lc.NewWhy = fmt.Sprintf("left out: input-service credit availed on %s, before 1 November 2026", in.AvailedOn)
		default:
			lc.New = tax
			lc.NewWhy = "counted: eligible input service, credit availed on or after 1 November 2026"
			if m < MonthOf(EligibleServicesFrom) {
				k.warn(where, SrcNotif05, "credit for return period %s is counted as availed on %s, the day its GSTR-3B was filed. The rule says 'availed on or after 1 November 2026' and does not say how a return for an earlier month filed after that day is treated: check before relying on it", m, in.AvailedOn)
			}
		}
	case CapitalGoods:
		lc.OldWhy = "left out: capital goods were not part of Net ITC before 1 November 2026"
		months := cgMonths(m, from, to)
		lc.CGMonths = months
		switch {
		case filed.Before(CapitalGoodsFrom):
			lc.NewWhy = "left out: capital goods count only from 1 April 2027 (rule 89(4)(G))"
		case on.IsZero() || on.Before(CapitalGoodsFrom):
			lc.NewWhy = "left out: only capital goods credit availed on or after 1 April 2027 counts"
		case months == 0:
			lc.NewWhy = fmt.Sprintf("left out: the sixty months from %s do not reach into the relevant period", m)
		default:
			share := Heads{cgShare(tax.IGST, months), cgShare(tax.CGST, months), cgShare(tax.SGST, months)}.Minus(in.Reversal)
			lc.New = share
			lc.NewWhy = fmt.Sprintf("counted: 1/60 x credit x %d month(s) in the period, less reversals, each head rounded down", months)
			if m < MonthOf(CapitalGoodsFrom) {
				k.warn(where, SrcNotif05, "capital goods credit for return period %s is counted as availed on %s, the day its GSTR-3B was filed. Rule 89(4)(G) says 'availed on or after the 1st day of April, 2027' and does not say how a return for an earlier month filed after that day is treated: check before relying on it", m, in.AvailedOn)
			}
		}
	}
	return lc, true
}

// cgMonths counts the months of the relevant period that fall within the
// sixty months beginning with the month the capital goods credit was availed.
func cgMonths(availed, from, to Month) int {
	start, end := availed, availed+CapitalGoodsMonths-1
	if from > start {
		start = from
	}
	if to < end {
		end = to
	}
	if end < start {
		return 0
	}
	return int(end-start) + 1
}

func cgShare(itc Paise, months int) Paise {
	r := new(big.Rat).Mul(itc.rat(), big.NewRat(int64(months), CapitalGoodsMonths))
	return floorPaise(r)
}

func ratio(t, net, att Paise) *big.Rat {
	r := new(big.Rat).Mul(t.rat(), net.rat())
	return r.Quo(r, att.rat())
}

func workNew(t Paise, tp Heads, att Paise, net, itcInSvc Heads) *Working {
	w := &Working{Formula: "2026", Title: "Rule 89(5) from 1 November 2026", Source: SrcNotif05,
		Text:     "Maximum refund = (turnover of inverted-rated supply x Net ITC / adjusted total turnover) - tax payable on that supply. Net ITC = inputs + input services availed on or after 1 November 2026 + capital goods attributable to the period (from 1 April 2027).",
		Turnover: t, TaxPayable: tp, ATT: att, NetITC: net, ITCInSvc: itcInSvc}
	share := ratio(t, net.Total(), att)
	w.Share = floorPaise(share)
	w.Deduction = tp.Total()
	w.Max = floorPaise(new(big.Rat).Sub(share, tp.Total().rat()))
	w.Steps = []string{
		fmt.Sprintf("₹%s x ₹%s / ₹%s = ₹%s (share of Net ITC, rounded down)", t, net.Total(), att, w.Share),
		fmt.Sprintf("less tax payable on the inverted-rated supply ₹%s", w.Deduction),
		fmt.Sprintf("= ₹%s maximum refund (worked exactly, then rounded down to the paisa)", w.Max),
	}
	return w
}

func workOld(t Paise, tp Heads, att Paise, net, itcInSvc Heads) *Working {
	w := &Working{Formula: "2022", Title: "Rule 89(5) from 5 July 2022 to 31 October 2026", Source: SrcOldFormula,
		Text:     "Maximum refund = (turnover of inverted-rated supply x Net ITC / adjusted total turnover) - (tax payable on that supply x Net ITC / ITC availed on inputs and input services). Net ITC = inputs only.",
		Turnover: t, TaxPayable: tp, ATT: att, NetITC: net, ITCInSvc: itcInSvc}
	share := ratio(t, net.Total(), att)
	w.Share = floorPaise(share)
	scale := func(p Paise) *big.Rat {
		if itcInSvc.Total() == 0 {
			return new(big.Rat)
		}
		r := new(big.Rat).Mul(p.rat(), net.Total().rat())
		return r.Quo(r, itcInSvc.Total().rat())
	}
	ded := scale(tp.Total())
	w.Deduction = floorPaise(ded)
	w.Max = floorPaise(new(big.Rat).Sub(share, ded))
	w.Steps = []string{
		fmt.Sprintf("₹%s x ₹%s / ₹%s = ₹%s (share of Net ITC, rounded down)", t, net.Total(), att, w.Share),
		fmt.Sprintf("less tax payable ₹%s x Net ITC ₹%s / ITC on inputs and input services ₹%s = ₹%s", tp.Total(), net.Total(), itcInSvc.Total(), w.Deduction),
		fmt.Sprintf("= ₹%s maximum refund (worked exactly, then rounded down to the paisa)", w.Max),
	}
	return w
}

// DebitOrder splits a refund across the credit ledger as rule 89(3) orders:
// IGST first, to its balance; then CGST and SGST equally; a shortfall in one
// is taken from the other. An odd paisa goes to SGST.
func DebitOrder(amount Paise, bal Heads) (Heads, error) {
	var d Heads
	if amount <= 0 {
		return d, nil
	}
	if amount > bal.Total() {
		return d, fmt.Errorf("₹%s cannot be debited from a ledger holding ₹%s", amount, bal.Total())
	}
	d.IGST = min(amount, bal.IGST)
	rest := amount - d.IGST
	d.CGST = rest / 2
	d.SGST = rest - d.CGST
	if d.CGST > bal.CGST {
		d.SGST += d.CGST - bal.CGST
		d.CGST = bal.CGST
	}
	if d.SGST > bal.SGST {
		d.CGST += d.SGST - bal.SGST
		d.SGST = bal.SGST
	}
	return d, nil
}
