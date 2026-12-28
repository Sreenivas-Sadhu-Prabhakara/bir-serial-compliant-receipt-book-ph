package receipts

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// newBook is a VAT-registered trucking business with one ATP range for
// invoices (1–50) and one for official receipts (1–50).
func newBook(t *testing.T) *Book {
	t.Helper()
	b := New()
	b.Settings.RegisteredName = "Bagwis Trucking Services"
	b.Settings.TIN = "123-456-789-000"
	b.Settings.Address = "Brgy. San Isidro, Calamba, Laguna"
	if err := b.Settings.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []DocType{Invoice, OfficialReceipt, BillingStatement, DeliveryReceipt} {
		if _, err := b.AddSeries(Series{Type: typ, ATPNumber: "OCN-" + string(typ), ATPDate: "2026-01-02", From: 1, To: 50}); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

var customer = Party{Name: "Lakbay Foods Corp.", TIN: "987654321000", Address: "Pasig City", VATRegistered: true}

func invoice(t *testing.T, b *Book, date, price string) Document {
	t.Helper()
	d, err := b.Issue(DocInput{Type: Invoice, Date: date, Buyer: customer,
		Lines: []LineInput{{Description: "Trucking Laguna–Manila", Quantity: "1", Unit: "trip", UnitPrice: price}}})
	if err != nil {
		t.Fatalf("issue invoice: %v", err)
	}
	return d
}

func TestIssueTakesConsecutiveSerials(t *testing.T) {
	b := newBook(t)
	a := invoice(t, b, "2026-01-05", "10,000")
	c := invoice(t, b, "2026-01-05", "5,000")
	if a.Serial != 1 || c.Serial != 2 {
		t.Fatalf("serials %d, %d; want 1, 2", a.Serial, c.Serial)
	}
	if b.Display(a) != "01" {
		t.Errorf("display %q; want width of the range end", b.Display(a))
	}
}

func TestInvoiceVATExclusiveAndInclusive(t *testing.T) {
	b := newBook(t)
	d := invoice(t, b, "2026-01-05", "10,000")
	want := Totals{VatableSales: 1000000, VAT: 120000, Total: 1120000}
	if d.Totals != want {
		t.Errorf("exclusive totals %+v; want %+v", d.Totals, want)
	}

	in, err := b.Issue(DocInput{Type: Invoice, Date: "2026-01-06", Buyer: customer, PricesIncludeVAT: true,
		Lines: []LineInput{
			{Description: "Delivery", Quantity: "2", UnitPrice: "560"},
			{Description: "Export haulage", Quantity: "1", UnitPrice: "300", Treatment: ZeroRated},
			{Description: "Exempt item", Quantity: "1", UnitPrice: "50", Treatment: Exempt},
		}})
	if err != nil {
		t.Fatal(err)
	}
	want = Totals{VatableSales: 100000, VAT: 12000, ZeroRated: 30000, ExemptSales: 5000, Total: 147000}
	if in.Totals != want {
		t.Errorf("inclusive totals %+v; want %+v", in.Totals, want)
	}
}

func TestNonVATSeller(t *testing.T) {
	b := newBook(t)
	b.Settings.VATRegistered = false
	d, err := b.Issue(DocInput{Type: Invoice, Date: "2026-01-05", Buyer: Party{Name: "Walk-in"},
		PricesIncludeVAT: true, Lines: []LineInput{{Description: "Courier", Quantity: "3", UnitPrice: "150.50"}}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Totals != (Totals{NonVATSales: 45150, Total: 45150}) || d.PricesIncludeVAT {
		t.Errorf("non-VAT totals %+v", d.Totals)
	}
}

func TestFractionalQuantity(t *testing.T) {
	b := newBook(t)
	d, err := b.Issue(DocInput{Type: Invoice, Date: "2026-01-05", Buyer: Party{Name: "Walk-in"},
		Lines: []LineInput{{Description: "Freight per tonne", Quantity: "2.345", UnitPrice: "0.15"}}})
	if err != nil {
		t.Fatal(err)
	}
	// 2.345 × 0.15 = 0.35175 → 0.35
	if d.Lines[0].Amount != 35 {
		t.Errorf("amount %d; want 35", d.Lines[0].Amount)
	}
}

func TestBuyerInformationRule(t *testing.T) {
	b := newBook(t)
	small := DocInput{Type: Invoice, Date: "2026-01-05",
		Lines: []LineInput{{Description: "Parcel", Quantity: "1", UnitPrice: "500"}}}
	if _, err := b.Issue(small); err != nil {
		t.Fatalf("a small cash sale needs no buyer details: %v", err)
	}
	big := small
	big.Lines = []LineInput{{Description: "Parcel", Quantity: "1", UnitPrice: "900"}} // 1,008 with VAT
	if _, err := b.Issue(big); err == nil || !strings.Contains(err.Error(), "1,000.00 or more") {
		t.Errorf("amount over threshold without buyer: %v", err)
	}
	vatBuyer := small
	vatBuyer.Buyer = Party{Name: "X Corp", VATRegistered: true}
	if _, err := b.Issue(vatBuyer); err == nil || !strings.Contains(err.Error(), "VAT-registered") {
		t.Errorf("VAT-registered buyer without TIN: %v", err)
	}
}

func TestSettingsMustBeCompleteBeforeIssuing(t *testing.T) {
	b := New()
	_, _ = b.AddSeries(Series{Type: Invoice, ATPNumber: "1", ATPDate: "2026-01-01", From: 1, To: 10})
	_, err := b.Issue(DocInput{Type: Invoice, Date: "2026-01-05", Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "1"}}})
	if err == nil || !strings.Contains(err.Error(), "registered name, TIN, business address") {
		t.Errorf("got %v", err)
	}
}

func TestSeriesRules(t *testing.T) {
	b := newBook(t)
	if _, err := b.AddSeries(Series{Type: Invoice, ATPNumber: "X", ATPDate: "2026-01-02", From: 40, To: 100}); err == nil {
		t.Error("overlapping invoice range accepted")
	}
	if _, err := b.AddSeries(Series{Type: Invoice, ATPNumber: "X", ATPDate: "2026-01-02", From: 10, To: 5}); err == nil {
		t.Error("backwards range accepted")
	}
	if _, err := b.AddSeries(Series{Type: Invoice, ATPNumber: "X", ATPDate: "2026-02-30", From: 51, To: 60}); err == nil {
		t.Error("impossible date accepted")
	}
	s, err := b.AddSeries(Series{Type: Invoice, ATPNumber: "OCN-2", ATPDate: "2026-03-01", From: 51, To: 100})
	if err != nil {
		t.Fatal(err)
	}
	if s.Width() != 3 {
		t.Errorf("width %d", s.Width())
	}
	if err := b.RemoveSeries(s.ID); err != nil {
		t.Errorf("unused series should be removable: %v", err)
	}
	invoice(t, b, "2026-01-05", "100")
	if err := b.RemoveSeries(b.Documents[0].SeriesID); err == nil {
		t.Error("a used series was removed")
	}
}

func TestDateRules(t *testing.T) {
	b := newBook(t)
	if _, err := b.Issue(DocInput{Type: Invoice, Date: "2026-01-01", Buyer: customer,
		Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "1"}}}); err == nil {
		t.Error("issued before the ATP date")
	}
	invoice(t, b, "2026-01-10", "100")
	_, err := b.Issue(DocInput{Type: Invoice, Date: "2026-01-09", Buyer: customer,
		Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "1"}}})
	if err == nil || !strings.Contains(err.Error(), "date order") {
		t.Errorf("a later serial with an earlier date: %v", err)
	}
	// A handwritten leaf numbered above the next one must not predate it either.
	_, err = b.Issue(DocInput{Type: Invoice, Serial: 5, Date: "2026-01-08", Buyer: customer,
		Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "1"}}})
	if err == nil {
		t.Error("serial 5 dated before serial 1")
	}

	exp := newBook(t)
	exp.Series[0].ExpiresOn = "2026-01-31"
	if _, err := exp.Issue(DocInput{Type: Invoice, Date: "2026-02-01", Buyer: customer,
		Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "1"}}}); err == nil {
		t.Error("issued after the validity entered")
	}
}

