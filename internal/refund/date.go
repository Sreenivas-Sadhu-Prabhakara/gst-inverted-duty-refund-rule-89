package refund

import (
	"fmt"
	"strings"
	"time"
)

// Month is a calendar month counted from year 0: year*12 + (month-1).
// A return period (GSTR-3B month) is a Month.
type Month int

// ParseMonth reads a return period: "2026-11", "11-2026", "11/2026" or the
// portal's "112026".
func ParseMonth(typed string) (Month, error) {
	s := strings.TrimSpace(typed)
	var y, m int
	var err error
	switch {
	case len(s) == 7 && s[4] == '-':
		_, err = fmt.Sscanf(s, "%4d-%2d", &y, &m)
	case len(s) == 7 && (s[2] == '-' || s[2] == '/'):
		_, err = fmt.Sscanf(s[:2]+" "+s[3:], "%2d %4d", &m, &y)
	case len(s) == 6:
		_, err = fmt.Sscanf(s, "%2d%4d", &m, &y)
	default:
		err = fmt.Errorf("bad shape")
	}
	if err != nil || m < 1 || m > 12 || y < 2017 || y > 2100 {
		return 0, fmt.Errorf("%q is not a return period: use a month such as 2026-11", typed)
	}
	return Month(y*12 + m - 1), nil
}

// MonthOf is the month a date falls in.
func MonthOf(t time.Time) Month { return Month(t.Year()*12 + int(t.Month()) - 1) }

// String formats a month as 2026-11.
func (m Month) String() string { return fmt.Sprintf("%04d-%02d", int(m)/12, int(m)%12+1) }

// Label formats a month for people: Nov 2026.
func (m Month) Label() string { return m.First().Format("Jan 2006") }

// First is the first day of the month.
func (m Month) First() time.Time {
	return time.Date(int(m)/12, time.Month(int(m)%12+1), 1, 0, 0, 0, 0, time.UTC)
}

// Last is the last day of the month.
func (m Month) Last() time.Time { return (m + 1).First().AddDate(0, 0, -1) }

// FinancialYear is the Indian financial year (April to March) the month is in,
// named by the year it starts: Jan 2027 is in FY 2026.
func (m Month) FinancialYear() int {
	y := int(m) / 12
	if int(m)%12 < 3 {
		return y - 1
	}
	return y
}

// ParseDate reads a date as 2026-11-05, 05-11-2026 or 05/11/2026 (day first,
// as on the GST portal). It returns midnight UTC.
func ParseDate(typed string) (time.Time, error) {
	s := strings.TrimSpace(typed)
	for _, layout := range []string{"2006-01-02", "02-01-2006", "02/01/2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a date: use 2026-11-05 or 05-11-2026 (day first)", typed)
}

// Day formats a date as 2026-11-05, or "" for the zero date.
func Day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

// optDate parses a date that may be left blank.
func optDate(typed string) (time.Time, error) {
	if strings.TrimSpace(typed) == "" {
		return time.Time{}, nil
	}
	return ParseDate(typed)
}

// optMonth parses a month that may be left blank (-1 when blank).
func optMonth(typed string) (Month, error) {
	if strings.TrimSpace(typed) == "" {
		return -1, nil
	}
	return ParseMonth(typed)
}
