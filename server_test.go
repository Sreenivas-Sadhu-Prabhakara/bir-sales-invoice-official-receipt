package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/bir-sales-invoice-official-receipt/internal/issuer"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "register.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><title>test</title>")}}
	return NewServer(store, fs.FS(ui)), store
}

// configured is a server ready to issue, set up through the API rather than
// behind its back, so the handlers are exercised on the way in.
func configuredServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	server, store := newTestServer(t)

	seller := sellerFixture()
	do(t, server, "PUT", "/api/profile", map[string]any{"seller": seller}, http.StatusOK)
	do(t, server, "PUT", "/api/atc", issuer.ATC{Code: "ZZ100", Describes: "Sale of services as registered",
		Treatment: issuer.VATable}, http.StatusOK)
	do(t, server, "PUT", "/api/series", issuer.Series{Kind: issuer.Invoice, Title: "SERVICE INVOICE",
		Prefix: "SI", First: 1, Last: 50}, http.StatusOK)
	do(t, server, "PUT", "/api/series", issuer.Series{Kind: issuer.Receipt, Title: "OFFICIAL RECEIPT",
		Prefix: "OR", First: 1, Last: 50}, http.StatusOK)
	return server, store
}

func do(t *testing.T, server *Server, method, path string, body any, wantStatus int) []byte {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	request := httptest.NewRequest(method, path, reader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, request)
	if recorder.Code != wantStatus {
		t.Fatalf("%s %s returned %d, want %d: %s", method, path, recorder.Code, wantStatus, recorder.Body.String())
	}
	return recorder.Body.Bytes()
}

func invoiceDraft() map[string]any {
	return map[string]any{
		"kind": "invoice",
		"date": issuer.Today().String(),
		"atc":  "ZZ100",
		"buyer": map[string]any{
			"name": "Acme Trading Corporation", "businessStyle": "Acme",
			"tin": "987654321", "address": "5 Rizal Avenue, Makati",
		},
		"lines": []map[string]any{
			{"description": "Monthly retainer", "qty": "1", "unitPrice": "25000.00", "treatment": "vatable"},
		},
	}
}

func TestServerSetsItsHeadersAndServesTheInterface(t *testing.T) {
	server, _ := newTestServer(t)
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("the interface returned %d", recorder.Code)
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := recorder.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestStateBeforeAnythingIsConfigured(t *testing.T) {
	server, _ := newTestServer(t)
	var state stateResponse
	if err := json.Unmarshal(do(t, server, "GET", "/api/state", nil, http.StatusOK), &state); err != nil {
		t.Fatal(err)
	}
	if state.Configured {
		t.Error("an empty register is not configured")
	}
	if len(state.ATCs) != 0 {
		t.Error("this tool ships no tax codes of its own")
	}
	if len(state.Next) != 2 {
		t.Fatalf("both documents should be reported, got %d", len(state.Next))
	}
	for _, next := range state.Next {
		if next.Problem == "" {
			t.Errorf("with no series registered, %s should report why it cannot issue", next.Kind)
		}
	}
	if state.Defaults.VerifyNote == "" || state.Defaults.VATRate != issuer.DefaultVATRate {
		t.Errorf("the defaults did not come through: %+v", state.Defaults)
	}
	if len(state.Treatments) != 4 || len(state.Kinds) != 2 {
		t.Error("the interface needs the treatments and the kinds to build its menus")
	}
}

func TestProfileValidationCarriesThroughTheAPI(t *testing.T) {
	server, _ := newTestServer(t)
	do(t, server, "PUT", "/api/profile", map[string]any{
		"seller": map[string]any{"registeredName": "", "tin": "123", "address": ""},
	}, http.StatusBadRequest)

	body := do(t, server, "PUT", "/api/profile", map[string]any{"seller": sellerFixture()}, http.StatusOK)
	var state stateResponse
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatal(err)
	}
	if !state.Configured {
		t.Fatal("the register should now be configured")
	}
	if state.SellerTIN != "123-456-789" {
		t.Errorf("the formatted TIN came back as %q", state.SellerTIN)
	}
}

func TestVATStatusCannotBeFlippedOnceDocumentsHaveGoneOut(t *testing.T) {
	server, _ := configuredServer(t)
	do(t, server, "POST", "/api/issue", invoiceDraft(), http.StatusOK)

	seller := sellerFixture()
	seller.VATRegistered = false
	body := do(t, server, "PUT", "/api/profile", map[string]any{"seller": seller}, http.StatusBadRequest)
	if !strings.Contains(string(body), "new data file") {
		t.Errorf("the refusal should say what to do instead: %s", body)
	}
}

