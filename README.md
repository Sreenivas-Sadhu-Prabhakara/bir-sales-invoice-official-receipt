# BIR Sales Invoice / Official Receipt Issuer (PH)

Issue Philippine **sales invoices** and **official receipts** from your own registered number
series — in order, never twice, never back-dated — with every field the National Internal Revenue
Code puts on the face of the document, the Alphanumeric Tax Code from your own Certificate of
Registration, the VAT or non-VAT breakdown worked once so the figures reconcile, and a
**double-entry export to your books of accounts**.

One Go binary, no dependencies outside the standard library, no network access, one JSON file on
your own machine.

Explainer: <https://sreenivas-sadhu-prabhakara.github.io/bir-sales-invoice-official-receipt/>

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source
tools for micro and small businesses in India and the Philippines.

## What it does

Since the **Ease of Paying Taxes Act (Republic Act No. 11976)** the **invoice** — not the official
receipt — is the principal document for a sale of services. The invoice records the sale; the
receipt acknowledges the money when it comes in. This tool issues both, and does five things a
numbered invoice pad and a spreadsheet do badly.

**It controls the numbers.** You register the range you are authorised to use: first and last
number, the title exactly as printed on the form, the Authority to Print number and date, and a
validity if your authority states one. From then on the tool hands out the next number and only the
next number — never outside the range, never twice, never skipping one. Invoices and receipts are
numbered separately. A control sheet per range shows what has been issued, cancelled and spoiled,
how many are left, which number is next, and every unaccounted-for number below the highest used.

**It will not let a document out with a mandated field missing.** Every draft is checked as you type
and again before a number is spent: the date of the transaction, the quantity, unit cost and
description of the service; your registered name, business style, address and TIN with branch code;
the customer's name, address and TIN once the sale is one that needs them. Each finding names the
rule it rests on, or says plainly that it is this tool's own convention. A finding marked *fix*
blocks the document; warnings and notes do not.

**It gets the VAT or non-VAT breakdown right, and it knows which one you are.** A VAT-registered
seller's invoice splits the sale into VATable, zero-rated and VAT-exempt parts with the VAT shown
separately. A seller who is not registered for VAT charges none, and no line on their document may
claim otherwise. Prices may be typed VAT-inclusive or VAT-exclusive; either way the sale figures plus
the VAT add to the total exactly, because the VAT is worked **once, on the sum of the VATable
lines** — never line by line, which would let the printed VAT drift a centavo per line away from the
rate times the printed VATable sales.

**It records your Alphanumeric Tax Code, and it will not guess one.** The codes you are registered
for are printed on your own **Certificate of Registration (BIR Form 2303)**. This tool ships none:
you copy yours in, say what each covers and which treatment it belongs to, and the tool then checks
that the code on a document is one you registered and does not contradict your VAT status. Sales are
totalled by code, which is the grouping a return asks for.

**It posts to the books of accounts.** Every live document becomes double entry — an invoice debits
receivables with the total and credits service income with the sale and output VAT with the tax; a
receipt debits cash with what came in and creditable withholding tax with what the customer kept
back, and credits receivables with what it settled. Debits equal credits and the page says so.
Exports: sales journal, cash receipts book, and the raw double entry, each footing to a totals row.

**Corrections are new documents.** Nothing is ever edited and nothing is ever deleted. A document
issued in error is **cancelled** with a reason, keeping its number, its contents and its place in the
run, and the correction goes out on the next number citing the one it replaces. A form torn or
misprinted before anything was written on it is recorded as **spoiled**, so the run has no
unexplained hole. An invoice with a live receipt against it cannot be cancelled until the receipt
is.

## Who it's for

Philippine **professionals, agencies and service MSMEs**: consultants, accountants, architects,
engineers, lawyers, doctors and clinics, design and marketing agencies, IT and bookkeeping
practices, trainers and freelancers — anyone registered with the Bureau who issues documents from
printed booklets or loose-leaf forms and keeps manual or loose-leaf books of accounts. If you run a
BIR-accredited computerised accounting system, your invoices come out of that; this tool is for
everybody else and does not pretend to be one.

## The named rules it implements

| Rule | Instrument | In the tool |
|---|---|---|
| An invoice is issued for each sale of goods or services; the invoice, not the official receipt, is the principal document for a sale of services | National Internal Revenue Code (NIRC), s. 237, as amended by the Ease of Paying Taxes Act, **RA 11976** | Sales counted from invoices on the invoice date; the official receipt is supplementary and acknowledges a collection against invoices already issued |
| The name, **business style** and address of the purchaser on a document covering professional fees, commissions, compensations or rentals | NIRC s. 237 | Business style is a field of its own on both seller and customer, with the interface saying what it actually is — the trade name, not a description of the trade |
| Invoicing requirements of a VAT-registered person: seller's name and TIN; VAT shown as a separate item; date, quantity, unit cost and description; purchaser's name, address and TIN at or above the threshold or where the purchaser is VAT-registered | NIRC s. 113 | Each is a check that blocks the document; the buyer-details threshold is a parameter you set |
| Value-added tax on the sale of services | NIRC s. 108 | Default 12%, editable, worked once on the sum of the VATable lines; zero-rated and exempt sales shown as their own figures |
| Percentage tax on a person not registered for VAT whose sales do not exceed the threshold | NIRC s. 116 | A non-VAT profile charges no VAT; the period summary accrues the percentage tax at your rate, on both possible bases |
| Invoices printed only under authority from the Commissioner | NIRC s. 238; Authority to Print applied for on **BIR Form 1906** | Every number belongs to a registered range carrying its authority number and date; nothing dated before that date or after a validity you entered |
| The taxes and Alphanumeric Tax Codes a taxpayer is registered for | **Certificate of Registration, BIR Form 2303** | You enter the codes from your own certificate; the tool ships none, checks the code on a document is one of yours, and totals sales by code |
| Certificate of creditable tax withheld at source | **BIR Form 2307** | The withholding on a receipt is debited to creditable withholding tax in the cash receipts book, with a prompt to ask the customer for the certificate |