func TestGapsAndManualSerials(t *testing.T) {
	b := newBook(t)
	invoice(t, b, "2026-01-05", "100") // 1
	if _, err := b.Issue(DocInput{Type: Invoice, Serial: 6, Date: "2026-01-06", Buyer: customer,
		Lines: []LineInput{{Description: "Handwritten", Quantity: "1", UnitPrice: "100"}}}); err != nil {
		t.Fatal(err)
	}
	r := b.Report(b.Series[0], "2026-01-06")
	if len(r.Gaps) != 1 || r.Gaps[0] != (Range{From: 2, To: 5}) || r.GapCount != 4 || r.Next != 7 {
		t.Fatalf("report %+v", r)
	}
	if _, err := b.Issue(DocInput{Type: Invoice, Serial: 6, Date: "2026-01-06", Buyer: customer,
		Lines: []LineInput{{Description: "dup", Quantity: "1", UnitPrice: "1"}}}); err == nil {
		t.Error("serial 6 used twice")
	}
	if _, err := b.Issue(DocInput{Type: Invoice, Serial: 99, Date: "2026-01-06", Buyer: customer,
		Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "1"}}}); err == nil {
		t.Error("serial outside every range accepted")
	}
	// Account for 2–5: two spoiled leaves, two handwritten.
	for _, n := range []int64{2, 3} {
		if _, err := b.Spoil(Invoice, n, "torn", "2026-01-06"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Spoil(Invoice, 2, "again", "2026-01-06"); err == nil {
		t.Error("spoiled twice")
	}
	for _, n := range []int64{4, 5} {
		if _, err := b.Issue(DocInput{Type: Invoice, Serial: n, Date: "2026-01-05", Buyer: customer,
			Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "1"}}}); err != nil {
			t.Fatal(err)
		}
	}
	r = b.Report(b.Series[0], "2026-01-06")
	if r.GapCount != 0 || r.Issued != 4 || r.Spoiled != 2 || r.Used != 6 {
		t.Errorf("after accounting: %+v", r)
	}
}

