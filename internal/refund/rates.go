package refund

import (
	"fmt"
	"strings"
	"time"
)

// Rates a line may carry without naming a rate notification, by date of
// supply. From 22 September 2025 the main slabs are nil, 5%, 18% and 40%,
// with 3%, 1.5% and 0.25% for jewellery, diamonds and precious stones. Before
// that the 12% and 28% slabs were in use. Any other rate, including 12% and
// 28% after 22 September 2025 (still right for some listed goods), needs the
// rate notification typed on the line, so a stale rate cannot slip in.
var (
	ratesFrom2025 = []Rate{0, 25, 150, 300, 500, 1800, 4000}
	ratesBefore   = []Rate{0, 25, 300, 500, 1200, 1800, 2800}
)

// Concessional rates for supplies to merchant exporters (Notifications
// 40/2017-CT(Rate) and 41/2017-IT(Rate)). Those claims are category (f) of
// the new RFD-01, with Statement 1B, which this tool does not build.
var concessional = []Rate{5, 10}

// StandardRates lists the rates a line dated on supplied may carry without a notification reference.
func StandardRates(supplied time.Time) []Rate {
	if supplied.Before(RateRationalisation) {
		return ratesBefore
	}
	return ratesFrom2025
}

func hasRate(list []Rate, r Rate) bool {
	for _, x := range list {
		if x == r {
			return true
		}
	}
	return false
}

// CheckRate returns an error for a rate that is not a standard slab on the
// date of supply and has no rate notification typed beside it.
func CheckRate(r Rate, supplied time.Time, notification string) error {
	if hasRate(StandardRates(supplied), r) {
		return nil
	}
	if strings.TrimSpace(notification) != "" {
		return nil
	}
	if !supplied.Before(RateRationalisation) && (r == 1200 || r == 2800) {
		return fmt.Errorf("%s is not a standard rate for a supply dated %s: the 12%% and 28%% slabs went for most goods on 22 September 2025. If this HSN is still listed at %s, type the rate notification on the line", r, Day(supplied), r)
	}
	return fmt.Errorf("%s is not a standard rate on %s: type the rate notification that sets it on the line, or correct the rate", r, Day(supplied))
}

// NormHSN keeps only the digits of an HSN or SAC code, so "5208 11" and
// "5208.11" are the same code.
func NormHSN(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// SameGoods says whether two HSN codes name the same goods at the four-digit
// heading or finer: one code is a prefix of the other and both have at least
// four digits.
func SameGoods(a, b string) bool {
	a, b = NormHSN(a), NormHSN(b)
	if len(a) < 4 || len(b) < 4 {
		return false
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}
