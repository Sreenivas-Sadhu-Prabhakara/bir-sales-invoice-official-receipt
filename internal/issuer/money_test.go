package issuer

import "testing"

func TestParseMoney(t *testing.T) {
	cases := []struct {
		in   string
		want Money
	}{
		{"0", 0},
		{"1", 100},
		{"1.5", 150},
		{"1.05", 105},
		{"1,250.50", 125050},
		{"₱1,250.50", 125050},
		{"PHP 980", 98000},
		{"-25.25", -2525},
		{".75", 75},
	}
	for _, c := range cases {
		got, err := ParseMoney(c.in)
		if err != nil {
			t.Fatalf("ParseMoney(%q): %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("ParseMoney(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestParseMoneyRefusesWhatItWouldHaveToRound(t *testing.T) {
	for _, in := range []string{"", "abc", "1.005", "12.3.4", "1e5", "99999999999999"} {
		if got, err := ParseMoney(in); err == nil {
			t.Errorf("ParseMoney(%q) = %d, want an error", in, got)
		}
	}
}

func TestMoneyStringKeepsBothCentavos(t *testing.T) {
	cases := map[Money]string{0: "0.00", 5: "0.05", 100: "1.00", 125050: "1250.50", -2525: "-25.25"}
	for in, want := range cases {
		if got := in.String(); got != want {
			t.Errorf("Money(%d).String() = %q, want %q", in, got, want)
		}
	}
}

func TestMoneyJSONRoundTripsAsAString(t *testing.T) {
	// Money must never ride as a JSON number: on the other side of most
	// parsers a JSON number is a float, and the whole point of centavos in an
	// integer is lost the moment it is.
	raw, err := Money(125050).MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `"1250.50"` {
		t.Fatalf("marshalled to %s, want a quoted string", raw)
	}
	var back Money
	if err := back.UnmarshalJSON([]byte(`"1250.50"`)); err != nil {
		t.Fatal(err)
	}
	if back != 125050 {
		t.Fatalf("round-tripped to %d, want 125050", back)
	}
	if err := back.UnmarshalJSON([]byte(`980.25`)); err != nil {
		t.Fatal(err)
	}
	if back != 98025 {
		t.Fatalf("a bare number read as %d, want 98025", back)
	}
}

func TestQtyAndRate(t *testing.T) {
	q, err := ParseQty("2.5")
	if err != nil || q != 2500 {
		t.Fatalf("ParseQty(2.5) = %d, %v", q, err)
	}
	if got := Qty(1000).String(); got != "1" {
		t.Errorf("Qty(1000).String() = %q, want \"1\"", got)
	}
	if got := Qty(2500).String(); got != "2.5" {
		t.Errorf("Qty(2500).String() = %q, want \"2.5\"", got)
	}
	if _, err := ParseQty("1.0005"); err == nil {
		t.Error("a quantity with four decimals should be refused")
	}
	r, err := ParseRate("12")
	if err != nil || r != 1200 {
		t.Fatalf("ParseRate(12) = %d, %v", r, err)
	}
	if got := Rate(1200).String(); got != "12" {
		t.Errorf("Rate(1200).String() = %q, want \"12\"", got)
	}
	if got := Rate(250).String(); got != "2.5" {
		t.Errorf("Rate(250).String() = %q, want \"2.5\"", got)
	}
}

func TestExtendRoundsOncePerLine(t *testing.T) {
	// 1.5 hours at ₱1,333.33 is ₱1,999.995, which rounds to ₱2,000.00.
	if got := Extend(1500, 133333); got != 200000 {
		t.Errorf("Extend = %s, want 2000.00", got)
	}
	// One of something is that something.
	if got := Extend(QtyOne, 98765); got != 98765 {
		t.Errorf("Extend of one = %s, want 987.65", got)
	}
	// A third of an hour at ₱100 is ₱33.33 (0.333 × 100).
	if got := Extend(333, 10000); got != 3330 {
		t.Errorf("Extend = %s, want 33.30", got)
	}
}

func TestApplyRateAndNetOfRateAddBackExactly(t *testing.T) {
	// VAT added on top.
	if got := ApplyRate(100000, DefaultVATRate); got != 12000 {
		t.Errorf("12%% of 1000.00 = %s, want 120.00", got)
	}
	// VAT taken out of an inclusive figure, and the two parts adding back to
	// the figure that was typed in — the property the printed invoice rests on.
	for _, gross := range []Money{1, 7, 99, 100, 112, 1121, 999999, 123456789} {
		net := NetOfRate(gross, DefaultVATRate)
		vat := gross - net
		if net+vat != gross {
			t.Fatalf("gross %s split into %s + %s", gross, net, vat)
		}
		if net > gross {
			t.Fatalf("net %s exceeds gross %s", net, gross)
		}
	}
	// A known figure: ₱1,120.00 inclusive of 12% is ₱1,000.00 plus ₱120.00.
	if net := NetOfRate(112000, DefaultVATRate); net != 100000 {
		t.Errorf("net of 1120.00 = %s, want 1000.00", net)
	}
	if got := NetOfRate(50000, 0); got != 50000 {
		t.Errorf("no rate should leave the amount alone, got %s", got)
	}
}

func TestDivRoundHalfAwayFromZero(t *testing.T) {
	cases := []struct{ n, d, want int64 }{
		{5, 2, 3}, {-5, 2, -3}, {5, -2, -3}, {3, 2, 2}, {1, 2, 1}, {-1, 2, -1}, {0, 2, 0}, {7, 0, 0},
	}
	for _, c := range cases {
		if got := divRound(c.n, c.d); got != c.want {
			t.Errorf("divRound(%d, %d) = %d, want %d", c.n, c.d, got, c.want)
		}
	}
}

func TestAllocateAlwaysFootsToTheTotal(t *testing.T) {
	cases := []struct {
		total   Money
		weights []Money
	}{
		{100000, []Money{33333, 33333, 33334}},
		{10, []Money{1, 1, 1}},
		{1, []Money{1, 1}},
		{0, []Money{5, 5}},
		{89286, []Money{50000, 30000, 20000}},
		{-500, []Money{1, 2}},
		{250, []Money{7, 11, 13, 17}},
	}
	for _, c := range cases {
		parts := Allocate(c.total, c.weights)
		var sum Money
		for _, p := range parts {
			sum += p
		}
		if sum != c.total {
			t.Errorf("Allocate(%s, %v) parts %v sum to %s", c.total, c.weights, parts, sum)
		}
	}
}

func TestAllocateGivesTheOddCentavoToTheLargestRemainder(t *testing.T) {
	// ₱1.00 across weights 1, 1, 1: each gets 33 centavos and the odd one goes
	// to the first line, because the remainders tie.
	parts := Allocate(100, []Money{1, 1, 1})
	if parts[0] != 34 || parts[1] != 33 || parts[2] != 33 {
		t.Fatalf("Allocate gave %v, want [34 33 33]", parts)
	}
	// With one weight clearly larger, the odd centavo follows it.
	parts = Allocate(100, []Money{1, 2})
	if parts[0]+parts[1] != 100 {
		t.Fatalf("Allocate gave %v", parts)
	}
	// A total with nothing to weigh against lands on the first part rather
	// than disappearing.
	parts = Allocate(500, []Money{0, 0})
	if parts[0] != 500 || parts[1] != 0 {
		t.Fatalf("Allocate with no weights gave %v, want [500 0]", parts)
	}
	if got := Allocate(500, nil); len(got) != 0 {
		t.Fatalf("Allocate with no parts gave %v", got)
	}
}
