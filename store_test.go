package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/bir-sales-invoice-official-receipt/internal/issuer"
)

func TestOpenStoreWithNoFileLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("opening a register should not create the file")
	}
	var seller issuer.Seller
	store.Read(func(r *issuer.Register) { seller = r.Seller })
	if seller.VATRate != issuer.DefaultVATRate {
		t.Errorf("a new register should start with the default rate, got %s", seller.VATRate)
	}
	if !strings.HasSuffix(store.Path(), "register.json") {
		t.Errorf("Path = %q", store.Path())
	}
}

func TestWriteIsAtomicAndOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *issuer.Register) error {
		r.Seller.RegisteredName = "Reyes Consulting Services"
		r.Seller.TIN = "123456789"
		r.Seller.Address = "12 Mabini Street, Quezon City"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the data file is %v, want owner-only 0600", mode)
	}
	// No temporary file should be left beside it.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the directory holds %d files, want just the register", len(entries))
	}
}

func TestWriteSavesNothingWhenTheEditFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	err = store.Write(func(r *issuer.Register) error {
		r.Seller.RegisteredName = "half an edit"
		return os.ErrInvalid
	})
	if err == nil {
		t.Fatal("the error should have come back")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a failed edit should not have written the file")
	}
}

func TestOpenStoreReadsBackWhatItWrote(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *issuer.Register) error {
		r.Seller = sellerFixture()
		if _, err := r.ATCs.Put(issuer.ATC{Code: "ZZ100", Describes: "Services", Treatment: issuer.VATable}); err != nil {
			return err
		}
		if _, err := r.PutSeries(issuer.Series{Kind: issuer.Invoice, Title: "SERVICE INVOICE",
			Prefix: "SI", First: 1, Last: 50}); err != nil {
			return err
		}
		_, err := r.Issue(issuer.Draft{Kind: issuer.Invoice, Date: issuer.Today(), ATC: "ZZ100",
			Buyer: issuer.Buyer{Name: "Acme", TIN: "987654321", Address: "Makati"},
			Lines: []issuer.Line{{Description: "Fee", Qty: issuer.QtyOne, UnitPrice: 1000000, Treatment: issuer.VATable}}},
			issuer.Today())
		return err
	}); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(r *issuer.Register) {
		if len(r.Documents) != 1 {
			t.Fatalf("the document did not survive the round trip: %+v", r.Documents)
		}
		// Money must come back as the same centavos it went out as.
		if r.Documents[0].Totals.Total != 1120000 {
			t.Errorf("the total came back as %s", r.Documents[0].Totals.Total)
		}
		if r.Documents[0].Label != "SI-01" {
			t.Errorf("the label came back as %q", r.Documents[0].Label)
		}
	})
}

func TestOpenStoreRefusesRubbish(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "register.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a data file that is not JSON should be refused, not silently replaced")
	}

	empty := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(empty); err != nil {
		t.Fatalf("an empty file is an empty register, not an error: %v", err)
	}
}

func TestStoredFileHoldsMoneyAsStrings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *issuer.Register) error {
		r.Seller = sellerFixture()
		r.Seller.BuyerDetailsThreshold = 123456
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var probe struct {
		Seller struct {
			BuyerDetailsThreshold json.RawMessage `json:"buyerDetailsThreshold"`
		} `json:"seller"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		t.Fatal(err)
	}
	if string(probe.Seller.BuyerDetailsThreshold) != `"1234.56"` {
		t.Errorf("money is stored as %s; it must be a string so no parser turns it into a float",
			probe.Seller.BuyerDetailsThreshold)
	}
}

func sellerFixture() issuer.Seller {
	s := issuer.NewSeller()
	s.RegisteredName = "Reyes Consulting Services Inc."
	s.BusinessStyle = "Reyes Consulting"
	s.TIN = "123456789"
	s.BranchCode = "00000"
	s.Address = "12 Mabini Street, Quezon City"
	s.VATRegistered = true
	return s.Normalise()
}
