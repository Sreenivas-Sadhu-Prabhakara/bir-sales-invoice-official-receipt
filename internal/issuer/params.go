package issuer

// Every figure this tool starts with is named here, in one place, so there is
// one thing to read and one thing to change. All of them are defaults that the
// user overrides in the interface — none of them is asserted as current law,
// and each one carries the same instruction in the interface and the README:
// verify against the current BIR issuance.
//
// Where a figure could not be sourced with confidence, this tool ships no
// figure at all rather than a plausible one. There is no table of Alphanumeric
// Tax Codes in this package for exactly that reason: the codes a business is
// registered for are printed on its own Certificate of Registration, BIR Form
// 2303, and that document is the only place this tool will take them from.
const (
	// DefaultVATRate is twelve per cent, the rate on a sale of services under
	// section 108 of the National Internal Revenue Code. Editable.
	DefaultVATRate Rate = 1200

	// DefaultPercentageTaxRate is three per cent of gross quarterly receipts,
	// the rate under section 116 for a person whose sales do not exceed the
	// VAT threshold and who is not VAT-registered. It was temporarily reduced
	// to one per cent for a period under Republic Act No. 11534 and has since
	// returned to three. Editable, and verify it before you file.
	DefaultPercentageTaxRate Rate = 300

	// DefaultVATThreshold is the gross annual sales figure above which
	// registration for VAT is required. Editable, and it has been adjusted by
	// statute before. In centavos.
	DefaultVATThreshold Money = 300000000

	// DefaultBuyerDetailsThreshold is the sale value at or above which this
	// tool insists on the buyer's name, address and taxpayer identification
	// number on the face of the invoice. The threshold in the Code has been
	// amended, so this is a default to be set to whatever the current issuance
	// says. In centavos.
	DefaultBuyerDetailsThreshold Money = 50000

	// DefaultWithholdingRate is the rate this tool suggests for the expected
	// creditable withholding tax on a professional fee, used only to show
	// beside what the customer actually withheld. The real rate depends on the
	// income payment, on whether the payee is an individual or a corporation,
	// and on the sworn declaration the payee filed. Editable, and the tool
	// never files anything on it.
	DefaultWithholdingRate Rate = 1000

	// LowSerialsWarning is how many numbers may be left in the open series
	// before the tool starts saying so. This tool's own convention.
	LowSerialsWarning = 50
)

// VerifyNote is the label every rate and threshold in the interface carries.
const VerifyNote = "verify against the current BIR issuance"

// DefaultAccounts is the chart of accounts the postings are written against.
// The Bureau does not prescribe account titles — a business's chart of
// accounts is its own — so these are the ordinary titles for a service
// business and every one of them is editable.
func DefaultAccounts() Accounts {
	return Accounts{
		Receivable:    "Accounts Receivable",
		ServiceIncome: "Service Income",
		OutputVAT:     "Output VAT Payable",
		Cash:          "Cash on Hand",
		Withholding:   "Creditable Withholding Tax",
	}
}
