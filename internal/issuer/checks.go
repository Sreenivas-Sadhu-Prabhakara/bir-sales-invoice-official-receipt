package issuer

import (
	"fmt"
	"strings"
)

// Level is how much a finding matters.
type Level string

const (
	// Fix blocks the document. A number is not spent while a fix stands.
	Fix Level = "fix"
	// Warn lets the document out and says what is thin about it.
	Warn Level = "warn"
	// Note is information, usually about where a figure came from.
	Note Level = "note"
)

// Finding is one thing the tool has to say about a draft, with the rule it
// rests on. Nothing here is advice: each basis names an instrument or says
// plainly that it is this tool's own convention.
type Finding struct {
	Level   Level  `json:"level"`
	Field   string `json:"field"`
	Message string `json:"message"`
	Basis   string `json:"basis"`
}

// Bases, written once so a citation cannot drift between checks. Nothing is
// cited here that could not be looked up by the name given.
const (
	basisS237 = "National Internal Revenue Code, s. 237 (issuance of invoices), as amended by the Ease of Paying Taxes Act, Republic Act No. 11976"
	basisS113 = "National Internal Revenue Code, s. 113 (invoicing and accounting requirements of a VAT-registered person)"
	basisS108 = "National Internal Revenue Code, s. 108 (value-added tax on sale of services)"
	basisS116 = "National Internal Revenue Code, s. 116 (percentage tax on persons exempt from value-added tax)"
	basisS238 = "National Internal Revenue Code, s. 238 (printing of invoices); Authority to Print applied for on BIR Form 1906"
	basisCOR  = "Certificate of Registration, BIR Form 2303"
	basisOwn  = "this tool's own check, not a requirement of any issuance"
)

// Checker holds what the checks need to see besides the draft itself.
type Checker struct {
	Seller  Seller
	Catalog Catalog
	Series  Series
	Today   Date
	// LastIssued is the date on the last document of the same kind. A document
	// may not be dated before it.
	LastIssued Date
	// Outstanding is what each invoice a receipt names still has open on it.
	Outstanding map[int64]Money
	// InvoiceLive reports whether an invoice a receipt names is still live.
	InvoiceLive map[int64]bool
}

// Check reads a draft and returns every finding, worst first. It spends
// nothing and changes nothing: the interface runs it as the user types, and
// the register runs it again before it spends a number, so a document cannot
// get out by a route that skipped the checks.
func Check(draft Draft, c Checker) []Finding {
	out := []Finding{}
	out = append(out, checkSeller(c.Seller)...)
	out = append(out, checkDate(draft, c)...)
	out = append(out, checkATC(draft, c)...)

	switch draft.Kind {
	case Invoice:
		out = append(out, checkInvoice(draft, c)...)
	case Receipt:
		out = append(out, checkReceipt(draft, c)...)
	}

	sortFindings(out)
	return out
}

// Blocking reports whether any finding stops the document.
func Blocking(findings []Finding) bool {
	for _, f := range findings {
		if f.Level == Fix {
			return true
		}
	}
	return false
}

// FirstFix is the message of the first blocking finding, for an error returned
// to an API caller that cannot show the whole list.
func FirstFix(findings []Finding) string {
	for _, f := range findings {
		if f.Level == Fix {
			return f.Message
		}
	}
	return ""
}

func sortFindings(findings []Finding) {
	rank := map[Level]int{Fix: 0, Warn: 1, Note: 2}
	for i := 1; i < len(findings); i++ {
		for j := i; j > 0 && rank[findings[j].Level] < rank[findings[j-1].Level]; j-- {
			findings[j], findings[j-1] = findings[j-1], findings[j]
		}
	}
}

