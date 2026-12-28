package receipts

import (
	"fmt"
	"strings"
	"time"
)

// DocType is one of the four documents a logistics business issues.
type DocType string

const (
	// Invoice is the sales or service invoice: the primary evidence of a sale
	// of goods or services since the Ease of Paying Taxes Act (RA 11976).
	Invoice DocType = "SI"
	// OfficialReceipt acknowledges money received; a supplementary document.
	OfficialReceipt DocType = "OR"
	// DeliveryReceipt travels with the cargo and is signed by the consignee.
	DeliveryReceipt DocType = "DR"
	// BillingStatement asks a customer to pay the invoices listed on it.
	BillingStatement DocType = "BS"
)

// AllDocTypes in the order the interface shows them.
func AllDocTypes() []DocType {
	return []DocType{Invoice, OfficialReceipt, DeliveryReceipt, BillingStatement}
}

// Label is the plain name of a document type.
func (t DocType) Label() string {
	switch t {
	case Invoice:
		return "Invoice"
	case OfficialReceipt:
		return "Official receipt"
	case DeliveryReceipt:
		return "Delivery receipt"
	case BillingStatement:
		return "Billing statement"
	}
	return string(t)
}

// ParseDocType accepts the short code in any case.
func ParseDocType(raw string) (DocType, error) {
	t := DocType(strings.ToUpper(strings.TrimSpace(raw)))
	for _, known := range AllDocTypes() {
		if t == known {
			return t, nil
		}
	}
	return "", fmt.Errorf("%q is not a document type: use SI, OR, DR or BS", raw)
}

// Treatment is how a line is taxed for VAT.
type Treatment string

const (
	Vatable   Treatment = "vatable"
	Exempt    Treatment = "exempt"
	ZeroRated Treatment = "zero"
)

// Status of a serial in the book. A serial, once used, is never deleted: a
// cancelled document is kept as void, a ruined unused leaf as spoiled.
type Status string

const (
	Issued  Status = "issued"
	Void    Status = "void"
	Spoiled Status = "spoiled"
)

// Withholding is the answer to one question on an invoice: does this customer
// have to withhold creditable tax from the payment? Empty means nobody was
// asked, as on every invoice issued before the tool asked it.
type Withholding string

const (
	WithholdingYes Withholding = "yes"
	WithholdingNo  Withholding = "no"
)

const (
	// CWTLineFrom is the first day on which an invoice for a sale subject to
	// creditable withholding tax must show that tax on its own line. Revenue
	// Regulations No. 6-2026, published 1 October 2026 and in force fifteen
	// days later; Revenue Memorandum Circular No. 112-2026.
	// https://www.grantthornton.com.ph/insights/articles-and-updates1/tax-notes/bir-requires-creditable-withholding-tax-to-be-shown-separately-on-invoices/
	CWTLineFrom = "2026-10-16"
	// CWTLineLabel is one of the three wordings the circular accepts.
	CWTLineLabel = "Less: Creditable Withholding Tax"
)

// DateLayout is the only date format the book stores.
const DateLayout = "2006-01-02"

// CheckDate validates a YYYY-MM-DD date and returns it trimmed.
func CheckDate(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if _, err := time.Parse(DateLayout, s); err != nil {
		return "", fmt.Errorf("%q is not a date (YYYY-MM-DD)", raw)
	}
	return s, nil
}

// NormaliseTIN reads a TIN with or without dashes: nine digits, optionally
// followed by a three- or five-digit branch code. It checks shape only; it
// cannot tell whether the BIR issued the number.
func NormaliseTIN(raw string) (string, error) {
	var digits strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == '-' || r == ' ':
		default:
			return "", fmt.Errorf("TIN %q has a character that is not a digit", raw)
		}
	}
	d := digits.String()
	switch len(d) {
	case 0:
		return "", nil
	case 9:
		return d[0:3] + "-" + d[3:6] + "-" + d[6:9] + "-000", nil
	case 12, 14:
		return d[0:3] + "-" + d[3:6] + "-" + d[6:9] + "-" + d[9:], nil
	}
	return "", fmt.Errorf("TIN %q should be 9 digits plus a 3- or 5-digit branch code", raw)
}

