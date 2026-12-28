package refund

import (
	"strings"
	"testing"
)

func mustIn(t *testing.T, in InwardInput) Inward {
	t.Helper()
	l, err := in.Parse()
	if err != nil {
		t.Fatalf("inward %s: %v", in.DocNo, err)
	}
	return l
}

func mustOut(t *testing.T, in OutwardInput) Outward {
	t.Helper()
	l, err := in.Parse()
	if err != nil {
		t.Fatalf("outward %s: %v", in.DocNo, err)
	}
	return l
}

var confirmed = Settings{TimeLimitYears: 2, FinalOrderDays: 60, Confirmed: true}

// footwear is the worked example in the README and docs, made up: footwear
// sold at 5%, made from material bought at 18%, November-December 2026.
func footwear(t *testing.T) Claim {
	c := Claim{ID: "c1", PeriodFrom: "2026-11", PeriodTo: "2026-12", FilingDate: "2027-01-25", ReturnDueDate: "2026-12-20",
		ATTNonZero: 20_00_000_00,
		LedgerEnd:  Heads{60_000_00, 20_000_00, 20_000_00}, LedgerAtFiling: Heads{30_000_00, 15_000_00, 12_000_00},
		Confirm: Confirmations{true, true, true}}
	c.Inward = []Inward{
		mustIn(t, InwardInput{Category: "inputs", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "S-101", DocDate: "2026-11-05", HSN: "3921", Rate: "18", Taxable: "6,00,000", IGST: "1,08,000", AvailedPeriod: "2026-11"}),
		mustIn(t, InwardInput{Category: "inputs", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "S-140", DocDate: "2026-12-03", HSN: "3921", Rate: "18", Taxable: "2,00,000", CGST: "18,000", SGST: "18,000", AvailedPeriod: "2026-12"}),
		mustIn(t, InwardInput{Category: "input-services", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "JW-9", DocDate: "2026-11-20", HSN: "9988", Rate: "18", Taxable: "1,00,000", CGST: "9,000", SGST: "9,000", AvailedPeriod: "2026-11", AvailedOn: "2026-12-20"}),
		mustIn(t, InwardInput{Category: "inputs", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "CAR-1", DocDate: "2026-11-07", HSN: "8703", Rate: "18", Taxable: "10,000", IGST: "1,800", Blocked: "yes", AvailedPeriod: "2026-11"}),
	}
	c.Outward = []Outward{
		mustOut(t, OutwardInput{DocNo: "F-1", DocDate: "2026-11-10", HSN: "6402", Taxable: "10,00,000", Rate: "5"}),
		mustOut(t, OutwardInput{DocNo: "F-2", DocDate: "2026-12-12", HSN: "6402", Taxable: "8,00,000", Rate: "5", InterState: "yes"}),
		mustOut(t, OutwardInput{DocType: "credit-note", DocNo: "CN-1", DocDate: "2026-12-20", HSN: "6402", Taxable: "50,000", Rate: "5"}),
	}
	return c
}

func hasIssue(list []Issue, sub string) bool {
	for _, i := range list {
		if strings.Contains(i.Text, sub) {
			return true
		}
	}
	return false
}

// The hand calculation in the README, worked line by line.
func TestFootwearNewFormula(t *testing.T) {
	r := Compute(footwear(t), confirmed)
	if len(r.Errors) > 0 {
		t.Fatalf("errors: %+v", r.Errors)
	}
	if r.Applies != "2026" || r.Unsettled {
		t.Fatalf("a November 2026 period is under the 2026 formula, got %q unsettled=%v", r.Applies, r.Unsettled)
	}
	w := r.New
	if w.Turnover != 17_50_000_00 || w.TaxPayable.Total() != 87_500_00 {
		t.Fatalf("turnover %s tax %s", w.Turnover, w.TaxPayable.Total())
	}
	// Net ITC: 1,08,000 + 36,000 inputs + 18,000 services availed 20 Dec 2026; the blocked car is out.
	if w.NetITC.Total() != 1_62_000_00 {
		t.Fatalf("Net ITC %s", w.NetITC.Total())
	}
	// 17,50,000 x 1,62,000 / 20,00,000 = 1,41,750; less 87,500 = 54,250.
	if w.Share != 1_41_750_00 || w.Max != 54_250_00 {
		t.Fatalf("share %s max %s", w.Share, w.Max)
	}
	// Least of 54,250, ledger 1,00,000 at period end, 57,000 on filing day.
	if r.Claimable != 54_250_00 || r.LimitedBy != "the rule 89(5) formula" {
		t.Fatalf("claimable %s limited by %s", r.Claimable, r.LimitedBy)
	}
	// IGST 30,000 first; 24,250 left split 12,125 each; SGST holds 12,000 so CGST takes 12,250.
	if r.Debit != (Heads{30_000_00, 12_250_00, 12_000_00}) {
		t.Fatalf("debit %+v", r.Debit)
	}
	if r.Draft {
		t.Fatalf("all confirmed, should not be draft: %v", r.DraftReasons)
	}
	if r.TimeLimit != "2028-12-20" {
		t.Errorf("time limit %s", r.TimeLimit)
	}
	if !hasIssue(r.Warnings, "Declaration A") {
		t.Error("counting input services under the new formula must flag the Declaration A wording")
	}
}

