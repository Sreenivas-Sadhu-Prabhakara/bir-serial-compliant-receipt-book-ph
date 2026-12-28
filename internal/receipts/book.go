package receipts

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Book is the whole receipt book: settings, series and every used serial.
type Book struct {
	Settings   Settings   `json:"settings"`
	Series     []Series   `json:"series"`
	Documents  []Document `json:"documents"`
	NextSeries int        `json:"nextSeries"`
}

// New starts an empty book with the default settings.
func New() *Book {
	return &Book{Settings: DefaultSettings(), Series: []Series{}, Documents: []Document{}, NextSeries: 1}
}

// Normalise puts a loaded book into the shape the rest of the package expects.
func (b *Book) Normalise() {
	if b.Series == nil {
		b.Series = []Series{}
	}
	if b.Documents == nil {
		b.Documents = []Document{}
	}
	if b.NextSeries < 1 {
		b.NextSeries = 1
	}
	for _, s := range b.Series {
		if n, err := strconv.Atoi(strings.TrimPrefix(s.ID, "S")); err == nil && n >= b.NextSeries {
			b.NextSeries = n + 1
		}
	}
	sort.SliceStable(b.Series, func(i, j int) bool {
		if b.Series[i].Type != b.Series[j].Type {
			return typeOrder(b.Series[i].Type) < typeOrder(b.Series[j].Type)
		}
		return b.Series[i].From < b.Series[j].From
	})
	sort.SliceStable(b.Documents, func(i, j int) bool {
		if b.Documents[i].Type != b.Documents[j].Type {
			return typeOrder(b.Documents[i].Type) < typeOrder(b.Documents[j].Type)
		}
		return b.Documents[i].Serial < b.Documents[j].Serial
	})
}

func typeOrder(t DocType) int {
	for i, known := range AllDocTypes() {
		if known == t {
			return i
		}
	}
	return len(AllDocTypes())
}

// ---------- series ----------

// AddSeries registers a new approved range. Ranges of one document type may
// not overlap: a serial must identify exactly one leaf.
func (b *Book) AddSeries(in Series) (Series, error) {
	in.ID = ""
	in.Closed = false
	if err := in.validate(); err != nil {
		return Series{}, err
	}
	for _, s := range b.Series {
		if s.Type == in.Type && in.From <= s.To && s.From <= in.To {
			return Series{}, fmt.Errorf("%s %d–%d overlaps the series %d–%d already in the book",
				in.Type, in.From, in.To, s.From, s.To)
		}
	}
	in.ID = "S" + strconv.Itoa(b.NextSeries)
	b.NextSeries++
	b.Series = append(b.Series, in)
	b.Normalise()
	return in, nil
}

// FindSeries returns the series with the given id.
func (b *Book) FindSeries(id string) (*Series, error) {
	for i := range b.Series {
		if b.Series[i].ID == id {
			return &b.Series[i], nil
		}
	}
	return nil, fmt.Errorf("no series %q in the book", id)
}

// SetSeriesClosed closes a series (no new serial is drawn from it) or reopens it.
func (b *Book) SetSeriesClosed(id string, closed bool) error {
	s, err := b.FindSeries(id)
	if err != nil {
		return err
	}
	s.Closed = closed
	return nil
}

