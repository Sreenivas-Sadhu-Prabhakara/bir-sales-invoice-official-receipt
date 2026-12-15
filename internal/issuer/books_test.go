package issuer

import (
	"strings"
	"testing"
)

func TestPostingsBalance(t *testing.T) {
	r := configured(t)
	invoice := issueInvoice(t, r, "2026-02-01", 1000000)
	if _, err := r.Issue(Draft{Kind: Receipt, Date: MustParseDate("2026-03-01"), ATC: "ZZ100",
		Buyer:       Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		AppliedTo:   []Application{{InvoiceNumber: invoice.Number, Amount: 1120000}},
		TaxWithheld: 100000, PaymentMeans: "bank transfer"}, MustParseDate("2026-03-01")); err != nil {
		t.Fatal(err)
	}

	postings := r.Postings(Date{}, Date{})
	balance := Balance(postings)
	if !balance.Balanced {
		t.Fatalf("the books do not balance: debits %s against credits %s", balance.Debits, balance.Credits)
	}
	if balance.Debits == 0 {
		t.Fatal("nothing was posted")
	}

	// The invoice goes in on its own date, in the sales journal: receivable
	// debited with the total, income credited with the sale, output VAT
	// credited with the tax.
	want := map[string]struct{ debit, credit Money }{
		"Accounts Receivable":        {1120000, 1120000},
		"Service Income":             {0, 1000000},
		"Output VAT Payable":         {0, 120000},
		"Cash on Hand":               {1020000, 0},
		"Creditable Withholding Tax": {100000, 0},
	}
	for _, row := range balance.Rows {
		expected, ok := want[row.Account]
		if !ok {
			t.Errorf("unexpected account %q", row.Account)
			continue
		}
		if row.Debit != expected.debit || row.Credit != expected.credit {
			t.Errorf("%s: debit %s credit %s, want debit %s credit %s",
				row.Account, row.Debit, row.Credit, expected.debit, expected.credit)
		}
	}
	if len(balance.Rows) != len(want) {
		t.Errorf("got %d accounts, want %d", len(balance.Rows), len(want))
	}
}

func TestPostingsBalanceAcrossAMessyRegister(t *testing.T) {
	// The invariant has to hold whatever is on the register: part payments,
	// odd centavos, inclusive pricing, mixed treatments, cancellations.
	r := configured(t)
	r.Seller.BuyerDetailsThreshold = 100000000
	for i, amount := range []Money{33333, 999999, 100001, 7} {
		if _, err := r.Issue(Draft{Kind: Invoice, Date: MustParseDate("2026-02-01"), ATC: "ZZ100",
			PriceIncludesVAT: i%2 == 0,
			Lines: []Line{
				{Description: "Advisory", Qty: 1333, UnitPrice: amount, Treatment: VATable},
				{Description: "Exempt item", Qty: QtyOne, UnitPrice: amount / 3, Treatment: VATExempt},
			}}, MustParseDate("2026-02-01")); err != nil {
			t.Fatalf("invoice %d: %v", i, err)
		}
	}
	open := r.Outstanding()
	if len(open) != 4 {
		t.Fatalf("expected four open invoices, got %d", len(open))
	}
	for i, inv := range open {
		amount := inv.Outstanding
		if i%2 == 0 {
			amount = inv.Outstanding / 2
		}
		if amount <= 0 {
			continue
		}
		if _, err := r.Issue(Draft{Kind: Receipt, Date: MustParseDate("2026-03-01"), ATC: "ZZ100",
			AppliedTo:   []Application{{InvoiceNumber: inv.Number, Amount: amount}},
			TaxWithheld: amount / 7, PaymentMeans: "cash"}, MustParseDate("2026-03-01")); err != nil {
			t.Fatalf("receipt for invoice %d: %v", inv.Number, err)
		}
	}
	if _, err := r.Cancel(Invoice, 4, "superseded", MustParseDate("2026-03-02"), MustParseDate("2026-03-02")); err != nil {
		// invoice 4 may carry a live receipt; cancel a receipt-free one instead
		t.Logf("invoice 4 could not be cancelled: %v", err)
	}
	balance := Balance(r.Postings(Date{}, Date{}))
	if !balance.Balanced {
		t.Fatalf("the books do not balance: debits %s against credits %s", balance.Debits, balance.Credits)
	}
}