// Hazard: the wrong formula for the dates. The 2022 formula on the same
// figures, worked by hand: 1,26,000 - 87,500 x 1,44,000/1,62,000 = 48,222.22.
func TestOldFormulaAndUnsettled(t *testing.T) {
	c := footwear(t)
	c.PeriodFrom, c.PeriodTo, c.FilingDate, c.ReturnDueDate = "2026-08", "2026-09", "2026-10-30", "2026-09-20"
	for i := range c.Inward {
		c.Inward[i].DocDate = strings.Replace(strings.Replace(c.Inward[i].DocDate, "2026-11", "2026-08", 1), "2026-12", "2026-09", 1)
		c.Inward[i].AvailedPeriod = map[string]string{"2026-11": "2026-08", "2026-12": "2026-09"}[c.Inward[i].AvailedPeriod]
	}
	c.Inward[2].AvailedOn = "2026-09-20"
	for i := range c.Outward {
		c.Outward[i].DocDate = strings.Replace(strings.Replace(c.Outward[i].DocDate, "2026-11", "2026-08", 1), "2026-12", "2026-09", 1)
	}
	r := Compute(c, confirmed)
	if len(r.Errors) > 0 {
		t.Fatalf("errors: %+v", r.Errors)
	}
	if r.Applies != "2022" || r.New != nil {
		t.Fatalf("filed before 1 November 2026: 2022 formula only, got %q", r.Applies)
	}
	if r.Old.NetITC.Total() != 1_44_000_00 || r.Old.ITCInSvc.Total() != 1_62_000_00 || r.Old.Max != 48_222_22 {
		t.Fatalf("old: net %s itc %s max %s", r.Old.NetITC.Total(), r.Old.ITCInSvc.Total(), r.Old.Max)
	}

	// Same months filed after 1 November 2026: not settled, both shown, no amount until chosen.
	c.FilingDate = "2026-11-25"
	r = Compute(c, confirmed)
	if !r.Unsettled || r.Applies != "" || r.Old == nil || r.New == nil || r.Claimable != 0 || !r.Draft {
		t.Fatalf("unsettled case: applies=%q claimable=%s draft=%v", r.Applies, r.Claimable, r.Draft)
	}
	if !hasIssue(r.Warnings, "NOT SETTLED") {
		t.Fatal("the unsettled reading must be said loudly")
	}
	// Under the 2026 formula the September service credit (availed 20 Oct) is out.
	if r.New.NetITC.Total() != 1_44_000_00 {
		t.Fatalf("2026 formula must leave out input services availed before 1 Nov 2026, Net ITC %s", r.New.NetITC.Total())
	}
	c.Basis = BasisFilingDate
	if r = Compute(c, confirmed); r.Applies != "2026" {
		t.Fatal("by filing date means the 2026 formula")
	}
	c.Basis = BasisPeriod
	if r = Compute(c, confirmed); r.Applies != "2022" || r.Draft {
		t.Fatalf("by period means the 2022 formula; draft %v", r.DraftReasons)
	}
	// Straddling 1 November and read by period: refuse and say to split.
	c.PeriodTo = "2026-11"
	c.FilingDate = "2026-12-22"
	c.Outward = append(c.Outward, mustOut(t, OutwardInput{DocNo: "F-11", DocDate: "2026-11-03", HSN: "6402", Taxable: "1,000", Rate: "5"}))
	if r = Compute(c, confirmed); !hasIssue(r.Errors, "both sides of 1 November 2026") {
		t.Fatal("a straddling claim read by period must be refused")
	}
}

