package issuer

import (
	"fmt"
	"strings"
)

// Status is where a number stands. There are only three places it can be,
// because every number in an approved range has to be accounted for.
type Status string

const (
	// Issued is a document that was given to a customer. It is final: it is
	// never edited and never deleted.
	Issued Status = "issued"
	// Cancelled is an issued document withdrawn with a reason. It keeps its
	// number and its contents and drops out of the sales figures; the
	// correction goes out on a new number that says which document it replaces.
	Cancelled Status = "cancelled"
	// Spoiled is a number that was never issued — a form torn, misprinted or
	// lost before anything was written on it — recorded so the run of numbers
	// has no unexplained hole.
	Spoiled Status = "spoiled"
)

// Buyer is the customer as they must appear on the document. "Business style"
// is the trade name the customer operates under, not a description of what
// they do; the Code asks for it by that name.
type Buyer struct {
	Name          string `json:"name"`
	BusinessStyle string `json:"businessStyle,omitempty"`
	Address       string `json:"address,omitempty"`
	TIN           string `json:"tin,omitempty"`
	VATRegistered bool   `json:"vatRegistered,omitempty"`
}

// Line is one billed item on an invoice: the description of the service, the
// quantity and the unit cost. All three are on the face of the document
// because the Code puts them there.
type Line struct {
	Description string  `json:"description"`
	Unit        string  `json:"unit,omitempty"`
	Qty         Qty     `json:"qty"`
	UnitPrice   Money   `json:"unitPrice"`
	Treatment   TaxType `json:"treatment"`
}

// Amount is the line as typed: quantity times unit cost, rounded to the
// centavo once. Whether that figure includes VAT depends on the document.
func (l Line) Amount() Money { return Extend(l.Qty, l.UnitPrice) }

// Application is one invoice a receipt is applied against.
type Application struct {
	InvoiceNumber int64 `json:"invoiceNumber"`
	Amount        Money `json:"amount"`
}

// Totals is the breakdown the document prints. The five sale figures plus the
// VAT add to the total exactly, by construction rather than by luck: the VAT
// is worked once on the sum of the VATable lines, never line by line, so the
// printed VAT is always the rate times the printed VATable sales.
type Totals struct {
	VATableSales Money `json:"vatableSales"`
	ZeroRated    Money `json:"zeroRatedSales"`
	Exempt       Money `json:"exemptSales"`
	NonVAT       Money `json:"nonVATSales"`
	VAT          Money `json:"vat"`
	NetOfVAT     Money `json:"netOfVAT"`
	Total        Money `json:"total"`
	// LineNet is each line's share of the sale net of VAT, in line order. It
	// is allocated from the printed totals rather than rounded on its own, so
	// the column of lines foots to the figure printed under it.
	LineNet []Money `json:"lineNet"`
}

