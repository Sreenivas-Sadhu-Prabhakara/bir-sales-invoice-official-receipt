package issuer

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Money is an amount in centavos. Pesos are never held in a float: an invoice
// that is one centavo out is a wrong invoice, and a document the Bureau may
// read years from now is not the place to discover that 0.1 + 0.2 is not 0.3.
type Money int64

// Qty is a quantity in thousandths, so half an hour of billed time is 500 and
// one engagement is 1000. Services are billed by the hour, the day, the month
// and the job, and all four have to add up.
type Qty int64

// Rate is a rate in hundredths of a per cent — basis points. 12 per cent is
// 1200, 3 per cent is 300, 8 per cent is 800. Rates come from the statute or
// from the user, never from arithmetic, so an integer is the honest type.
type Rate int64

// QtyOne is a quantity of one.
const QtyOne Qty = 1000

// parseScaled reads a plain decimal such as "1,250.50" into an integer scaled
// by 10^places. It refuses anything it would have to round or guess at, so a
// fat-fingered third decimal in a peso amount is a question, not a silent
// rounding.
func parseScaled(raw string, places, maxWhole int, what string) (int64, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₱")
	s = strings.TrimPrefix(s, "PHP")
	s = strings.ReplaceAll(strings.ReplaceAll(s, ",", ""), " ", "")
	negative := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	if s == "" {
		return 0, fmt.Errorf("%s is blank", what)
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%s %q is not a plain number", what, raw)
		}
	}
	if len(frac) > places {
		return 0, fmt.Errorf("%s %q has more than %d decimal places", what, raw, places)
	}
	whole = strings.TrimLeft(whole, "0")
	if len(whole) > maxWhole {
		return 0, fmt.Errorf("%s %q is too large for this tool", what, raw)
	}
	frac += strings.Repeat("0", places-len(frac))
	var v int64
	for _, r := range whole + frac {
		v = v*10 + int64(r-'0')
	}
	if negative {
		v = -v
	}
	return v, nil
}

// formatScaled is the inverse of parseScaled. With trim set it drops trailing
// zeros, so a quantity of 2500 reads "2.5" and 1000 reads "1".
func formatScaled(v int64, places int, trim bool) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	s := fmt.Sprintf("%0*d", places+1, v)
	whole, frac := s[:len(s)-places], s[len(s)-places:]
	if trim {
		frac = strings.TrimRight(frac, "0")
	}
	if frac == "" {
		return sign + whole
	}
	return sign + whole + "." + frac
}

// ParseMoney reads pesos, to the centavo, up to ten figures of pesos.
func ParseMoney(s string) (Money, error) {
	v, err := parseScaled(s, 2, 10, "the amount")
	return Money(v), err
}

// String renders the amount in pesos with both centavos always shown, because
// a printed invoice shows them.
func (m Money) String() string { return formatScaled(int64(m), 2, false) }

// Pesos renders the amount with the peso sign, for a sentence a person reads.
// String has no sign, because it is what goes into a CSV column that a
// spreadsheet has to read as a number.
func (m Money) Pesos() string { return "\u20b1" + m.String() }

// MarshalJSON writes money as a quoted decimal string. It is never a JSON
// number: a JSON number is a float on the other side of most parsers, and the
// whole point of holding centavos in an integer is lost the moment it is.
func (m Money) MarshalJSON() ([]byte, error) { return json.Marshal(m.String()) }

// UnmarshalJSON reads money from a string such as "1250.50", and from a bare
// number too so a hand-edited data file is not rejected for it.
func (m *Money) UnmarshalJSON(raw []byte) error {
	s := strings.TrimSpace(string(raw))
	if s == "null" {
		*m = 0
		return nil
	}
	if strings.HasPrefix(s, "\"") {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		parsed, err := ParseMoney(text)
		if err != nil {
			return err
		}
		*m = parsed
		return nil
	}
	parsed, err := ParseMoney(s)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}

// ParseQty reads a quantity to three decimal places.
func ParseQty(s string) (Qty, error) {
	v, err := parseScaled(s, 3, 9, "the quantity")
	return Qty(v), err
}

// String renders a quantity with no trailing zeros.
func (q Qty) String() string { return formatScaled(int64(q), 3, true) }

// MarshalJSON writes a quantity as a quoted decimal string.
func (q Qty) MarshalJSON() ([]byte, error) { return json.Marshal(q.String()) }

