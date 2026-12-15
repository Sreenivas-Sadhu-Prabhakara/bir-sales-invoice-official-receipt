package issuer

import (
	"fmt"
	"sort"
	"strings"
)

// Register is everything this tool holds: who the business is, the codes it is
// registered for, the number series it may issue from, and every document it
// has issued.
//
// The documents are append-only. There is no edit and there is no delete, and
// that is the whole point of the type: a sales invoice is a record the Bureau
// may read years from now, so the only honest way to change one is to issue
// another that says which one it replaces.
type Register struct {
	Seller    Seller     `json:"seller"`
	Accounts  Accounts   `json:"accounts"`
	ATCs      Catalog    `json:"atcs"`
	Series    []Series   `json:"series"`
	Documents []Document `json:"documents"`
}

// New starts an empty register with this tool's default figures.
func New() *Register {
	return &Register{
		Seller:    NewSeller(),
		Accounts:  DefaultAccounts(),
		ATCs:      Catalog{},
		Series:    []Series{},
		Documents: []Document{},
	}
}

// Normalise fixes up a register loaded from disk: fills anything a hand-edited
// file left out, re-sorts the series, and renumbers the append order. It never
// changes the contents of a document.
func (r *Register) Normalise() {
	r.Seller = r.Seller.Normalise()
	r.Accounts = r.Accounts.Normalise()
	if r.ATCs == nil {
		r.ATCs = Catalog{}
	}
	for code, entry := range r.ATCs {
		normalised := NormaliseCode(code)
		if normalised != code {
			delete(r.ATCs, code)
		}
		entry.Code = normalised
		r.ATCs[normalised] = entry
	}
	if r.Series == nil {
		r.Series = []Series{}
	}
	for i := range r.Series {
		r.Series[i] = r.Series[i].Normalise()
	}
	sortSeries(r.Series)
	if r.Documents == nil {
		r.Documents = []Document{}
	}
	sort.SliceStable(r.Documents, func(i, j int) bool {
		if r.Documents[i].Kind != r.Documents[j].Kind {
			return r.Documents[i].Kind < r.Documents[j].Kind
		}
		return r.Documents[i].Number < r.Documents[j].Number
	})
	for i := range r.Documents {
		if r.Documents[i].Status == "" {
			r.Documents[i].Status = Issued
		}
		if r.Documents[i].Totals.LineNet == nil {
			r.Documents[i].Totals.LineNet = []Money{}
		}
	}
}

// ---------- series ----------

// PutSeries adds a range or replaces one by its id. A range that overlaps
// another of the same kind and prefix is refused: two ranges that overlap
// would let one number be issued twice.
func (r *Register) PutSeries(in Series) (Series, error) {
	in = in.Normalise()
	if err := in.Validate(); err != nil {
		return Series{}, err
	}
	for _, existing := range r.Series {
		if existing.ID == in.ID {
			continue
		}
		if existing.Overlaps(in) {
			return Series{}, fmt.Errorf("numbers %d to %d are already covered by the %s series %d to %d",
				in.First, in.Last, existing.Kind.Label(), existing.First, existing.Last)
		}
	}
	for i, existing := range r.Series {
		if existing.ID == in.ID {
			// A range already issued from may not be narrowed under the
			// documents that came out of it.
			for _, doc := range r.Documents {
				if doc.SeriesID == in.ID && !in.Covers(doc.Number) {
					return Series{}, fmt.Errorf("number %d has already been issued from this series, so the range cannot be changed to %d–%d",
						doc.Number, in.First, in.Last)
				}
			}
			r.Series[i] = in
			sortSeries(r.Series)
			return in, nil
		}
	}
	r.Series = append(r.Series, in)
	sortSeries(r.Series)
	return in, nil
}