// Circular 125/44/2019 para 54 worked example: Rs 25.
func TestCircular125Example(t *testing.T) {
	c := Claim{PeriodFrom: "2023-05", PeriodTo: "2023-05", FilingDate: "2023-07-10", ATTNonZero: 3000_00,
		LedgerEnd: Heads{IGST: 5000_00}, LedgerAtFiling: Heads{IGST: 5000_00}, Confirm: Confirmations{true, true, true}}
	c.Inward = []Inward{
		mustIn(t, InwardInput{Category: "inputs", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "A", DocDate: "2023-05-02", Rate: "5", Taxable: "500", IGST: "25", AvailedPeriod: "2023-05"}),
		mustIn(t, InwardInput{Category: "inputs", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "B", DocDate: "2023-05-02", Rate: "18", Taxable: "2000", IGST: "360", AvailedPeriod: "2023-05"}),
	}
	c.Outward = []Outward{mustOut(t, OutwardInput{DocNo: "Y", DocDate: "2023-05-20", Taxable: "3000", Rate: "12", InterState: "y"})}
	r := Compute(c, confirmed)
	if r.Old == nil || r.Old.Max != 25_00 {
		t.Fatalf("Circular 125 example gives Rs 25, got %+v errors %+v", r.Old, r.Errors)
	}
	if !hasIssue(r.Warnings, "under ₹1,000") {
		t.Error("a Rs 25 IGST refund is under the Rs 1,000 per-head minimum")
	}
}

// Hazard: claiming more than the ledger holds, or a head below Rs 1,000.
func TestLeastOfThreeAndDebit(t *testing.T) {
	c := footwear(t)
	c.LedgerAtFiling = Heads{10_000_00, 20_000_00, 20_000_00}
	r := Compute(c, confirmed)
	if r.Claimable != 50_000_00 || !strings.Contains(r.LimitedBy, "filing day") {
		t.Fatalf("claimable %s by %s", r.Claimable, r.LimitedBy)
	}
	if !hasIssue(r.Warnings, "ledger limits the claim") {
		t.Error("a ledger cap must be said")
	}
	c.LedgerEnd = Heads{}
	if r = Compute(c, confirmed); r.Claimable != 0 || !hasIssue(r.Warnings, "not a finding") {
		t.Error("a nil ledger must give nil and say that it may just be untyped")
	}

	cases := []struct {
		amt  Paise
		bal  Heads
		want Heads
	}{
		{100, Heads{40, 100, 100}, Heads{40, 30, 30}},
		{101, Heads{40, 100, 100}, Heads{40, 30, 31}},
		{150, Heads{0, 20, 200}, Heads{0, 20, 130}},
		{150, Heads{0, 200, 20}, Heads{0, 130, 20}},
		{50, Heads{80, 0, 0}, Heads{50, 0, 0}},
	}
	for _, tc := range cases {
		got, err := DebitOrder(tc.amt, tc.bal)
		if err != nil || got != tc.want || got.Total() != tc.amt {
			t.Errorf("DebitOrder(%d, %+v) = %+v, %v; want %+v", tc.amt, tc.bal, got, err, tc.want)
		}
	}
	if _, err := DebitOrder(500, Heads{100, 100, 100}); err == nil {
		t.Error("more than the ledger holds must fail")
	}
}

