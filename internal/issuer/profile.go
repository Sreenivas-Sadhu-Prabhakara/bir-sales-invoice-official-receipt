package issuer

import (
	"fmt"
	"sort"
	"strings"
)

// TaxType is how a sale is treated for the business taxes an invoice has to
// speak to. It is the thing an Alphanumeric Tax Code points at, and the thing
// that decides what the document has to show.
type TaxType string

const (
	// VATable is a sale of services subject to value-added tax.
	VATable TaxType = "vatable"
	// ZeroRated is a sale of services subject to value-added tax at nought
	// per cent, which is not the same thing as an exempt sale.
	ZeroRated TaxType = "zero-rated"
	// VATExempt is a sale not subject to value-added tax.
	VATExempt TaxType = "exempt"
	// PercentageTax is a sale by a person who is not VAT-registered, on which
	// the percentage tax falls instead.
	PercentageTax TaxType = "percentage"
)

// AllTaxTypes is every treatment, in the order the interface offers them.
func AllTaxTypes() []TaxType { return []TaxType{VATable, ZeroRated, VATExempt, PercentageTax} }

// Label is the treatment in words.
func (t TaxType) Label() string {
	switch t {
	case VATable:
		return "VATable sale of services"
	case ZeroRated:
		return "Zero-rated sale of services"
	case VATExempt:
		return "VAT-exempt sale"
	case PercentageTax:
		return "Non-VAT sale (percentage tax)"
	}
	return string(t)
}

// ParseTaxType reads a treatment.
func ParseTaxType(raw string) (TaxType, error) {
	t := TaxType(strings.ToLower(strings.TrimSpace(raw)))
	for _, candidate := range AllTaxTypes() {
		if t == candidate {
			return t, nil
		}
	}
	return "", fmt.Errorf("%q is not a tax treatment this tool knows", raw)
}

// VATTreatment reports whether the treatment belongs to a VAT-registered
// seller. A non-VAT seller cannot make a zero-rated or VAT-exempt sale,
// because neither phrase means anything on a document that carries no VAT.
func (t TaxType) VATTreatment() bool {
	return t == VATable || t == ZeroRated || t == VATExempt
}

// ATC is one Alphanumeric Tax Code the business is registered for, copied from
// its own Certificate of Registration (BIR Form 2303).
//
// This tool ships no codes of its own. It does not guess which code applies to
// a practice, because the Bureau prints the answer on the taxpayer's own
// certificate and a wrong code on a document is worse than a blank one.
type ATC struct {
	Code      string  `json:"code"`
	Describes string  `json:"describes"`
	Treatment TaxType `json:"treatment"`
	Note      string  `json:"note,omitempty"`
}

// NormaliseCode upper-cases and trims a code so "vs010 " and "VS010" are the
// same entry.
func NormaliseCode(raw string) string {
	return strings.ToUpper(strings.Join(strings.Fields(raw), ""))
}

// Validate checks the shape of a code, not its meaning. The codes are letters
// followed by digits, sometimes with a trailing letter; beyond that this tool
// takes whatever is printed on the certificate.
func (a ATC) Validate() error {
	code := NormaliseCode(a.Code)
	if code == "" {
		return fmt.Errorf("an Alphanumeric Tax Code needs the code itself, as printed on your Certificate of Registration")
	}
	if len(code) < 3 || len(code) > 8 {
		return fmt.Errorf("%q does not look like an Alphanumeric Tax Code", a.Code)
	}
	letters := 0
	for letters < len(code) && code[letters] >= 'A' && code[letters] <= 'Z' {
		letters++
	}
	if letters == 0 || letters > 4 {
		return fmt.Errorf("%q does not look like an Alphanumeric Tax Code: it should start with letters", a.Code)
	}
	digits := 0
	rest := code[letters:]
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	if digits < 2 {
		return fmt.Errorf("%q does not look like an Alphanumeric Tax Code: the letters should be followed by digits", a.Code)
	}
	for _, r := range rest[digits:] {
		if r < 'A' || r > 'Z' {
			return fmt.Errorf("%q does not look like an Alphanumeric Tax Code", a.Code)
		}
	}
	if strings.TrimSpace(a.Describes) == "" {
		return fmt.Errorf("say in your own words what %s covers, as it reads on your certificate", code)
	}
	if _, err := ParseTaxType(string(a.Treatment)); err != nil {
		return err
	}
	return nil
}