// Document is one sales invoice or one official receipt. Both kinds share one
// type because they share everything that matters about a numbered document:
// the series it came out of, the number it spent, the date it carries and the
// fact that none of it may ever be changed.
type Document struct {
	Seq      int    `json:"seq"`
	Kind     Kind   `json:"kind"`
	SeriesID string `json:"seriesId"`
	Number   int64  `json:"number"`
	Label    string `json:"label"`
	Title    string `json:"title"`
	Date     Date   `json:"date"`
	Status   Status `json:"status"`

	ATC   string `json:"atc,omitempty"`
	Buyer Buyer  `json:"buyer"`

	// Invoice
	Lines            []Line `json:"lines,omitempty"`
	PriceIncludesVAT bool   `json:"priceIncludesVAT,omitempty"`
	Totals           Totals `json:"totals"`

	// Receipt
	AppliedTo    []Application `json:"appliedTo,omitempty"`
	CashReceived Money         `json:"cashReceived,omitempty"`
	TaxWithheld  Money         `json:"taxWithheld,omitempty"`
	PaymentMeans string        `json:"paymentMeans,omitempty"`

	// Lifecycle. A correction is a new document that says which one it
	// replaces; nothing is ever edited in place and nothing is ever back-dated.
	Reference   string `json:"reference,omitempty"`
	Remarks     string `json:"remarks,omitempty"`
	Replaces    int64  `json:"replaces,omitempty"`
	CancelledOn Date   `json:"cancelledOn,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// Live reports a document that still counts: issued and not cancelled.
func (d Document) Live() bool { return d.Status == Issued }

// Draft is what the interface sends before a number has been spent. It is the
// same shape as a document minus everything the register decides.
type Draft struct {
	Kind             Kind          `json:"kind"`
	Date             Date          `json:"date"`
	ATC              string        `json:"atc,omitempty"`
	Buyer            Buyer         `json:"buyer"`
	Lines            []Line        `json:"lines,omitempty"`
	PriceIncludesVAT bool          `json:"priceIncludesVAT,omitempty"`
	AppliedTo        []Application `json:"appliedTo,omitempty"`
	TaxWithheld      Money         `json:"taxWithheld,omitempty"`
	PaymentMeans     string        `json:"paymentMeans,omitempty"`
	Reference        string        `json:"reference,omitempty"`
	Remarks          string        `json:"remarks,omitempty"`
	Replaces         int64         `json:"replaces,omitempty"`
}

// Normalise trims the text a human typed and fills the per-line treatment with
// the seller's ordinary one, so a line left alone is treated the obvious way.
func (d Draft) Normalise(seller Seller) Draft {
	d.ATC = NormaliseCode(d.ATC)
	d.Buyer.Name = strings.TrimSpace(d.Buyer.Name)
	d.Buyer.BusinessStyle = strings.TrimSpace(d.Buyer.BusinessStyle)
	d.Buyer.Address = strings.TrimSpace(d.Buyer.Address)
	d.Buyer.TIN = NormaliseTIN(d.Buyer.TIN)
	d.PaymentMeans = strings.TrimSpace(d.PaymentMeans)
	d.Reference = strings.TrimSpace(d.Reference)
	d.Remarks = strings.TrimSpace(d.Remarks)
	lines := make([]Line, 0, len(d.Lines))
	for _, line := range d.Lines {
		line.Description = strings.TrimSpace(line.Description)
		line.Unit = strings.TrimSpace(line.Unit)
		if line.Treatment == "" {
			line.Treatment = seller.DefaultTreatment()
		}
		if line.Description == "" && line.Qty == 0 && line.UnitPrice == 0 {
			continue // a blank row the form left behind
		}
		lines = append(lines, line)
	}
	d.Lines = lines
	if !seller.VATRegistered {
		// There is no VAT to be inside a price on a non-VAT document.
		d.PriceIncludesVAT = false
	}
	return d
}

// Compute works out the breakdown the invoice prints.
//
// The one rule that matters here: VAT is computed once, on the sum of the
// VATable lines, and the per-line figures are then allocated out of that sum.
// Rounding line by line and adding up would let the printed VAT drift a
// centavo per line away from the rate times the printed VATable sales, and an
// invoice whose own VAT line does not reconcile to its own sales line is the
// invoice an examiner stops at.
func Compute(lines []Line, priceIncludesVAT bool, seller Seller) Totals {
	rate := seller.VATRate
	totals := Totals{LineNet: make([]Money, len(lines))}

	if !seller.VATRegistered {
		// A business that is not registered for VAT charges none. Every line
		// is a non-VAT sale whatever the line says, because nothing else is
		// possible, and the checks tell the user when a line said otherwise.
		for i, line := range lines {
			amount := line.Amount()
			totals.LineNet[i] = amount
			totals.NonVAT += amount
		}
		totals.NetOfVAT = totals.NonVAT
		totals.Total = totals.NonVAT
		return totals
	}

	// Only VATable lines can carry VAT inside a typed price. A zero-rated or
	// exempt line has no VAT in it to take out, whatever the form was set to.
	var grossVATable Money
	vatableWeights := make([]Money, 0, len(lines))
	vatableIndex := make([]int, 0, len(lines))

	for i, line := range lines {
		amount := line.Amount()
		switch line.Treatment {
		case ZeroRated:
			totals.ZeroRated += amount
			totals.LineNet[i] = amount
		case VATExempt:
			totals.Exempt += amount
			totals.LineNet[i] = amount
		default: // VATable, and anything a non-VAT line said on a VAT document
			grossVATable += amount
			vatableWeights = append(vatableWeights, amount)
			vatableIndex = append(vatableIndex, i)
		}
	}

	if priceIncludesVAT {
		totals.VATableSales = NetOfRate(grossVATable, rate)
		totals.VAT = grossVATable - totals.VATableSales
	} else {
		totals.VATableSales = grossVATable
		totals.VAT = ApplyRate(grossVATable, rate)
	}

	for n, net := range Allocate(totals.VATableSales, vatableWeights) {
		totals.LineNet[vatableIndex[n]] = net
	}

	totals.NetOfVAT = totals.VATableSales + totals.ZeroRated + totals.Exempt
	totals.Total = totals.NetOfVAT + totals.VAT
	return totals
}

// Foots reports whether the breakdown adds up, which is the invariant every
// printed invoice depends on. It is checked before a number is spent and in
// the tests; a false here is a bug in this package, not a user error.
func (t Totals) Foots() bool {
	return t.VATableSales+t.ZeroRated+t.Exempt+t.NonVAT == t.NetOfVAT &&
		t.NetOfVAT+t.VAT == t.Total
}

// SaleFor reports the figure a receipt settles against: the total of the
// invoice as printed.
func (d Document) AmountDue() Money { return d.Totals.Total }

// Applied is the total a receipt applied across the invoices it names.
func (d Document) Applied() Money {
	var sum Money
	for _, a := range d.AppliedTo {
		sum += a.Amount
	}
	return sum
}

// Settlement is the money side of a receipt: the cash taken plus the tax the
// customer withheld must equal what the receipt applied, because a receipt
// that says it settled more than it accounted for is a receipt that cannot be
// posted.
func (d Document) Settlement() (cash Money, withheld Money, applied Money) {
	return d.CashReceived, d.TaxWithheld, d.Applied()
}

// describeTreatmentMix reports the treatments present on a set of lines, used
// by the checks and by the printed heading.
func describeTreatmentMix(lines []Line) []TaxType {
	seen := map[TaxType]bool{}
	out := []TaxType{}
	for _, t := range AllTaxTypes() {
		for _, line := range lines {
			if line.Treatment == t && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// Heading is what the document is called on its face, which must match the
// Authority to Print. The VAT status in brackets is the part users forget: a
// business that is not registered for VAT must not issue a document that reads
// like a VAT invoice.
func Heading(title string, seller Seller) string {
	title = strings.ToUpper(strings.Join(strings.Fields(title), " "))
	if title == "" {
		return ""
	}
	if seller.VATRegistered {
		if strings.Contains(title, "VAT") {
			return title
		}
		return fmt.Sprintf("%s (VAT-REGISTERED)", title)
	}
	if strings.Contains(title, "NON-VAT") {
		return title
	}
	return fmt.Sprintf("%s (NON-VAT)", title)
}