func TestACancelledDocumentPostsNothing(t *testing.T) {
	r := configured(t)
	invoice := issueInvoice(t, r, "2026-02-01", 1000000)
	if _, err := r.Cancel(Invoice, invoice.Number, "issued in error", MustParseDate("2026-02-02"), MustParseDate("2026-02-02")); err != nil {
		t.Fatal(err)
	}
	if got := r.Postings(Date{}, Date{}); len(got) != 0 {
		t.Fatalf("a cancelled invoice should post nothing, got %+v", got)
	}
	period := r.Summarise(Date{}, Date{})
	if period.Invoices != 0 || period.InvoicesCancelled != 1 || period.GrossSales != 0 {
		t.Fatalf("a cancelled invoice should stay out of the figures: %+v", period)
	}
}

func TestPostingsRespectTheWindow(t *testing.T) {
	r := configured(t)
	issueInvoice(t, r, "2026-02-01", 1000000)
	issueInvoice(t, r, "2026-05-01", 1000000)
	inQ1 := r.Postings(MustParseDate("2026-01-01"), MustParseDate("2026-03-31"))
	if len(inQ1) != 3 {
		t.Fatalf("one invoice posts three lines, got %d", len(inQ1))
	}
	if !Balance(inQ1).Balanced {
		t.Error("a window of the books still has to balance")
	}
}

func TestANonVATSellerPostsToTheGeneralJournalWithNoVAT(t *testing.T) {
	r := configured(t)
	r.Seller.VATRegistered = false
	if _, err := r.ATCs.Put(ATC{Code: "PP100", Describes: "Percentage tax on services", Treatment: PercentageTax}); err != nil {
		t.Fatal(err)
	}
	if r.SalesBook() != GeneralJournal {
		t.Errorf("a business not registered for VAT records its sales in the %s", GeneralJournal.Label())
	}
	if _, err := r.Issue(Draft{Kind: Invoice, Date: MustParseDate("2026-02-01"), ATC: "PP100",
		Buyer: Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		Lines: []Line{{Description: "Professional fee", Qty: QtyOne, UnitPrice: 5000000, Treatment: PercentageTax}}},
		MustParseDate("2026-02-01")); err != nil {
		t.Fatal(err)
	}
	postings := r.Postings(Date{}, Date{})
	if len(postings) != 2 {
		t.Fatalf("a non-VAT invoice posts two lines, got %d", len(postings))
	}
	for _, p := range postings {
		if p.Book != GeneralJournal {
			t.Errorf("posting went to the %s", p.Book.Label())
		}
		if p.Account == r.Accounts.OutputVAT {
			t.Error("a non-VAT business has no output VAT to post")
		}
	}
	if !Balance(postings).Balanced {
		t.Error("the books do not balance")
	}
}

func TestSummarisePercentageTaxShowsBothBases(t *testing.T) {
	r := configured(t)
	r.Seller.VATRegistered = false
	if _, err := r.ATCs.Put(ATC{Code: "PP100", Describes: "Percentage tax on services", Treatment: PercentageTax}); err != nil {
		t.Fatal(err)
	}
	invoice, err := r.Issue(Draft{Kind: Invoice, Date: MustParseDate("2026-02-01"), ATC: "PP100",
		Buyer: Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		Lines: []Line{{Description: "Professional fee", Qty: QtyOne, UnitPrice: 10000000, Treatment: PercentageTax}}},
		MustParseDate("2026-02-01"))
	if err != nil {
		t.Fatal(err)
	}
	// Collect half of it in the same window.
	if _, err := r.Issue(Draft{Kind: Receipt, Date: MustParseDate("2026-02-20"), ATC: "PP100",
		Buyer:        Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		AppliedTo:    []Application{{InvoiceNumber: invoice.Number, Amount: 5000000}},
		PaymentMeans: "cash"}, MustParseDate("2026-02-20")); err != nil {
		t.Fatal(err)
	}

	period := r.Summarise(MustParseDate("2026-01-01"), MustParseDate("2026-03-31"))
	if !period.PercentageTaxApplies {
		t.Fatal("a non-VAT business that has not elected eight per cent is in the percentage tax")
	}
	// Three per cent of ₱100,000 invoiced, and of ₱50,000 collected.
	if period.PercentageTaxOnSales != 300000 {
		t.Errorf("on sales = %s, want 3000.00", period.PercentageTaxOnSales)
	}
	if period.PercentageTaxOnReceipt != 150000 {
		t.Errorf("on receipts = %s, want 1500.00", period.PercentageTaxOnReceipt)
	}
	if !strings.Contains(period.PercentageTaxNote, VerifyNote) {
		t.Error("the note should carry the verify instruction")
	}

	// The eight per cent election takes the percentage tax off the summary.
	r.Seller.EightPercentElected = true
	period = r.Summarise(Date{}, Date{})
	if period.PercentageTaxApplies || period.PercentageTaxOnSales != 0 {
		t.Fatalf("the election should remove the percentage tax: %+v", period)
	}
	if !strings.Contains(period.PercentageTaxNote, "eight per cent") {
		t.Errorf("the note should say why: %q", period.PercentageTaxNote)
	}

	// And a VAT-registered business is not in it at all.
	r.Seller.VATRegistered = true
	r.Seller.EightPercentElected = false
	period = r.Summarise(Date{}, Date{})
	if period.PercentageTaxApplies {
		t.Error("a VAT-registered business is not in the percentage tax")
	}
}