// Accounts is the chart of accounts the double-entry postings are written
// against. Titles are the business's own; these are only the defaults.
type Accounts struct {
	Receivable    string `json:"receivable"`
	ServiceIncome string `json:"serviceIncome"`
	OutputVAT     string `json:"outputVAT"`
	Cash          string `json:"cash"`
	Withholding   string `json:"withholding"`
}

// Normalise fills any title the user cleared with the default, because a
// posting with a blank account title is a posting nobody can post.
func (a Accounts) Normalise() Accounts {
	d := DefaultAccounts()
	if strings.TrimSpace(a.Receivable) == "" {
		a.Receivable = d.Receivable
	}
	if strings.TrimSpace(a.ServiceIncome) == "" {
		a.ServiceIncome = d.ServiceIncome
	}
	if strings.TrimSpace(a.OutputVAT) == "" {
		a.OutputVAT = d.OutputVAT
	}
	if strings.TrimSpace(a.Cash) == "" {
		a.Cash = d.Cash
	}
	if strings.TrimSpace(a.Withholding) == "" {
		a.Withholding = d.Withholding
	}
	return a
}

// Seller is the business as the Bureau has it registered. Every field here is
// one the document has to carry, and the one most often got wrong is the
// business style: it is the trade name the business operates under — the one
// registered with the Department of Trade and Industry or with the Securities
// and Exchange Commission — and not a description of what the business does.
type Seller struct {
	RegisteredName string `json:"registeredName"`
	BusinessStyle  string `json:"businessStyle"`
	TIN            string `json:"tin"`
	BranchCode     string `json:"branchCode"`
	Address        string `json:"address"`

	VATRegistered bool `json:"vatRegistered"`
	// EightPercentElected records that an individual has elected the eight per
	// cent income tax in lieu of the graduated rates and the percentage tax.
	// It changes what the period summary accrues, nothing on the document.
	EightPercentElected bool `json:"eightPercentElected"`

	VATRate               Rate   `json:"vatRate"`
	PercentageTaxRate     Rate   `json:"percentageTaxRate"`
	BuyerDetailsThreshold Money  `json:"buyerDetailsThreshold"`
	WithholdingRate       Rate   `json:"withholdingRate"`
	RegisteredActivity    string `json:"registeredActivity,omitempty"`
	RevenueDistrictOffice string `json:"revenueDistrictOffice,omitempty"`
	CertificateOfRegDate  Date   `json:"certificateOfRegistrationDate,omitempty"`
}

// NewSeller is an unconfigured business with this tool's starting figures.
func NewSeller() Seller {
	return Seller{
		VATRate:               DefaultVATRate,
		PercentageTaxRate:     DefaultPercentageTaxRate,
		BuyerDetailsThreshold: DefaultBuyerDetailsThreshold,
		WithholdingRate:       DefaultWithholdingRate,
	}
}

// Normalise puts back any rate the user cleared, so arithmetic downstream
// never meets a zero that was meant to be a rate.
func (s Seller) Normalise() Seller {
	if s.VATRate <= 0 {
		s.VATRate = DefaultVATRate
	}
	if s.PercentageTaxRate < 0 {
		s.PercentageTaxRate = DefaultPercentageTaxRate
	}
	if s.BuyerDetailsThreshold < 0 {
		s.BuyerDetailsThreshold = DefaultBuyerDetailsThreshold
	}
	if s.WithholdingRate < 0 {
		s.WithholdingRate = DefaultWithholdingRate
	}
	s.TIN = NormaliseTIN(s.TIN)
	s.BranchCode = NormaliseBranch(s.BranchCode)
	return s
}

