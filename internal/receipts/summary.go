package receipts

import (
	"fmt"
	"sort"
	"strconv"
)

// TypeCount is how a document type was used in a period.
type TypeCount struct {
	Type    DocType `json:"type"`
	Label   string  `json:"label"`
	Issued  int     `json:"issued"`
	Void    int     `json:"void"`
	Spoiled int     `json:"spoiled"`
	First   string  `json:"first"`
	Last    string  `json:"last"`
}

// SalesTotals adds up invoices.
type SalesTotals struct {
	Count int `json:"count"`
	Totals
}

func (s *SalesTotals) add(t Totals) {
	s.Count++
	s.VatableSales += t.VatableSales
	s.VAT += t.VAT
	s.ExemptSales += t.ExemptSales
	s.ZeroRated += t.ZeroRated
	s.NonVATSales += t.NonVATSales
	s.Total += t.Total
	s.CWT += t.CWT
}

// CollectionTotals adds up official receipts.
type CollectionTotals struct {
	Count   int      `json:"count"`
	Cash    Centavos `json:"cash"`
	CWT     Centavos `json:"cwt"`
	Settled Centavos `json:"settled"`
}

// MonthRow is one month of the period.
type MonthRow struct {
	Month       string           `json:"month"`
	Sales       SalesTotals      `json:"sales"`
	Collections CollectionTotals `json:"collections"`
}

// JournalRow is one line of the sales journal or the cash receipts journal.
type JournalRow struct {
	Date    string  `json:"date"`
	Type    DocType `json:"type"`
	Serial  int64   `json:"serial"`
	Display string  `json:"display"`
	Status  Status  `json:"status"`
	Buyer   string  `json:"buyer"`
	TIN     string  `json:"tin"`
	Totals  Totals  `json:"totals"`
	// Withholding is the invoice's answer; only "yes" prints the line.
	Withholding Withholding `json:"withholding,omitempty"`
	// Cash receipts only.
	Cash     Centavos `json:"cash"`
	CWT      Centavos `json:"cwt"`
	Invoices string   `json:"invoices"`
	Form2307 bool     `json:"form2307"`
	Note     string   `json:"note"`
}

// Pending2307 is withholding a customer deducted in a quarter for which the
// business still has no Form 2307 in hand.
type Pending2307 struct {
	Quarter  string   `json:"quarter"`
	Buyer    string   `json:"buyer"`
	TIN      string   `json:"tin"`
	CWT      Centavos `json:"cwt"`
	Receipts []string `json:"receipts"`
}

// Summary is the sales and collection summary for a period.
type Summary struct {
	From         string           `json:"from"`
	To           string           `json:"to"`
	Seller       Settings         `json:"seller"`
	Types        []TypeCount      `json:"types"`
	Sales        SalesTotals      `json:"sales"`
	Collections  CollectionTotals `json:"collections"`
	Months       []MonthRow       `json:"months"`
	SalesJournal []JournalRow     `json:"salesJournal"`
	CashReceipts []JournalRow     `json:"cashReceipts"`
	Pending2307  []Pending2307    `json:"pending2307"`
	Received2307 Centavos         `json:"received2307"`
}

// QuarterOf turns "2026-05-14" into "2026-Q2".
func QuarterOf(date string) string {
	if len(date) < 7 {
		return ""
	}
	m, err := strconv.Atoi(date[5:7])
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s-Q%d", date[:4], (m-1)/3+1)
}

