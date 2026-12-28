package refund

import (
	"testing"
	"time"
)

// Hazard: a typed number read wrongly. A comma is accepted only as a
// well-formed thousands separator, Indian or international.
func TestParsePaise(t *testing.T) {
	good := map[string]Paise{
		"": 0, "0": 0, "125000": 125000_00, "1,25,000": 125000_00, "125,000": 125000_00,
		"1,00,00,000.5": 1_00_00_000_50, "10,000,000.05": 10_000_000_05, "₹ 1,000": 1000_00, "Rs 1,000.00": 1000_00,
		"Rs.999": 999_00, ".5": 50, "12.3": 12_30,
	}
	for in, want := range good {
		got, err := ParsePaise(in)
		if err != nil || got != want {
			t.Errorf("ParsePaise(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"1,5", "80,50", "1,00,00", "1,000,00", "12,34,5678", "1.234", "-5", "1.2.3", "abc", "1,,000", "1, 000", "5."} {
		if got, err := ParsePaise(in); err == nil {
			t.Errorf("ParsePaise(%q) = %d; want an error", in, got)
		}
	}
	if _, err := ParsePaise("1,00,00"); err == nil || !contains(err.Error(), `"1,00,00"`) {
		t.Errorf("the error must repeat what was typed, got %v", err)
	}
}

func TestPaiseString(t *testing.T) {
	for p, want := range map[Paise]string{0: "0.00", 5: "0.05", 1000_00: "1,000.00", 125000_50: "1,25,000.50", 1_23_45_678_00: "1,23,45,678.00", -2500_00: "-2,500.00"} {
		if got := p.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", p, got, want)
		}
	}
	if Paise(-150).Plain() != "-1.50" || Paise(7).Plain() != "0.07" {
		t.Error("Plain formatting is wrong")
	}
}

func TestRates(t *testing.T) {
	for in, want := range map[string]Rate{"5": 500, "18%": 1800, "0.25": 25, "1.5": 150, "40": 4000} {
		if got, err := ParseRate(in); err != nil || got != want {
			t.Errorf("ParseRate(%q) = %d, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "abc", "5.555", "101", "-5"} {
		if _, err := ParseRate(in); err == nil {
			t.Errorf("ParseRate(%q) should fail", in)
		}
	}
	if Rate(25).String() != "0.25%" || Rate(150).String() != "1.5%" || Rate(1800).String() != "18%" {
		t.Error("rate formatting is wrong")
	}
	// Tax half up to the paisa, and the CGST half of an odd rate.
	if TaxOn(333, 500) != 17 || TaxOn(330, 500) != 17 || TaxOn(329, 500) != 16 {
		t.Errorf("TaxOn rounding: %d %d %d", TaxOn(333, 500), TaxOn(330, 500), TaxOn(329, 500))
	}
	if halfTaxOn(1000_00, 25) != 125 { // 0.125% of Rs 1,000 = 1.25
		t.Errorf("half of 0.25%% on 1,000 = %d paise", halfTaxOn(1000_00, 25))
	}
}

// Hazard: a 12% or 28% rate typed for a supply after 22 September 2025.
func TestCheckRateByDate(t *testing.T) {
	before, after := day(2025, time.September, 21), day(2025, time.September, 22)
	if CheckRate(1200, before, "") != nil || CheckRate(2800, before, "") != nil {
		t.Error("12% and 28% were standard before 22 September 2025")
	}
	if CheckRate(1200, after, "") == nil || CheckRate(2800, after, "") == nil {
		t.Error("12% and 28% must need a notification from 22 September 2025")
	}
	if CheckRate(1200, after, "Notification 9/2025-CT(Rate), Schedule II, S. No. x") != nil {
		t.Error("a listed rate with its notification must be allowed")
	}
	if CheckRate(4000, before, "") == nil || CheckRate(4000, after, "") != nil {
		t.Error("40% is a slab only from 22 September 2025")
	}
	if CheckRate(700, after, "") == nil {
		t.Error("an odd rate needs its notification")
	}
}

func TestMonthsAndFY(t *testing.T) {
	m, err := ParseMonth("112026")
	if err != nil || m.String() != "2026-11" {
		t.Fatalf("portal mmyyyy: %v %v", m, err)
	}
	for _, s := range []string{"2026-13", "13-2026", "2026/11", "nov"} {
		if _, err := ParseMonth(s); err == nil {
			t.Errorf("ParseMonth(%q) should fail", s)
		}
	}
	jan, _ := ParseMonth("2027-01")
	mar, _ := ParseMonth("2027-03")
	apr, _ := ParseMonth("2027-04")
	if jan.FinancialYear() != 2026 || mar.FinancialYear() != 2026 || apr.FinancialYear() != 2027 {
		t.Error("financial year runs April to March")
	}
	if d, err := ParseDate("05/11/2026"); err != nil || Day(d) != "2026-11-05" {
		t.Errorf("day-first date: %v %v", d, err)
	}
}

func TestGSTINCheckDigit(t *testing.T) {
	// A sample GSTIN widely used in published examples.
	if GSTINCheckDigit("27AAPFU0939F1ZV") != "V" {
		t.Error("check digit scheme")
	}
	if NormDocNo(" inv/001 ") != NormDocNo("INV-001") {
		t.Error("document numbers must compare without case and punctuation")
	}
	if !SameGoods("5208 11", "52081190") || SameGoods("5208", "5209") || SameGoods("52", "5208") {
		t.Error("HSN heading comparison")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