// RemoveSeries deletes a series entered by mistake. Once any serial of it is
// used it can only be closed: the record of what was issued must stay.
func (b *Book) RemoveSeries(id string) error {
	for _, d := range b.Documents {
		if d.SeriesID == id {
			return fmt.Errorf("serials from series %s are already in the book; close it instead", id)
		}
	}
	for i, s := range b.Series {
		if s.ID == id {
			b.Series = append(b.Series[:i], b.Series[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no series %q in the book", id)
}

func (b *Book) seriesFor(t DocType, serial int64) *Series {
	for i := range b.Series {
		if b.Series[i].Type == t && b.Series[i].Contains(serial) {
			return &b.Series[i]
		}
	}
	return nil
}

// Report builds the control sheet for one series as of a date.
func (b *Book) Report(s Series, asOf string) SeriesReport {
	r := SeriesReport{Series: s, Gaps: []Range{}, Warnings: []string{}}
	var used []int64
	for _, d := range b.Documents {
		if d.SeriesID != s.ID {
			continue
		}
		used = append(used, d.Serial)
		switch d.Status {
		case Issued:
			r.Issued++
		case Void:
			r.Voided++
		case Spoiled:
			r.Spoiled++
		}
		if d.Serial > r.Highest {
			r.Highest = d.Serial
		}
	}
	r.Used = int64(len(used))
	r.Gaps = gapsIn(s.From, used)
	if r.Gaps == nil {
		r.Gaps = []Range{}
	}
	for _, g := range r.Gaps {
		r.GapCount += g.Count()
	}
	if r.Highest == 0 {
		r.Next = s.From
		r.Left = s.To - s.From + 1
	} else {
		r.Next = r.Highest + 1
		r.Left = s.To - r.Highest
	}
	if r.Left <= 0 {
		r.Exhausted, r.Next, r.Left = true, 0, 0
	}
	w := s.Width()
	if r.GapCount > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf(
			"%d serial(s) below %s are not accounted for; record each as issued, void or spoiled",
			r.GapCount, FormatSerial(r.Highest, w)))
	}
	if !r.Exhausted && !s.Closed && r.Left <= b.Settings.LowWater {
		r.LowWater = true
		r.Warnings = append(r.Warnings, fmt.Sprintf(
			"only %d serial(s) left; apply for the next Authority to Print now", r.Left))
	}
	if s.ExpiresOn != "" && asOf > s.ExpiresOn {
		r.Expired = true
		r.Warnings = append(r.Warnings, fmt.Sprintf("the validity you entered ended on %s", s.ExpiresOn))
	}
	if !s.HasATP() {
		r.Warnings = append(r.Warnings, "no ATP number recorded for this range")
	}
	return r
}

// Reports is a control sheet for every series.
func (b *Book) Reports(asOf string) []SeriesReport {
	out := make([]SeriesReport, 0, len(b.Series))
	for _, s := range b.Series {
		out = append(out, b.Report(s, asOf))
	}
	return out
}

// NextSerial is the serial the tool would assign next for a type: the one
// after the highest used in the earliest open series with room left.
func (b *Book) NextSerial(t DocType) (*Series, int64, error) {
	for i := range b.Series {
		s := &b.Series[i]
		if s.Type != t || s.Closed {
			continue
		}
		r := b.Report(*s, "")
		if !r.Exhausted {
			return s, r.Next, nil
		}
	}
	return nil, 0, fmt.Errorf("no open %s series has serials left; add the next approved range", t.Label())
}

// ---------- documents ----------

// Find returns the index of a used serial, or -1.
func (b *Book) Find(t DocType, serial int64) int {
	for i, d := range b.Documents {
		if d.Type == t && d.Serial == serial {
			return i
		}
	}
	return -1
}

// Get returns a copy of a used serial.
func (b *Book) Get(t DocType, serial int64) (Document, error) {
	i := b.Find(t, serial)
	if i < 0 {
		return Document{}, fmt.Errorf("%s %d is not in the book", t, serial)
	}
	return b.Documents[i], nil
}

// LineInput is a line as typed in the form.
type LineInput struct {
	Description string    `json:"description"`
	Quantity    string    `json:"quantity"`
	Unit        string    `json:"unit"`
	UnitPrice   string    `json:"unitPrice"`
	Treatment   Treatment `json:"treatment"`
}

// ApplicationInput is one invoice paid on an official receipt, as typed.
type ApplicationInput struct {
	InvoiceSerial int64  `json:"invoiceSerial"`
	Cash          string `json:"cash"`
	CWT           string `json:"cwt"`
}

// DocInput is everything needed to issue or record one document.
type DocInput struct {
	Type DocType `json:"type"`
	// Serial is zero to take the next serial, or the number on a leaf that
	// was filled in by hand and is now being recorded.
	Serial           int64              `json:"serial"`
	Date             string             `json:"date"`
	Buyer            Party              `json:"buyer"`
	Lines            []LineInput        `json:"lines"`
	PricesIncludeVAT bool               `json:"pricesIncludeVat"`
	Withholding      Withholding        `json:"withholding"`
	CWTRate          string             `json:"cwtRate"`
	Applied          []ApplicationInput `json:"applied"`
	Billed           []int64            `json:"billed"`
	Trip             *Trip              `json:"trip"`
	Reference        string             `json:"reference"`
	Notes            string             `json:"notes"`
}

// Preview works out a document without using a serial, so the form can show
// the VAT breakdown before anything is committed.
func (b *Book) Preview(in DocInput) (Document, error) {
	doc, _, err := b.build(in, true)
	return doc, err
}

// Issue validates a document, assigns or checks its serial and adds it.
func (b *Book) Issue(in DocInput) (Document, error) {
	doc, _, err := b.build(in, false)
	if err != nil {
		return Document{}, err
	}
	if doc.WithholdingOpen() {
		return Document{}, fmt.Errorf("say whether this customer withholds creditable tax: since %s (RR 6-2026) an invoice for such a sale shows the tax on its own line. "+
			"For a walk-in customer who has not told you otherwise, choose No", CWTLineFrom)
	}
	b.Documents = append(b.Documents, doc)
	b.Normalise()
	return doc, nil
}

func (b *Book) build(in DocInput, preview bool) (Document, *Series, error) {
	if err := b.Settings.ReadyToIssue(); err != nil {
		return Document{}, nil, err
	}
	t, err := ParseDocType(string(in.Type))
	if err != nil {
		return Document{}, nil, err
	}
	date, err := CheckDate(in.Date)
	if err != nil {
		return Document{}, nil, err
	}
	doc := Document{
		Type: t, Date: date, Status: Issued,
		VATRate: b.Settings.VATRate, SellerVAT: b.Settings.VATRegistered,
		Reference: strings.TrimSpace(in.Reference), Notes: strings.TrimSpace(in.Notes),
	}
	if doc.Buyer, err = cleanParty(in.Buyer); err != nil {
		return Document{}, nil, err
	}

	switch t {
	case Invoice:
		err = b.buildInvoice(&doc, in)
	case DeliveryReceipt:
		err = b.buildDelivery(&doc, in)
	case OfficialReceipt:
		err = b.buildReceipt(&doc, in)
	case BillingStatement:
		err = b.buildStatement(&doc, in)
	}
	if err != nil {
		return Document{}, nil, err
	}

	var series *Series
	if in.Serial == 0 {
		series, doc.Serial, err = b.NextSerial(t)
		if err != nil {
			if preview {
				return doc, nil, nil
			}
			return Document{}, nil, err
		}
	} else {
		series = b.seriesFor(t, in.Serial)
		if series == nil {
			return Document{}, nil, fmt.Errorf("%s %d is not inside any approved range in the book", t, in.Serial)
		}
		if b.Find(t, in.Serial) >= 0 {
			return Document{}, nil, fmt.Errorf("%s %s is already in the book", t, FormatSerial(in.Serial, series.Width()))
		}
		doc.Serial = in.Serial
		doc.Manual = true
	}
	doc.SeriesID = series.ID
	if err := b.checkDateFits(*series, doc.Serial, doc.Date); err != nil {
		return Document{}, nil, err
	}
	return doc, series, nil
}

// checkDateFits enforces the two date rules on a serial: not before the
// range was approved (or after a validity you entered), and in date order
// with its neighbours, because serials are used consecutively.
func (b *Book) checkDateFits(s Series, serial int64, date string) error {
	if date < s.ATPDate {
		return fmt.Errorf("%s is before %s, the date this range was approved", date, s.ATPDate)
	}
	if s.ExpiresOn != "" && date > s.ExpiresOn {
		return fmt.Errorf("%s is after %s, the end of the validity entered for this range", date, s.ExpiresOn)
	}
	w := s.Width()
	for _, d := range b.Documents {
		if d.Type != s.Type || d.Status == Spoiled || d.Serial == serial {
			continue
		}
		if d.Serial < serial && d.Date > date {
			return fmt.Errorf("%s %s, an earlier serial, is dated %s; serials must run in date order",
				d.Type, FormatSerial(d.Serial, w), d.Date)
		}
		if d.Serial > serial && d.Date < date {
			return fmt.Errorf("%s %s, a later serial, is dated %s; serials must run in date order",
				d.Type, FormatSerial(d.Serial, w), d.Date)
		}
	}
	return nil
}

func cleanParty(p Party) (Party, error) {
	p.Name = strings.TrimSpace(p.Name)
	p.Address = strings.TrimSpace(p.Address)
	tin, err := NormaliseTIN(p.TIN)
	if err != nil {
		return Party{}, fmt.Errorf("buyer %w", err)
	}
	p.TIN = tin
	return p, nil
}

func parseLines(in []LineInput, needPrice bool) ([]Line, error) {
	if len(in) == 0 {
		return nil, errors.New("add at least one line")
	}
	lines := make([]Line, 0, len(in))
	for i, li := range in {
		n := i + 1
		desc := strings.TrimSpace(li.Description)
		if desc == "" {
			return nil, fmt.Errorf("line %d needs a description", n)
		}
		qty, err := ParseQuantity(li.Quantity)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		if qty <= 0 {
			return nil, fmt.Errorf("line %d: the quantity must be more than zero", n)
		}
		var price Centavos
		if strings.TrimSpace(li.UnitPrice) != "" || needPrice {
			if price, err = ParsePesos(li.UnitPrice); err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
		}
		if price > 0 && qty > math.MaxInt64/price {
			return nil, fmt.Errorf("line %d: the amount is too large", n)
		}
		amount := divRound(qty*price, 1000)
		if amount > maxAmount {
			return nil, fmt.Errorf("line %d: the amount is too large", n)
		}
		if needPrice && amount <= 0 {
			return nil, fmt.Errorf("line %d has no amount", n)
		}
		treatment := li.Treatment
		switch treatment {
		case "":
			treatment = Vatable
		case Vatable, Exempt, ZeroRated:
		default:
			return nil, fmt.Errorf("line %d: %q is not vatable, exempt or zero", n, li.Treatment)
		}
		lines = append(lines, Line{
			Description: desc, Quantity: qty, Unit: strings.TrimSpace(li.Unit),
			UnitPrice: price, Amount: amount, Treatment: treatment,
		})
	}
	return lines, nil
}

// ComputeTotals works out the VAT breakdown of a set of lines. VAT is worked
// on the document's vatable total, not line by line, so rounding happens once.
// A seller that is not VAT-registered charges no VAT and shows its sales as
// non-VAT sales whatever the line treatment.
func ComputeTotals(lines []Line, pricesIncludeVAT, sellerVAT bool, rate BasisPoints) Totals {
	var t Totals
	var vatableGross Centavos
	for _, l := range lines {
		switch {
		case !sellerVAT:
			t.NonVATSales += l.Amount
		case l.Treatment == Exempt:
			t.ExemptSales += l.Amount
		case l.Treatment == ZeroRated:
			t.ZeroRated += l.Amount
		default:
			vatableGross += l.Amount
		}
	}
	if pricesIncludeVAT {
		t.VatableSales = NetOfVAT(vatableGross, rate)
		t.VAT = vatableGross - t.VatableSales
	} else {
		t.VatableSales = vatableGross
		t.VAT = ApplyRate(vatableGross, rate)
	}
	t.Total = t.VatableSales + t.VAT + t.ExemptSales + t.ZeroRated + t.NonVATSales
	return t
}

func (b *Book) buildInvoice(doc *Document, in DocInput) error {
	lines, err := parseLines(in.Lines, true)
	if err != nil {
		return err
	}
	doc.Lines = lines
	doc.PricesIncludeVAT = in.PricesIncludeVAT && b.Settings.VATRegistered
	doc.Totals = ComputeTotals(lines, doc.PricesIncludeVAT, doc.SellerVAT, doc.VATRate)
	if doc.Totals.Total > maxAmount {
		return errors.New("the invoice total is too large")
	}
	if err := addWithholding(doc, in); err != nil {
		return err
	}
	if doc.Totals.Total >= b.Settings.BuyerInfoThreshold || doc.Buyer.VATRegistered {
		var missing []string
		if doc.Buyer.Name == "" {
			missing = append(missing, "name")
		}
		if doc.Buyer.Address == "" {
			missing = append(missing, "address")
		}
		if doc.Buyer.TIN == "" {
			missing = append(missing, "TIN")
		}
		if len(missing) > 0 {
			why := fmt.Sprintf("the amount is ₱%s or more", FormatPesos(b.Settings.BuyerInfoThreshold))
			if doc.Buyer.VATRegistered {
				why = "the buyer is VAT-registered"
			}
			return fmt.Errorf("the buyer's %s must be shown because %s", strings.Join(missing, ", "), why)
		}
	}
	return nil
}

// addWithholding works the withholding line: one rate on the whole sale net of
// VAT, rounded once.
//
// shortcut: one rate for the whole invoice, add a rate per line when users bill
// services withheld at different rates together.
func addWithholding(doc *Document, in DocInput) error {
	switch in.Withholding {
	case "", WithholdingNo:
	case WithholdingYes:
		rate, err := ParseRate(in.CWTRate)
		if err != nil {
			return fmt.Errorf("withholding rate: %w", err)
		}
		if rate <= 0 || rate > 50_00 {
			return errors.New("give the rate the customer withholds at, more than 0% and no more than 50%")
		}
		doc.CWTRate = rate
		doc.Totals.CWT = ApplyRate(doc.Totals.Total-doc.Totals.VAT, rate)
	default:
		return fmt.Errorf("%q is not an answer to whether the customer withholds tax: use yes or no", in.Withholding)
	}
	doc.Withholding = in.Withholding
	return nil
}

func (b *Book) buildDelivery(doc *Document, in DocInput) error {
	if doc.Buyer.Name == "" {
		return errors.New("a delivery receipt names the consignee")
	}
	lines, err := parseLines(in.Lines, false)
	if err != nil {
		return err
	}
	doc.Lines = lines
	doc.PricesIncludeVAT = in.PricesIncludeVAT && b.Settings.VATRegistered
	doc.Totals = ComputeTotals(lines, doc.PricesIncludeVAT, doc.SellerVAT, doc.VATRate)
	if in.Trip != nil {
		trip := Trip{
			PlateNo: strings.ToUpper(strings.TrimSpace(in.Trip.PlateNo)), Driver: strings.TrimSpace(in.Trip.Driver),
			Origin: strings.TrimSpace(in.Trip.Origin), Destination: strings.TrimSpace(in.Trip.Destination),
		}
		if trip != (Trip{}) {
			doc.Trip = &trip
		}
	}
	return nil
}

func (b *Book) buildReceipt(doc *Document, in DocInput) error {
	if doc.Buyer.Name == "" {
		return errors.New("an official receipt names who paid")
	}
	if len(in.Applied) == 0 {
		return errors.New("an official receipt applies the payment to at least one invoice")
	}
	seen := map[int64]bool{}
	for i, a := range in.Applied {
		n := i + 1
		if seen[a.InvoiceSerial] {
			return fmt.Errorf("invoice %d appears twice on this receipt", a.InvoiceSerial)
		}
		seen[a.InvoiceSerial] = true
		inv, err := b.Get(Invoice, a.InvoiceSerial)
		if err != nil {
			return fmt.Errorf("payment %d: %w", n, err)
		}
		if inv.Status != Issued {
			return fmt.Errorf("invoice %d is %s and cannot be paid", a.InvoiceSerial, inv.Status)
		}
		if doc.Date < inv.Date {
			return fmt.Errorf("the receipt is dated %s, before invoice %d (%s)", doc.Date, a.InvoiceSerial, inv.Date)
		}
		cash, err := optionalPesos(a.Cash)
		if err != nil {
			return fmt.Errorf("payment %d cash: %w", n, err)
		}
		cwt, err := optionalPesos(a.CWT)
		if err != nil {
			return fmt.Errorf("payment %d withholding: %w", n, err)
		}
		if cash+cwt <= 0 {
			return fmt.Errorf("payment %d settles nothing", n)
		}
		if left := b.Outstanding(a.InvoiceSerial); cash+cwt > left {
			return fmt.Errorf("payment %d settles ₱%s but invoice %d has only ₱%s outstanding",
				n, FormatPesos(cash+cwt), a.InvoiceSerial, FormatPesos(left))
		}
		rate := b.Settings.CWTRate
		if inv.Withholding != "" { // the invoice says; "no" carries a rate of zero
			rate = inv.CWTRate
		}
		doc.Applied = append(doc.Applied, Application{
			InvoiceSerial: a.InvoiceSerial, Cash: cash, CWT: cwt,
			ExpectedCWT: ExpectedCWT(inv.Totals, cash+cwt, rate),
		})
		doc.Totals.Total += cash
	}
	return nil
}

// ExpectedCWT is the withholding a customer would deduct on settling part of
// an invoice: the rate applied to the VAT-exclusive share of the part settled.
func ExpectedCWT(inv Totals, settled Centavos, rate BasisPoints) Centavos {
	if inv.Total <= 0 {
		return 0
	}
	net := divRound(settled*(inv.Total-inv.VAT), inv.Total)
	return ApplyRate(net, rate)
}

func (b *Book) buildStatement(doc *Document, in DocInput) error {
	if doc.Buyer.Name == "" {
		return errors.New("a billing statement names the customer")
	}
	if len(in.Billed) == 0 {
		return errors.New("a billing statement lists at least one invoice")
	}
	seen := map[int64]bool{}
	for _, serial := range in.Billed {
		if seen[serial] {
			return fmt.Errorf("invoice %d is listed twice", serial)
		}
		seen[serial] = true
		inv, err := b.Get(Invoice, serial)
		if err != nil {
			return err
		}
		if inv.Status != Issued {
			return fmt.Errorf("invoice %d is %s", serial, inv.Status)
		}
		left := b.Outstanding(serial)
		if left <= 0 {
			return fmt.Errorf("invoice %d is fully paid", serial)
		}
		doc.Billed = append(doc.Billed, serial)
		doc.Lines = append(doc.Lines, Line{
			Description: fmt.Sprintf("Invoice No. %s dated %s, balance", b.invoiceDisplay(serial), inv.Date),
			Quantity:    1000, UnitPrice: left, Amount: left, Treatment: Vatable,
		})
		doc.Totals.Total += left
	}
	return nil
}

func optionalPesos(raw string) (Centavos, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	return ParsePesos(raw)
}

// Outstanding is what is still owed on an invoice: its total less the cash
// and withholding on every receipt that is not void.
func (b *Book) Outstanding(invoiceSerial int64) Centavos {
	inv, err := b.Get(Invoice, invoiceSerial)
	if err != nil || inv.Status != Issued {
		return 0
	}
	left := inv.Totals.Total
	for _, d := range b.Documents {
		if d.Type != OfficialReceipt || d.Status != Issued {
			continue
		}
		for _, a := range d.Applied {
			if a.InvoiceSerial == invoiceSerial {
				left -= a.Cash + a.CWT
			}
		}
	}
	return left
}

// VoidDocument cancels an issued document. The serial stays in the book, so
// the series is still accounted for; only its amounts stop counting.
func (b *Book) VoidDocument(t DocType, serial int64, reason, on string) (Document, error) {
	i := b.Find(t, serial)
	if i < 0 {
		return Document{}, fmt.Errorf("%s %d is not in the book", t, serial)
	}
	d := &b.Documents[i]
	if d.Status != Issued {
		return Document{}, fmt.Errorf("%s %d is already %s", t, serial, d.Status)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Document{}, errors.New("give the reason the document is void")
	}
	date, err := CheckDate(on)
	if err != nil {
		return Document{}, err
	}
	if date < d.Date {
		return Document{}, fmt.Errorf("it cannot be voided on %s, before it was issued on %s", date, d.Date)
	}
	if t == Invoice {
		for _, other := range b.Documents {
			if other.Type != OfficialReceipt || other.Status != Issued {
				continue
			}
			for _, a := range other.Applied {
				if a.InvoiceSerial == serial {
					return Document{}, fmt.Errorf("official receipt %d pays this invoice; void the receipt first", other.Serial)
				}
			}
		}
	}
	d.Status, d.VoidReason, d.VoidedOn = Void, reason, date
	return *d, nil
}

// Spoil records an unused leaf that was ruined, lost or cancelled before use,
// so its serial is accounted for.
func (b *Book) Spoil(t DocType, serial int64, reason, on string) (Document, error) {
	s := b.seriesFor(t, serial)
	if s == nil {
		return Document{}, fmt.Errorf("%s %d is not inside any approved range in the book", t, serial)
	}
	if b.Find(t, serial) >= 0 {
		return Document{}, fmt.Errorf("%s %d is already in the book; void it instead", t, serial)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Document{}, errors.New("give the reason the leaf was spoiled")
	}
	date, err := CheckDate(on)
	if err != nil {
		return Document{}, err
	}
	d := Document{Type: t, Serial: serial, SeriesID: s.ID, Date: date, Status: Spoiled, VoidReason: reason, VoidedOn: date, Manual: true}
	b.Documents = append(b.Documents, d)
	b.Normalise()
	return d, nil
}

// Set2307 records that the customer's BIR Form 2307 for the withholding on a
// receipt has been received (or clears it).
func (b *Book) Set2307(orSerial int64, received bool, on string) (Document, error) {
	i := b.Find(OfficialReceipt, orSerial)
	if i < 0 {
		return Document{}, fmt.Errorf("official receipt %d is not in the book", orSerial)
	}
	d := &b.Documents[i]
	if d.Status != Issued {
		return Document{}, fmt.Errorf("official receipt %d is %s", orSerial, d.Status)
	}
	if d.CWT() == 0 {
		return Document{}, fmt.Errorf("official receipt %d has no withholding to certify", orSerial)
	}
	if !received {
		d.Form2307, d.Form2307Date = false, ""
		return *d, nil
	}
	date, err := CheckDate(on)
	if err != nil {
		return Document{}, err
	}
	d.Form2307, d.Form2307Date = true, date
	return *d, nil
}

// Receivable is one invoice with money still owed.
type Receivable struct {
	Serial  int64    `json:"serial"`
	Display string   `json:"display"`
	Date    string   `json:"date"`
	Buyer   string   `json:"buyer"`
	Total   Centavos `json:"total"`
	Settled Centavos `json:"settled"`
	Balance Centavos `json:"balance"`
	Days    int      `json:"days"`
}

// Receivables lists unpaid invoices, oldest first, with days outstanding.
func (b *Book) Receivables(asOf string) []Receivable {
	out := []Receivable{}
	for _, d := range b.Documents {
		if d.Type != Invoice || d.Status != Issued {
			continue
		}
		left := b.Outstanding(d.Serial)
		if left <= 0 {
			continue
		}
		out = append(out, Receivable{
			Serial: d.Serial, Display: b.Display(d), Date: d.Date, Buyer: d.Buyer.Name,
			Total: d.Totals.Total, Settled: d.Totals.Total - left, Balance: left, Days: daysBetween(d.Date, asOf),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

// Display is a document's serial padded to its series width.
func (b *Book) Display(d Document) string {
	if s, err := b.FindSeries(d.SeriesID); err == nil {
		return FormatSerial(d.Serial, s.Width())
	}
	return strconv.FormatInt(d.Serial, 10)
}

func daysBetween(from, to string) int {
	a, err1 := time.Parse(DateLayout, from)
	z, err2 := time.Parse(DateLayout, to)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(z.Sub(a).Hours() / 24)
}