// Summarise builds the summary for documents dated from..to inclusive.
func (b *Book) Summarise(from, to string) (Summary, error) {
	var err error
	if from, err = CheckDate(from); err != nil {
		return Summary{}, err
	}
	if to, err = CheckDate(to); err != nil {
		return Summary{}, err
	}
	if to < from {
		return Summary{}, fmt.Errorf("the period ends on %s, before it starts on %s", to, from)
	}
	sum := Summary{
		From: from, To: to, Seller: b.Settings,
		Months: []MonthRow{}, SalesJournal: []JournalRow{}, CashReceipts: []JournalRow{}, Pending2307: []Pending2307{},
	}
	counts := map[DocType]*TypeCount{}
	for _, t := range AllDocTypes() {
		counts[t] = &TypeCount{Type: t, Label: t.Label()}
	}
	months := map[string]*MonthRow{}
	month := func(date string) *MonthRow {
		key := date[:7]
		if months[key] == nil {
			months[key] = &MonthRow{Month: key}
		}
		return months[key]
	}
	pending := map[string]*Pending2307{}

	for _, d := range b.Documents { // already in type, serial order
		if d.Date < from || d.Date > to {
			continue
		}
		display := b.Display(d)
		c := counts[d.Type]
		if c == nil {
			continue
		}
		switch d.Status {
		case Issued:
			c.Issued++
		case Void:
			c.Void++
		case Spoiled:
			c.Spoiled++
		}
		if c.First == "" {
			c.First = display
		}
		c.Last = display

		row := JournalRow{Date: d.Date, Type: d.Type, Serial: d.Serial, Display: display, Status: d.Status,
			Buyer: d.Buyer.Name, TIN: d.Buyer.TIN}
		if d.Status != Issued {
			row.Note = d.VoidReason
		}
		switch d.Type {
		case Invoice:
			if d.Status == Issued {
				row.Totals, row.Withholding = d.Totals, d.Withholding
				sum.Sales.add(d.Totals)
				month(d.Date).Sales.add(d.Totals)
			}
			sum.SalesJournal = append(sum.SalesJournal, row)
		case OfficialReceipt:
			if d.Status == Issued {
				row.Cash, row.CWT, row.Form2307 = d.Totals.Total, d.CWT(), d.Form2307
				row.Invoices = invoiceList(b, d.Applied)
				for _, s := range []*CollectionTotals{&sum.Collections, &month(d.Date).Collections} {
					s.Count++
					s.Cash += row.Cash
					s.CWT += row.CWT
					s.Settled += row.Cash + row.CWT
				}
				if row.CWT > 0 && d.Form2307 {
					sum.Received2307 += row.CWT
				}
				if row.CWT > 0 && !d.Form2307 {
					key := QuarterOf(d.Date) + "\x00" + d.Buyer.Name + "\x00" + d.Buyer.TIN
					p := pending[key]
					if p == nil {
						p = &Pending2307{Quarter: QuarterOf(d.Date), Buyer: d.Buyer.Name, TIN: d.Buyer.TIN}
						pending[key] = p
					}
					p.CWT += row.CWT
					p.Receipts = append(p.Receipts, display)
				}
			}
			sum.CashReceipts = append(sum.CashReceipts, row)
		}
	}

	for _, t := range AllDocTypes() {
		sum.Types = append(sum.Types, *counts[t])
	}
	for _, m := range months {
		sum.Months = append(sum.Months, *m)
	}
	sort.Slice(sum.Months, func(i, j int) bool { return sum.Months[i].Month < sum.Months[j].Month })
	byDate := func(rows []JournalRow) {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Date < rows[j].Date })
	}
	byDate(sum.SalesJournal)
	byDate(sum.CashReceipts)
	for _, p := range pending {
		sum.Pending2307 = append(sum.Pending2307, *p)
	}
	sort.Slice(sum.Pending2307, func(i, j int) bool {
		if sum.Pending2307[i].Quarter != sum.Pending2307[j].Quarter {
			return sum.Pending2307[i].Quarter < sum.Pending2307[j].Quarter
		}
		return sum.Pending2307[i].Buyer < sum.Pending2307[j].Buyer
	})
	return sum, nil
}

func invoiceList(b *Book, applied []Application) string {
	out := ""
	for i, a := range applied {
		if i > 0 {
			out += " "
		}
		out += "SI " + b.invoiceDisplay(a.InvoiceSerial)
	}
	return out
}

// invoiceDisplay pads an invoice serial to the width of its series.
func (b *Book) invoiceDisplay(serial int64) string {
	width := 0
	if s := b.seriesFor(Invoice, serial); s != nil {
		width = s.Width()
	}
	return FormatSerial(serial, width)
}