func TestExhaustionAndLowWater(t *testing.T) {
	b := newBook(t)
	b.Settings.LowWater = 2
	for i := 0; i < 48; i++ {
		invoice(t, b, "2026-01-05", "1")
	}
	r := b.Report(b.Series[0], "2026-01-05")
	if !r.LowWater || r.Left != 2 {
		t.Errorf("expected low water with 2 left: %+v", r)
	}
	invoice(t, b, "2026-01-05", "1")
	invoice(t, b, "2026-01-05", "1")
	if _, err := b.Issue(DocInput{Type: Invoice, Date: "2026-01-05",
		Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "1"}}}); err == nil {
		t.Error("issued past the end of the range")
	}
	if _, err := b.AddSeries(Series{Type: Invoice, ATPNumber: "OCN-2", ATPDate: "2026-01-04", From: 51, To: 100}); err != nil {
		t.Fatal(err)
	}
	if d := invoice(t, b, "2026-01-05", "1"); d.Serial != 51 {
		t.Errorf("next range starts at %d", d.Serial)
	}
}

func TestClosedSeriesIsSkipped(t *testing.T) {
	b := newBook(t)
	s2, _ := b.AddSeries(Series{Type: Invoice, ATPNumber: "OCN-2", ATPDate: "2026-01-02", From: 51, To: 60})
	if err := b.SetSeriesClosed(b.Series[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if d := invoice(t, b, "2026-01-05", "1"); d.SeriesID != s2.ID || d.Serial != 51 {
		t.Errorf("drew %d from %s", d.Serial, d.SeriesID)
	}
}

func TestCollectionsAndWithholding(t *testing.T) {
	b := newBook(t)
	inv := invoice(t, b, "2026-01-05", "10,000") // 11,200.00 gross, 10,000.00 net
	if got := b.Outstanding(inv.Serial); got != 1120000 {
		t.Fatalf("outstanding %d", got)
	}
	// The customer pays 11,000 and withholds 2% of the 10,000 net: 200.
	or, err := b.Issue(DocInput{Type: OfficialReceipt, Date: "2026-02-01", Buyer: customer,
		Applied: []ApplicationInput{{InvoiceSerial: inv.Serial, Cash: "11,000", CWT: "200"}}})
	if err != nil {
		t.Fatal(err)
	}
	if or.Totals.Total != 1100000 || or.CWT() != 20000 || or.Applied[0].ExpectedCWT != 20000 {
		t.Errorf("receipt %+v", or)
	}
	if b.Outstanding(inv.Serial) != 0 {
		t.Errorf("balance %d after full settlement", b.Outstanding(inv.Serial))
	}
	if _, err := b.Issue(DocInput{Type: OfficialReceipt, Date: "2026-02-01", Buyer: customer,
		Applied: []ApplicationInput{{InvoiceSerial: inv.Serial, Cash: "1"}}}); err == nil {
		t.Error("overpayment accepted")
	}
	if _, err := b.VoidDocument(Invoice, inv.Serial, "wrong customer", "2026-02-02"); err == nil {
		t.Error("voided an invoice a live receipt pays")
	}
	if _, err := b.VoidDocument(OfficialReceipt, or.Serial, "bounced cheque", "2026-02-03"); err != nil {
		t.Fatal(err)
	}
	if b.Outstanding(inv.Serial) != 1120000 {
		t.Error("voiding the receipt should reopen the invoice")
	}
	if _, err := b.Issue(DocInput{Type: OfficialReceipt, Date: "2026-01-04", Buyer: customer,
		Applied: []ApplicationInput{{InvoiceSerial: inv.Serial, Cash: "1"}}}); err == nil {
		t.Error("receipt dated before the invoice accepted")
	}
}

func TestExpectedCWTPartPayment(t *testing.T) {
	// Half of an 11,200 VAT-inclusive invoice is 5,600, of which 5,000 is net.
	if got := ExpectedCWT(Totals{VatableSales: 1000000, VAT: 120000, Total: 1120000}, 560000, 200); got != 10000 {
		t.Errorf("expected CWT %d; want 10000", got)
	}
	if ExpectedCWT(Totals{}, 100, 200) != 0 {
		t.Error("zero invoice")
	}
}

func TestVoidRules(t *testing.T) {
	b := newBook(t)
	inv := invoice(t, b, "2026-01-05", "100")
	if _, err := b.VoidDocument(Invoice, inv.Serial, "", "2026-01-05"); err == nil {
		t.Error("void without a reason")
	}
	if _, err := b.VoidDocument(Invoice, inv.Serial, "typo", "2026-01-04"); err == nil {
		t.Error("void dated before issue")
	}
	d, err := b.VoidDocument(Invoice, inv.Serial, "typo in amount", "2026-01-05")
	if err != nil || d.Status != Void {
		t.Fatalf("void: %v", err)
	}
	if _, err := b.VoidDocument(Invoice, inv.Serial, "again", "2026-01-05"); err == nil {
		t.Error("voided twice")
	}
	if _, err := b.Issue(DocInput{Type: OfficialReceipt, Date: "2026-01-06", Buyer: customer,
		Applied: []ApplicationInput{{InvoiceSerial: inv.Serial, Cash: "1"}}}); err == nil {
		t.Error("paid a void invoice")
	}
}

func TestBillingStatementAndDelivery(t *testing.T) {
	b := newBook(t)
	a := invoice(t, b, "2026-01-05", "1,000")
	c := invoice(t, b, "2026-01-06", "2,000")
	if _, err := b.Issue(DocInput{Type: OfficialReceipt, Date: "2026-01-07", Buyer: customer,
		Applied: []ApplicationInput{{InvoiceSerial: a.Serial, Cash: "500"}}}); err != nil {
		t.Fatal(err)
	}
	bs, err := b.Issue(DocInput{Type: BillingStatement, Date: "2026-01-08", Buyer: customer, Billed: []int64{a.Serial, c.Serial}})
	if err != nil {
		t.Fatal(err)
	}
	// 1,120 − 500 = 620 plus 2,240.
	if bs.Totals.Total != 62000+224000 || len(bs.Lines) != 2 {
		t.Errorf("statement %+v", bs)
	}
	if _, err := b.Issue(DocInput{Type: BillingStatement, Date: "2026-01-08", Buyer: customer, Billed: []int64{a.Serial, a.Serial}}); err == nil {
		t.Error("an invoice billed twice on one statement")
	}

	dr, err := b.Issue(DocInput{Type: DeliveryReceipt, Date: "2026-01-05", Buyer: Party{Name: "Lakbay Foods DC"},
		Lines: []LineInput{{Description: "Frozen goods", Quantity: "120", Unit: "boxes"}},
		Trip:  &Trip{PlateNo: "nbc 1234", Driver: "R. Santos", Origin: "Calamba", Destination: "Pasig"}})
	if err != nil {
		t.Fatal(err)
	}
	if dr.Trip == nil || dr.Trip.PlateNo != "NBC 1234" || dr.Totals.Total != 0 {
		t.Errorf("delivery receipt %+v", dr)
	}
	if _, err := b.Issue(DocInput{Type: DeliveryReceipt, Date: "2026-01-05",
		Lines: []LineInput{{Description: "x", Quantity: "1"}}}); err == nil {
		t.Error("delivery receipt without a consignee")
	}
}

func TestPreviewUsesNoSerial(t *testing.T) {
	b := newBook(t)
	p, err := b.Preview(DocInput{Type: Invoice, Date: "2026-01-05", Buyer: customer,
		Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "100"}}})
	if err != nil || p.Serial != 1 || p.Totals.Total != 11200 {
		t.Fatalf("preview %+v %v", p, err)
	}
	if len(b.Documents) != 0 {
		t.Error("preview wrote to the book")
	}
}