// Hazard: ineligible credit counted in Net ITC.
func TestExclusions(t *testing.T) {
	c := footwear(t)
	// Credit taken in October, outside a November-December claim.
	c.Inward = append(c.Inward, mustIn(t, InwardInput{Category: "inputs", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "OLD-1", DocDate: "2026-10-01", Rate: "18", Taxable: "1,00,000", IGST: "18,000", AvailedPeriod: "2026-10"}))
	// A credit note from a supplier reduces credit.
	c.Inward = append(c.Inward, mustIn(t, InwardInput{Category: "inputs", SupplierGSTIN: "27AAPFU0939F1ZV", DocType: "credit-note", DocNo: "SCN-1", DocDate: "2026-12-10", Rate: "18", Taxable: "10,000", IGST: "1,800", AvailedPeriod: "2026-12"}))
	r := Compute(c, confirmed)
	if r.New.NetITC.Total() != 1_62_000_00-1_800_00 {
		t.Fatalf("Net ITC %s: October credit must be out, credit note must reduce", r.New.NetITC.Total())
	}
	if !strings.Contains(r.Lines[4].NewWhy, "outside the relevant period") || !strings.Contains(r.Lines[3].NewWhy, "17(5)") {
		t.Errorf("reasons: %q / %q", r.Lines[4].NewWhy, r.Lines[3].NewWhy)
	}
	// The same document typed twice in two ways.
	c.Inward = append(c.Inward, mustIn(t, InwardInput{Category: "inputs", SupplierGSTIN: "27aapfu0939f1zv", DocNo: "s 101", DocDate: "2026-11-05", Rate: "18", Taxable: "6,00,000", IGST: "1,08,000", AvailedPeriod: "2026-11"}))
	if r = Compute(c, confirmed); !hasIssue(r.Errors, "same document as inward line 1") {
		t.Error("a duplicate typed differently must be caught")
	}
	// Input services without the day the credit was availed are refused at entry.
	if _, err := (InwardInput{Category: "input-services", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "X", DocDate: "2026-11-02", Rate: "18", Taxable: "100", IGST: "18", AvailedPeriod: "2026-11"}).Parse(); err == nil {
		t.Error("input services need the availed-on day")
	}
}

// Capital goods count only from 1 April 2027, 1/60 per month in the period.
func TestCapitalGoods(t *testing.T) {
	if cgMonths(Month(2027*12+3), Month(2027*12+3), Month(2027*12+5)) != 3 {
		t.Error("April-June 2027 from April 2027 is 3 months")
	}
	if cgMonths(Month(2027*12+3), Month(2032*12+3), Month(2032*12+5)) != 0 {
		t.Error("sixty months from April 2027 end in March 2032")
	}
	if cgMonths(Month(2027*12+3), Month(2032*12+2), Month(2032*12+5)) != 1 {
		t.Error("March 2032 is the sixtieth month")
	}
	c := footwear(t)
	c.PeriodFrom, c.PeriodTo, c.FilingDate, c.ReturnDueDate = "2027-05", "2027-06", "2027-07-25", "2027-06-20"
	c.Inward = []Inward{
		mustIn(t, InwardInput{Category: "inputs", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "S-1", DocDate: "2027-05-05", HSN: "3921", Rate: "18", Taxable: "8,00,000", IGST: "1,44,000", AvailedPeriod: "2027-05"}),
		// 6,00,000 credit availed April 2027: 2 of 60 months fall in May-June = 20,000, less 1,000 reversed.
		mustIn(t, InwardInput{Category: "capital-goods", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "M-1", DocDate: "2027-04-10", HSN: "8453", Rate: "18", Taxable: "33,33,334", IGST: "6,00,000", AvailedPeriod: "2027-04", AvailedOn: "2027-05-20", RevIGST: "1,000"}),
		// Availed on 20 March 2027, before 1 April 2027: never counts.
		mustIn(t, InwardInput{Category: "capital-goods", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "M-0", DocDate: "2027-02-10", HSN: "8453", Rate: "18", Taxable: "1,00,000", IGST: "18,000", AvailedPeriod: "2027-02", AvailedOn: "2027-03-20"}),
		// March 2027 credit taken in a GSTR-3B filed 20 April 2027: counted, with a warning that the rule is unclear.
		mustIn(t, InwardInput{Category: "capital-goods", SupplierGSTIN: "27AAPFU0939F1ZV", DocNo: "M-2", DocDate: "2027-03-10", HSN: "8453", Rate: "18", Taxable: "1,00,000", IGST: "18,000", AvailedPeriod: "2027-03", AvailedOn: "2027-04-20"}),
	}
	for i := range c.Outward {
		c.Outward[i].DocDate = strings.Replace(strings.Replace(c.Outward[i].DocDate, "2026-11", "2027-05", 1), "2026-12", "2027-06", 1)
	}
	r := Compute(c, confirmed)
	if len(r.Errors) > 0 {
		t.Fatalf("%+v", r.Errors)
	}
	if r.Lines[1].New.IGST != 19_000_00 || r.Lines[1].CGMonths != 2 || r.Lines[1].Old.Total() != 0 {
		t.Fatalf("capital goods share %+v", r.Lines[1])
	}
	if r.Lines[2].New.Total() != 0 || !strings.Contains(r.Lines[2].NewWhy, "1 April 2027") {
		t.Fatalf("pre-April 2027 capital goods: %+v", r.Lines[2])
	}
	if r.Lines[3].New.IGST != 600_00 || !hasIssue(r.Warnings, "M-2") && !hasIssue(r.Warnings, "2027-03 is counted") {
		t.Fatalf("March 2027 credit availed in April: %+v", r.Lines[3])
	}
}

