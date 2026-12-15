package issuer

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Book is one of the registered books of accounts this tool writes into. It
// writes the sales side only: it knows nothing about what the business bought,
// so it has nothing to put in a purchase journal or a cash disbursements book.
//
// Which books a business keeps is settled at registration. A VAT-registered
// taxpayer keeps a sales journal; a business that is not registered for VAT
// ordinarily records its sales in the general journal instead. The tool sends
// the invoice postings to whichever of the two the profile implies, and says
// which.
type Book string

const (
	// SalesJournal takes the invoices of a VAT-registered business.
	SalesJournal Book = "sales-journal"
	// GeneralJournal takes the invoices of a business that is not registered
	// for VAT, and anything else that is not a cash movement.
	GeneralJournal Book = "general-journal"
	// CashReceiptsBook takes the official receipts: money in, and the tax the
	// customer withheld from it.
	CashReceiptsBook Book = "cash-receipts-book"
)

// Label is the book in words, as it is written on the cover.
func (b Book) Label() string {
	switch b {
	case SalesJournal:
		return "Sales journal"
	case GeneralJournal:
		return "General journal"
	case CashReceiptsBook:
		return "Cash receipts book"
	}
	return string(b)
}

// ParseBook reads a book name.
func ParseBook(raw string) (Book, error) {
	b := Book(strings.ToLower(strings.TrimSpace(raw)))
	switch b {
	case SalesJournal, GeneralJournal, CashReceiptsBook:
		return b, nil
	}
	return "", fmt.Errorf("%q is not a book this tool writes: use sales-journal, general-journal or cash-receipts-book", raw)
}

// Posting is one line of double entry, ready to be written into a book of
// accounts. Exactly one of Debit and Credit carries the amount.
type Posting struct {
	Book        Book   `json:"book"`
	Date        Date   `json:"date"`
	Kind        Kind   `json:"kind"`
	Number      int64  `json:"number"`
	Label       string `json:"label"`
	Particulars string `json:"particulars"`
	TIN         string `json:"tin,omitempty"`
	ATC         string `json:"atc,omitempty"`
	Account     string `json:"account"`
	Debit       Money  `json:"debit"`
	Credit      Money  `json:"credit"`
}

// SalesBook is the book this seller's invoices are posted to.
func (r *Register) SalesBook() Book {
	if r.Seller.VATRegistered {
		return SalesJournal
	}
	return GeneralJournal
}

// Postings turns every live document dated inside the window into the
// double-entry lines that go into the books.
//
// An invoice is posted when it is issued, not when it is paid: since the Ease
// of Paying Taxes Act the invoice is the document that records a sale of
// services, so the sale belongs in the books on the invoice date and the money
// shows up later in the cash receipts book. A cancelled document posts
// nothing — it keeps its number and its place in the run, and it stays out of
// the figures.
func (r *Register) Postings(from, to Date) []Posting {
	accounts := r.Accounts.Normalise()
	book := r.SalesBook()
	out := []Posting{}

	docs := append([]Document{}, r.Documents...)
	sort.SliceStable(docs, func(i, j int) bool {
		if c := docs[i].Date.Compare(docs[j].Date); c != 0 {
			return c < 0
		}
		if docs[i].Kind != docs[j].Kind {
			return docs[i].Kind < docs[j].Kind
		}
		return docs[i].Number < docs[j].Number
	})

	for _, doc := range docs {
		if !doc.Live() || !doc.Date.Within(from, to) {
			continue
		}
		head := Posting{
			Date: doc.Date, Kind: doc.Kind, Number: doc.Number, Label: doc.Label,
			Particulars: particulars(doc), TIN: FormatTIN(doc.Buyer.TIN), ATC: doc.ATC,
		}

		switch doc.Kind {
		case Invoice:
			if doc.Totals.Total == 0 {
				continue
			}
			line := head
			line.Book = book
			line.Account, line.Debit = accounts.Receivable, doc.Totals.Total
			out = append(out, line)

			income := doc.Totals.Total - doc.Totals.VAT
			if income != 0 {
				line = head
				line.Book = book
				line.Account, line.Credit = accounts.ServiceIncome, income
				out = append(out, line)
			}
			if doc.Totals.VAT != 0 {
				line = head
				line.Book = book
				line.Account, line.Credit = accounts.OutputVAT, doc.Totals.VAT
				out = append(out, line)
			}

		case Receipt:
			applied := doc.Applied()
			if applied == 0 {
				continue
			}
			if doc.CashReceived != 0 {
				line := head
				line.Book = CashReceiptsBook
				line.Account, line.Debit = accounts.Cash, doc.CashReceived
				out = append(out, line)
			}
			if doc.TaxWithheld != 0 {
				line := head
				line.Book = CashReceiptsBook
				line.Account, line.Debit = accounts.Withholding, doc.TaxWithheld
				out = append(out, line)
			}
			line := head
			line.Book = CashReceiptsBook
			line.Account, line.Credit = accounts.Receivable, applied
			out = append(out, line)
		}
	}
	return out
}

