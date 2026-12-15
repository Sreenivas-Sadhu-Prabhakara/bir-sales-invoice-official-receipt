package issuer

import (
	"strings"
	"testing"
)

func checkerFor(seller Seller) Checker {
	catalog := Catalog{}
	treatment := VATable
	if !seller.VATRegistered {
		treatment = PercentageTax
	}
	if _, err := catalog.Put(ATC{Code: "ZZ100", Describes: "Services as registered", Treatment: treatment}); err != nil {
		panic(err)
	}
	return Checker{
		Seller:      seller,
		Catalog:     catalog,
		Series:      sampleSeries(),
		Today:       MustParseDate("2026-06-30"),
		Outstanding: map[int64]Money{},
		InvoiceLive: map[int64]bool{},
	}
}

func soundInvoice() Draft {
	return Draft{
		Kind: Invoice,
		Date: MustParseDate("2026-06-30"),
		ATC:  "ZZ100",
		Buyer: Buyer{
			Name: "Acme Trading Corporation", BusinessStyle: "Acme", TIN: "987654321",
			Address: "5 Rizal Avenue, Makati",
		},
		Lines: []Line{{Description: "Monthly retainer", Qty: QtyOne, UnitPrice: 2500000, Treatment: VATable}},
	}
}

func findingFor(findings []Finding, field string) (Finding, bool) {
	for _, f := range findings {
		if f.Field == field {
			return f, true
		}
	}
	return Finding{}, false
}

func TestCheckPassesASoundInvoice(t *testing.T) {
	findings := Check(soundInvoice(), checkerFor(vatSeller()))
	if Blocking(findings) {
		t.Fatalf("a sound invoice should not be blocked: %s", FirstFix(findings))
	}
	if FirstFix(findings) != "" {
		t.Error("FirstFix should be empty when nothing blocks")
	}
}

func TestCheckRefusesAnInvoiceWithoutTheSellersOwnDetails(t *testing.T) {
	seller := vatSeller()
	seller.RegisteredName = ""
	seller.TIN = ""
	seller.Address = ""
	findings := Check(soundInvoice(), checkerFor(seller))
	for _, field := range []string{"seller.registeredName", "seller.tin", "seller.address"} {
		f, ok := findingFor(findings, field)
		if !ok || f.Level != Fix {
			t.Errorf("%s should block the document", field)
		}
	}
}

func TestCheckWarnsWhenNoBusinessStyleIsSet(t *testing.T) {
	seller := vatSeller()
	seller.BusinessStyle = ""
	findings := Check(soundInvoice(), checkerFor(seller))
	f, ok := findingFor(findings, "seller.businessStyle")
	if !ok || f.Level != Warn {
		t.Fatal("a missing business style should be a warning, not a block")
	}
	if !strings.Contains(f.Message, "trade name") {
		t.Error("the warning should say what a business style actually is")
	}
}

func TestCheckRefusesABackDatedOrFutureDatedDocument(t *testing.T) {
	c := checkerFor(vatSeller())
	c.LastIssued = MustParseDate("2026-06-20")

	future := soundInvoice()
	future.Date = MustParseDate("2026-07-01")
	if f, ok := findingFor(Check(future, c), "date"); !ok || f.Level != Fix {
		t.Error("a document dated in the future should be blocked")
	}

	back := soundInvoice()
	back.Date = MustParseDate("2026-06-01")
	findings := Check(back, c)
	f, ok := findingFor(findings, "date")
	if !ok || f.Level != Fix {
		t.Fatal("a document dated before the last one issued should be blocked")
	}
	if !strings.Contains(f.Message, "date order") {
		t.Errorf("the message should say why: %q", f.Message)
	}

	beforeATP := soundInvoice()
	beforeATP.Date = MustParseDate("2026-01-04") // the sample series was authorised on the 5th
	c.LastIssued = Date{}
	if f, ok := findingFor(Check(beforeATP, c), "date"); !ok || f.Level != Fix {
		t.Error("a document dated before the authority to print should be blocked")
	}

	blank := soundInvoice()
	blank.Date = Date{}
	if f, ok := findingFor(Check(blank, c), "date"); !ok || f.Level != Fix {
		t.Error("a document with no date should be blocked")
	}
}

func TestCheckRefusesADocumentAfterTheSeriesExpired(t *testing.T) {
	c := checkerFor(vatSeller())
	c.Series.ValidUntil = MustParseDate("2026-06-01")
	if f, ok := findingFor(Check(soundInvoice(), c), "date"); !ok || f.Level != Fix {
		t.Error("a document dated after the series expired should be blocked")
	}
}

