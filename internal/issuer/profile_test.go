package issuer

import "testing"

func TestValidateTIN(t *testing.T) {
	for _, ok := range []string{"123-456-789", "123456789", "123-456-789-0000", "1234567890000", "123456789000"} {
		if err := ValidateTIN(ok); err != nil {
			t.Errorf("ValidateTIN(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "12345", "12345678", "1234567890123456"} {
		if err := ValidateTIN(bad); err == nil {
			t.Errorf("ValidateTIN(%q) should have failed", bad)
		}
	}
}

func TestFormatTIN(t *testing.T) {
	cases := map[string]string{
		"123456789":     "123-456-789",
		"1234567890000": "123-456-789-0000",
		"123-456-789":   "123-456-789",
		"1234":          "1234",
	}
	for in, want := range cases {
		if got := FormatTIN(in); got != want {
			t.Errorf("FormatTIN(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSellerValidateAndTINWithBranch(t *testing.T) {
	seller := NewSeller()
	if err := seller.Validate(); err == nil {
		t.Fatal("an unconfigured seller should not validate")
	}
	seller.RegisteredName = "Reyes Consulting Services"
	seller.TIN = "123-456-789"
	seller.BranchCode = "00000"
	seller.Address = "12 Mabini Street, Quezon City"
	if err := seller.Validate(); err != nil {
		t.Fatalf("a configured seller should validate: %v", err)
	}
	seller = seller.Normalise()
	if got := seller.TINWithBranch(); got != "123456789-00000" {
		t.Errorf("TINWithBranch = %q", got)
	}
	seller.VATRate = 0
	if err := seller.Validate(); err == nil {
		t.Error("a zero VAT rate should be refused")
	}
	seller = seller.Normalise()
	if seller.VATRate != DefaultVATRate {
		t.Errorf("Normalise should put a cleared rate back, got %s", seller.VATRate)
	}
}

func TestDefaultTreatmentFollowsRegistration(t *testing.T) {
	seller := NewSeller()
	if got := seller.DefaultTreatment(); got != PercentageTax {
		t.Errorf("a non-VAT seller's ordinary sale should be %s, got %s", PercentageTax, got)
	}
	seller.VATRegistered = true
	if got := seller.DefaultTreatment(); got != VATable {
		t.Errorf("a VAT-registered seller's ordinary sale should be %s, got %s", VATable, got)
	}
}

func TestATCValidate(t *testing.T) {
	good := ATC{Code: "xx010", Describes: "Professional fees", Treatment: PercentageTax}
	if err := good.Validate(); err != nil {
		t.Fatalf("a well-shaped code should validate: %v", err)
	}
	bad := []ATC{
		{Code: "", Describes: "x", Treatment: VATable},
		{Code: "010", Describes: "x", Treatment: VATable},
		{Code: "ABCDE010", Describes: "x", Treatment: VATable},
		{Code: "AB1", Describes: "x", Treatment: VATable},
		{Code: "AB010!", Describes: "x", Treatment: VATable},
		{Code: "AB010", Describes: "", Treatment: VATable},
		{Code: "AB010", Describes: "x", Treatment: "made-up"},
	}
	for _, entry := range bad {
		if err := entry.Validate(); err == nil {
			t.Errorf("%+v should have been refused", entry)
		}
	}
}

func TestCatalogIsCaseFoldedAndSorted(t *testing.T) {
	catalog := Catalog{}
	if _, err := catalog.Put(ATC{Code: " vb010 ", Describes: "Services", Treatment: VATable}); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Put(ATC{Code: "PT111", Describes: "Percentage tax", Treatment: PercentageTax}); err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.Find("vb010"); !ok {
		t.Fatal("a code should be found however it was typed")
	}
	sorted := catalog.Sorted()
	if len(sorted) != 2 || sorted[0].Code != "PT111" || sorted[1].Code != "VB010" {
		t.Fatalf("Sorted gave %+v", sorted)
	}
	if got := catalog.ForTreatment(VATable); len(got) != 1 || got[0].Code != "VB010" {
		t.Fatalf("ForTreatment gave %+v", got)
	}
	if _, err := catalog.Put(ATC{Code: "!!", Describes: "x", Treatment: VATable}); err == nil {
		t.Fatal("a bad code should not reach the catalog")
	}
}

func TestATCShipsEmpty(t *testing.T) {
	// This tool asserts no Alphanumeric Tax Code of its own. The codes a
	// business is registered for are printed on its own Certificate of
	// Registration, and a wrong code on a document is worse than a blank one.
	if len(New().ATCs) != 0 {
		t.Fatal("a new register should carry no codes")
	}
}

func TestAccountsNormaliseFillsClearedTitles(t *testing.T) {
	got := Accounts{Receivable: "Trade receivables"}.Normalise()
	if got.Receivable != "Trade receivables" {
		t.Error("a title the user set should be kept")
	}
	if got.ServiceIncome == "" || got.OutputVAT == "" || got.Cash == "" || got.Withholding == "" {
		t.Errorf("a cleared title should be filled, got %+v", got)
	}
}

func TestTaxTypeParsing(t *testing.T) {
	for _, t2 := range AllTaxTypes() {
		parsed, err := ParseTaxType(string(t2))
		if err != nil || parsed != t2 {
			t.Errorf("ParseTaxType(%q) = %q, %v", t2, parsed, err)
		}
		if t2.Label() == "" {
			t.Errorf("%q has no label", t2)
		}
	}
	if _, err := ParseTaxType("sales tax"); err == nil {
		t.Error("an unknown treatment should be refused")
	}
	if PercentageTax.VATTreatment() {
		t.Error("a non-VAT sale is not a VAT treatment")
	}
	for _, t2 := range []TaxType{VATable, ZeroRated, VATExempt} {
		if !t2.VATTreatment() {
			t.Errorf("%q is a VAT treatment", t2)
		}
	}
}