// Settings are the business's registration details and the rates the tool
// uses. Every rate and threshold is editable because the rules change.
type Settings struct {
	RegisteredName string `json:"registeredName"`
	TradeName      string `json:"tradeName"`
	TIN            string `json:"tin"`
	Address        string `json:"address"`
	VATRegistered  bool   `json:"vatRegistered"`
	// InvoiceTitle is printed at the head of an invoice, as on the ATP form.
	InvoiceTitle string `json:"invoiceTitle"`
	// NonVATNotice is printed on documents of a non-VAT seller.
	NonVATNotice string `json:"nonVatNotice"`
	// VATRate is the output VAT rate in basis points (check current rules).
	VATRate BasisPoints `json:"vatRate"`
	// BuyerInfoThreshold is the invoice amount at or above which the buyer's
	// name, address and TIN must be shown (check current rules).
	BuyerInfoThreshold Centavos `json:"buyerInfoThreshold"`
	// CWTRate is the creditable withholding rate customers are expected to
	// deduct from payments for the service (check current rules).
	CWTRate BasisPoints `json:"cwtRate"`
	// LowWater is how many unused serials left in a series triggers the
	// warning to apply for the next ATP.
	LowWater int64 `json:"lowWater"`
}

// DefaultSettings are the starting values. Each is a parameter, not a ruling.
func DefaultSettings() Settings {
	return Settings{
		VATRegistered:      true,
		InvoiceTitle:       "SERVICE INVOICE",
		NonVATNotice:       "THIS DOCUMENT IS NOT VALID FOR CLAIM OF INPUT TAX",
		VATRate:            1200,
		BuyerInfoThreshold: 1000_00,
		CWTRate:            200,
		LowWater:           50,
	}
}

// Validate checks settings and normalises the TIN.
func (s *Settings) Validate() error {
	s.RegisteredName = strings.TrimSpace(s.RegisteredName)
	s.TradeName = strings.TrimSpace(s.TradeName)
	s.Address = strings.TrimSpace(s.Address)
	s.InvoiceTitle = strings.TrimSpace(s.InvoiceTitle)
	s.NonVATNotice = strings.TrimSpace(s.NonVATNotice)
	tin, err := NormaliseTIN(s.TIN)
	if err != nil {
		return err
	}
	s.TIN = tin
	if s.InvoiceTitle == "" {
		s.InvoiceTitle = "INVOICE"
	}
	if s.VATRate < 0 || s.VATRate > 50_00 {
		return fmt.Errorf("a VAT rate of %s is outside 0–50%%", FormatRate(s.VATRate))
	}
	if s.CWTRate < 0 || s.CWTRate > 50_00 {
		return fmt.Errorf("a withholding rate of %s is outside 0–50%%", FormatRate(s.CWTRate))
	}
	if s.BuyerInfoThreshold < 0 || s.BuyerInfoThreshold > maxAmount {
		return fmt.Errorf("the buyer-information threshold must be zero or more")
	}
	if s.LowWater < 0 {
		return fmt.Errorf("the low-water mark must be zero or more")
	}
	return nil
}

// ReadyToIssue says whether the seller details a BIR document must carry are
// filled in.
func (s Settings) ReadyToIssue() error {
	var missing []string
	if s.RegisteredName == "" {
		missing = append(missing, "registered name")
	}
	if s.TIN == "" {
		missing = append(missing, "TIN")
	}
	if s.Address == "" {
		missing = append(missing, "business address")
	}
	if len(missing) > 0 {
		return fmt.Errorf("set the business's %s in Settings before issuing", strings.Join(missing, ", "))
	}
	return nil
}

