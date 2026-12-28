package refund

import (
	"bytes"
	"encoding/csv"
	"strconv"
)

// This file is the ONLY place the claim pack's layout lives.
//
// LAYOUT NOTE: the column headings below follow Statement 1 [rule 89(5)] and
// Statement 1A [rule 89(2)(h)] of FORM GST RFD-01 as substituted from
// 1 December 2026 by Notification 05/2026-Central Tax, para 58, read from the
// published Gazette text. They are this tool's working layout, not the
// portal's upload format: the portal's own fields, their order and the
// column numbering of Statement 1A were not checked. Check every column
// against the form on the portal before you file. Annexure 3 (item-wise
// details) is not produced.
const LayoutNote = "Working layout following the headings of Statement 1 and Statement 1A of FORM GST RFD-01 as substituted from 1 December 2026 (Notification 05/2026-Central Tax, para 58). It is not the portal's upload format. Check every column against the form on the portal before filing. Annexure 3 is not produced."

// Statement1Row is one tax-head row of Statement 1.
type Statement1Row struct {
	Head        string `json:"head"`       // 1A
	Turnover    Paise  `json:"turnover"`   // 1, on the TOTAL row
	TaxPayable  Paise  `json:"taxPayable"` // 2
	ATTNonZero  Paise  `json:"attNonZero"` // 3a
	ATTZeroG    Paise  `json:"attZeroG"`   // 3b
	ATTZeroS    Paise  `json:"attZeroS"`   // 3c
	NetITC      Paise  `json:"netItc"`     // 4
	ITCInSvc    Paise  `json:"itcInSvc"`   // 4A
	MaxRefund   Paise  `json:"maxRefund"`  // 5 = (1 x 4 / 3) - 2
	IsTotalLine bool   `json:"isTotal"`
}

// Statement1Headings are the column headings, numbered as in the form.
var Statement1Headings = []string{
	"1A Tax", "1 Turnover of inverted rated supply of goods and services", "2 Tax payable on such inverted rated supply of goods and services",
	"3a Adjusted total turnover: non zero-rated supply of goods and services", "3b Zero-rated supply of goods", "3c Zero-rated supply of services",
	"4 Net input tax credit", "4A ITC on inputs and input services", "5 Maximum refund amount to be claimed [(1x4/3)-2]",
}

// Statement1 builds the rows from a working. The formula is applied to the
// consolidated amounts (Circular 125/44/2019 para 37), so column 5 is filled
// on the TOTAL row only: how the portal fills it per head was not checked,
// and working the formula head by head gives misleading negatives. The split
// of the refund by head is the rule 89(3) debit, shown beside the statement.
func Statement1(c Claim, w *Working) []Statement1Row {
	if w == nil {
		return nil
	}
	row := func(h string, tp, net, in Paise) Statement1Row {
		return Statement1Row{Head: h, TaxPayable: tp, NetITC: net, ITCInSvc: in}
	}
	rows := []Statement1Row{
		row("Integrated Tax", w.TaxPayable.IGST, w.NetITC.IGST, w.ITCInSvc.IGST),
		row("Central Tax", w.TaxPayable.CGST, w.NetITC.CGST, w.ITCInSvc.CGST),
		row("State / UT Tax", w.TaxPayable.SGST, w.NetITC.SGST, w.ITCInSvc.SGST),
		row("Cess", 0, 0, 0),
	}
	rows = append(rows, Statement1Row{Head: "TOTAL", Turnover: w.Turnover, TaxPayable: w.TaxPayable.Total(),
		ATTNonZero: c.ATTNonZero, ATTZeroG: c.ATTZeroGoods, ATTZeroS: c.ATTZeroServices,
		NetITC: w.NetITC.Total(), ITCInSvc: w.ITCInSvc.Total(), MaxRefund: w.Max, IsTotalLine: true})
	return rows
}

// Statement1CSV writes Statement 1 as CSV, amounts in rupees with two decimals.
func Statement1CSV(c Claim, w *Working, draft bool) []byte {
	var b bytes.Buffer
	cw := csv.NewWriter(&b)
	_ = cw.Write([]string{stamp(draft) + LayoutNote})
	_ = cw.Write([]string{WorkedUnder(c, w)})
	_ = cw.Write(Statement1Headings)
	for _, r := range Statement1(c, w) {
		cell := func(p Paise, show bool) string {
			if !show {
				return ""
			}
			return p.Plain()
		}
		_ = cw.Write([]string{r.Head, cell(r.Turnover, r.IsTotalLine), r.TaxPayable.Plain(),
			cell(r.ATTNonZero, r.IsTotalLine), cell(r.ATTZeroG, r.IsTotalLine), cell(r.ATTZeroS, r.IsTotalLine),
			r.NetITC.Plain(), r.ITCInSvc.Plain(), cell(r.MaxRefund, r.IsTotalLine)})
	}
	cw.Flush()
	return b.Bytes()
}