func TestCheckATC(t *testing.T) {
	c := checkerFor(vatSeller())

	missing := soundInvoice()
	missing.ATC = ""
	if f, ok := findingFor(Check(missing, c), "atc"); !ok || f.Level != Fix {
		t.Error("a blank code should block once codes have been registered")
	}

	unknown := soundInvoice()
	unknown.ATC = "QQ999"
	f, ok := findingFor(Check(unknown, c), "atc")
	if !ok || f.Level != Fix {
		t.Fatal("a code that is not on the register should block")
	}
	if !strings.Contains(f.Message, "Certificate of Registration") {
		t.Errorf("the message should point at the certificate: %q", f.Message)
	}

	// With nothing registered the tool says so rather than blocking a user who
	// has not been told where the codes come from yet.
	empty := c
	empty.Catalog = Catalog{}
	f, ok = findingFor(Check(missing, empty), "atc")
	if !ok || f.Level != Warn {
		t.Error("with no codes registered a blank code should be a warning")
	}
}

func TestCheckRefusesACodeThatContradictsTheRegistration(t *testing.T) {
	// A non-VAT business cannot issue under a code registered against a VAT
	// sale, and vice versa.
	c := checkerFor(nonVATSeller())
	if _, err := c.Catalog.Put(ATC{Code: "VV100", Describes: "VATable services", Treatment: VATable}); err != nil {
		t.Fatal(err)
	}
	draft := soundInvoice()
	draft.ATC = "VV100"
	draft.Lines[0].Treatment = PercentageTax
	f, ok := findingFor(Check(draft, c), "atc")
	if !ok || f.Level != Fix {
		t.Fatal("a VAT code on a non-VAT document should block")
	}
}

func TestCheckBuyerDetailsFollowTheThreshold(t *testing.T) {
	seller := vatSeller()
	seller.BuyerDetailsThreshold = 100000 // ₱1,000
	c := checkerFor(seller)

	small := soundInvoice()
	small.Lines = []Line{{Description: "One-off advice", Qty: QtyOne, UnitPrice: 50000, Treatment: VATable}}
	small.Buyer = Buyer{}
	findings := Check(small, c)
	if f, ok := findingFor(findings, "buyer.name"); !ok || f.Level != Warn {
		t.Error("below the threshold a missing customer name is a warning")
	}
	if _, ok := findingFor(findings, "buyer.tin"); ok {
		t.Error("below the threshold the customer's TIN is not demanded")
	}

	large := soundInvoice()
	large.Buyer = Buyer{}
	findings = Check(large, c)
	for _, field := range []string{"buyer.name", "buyer.address", "buyer.tin"} {
		if f, ok := findingFor(findings, field); !ok || f.Level != Fix {
			t.Errorf("above the threshold %s should block", field)
		}
	}

	// A VAT-registered customer pulls the details in whatever the amount.
	vatBuyer := small
	vatBuyer.Buyer = Buyer{VATRegistered: true}
	if f, ok := findingFor(Check(vatBuyer, c), "buyer.tin"); !ok || f.Level != Fix {
		t.Error("a VAT-registered customer's TIN is required whatever the amount")
	}

	badTIN := soundInvoice()
	badTIN.Buyer.TIN = "12345"
	if f, ok := findingFor(Check(badTIN, c), "buyer.tin"); !ok || f.Level != Fix {
		t.Error("a customer TIN of the wrong length should block")
	}
}

func TestCheckLinesMustCarryWhatTheCodePutsOnTheFace(t *testing.T) {
	c := checkerFor(vatSeller())

	empty := soundInvoice()
	empty.Lines = nil
	if f, ok := findingFor(Check(empty, c), "lines"); !ok || f.Level != Fix {
		t.Error("an invoice with no lines should block")
	}

	thin := soundInvoice()
	thin.Lines = []Line{{Description: "", Qty: 0, UnitPrice: -100, Treatment: VATable}}
	findings := Check(thin, c)
	for _, field := range []string{"lines.0.description", "lines.0.qty", "lines.0.unitPrice"} {
		if f, ok := findingFor(findings, field); !ok || f.Level != Fix {
			t.Errorf("%s should block", field)
		}
	}
	if f, _ := findingFor(findings, "lines.0.unitPrice"); !strings.Contains(f.Message, "new document") {
		t.Error("a negative line should say corrections are new documents")
	}
}

func TestCheckTreatmentMustMatchTheRegistration(t *testing.T) {
	vat := checkerFor(vatSeller())
	draft := soundInvoice()
	draft.Lines[0].Treatment = PercentageTax
	if f, ok := findingFor(Check(draft, vat), "lines.0.treatment"); !ok || f.Level != Fix {
		t.Error("a non-VAT line on a VAT-registered seller's invoice should block")
	}

	plain := checkerFor(nonVATSeller())
	draft = soundInvoice()
	draft.ATC = "ZZ100"
	draft.Lines[0].Treatment = VATable
	if f, ok := findingFor(Check(draft, plain), "lines.0.treatment"); !ok || f.Level != Fix {
		t.Error("a VATable line on a non-VAT seller's invoice should block")
	}

	zero := soundInvoice()
	zero.Lines[0].Treatment = ZeroRated
	if f, ok := findingFor(Check(zero, vat), "lines.0.treatment"); !ok || f.Level != Warn {
		t.Error("a zero-rated line should carry a warning to state the ground")
	}
}