func checkSeller(seller Seller) []Finding {
	out := []Finding{}
	if strings.TrimSpace(seller.RegisteredName) == "" {
		out = append(out, Finding{Fix, "seller.registeredName",
			"Your registered name has to be on the document. Set it under Registration.", basisS237})
	}
	if NormaliseTIN(seller.TIN) == "" {
		out = append(out, Finding{Fix, "seller.tin",
			"Your taxpayer identification number has to be on the document. Set it under Registration.", basisS237})
	} else if err := ValidateTIN(seller.TIN); err != nil {
		out = append(out, Finding{Fix, "seller.tin", err.Error(), basisS237})
	}
	if strings.TrimSpace(seller.Address) == "" {
		out = append(out, Finding{Fix, "seller.address",
			"Your registered business address has to be on the document. Set it under Registration.", basisS237})
	}
	if strings.TrimSpace(seller.BusinessStyle) == "" {
		out = append(out, Finding{Warn, "seller.businessStyle",
			"No business style set. If you trade under a name other than your registered name, that trade name is your business style and it belongs on the document. If you trade under your registered name, leave this blank — business style is the trade name, not a description of what you do.", basisS237})
	}
	return out
}

func checkDate(draft Draft, c Checker) []Finding {
	out := []Finding{}
	if !draft.Date.Valid() {
		out = append(out, Finding{Fix, "date",
			"The document needs the date of the transaction.", basisS113})
		return out
	}
	if !c.Today.Zero() && draft.Date.After(c.Today) {
		out = append(out, Finding{Fix, "date",
			fmt.Sprintf("The document is dated %s, which is in the future. A number is spent on the day it is issued.", draft.Date), basisOwn})
	}
	if !c.LastIssued.Zero() && draft.Date.Before(c.LastIssued) {
		out = append(out, Finding{Fix, "date",
			fmt.Sprintf("The last %s was dated %s. This one is dated %s, earlier, which would put the numbers out of date order.",
				strings.ToLower(draft.Kind.Label()), c.LastIssued, draft.Date), basisOwn})
	}
	if !c.Series.ATPDate.Zero() && draft.Date.Before(c.Series.ATPDate) {
		out = append(out, Finding{Fix, "date",
			fmt.Sprintf("This series was authorised on %s. A document from it cannot be dated %s, before that.", c.Series.ATPDate, draft.Date), basisS238})
	}
	if !c.Series.ValidUntil.Zero() && draft.Date.After(c.Series.ValidUntil) {
		out = append(out, Finding{Fix, "date",
			fmt.Sprintf("This series runs to %s. A document from it cannot be dated %s, after that.", c.Series.ValidUntil, draft.Date), basisS238})
	}
	return out
}

func checkATC(draft Draft, c Checker) []Finding {
	out := []Finding{}
	code := NormaliseCode(draft.ATC)
	if code == "" {
		if len(c.Catalog) == 0 {
			out = append(out, Finding{Warn, "atc",
				"No Alphanumeric Tax Code on the document, and none registered in this tool. The codes you are registered for are printed on your Certificate of Registration — copy them in under Registration and this check can start doing its job.", basisCOR})
			return out
		}
		out = append(out, Finding{Fix, "atc",
			"Choose the Alphanumeric Tax Code this sale falls under, from the codes on your Certificate of Registration.", basisCOR})
		return out
	}
	entry, ok := c.Catalog.Find(code)
	if !ok {
		out = append(out, Finding{Fix, "atc",
			fmt.Sprintf("%s is not one of the codes you have registered in this tool. Add it under Registration if it is on your Certificate of Registration, or pick one that is.", code), basisCOR})
		return out
	}
	if draft.Kind == Invoice {
		for _, t := range documentTreatments(draft, c.Seller) {
			if entry.Treatment != t {
				out = append(out, Finding{Warn, "atc",
					fmt.Sprintf("%s is registered against a %s, and this invoice has a %s on it. Check the code is the right one for this sale.",
						code, strings.ToLower(entry.Treatment.Label()), strings.ToLower(t.Label())), basisCOR})
				break
			}
		}
	}
	if entry.Treatment.VATTreatment() != c.Seller.VATRegistered {
		out = append(out, Finding{Fix, "atc",
			fmt.Sprintf("%s is registered against a %s, which does not belong on a document from a business that is %s.",
				code, strings.ToLower(entry.Treatment.Label()), vatWords(c.Seller.VATRegistered)), basisCOR})
	}
	return out
}

func vatWords(registered bool) string {
	if registered {
		return "VAT-registered"
	}
	return "not registered for VAT"
}

