package receipts

import (
	"encoding/csv"
	"io"
	"strings"
)

// EISFormat names the layout of the e-invoicing export. It is this tool's own
// layout of the data elements, not the BIR's transmission schema.
const EISFormat = "openmsme-eis-ready/1"

// EISExport is every invoice and official receipt of a period with each data
// element in its own field and every amount as an exact decimal string.
type EISExport struct {
	Format    string        `json:"format"`
	Notice    string        `json:"notice"`
	From      string        `json:"from"`
	To        string        `json:"to"`
	Seller    EISParty      `json:"seller"`
	Documents []EISDocument `json:"documents"`
}

// EISParty is a seller or buyer with the TIN split from its branch code.
type EISParty struct {
	Name          string `json:"registeredName"`
	TradeName     string `json:"tradeName,omitempty"`
	TIN           string `json:"tin"`
	BranchCode    string `json:"branchCode"`
	Address       string `json:"address"`
	VATRegistered bool   `json:"vatRegistered"`
}

// EISLine is one line of an invoice.
type EISLine struct {
	LineNo      int    `json:"lineNo"`
	Description string `json:"description"`
	Quantity    string `json:"quantity"`
	Unit        string `json:"unit,omitempty"`
	UnitPrice   string `json:"unitPrice"`
	Amount      string `json:"amount"`
	VAT         string `json:"vatTreatment"`
}

// EISPayment is one invoice settled by an official receipt.
type EISPayment struct {
	InvoiceSerial string `json:"invoiceSerial"`
	Cash          string `json:"cash"`
	Withheld      string `json:"creditableWithholdingTax"`
}

// EISDocument is one document.
type EISDocument struct {
	Type             DocType      `json:"documentType"`
	Title            string       `json:"title"`
	Serial           string       `json:"serialNumber"`
	IssueDate        string       `json:"issueDate"`
	Status           Status       `json:"status"`
	VoidReason       string       `json:"voidReason,omitempty"`
	Buyer            EISParty     `json:"buyer"`
	PricesIncludeVAT bool         `json:"pricesIncludeVat"`
	VATRate          string       `json:"vatRatePercent"`
	Lines            []EISLine    `json:"lines,omitempty"`
	Payments         []EISPayment `json:"payments,omitempty"`
	VatableSales     string       `json:"vatableSales"`
	VAT              string       `json:"vatAmount"`
	ExemptSales      string       `json:"vatExemptSales"`
	ZeroRated        string       `json:"zeroRatedSales"`
	NonVATSales      string       `json:"nonVatSales"`
	Total            string       `json:"totalAmount"`
	CWT              string       `json:"creditableWithholdingTax,omitempty"`
	CWTRate          string       `json:"creditableWithholdingRatePercent,omitempty"`
	NetPayable       string       `json:"netAmountPayable,omitempty"`
	ATPNumber        string       `json:"atpNumber"`
	ATPDate          string       `json:"atpDate"`
	RangeFrom        string       `json:"approvedSeriesFrom"`
	RangeTo          string       `json:"approvedSeriesTo"`
	Reference        string       `json:"reference,omitempty"`
}

func splitTIN(tin string) (string, string) {
	if len(tin) > 11 {
		return tin[:11], tin[12:]
	}
	return tin, ""
}

func eisParty(name, trade, tin, address string, vat bool) EISParty {
	t, branch := splitTIN(tin)
	return EISParty{Name: name, TradeName: trade, TIN: t, BranchCode: branch, Address: address, VATRegistered: vat}
}

