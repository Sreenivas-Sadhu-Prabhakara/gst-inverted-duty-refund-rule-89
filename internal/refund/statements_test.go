package refund

import (
	"strings"
	"testing"
)

func TestStatement1(t *testing.T) {
	c := footwear(t)
	r := Compute(c, confirmed)
	rows := Statement1(c, r.Chosen())
	total := rows[len(rows)-1]
	if !total.IsTotalLine || total.Turnover != 17_50_000_00 || total.MaxRefund != 54_250_00 || total.NetITC != 1_62_000_00 || total.ITCInSvc != 1_62_000_00 {
		t.Fatalf("total row %+v", total)
	}
	for _, row := range rows[:4] {
		if row.MaxRefund != 0 {
			t.Fatalf("column 5 is filled on the TOTAL row only, got %+v", row)
		}
	}
	if rows[0].NetITC+rows[1].NetITC+rows[2].NetITC != total.NetITC || rows[0].TaxPayable+rows[1].TaxPayable+rows[2].TaxPayable != total.TaxPayable {
		t.Fatal("head rows must add to the TOTAL row")
	}
	out := string(Statement1CSV(c, r.Chosen(), false))
	if !strings.Contains(out, "working layout") && !strings.Contains(out, "Working layout") {
		t.Error("the CSV must carry the layout note")
	}
	if strings.Contains(out, "DRAFT") {
		t.Error("not a draft")
	}
	if !strings.HasPrefix(strings.TrimPrefix(string(Statement1CSV(c, r.Chosen(), true)), `"`), "DRAFT") {
		t.Error("a draft must be stamped")
	}
}

func TestStatement1A(t *testing.T) {
	c := footwear(t)
	r := Compute(c, confirmed)
	in := Statement1AInward(c, r)
	if len(in) != 4 || in[3][16] != "Y" || in[3][17] != "N" || in[0][18] != "108000.00" || in[2][4] != "Input services" {
		t.Fatalf("inward rows %v", in)
	}
	out := Statement1AOutward(c)
	if out[0][9] != "25000.00" || out[1][8] != "40000.00" || out[2][2] != "Credit note" {
		t.Fatalf("outward rows %v", out)
	}
	csv := string(Statement1ACSV(c, r))
	if !strings.Contains(csv, "Details of documents of outward supplies issued") {
		t.Error("both halves expected")
	}
}

// Hazard: a bad CSV row read as something else, or half a file imported.
func TestImport(t *testing.T) {
	good := "category,supplier_gstin,doc_no,doc_date,rate,taxable_value,igst,availed_period\n" +
		"inputs,27AAPFU0939F1ZV,A-1,05-11-2026,18,\"1,00,000\",\"18,000\",112026\n" +
		"inputs,27AAPFU0939F1ZV,A-2,2026-11-06,18,\"100,000\",18000,2026-11\n"
	lines, err := ImportInward([]byte("\xef\xbb\xbf" + good))
	if err != nil || len(lines) != 2 || lines[0].Taxable != 1_00_000_00 || lines[1].Taxable != 1_00_000_00 || lines[0].DocDate != "2026-11-05" {
		t.Fatalf("%v %+v", err, lines)
	}
	bad := good + "inputs,27AAPFU0939F1ZV,A-3,2026-11-07,18,\"1,00,00\",18000,2026-11\n"
	if _, err := ImportInward([]byte(bad)); err == nil || !strings.Contains(err.Error(), "row 4") || !strings.Contains(err.Error(), "nothing was imported") {
		t.Fatalf("a malformed amount must name its row and import nothing: %v", err)
	}
	if _, err := ImportInward([]byte("category,doc_no,doc_date,rate,taxable_value,igst,availed_period,igts\n")); err == nil || !strings.Contains(err.Error(), "igts") {
		t.Error("an unknown column must be refused")
	}
	if _, err := ImportInward([]byte("")); err == nil {
		t.Error("an empty file must be refused")
	}
	if _, err := ImportInward([]byte("category,doc_no,doc_date,rate,taxable_value,availed_period\n")); err == nil {
		t.Error("a header with no rows must be refused")
	}
	if _, err := ImportInward([]byte("category,doc_no,doc_date,rate,taxable_value,availed_period\ninputs,A,2026-11-01\n")); err == nil {
		t.Error("a cut-off row must be refused")
	}
	o, err := ImportOutward([]byte("doc_no,doc_date,hsn,taxable_value,rate,inter_state\nF-1,2026-11-10,6402,\"10,00,000\",5,no\n"))
	if err != nil || len(o) != 1 || o[0].Tax().CGST != 25_000_00 {
		t.Fatalf("%v %+v", err, o)
	}
	if _, err := ImportOutward([]byte("doc_no,doc_date,taxable_value,rate\nF-1,2026-11-10,1000,12\n")); err == nil {
		t.Error("12% after September 2025 without a notification must be refused on import too")
	}
}

// Review (MSME-672): the pack must say which rule 89(5) it was worked under,
// and for which claim and period; the docs say the choice is printed.
func TestStatement1NamesFormulaAndPeriod(t *testing.T) {
	c := footwear(t)
	out := string(Statement1CSV(c, Compute(c, confirmed).Chosen(), false))
	if !strings.Contains(out, "Rule 89(5) from 1 November 2026") || !strings.Contains(out, "2026-11 to 2026-12") || !strings.Contains(out, "2027-01-25") {
		t.Fatalf("CSV does not name the formula, period and filing date:\n%s", out)
	}
	c.PeriodFrom, c.PeriodTo, c.FilingDate, c.Basis = "2026-09", "2026-09", "2026-12-10", BasisPeriod
	if !strings.Contains(string(Statement1CSV(c, &Working{Title: "Rule 89(5) from 5 July 2022 to 31 October 2026"}, false)), "reading chosen: by period, the formula in force during the months claimed") {
		t.Fatal("an unsettled claim's CSV must say which reading was chosen")
	}
}