Every rate and threshold not fixed above is a parameter, labelled **"verify against the current BIR
issuance"** in the interface: the VAT rate (12%), the percentage tax rate (3%), the buyer-details
threshold, the expected withholding rate (10%, shown for comparison only), the VAT registration
threshold (reference only), and the low-series warning (50 numbers left — this tool's own
convention). All of them live in one file, `internal/issuer/params.go`.

## Install and run

Go 1.25 or later. Nothing outside the standard library.

```sh
# build it once, then run the binary anywhere
go build -o bir-sales-invoice-official-receipt .
./bir-sales-invoice-official-receipt

# or run it straight from the source directory
go run .

# choose a different port or data file
./bir-sales-invoice-official-receipt -addr 127.0.0.1:8244 -data ~/invoices.json

# the checks
gofmt -l .
go vet ./...
go test ./...
```

Then open <http://127.0.0.1:8080/>. It binds to the loopback address and is not reachable from your
network unless you deliberately change `-addr`.

Start under **Registration**: your registered name, business style, TIN with branch code and
address; whether you are registered for VAT; the Alphanumeric Tax Codes from your Form 2303; and the
number range from your Authority to Print. Nothing can be issued until a range is registered.

### What it stores

One JSON file at the path given by `-data`, written with owner-only permissions and written
atomically — to a temporary file in the same directory, then renamed into place — so an interrupted
write cannot corrupt what you already had. Money is held in memory as **integer centavos** and
stored as decimal strings; it never touches a binary float. Back it up by copying that one file.

Nothing leaves your machine: the interface is embedded in the binary, the tool binds to loopback,
and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no
update check, no third-party script or font, and no connection to any Bureau system.

## Scope and accuracy — what it does NOT do

- **It files nothing and submits nothing.** It is connected to no Bureau system and prepares no
  return. The percentage tax figure is a running total for your own reference, not a return.
- **It ships no Alphanumeric Tax Codes.** Not one. They come off your own Form 2303, because a wrong
  code on a legally significant document is worse than a blank one.
- **It does not decide whether the percentage tax falls on sales or on receipts.** Section 116
  speaks of gross sales or receipts and the EOPT Act moved services from a collection basis to an
  invoice basis for VAT purposes; we could not settle which base a current return takes, so the tool
  shows both, side by side, and tells you to verify.
- **It computes no income tax, no withholding obligation and no VAT return.** The expected
  withholding figure is shown beside what the customer actually withheld as a prompt to ask a
  question; the rate that really applies depends on the income payment, on whether the payee is an
  individual or a corporation, and on the payee's own sworn declaration.
- **It has no senior citizen or PWD discount engine** — see the companion
  [BIR Receipt & SC/PWD Discount Engine](https://sreenivas-sadhu-prabhakara.github.io/bir-receipt-sc-pwd-discount-engine/).
- **It issues no delivery receipts or billing statements, chases no Form 2307s and transmits
  nothing to EIS** — see the companion
  [BIR Serial-Compliant Receipt Book](https://sreenivas-sadhu-prabhakara.github.io/bir-serial-compliant-receipt-book-ph/).
- **It writes the sales side of your books only.** It knows nothing about what you bought, so there
  is no purchase journal and no cash disbursements book, and the trial balance it shows is of the
  postings it made and nothing else.
- **It is not a BIR-accredited computerised accounting system** and does not claim to be one. It
  prepares documents and book entries for you to issue and to copy into your registered books.
- **It knows only what you typed.** A document you did not record cannot appear; a number typed
  wrongly stays wrong. The documents it prints are compliant only to the extent that the details you
  entered are the details on your own registration and Authority to Print.
- **It is not legal or tax advice.** Confirm your registered details, your codes, your number ranges
  and every rate with your Certificate of Registration, your Authority to Print, your revenue
  district office or your accountant.

## Layout

```
main.go                     flags, listener, embedded web interface
server.go                   stdlib net/http JSON API over the store
store.go                    one local JSON file, atomic owner-only writes
internal/issuer/            every rule, pure: no clock, no files, no network
  date.go                     a calendar day, with no time and no zone
  money.go                    centavos, thousandths, basis points; exact allocation
  params.go                   every default figure, in one place
  profile.go                  the seller as registered; the ATC catalog
  series.go                   number ranges and the control sheet
  documents.go                invoices and receipts; the VAT / non-VAT breakdown
  checks.go                   the field checks, each citing its rule
  register.go                 append-only issuance, cancellation, spoilage, settlement
  books.go                    double-entry postings, trial balance, period summary
  csv.go                      the three columnar exports
web/                        the local interface, embedded in the binary
docs/                       the explainer site published on GitHub Pages
```

## Licence

MIT. See [LICENSE](LICENSE).
