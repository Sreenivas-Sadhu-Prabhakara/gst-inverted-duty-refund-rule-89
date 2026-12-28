// Package refund holds the arithmetic of an inverted-duty GST refund claim
// under rule 89(5) of the CGST Rules, the working statements for the claim
// pack, and the append-only record of what happened to a claim once filed.
// It has no I/O: the server feeds it values and saves what it returns.
package refund

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// Paise is an amount of money in paise (1 rupee = 100 paise). Every amount
// in this package is an integer number of paise: never a float.
type Paise int64

var (
	plainNum = regexp.MustCompile(`^\d+$`)
	// International grouping 100,000 and Indian grouping 1,00,000. Anything
	// else with a comma in it is refused, so "1,5" never becomes 15.
	intlGroups   = regexp.MustCompile(`^\d{1,3}(,\d{3})+$`)
	indianGroups = regexp.MustCompile(`^\d{1,2}(,\d{2})*,\d{3}$`)
)

// ParsePaise reads a rupee amount as a person types it: "125000",
// "1,25,000.50", "125,000.5", "Rs 1,000" or "₹1,000". An empty string is 0.
// It refuses a decimal comma, a misplaced group, more than two decimals and a
// minus sign, and the error repeats what was typed.
func ParsePaise(typed string) (Paise, error) {
	s := strings.TrimSpace(typed)
	for _, p := range []string{"₹", "Rs.", "Rs", "INR"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, p))
	}
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q: enter the amount without a minus sign", typed)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if strings.Contains(frac, ",") || strings.Contains(frac, ".") {
		return 0, fmt.Errorf("%q is not an amount: a comma or a second point after the decimal point", typed)
	}
	if whole == "" {
		whole = "0"
	}
	if strings.Contains(whole, ",") {
		if !intlGroups.MatchString(whole) && !indianGroups.MatchString(whole) {
			return 0, fmt.Errorf("%q is not an amount: commas must group thousands as 1,00,000 or 100,000 (a decimal comma is not accepted, use a point)", typed)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if !plainNum.MatchString(whole) {
		return 0, fmt.Errorf("%q is not an amount in rupees", typed)
	}
	if hasDot {
		if frac == "" || !plainNum.MatchString(frac) {
			return 0, fmt.Errorf("%q is not an amount in rupees", typed)
		}
		if len(frac) > 2 {
			return 0, fmt.Errorf("%q has more than two decimals: amounts are rupees and paise", typed)
		}
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if len(whole) > 15 {
		return 0, fmt.Errorf("%q is too large to be an amount here", typed)
	}
	var n int64
	for _, c := range whole + frac {
		n = n*10 + int64(c-'0')
	}
	return Paise(n), nil
}

// String formats paise as rupees with Indian grouping: 1,25,000.50.
func (p Paise) String() string {
	neg := p < 0
	v := int64(p)
	if neg {
		v = -v
	}
	whole, frac := v/100, v%100
	digits := fmt.Sprintf("%d", whole)
	var out string
	if len(digits) <= 3 {
		out = digits
	} else {
		out = digits[len(digits)-3:]
		rest := digits[:len(digits)-3]
		for len(rest) > 2 {
			out = rest[len(rest)-2:] + "," + out
			rest = rest[:len(rest)-2]
		}
		out = rest + "," + out
	}
	s := fmt.Sprintf("%s.%02d", out, frac)
	if neg {
		return "-" + s
	}
	return s
}

// Plain formats paise as rupees without grouping, for CSV files.
func (p Paise) Plain() string {
	if p < 0 {
		return "-" + (-p).Plain()
	}
	return fmt.Sprintf("%d.%02d", int64(p)/100, int64(p)%100)
}

// rat turns paise into an exact rational number of paise.
func (p Paise) rat() *big.Rat { return new(big.Rat).SetInt64(int64(p)) }

// floorPaise rounds an exact number of paise down to a whole paisa, towards
// minus infinity. The refund is rounded down so the tool never shows a paisa
// more than the formula gives.
func floorPaise(r *big.Rat) Paise {
	q := new(big.Int).Div(r.Num(), r.Denom()) // Euclidean: floors for a positive denominator
	return Paise(q.Int64())
}

// roundHalfUp rounds an exact number of paise to the nearest paisa, half up.
// Used only for tax computed from a value and a rate.
func roundHalfUp(r *big.Rat) Paise {
	twice := new(big.Rat).Add(r, big.NewRat(1, 2))
	return floorPaise(twice)
}

// Rate is a tax rate in basis points of a per cent: 5% = 500, 0.25% = 25.
type Rate int64

// ParseRate reads "5", "18%", "0.25" or "1.5" as a rate. Two decimals at most.
func ParseRate(typed string) (Rate, error) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(typed), "%"))
	if s == "" {
		return 0, fmt.Errorf("a tax rate is needed")
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if !plainNum.MatchString(whole) || (hasDot && (frac == "" || !plainNum.MatchString(frac))) || len(frac) > 2 || len(whole) > 3 {
		return 0, fmt.Errorf("%q is not a tax rate: type it as a per cent, for example 5 or 0.25", typed)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	var n int64
	for _, c := range whole + frac {
		n = n*10 + int64(c-'0')
	}
	if n > 10000 {
		return 0, fmt.Errorf("%q is over 100%%", typed)
	}
	return Rate(n), nil
}

// String formats a rate as a per cent: 500 -> "5%", 25 -> "0.25%".
func (r Rate) String() string {
	if r%100 == 0 {
		return fmt.Sprintf("%d%%", r/100)
	}
	s := fmt.Sprintf("%d.%02d", r/100, r%100)
	return strings.TrimRight(s, "0") + "%"
}

// TaxOn is value x rate, rounded half up to the paisa.
func TaxOn(value Paise, rate Rate) Paise { return taxFrac(value, rate, 10000) }

// halfTaxOn is the CGST (or SGST) half of value x rate, rounded half up to the paisa.
func halfTaxOn(value Paise, rate Rate) Paise { return taxFrac(value, rate, 20000) }

func taxFrac(value Paise, rate Rate, denom int64) Paise {
	r := new(big.Rat).Mul(value.rat(), big.NewRat(int64(rate), denom))
	if r.Sign() < 0 {
		return -roundHalfUp(new(big.Rat).Neg(r))
	}
	return roundHalfUp(r)
}