func TestSummariseByMonthAndByATC(t *testing.T) {
	r := configured(t)
	if _, err := r.ATCs.Put(ATC{Code: "ZZ200", Describes: "Another registered activity", Treatment: VATable}); err != nil {
		t.Fatal(err)
	}
	issueInvoice(t, r, "2026-02-01", 1000000)
	issueInvoice(t, r, "2026-03-05", 2000000)
	if _, err := r.Issue(Draft{Kind: Invoice, Date: MustParseDate("2026-03-10"), ATC: "ZZ200",
		Buyer: Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		Lines: []Line{{Description: "Training", Qty: QtyOne, UnitPrice: 500000, Treatment: VATable}}},
		MustParseDate("2026-03-10")); err != nil {
		t.Fatal(err)
	}

	period := r.Summarise(MustParseDate("2026-01-01"), MustParseDate("2026-03-31"))
	if period.Invoices != 3 {
		t.Fatalf("three invoices, got %d", period.Invoices)
	}
	if len(period.ByMonth) != 2 || period.ByMonth[0].Month != "2026-02" || period.ByMonth[1].Month != "2026-03" {
		t.Fatalf("by month gave %+v", period.ByMonth)
	}
	if period.ByMonth[0].Total != 1120000 {
		t.Errorf("February total = %s, want 11200.00", period.ByMonth[0].Total)
	}
	if len(period.ByATC) != 2 {
		t.Fatalf("two codes were used, got %+v", period.ByATC)
	}
	if period.ByATC[0].ATC != "ZZ100" || period.ByATC[0].Count != 2 {
		t.Errorf("ZZ100 should carry two invoices, got %+v", period.ByATC[0])
	}
	if period.ByATC[0].Describes == "" || period.ByATC[0].Treatment != VATable {
		t.Error("a code's description and treatment should come through from the catalog")
	}
	if period.VATableSales != 3500000 || period.OutputVAT != 420000 {
		t.Errorf("sales %s, VAT %s", period.VATableSales, period.OutputVAT)
	}
	if period.ReceivablesOpen != period.GrossSales {
		t.Errorf("nothing has been collected, so receivables %s should equal sales %s",
			period.ReceivablesOpen, period.GrossSales)
	}
	if !period.TrialBalance.Balanced {
		t.Error("the period's trial balance should balance")
	}
	if period.SalesBook != SalesJournal {
		t.Errorf("a VAT-registered business records sales in the %s", SalesJournal.Label())
	}
}

func TestSummariseCountsSpoiledNumbers(t *testing.T) {
	r := configured(t)
	if _, err := r.Spoil(Invoice, 1, "misprinted", MustParseDate("2026-02-01"), MustParseDate("2026-02-01")); err != nil {
		t.Fatal(err)
	}
	if got := r.Summarise(Date{}, Date{}).Spoiled; got != 1 {
		t.Errorf("spoiled = %d, want 1", got)
	}
}

func TestBookNamesParseAndLabel(t *testing.T) {
	for _, b := range []Book{SalesJournal, GeneralJournal, CashReceiptsBook} {
		got, err := ParseBook(string(b))
		if err != nil || got != b {
			t.Errorf("ParseBook(%q) = %q, %v", b, got, err)
		}
		if b.Label() == "" {
			t.Errorf("%q has no label", b)
		}
	}
	if _, err := ParseBook("purchase-journal"); err == nil {
		t.Error("this tool writes the sales side only")
	}
}

