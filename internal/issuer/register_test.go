package issuer

import (
	"strings"
	"testing"
)

// configured is a register ready to issue: a VAT-registered consultancy with
// one invoice series, one receipt series and one registered code.
func configured(t *testing.T) *Register {
	t.Helper()
	r := New()
	r.Seller = vatSeller()
	if _, err := r.ATCs.Put(ATC{Code: "ZZ100", Describes: "Sale of services as registered", Treatment: VATable}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutSeries(Series{Kind: Invoice, Title: "SERVICE INVOICE", Prefix: "SI",
		First: 1, Last: 50, ATPNumber: "3AU0001234567", ATPDate: MustParseDate("2026-01-05")}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutSeries(Series{Kind: Receipt, Title: "OFFICIAL RECEIPT", Prefix: "OR",
		First: 1, Last: 50, ATPNumber: "3AU0001234567", ATPDate: MustParseDate("2026-01-05")}); err != nil {
		t.Fatal(err)
	}
	return r
}

func issueInvoice(t *testing.T, r *Register, on string, amount Money) Document {
	t.Helper()
	draft := Draft{
		Kind: Invoice, Date: MustParseDate(on), ATC: "ZZ100",
		Buyer: Buyer{Name: "Acme Trading Corporation", BusinessStyle: "Acme",
			TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		Lines: []Line{{Description: "Monthly retainer", Qty: QtyOne, UnitPrice: amount, Treatment: VATable}},
	}
	doc, err := r.Issue(draft, MustParseDate("2026-12-31"))
	if err != nil {
		t.Fatalf("issuing an invoice on %s: %v", on, err)
	}
	return doc
}

func TestIssueSpendsNumbersInOrderAndNeverTwice(t *testing.T) {
	r := configured(t)
	first := issueInvoice(t, r, "2026-02-01", 1000000)
	second := issueInvoice(t, r, "2026-02-02", 2000000)
	third := issueInvoice(t, r, "2026-02-02", 500000)

	if first.Number != 1 || second.Number != 2 || third.Number != 3 {
		t.Fatalf("numbers came out %d, %d, %d", first.Number, second.Number, third.Number)
	}
	if first.Label != "SI-01" {
		t.Errorf("the printed label is %q, want SI-01", first.Label)
	}
	if first.Status != Issued {
		t.Errorf("a new document should be issued, got %q", first.Status)
	}
	// The receipt series is numbered separately.
	_, number, err := r.NextNumber(Receipt, MustParseDate("2026-02-02"))
	if err != nil || number != 1 {
		t.Fatalf("the first receipt should be number 1, got %d, %v", number, err)
	}
}

func TestIssueRefusesBeforeTheProfileIsSet(t *testing.T) {
	r := New()
	if _, err := r.PutSeries(Series{Kind: Invoice, Title: "SERVICE INVOICE", First: 1, Last: 10}); err != nil {
		t.Fatal(err)
	}
	_, err := r.Issue(Draft{Kind: Invoice, Date: MustParseDate("2026-02-01")}, MustParseDate("2026-02-01"))
	if err == nil {
		t.Fatal("an invoice should not go out before the seller's own details are set")
	}
}

func TestIssueRefusesWithNoSeriesRegistered(t *testing.T) {
	r := New()
	r.Seller = vatSeller()
	_, err := r.Issue(Draft{Kind: Invoice, Date: MustParseDate("2026-02-01")}, MustParseDate("2026-02-01"))
	if err == nil || !strings.Contains(err.Error(), "Authority to Print") {
		t.Fatalf("the error should point at the authority to print, got %v", err)
	}
}

func TestIssueRefusesABlockedDraftWithoutSpendingANumber(t *testing.T) {
	r := configured(t)
	bad := Draft{Kind: Invoice, Date: MustParseDate("2026-02-01"), ATC: "ZZ100",
		Lines: []Line{{Description: "", Qty: 0, UnitPrice: 0, Treatment: VATable}}}
	if _, err := r.Issue(bad, MustParseDate("2026-02-01")); err == nil {
		t.Fatal("a blocked draft should not be issued")
	}
	if len(r.Documents) != 0 {
		t.Fatal("a refused draft must not spend a number")
	}
	_, number, _ := r.NextNumber(Invoice, MustParseDate("2026-02-01"))
	if number != 1 {
		t.Fatalf("the next number should still be 1, got %d", number)
	}
}

func TestSeriesExhaustionAndRollingOnToTheNextRange(t *testing.T) {
	r := New()
	r.Seller = vatSeller()
	r.Seller.BuyerDetailsThreshold = 100000000 // keep the buyer checks out of the way
	if _, err := r.PutSeries(Series{Kind: Invoice, Title: "SERVICE INVOICE", First: 1, Last: 2}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := r.Issue(Draft{Kind: Invoice, Date: MustParseDate("2026-02-01"),
			Lines: []Line{{Description: "Fee", Qty: QtyOne, UnitPrice: 100000, Treatment: VATable}}},
			MustParseDate("2026-02-01")); err != nil {
			t.Fatalf("issue %d: %v", i, err)
		}
	}
	if _, _, err := r.NextNumber(Invoice, MustParseDate("2026-02-01")); err == nil {
		t.Fatal("an exhausted series should have no next number")
	}
	// A second authority picks up where the first left off.
	if _, err := r.PutSeries(Series{Kind: Invoice, Title: "SERVICE INVOICE", First: 3, Last: 4}); err != nil {
		t.Fatal(err)
	}
	_, number, err := r.NextNumber(Invoice, MustParseDate("2026-02-01"))
	if err != nil || number != 3 {
		t.Fatalf("the next number should be 3, got %d, %v", number, err)
	}
}

func TestExpiredSeriesIsNotIssuedFrom(t *testing.T) {
	r := configured(t)
	series, _ := r.FindSeries("invoice:SI:1-50")
	series.ValidUntil = MustParseDate("2026-03-31")
	if _, err := r.PutSeries(series); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.NextNumber(Invoice, MustParseDate("2026-04-01")); err == nil {
		t.Fatal("an expired series should not be issued from")
	} else if !strings.Contains(err.Error(), "expired") {
		t.Errorf("the error should say the series expired, got %v", err)
	}
}

func TestOverlappingSeriesIsRefused(t *testing.T) {
	r := configured(t)
	_, err := r.PutSeries(Series{Kind: Invoice, Title: "SERVICE INVOICE", Prefix: "SI", First: 40, Last: 90})
	if err == nil {
		t.Fatal("a range that overlaps an existing one should be refused")
	}
}

func TestSeriesCannotBeNarrowedUnderIssuedDocuments(t *testing.T) {
	r := configured(t)
	issueInvoice(t, r, "2026-02-01", 1000000)
	series, _ := r.FindSeries("invoice:SI:1-50")
	series.First = 10
	if _, err := r.PutSeries(series); err == nil {
		t.Fatal("a range may not be moved out from under a number already issued")
	}
	if err := r.RemoveSeries("invoice:SI:1-50"); err == nil {
		t.Fatal("a series that has been issued from should not be removable")
	}
	if err := r.RemoveSeries("receipt:OR:1-50"); err != nil {
		t.Fatalf("an unused series should be removable: %v", err)
	}
	if err := r.RemoveSeries("nothing"); err == nil {
		t.Fatal("removing a series that is not there should fail")
	}
}

func TestCancelKeepsTheNumberAndTheCorrectionTakesANewOne(t *testing.T) {
	r := configured(t)
	wrong := issueInvoice(t, r, "2026-02-01", 1000000)

	if _, err := r.Cancel(Invoice, wrong.Number, "", MustParseDate("2026-02-02"), MustParseDate("2026-02-02")); err == nil {
		t.Fatal("a cancellation needs a reason")
	}
	cancelled, err := r.Cancel(Invoice, wrong.Number, "wrong rate applied", MustParseDate("2026-02-02"), MustParseDate("2026-02-02"))
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != Cancelled || cancelled.Number != wrong.Number {
		t.Fatalf("a cancelled invoice keeps its number: %+v", cancelled)
	}
	if cancelled.Totals.Total != wrong.Totals.Total {
		t.Error("a cancelled invoice keeps its contents")
	}

	// The correction goes out on the next number and says which it replaces.
	replacement := Draft{Kind: Invoice, Date: MustParseDate("2026-02-02"), ATC: "ZZ100",
		Buyer:    Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		Lines:    []Line{{Description: "Monthly retainer, corrected", Qty: QtyOne, UnitPrice: 1200000, Treatment: VATable}},
		Replaces: wrong.Number}
	fixed, err := r.Issue(replacement, MustParseDate("2026-02-02"))
	if err != nil {
		t.Fatal(err)
	}
	if fixed.Number != 2 || fixed.Replaces != wrong.Number {
		t.Fatalf("the correction should be number 2 citing number 1, got %d citing %d", fixed.Number, fixed.Replaces)
	}

	// Cancelling twice, cancelling before issue, and cancelling in the future
	// are all refused.
	if _, err := r.Cancel(Invoice, wrong.Number, "again", MustParseDate("2026-02-03"), MustParseDate("2026-02-03")); err == nil {
		t.Error("a document cannot be cancelled twice")
	}
	if _, err := r.Cancel(Invoice, fixed.Number, "oops", MustParseDate("2026-01-01"), MustParseDate("2026-02-03")); err == nil {
		t.Error("a document cannot be cancelled before it was issued")
	}
	if _, err := r.Cancel(Invoice, fixed.Number, "oops", MustParseDate("2026-03-01"), MustParseDate("2026-02-03")); err == nil {
		t.Error("a document cannot be cancelled in the future")
	}
	if _, err := r.Cancel(Invoice, 999, "oops", MustParseDate("2026-02-03"), MustParseDate("2026-02-03")); err == nil {
		t.Error("cancelling a document that is not there should fail")
	}
}

func TestAReplacementMustCiteADocumentThatExists(t *testing.T) {
	r := configured(t)
	draft := Draft{Kind: Invoice, Date: MustParseDate("2026-02-01"), ATC: "ZZ100",
		Buyer:    Buyer{Name: "Acme", TIN: "987654321", Address: "Makati"},
		Lines:    []Line{{Description: "Fee", Qty: QtyOne, UnitPrice: 100000, Treatment: VATable}},
		Replaces: 77}
	if _, err := r.Issue(draft, MustParseDate("2026-02-01")); err == nil {
		t.Fatal("a correction that cites a document not on the register should be refused")
	}
}

func TestSpoilRecordsAHoleWithAReason(t *testing.T) {
	r := configured(t)
	issueInvoice(t, r, "2026-02-01", 1000000)

	if _, err := r.Spoil(Invoice, 2, "", MustParseDate("2026-02-02"), MustParseDate("2026-02-02")); err == nil {
		t.Fatal("a spoiled form needs a reason")
	}
	spoiled, err := r.Spoil(Invoice, 2, "printer jammed, form torn", MustParseDate("2026-02-02"), MustParseDate("2026-02-02"))
	if err != nil {
		t.Fatal(err)
	}
	if spoiled.Status != Spoiled || spoiled.Number != 2 {
		t.Fatalf("spoiling gave %+v", spoiled)
	}
	// The spoiled number is spent: the next invoice is number 3.
	next := issueInvoice(t, r, "2026-02-03", 500000)
	if next.Number != 3 {
		t.Fatalf("the next number should be 3, got %d", next.Number)
	}
	if _, err := r.Spoil(Invoice, 2, "again", MustParseDate("2026-02-04"), MustParseDate("2026-02-04")); err == nil {
		t.Error("a number already used cannot be spoiled")
	}
	if _, err := r.Spoil(Invoice, 900, "outside", MustParseDate("2026-02-04"), MustParseDate("2026-02-04")); err == nil {
		t.Error("a number outside every registered series cannot be spoiled")
	}
	if _, err := r.Spoil(Invoice, 4, "future", MustParseDate("2027-02-04"), MustParseDate("2026-02-04")); err == nil {
		t.Error("a form cannot be spoiled in the future")
	}
	if _, err := r.Cancel(Invoice, 2, "no", MustParseDate("2026-02-05"), MustParseDate("2026-02-05")); err == nil {
		t.Error("a spoiled number was never issued, so there is nothing to cancel")
	}
}

func TestSeriesStateReportsGapsAndWhatIsLeft(t *testing.T) {
	r := configured(t)
	issueInvoice(t, r, "2026-02-01", 1000000)
	if _, err := r.Spoil(Invoice, 2, "torn", MustParseDate("2026-02-02"), MustParseDate("2026-02-02")); err != nil {
		t.Fatal(err)
	}
	third := issueInvoice(t, r, "2026-02-03", 500000)
	if _, err := r.Cancel(Invoice, third.Number, "duplicate", MustParseDate("2026-02-03"), MustParseDate("2026-02-03")); err != nil {
		t.Fatal(err)
	}

	var state SeriesState
	for _, s := range r.SeriesStates(MustParseDate("2026-02-04")) {
		if s.Series.Kind == Invoice {
			state = s
		}
	}
	if state.Issued != 1 || state.Cancelled != 1 || state.Spoiled != 1 {
		t.Fatalf("the control sheet reads %+v", state)
	}
	if state.Used != 3 || state.Remaining != 47 {
		t.Errorf("used %d, remaining %d", state.Used, state.Remaining)
	}
	if len(state.Gaps) != 0 {
		t.Errorf("every number is accounted for, so there should be no gaps: %v", state.Gaps)
	}
	if state.Next != 4 || state.NextLabel != "SI-04" {
		t.Errorf("the next number should be 4 (SI-04), got %d (%s)", state.Next, state.NextLabel)
	}

	// A hand-edited file that skipped a number shows the gap by number.
	r.Documents = append(r.Documents, Document{Kind: Invoice, SeriesID: state.Series.ID, Number: 9,
		Label: "SI-09", Status: Issued, Date: MustParseDate("2026-02-05")})
	r.Normalise()
	for _, s := range r.SeriesStates(MustParseDate("2026-02-06")) {
		if s.Series.Kind == Invoice {
			if len(s.Gaps) != 5 {
				t.Fatalf("numbers 4 to 8 are missing, got gaps %v", s.Gaps)
			}
		}
	}
}

func TestSeriesStateWarnsWhenRunningLow(t *testing.T) {
	r := New()
	r.Seller = vatSeller()
	if _, err := r.PutSeries(Series{Kind: Invoice, Title: "SERVICE INVOICE", First: 1, Last: 10}); err != nil {
		t.Fatal(err)
	}
	state := r.SeriesStates(MustParseDate("2026-02-01"))[0]
	if !state.Low {
		t.Error("ten numbers left should read as low")
	}
	if state.Exhausted {
		t.Error("ten numbers left is not exhausted")
	}
}

func TestOutstandingAndReceiptSettlement(t *testing.T) {
	r := configured(t)
	invoice := issueInvoice(t, r, "2026-02-01", 1000000) // ₱10,000 + ₱1,200 VAT = ₱11,200

	open := r.Outstanding()
	if len(open) != 1 || open[0].Outstanding != 1120000 {
		t.Fatalf("outstanding reads %+v", open)
	}

	// A part payment with 10% withheld on the VAT-exclusive share.
	receipt, err := r.Issue(Draft{Kind: Receipt, Date: MustParseDate("2026-03-01"), ATC: "ZZ100",
		Buyer:       Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		AppliedTo:   []Application{{InvoiceNumber: invoice.Number, Amount: 560000}},
		TaxWithheld: 50000, PaymentMeans: "bank transfer"}, MustParseDate("2026-03-01"))
	if err != nil {
		t.Fatal(err)
	}
	if receipt.CashReceived != 510000 {
		t.Errorf("cash received = %s, want 5100.00", receipt.CashReceived)
	}
	cash, withheld, applied := receipt.Settlement()
	if cash+withheld != applied {
		t.Error("cash plus withholding must equal what the receipt settled")
	}

	open = r.Outstanding()
	if len(open) != 1 || open[0].Outstanding != 560000 || open[0].Settled != 560000 {
		t.Fatalf("after a part payment outstanding reads %+v", open)
	}

	// Settling the rest closes it.
	if _, err := r.Issue(Draft{Kind: Receipt, Date: MustParseDate("2026-03-15"), ATC: "ZZ100",
		Buyer:        Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		AppliedTo:    []Application{{InvoiceNumber: invoice.Number, Amount: 560000}},
		PaymentMeans: "cash"}, MustParseDate("2026-03-15")); err != nil {
		t.Fatal(err)
	}
	if got := r.Outstanding(); len(got) != 0 {
		t.Fatalf("a fully settled invoice should drop off the list, got %+v", got)
	}
	// And a third receipt has nothing left to apply to.
	if _, err := r.Issue(Draft{Kind: Receipt, Date: MustParseDate("2026-03-20"), ATC: "ZZ100",
		AppliedTo:    []Application{{InvoiceNumber: invoice.Number, Amount: 100}},
		PaymentMeans: "cash"}, MustParseDate("2026-03-20")); err == nil {
		t.Fatal("a receipt cannot settle an invoice that is already closed")
	}
}

func TestAnInvoiceWithALiveReceiptCannotBeCancelled(t *testing.T) {
	r := configured(t)
	invoice := issueInvoice(t, r, "2026-02-01", 1000000)
	receipt, err := r.Issue(Draft{Kind: Receipt, Date: MustParseDate("2026-03-01"), ATC: "ZZ100",
		Buyer:        Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		AppliedTo:    []Application{{InvoiceNumber: invoice.Number, Amount: 1120000}},
		PaymentMeans: "cash"}, MustParseDate("2026-03-01"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Cancel(Invoice, invoice.Number, "customer disputed", MustParseDate("2026-03-02"), MustParseDate("2026-03-02"))
	if err == nil {
		t.Fatal("an invoice with a live receipt against it should not be cancellable")
	}
	if !strings.Contains(err.Error(), receipt.Label) {
		t.Errorf("the error should name the receipt in the way: %v", err)
	}
	// Cancel the receipt first and the invoice frees up.
	if _, err := r.Cancel(Receipt, receipt.Number, "posted to the wrong invoice", MustParseDate("2026-03-02"), MustParseDate("2026-03-02")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Cancel(Invoice, invoice.Number, "customer disputed", MustParseDate("2026-03-02"), MustParseDate("2026-03-02")); err != nil {
		t.Fatalf("with the receipt cancelled the invoice should cancel: %v", err)
	}
}

func TestReviewDraftSpendsNothing(t *testing.T) {
	r := configured(t)
	review := r.ReviewDraft(Draft{Kind: Invoice, Date: MustParseDate("2026-02-01"), ATC: "ZZ100",
		Buyer: Buyer{Name: "Acme", TIN: "987654321", Address: "Makati"},
		Lines: []Line{{Description: "Fee", Qty: QtyOne, UnitPrice: 1000000, Treatment: VATable}}},
		MustParseDate("2026-02-01"))
	if review.Blocked {
		t.Fatalf("a sound draft should not be blocked: %+v", review.Findings)
	}
	if review.NextNumber != 1 || review.NextLabel != "SI-01" {
		t.Errorf("the dry run should show the number it would spend, got %d (%s)", review.NextNumber, review.NextLabel)
	}
	if review.Totals.Total != 1120000 {
		t.Errorf("the dry run priced it at %s", review.Totals.Total)
	}
	if review.Heading != "SERVICE INVOICE (VAT-REGISTERED)" {
		t.Errorf("heading = %q", review.Heading)
	}
	if len(r.Documents) != 0 {
		t.Fatal("a dry run must not spend a number")
	}
}

func TestReviewDraftReportsASeriesProblemAsABlock(t *testing.T) {
	r := New()
	r.Seller = vatSeller()
	review := r.ReviewDraft(Draft{Kind: Invoice, Date: MustParseDate("2026-02-01")}, MustParseDate("2026-02-01"))
	if !review.Blocked || review.SeriesError == "" {
		t.Fatal("with no series registered the dry run should be blocked and say so")
	}
	if review.Findings[0].Field != "series" {
		t.Errorf("the series problem should come first, got %q", review.Findings[0].Field)
	}
}

func TestReviewDraftShowsTheExpectedWithholdingBesideWhatWasTaken(t *testing.T) {
	r := configured(t)
	invoice := issueInvoice(t, r, "2026-02-01", 1000000) // ₱10,000 net, ₱11,200 gross
	review := r.ReviewDraft(Draft{Kind: Receipt, Date: MustParseDate("2026-03-01"), ATC: "ZZ100",
		AppliedTo:   []Application{{InvoiceNumber: invoice.Number, Amount: 1120000}},
		TaxWithheld: 100000, PaymentMeans: "cash"}, MustParseDate("2026-03-01"))
	// Ten per cent of the VAT-exclusive ₱10,000 is ₱1,000.
	if review.Expected != 100000 {
		t.Errorf("expected withholding = %s, want 1000.00", review.Expected)
	}
	if review.Applied != 1120000 || review.Cash != 1020000 {
		t.Errorf("applied %s, cash %s", review.Applied, review.Cash)
	}
}

func TestNormaliseSurvivesAHandEditedFile(t *testing.T) {
	r := &Register{}
	r.Normalise()
	if r.ATCs == nil || r.Series == nil || r.Documents == nil {
		t.Fatal("Normalise should fill the empty collections")
	}
	if r.Seller.VATRate != DefaultVATRate || r.Accounts.Receivable == "" {
		t.Fatal("Normalise should put the defaults back")
	}
	r.Documents = append(r.Documents, Document{Kind: Invoice, Number: 5}, Document{Kind: Invoice, Number: 1})
	r.ATCs["vs010"] = ATC{Code: "vs010", Describes: "x", Treatment: VATable}
	r.Normalise()
	if r.Documents[0].Number != 1 || r.Documents[0].Status != Issued {
		t.Fatalf("Normalise left the documents as %+v", r.Documents)
	}
	if _, ok := r.ATCs["VS010"]; !ok {
		t.Fatal("Normalise should fold a code to upper case")
	}
	if _, ok := r.ATCs["vs010"]; ok {
		t.Fatal("Normalise should drop the un-folded key")
	}
}

func TestDocumentsInWindow(t *testing.T) {
	r := configured(t)
	issueInvoice(t, r, "2026-02-01", 100000)
	issueInvoice(t, r, "2026-05-01", 100000)
	got := r.DocumentsIn(Invoice, MustParseDate("2026-01-01"), MustParseDate("2026-03-31"))
	if len(got) != 1 || got[0].Number != 1 {
		t.Fatalf("the window should hold one invoice, got %+v", got)
	}
	if len(r.DocumentsIn(Receipt, Date{}, Date{})) != 0 {
		t.Error("no receipts have been issued")
	}
}

func TestFind(t *testing.T) {
	r := configured(t)
	issueInvoice(t, r, "2026-02-01", 100000)
	if _, ok := r.Find(Invoice, 1); !ok {
		t.Error("the invoice should be findable")
	}
	if _, ok := r.Find(Receipt, 1); ok {
		t.Error("there is no receipt 1")
	}
}