func TestCheckNonVATInvoiceCarriesThePercentageTaxNote(t *testing.T) {
	findings := Check(soundInvoiceNonVAT(), checkerFor(nonVATSeller()))
	f, ok := findingFor(findings, "totals")
	if !ok || f.Level != Note {
		t.Fatal("a non-VAT invoice should note where the percentage tax comes in")
	}
	if !strings.Contains(f.Message, VerifyNote) {
		t.Error("the note should carry the verify instruction")
	}
}

func soundInvoiceNonVAT() Draft {
	d := soundInvoice()
	d.Lines[0].Treatment = PercentageTax
	return d
}

func TestCheckReceipt(t *testing.T) {
	c := checkerFor(vatSeller())
	c.InvoiceLive = map[int64]bool{1: true, 2: false}
	c.Outstanding = map[int64]Money{1: 100000, 2: 50000}

	none := Draft{Kind: Receipt, Date: MustParseDate("2026-06-30"), ATC: "ZZ100"}
	if f, ok := findingFor(Check(none, c), "appliedTo"); !ok || f.Level != Fix {
		t.Error("a receipt that names no invoice should block")
	}

	over := Draft{Kind: Receipt, Date: MustParseDate("2026-06-30"), ATC: "ZZ100",
		AppliedTo: []Application{{InvoiceNumber: 1, Amount: 150000}}, PaymentMeans: "bank transfer"}
	f, ok := findingFor(Check(over, c), "appliedTo.0")
	if !ok || f.Level != Fix {
		t.Fatal("applying more than the invoice has open should block")
	}
	if !strings.Contains(f.Message, "cannot settle more") {
		t.Errorf("the message should say why: %q", f.Message)
	}

	cancelled := Draft{Kind: Receipt, Date: MustParseDate("2026-06-30"), ATC: "ZZ100",
		AppliedTo: []Application{{InvoiceNumber: 2, Amount: 1000}}, PaymentMeans: "cash"}
	if f, ok := findingFor(Check(cancelled, c), "appliedTo.0"); !ok || f.Level != Fix {
		t.Error("a receipt against a cancelled invoice should block")
	}

	unknown := Draft{Kind: Receipt, Date: MustParseDate("2026-06-30"), ATC: "ZZ100",
		AppliedTo: []Application{{InvoiceNumber: 99, Amount: 1000}}, PaymentMeans: "cash"}
	if f, ok := findingFor(Check(unknown, c), "appliedTo.0"); !ok || f.Level != Fix {
		t.Error("a receipt against an invoice that does not exist should block")
	}

	twice := Draft{Kind: Receipt, Date: MustParseDate("2026-06-30"), ATC: "ZZ100", PaymentMeans: "cash",
		AppliedTo: []Application{{InvoiceNumber: 1, Amount: 1000}, {InvoiceNumber: 1, Amount: 1000}}}
	if f, ok := findingFor(Check(twice, c), "appliedTo.1"); !ok || f.Level != Fix {
		t.Error("naming the same invoice twice should block")
	}

	nothing := Draft{Kind: Receipt, Date: MustParseDate("2026-06-30"), ATC: "ZZ100", PaymentMeans: "cash",
		AppliedTo: []Application{{InvoiceNumber: 1, Amount: 0}}}
	if f, ok := findingFor(Check(nothing, c), "appliedTo.0"); !ok || f.Level != Fix {
		t.Error("applying nothing should block")
	}

	tooMuchWithheld := Draft{Kind: Receipt, Date: MustParseDate("2026-06-30"), ATC: "ZZ100", PaymentMeans: "cash",
		AppliedTo: []Application{{InvoiceNumber: 1, Amount: 100000}}, TaxWithheld: 200000}
	if f, ok := findingFor(Check(tooMuchWithheld, c), "taxWithheld"); !ok || f.Level != Fix {
		t.Error("withholding more than the receipt settles should block")
	}

	good := Draft{Kind: Receipt, Date: MustParseDate("2026-06-30"), ATC: "ZZ100", PaymentMeans: "bank transfer",
		AppliedTo: []Application{{InvoiceNumber: 1, Amount: 100000}}, TaxWithheld: 10000}
	findings := Check(good, c)
	if Blocking(findings) {
		t.Fatalf("a sound receipt should not be blocked: %s", FirstFix(findings))
	}
	if f, ok := findingFor(findings, "taxWithheld"); !ok || f.Level != Note || !strings.Contains(f.Message, "2307") {
		t.Error("a receipt with withholding should note the customer's certificate")
	}

	silent := good
	silent.PaymentMeans = ""
	if f, ok := findingFor(Check(silent, c), "paymentMeans"); !ok || f.Level != Warn {
		t.Error("a receipt that does not say how the money came in should warn")
	}
}

func TestFindingsAreSortedWorstFirst(t *testing.T) {
	findings := []Finding{{Level: Note}, {Level: Warn}, {Level: Fix}, {Level: Warn}}
	sortFindings(findings)
	if findings[0].Level != Fix || findings[1].Level != Warn || findings[3].Level != Note {
		t.Fatalf("sortFindings gave %+v", findings)
	}
}