// Validate refuses a profile that could not appear on a compliant document.
// It is deliberately strict about the seller and lenient about everything
// else: the seller's own details are known to the seller, and a document that
// goes out without them is not a document.
func (s Seller) Validate() error {
	if strings.TrimSpace(s.RegisteredName) == "" {
		return fmt.Errorf("the registered name of the business is required on every invoice and receipt")
	}
	if err := ValidateTIN(s.TIN); err != nil {
		return err
	}
	if strings.TrimSpace(s.Address) == "" {
		return fmt.Errorf("the registered address of the business is required on every invoice and receipt")
	}
	if s.VATRate <= 0 || s.VATRate > 10000 {
		return fmt.Errorf("a VAT rate of %s per cent is not a rate this tool will use", s.VATRate)
	}
	if s.PercentageTaxRate < 0 || s.PercentageTaxRate > 10000 {
		return fmt.Errorf("a percentage tax rate of %s per cent is not a rate this tool will use", s.PercentageTaxRate)
	}
	if s.WithholdingRate < 0 || s.WithholdingRate > 10000 {
		return fmt.Errorf("a withholding rate of %s per cent is not a rate this tool will use", s.WithholdingRate)
	}
	if s.BuyerDetailsThreshold < 0 {
		return fmt.Errorf("the buyer-details threshold cannot be negative")
	}
	return nil
}

// TINWithBranch renders the taxpayer identification number the way it is
// printed, with the branch code after it.
func (s Seller) TINWithBranch() string {
	tin := NormaliseTIN(s.TIN)
	if tin == "" {
		return ""
	}
	branch := NormaliseBranch(s.BranchCode)
	if branch == "" {
		return tin
	}
	return tin + "-" + branch
}

// DefaultTreatment is how this seller's ordinary sale is treated: a sale of
// services bearing VAT if the business is VAT-registered, and a non-VAT sale
// if it is not.
func (s Seller) DefaultTreatment() TaxType {
	if s.VATRegistered {
		return VATable
	}
	return PercentageTax
}

// NormaliseTIN strips everything but the digits, so 123-456-789-0000,
// 123456789 0000 and 1234567890000 are the same number.
func NormaliseTIN(raw string) string {
	var out strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// NormaliseBranch keeps the digits of a branch code and drops a leading run of
// them only when the user typed the TIN and the branch together.
func NormaliseBranch(raw string) string {
	digits := NormaliseTIN(raw)
	return digits
}

// ValidateTIN checks the shape of a taxpayer identification number: nine
// digits, optionally followed by a branch code. It cannot check that the
// number exists — nothing offline can — so it checks only what a typo usually
// breaks, the count of digits.
func ValidateTIN(raw string) error {
	digits := NormaliseTIN(raw)
	if digits == "" {
		return fmt.Errorf("a taxpayer identification number is required")
	}
	switch len(digits) {
	case 9, 12, 13, 14:
		return nil
	default:
		return fmt.Errorf("%q is %d digits: a taxpayer identification number is nine digits, with a branch code after it", raw, len(digits))
	}
}

// FormatTIN groups a nine-digit number as it is printed, and leaves anything
// else as the digits the user typed.
func FormatTIN(raw string) string {
	digits := NormaliseTIN(raw)
	if len(digits) < 9 {
		return digits
	}
	head := digits[0:3] + "-" + digits[3:6] + "-" + digits[6:9]
	if len(digits) == 9 {
		return head
	}
	return head + "-" + digits[9:]
}

// Catalog is the set of Alphanumeric Tax Codes the business has registered,
// keyed by the normalised code.
type Catalog map[string]ATC

// Put adds or replaces a code.
func (c Catalog) Put(entry ATC) (ATC, error) {
	if err := entry.Validate(); err != nil {
		return ATC{}, err
	}
	entry.Code = NormaliseCode(entry.Code)
	entry.Describes = strings.TrimSpace(entry.Describes)
	entry.Note = strings.TrimSpace(entry.Note)
	c[entry.Code] = entry
	return entry, nil
}

// Find looks a code up.
func (c Catalog) Find(code string) (ATC, bool) {
	entry, ok := c[NormaliseCode(code)]
	return entry, ok
}

// Sorted lists the codes in code order, which is how a certificate prints
// them.
func (c Catalog) Sorted() []ATC {
	out := make([]ATC, 0, len(c))
	for _, entry := range c {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// ForTreatment lists the codes registered against one treatment.
func (c Catalog) ForTreatment(t TaxType) []ATC {
	out := []ATC{}
	for _, entry := range c.Sorted() {
		if entry.Treatment == t {
			out = append(out, entry)
		}
	}
	return out
}