func particulars(doc Document) string {
	name := strings.TrimSpace(doc.Buyer.Name)
	if name == "" {
		name = "(no customer named)"
	}
	if doc.Buyer.BusinessStyle != "" && doc.Buyer.BusinessStyle != name {
		name += " (" + doc.Buyer.BusinessStyle + ")"
	}
	if doc.Kind == Receipt && len(doc.AppliedTo) > 0 {
		refs := make([]string, 0, len(doc.AppliedTo))
		for _, a := range doc.AppliedTo {
			refs = append(refs, strconv.FormatInt(a.InvoiceNumber, 10))
		}
		name += " — collection on invoice " + strings.Join(refs, ", ")
	}
	return name
}

// AccountBalance is one account's side of the trial balance.
type AccountBalance struct {
	Account string `json:"account"`
	Debit   Money  `json:"debit"`
	Credit  Money  `json:"credit"`
}

// TrialBalance totals the postings by account. Balanced is the invariant the
// whole export rests on: if the debits do not equal the credits then something
// in this package is wrong, not something the user typed, and the interface
// says so loudly rather than handing over a set of books that will not post.
type TrialBalance struct {
	Rows     []AccountBalance `json:"rows"`
	Debits   Money            `json:"debits"`
	Credits  Money            `json:"credits"`
	Balanced bool             `json:"balanced"`
}

// Balance totals a set of postings by account, in account-title order.
func Balance(postings []Posting) TrialBalance {
	byAccount := map[string]*AccountBalance{}
	out := TrialBalance{Rows: []AccountBalance{}}
	for _, p := range postings {
		row, ok := byAccount[p.Account]
		if !ok {
			row = &AccountBalance{Account: p.Account}
			byAccount[p.Account] = row
		}
		row.Debit += p.Debit
		row.Credit += p.Credit
		out.Debits += p.Debit
		out.Credits += p.Credit
	}
	for _, row := range byAccount {
		out.Rows = append(out.Rows, *row)
	}
	sort.Slice(out.Rows, func(i, j int) bool { return out.Rows[i].Account < out.Rows[j].Account })
	out.Balanced = out.Debits == out.Credits
	return out
}

// MonthTotal is one month's line in the period summary, which is the shape the
// books are written in: a page a month.
type MonthTotal struct {
	Month        string `json:"month"`
	VATableSales Money  `json:"vatableSales"`
	ZeroRated    Money  `json:"zeroRatedSales"`
	Exempt       Money  `json:"exemptSales"`
	NonVAT       Money  `json:"nonVATSales"`
	OutputVAT    Money  `json:"outputVAT"`
	Total        Money  `json:"total"`
	Collected    Money  `json:"collected"`
	Withheld     Money  `json:"withheld"`
}

// ATCTotal is the sales recorded under one Alphanumeric Tax Code, which is the
// grouping a return asks for.
type ATCTotal struct {
	ATC       string  `json:"atc"`
	Describes string  `json:"describes"`
	Treatment TaxType `json:"treatment"`
	Count     int     `json:"count"`
	NetOfVAT  Money   `json:"netOfVAT"`
	VAT       Money   `json:"vat"`
	Total     Money   `json:"total"`
}

// Period is everything the books say about a window: the sales as invoiced,
// the money as collected, the tax the customers withheld, the running
// percentage tax if the business is not registered for VAT, and what is still
// owed at the end of it.
type Period struct {
	From Date `json:"from"`
	To   Date `json:"to"`

	SalesBook Book `json:"salesBook"`

	Invoices          int   `json:"invoices"`
	InvoicesCancelled int   `json:"invoicesCancelled"`
	VATableSales      Money `json:"vatableSales"`
	ZeroRated         Money `json:"zeroRatedSales"`
	Exempt            Money `json:"exemptSales"`
	NonVAT            Money `json:"nonVATSales"`
	OutputVAT         Money `json:"outputVAT"`
	GrossSales        Money `json:"grossSales"`

	Receipts          int   `json:"receipts"`
	ReceiptsCancelled int   `json:"receiptsCancelled"`
	Collected         Money `json:"collected"`
	CashReceived      Money `json:"cashReceived"`
	TaxWithheld       Money `json:"taxWithheld"`

	Spoiled int `json:"spoiled"`

	// PercentageTaxOnSales and PercentageTaxOnReceipts are the section 116 tax
	// at the profile's rate on the two possible bases: what was invoiced in
	// the window, and what was collected in it. Which basis applies is a
	// question for the current issuance, so the tool shows both rather than
	// picking one and being quietly wrong.
	PercentageTaxApplies   bool   `json:"percentageTaxApplies"`
	PercentageTaxRate      Rate   `json:"percentageTaxRate"`
	PercentageTaxOnSales   Money  `json:"percentageTaxOnSales"`
	PercentageTaxOnReceipt Money  `json:"percentageTaxOnReceipts"`
	PercentageTaxNote      string `json:"percentageTaxNote"`

	ReceivablesOpen Money `json:"receivablesOpen"`

	ByMonth []MonthTotal `json:"byMonth"`
	ByATC   []ATCTotal   `json:"byATC"`

	TrialBalance TrialBalance `json:"trialBalance"`
}