// WorkedUnder names the claim, its period and filing date, and the rule 89(5)
// the figures were worked under, with the reading chosen where that is not settled.
func WorkedUnder(c Claim, w *Working) string {
	s := c.Label + ", " + c.PeriodFrom + " to " + c.PeriodTo + ", filing date " + c.FilingDate + ". Worked under: " + w.Title + "."
	from, err1 := ParseMonth(c.PeriodFrom)
	filed, err2 := ParseDate(c.FilingDate)
	if r := map[FormulaBasis]string{BasisFilingDate: "by filing date, the formula from 1 November 2026", BasisPeriod: "by period, the formula in force during the months claimed"}[c.Basis]; r != "" &&
		err1 == nil && err2 == nil && from < MonthOf(NewFormulaFrom) && !filed.Before(NewFormulaFrom) {
		s += " Which rule 89(5) applies to this claim is not settled; reading chosen: " + r + "."
	}
	return s
}

func stamp(draft bool) string {
	if draft {
		return "DRAFT - not ready to file. "
	}
	return ""
}

// Statement1AInwardHeadings follow the inward half of Statement 1A.
var Statement1AInwardHeadings = []string{
	"Sl. No", "Type of inward supply", "GSTIN of supplier / self", "Name of supplier", "Category of inward supplies",
	"Type of document", "No.", "Date", "Port code", "HSN/SAC", "Tax rate", "Taxable value",
	"Integrated tax", "Central tax", "State/UT tax", "Total tax paid",
	"Whether ITC not available under section 17(5) (Y/N)", "Eligible for ITC (Y/N/partially)", "Amount of eligible ITC", "GSTR-2B return period (mm-yyyy)",
}

// Statement1AOutwardHeadings follow the outward half of Statement 1A.
var Statement1AOutwardHeadings = []string{
	"Sl. No", "Type of outward supply", "Type of document", "No.", "Date", "HSN/SAC", "Taxable value", "Tax rate",
	"Integrated tax", "Central tax", "State/UT tax",
}

func mmyyyy(period string) string {
	m, err := ParseMonth(period)
	if err != nil {
		return ""
	}
	s := m.String()
	return s[5:] + "-" + s[:4]
}

// Statement1AInward is the inward half, one row per document. Eligible ITC is
// the amount counted in Net ITC under the formula that applies.
func Statement1AInward(c Claim, res Result) [][]string {
	var rows [][]string
	for i, in := range c.Inward {
		typ := "Domestic"
		gstin := in.SupplierGSTIN
		if in.DocType == BillOfEntry {
			typ, gstin = "Import", "Self"
		}
		cat := map[Category]string{Inputs: "Inputs", InputServices: "Input services", CapitalGoods: "Capital goods"}[in.Category]
		var counted Heads
		if i < len(res.Lines) {
			switch res.Applies {
			case "2022":
				counted = res.Lines[i].Old
			case "2026":
				counted = res.Lines[i].New
			}
		}
		total := in.Tax.Total()
		elig := "Y"
		switch {
		case counted.Total() == 0:
			elig = "N"
		case abs(counted.Total()) < total:
			elig = "Partially"
		}
		blocked := "N"
		if in.Blocked {
			blocked = "Y"
		}
		rows = append(rows, []string{strconv.Itoa(i + 1), typ, gstin, in.SupplierName, cat, docLabel(in.DocType), in.DocNo, in.DocDate, in.PortCode,
			in.HSN, in.Rate.String(), in.Taxable.Plain(), in.Tax.IGST.Plain(), in.Tax.CGST.Plain(), in.Tax.SGST.Plain(), Paise(total).Plain(),
			blocked, elig, counted.Total().Plain(), mmyyyy(in.GSTR2BPeriod)})
	}
	return rows
}

// Statement1AOutward is the outward half, one row per document.
func Statement1AOutward(c Claim) [][]string {
	var rows [][]string
	for i, o := range c.Outward {
		t := o.Tax()
		typ := "Intra-State"
		if o.InterState {
			typ = "Inter-State"
		}
		rows = append(rows, []string{strconv.Itoa(i + 1), typ, docLabel(o.DocType), o.DocNo, o.DocDate, o.HSN, o.Taxable.Plain(), o.Rate.String(),
			t.IGST.Plain(), t.CGST.Plain(), t.SGST.Plain()})
	}
	return rows
}

// Statement1ACSV writes both halves, one after the other, with a heading row each.
func Statement1ACSV(c Claim, res Result) []byte {
	var b bytes.Buffer
	cw := csv.NewWriter(&b)
	_ = cw.Write([]string{stamp(res.Draft) + LayoutNote})
	_ = cw.Write([]string{"Details of documents of inward supplies received"})
	_ = cw.Write(Statement1AInwardHeadings)
	_ = cw.WriteAll(Statement1AInward(c, res))
	_ = cw.Write([]string{"Details of documents of outward supplies issued"})
	_ = cw.Write(Statement1AOutwardHeadings)
	_ = cw.WriteAll(Statement1AOutward(c))
	cw.Flush()
	return b.Bytes()
}

func docLabel(d DocType) string {
	return map[DocType]string{Invoice: "Invoice", DebitNote: "Debit note", CreditNote: "Credit note", BillOfEntry: "Bill of entry"}[d]
}

func abs(p Paise) Paise {
	if p < 0 {
		return -p
	}
	return p
}
