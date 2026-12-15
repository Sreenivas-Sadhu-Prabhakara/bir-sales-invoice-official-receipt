package issuer

import "testing"

func sampleSeries() Series {
	return Series{
		Kind: Invoice, Title: "service invoice", Prefix: "SI",
		First: 1, Last: 100, ATPNumber: "3AU0001234567", ATPDate: MustParseDate("2026-01-05"),
	}.Normalise()
}

func TestSeriesNormaliseAndFormat(t *testing.T) {
	s := sampleSeries()
	if s.Title != "SERVICE INVOICE" {
		t.Errorf("the title should be printed as it is on the form, got %q", s.Title)
	}
	if s.Digits != 3 {
		t.Errorf("the printed width should follow the range, got %d", s.Digits)
	}
	if got := s.Format(7); got != "SI-007" {
		t.Errorf("Format(7) = %q, want SI-007", got)
	}
	bare := Series{Kind: Receipt, Title: "OFFICIAL RECEIPT", First: 1, Last: 50}.Normalise()
	if got := bare.Format(5); got != "05" {
		t.Errorf("Format with no prefix = %q, want 05", got)
	}
	if s.ID == "" {
		t.Error("a series should get an id")
	}
	if s.Count() != 100 {
		t.Errorf("Count = %d", s.Count())
	}
	if !s.Covers(1) || !s.Covers(100) || s.Covers(0) || s.Covers(101) {
		t.Error("Covers is wrong at the edges")
	}
}

func TestSeriesValidate(t *testing.T) {
	if err := sampleSeries().Validate(); err != nil {
		t.Fatalf("a sound series should validate: %v", err)
	}
	bad := []Series{
		{Kind: "memo", Title: "X", First: 1, Last: 2},
		{Kind: Invoice, Title: "", First: 1, Last: 2},
		{Kind: Invoice, Title: "X", First: 0, Last: 2},
		{Kind: Invoice, Title: "X", First: 10, Last: 2},
		{Kind: Invoice, Title: "X", First: 1, Last: 2, Prefix: "SI/"},
		{Kind: Invoice, Title: "X", First: 1, Last: 2, ATPDate: MustParseDate("2026-05-01"), ValidUntil: MustParseDate("2026-01-01")},
		{Kind: Invoice, Title: "X", First: 1, Last: 99_000_000},
	}
	for _, s := range bad {
		if err := s.Normalise().Validate(); err == nil {
			t.Errorf("%+v should have been refused", s)
		}
	}
}

func TestSeriesOverlapsOnlyWithinKindAndPrefix(t *testing.T) {
	a := sampleSeries()
	b := Series{Kind: Invoice, Title: "SERVICE INVOICE", Prefix: "SI", First: 50, Last: 150}.Normalise()
	if !a.Overlaps(b) || !b.Overlaps(a) {
		t.Error("ranges that share a number overlap")
	}
	other := Series{Kind: Invoice, Title: "SERVICE INVOICE", Prefix: "SJ", First: 50, Last: 150}.Normalise()
	if a.Overlaps(other) {
		t.Error("a different prefix is a different run of numbers")
	}
	receipt := Series{Kind: Receipt, Title: "OFFICIAL RECEIPT", Prefix: "SI", First: 1, Last: 100}.Normalise()
	if a.Overlaps(receipt) {
		t.Error("invoices and receipts are numbered separately")
	}
	apart := Series{Kind: Invoice, Title: "SERVICE INVOICE", Prefix: "SI", First: 101, Last: 200}.Normalise()
	if a.Overlaps(apart) {
		t.Error("ranges that touch but do not share a number do not overlap")
	}
}

func TestParseKindAndTitles(t *testing.T) {
	for _, k := range AllKinds() {
		got, err := ParseKind(string(k))
		if err != nil || got != k {
			t.Errorf("ParseKind(%q) = %q, %v", k, got, err)
		}
		if k.Label() == "" || k.DefaultTitle() == "" {
			t.Errorf("%q has no label or default title", k)
		}
	}
	if _, err := ParseKind("delivery receipt"); err == nil {
		t.Error("this tool issues two documents, not three")
	}
}
