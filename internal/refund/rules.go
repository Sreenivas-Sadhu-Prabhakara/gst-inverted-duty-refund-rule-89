package refund

import "time"

// Every dated rule the tool applies sits in this file, with where it comes
// from. The README's rules table repeats these sources.

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

const (
	// SrcNotif05 is Notification 05/2026-Central Tax, 26 October 2026 (G.S.R. 919(E)):
	// the new rule 89(5) (para 19(vi)), the debit order in rule 89(3) (para 19(iv)),
	// capital goods in rule 89(4)(G) (para 19(v)), and the new FORM GST RFD-01 (para 58).
	SrcNotif05 = "https://taxguru.in/wp-content/uploads/2026/10/central-tax-notification-no-05-2026-gst-rules-amended-for-2026-27.pdf"
	// SrcRule89 is the CBIC text of rule 89 as amended, with its footnotes.
	SrcRule89 = "https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter10/rule89_v1.00.html"
	// SrcOldFormula carries the rule 89(5) formula in force from 5 July 2022 to 31 October 2026.
	SrcOldFormula = "https://www.dhruvaadvisors.com/wp-content/uploads/2026/11/57th-GST-Council-Meeting.pdf"
	// SrcCirc181 is Circular 181/13/2022-GST, 10 November 2022: the 2022 formula applied to applications filed on or after 5 July 2022.
	SrcCirc181 = "https://gstcouncil.gov.in/sites/default/files/2024-06/cir-181-13-2022-cgst.pdf"
	// SrcCirc125 is Circular 125/44/2019-GST, 18 November 2019: least of three amounts (para 37),
	// one financial year per claim (para 8), Rs 1,000 per tax head (para 60), worked example (para 54).
	SrcCirc125 = "https://gstcouncil.gov.in/sites/default/files/2024-06/circular-cgst-125.pdf"
	// SrcCirc135and173 are Circular 135/05/2020-GST para 3.2 as substituted by Circular 173/05/2022-GST:
	// no inverted-duty refund where input and output are the same goods taxed at different rates at different times.
	SrcCirc135and173 = "https://gstcouncil.gov.in/sites/default/files/2024-06/cir-173-05-2022-cgst.pdf"
	// SrcRateRationalisation covers the 22 September 2025 slabs (Notification 9/2025-CT(Rate)).
	SrcRateRationalisation = "https://www.simpletaxindia.net/2026/12/next-gen-gst-20-december-2026-process.html"
)

var (
	// NewFormulaFrom is when the substituted rule 89(5) took effect (Notification 05/2026-CT, para 1(2)).
	NewFormulaFrom = day(2026, time.November, 1)
	// EligibleServicesFrom: input services count in Net ITC only if their credit was availed on or after this day
	// (rule 89(5) Explanation (ii)).
	EligibleServicesFrom = day(2026, time.November, 1)
	// CapitalGoodsFrom: rule 89(4)(G) is in force from this day and counts only capital goods credit availed on or after it.
	CapitalGoodsFrom = day(2027, time.April, 1)
	// NewRFD01From: the substituted FORM GST RFD-01 (Notification 05/2026-CT, para 58).
	NewRFD01From = day(2026, time.December, 1)
	// RateRationalisation: from this day the 12% and 28% slabs went for most goods.
	RateRationalisation = day(2025, time.September, 22)
	// NewAckLimitsFrom: rules 90(2), 90(3A) as amended (Notification 05/2026-CT, para 20).
	NewAckLimitsFrom = day(2026, time.November, 1)
)

const (
	// MinRefundPerHead is section 54(14): no refund below Rs 1,000, applied per tax head (Circular 125/44/2019, para 60).
	MinRefundPerHead Paise = 1000_00
	// CapitalGoodsMonths is the sixty-month spread in rule 89(4)(G).
	CapitalGoodsMonths = 60
	// AckDaysNew and AckDaysOld: days from filing for RFD-02 or RFD-03 (rule 90(2), before and after the amendment).
	AckDaysNew = 10
	AckDaysOld = 15
)

// Settings are the figures this tool could not source with confidence. They
// are the operator's to check and change, and the interface marks them so.
type Settings struct {
	// TimeLimitYears: section 54(1), years from the relevant date to file. Check current rules.
	TimeLimitYears int `json:"timeLimitYears"`
	// FinalOrderDays: section 54(7), days from filing for the final order. Check current rules.
	FinalOrderDays int `json:"finalOrderDays"`
	// Confirmed is set when the operator has checked both figures against the current Act.
	Confirmed bool `json:"confirmed"`
}

// DefaultSettings are the figures as commonly stated; unconfirmed until the operator confirms them.
func DefaultSettings() Settings { return Settings{TimeLimitYears: 2, FinalOrderDays: 60} }

// AckDays is the number of days the officer has to acknowledge or send a deficiency memo.
func AckDays(filed time.Time) int {
	if filed.Before(NewAckLimitsFrom) {
		return AckDaysOld
	}
	return AckDaysNew
}