func TestReviewSpendsNothing(t *testing.T) {
	server, store := configuredServer(t)
	var review issuer.Review
	if err := json.Unmarshal(do(t, server, "POST", "/api/review", invoiceDraft(), http.StatusOK), &review); err != nil {
		t.Fatal(err)
	}
	if review.Blocked {
		t.Fatalf("a sound draft should not be blocked: %+v", review.Findings)
	}
	if review.NextLabel != "SI-01" || review.Totals.Total != 2800000 {
		t.Fatalf("the dry run gave %s at %s", review.NextLabel, review.Totals.Total)
	}
	store.Read(func(r *issuer.Register) {
		if len(r.Documents) != 0 {
			t.Fatal("a dry run must not spend a number")
		}
	})
	do(t, server, "POST", "/api/review", map[string]any{"kind": "memo"}, http.StatusBadRequest)
}

func TestIssueCancelAndSpoilThroughTheAPI(t *testing.T) {
	server, _ := configuredServer(t)

	var invoice issuer.Document
	if err := json.Unmarshal(do(t, server, "POST", "/api/issue", invoiceDraft(), http.StatusOK), &invoice); err != nil {
		t.Fatal(err)
	}
	if invoice.Label != "SI-01" || invoice.Totals.Total != 2800000 {
		t.Fatalf("the invoice came back as %s at %s", invoice.Label, invoice.Totals.Total)
	}

	// A receipt against it.
	receiptDraft := map[string]any{
		"kind": "receipt", "date": issuer.Today().String(), "atc": "ZZ100",
		"buyer":        map[string]any{"name": "Acme Trading Corporation", "tin": "987654321", "address": "5 Rizal Avenue, Makati"},
		"appliedTo":    []map[string]any{{"invoiceNumber": invoice.Number, "amount": "28000.00"}},
		"taxWithheld":  "2500.00",
		"paymentMeans": "bank transfer",
	}
	var receipt issuer.Document
	if err := json.Unmarshal(do(t, server, "POST", "/api/issue", receiptDraft, http.StatusOK), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.CashReceived != 2550000 {
		t.Errorf("cash received = %s, want 25500.00", receipt.CashReceived)
	}

	// The invoice is settled, so nothing is outstanding.
	var open []issuer.OpenInvoice
	if err := json.Unmarshal(do(t, server, "GET", "/api/outstanding", nil, http.StatusOK), &open); err != nil {
		t.Fatal(err)
	}
	if len(open) != 0 {
		t.Fatalf("nothing should be outstanding, got %+v", open)
	}

	// The invoice cannot be cancelled while the receipt stands.
	do(t, server, "POST", "/api/cancel", lifecycleRequest{Kind: issuer.Invoice, Number: invoice.Number,
		Reason: "disputed"}, http.StatusBadRequest)
	do(t, server, "POST", "/api/cancel", lifecycleRequest{Kind: issuer.Receipt, Number: receipt.Number,
		Reason: "posted to the wrong invoice"}, http.StatusOK)
	do(t, server, "POST", "/api/cancel", lifecycleRequest{Kind: issuer.Invoice, Number: invoice.Number,
		Reason: "disputed"}, http.StatusOK)

	// A spoiled number, and the same number refused twice.
	do(t, server, "POST", "/api/spoil", lifecycleRequest{Kind: issuer.Invoice, Number: 2,
		Reason: "printer jammed"}, http.StatusOK)
	do(t, server, "POST", "/api/spoil", lifecycleRequest{Kind: issuer.Invoice, Number: 2,
		Reason: "again"}, http.StatusBadRequest)
	do(t, server, "POST", "/api/cancel", lifecycleRequest{Kind: "memo", Number: 1, Reason: "x"}, http.StatusBadRequest)
}

func TestIssueRefusesABlockedDraft(t *testing.T) {
	server, store := configuredServer(t)
	draft := invoiceDraft()
	draft["atc"] = "QQ999"
	do(t, server, "POST", "/api/issue", draft, http.StatusBadRequest)
	store.Read(func(r *issuer.Register) {
		if len(r.Documents) != 0 {
			t.Fatal("a refused draft must not spend a number")
		}
	})
}

func TestBodyIsStrictAboutFieldsItDoesNotKnow(t *testing.T) {
	server, _ := configuredServer(t)
	draft := invoiceDraft()
	draft["discount"] = "500.00" // there is no such field, and silently ignoring it would be worse
	do(t, server, "POST", "/api/issue", draft, http.StatusBadRequest)
}

func TestATCLifecycle(t *testing.T) {
	server, _ := configuredServer(t)
	do(t, server, "PUT", "/api/atc", issuer.ATC{Code: "!!", Describes: "x", Treatment: issuer.VATable}, http.StatusBadRequest)
	do(t, server, "DELETE", "/api/atc?code=", nil, http.StatusBadRequest)
	do(t, server, "DELETE", "/api/atc?code=NOPE99", nil, http.StatusBadRequest)

	// A code used on a document stays.
	do(t, server, "POST", "/api/issue", invoiceDraft(), http.StatusOK)
	body := do(t, server, "DELETE", "/api/atc?code=ZZ100", nil, http.StatusBadRequest)
	if !strings.Contains(string(body), "SI-01") {
		t.Errorf("the refusal should name the document: %s", body)
	}

	// An unused one goes.
	do(t, server, "PUT", "/api/atc", issuer.ATC{Code: "ZZ200", Describes: "Unused", Treatment: issuer.VATable}, http.StatusOK)
	do(t, server, "DELETE", "/api/atc?code=zz200", nil, http.StatusOK)
}

func TestSeriesLifecycle(t *testing.T) {
	server, _ := configuredServer(t)
	do(t, server, "PUT", "/api/series", issuer.Series{Kind: issuer.Invoice, Title: "SERVICE INVOICE",
		Prefix: "SI", First: 25, Last: 80}, http.StatusBadRequest) // overlaps
	do(t, server, "DELETE", "/api/series?id=", nil, http.StatusBadRequest)
	do(t, server, "DELETE", "/api/series?id=nope", nil, http.StatusBadRequest)
	do(t, server, "DELETE", "/api/series?id=receipt:OR:1-50", nil, http.StatusOK)
}

func TestBooksAndExports(t *testing.T) {
	server, _ := configuredServer(t)
	do(t, server, "POST", "/api/issue", invoiceDraft(), http.StatusOK)

	var books booksResponse
	if err := json.Unmarshal(do(t, server, "GET", "/api/books", nil, http.StatusOK), &books); err != nil {
		t.Fatal(err)
	}
	if !books.Period.TrialBalance.Balanced {
		t.Fatal("the books should balance")
	}
	if len(books.Postings) != 3 {
		t.Fatalf("one invoice posts three lines, got %d", len(books.Postings))
	}
	if books.Period.SalesBook != issuer.SalesJournal {
		t.Errorf("a VAT-registered business posts to the %s", issuer.SalesJournal.Label())
	}

	for _, path := range []string{
		"/api/books/sales-journal.csv", "/api/books/cash-receipts-book.csv", "/api/books/general-journal.csv",
	} {
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s returned %d", path, recorder.Code)
		}
		if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
			t.Errorf("%s served %q", path, got)
		}
		if !strings.Contains(recorder.Header().Get("Content-Disposition"), "attachment") {
			t.Errorf("%s should download", path)
		}
		if !strings.Contains(recorder.Body.String(), "TOTAL") {
			t.Errorf("%s should foot:\n%s", path, recorder.Body.String())
		}
	}
}