// Summarise reads the window out of the register.
func (r *Register) Summarise(from, to Date) Period {
	out := Period{From: from, To: to, SalesBook: r.SalesBook(), ByMonth: []MonthTotal{}, ByATC: []ATCTotal{}}
	months := map[string]*MonthTotal{}
	codes := map[string]*ATCTotal{}

	month := func(d Date) *MonthTotal {
		key := d.YearMonth()
		row, ok := months[key]
		if !ok {
			row = &MonthTotal{Month: key}
			months[key] = row
		}
		return row
	}

	for _, doc := range r.Documents {
		if !doc.Date.Within(from, to) {
			continue
		}
		if doc.Status == Spoiled {
			out.Spoiled++
			continue
		}
		switch doc.Kind {
		case Invoice:
			if doc.Status == Cancelled {
				out.InvoicesCancelled++
				continue
			}
			out.Invoices++
			out.VATableSales += doc.Totals.VATableSales
			out.ZeroRated += doc.Totals.ZeroRated
			out.Exempt += doc.Totals.Exempt
			out.NonVAT += doc.Totals.NonVAT
			out.OutputVAT += doc.Totals.VAT
			out.GrossSales += doc.Totals.Total

			m := month(doc.Date)
			m.VATableSales += doc.Totals.VATableSales
			m.ZeroRated += doc.Totals.ZeroRated
			m.Exempt += doc.Totals.Exempt
			m.NonVAT += doc.Totals.NonVAT
			m.OutputVAT += doc.Totals.VAT
			m.Total += doc.Totals.Total

			code := doc.ATC
			if code == "" {
				code = "(none recorded)"
			}
			row, ok := codes[code]
			if !ok {
				row = &ATCTotal{ATC: code}
				if entry, found := r.ATCs.Find(code); found {
					row.Describes, row.Treatment = entry.Describes, entry.Treatment
				}
				codes[code] = row
			}
			row.Count++
			row.NetOfVAT += doc.Totals.Total - doc.Totals.VAT
			row.VAT += doc.Totals.VAT
			row.Total += doc.Totals.Total

		case Receipt:
			if doc.Status == Cancelled {
				out.ReceiptsCancelled++
				continue
			}
			out.Receipts++
			applied := doc.Applied()
			out.Collected += applied
			out.CashReceived += doc.CashReceived
			out.TaxWithheld += doc.TaxWithheld

			m := month(doc.Date)
			m.Collected += applied
			m.Withheld += doc.TaxWithheld
		}
	}

	keys := make([]string, 0, len(months))
	for key := range months {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		out.ByMonth = append(out.ByMonth, *months[key])
	}

	codeKeys := make([]string, 0, len(codes))
	for key := range codes {
		codeKeys = append(codeKeys, key)
	}
	sort.Strings(codeKeys)
	for _, key := range codeKeys {
		out.ByATC = append(out.ByATC, *codes[key])
	}

	out.PercentageTaxRate = r.Seller.PercentageTaxRate
	out.PercentageTaxApplies = !r.Seller.VATRegistered && !r.Seller.EightPercentElected
	switch {
	case r.Seller.VATRegistered:
		out.PercentageTaxNote = "You are registered for VAT, so the percentage tax under section 116 does not apply to you."
	case r.Seller.EightPercentElected:
		out.PercentageTaxNote = "You have recorded the eight per cent income tax election, which is in lieu of the graduated income tax and of the percentage tax, so no percentage tax is shown. " + VerifyNote + "."
	default:
		out.PercentageTaxApplies = true
		out.PercentageTaxOnSales = ApplyRate(out.GrossSales, r.Seller.PercentageTaxRate)
		out.PercentageTaxOnReceipt = ApplyRate(out.Collected, r.Seller.PercentageTaxRate)
		out.PercentageTaxNote = "Both bases are shown: " + out.PercentageTaxRate.String() +
			" per cent of what you invoiced in the window, and the same rate on what you collected in it. Which basis your return takes, and the rate itself, are for you to " + VerifyNote + ". Nothing is filed from here."
	}

	for _, open := range r.Outstanding() {
		if !to.Zero() && open.Date.After(to) {
			continue
		}
		out.ReceivablesOpen += open.Outstanding
	}

	out.TrialBalance = Balance(r.Postings(from, to))
	return out
}