// UnmarshalJSON reads a quantity from a string or a bare number.
func (q *Qty) UnmarshalJSON(raw []byte) error {
	s := strings.TrimSpace(string(raw))
	if s == "null" {
		*q = 0
		return nil
	}
	if strings.HasPrefix(s, "\"") {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		parsed, err := ParseQty(text)
		if err != nil {
			return err
		}
		*q = parsed
		return nil
	}
	parsed, err := ParseQty(s)
	if err != nil {
		return err
	}
	*q = parsed
	return nil
}

// ParseRate reads a percentage such as "12" or "2.5" into basis points.
func ParseRate(s string) (Rate, error) {
	v, err := parseScaled(s, 2, 5, "the rate")
	return Rate(v), err
}

// String renders a rate as a percentage with no trailing zeros, so 1200 reads
// "12" and 250 reads "2.5".
func (r Rate) String() string { return formatScaled(int64(r), 2, true) }

// MarshalJSON writes a rate as a quoted percentage string.
func (r Rate) MarshalJSON() ([]byte, error) { return json.Marshal(r.String()) }

// UnmarshalJSON reads a rate from a string or a bare number.
func (r *Rate) UnmarshalJSON(raw []byte) error {
	s := strings.TrimSpace(string(raw))
	if s == "null" {
		*r = 0
		return nil
	}
	if strings.HasPrefix(s, "\"") {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		parsed, err := ParseRate(text)
		if err != nil {
			return err
		}
		*r = parsed
		return nil
	}
	parsed, err := ParseRate(s)
	if err != nil {
		return err
	}
	*r = parsed
	return nil
}

// Extend multiplies a quantity in thousandths by a unit price in centavos and
// rounds the line to the centavo, half away from zero. Rounding once per line
// and never again is what keeps the printed lines adding up to the printed
// total.
func Extend(q Qty, unit Money) Money {
	return Money(divRound(int64(q)*int64(unit), 1000))
}

// ApplyRate takes a rate of an amount, rounded to the centavo.
func ApplyRate(amount Money, rate Rate) Money {
	return Money(divRound(int64(amount)*int64(rate), 10000))
}

// NetOfRate unwinds a rate that is already inside an amount: the VAT-exclusive
// part of a VAT-inclusive figure. The tax is then the difference, so the two
// always add back to exactly what was typed in.
func NetOfRate(gross Money, rate Rate) Money {
	if rate == 0 {
		return gross
	}
	return Money(divRound(int64(gross)*10000, 10000+int64(rate)))
}

// divRound divides and rounds half away from zero.
func divRound(numerator, denominator int64) int64 {
	if denominator == 0 {
		return 0
	}
	if (numerator < 0) != (denominator < 0) {
		return -((-numerator*sign(denominator) + abs(denominator)/2) / abs(denominator))
	}
	return (abs(numerator) + abs(denominator)/2) / abs(denominator)
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func sign(v int64) int64 {
	if v < 0 {
		return -1
	}
	return 1
}

// Allocate splits a total across weights so the parts add up to the total
// exactly, giving the leftover centavos to the largest remainders first and,
// where remainders tie, to the earlier part. Rounding each part on its own
// would leave the parts a centavo or two off the figure printed above them,
// and a column of figures that does not foot is the first thing an examiner
// notices.
func Allocate(total Money, weights []Money) []Money {
	out := make([]Money, len(weights))
	var sumWeights int64
	for _, w := range weights {
		sumWeights += int64(w)
	}
	if sumWeights == 0 {
		if len(weights) > 0 {
			out[0] = total
		}
		return out
	}

	remainders := make([]int64, len(weights))
	var allocated int64
	for i, w := range weights {
		exact := int64(total) * int64(w)
		part := exact / sumWeights
		out[i] = Money(part)
		allocated += part
		remainders[i] = exact - part*sumWeights
	}

	left := int64(total) - allocated
	step := int64(1)
	if left < 0 {
		step, left = -1, -left
	}
	order := make([]int, len(weights))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return abs(remainders[order[a]]) > abs(remainders[order[b]])
	})
	// Each part takes at most one extra centavo, which is why left can never
	// exceed the number of parts.
	for n := int64(0); n < left && int(n) < len(order); n++ {
		out[order[n]] += Money(step)
	}
	return out
}