// Hazard: a refund shown for a structure that is not inverted, or for supplies the law excludes.
func TestNotInverted(t *testing.T) {
	c := footwear(t)
	c.Outward = append(c.Outward, mustOut(t, OutwardInput{DocNo: "F-9", DocDate: "2026-12-01", HSN: "6402", Taxable: "1,000", Rate: "18"}))
	if r := Compute(c, confirmed); !hasIssue(r.Errors, "not an inverted-rated supply") {
		t.Error("an output at the input rate is not inverted-rated")
	}
	if _, err := (OutwardInput{DocNo: "N", DocDate: "2026-12-01", Taxable: "100", Rate: "0"}).Parse(); err == nil {
		t.Error("nil-rated output must be refused")
	}
	if _, err := (OutwardInput{DocNo: "M", DocDate: "2026-12-01", Taxable: "100", Rate: "0.1"}).Parse(); err == nil || !strings.Contains(err.Error(), "Statement 1B") {
		t.Error("0.1% merchant-export supplies are a different category")
	}
	// Same goods bought high and sold low: warn, and the pack stays draft until confirmed.
	c = footwear(t)
	c.Outward[0].HSN = "39211900"
	c.Confirm.NotSameGoods = false
	r := Compute(c, confirmed)
	if !hasIssue(r.Warnings, "Circular 135/05/2020") || !r.Draft {
		t.Error("same HSN heading on input and output must be flagged and keep the pack a draft")
	}
	// Turnover above adjusted total turnover.
	c = footwear(t)
	c.ATTNonZero = 10_00_000_00
	if r := Compute(c, confirmed); !hasIssue(r.Errors, "more than the adjusted total turnover") || r.New != nil {
		t.Error("turnover above ATT must be refused and nothing computed")
	}
	// Tax payable above the share: no refund, said plainly.
	c = footwear(t)
	c.Inward = c.Inward[:1]
	c.Inward[0].Tax.IGST = 50_000_00
	c.Inward[0].Taxable = 2_77_778_00
	r = Compute(c, confirmed)
	if r.Claimable != 0 || r.MaxRefund >= 0 || !hasIssue(r.Warnings, "gives no refund") {
		t.Errorf("negative formula result: claimable %s max %s", r.Claimable, r.MaxRefund)
	}
}

func TestClaimChecks(t *testing.T) {
	c := footwear(t)
	c.PeriodFrom, c.PeriodTo = "2027-03", "2027-04"
	if r := Compute(c, confirmed); !hasIssue(r.Errors, "across financial years") {
		t.Error("a claim across financial years must be refused")
	}
	c = footwear(t)
	c.FilingDate = "2026-12-31"
	if r := Compute(c, confirmed); !hasIssue(r.Errors, "not after the period ends") {
		t.Error("filing inside the period must be refused")
	}
	c = footwear(t)
	c.FilingDate = "2029-01-05"
	if r := Compute(c, confirmed); !hasIssue(r.Errors, "after the time limit") {
		t.Error("filing past two years from the relevant date must be flagged")
	}
	c = footwear(t)
	c.ReturnDueDate = ""
	if r := Compute(c, Settings{TimeLimitYears: 2, FinalOrderDays: 60}); !hasIssue(r.Warnings, "time limit is not checked") || !r.Draft {
		t.Error("missing due date must warn; unconfirmed settings keep the pack a draft")
	}
	c = footwear(t)
	c.Outward[0].DocDate = "2027-01-02"
	if r := Compute(c, confirmed); !hasIssue(r.Errors, "outside the period") {
		t.Error("an outward document outside the period must be refused")
	}
}
