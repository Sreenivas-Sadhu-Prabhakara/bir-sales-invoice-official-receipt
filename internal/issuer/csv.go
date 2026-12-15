package issuer

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// The exports are columnar, in the shape of the page they are copied onto: a
// date, the document number, who it was for, and then the money columns, with
// one totals row at the foot so the page foots. Amounts are written as plain
// decimals with both centavos, never as a formatted figure with a currency
// symbol or a thousands separator, so a spreadsheet reads them as numbers.

// WriteSalesJournalCSV writes the invoices of a window in columnar form.
func (r *Register) WriteSalesJournalCSV(w io.Writer, from, to Date) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"date", "invoice_no", "status", "customer", "customer_tin", "business_style", "atc",
		"vatable_sales", "zero_rated_sales", "exempt_sales", "non_vat_sales", "output_vat", "total",
	}); err != nil {
		return err
	}
	var totals Totals
	rows := r.DocumentsIn(Invoice, from, to)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Number < rows[j].Number })
	for _, doc := range rows {
		if doc.Status == Spoiled {
			continue
		}
		record := []string{
			doc.Date.String(), doc.Label, string(doc.Status),
			doc.Buyer.Name, FormatTIN(doc.Buyer.TIN), doc.Buyer.BusinessStyle, doc.ATC,
		}
		if doc.Status == Cancelled {
			// A cancelled invoice keeps its row so the numbers run unbroken,
			// and carries no figures so the column still foots.
			record = append(record, "0.00", "0.00", "0.00", "0.00", "0.00", "0.00")
		} else {
			record = append(record,
				doc.Totals.VATableSales.String(), doc.Totals.ZeroRated.String(), doc.Totals.Exempt.String(),
				doc.Totals.NonVAT.String(), doc.Totals.VAT.String(), doc.Totals.Total.String())
			totals.VATableSales += doc.Totals.VATableSales
			totals.ZeroRated += doc.Totals.ZeroRated
			totals.Exempt += doc.Totals.Exempt
			totals.NonVAT += doc.Totals.NonVAT
			totals.VAT += doc.Totals.VAT
			totals.Total += doc.Totals.Total
		}
		if err := out.Write(record); err != nil {
			return err
		}
	}
	if err := out.Write([]string{"", "TOTAL", "", "", "", "", "",
		totals.VATableSales.String(), totals.ZeroRated.String(), totals.Exempt.String(),
		totals.NonVAT.String(), totals.VAT.String(), totals.Total.String()}); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}

// WriteCashReceiptsCSV writes the official receipts of a window in columnar
// form: what came in, what the customer withheld, and which invoices it closed.
func (r *Register) WriteCashReceiptsCSV(w io.Writer, from, to Date) error {
	accounts := r.Accounts.Normalise()
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"date", "or_no", "status", "received_from", "customer_tin", "payment_means",
		"invoices_settled", "cash_" + slug(accounts.Cash), "tax_withheld", "accounts_receivable_credit",
	}); err != nil {
		return err
	}
	var cash, withheld, applied Money
	rows := r.DocumentsIn(Receipt, from, to)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Number < rows[j].Number })
	for _, doc := range rows {
		if doc.Status == Spoiled {
			continue
		}
		refs := make([]string, 0, len(doc.AppliedTo))
		for _, a := range doc.AppliedTo {
			refs = append(refs, strconv.FormatInt(a.InvoiceNumber, 10))
		}
		record := []string{
			doc.Date.String(), doc.Label, string(doc.Status),
			doc.Buyer.Name, FormatTIN(doc.Buyer.TIN), doc.PaymentMeans, strings.Join(refs, " "),
		}
		if doc.Status == Cancelled {
			record = append(record, "0.00", "0.00", "0.00")
		} else {
			record = append(record, doc.CashReceived.String(), doc.TaxWithheld.String(), doc.Applied().String())
			cash += doc.CashReceived
			withheld += doc.TaxWithheld
			applied += doc.Applied()
		}
		if err := out.Write(record); err != nil {
			return err
		}
	}
	if err := out.Write([]string{"", "TOTAL", "", "", "", "", "",
		cash.String(), withheld.String(), applied.String()}); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}

// WriteGeneralJournalCSV writes the raw double entry: one row per posting,
// with the debits and credits in their own columns and a totals row that must
// show the two equal. It is the file to hand a bookkeeper.
func (r *Register) WriteGeneralJournalCSV(w io.Writer, from, to Date) error {
	postings := r.Postings(from, to)
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"date", "book", "document", "account", "debit", "credit", "particulars", "customer_tin", "atc",
	}); err != nil {
		return err
	}
	for _, p := range postings {
		if err := out.Write([]string{
			p.Date.String(), p.Book.Label(), p.Label, p.Account,
			p.Debit.String(), p.Credit.String(), p.Particulars, p.TIN, p.ATC,
		}); err != nil {
			return err
		}
	}
	balance := Balance(postings)
	if err := out.Write([]string{"", "", "TOTAL", "",
		balance.Debits.String(), balance.Credits.String(), balanceWord(balance), "", ""}); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}

func balanceWord(b TrialBalance) string {
	if b.Balanced {
		return "debits equal credits"
	}
	return fmt.Sprintf("OUT OF BALANCE by %s — do not post this; it is a fault in the tool", (b.Debits - b.Credits).Pesos())
}

// slug turns an account title into something safe for a column heading.
func slug(title string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			out.WriteRune('_')
		}
	}
	return strings.Trim(out.String(), "_")
}