func documentTreatments(draft Draft, seller Seller) []TaxType {
	if !seller.VATRegistered {
		return []TaxType{PercentageTax}
	}
	return describeTreatmentMix(draft.Lines)
}

func checkInvoice(draft Draft, c Checker) []Finding {
	out := []Finding{}
	if len(draft.Lines) == 0 {
		out = append(out, Finding{Fix, "lines",
			"An invoice needs at least one line: what was done, how much of it, and at what cost.", basisS113})
	}
	for i, line := range draft.Lines {
		field := fmt.Sprintf("lines.%d", i)
		if strings.TrimSpace(line.Description) == "" {
			out = append(out, Finding{Fix, field + ".description",
				fmt.Sprintf("Line %d has no description. The nature of the service goes on the face of the invoice.", i+1), basisS113})
		}
		if line.Qty <= 0 {
			out = append(out, Finding{Fix, field + ".qty",
				fmt.Sprintf("Line %d has no quantity. The quantity goes on the face of the invoice — for a fixed fee, one.", i+1), basisS113})
		}
		if line.UnitPrice < 0 {
			out = append(out, Finding{Fix, field + ".unitPrice",
				fmt.Sprintf("Line %d has a negative unit cost. A refund or a reduction is a new document that references the original, not a minus figure on this one.", i+1), basisOwn})
		}
		if _, err := ParseTaxType(string(line.Treatment)); err != nil {
			out = append(out, Finding{Fix, field + ".treatment", err.Error(), basisOwn})
			continue
		}
		if c.Seller.VATRegistered && line.Treatment == PercentageTax {
			out = append(out, Finding{Fix, field + ".treatment",
				fmt.Sprintf("Line %d is marked a non-VAT sale, but you are registered for VAT. A VAT-registered person's sale of services is VATable, zero-rated or exempt.", i+1), basisS108})
		}
		if !c.Seller.VATRegistered && line.Treatment.VATTreatment() {
			out = append(out, Finding{Fix, field + ".treatment",
				fmt.Sprintf("Line %d is marked %s, but you are not registered for VAT. A non-VAT business issues a non-VAT document and charges no VAT on it.", i+1, strings.ToLower(line.Treatment.Label())), basisS116})
		}
		if line.Treatment == ZeroRated {
			out = append(out, Finding{Warn, field + ".treatment",
				fmt.Sprintf("Line %d is zero-rated. State the ground for it on the document — zero-rating is not the same as exemption, and the ground is what makes it stand up.", i+1), basisS108})
		}
	}

	totals := Compute(draft.Lines, draft.PriceIncludesVAT, c.Seller)
	if totals.Total <= 0 && len(draft.Lines) > 0 {
		out = append(out, Finding{Fix, "lines",
			"The invoice comes to nothing. An invoice records a sale; there is nothing here to record.", basisOwn})
	}
	out = append(out, checkBuyer(draft, c, totals.Total)...)
	if !c.Seller.VATRegistered {
		out = append(out, Finding{Note, "totals",
			fmt.Sprintf("You are not registered for VAT, so this document carries none. Sales like this one go into the percentage tax at %s per cent of gross receipts for the quarter — see Books of accounts for the running figure. %s.",
				c.Seller.PercentageTaxRate, VerifyNote), basisS116})
	}
	return out
}