// RemoveSeries drops a range that has never been issued from. One that has is
// kept: deleting it would orphan the documents that cite it.
func (r *Register) RemoveSeries(id string) error {
	for _, doc := range r.Documents {
		if doc.SeriesID == id {
			return fmt.Errorf("number %s has been issued from this series, so it stays on the register", doc.Label)
		}
	}
	for i, existing := range r.Series {
		if existing.ID == id {
			r.Series = append(r.Series[:i], r.Series[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no series %q on the register", id)
}

// FindSeries looks a range up by id.
func (r *Register) FindSeries(id string) (Series, bool) {
	for _, existing := range r.Series {
		if existing.ID == id {
			return existing, true
		}
	}
	return Series{}, false
}

// usedNumbers is every number of a kind that has been spent, whatever became
// of it.
func (r *Register) usedNumbers(kind Kind) map[int64]bool {
	used := map[int64]bool{}
	for _, doc := range r.Documents {
		if doc.Kind == kind {
			used[doc.Number] = true
		}
	}
	return used
}

// NextNumber is the number the next document of that kind will carry: the
// lowest unspent number in the earliest series that still has one, which is
// what "in order, never skipping one" means in practice.
func (r *Register) NextNumber(kind Kind, asOf Date) (Series, int64, error) {
	used := r.usedNumbers(kind)
	var expired []string
	for _, s := range r.Series {
		if s.Kind != kind {
			continue
		}
		if !s.ValidUntil.Zero() && !asOf.Zero() && asOf.After(s.ValidUntil) {
			expired = append(expired, fmt.Sprintf("%d–%d ran to %s", s.First, s.Last, s.ValidUntil))
			continue
		}
		for n := s.First; n <= s.Last; n++ {
			if !used[n] {
				return s, n, nil
			}
		}
	}
	if len(expired) > 0 {
		return Series{}, 0, fmt.Errorf("every %s series with numbers left has expired (%s). Register the range from your new Authority to Print.",
			strings.ToLower(kind.Label()), strings.Join(expired, "; "))
	}
	if len(r.seriesOf(kind)) == 0 {
		return Series{}, 0, fmt.Errorf("no %s series is registered. Add the range from your Authority to Print under Registration before issuing one.",
			strings.ToLower(kind.Label()))
	}
	return Series{}, 0, fmt.Errorf("every registered %s number has been used. Register the range from your new Authority to Print.",
		strings.ToLower(kind.Label()))
}

func (r *Register) seriesOf(kind Kind) []Series {
	out := []Series{}
	for _, s := range r.Series {
		if s.Kind == kind {
			out = append(out, s)
		}
	}
	return out
}

// SeriesStates is the control sheet: what has happened to every range, what is
// left in it, and every gap in it by number.
func (r *Register) SeriesStates(asOf Date) []SeriesState {
	out := make([]SeriesState, 0, len(r.Series))
	for _, s := range r.Series {
		state := SeriesState{Series: s, Gaps: []int64{}}
		var highest int64
		seen := map[int64]bool{}
		for _, doc := range r.Documents {
			if doc.SeriesID != s.ID {
				continue
			}
			seen[doc.Number] = true
			if doc.Number > highest {
				highest = doc.Number
			}
			switch doc.Status {
			case Cancelled:
				state.Cancelled++
			case Spoiled:
				state.Spoiled++
			default:
				state.Issued++
			}
		}
		state.Used = state.Issued + state.Cancelled + state.Spoiled
		state.Remaining = s.Count() - state.Used
		state.Exhausted = state.Remaining <= 0
		state.Low = !state.Exhausted && state.Remaining <= LowSerialsWarning
		state.Expired = !s.ValidUntil.Zero() && !asOf.Zero() && asOf.After(s.ValidUntil)
		for n := s.First; n <= highest; n++ {
			if !seen[n] {
				state.Gaps = append(state.Gaps, n)
			}
		}
		if !state.Exhausted {
			state.Next = s.First
			for state.Next <= s.Last && seen[state.Next] {
				state.Next++
			}
			if state.Next <= s.Last {
				state.NextLabel = s.Format(state.Next)
			}
		}
		out = append(out, state)
	}
	return out
}

// ---------- documents ----------

// Find looks a document up by kind and number.
func (r *Register) Find(kind Kind, number int64) (Document, bool) {
	for _, doc := range r.Documents {
		if doc.Kind == kind && doc.Number == number {
			return doc, true
		}
	}
	return Document{}, false
}

// lastDate is the date on the last document of a kind that was issued, which a
// new one may not be dated before.
func (r *Register) lastDate(kind Kind) Date {
	var latest Date
	for _, doc := range r.Documents {
		if doc.Kind != kind || doc.Status == Spoiled {
			continue
		}
		if latest.Zero() || doc.Date.After(latest) {
			latest = doc.Date
		}
	}
	return latest
}

// OpenInvoice is an issued invoice with money still on it.
type OpenInvoice struct {
	Number      int64  `json:"number"`
	Label       string `json:"label"`
	Date        Date   `json:"date"`
	Buyer       string `json:"buyer"`
	Total       Money  `json:"total"`
	Settled     Money  `json:"settled"`
	Outstanding Money  `json:"outstanding"`
}

// settled is how much each live invoice has had applied to it by live
// receipts.
func (r *Register) settled() map[int64]Money {
	out := map[int64]Money{}
	for _, doc := range r.Documents {
		if doc.Kind != Receipt || !doc.Live() {
			continue
		}
		for _, a := range doc.AppliedTo {
			out[a.InvoiceNumber] += a.Amount
		}
	}
	return out
}

// Outstanding lists every live invoice with money still open on it, oldest
// first. It is what the receipt form picks from.
func (r *Register) Outstanding() []OpenInvoice {
	settled := r.settled()
	out := []OpenInvoice{}
	for _, doc := range r.Documents {
		if doc.Kind != Invoice || !doc.Live() {
			continue
		}
		open := doc.Totals.Total - settled[doc.Number]
		if open <= 0 {
			continue
		}
		out = append(out, OpenInvoice{
			Number:      doc.Number,
			Label:       doc.Label,
			Date:        doc.Date,
			Buyer:       doc.Buyer.Name,
			Total:       doc.Totals.Total,
			Settled:     settled[doc.Number],
			Outstanding: open,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if c := out[i].Date.Compare(out[j].Date); c != 0 {
			return c < 0
		}
		return out[i].Number < out[j].Number
	})
	return out
}

// Checker assembles what the field checks need to see.
func (r *Register) Checker(kind Kind, today Date) Checker {
	series, _, _ := r.NextNumber(kind, today)
	c := Checker{
		Seller:      r.Seller,
		Catalog:     r.ATCs,
		Series:      series,
		Today:       today,
		LastIssued:  r.lastDate(kind),
		Outstanding: map[int64]Money{},
		InvoiceLive: map[int64]bool{},
	}
	settled := r.settled()
	for _, doc := range r.Documents {
		if doc.Kind != Invoice {
			continue
		}
		c.InvoiceLive[doc.Number] = doc.Live()
		c.Outstanding[doc.Number] = doc.Totals.Total - settled[doc.Number]
	}
	return c
}

// Review is the dry run: it prices a draft and lists every finding without
// spending a number. The interface calls it as the user types.
type Review struct {
	Kind        Kind      `json:"kind"`
	Totals      Totals    `json:"totals"`
	Findings    []Finding `json:"findings"`
	Blocked     bool      `json:"blocked"`
	NextNumber  int64     `json:"nextNumber"`
	NextLabel   string    `json:"nextLabel"`
	SeriesID    string    `json:"seriesId"`
	Title       string    `json:"title"`
	Heading     string    `json:"heading"`
	SeriesError string    `json:"seriesError,omitempty"`
	Cash        Money     `json:"cash,omitempty"`
	Applied     Money     `json:"applied,omitempty"`
	Expected    Money     `json:"expectedWithholding,omitempty"`
}

// ReviewDraft prices and checks a draft.
func (r *Register) ReviewDraft(draft Draft, today Date) Review {
	draft = draft.Normalise(r.Seller)
	out := Review{Kind: draft.Kind, Findings: []Finding{}}

	series, number, err := r.NextNumber(draft.Kind, today)
	if err != nil {
		out.SeriesError = err.Error()
	} else {
		out.SeriesID, out.NextNumber, out.NextLabel = series.ID, number, series.Format(number)
		out.Title = series.Title
		out.Heading = Heading(series.Title, r.Seller)
	}

	checker := r.Checker(draft.Kind, today)
	out.Findings = Check(draft, checker)
	if draft.Kind == Invoice {
		out.Totals = Compute(draft.Lines, draft.PriceIncludesVAT, r.Seller)
	} else {
		out.Applied = sumApplications(draft.AppliedTo)
		out.Cash = out.Applied - draft.TaxWithheld
		out.Expected = r.expectedWithholding(draft)
	}
	if out.SeriesError != "" {
		out.Findings = append([]Finding{{Fix, "series", out.SeriesError, basisS238}}, out.Findings...)
	}
	out.Blocked = Blocking(out.Findings)
	return out
}

func sumApplications(list []Application) Money {
	var sum Money
	for _, a := range list {
		sum += a.Amount
	}
	return sum
}

// expectedWithholding is what the customer would withhold at the rate set in
// the profile, worked on the VAT-exclusive amount of the invoices the receipt
// names. It is shown beside what was actually withheld and nothing turns on
// it: the real rate depends on the income payment and on the payee's own
// declaration.
func (r *Register) expectedWithholding(draft Draft) Money {
	var base Money
	for _, a := range draft.AppliedTo {
		doc, ok := r.Find(Invoice, a.InvoiceNumber)
		if !ok || doc.Totals.Total == 0 {
			continue
		}
		// The share of this invoice being settled, net of its VAT.
		netShare := Allocate(doc.Totals.NetOfVAT+doc.Totals.NonVAT, []Money{a.Amount, doc.Totals.Total - a.Amount})
		base += netShare[0]
	}
	return ApplyRate(base, r.Seller.WithholdingRate)
}

// Issue spends the next number and writes the document. It runs the same
// checks as the dry run and refuses on any one of them, so there is no route
// into the register that skipped them.
func (r *Register) Issue(draft Draft, today Date) (Document, error) {
	draft = draft.Normalise(r.Seller)
	if _, err := ParseKind(string(draft.Kind)); err != nil {
		return Document{}, err
	}
	if err := r.Seller.Validate(); err != nil {
		return Document{}, err
	}
	series, number, err := r.NextNumber(draft.Kind, today)
	if err != nil {
		return Document{}, err
	}
	findings := Check(draft, r.Checker(draft.Kind, today))
	if Blocking(findings) {
		return Document{}, fmt.Errorf("%s", FirstFix(findings))
	}
	if draft.Replaces != 0 {
		if _, ok := r.Find(draft.Kind, draft.Replaces); !ok {
			return Document{}, fmt.Errorf("this document says it replaces %s %d, which is not on the register",
				strings.ToLower(draft.Kind.Label()), draft.Replaces)
		}
	}

	doc := Document{
		Seq:              len(r.Documents) + 1,
		Kind:             draft.Kind,
		SeriesID:         series.ID,
		Number:           number,
		Label:            series.Format(number),
		Title:            series.Title,
		Date:             draft.Date,
		Status:           Issued,
		ATC:              NormaliseCode(draft.ATC),
		Buyer:            draft.Buyer,
		Lines:            draft.Lines,
		PriceIncludesVAT: draft.PriceIncludesVAT,
		AppliedTo:        draft.AppliedTo,
		TaxWithheld:      draft.TaxWithheld,
		PaymentMeans:     draft.PaymentMeans,
		Reference:        draft.Reference,
		Remarks:          draft.Remarks,
		Replaces:         draft.Replaces,
	}
	if draft.Kind == Invoice {
		doc.Totals = Compute(draft.Lines, draft.PriceIncludesVAT, r.Seller)
		if !doc.Totals.Foots() {
			return Document{}, fmt.Errorf("the breakdown does not add up to the total; the invoice has not been issued")
		}
	} else {
		doc.CashReceived = sumApplications(draft.AppliedTo) - draft.TaxWithheld
		if doc.CashReceived < 0 {
			return Document{}, fmt.Errorf("the tax withheld is more than the receipt settles")
		}
	}

	r.Documents = append(r.Documents, doc)
	r.Normalise()
	return doc, nil
}

// Cancel withdraws an issued document, keeping its number, its contents and
// its place in the run. It does not edit anything and it does not delete
// anything: the correction goes out on a new number that cites this one.
func (r *Register) Cancel(kind Kind, number int64, reason string, on Date, today Date) (Document, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Document{}, fmt.Errorf("a cancellation needs a reason; it stays on the record beside the document")
	}
	if !on.Valid() {
		return Document{}, fmt.Errorf("a cancellation needs the date it was cancelled")
	}
	if !today.Zero() && on.After(today) {
		return Document{}, fmt.Errorf("a cancellation cannot be dated %s, in the future", on)
	}
	for i, doc := range r.Documents {
		if doc.Kind != kind || doc.Number != number {
			continue
		}
		switch doc.Status {
		case Cancelled:
			return Document{}, fmt.Errorf("%s was already cancelled on %s", doc.Label, doc.CancelledOn)
		case Spoiled:
			return Document{}, fmt.Errorf("%s was recorded as spoiled, never issued, so there is nothing to cancel", doc.Label)
		}
		if on.Before(doc.Date) {
			return Document{}, fmt.Errorf("%s is dated %s; it cannot be cancelled on %s, before it was issued", doc.Label, doc.Date, on)
		}
		if kind == Invoice {
			for _, receipt := range r.Documents {
				if receipt.Kind != Receipt || !receipt.Live() {
					continue
				}
				for _, a := range receipt.AppliedTo {
					if a.InvoiceNumber == number {
						return Document{}, fmt.Errorf("receipt %s has %s applied to this invoice. Cancel the receipt first, or the collection would be left applied to nothing",
							receipt.Label, a.Amount.Pesos())
					}
				}
			}
		}
		r.Documents[i].Status = Cancelled
		r.Documents[i].CancelledOn = on
		r.Documents[i].Reason = reason
		return r.Documents[i], nil
	}
	return Document{}, fmt.Errorf("there is no %s %d on the register", strings.ToLower(kind.Label()), number)
}

// Spoil records a number that was never issued — a form torn, misprinted or
// lost — so the run of numbers has no unexplained hole.
func (r *Register) Spoil(kind Kind, number int64, reason string, on Date, today Date) (Document, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Document{}, fmt.Errorf("say why the form was spoiled; a number accounted for with no reason is a number not accounted for")
	}
	if !on.Valid() {
		return Document{}, fmt.Errorf("a spoiled form needs the date it was spoiled")
	}
	if !today.Zero() && on.After(today) {
		return Document{}, fmt.Errorf("a form cannot be spoiled on %s, in the future", on)
	}
	if existing, ok := r.Find(kind, number); ok {
		return Document{}, fmt.Errorf("number %s has already been used on this register", existing.Label)
	}
	var holder Series
	for _, s := range r.seriesOf(kind) {
		if s.Covers(number) {
			holder = s
			break
		}
	}
	if holder.ID == "" {
		return Document{}, fmt.Errorf("number %d is not inside any registered %s series", number, strings.ToLower(kind.Label()))
	}
	doc := Document{
		Seq:         len(r.Documents) + 1,
		Kind:        kind,
		SeriesID:    holder.ID,
		Number:      number,
		Label:       holder.Format(number),
		Title:       holder.Title,
		Date:        on,
		Status:      Spoiled,
		CancelledOn: on,
		Reason:      reason,
	}
	r.Documents = append(r.Documents, doc)
	r.Normalise()
	return doc, nil
}

// DocumentsIn lists the documents of a kind dated inside a window, in number
// order.
func (r *Register) DocumentsIn(kind Kind, from, to Date) []Document {
	out := []Document{}
	for _, doc := range r.Documents {
		if doc.Kind == kind && doc.Date.Within(from, to) {
			out = append(out, doc)
		}
	}
	return out
}