func TestSummaryAndPending2307(t *testing.T) {
	b := newBook(t)
	a := invoice(t, b, "2026-01-05", "10,000")
	c := invoice(t, b, "2026-02-10", "5,000")
	v := invoice(t, b, "2026-02-11", "999")
	if _, err := b.VoidDocument(Invoice, v.Serial, "duplicate", "2026-02-11"); err != nil {
		t.Fatal(err)
	}
	or1, _ := b.Issue(DocInput{Type: OfficialReceipt, Date: "2026-02-15", Buyer: customer,
		Applied: []ApplicationInput{{InvoiceSerial: a.Serial, Cash: "11,000", CWT: "200"}}})
	or2, _ := b.Issue(DocInput{Type: OfficialReceipt, Date: "2026-04-02", Buyer: customer,
		Applied: []ApplicationInput{{InvoiceSerial: c.Serial, Cash: "5,500", CWT: "100"}}})
	if _, err := b.Set2307(or2.Serial, true, "2026-04-20"); err != nil {
		t.Fatal(err)
	}

	s, err := b.Summarise("2026-01-01", "2026-06-30")
	if err != nil {
		t.Fatal(err)
	}
	if s.Sales.Count != 2 || s.Sales.Total != 1120000+560000 || s.Sales.VAT != 180000 {
		t.Errorf("sales %+v", s.Sales)
	}
	if s.Types[0].Issued != 2 || s.Types[0].Void != 1 || s.Types[0].First != "01" || s.Types[0].Last != "03" {
		t.Errorf("invoice counts %+v", s.Types[0])
	}
	if s.Collections.Cash != 1650000 || s.Collections.CWT != 30000 || s.Received2307 != 10000 {
		t.Errorf("collections %+v received %d", s.Collections, s.Received2307)
	}
	if len(s.Pending2307) != 1 || s.Pending2307[0].Quarter != "2026-Q1" || s.Pending2307[0].CWT != 20000 ||
		s.Pending2307[0].Receipts[0] != b.Display(or1) {
		t.Errorf("pending %+v", s.Pending2307)
	}
	if len(s.Months) != 3 || s.Months[1].Month != "2026-02" || s.Months[1].Collections.CWT != 20000 {
		t.Errorf("months %+v", s.Months)
	}
	if len(s.SalesJournal) != 3 || s.SalesJournal[2].Status != Void || s.SalesJournal[2].Totals.Total != 0 {
		t.Errorf("journal %+v", s.SalesJournal)
	}

	if _, err := b.Summarise("2026-03-01", "2026-02-01"); err == nil {
		t.Error("backwards period accepted")
	}
	if _, err := b.Set2307(or1.Serial, true, "bad"); err == nil {
		t.Error("bad 2307 date accepted")
	}
}

