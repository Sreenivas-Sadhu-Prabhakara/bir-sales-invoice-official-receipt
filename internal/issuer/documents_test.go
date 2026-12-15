package issuer

import "testing"

func vatSeller() Seller {
	s := NewSeller()
	s.RegisteredName = "Reyes Consulting Services Inc."
	s.BusinessStyle = "Reyes Consulting"
	s.TIN = "123456789"
	s.BranchCode = "00000"
	s.Address = "12 Mabini Street, Quezon City"
	s.VATRegistered = true
	return s.Normalise()
}

func nonVATSeller() Seller {
	s := vatSeller()
	s.VATRegistered = false
	return s.Normalise()
}

func TestComputeVATExclusive(t *testing.T) {
	lines := []Line{
		{Description: "Monthly retainer", Qty: QtyOne, UnitPrice: 2500000, Treatment: VATable},
		{Description: "Advisory, 6 hours", Qty: 6000, UnitPrice: 150000, Treatment: VATable},
	}
	got := Compute(lines, false, vatSeller())
	if got.VATableSales != 3400000 {
		t.Errorf("VATable sales = %s, want 34000.00", got.VATableSales)
	}
	if got.VAT != 408000 {
		t.Errorf("VAT = %s, want 4080.00", got.VAT)
	}
	if got.Total != 3808000 {
		t.Errorf("total = %s, want 38080.00", got.Total)
	}
	if !got.Foots() {
		t.Error("the breakdown does not foot")
	}
}

func TestComputeVATInclusiveAddsBackToWhatWasTyped(t *testing.T) {
	// A fee agreed at ₱11,200 inclusive is ₱10,000 of sales plus ₱1,200 of VAT.
	lines := []Line{{Description: "Engagement fee", Qty: QtyOne, UnitPrice: 1120000, Treatment: VATable}}
	got := Compute(lines, true, vatSeller())
	if got.VATableSales != 1000000 || got.VAT != 120000 || got.Total != 1120000 {
		t.Fatalf("inclusive split gave %s + %s = %s", got.VATableSales, got.VAT, got.Total)
	}
	if !got.Foots() {
		t.Error("the breakdown does not foot")
	}
}

func TestComputeVATIsWorkedOnceOnTheSum(t *testing.T) {
	// Three lines of ₱333.33. Line by line the VAT would be 40 centavos each,
	// ₱1.20 in all; on the sum of ₱999.99 it is ₱1.20 as well — but the point
	// is that the printed VAT is always the rate times the printed sales, so
	// the two reconcile whatever the lines are.
	lines := []Line{}
	for i := 0; i < 7; i++ {
		lines = append(lines, Line{Description: "Session", Qty: QtyOne, UnitPrice: 33333, Treatment: VATable})
	}
	got := Compute(lines, false, vatSeller())
	if got.VAT != ApplyRate(got.VATableSales, DefaultVATRate) {
		t.Errorf("printed VAT %s is not 12%% of printed sales %s", got.VAT, got.VATableSales)
	}
	if !got.Foots() {
		t.Error("the breakdown does not foot")
	}
}

func TestComputeLineNetFootsToTheTotal(t *testing.T) {
	// The per-line figures are allocated out of the printed sales, not rounded
	// on their own, so the column of lines foots to the figure under it.
	lines := []Line{
		{Description: "A", Qty: QtyOne, UnitPrice: 33333, Treatment: VATable},
		{Description: "B", Qty: QtyOne, UnitPrice: 33333, Treatment: VATable},
		{Description: "C", Qty: QtyOne, UnitPrice: 33334, Treatment: VATable},
	}
	got := Compute(lines, true, vatSeller())
	var sum Money
	for _, net := range got.LineNet {
		sum += net
	}
	if sum != got.VATableSales {
		t.Errorf("the lines sum to %s against printed sales of %s", sum, got.VATableSales)
	}
}

func TestComputeMixedTreatments(t *testing.T) {
	lines := []Line{
		{Description: "Local consultancy", Qty: QtyOne, UnitPrice: 1000000, Treatment: VATable},
		{Description: "Services to an export enterprise", Qty: QtyOne, UnitPrice: 500000, Treatment: ZeroRated},
		{Description: "Exempt service", Qty: QtyOne, UnitPrice: 250000, Treatment: VATExempt},
	}
	got := Compute(lines, false, vatSeller())
	if got.VATableSales != 1000000 || got.ZeroRated != 500000 || got.Exempt != 250000 {
		t.Fatalf("the three sale figures are %s / %s / %s", got.VATableSales, got.ZeroRated, got.Exempt)
	}
	if got.VAT != 120000 {
		t.Errorf("VAT should fall on the VATable line only, got %s", got.VAT)
	}
	if got.Total != 1870000 {
		t.Errorf("total = %s, want 18700.00", got.Total)
	}
	if !got.Foots() {
		t.Error("the breakdown does not foot")
	}
	// A zero-rated or exempt line has no VAT inside it to take out, whatever
	// the inclusive flag was set to.
	inclusive := Compute(lines, true, vatSeller())
	if inclusive.ZeroRated != 500000 || inclusive.Exempt != 250000 {
		t.Errorf("inclusive pricing changed the zero-rated or exempt figures: %s / %s", inclusive.ZeroRated, inclusive.Exempt)
	}
}