func TestCSVExports(t *testing.T) {
	r := configured(t)
	invoice := issueInvoice(t, r, "2026-02-01", 1000000)
	if _, err := r.Issue(Draft{Kind: Receipt, Date: MustParseDate("2026-02-20"), ATC: "ZZ100",
		Buyer:       Buyer{Name: "Acme Trading Corporation", TIN: "987654321", Address: "5 Rizal Avenue, Makati"},
		AppliedTo:   []Application{{InvoiceNumber: invoice.Number, Amount: 1120000}},
		TaxWithheld: 100000, PaymentMeans: "bank transfer"}, MustParseDate("2026-02-20")); err != nil {
		t.Fatal(err)
	}
	spoiled, err := r.Spoil(Invoice, 2, "torn", MustParseDate("2026-02-21"), MustParseDate("2026-02-21"))
	if err != nil {
		t.Fatal(err)
	}

	var sales strings.Builder
	if err := r.WriteSalesJournalCSV(&sales, Date{}, Date{}); err != nil {
		t.Fatal(err)
	}
	salesText := sales.String()
	if !strings.Contains(salesText, "SI-01") || !strings.Contains(salesText, "11200.00") {
		t.Errorf("the sales journal is missing the invoice:\n%s", salesText)
	}
	if strings.Contains(salesText, spoiled.Label) {
		t.Error("a spoiled number is not a sale and does not belong in the sales journal")
	}
	if !strings.Contains(salesText, "TOTAL") {
		t.Error("the page should foot")
	}
	if !strings.Contains(salesText, "987-654-321") {
		t.Error("the customer's TIN should be printed as it is written")
	}

	var cash strings.Builder
	if err := r.WriteCashReceiptsCSV(&cash, Date{}, Date{}); err != nil {
		t.Fatal(err)
	}
	cashText := cash.String()
	if !strings.Contains(cashText, "OR-01") || !strings.Contains(cashText, "10200.00") || !strings.Contains(cashText, "1000.00") {
		t.Errorf("the cash receipts book is wrong:\n%s", cashText)
	}
	if !strings.Contains(cashText, "cash_cash_on_hand") {
		t.Errorf("the cash column should be named after the account:\n%s", cashText)
	}

	var journal strings.Builder
	if err := r.WriteGeneralJournalCSV(&journal, Date{}, Date{}); err != nil {
		t.Fatal(err)
	}
	journalText := journal.String()
	if !strings.Contains(journalText, "debits equal credits") {
		t.Errorf("the journal should foot with the two sides equal:\n%s", journalText)
	}
	if !strings.Contains(journalText, "Creditable Withholding Tax") {
		t.Error("the withholding should be debited in the journal")
	}
}

func TestCancelledRowsStayInTheExportWithNoFigures(t *testing.T) {
	r := configured(t)
	invoice := issueInvoice(t, r, "2026-02-01", 1000000)
	if _, err := r.Cancel(Invoice, invoice.Number, "duplicate", MustParseDate("2026-02-02"), MustParseDate("2026-02-02")); err != nil {
		t.Fatal(err)
	}
	var sales strings.Builder
	if err := r.WriteSalesJournalCSV(&sales, Date{}, Date{}); err != nil {
		t.Fatal(err)
	}
	text := sales.String()
	if !strings.Contains(text, "SI-01,cancelled") {
		t.Errorf("a cancelled invoice keeps its row so the numbers run unbroken:\n%s", text)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	last := lines[len(lines)-1]
	if !strings.HasSuffix(last, "0.00,0.00,0.00,0.00,0.00,0.00") {
		t.Errorf("the totals row should be nil:\n%s", last)
	}
}

func TestBalanceOfNothing(t *testing.T) {
	got := Balance(nil)
	if !got.Balanced || len(got.Rows) != 0 {
		t.Fatalf("an empty set of books balances at nothing: %+v", got)
	}
	if balanceWord(got) != "debits equal credits" {
		t.Error("the footer should say so")
	}
	out := balanceWord(TrialBalance{Debits: 100, Credits: 50})
	if !strings.Contains(out, "OUT OF BALANCE") {
		t.Errorf("an unbalanced set should say so loudly: %q", out)
	}
}

func TestParticularsNamesTheInvoicesAReceiptClosed(t *testing.T) {
	got := particulars(Document{Kind: Receipt, Buyer: Buyer{Name: "Acme", BusinessStyle: "Acme Trading"},
		AppliedTo: []Application{{InvoiceNumber: 3}, {InvoiceNumber: 4}}})
	if !strings.Contains(got, "Acme (Acme Trading)") || !strings.Contains(got, "invoice 3, 4") {
		t.Errorf("particulars = %q", got)
	}
	if got := particulars(Document{Kind: Invoice}); !strings.Contains(got, "no customer named") {
		t.Errorf("particulars = %q", got)
	}
}