// Party is the buyer, payer or consignee named on a document.
type Party struct {
	Name          string `json:"name"`
	TIN           string `json:"tin"`
	Address       string `json:"address"`
	VATRegistered bool   `json:"vatRegistered"`
}

// Line is one item on an invoice or delivery receipt.
type Line struct {
	Description string    `json:"description"`
	Quantity    Milli     `json:"quantity"`
	Unit        string    `json:"unit"`
	UnitPrice   Centavos  `json:"unitPrice"`
	Amount      Centavos  `json:"amount"`
	Treatment   Treatment `json:"treatment"`
}

// Totals is the VAT breakdown a BIR invoice shows.
type Totals struct {
	VatableSales Centavos `json:"vatableSales"`
	VAT          Centavos `json:"vat"`
	ExemptSales  Centavos `json:"exemptSales"`
	ZeroRated    Centavos `json:"zeroRatedSales"`
	NonVATSales  Centavos `json:"nonVatSales"`
	Total        Centavos `json:"total"`
	// CWT is the withholding line of an invoice. Total does not change with
	// it: the customer pays Total less CWT and covers the rest with a 2307.
	CWT Centavos `json:"cwt,omitempty"`
}

// Application is part of an official receipt paying one invoice. Cash is what
// was handed over; CWT is what the customer withheld and must cover with a
// BIR Form 2307. Together they settle Cash+CWT of the invoice.
type Application struct {
	InvoiceSerial int64    `json:"invoiceSerial"`
	Cash          Centavos `json:"cash"`
	CWT           Centavos `json:"cwt"`
	// ExpectedCWT is the invoice's own rate, or else the configured one, on the VAT-exclusive part settled.
	ExpectedCWT Centavos `json:"expectedCwt"`
}

// Trip is the logistics detail on a delivery receipt.
type Trip struct {
	PlateNo     string `json:"plateNo"`
	Driver      string `json:"driver"`
	Origin      string `json:"origin"`
	Destination string `json:"destination"`
}

// Document is one used serial: issued, void or spoiled.
type Document struct {
	Type     DocType `json:"type"`
	Serial   int64   `json:"serial"`
	SeriesID string  `json:"seriesId"`
	Date     string  `json:"date"`
	Status   Status  `json:"status"`

	Buyer            Party       `json:"buyer"`
	Lines            []Line      `json:"lines,omitempty"`
	PricesIncludeVAT bool        `json:"pricesIncludeVat,omitempty"`
	VATRate          BasisPoints `json:"vatRate"`
	SellerVAT        bool        `json:"sellerVat"`
	Totals           Totals      `json:"totals"`
	Withholding      Withholding `json:"withholding,omitempty"`
	CWTRate          BasisPoints `json:"cwtRate,omitempty"`

	Applied      []Application `json:"applied,omitempty"`
	Form2307     bool          `json:"form2307,omitempty"`
	Form2307Date string        `json:"form2307Date,omitempty"`

	Billed []int64 `json:"billed,omitempty"`
	Trip   *Trip   `json:"trip,omitempty"`

	Reference  string `json:"reference,omitempty"`
	Notes      string `json:"notes,omitempty"`
	VoidReason string `json:"voidReason,omitempty"`
	VoidedOn   string `json:"voidedOn,omitempty"`
	// Manual is true when the serial was recorded from a handwritten or
	// pre-printed leaf rather than assigned by the tool.
	Manual bool `json:"manual,omitempty"`
}

// WithholdingOpen reports an issued invoice of the period in which the line is
// required that does not say whether the customer withholds.
func (d Document) WithholdingOpen() bool {
	return d.Type == Invoice && d.Status == Issued && d.Withholding == "" && d.Date >= CWTLineFrom
}

// CWT is the total withheld on an official receipt.
func (d Document) CWT() Centavos {
	var sum Centavos
	for _, a := range d.Applied {
		sum += a.CWT
	}
	return sum
}