func TestComputeNonVATSellerChargesNoVAT(t *testing.T) {
	lines := []Line{
		{Description: "Professional fee", Qty: QtyOne, UnitPrice: 1500000, Treatment: PercentageTax},
		// Even a line left marked VATable cannot produce VAT on a document
		// from a business that is not registered for it.
		{Description: "Second engagement", Qty: QtyOne, UnitPrice: 500000, Treatment: VATable},
	}
	got := Compute(lines, true, nonVATSeller())
	if got.VAT != 0 {
		t.Errorf("a non-VAT business charges no VAT, got %s", got.VAT)
	}
	if got.NonVAT != 2000000 || got.Total != 2000000 {
		t.Errorf("non-VAT sales = %s, total = %s, want 20000.00 each", got.NonVAT, got.Total)
	}
	if !got.Foots() {
		t.Error("the breakdown does not foot")
	}
}

func TestComputeEmptyInvoice(t *testing.T) {
	got := Compute(nil, false, vatSeller())
	if got.Total != 0 || !got.Foots() {
		t.Errorf("an empty invoice should come to nothing and still foot, got %+v", got)
	}
}

func TestDraftNormaliseDropsBlankRowsAndFillsTreatment(t *testing.T) {
	draft := Draft{
		Kind: Invoice,
		Lines: []Line{
			{Description: "  Retainer  ", Qty: QtyOne, UnitPrice: 100000},
			{}, // a row the form left behind
		},
		Buyer:            Buyer{Name: "  Acme Corp  ", TIN: "123-456-789"},
		PriceIncludesVAT: true,
	}
	got := draft.Normalise(vatSeller())
	if len(got.Lines) != 1 {
		t.Fatalf("a blank row should be dropped, got %d lines", len(got.Lines))
	}
	if got.Lines[0].Description != "Retainer" {
		t.Errorf("the description should be trimmed, got %q", got.Lines[0].Description)
	}
	if got.Lines[0].Treatment != VATable {
		t.Errorf("a line left alone should take the seller's ordinary treatment, got %q", got.Lines[0].Treatment)
	}
	if got.Buyer.Name != "Acme Corp" || got.Buyer.TIN != "123456789" {
		t.Errorf("the buyer was not tidied: %+v", got.Buyer)
	}
	// There is no VAT to be inside a price on a non-VAT document.
	if plain := draft.Normalise(nonVATSeller()); plain.PriceIncludesVAT {
		t.Error("a non-VAT document cannot have VAT-inclusive pricing")
	}
	if plain := draft.Normalise(nonVATSeller()); plain.Lines[0].Treatment != PercentageTax {
		t.Errorf("a non-VAT seller's line should default to a non-VAT sale, got %q", plain.Lines[0].Treatment)
	}
}

func TestHeadingSaysWhichVATStatusTheDocumentCarries(t *testing.T) {
	if got := Heading("service invoice", vatSeller()); got != "SERVICE INVOICE (VAT-REGISTERED)" {
		t.Errorf("Heading = %q", got)
	}
	if got := Heading("service invoice", nonVATSeller()); got != "SERVICE INVOICE (NON-VAT)" {
		t.Errorf("Heading = %q", got)
	}
	if got := Heading("NON-VAT SERVICE INVOICE", nonVATSeller()); got != "NON-VAT SERVICE INVOICE" {
		t.Errorf("a heading that already says it should be left alone, got %q", got)
	}
	if got := Heading("VAT SALES INVOICE", vatSeller()); got != "VAT SALES INVOICE" {
		t.Errorf("a heading that already says it should be left alone, got %q", got)
	}
	if got := Heading("  ", vatSeller()); got != "" {
		t.Errorf("no title means no heading, got %q", got)
	}
}

func TestLineAmountAndReceiptHelpers(t *testing.T) {
	if got := (Line{Qty: 2500, UnitPrice: 40000}).Amount(); got != 100000 {
		t.Errorf("Amount = %s, want 1000.00", got)
	}
	doc := Document{Kind: Receipt, Status: Issued, CashReceived: 90000, TaxWithheld: 10000,
		AppliedTo: []Application{{InvoiceNumber: 1, Amount: 60000}, {InvoiceNumber: 2, Amount: 40000}}}
	cash, withheld, applied := doc.Settlement()
	if cash != 90000 || withheld != 10000 || applied != 100000 {
		t.Fatalf("Settlement gave %s / %s / %s", cash, withheld, applied)
	}
	if cash+withheld != applied {
		t.Error("cash plus withholding must equal what the receipt settled")
	}
	if !doc.Live() {
		t.Error("an issued document is live")
	}
	doc.Status = Cancelled
	if doc.Live() {
		t.Error("a cancelled document is not live")
	}
}

func TestDescribeTreatmentMix(t *testing.T) {
	got := describeTreatmentMix([]Line{
		{Treatment: VATExempt}, {Treatment: VATable}, {Treatment: VATable},
	})
	if len(got) != 2 || got[0] != VATable || got[1] != VATExempt {
		t.Fatalf("describeTreatmentMix gave %v", got)
	}
}