func TestReceivablesAging(t *testing.T) {
	b := newBook(t)
	invoice(t, b, "2026-01-05", "1,000")
	rows := b.Receivables("2026-02-04")
	if len(rows) != 1 || rows[0].Days != 30 || rows[0].Balance != 112000 {
		t.Errorf("receivables %+v", rows)
	}
}

func TestExportsAndCSV(t *testing.T) {
	b := newBook(t)
	inv, _ := b.Issue(DocInput{Type: Invoice, Date: "2026-01-05",
		Buyer: Party{Name: "=HYPERLINK(\"x\")", TIN: "987654321", Address: "Pasig"},
		Lines: []LineInput{{Description: "Trucking", Quantity: "1.5", Unit: "trip", UnitPrice: "1,000"}}})
	_, _ = b.Issue(DocInput{Type: OfficialReceipt, Date: "2026-01-06", Buyer: customer,
		Applied: []ApplicationInput{{InvoiceSerial: inv.Serial, Cash: "1,650", CWT: "30"}}})
	_, _ = b.Spoil(Invoice, 2, "torn", "2026-01-06")

	e, err := b.ExportEIS("2026-01-01", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Documents) != 2 || e.Seller.TIN != "123-456-789" || e.Seller.BranchCode != "000" {
		t.Fatalf("export %+v", e)
	}
	d := e.Documents[0]
	if d.Total != "1680.00" || d.VAT != "180.00" || d.Lines[0].Quantity != "1.5" || d.ATPNumber != "OCN-SI" || d.RangeTo != "50" {
		t.Errorf("invoice export %+v", d)
	}
	if e.Documents[1].Payments[0].Withheld != "30.00" || e.Documents[1].Payments[0].InvoiceSerial != "01" {
		t.Errorf("receipt export %+v", e.Documents[1])
	}
	if _, err := json.Marshal(e); err != nil {
		t.Fatal(err)
	}

	s, _ := b.Summarise("2026-01-01", "2026-01-31")
	var buf bytes.Buffer
	if err := WriteSalesJournalCSV(&buf, s); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "'=HYPERLINK") || !strings.Contains(out, "TOTAL,,,,1500.00,180.00") {
		t.Errorf("sales journal CSV:\n%s", out)
	}
	buf.Reset()
	if err := WriteCashReceiptsCSV(&buf, s); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "1650.00,30.00,no") {
		t.Errorf("cash receipts CSV:\n%s", buf.String())
	}
}