func checkBuyer(draft Draft, c Checker, total Money) []Finding {
	out := []Finding{}
	threshold := c.Seller.BuyerDetailsThreshold
	needed := total >= threshold || draft.Buyer.VATRegistered

	if strings.TrimSpace(draft.Buyer.Name) == "" {
		level := Warn
		if needed {
			level = Fix
		}
		out = append(out, Finding{level, "buyer.name",
			fmt.Sprintf("The customer's name is not on the document. It is required at or above %s, and whenever the customer is VAT-registered. %s.",
				threshold.Pesos(), VerifyNote), basisS113})
	}
	if needed && strings.TrimSpace(draft.Buyer.Address) == "" {
		out = append(out, Finding{Fix, "buyer.address",
			fmt.Sprintf("The customer's address is required on a document of %s. %s.", total.Pesos(), VerifyNote), basisS113})
	}
	if needed && NormaliseTIN(draft.Buyer.TIN) == "" {
		out = append(out, Finding{Fix, "buyer.tin",
			fmt.Sprintf("The customer's taxpayer identification number is required on a document of %s. %s.", total.Pesos(), VerifyNote), basisS113})
	}
	if tin := NormaliseTIN(draft.Buyer.TIN); tin != "" {
		if err := ValidateTIN(tin); err != nil {
			out = append(out, Finding{Fix, "buyer.tin", "The customer's " + err.Error(), basisS113})
		}
	}
	if strings.TrimSpace(draft.Buyer.BusinessStyle) == "" && strings.TrimSpace(draft.Buyer.Name) != "" {
		out = append(out, Finding{Note, "buyer.businessStyle",
			"No business style for the customer. Where a document covers a professional fee, a commission or rent, the Code asks for the customer's business style — the trade name they operate under — alongside their name and address. If they trade under their registered name there is nothing to add.", basisS237})
	}
	return out
}

func checkReceipt(draft Draft, c Checker) []Finding {
	out := []Finding{}
	if len(draft.AppliedTo) == 0 {
		out = append(out, Finding{Fix, "appliedTo",
			"An official receipt acknowledges money against invoices already issued. Name at least one invoice this collection settles.", basisS237})
	}
	seen := map[int64]bool{}
	var applied Money
	for i, a := range draft.AppliedTo {
		field := fmt.Sprintf("appliedTo.%d", i)
		if seen[a.InvoiceNumber] {
			out = append(out, Finding{Fix, field,
				fmt.Sprintf("Invoice %d is named twice on this receipt. Put the whole amount on one line.", a.InvoiceNumber), basisOwn})
			continue
		}
		seen[a.InvoiceNumber] = true
		if a.Amount <= 0 {
			out = append(out, Finding{Fix, field,
				fmt.Sprintf("The amount applied to invoice %d is nothing. Leave the invoice off instead.", a.InvoiceNumber), basisOwn})
			continue
		}
		applied += a.Amount
		live, known := c.InvoiceLive[a.InvoiceNumber]
		if !known {
			out = append(out, Finding{Fix, field,
				fmt.Sprintf("There is no invoice %d on this register.", a.InvoiceNumber), basisOwn})
			continue
		}
		if !live {
			out = append(out, Finding{Fix, field,
				fmt.Sprintf("Invoice %d has been cancelled. A receipt cannot be applied to it.", a.InvoiceNumber), basisOwn})
			continue
		}
		if open, ok := c.Outstanding[a.InvoiceNumber]; ok && a.Amount > open {
			out = append(out, Finding{Fix, field,
				fmt.Sprintf("Invoice %d has %s open on it and this receipt applies %s. A receipt cannot settle more than the invoice it names.",
					a.InvoiceNumber, open.Pesos(), a.Amount.Pesos()), basisOwn})
		}
	}

	if draft.TaxWithheld < 0 {
		out = append(out, Finding{Fix, "taxWithheld",
			"Tax withheld cannot be negative.", basisOwn})
	}
	if draft.TaxWithheld > applied {
		out = append(out, Finding{Fix, "taxWithheld",
			fmt.Sprintf("The customer is shown as withholding %s against %s applied. The withholding cannot exceed what the receipt settles.", draft.TaxWithheld.Pesos(), applied.Pesos()), basisOwn})
	}
	if strings.TrimSpace(draft.PaymentMeans) == "" {
		out = append(out, Finding{Warn, "paymentMeans",
			"Say how the money came in — cash, cheque, bank transfer — so the cash receipts book can be tied back to the bank.", basisOwn})
	}
	if applied > 0 && draft.TaxWithheld > 0 {
		out = append(out, Finding{Note, "taxWithheld",
			fmt.Sprintf("Cash of %s plus tax withheld of %s settles %s. The withholding is yours to claim against your income tax on the customer's certificate — BIR Form 2307 — so ask for it.",
				(applied - draft.TaxWithheld).Pesos(), draft.TaxWithheld.Pesos(), applied.Pesos()), basisOwn})
	}
	return out
}
