// Package issuer holds every rule this tool applies: who the seller is as the
// Bureau has them registered, how a sale of services is broken down for VAT or
// for percentage tax, how the numbers of a registered series are handed out one
// at a time and never reused, how a collection is applied against the invoices
// it settles, and how the whole lot is turned into the double-entry postings
// that go into the books of accounts.
//
// It is pure: no clock, no files, no network. Callers pass in today's date.
package issuer

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no time and no zone. An invoice is dated on a
// day, not at an instant, and a time zone on a Philippine business document
// would only invite a document to change its date when the file is opened
// somewhere else.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// NewDate builds a date. It does not normalise: 31 February stays 31 February
// and is rejected by Valid.
func NewDate(year int, month time.Month, day int) Date {
	return Date{Year: year, Month: month, Day: day}
}

// Today is the day where the tool is running.
func Today() Date {
	now := time.Now()
	return NewDate(now.Year(), now.Month(), now.Day())
}

// Zero reports a date that was never set.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

// Valid reports whether the date is a real day in a year this tool will work
// with.
func (d Date) Valid() bool {
	if d.Zero() {
		return false
	}
	if d.Year < 1900 || d.Year > 2200 || d.Month < time.January || d.Month > time.December || d.Day < 1 {
		return false
	}
	return d.Day <= daysIn(d.Year, d.Month)
}

func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

// Compare orders two dates: negative if d is earlier, zero if the same day.
func (d Date) Compare(other Date) int {
	if d.Year != other.Year {
		return d.Year - other.Year
	}
	if d.Month != other.Month {
		return int(d.Month) - int(other.Month)
	}
	return d.Day - other.Day
}

// Before reports whether d falls on an earlier day than other.
func (d Date) Before(other Date) bool { return d.Compare(other) < 0 }

// After reports whether d falls on a later day than other.
func (d Date) After(other Date) bool { return d.Compare(other) > 0 }

// Equal reports whether both are the same day.
func (d Date) Equal(other Date) bool { return d.Compare(other) == 0 }

// Within reports whether d falls inside the closed window from..to. A zero
// bound is open on that side.
func (d Date) Within(from, to Date) bool {
	if !from.Zero() && d.Before(from) {
		return false
	}
	if !to.Zero() && d.After(to) {
		return false
	}
	return true
}

// Quarter is the calendar quarter the date falls in, 1 to 4. A Philippine
// percentage-tax or VAT return is filed per quarter, so this is the grouping
// the period summary offers.
func (d Date) Quarter() int { return (int(d.Month)-1)/3 + 1 }

// Month renders the year and month, used to group the books by the page they
// would be written on.
func (d Date) YearMonth() string { return fmt.Sprintf("%04d-%02d", d.Year, int(d.Month)) }

// ParseDate reads a date in the ISO form every date input produces. An empty
// string is the zero date and not an error: plenty of fields are optional.
func ParseDate(raw string) (Date, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Date{}, nil
	}
	parsed, err := time.Parse("2006-01-02", s)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date in the form 2026-01-31", raw)
	}
	d := NewDate(parsed.Year(), parsed.Month(), parsed.Day())
	if !d.Valid() {
		return Date{}, fmt.Errorf("%q is not a date this tool will work with", raw)
	}
	return d, nil
}

// MustParseDate is for tests and for constants in this package.
func MustParseDate(raw string) Date {
	d, err := ParseDate(raw)
	if err != nil {
		panic(err)
	}
	return d
}

// MarshalJSON writes the date as "2026-01-31", or null when it was never set.
func (d Date) MarshalJSON() ([]byte, error) {
	if d.Zero() {
		return []byte("null"), nil
	}
	return json.Marshal(d.String())
}

// UnmarshalJSON reads "2026-01-31", null or "".
func (d *Date) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		*d = Date{}
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("a date must be written as \"2026-01-31\": %w", err)
	}
	parsed, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}