func TestQuarterOf(t *testing.T) {
	for in, want := range map[string]string{"2026-01-31": "2026-Q1", "2026-04-01": "2026-Q2", "2026-12-31": "2026-Q4"} {
		if got := QuarterOf(in); got != want {
			t.Errorf("QuarterOf(%s) = %s", in, got)
		}
	}
}

func TestWithholdingLineOnTheInvoice(t *testing.T) {
	b := newBook(t)
	issue := func(date string, answer Withholding, rate string) (Document, error) {
		return b.Issue(DocInput{Type: Invoice, Date: date, Buyer: customer, Withholding: answer, CWTRate: rate,
			Lines: []LineInput{{Description: "Trucking", Quantity: "1", UnitPrice: "10,000"}}})
	}

	// The last day of the old rule asks nothing; the first day of the new one does.
	old, err := issue("2026-10-15", "", "")
	if err != nil || old.WithholdingOpen() || old.Totals.CWT != 0 {
		t.Fatalf("15 October: %+v %v", old, err)
	}
	if _, err := issue("2026-10-16", "", ""); err == nil || !strings.Contains(err.Error(), "withholds") || !strings.Contains(err.Error(), "RR 6-2026") {
		t.Errorf("16 October without an answer: %v", err)
	}
	if d, err := b.Preview(DocInput{Type: Invoice, Date: "2026-10-16", Buyer: customer,
		Lines: []LineInput{{Description: "x", Quantity: "1", UnitPrice: "1"}}}); err != nil || !d.WithholdingOpen() {
		t.Errorf("a preview shows the totals and says the question is open: %+v %v", d, err)
	}
	for _, rate := range []string{"", "0", "51", "abc"} {
		if _, err := issue("2026-10-16", WithholdingYes, rate); err == nil {
			t.Errorf("yes at a rate of %q was accepted", rate)
		}
	}
	if _, err := issue("2026-10-16", "maybe", ""); err == nil {
		t.Error("an unknown answer was accepted")
	}

	no, err := issue("2026-10-16", WithholdingNo, "2")
	if err != nil || no.Totals.CWT != 0 || no.CWTRate != 0 {
		t.Fatalf("no: %+v %v", no, err)
	}
	// 10,000.00 + 1,200.00 VAT; 1 per cent of 10,000.00 is 100.00.
	yes, err := issue("2026-10-16", WithholdingYes, "1")
	if err != nil || yes.Totals.Total != 1120000 || yes.Totals.CWT != 10000 || yes.CWTRate != 100 {
		t.Fatalf("yes: %+v %v", yes, err)
	}
	if b.Outstanding(yes.Serial) != 1120000 {
		t.Error("the balance stays the full total until a receipt settles it")
	}

	// A receipt expects what each invoice says, not the 2 per cent in Settings.
	or, err := b.Issue(DocInput{Type: OfficialReceipt, Date: "2026-10-20", Buyer: customer, Applied: []ApplicationInput{
		{InvoiceSerial: old.Serial, Cash: "11,200"}, {InvoiceSerial: no.Serial, Cash: "11,200"},
		{InvoiceSerial: yes.Serial, Cash: "11,100", CWT: "100"}}})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []Centavos{20000, 0, 10000} {
		if got := or.Applied[i].ExpectedCWT; got != want {
			t.Errorf("payment %d expects %d, want %d", i+1, got, want)
		}
	}

	e, err := b.ExportEIS("2026-10-01", "2026-10-31")
	if err != nil {
		t.Fatal(err)
	}
	if d := e.Documents[2]; d.CWT != "100.00" || d.CWTRate != "1" || d.NetPayable != "11100.00" {
		t.Errorf("export %+v", d)
	}
	if d := e.Documents[0]; d.CWT != "" || d.NetPayable != "" {
		t.Errorf("an invoice without the line exports none: %+v", d)
	}
	sum, _ := b.Summarise("2026-10-01", "2026-10-31")
	var buf bytes.Buffer
	if err := WriteSalesJournalCSV(&buf, sum); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), ",11200.00,,100.00\n") || !strings.HasSuffix(buf.String(), ",33600.00,,100.00\n") ||
		strings.Count(buf.String(), ",11200.00,,\n") != 2 { // the 15 October and the "no" invoice print no line

		t.Errorf("sales journal:\n%s", buf.String())
	}
}

// An invoice written by the version published before 22 December 2026.
func TestAnInvoiceSavedBeforeTheChangeKeepsItsFigures(t *testing.T) {
	const saved = `{"type":"SI","serial":1,"seriesId":"S1","date":"2026-11-03","status":"issued","buyer":{"name":"Lakbay","tin":"","address":"","vatRegistered":false},
"vatRate":1200,"sellerVat":true,"totals":{"vatableSales":100000,"vat":12000,"exemptSales":0,"zeroRatedSales":0,"nonVatSales":0,"total":112000}}`
	var d Document
	if err := json.Unmarshal([]byte(saved), &d); err != nil {
		t.Fatal(err)
	}
	if d.Totals.Total != 112000 || d.Totals.CWT != 0 || !d.WithholdingOpen() {
		t.Errorf("the saved invoice changed: %+v", d)
	}
	raw, err := json.Marshal(d)
	if err != nil || strings.Contains(string(raw), "cwt") || strings.Contains(string(raw), "withholding") {
		t.Errorf("saving it again must not add figures: %s %v", raw, err)
	}
}