func TestBooksWindowIsValidated(t *testing.T) {
	server, _ := configuredServer(t)
	do(t, server, "GET", "/api/books?from=2026-12-01&to=2026-01-01", nil, http.StatusBadRequest)
	do(t, server, "GET", "/api/books?from=not-a-date", nil, http.StatusBadRequest)
	do(t, server, "GET", "/api/books?to=rubbish", nil, http.StatusBadRequest)
	do(t, server, "GET", "/api/books?from=2026-01-01&to=2026-12-31", nil, http.StatusOK)
	do(t, server, "GET", "/api/books/sales-journal.csv?from=bad", nil, http.StatusBadRequest)
}

func TestStateReportsTheControlSheet(t *testing.T) {
	server, _ := configuredServer(t)
	do(t, server, "POST", "/api/issue", invoiceDraft(), http.StatusOK)

	var state stateResponse
	if err := json.Unmarshal(do(t, server, "GET", "/api/state", nil, http.StatusOK), &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Series) != 2 {
		t.Fatalf("two series were registered, got %d", len(state.Series))
	}
	if len(state.Documents) != 1 {
		t.Fatalf("one document was issued, got %d", len(state.Documents))
	}
	for _, next := range state.Next {
		if next.Kind == issuer.Invoice {
			if next.Number != 2 || next.Label != "SI-02" {
				t.Errorf("the next invoice should be SI-02, got %s", next.Label)
			}
			if next.Heading != "SERVICE INVOICE (VAT-REGISTERED)" {
				t.Errorf("heading = %q", next.Heading)
			}
		}
	}
}
