package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/bir-sales-invoice-official-receipt/internal/issuer"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large: the biggest thing it posts is an invoice with its lines.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's customers and their taxpayer numbers.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/outstanding", s.handleOutstanding)
	s.mux.HandleFunc("GET /api/books", s.handleBooks)
	s.mux.HandleFunc("GET /api/books/sales-journal.csv", s.handleSalesCSV)
	s.mux.HandleFunc("GET /api/books/cash-receipts-book.csv", s.handleCashCSV)
	s.mux.HandleFunc("GET /api/books/general-journal.csv", s.handleJournalCSV)

	s.mux.HandleFunc("POST /api/review", s.handleReview)
	s.mux.HandleFunc("POST /api/issue", s.handleIssue)
	s.mux.HandleFunc("POST /api/cancel", s.handleCancel)
	s.mux.HandleFunc("POST /api/spoil", s.handleSpoil)

	s.mux.HandleFunc("PUT /api/profile", s.handlePutProfile)
	s.mux.HandleFunc("PUT /api/atc", s.handlePutATC)
	s.mux.HandleFunc("DELETE /api/atc", s.handleDeleteATC)
	s.mux.HandleFunc("PUT /api/series", s.handlePutSeries)
	s.mux.HandleFunc("DELETE /api/series", s.handleDeleteSeries)
}

// ---------- reads ----------

type nextInfo struct {
	Kind     issuer.Kind `json:"kind"`
	Number   int64       `json:"number"`
	Label    string      `json:"label"`
	Title    string      `json:"title"`
	Heading  string      `json:"heading"`
	SeriesID string      `json:"seriesId"`
	Problem  string      `json:"problem,omitempty"`
}

type defaultsInfo struct {
	VATRate               issuer.Rate     `json:"vatRate"`
	PercentageTaxRate     issuer.Rate     `json:"percentageTaxRate"`
	VATThreshold          issuer.Money    `json:"vatThreshold"`
	BuyerDetailsThreshold issuer.Money    `json:"buyerDetailsThreshold"`
	WithholdingRate       issuer.Rate     `json:"withholdingRate"`
	LowSerialsWarning     int             `json:"lowSerialsWarning"`
	VerifyNote            string          `json:"verifyNote"`
	Accounts              issuer.Accounts `json:"accounts"`
}

type treatmentInfo struct {
	Code  issuer.TaxType `json:"code"`
	Label string         `json:"label"`
}

type kindInfo struct {
	Code         issuer.Kind `json:"code"`
	Label        string      `json:"label"`
	DefaultTitle string      `json:"defaultTitle"`
}

