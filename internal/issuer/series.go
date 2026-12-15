package issuer

import (
	"fmt"
	"sort"
	"strings"
)

// Kind is which of the two documents this is. Since the Ease of Paying Taxes
// Act the invoice is the principal document for a sale of services and the
// official receipt is supplementary: the invoice records the sale, the receipt
// acknowledges the money. They are numbered separately because they are
// printed separately.
type Kind string

const (
	// Invoice is the sales invoice — the document that records the sale.
	Invoice Kind = "invoice"
	// Receipt is the official receipt — the document that acknowledges a
	// collection against invoices already issued.
	Receipt Kind = "receipt"
)

// AllKinds is both documents, in the order they happen.
func AllKinds() []Kind { return []Kind{Invoice, Receipt} }

// Label is the document in words.
func (k Kind) Label() string {
	switch k {
	case Invoice:
		return "Sales invoice"
	case Receipt:
		return "Official receipt"
	}
	return string(k)
}

// DefaultTitle is the heading this tool suggests for a series of that kind.
// The heading that must actually be printed is the one on the Authority to
// Print, so this is only a starting point.
func (k Kind) DefaultTitle() string {
	switch k {
	case Invoice:
		return "SERVICE INVOICE"
	case Receipt:
		return "OFFICIAL RECEIPT"
	}
	return strings.ToUpper(string(k))
}

// ParseKind reads a document kind.
func ParseKind(raw string) (Kind, error) {
	k := Kind(strings.ToLower(strings.TrimSpace(raw)))
	for _, candidate := range AllKinds() {
		if k == candidate {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q is not a document this tool issues: use invoice or receipt", raw)
}

// Series is one run of numbers the business is authorised to use for one kind
// of document: the range on the Authority to Print, or the range approved for
// a computerised or loose-leaf system.
//
// A series is the reason a number cannot simply be chosen. Numbers come out of
// an approved range, in order, and every number in the range has to be
// accounted for — issued, cancelled or spoiled — because a hole in the run is
// the first thing anyone looking at the books will ask about.
type Series struct {
	ID         string `json:"id"`
	Kind       Kind   `json:"kind"`
	Title      string `json:"title"`
	Prefix     string `json:"prefix,omitempty"`
	First      int64  `json:"first"`
	Last       int64  `json:"last"`
	Digits     int    `json:"digits"`
	ATPNumber  string `json:"atpNumber,omitempty"`
	ATPDate    Date   `json:"atpDate,omitempty"`
	ValidUntil Date   `json:"validUntil,omitempty"`
	Printer    string `json:"printer,omitempty"`
	Note       string `json:"note,omitempty"`
}

// Validate refuses a range this tool could not issue from honestly.
func (s Series) Validate() error {
	if _, err := ParseKind(string(s.Kind)); err != nil {
		return err
	}
	if strings.TrimSpace(s.Title) == "" {
		return fmt.Errorf("a series needs the document title exactly as it is printed on the form")
	}
	if s.First < 1 {
		return fmt.Errorf("a series starts at 1 or above, not %d", s.First)
	}
	if s.Last < s.First {
		return fmt.Errorf("the series ends at %d, before it starts at %d", s.Last, s.First)
	}
	if s.Last-s.First > 10_000_000 {
		return fmt.Errorf("a range of %d numbers is larger than this tool will hold", s.Last-s.First+1)
	}
	if s.Digits < 0 || s.Digits > 12 {
		return fmt.Errorf("%d is not a number of printed digits", s.Digits)
	}
	if !s.ATPDate.Zero() && !s.ATPDate.Valid() {
		return fmt.Errorf("the authority date is not a date")
	}
	if !s.ValidUntil.Zero() && !s.ValidUntil.Valid() {
		return fmt.Errorf("the validity date is not a date")
	}
	if !s.ATPDate.Zero() && !s.ValidUntil.Zero() && s.ValidUntil.Before(s.ATPDate) {
		return fmt.Errorf("the series expires on %s, before it was authorised on %s", s.ValidUntil, s.ATPDate)
	}
	for _, r := range strings.ToUpper(strings.TrimSpace(s.Prefix)) {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' {
			return fmt.Errorf("a prefix is letters, digits and hyphens: %q is not", s.Prefix)
		}
	}
	return nil
}

// Normalise tidies a series and fills in the printed width from the range.
func (s Series) Normalise() Series {
	s.Title = strings.ToUpper(strings.Join(strings.Fields(s.Title), " "))
	s.Prefix = strings.ToUpper(strings.Join(strings.Fields(s.Prefix), ""))
	s.ATPNumber = strings.TrimSpace(s.ATPNumber)
	s.Printer = strings.TrimSpace(s.Printer)
	s.Note = strings.TrimSpace(s.Note)
	if s.Digits <= 0 {
		s.Digits = len(fmt.Sprintf("%d", s.Last))
	}
	if s.ID == "" {
		s.ID = fmt.Sprintf("%s:%s:%d-%d", s.Kind, s.Prefix, s.First, s.Last)
	}
	return s
}

// Covers reports whether a number falls in this range.
func (s Series) Covers(number int64) bool { return number >= s.First && number <= s.Last }

// Count is how many numbers the range holds.
func (s Series) Count() int64 { return s.Last - s.First + 1 }

// Format renders a number the way it is printed on the document: the prefix,
// then the number padded to the width of the range.
func (s Series) Format(number int64) string {
	digits := s.Digits
	if digits <= 0 {
		digits = len(fmt.Sprintf("%d", s.Last))
	}
	body := fmt.Sprintf("%0*d", digits, number)
	if s.Prefix == "" {
		return body
	}
	return s.Prefix + "-" + body
}

// Overlaps reports whether two series of the same kind and prefix share a
// number. Two ranges that overlap would let one number be issued twice, which
// is the one thing a numbered document may never do.
func (s Series) Overlaps(other Series) bool {
	if s.Kind != other.Kind || s.Prefix != other.Prefix {
		return false
	}
	return s.First <= other.Last && other.First <= s.Last
}

// SeriesState is a series with everything that has happened to it, which is
// what the control sheet in the interface shows.
type SeriesState struct {
	Series    Series  `json:"series"`
	Issued    int64   `json:"issued"`
	Cancelled int64   `json:"cancelled"`
	Spoiled   int64   `json:"spoiled"`
	Used      int64   `json:"used"`
	Remaining int64   `json:"remaining"`
	Next      int64   `json:"next"`
	NextLabel string  `json:"nextLabel"`
	Exhausted bool    `json:"exhausted"`
	Low       bool    `json:"low"`
	Gaps      []int64 `json:"gaps"`
	Expired   bool    `json:"expired"`
}

// sortSeries orders ranges the way a stack of booklets sits on a shelf: by
// kind, then prefix, then by the first number.
func sortSeries(list []Series) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Kind != list[j].Kind {
			return list[i].Kind < list[j].Kind
		}
		if list[i].Prefix != list[j].Prefix {
			return list[i].Prefix < list[j].Prefix
		}
		return list[i].First < list[j].First
	})
}