// ExportEIS builds the e-invoicing data for invoices and official receipts
// dated from..to. Spoiled leaves are left out: no document was issued on them.
func (b *Book) ExportEIS(from, to string) (EISExport, error) {
	sum, err := b.Summarise(from, to) // validates the period
	if err != nil {
		return EISExport{}, err
	}
	s := b.Settings
	out := EISExport{
		Format: EISFormat,
		Notice: "Data elements of each invoice and receipt, one field each. This is not the BIR EIS transmission " +
			"schema: map these fields to the current EIS technical specification before any submission.",
		From: sum.From, To: sum.To,
		Seller:    eisParty(s.RegisteredName, s.TradeName, s.TIN, s.Address, s.VATRegistered),
		Documents: []EISDocument{},
	}
	for _, d := range b.Documents {
		if d.Date < sum.From || d.Date > sum.To || d.Status == Spoiled {
			continue
		}
		if d.Type != Invoice && d.Type != OfficialReceipt {
			continue
		}
		series, _ := b.FindSeries(d.SeriesID)
		var sr Series
		if series != nil {
			sr = *series
		}
		title := "OFFICIAL RECEIPT"
		if d.Type == Invoice {
			title = s.InvoiceTitle
		}
		e := EISDocument{
			Type: d.Type, Title: title, Serial: b.Display(d), IssueDate: d.Date, Status: d.Status,
			VoidReason: d.VoidReason, Reference: d.Reference,
			Buyer:            eisParty(d.Buyer.Name, "", d.Buyer.TIN, d.Buyer.Address, d.Buyer.VATRegistered),
			PricesIncludeVAT: d.PricesIncludeVAT,
			VATRate:          strings.TrimSuffix(FormatRate(d.VATRate), "%"),
			VatableSales:     PlainPesos(d.Totals.VatableSales), VAT: PlainPesos(d.Totals.VAT),
			ExemptSales: PlainPesos(d.Totals.ExemptSales), ZeroRated: PlainPesos(d.Totals.ZeroRated),
			NonVATSales: PlainPesos(d.Totals.NonVATSales), Total: PlainPesos(d.Totals.Total),
			ATPNumber: sr.ATPNumber, ATPDate: sr.ATPDate,
			RangeFrom: FormatSerial(sr.From, sr.Width()), RangeTo: FormatSerial(sr.To, sr.Width()),
		}
		if d.Withholding == WithholdingYes {
			e.CWT, e.NetPayable = PlainPesos(d.Totals.CWT), PlainPesos(d.Totals.Total-d.Totals.CWT)
			e.CWTRate = strings.TrimSuffix(FormatRate(d.CWTRate), "%")
		}
		for i, l := range d.Lines {
			e.Lines = append(e.Lines, EISLine{
				LineNo: i + 1, Description: l.Description, Quantity: FormatQuantity(l.Quantity), Unit: l.Unit,
				UnitPrice: PlainPesos(l.UnitPrice), Amount: PlainPesos(l.Amount), VAT: string(l.Treatment),
			})
		}
		for _, a := range d.Applied {
			e.Payments = append(e.Payments, EISPayment{
				InvoiceSerial: b.invoiceDisplay(a.InvoiceSerial), Cash: PlainPesos(a.Cash), Withheld: PlainPesos(a.CWT),
			})
		}
		out.Documents = append(out.Documents, e)
	}
	return out, nil
}

// WriteSalesJournalCSV writes the invoices of a summary as a sales journal.
func WriteSalesJournalCSV(w io.Writer, s Summary) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"date", "invoice_no", "status", "buyer", "buyer_tin", "vatable_sales", "vat",
		"vat_exempt_sales", "zero_rated_sales", "non_vat_sales", "total", "note", "less_creditable_withholding_tax"})
	for _, r := range s.SalesJournal {
		t := r.Totals
		cwt := "" // no line on the invoice: blank, not a reassuring 0.00
		if r.Withholding == WithholdingYes {
			cwt = PlainPesos(t.CWT)
		}
		_ = out.Write([]string{r.Date, r.Display, string(r.Status), safeCell(r.Buyer), r.TIN,
			PlainPesos(t.VatableSales), PlainPesos(t.VAT), PlainPesos(t.ExemptSales), PlainPesos(t.ZeroRated),
			PlainPesos(t.NonVATSales), PlainPesos(t.Total), safeCell(r.Note), cwt})
	}
	t := s.Sales.Totals
	_ = out.Write([]string{"", "TOTAL", "", "", "", PlainPesos(t.VatableSales), PlainPesos(t.VAT),
		PlainPesos(t.ExemptSales), PlainPesos(t.ZeroRated), PlainPesos(t.NonVATSales), PlainPesos(t.Total), "", PlainPesos(t.CWT)})
	out.Flush()
	return out.Error()
}

// WriteCashReceiptsCSV writes the official receipts of a summary as a cash
// receipts journal, with the withholding and whether its 2307 is in hand.
func WriteCashReceiptsCSV(w io.Writer, s Summary) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"date", "or_no", "status", "payor", "payor_tin", "invoices_paid", "cash_received",
		"cwt_withheld", "form_2307_received", "note"})
	for _, r := range s.CashReceipts {
		got := ""
		if r.CWT > 0 {
			got = "no"
			if r.Form2307 {
				got = "yes"
			}
		}
		_ = out.Write([]string{r.Date, r.Display, string(r.Status), safeCell(r.Buyer), r.TIN, r.Invoices,
			PlainPesos(r.Cash), PlainPesos(r.CWT), got, safeCell(r.Note)})
	}
	c := s.Collections
	_ = out.Write([]string{"", "TOTAL", "", "", "", "", PlainPesos(c.Cash), PlainPesos(c.CWT), "", ""})
	out.Flush()
	return out.Error()
}

// safeCell stops a buyer name like "=HYPERLINK(...)" being run as a formula
// when the CSV is opened in a spreadsheet.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