type stateResponse struct {
	Today      issuer.Date          `json:"today"`
	DataFile   string               `json:"dataFile"`
	Seller     issuer.Seller        `json:"seller"`
	SellerTIN  string               `json:"sellerTINFormatted"`
	Accounts   issuer.Accounts      `json:"accounts"`
	ATCs       []issuer.ATC         `json:"atcs"`
	Series     []issuer.SeriesState `json:"series"`
	Documents  []issuer.Document    `json:"documents"`
	Next       []nextInfo           `json:"next"`
	SalesBook  issuer.Book          `json:"salesBook"`
	Treatments []treatmentInfo      `json:"treatments"`
	Kinds      []kindInfo           `json:"kinds"`
	Defaults   defaultsInfo         `json:"defaults"`
	Configured bool                 `json:"configured"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := issuer.Today()
	out := stateResponse{
		Today:     today,
		DataFile:  s.store.Path(),
		ATCs:      []issuer.ATC{},
		Series:    []issuer.SeriesState{},
		Documents: []issuer.Document{},
		Next:      []nextInfo{},
		Defaults: defaultsInfo{
			VATRate:               issuer.DefaultVATRate,
			PercentageTaxRate:     issuer.DefaultPercentageTaxRate,
			VATThreshold:          issuer.DefaultVATThreshold,
			BuyerDetailsThreshold: issuer.DefaultBuyerDetailsThreshold,
			WithholdingRate:       issuer.DefaultWithholdingRate,
			LowSerialsWarning:     issuer.LowSerialsWarning,
			VerifyNote:            issuer.VerifyNote,
			Accounts:              issuer.DefaultAccounts(),
		},
	}
	for _, t := range issuer.AllTaxTypes() {
		out.Treatments = append(out.Treatments, treatmentInfo{Code: t, Label: t.Label()})
	}
	for _, k := range issuer.AllKinds() {
		out.Kinds = append(out.Kinds, kindInfo{Code: k, Label: k.Label(), DefaultTitle: k.DefaultTitle()})
	}

	s.store.Read(func(register *issuer.Register) {
		out.Seller = register.Seller
		out.SellerTIN = issuer.FormatTIN(register.Seller.TIN)
		out.Accounts = register.Accounts
		out.ATCs = append(out.ATCs, register.ATCs.Sorted()...)
		out.Series = append(out.Series, register.SeriesStates(today)...)
		out.Documents = append(out.Documents, register.Documents...)
		out.SalesBook = register.SalesBook()
		out.Configured = register.Seller.Validate() == nil
		for _, kind := range issuer.AllKinds() {
			info := nextInfo{Kind: kind}
			series, number, err := register.NextNumber(kind, today)
			if err != nil {
				info.Problem = err.Error()
			} else {
				info.Number, info.Label = number, series.Format(number)
				info.Title, info.SeriesID = series.Title, series.ID
				info.Heading = issuer.Heading(series.Title, register.Seller)
			}
			out.Next = append(out.Next, info)
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleOutstanding(w http.ResponseWriter, r *http.Request) {
	out := []issuer.OpenInvoice{}
	s.store.Read(func(register *issuer.Register) {
		out = append(out, register.Outstanding()...)
	})
	writeJSON(w, http.StatusOK, out)
}

type booksResponse struct {
	Period   issuer.Period    `json:"period"`
	Postings []issuer.Posting `json:"postings"`
}

func (s *Server) handleBooks(w http.ResponseWriter, r *http.Request) {
	from, to, err := windowParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := booksResponse{Postings: []issuer.Posting{}}
	s.store.Read(func(register *issuer.Register) {
		out.Period = register.Summarise(from, to)
		out.Postings = append(out.Postings, register.Postings(from, to)...)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSalesCSV(w http.ResponseWriter, r *http.Request) {
	s.writeCSV(w, r, "sales-journal.csv", func(register *issuer.Register, from, to issuer.Date) error {
		return register.WriteSalesJournalCSV(w, from, to)
	})
}

func (s *Server) handleCashCSV(w http.ResponseWriter, r *http.Request) {
	s.writeCSV(w, r, "cash-receipts-book.csv", func(register *issuer.Register, from, to issuer.Date) error {
		return register.WriteCashReceiptsCSV(w, from, to)
	})
}

func (s *Server) handleJournalCSV(w http.ResponseWriter, r *http.Request) {
	s.writeCSV(w, r, "general-journal.csv", func(register *issuer.Register, from, to issuer.Date) error {
		return register.WriteGeneralJournalCSV(w, from, to)
	})
}

func (s *Server) writeCSV(w http.ResponseWriter, r *http.Request, filename string,
	write func(*issuer.Register, issuer.Date, issuer.Date) error) {
	from, to, err := windowParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the owner simply downloads it again.
	s.store.Read(func(register *issuer.Register) {
		_ = write(register, from, to)
	})
}

// ---------- writes ----------

func (s *Server) handleReview(w http.ResponseWriter, r *http.Request) {
	var draft issuer.Draft
	if err := decodeBody(r, &draft); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if _, err := issuer.ParseKind(string(draft.Kind)); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out issuer.Review
	s.store.Read(func(register *issuer.Register) {
		out = register.ReviewDraft(draft, issuer.Today())
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleIssue(w http.ResponseWriter, r *http.Request) {
	var draft issuer.Draft
	if err := decodeBody(r, &draft); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var issued issuer.Document
	if err := s.store.Write(func(register *issuer.Register) error {
		var err error
		issued, err = register.Issue(draft, issuer.Today())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, issued)
}

type lifecycleRequest struct {
	Kind   issuer.Kind `json:"kind"`
	Number int64       `json:"number"`
	Reason string      `json:"reason"`
	On     issuer.Date `json:"on"`
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	s.lifecycle(w, r, func(register *issuer.Register, in lifecycleRequest) (issuer.Document, error) {
		return register.Cancel(in.Kind, in.Number, in.Reason, in.On, issuer.Today())
	})
}

func (s *Server) handleSpoil(w http.ResponseWriter, r *http.Request) {
	s.lifecycle(w, r, func(register *issuer.Register, in lifecycleRequest) (issuer.Document, error) {
		return register.Spoil(in.Kind, in.Number, in.Reason, in.On, issuer.Today())
	})
}

func (s *Server) lifecycle(w http.ResponseWriter, r *http.Request,
	act func(*issuer.Register, lifecycleRequest) (issuer.Document, error)) {
	var in lifecycleRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if _, err := issuer.ParseKind(string(in.Kind)); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.On.Zero() {
		in.On = issuer.Today()
	}
	var doc issuer.Document
	if err := s.store.Write(func(register *issuer.Register) error {
		var err error
		doc, err = act(register, in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

type profileRequest struct {
	Seller   *issuer.Seller   `json:"seller"`
	Accounts *issuer.Accounts `json:"accounts"`
}

func (s *Server) handlePutProfile(w http.ResponseWriter, r *http.Request) {
	var in profileRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *issuer.Register) error {
		if in.Seller != nil {
			seller := in.Seller.Normalise()
			if err := seller.Validate(); err != nil {
				return err
			}
			// The VAT status may not be flipped once documents have gone out:
			// the heading on a document says which it was, and the breakdown
			// behind it was worked that way.
			if seller.VATRegistered != register.Seller.VATRegistered && len(register.Documents) > 0 {
				return fmt.Errorf("documents have already been issued under your current VAT status. Changing it would make the figures on this register disagree with the documents your customers hold; start a new data file for the new registration")
			}
			register.Seller = seller
		}
		if in.Accounts != nil {
			register.Accounts = in.Accounts.Normalise()
		}
		register.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutATC(w http.ResponseWriter, r *http.Request) {
	var in issuer.ATC
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved issuer.ATC
	if err := s.store.Write(func(register *issuer.Register) error {
		var err error
		saved, err = register.ATCs.Put(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteATC(w http.ResponseWriter, r *http.Request) {
	code := issuer.NormaliseCode(r.URL.Query().Get("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("say which code to remove"))
		return
	}
	if err := s.store.Write(func(register *issuer.Register) error {
		if _, ok := register.ATCs.Find(code); !ok {
			return fmt.Errorf("%s is not on the register", code)
		}
		for _, doc := range register.Documents {
			if doc.ATC == code {
				return fmt.Errorf("%s was used on %s. A code already printed on a document stays on the register", code, doc.Label)
			}
		}
		delete(register.ATCs, code)
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": code})
}

func (s *Server) handlePutSeries(w http.ResponseWriter, r *http.Request) {
	var in issuer.Series
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved issuer.Series
	if err := s.store.Write(func(register *issuer.Register) error {
		var err error
		saved, err = register.PutSeries(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteSeries(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("say which series to remove"))
		return
	}
	if err := s.store.Write(func(register *issuer.Register) error {
		return register.RemoveSeries(id)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

// ---------- plumbing ----------

// windowParams reads the period the books are being asked for. Both ends are
// optional: an absent bound is open on that side, which is how the interface
// asks for everything.
func windowParams(r *http.Request) (from, to issuer.Date, err error) {
	query := r.URL.Query()
	from, err = issuer.ParseDate(query.Get("from"))
	if err != nil {
		return issuer.Date{}, issuer.Date{}, err
	}
	to, err = issuer.ParseDate(query.Get("to"))
	if err != nil {
		return issuer.Date{}, issuer.Date{}, err
	}
	if !from.Zero() && !to.Zero() && to.Before(from) {
		return issuer.Date{}, issuer.Date{}, fmt.Errorf("the window ends on %s, before it starts on %s", to, from)
	}
	return from, to, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
