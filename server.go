package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/bir-serial-compliant-receipt-book-ph/internal/receipts"
)

// maxBodyBytes caps every request body; the interface never sends much.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same loopback
// address; there is no other origin and no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	today func() string
}

// NewServer builds the router. today may be nil for the machine's clock.
func NewServer(store *Store, ui fs.FS, today func() string) *Server {
	if today == nil {
		today = func() string { return time.Now().Format(receipts.DateLayout) }
	}
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), today: today}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/documents", s.handleDocuments)
	s.mux.HandleFunc("GET /api/document", s.handleDocument)
	s.mux.HandleFunc("GET /api/receivables", s.handleReceivables)
	s.mux.HandleFunc("GET /api/summary", s.handleSummary)
	s.mux.HandleFunc("GET /api/sales-journal.csv", s.handleSalesCSV)
	s.mux.HandleFunc("GET /api/cash-receipts.csv", s.handleReceiptsCSV)
	s.mux.HandleFunc("GET /api/eis.json", s.handleEIS)

	s.mux.HandleFunc("POST /api/preview", s.handlePreview)
	s.mux.HandleFunc("POST /api/issue", s.handleIssue)
	s.mux.HandleFunc("POST /api/void", s.handleVoid)
	s.mux.HandleFunc("POST /api/spoil", s.handleSpoil)
	s.mux.HandleFunc("POST /api/2307", s.handle2307)
	s.mux.HandleFunc("POST /api/series", s.handleAddSeries)
	s.mux.HandleFunc("PUT /api/series", s.handleCloseSeries)
	s.mux.HandleFunc("DELETE /api/series", s.handleRemoveSeries)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
}

// ---------- reads ----------

type typeInfo struct {
	Code  receipts.DocType `json:"code"`
	Label string           `json:"label"`
	Next  string           `json:"next"`
	Note  string           `json:"note"`
}

type stateResponse struct {
	Today    string                  `json:"today"`
	DataFile string                  `json:"dataFile"`
	Settings settingsView            `json:"settings"`
	Ready    string                  `json:"ready"`
	Types    []typeInfo              `json:"types"`
	Series   []receipts.SeriesReport `json:"series"`
	CWTLine  cwtLine                 `json:"cwtLine"`
}

// cwtLine is the rule on the withholding line of an invoice, for the interface.
type cwtLine struct {
	From  string `json:"from"`
	Label string `json:"label"`
}

// settingsView shows rates and amounts the way the form edits them.
type settingsView struct {
	receipts.Settings
	VATRateText   string `json:"vatRateText"`
	CWTRateText   string `json:"cwtRateText"`
	ThresholdText string `json:"thresholdText"`
}

func viewSettings(st receipts.Settings) settingsView {
	return settingsView{
		Settings:      st,
		VATRateText:   strings.TrimSuffix(receipts.FormatRate(st.VATRate), "%"),
		CWTRateText:   strings.TrimSuffix(receipts.FormatRate(st.CWTRate), "%"),
		ThresholdText: receipts.PlainPesos(st.BuyerInfoThreshold),
	}
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := s.today()
	out := stateResponse{Today: today, DataFile: s.store.Path(),
		CWTLine: cwtLine{From: receipts.CWTLineFrom, Label: receipts.CWTLineLabel}}
	s.store.Read(func(b *receipts.Book) {
		out.Settings = viewSettings(b.Settings)
		if err := b.Settings.ReadyToIssue(); err != nil {
			out.Ready = err.Error()
		}
		for _, t := range receipts.AllDocTypes() {
			info := typeInfo{Code: t, Label: t.Label()}
			if series, n, err := b.NextSerial(t); err == nil {
				info.Next = receipts.FormatSerial(n, series.Width())
			} else {
				info.Note = err.Error()
			}
			out.Types = append(out.Types, info)
		}
		out.Series = b.Reports(today)
	})
	writeJSON(w, http.StatusOK, out)
}

// docView is a document with what the interface needs alongside it.
type docView struct {
	receipts.Document
	Display string            `json:"display"`
	Label   string            `json:"label"`
	Balance receipts.Centavos `json:"balance"`
	Series  *receipts.Series  `json:"series,omitempty"`
	// WithholdingOpen: the invoice should say whether the customer withholds.
	WithholdingOpen bool `json:"withholdingOpen,omitempty"`
}

func view(b *receipts.Book, d receipts.Document, withSeries bool) docView {
	v := docView{Document: d, Display: b.Display(d), Label: d.Type.Label(), WithholdingOpen: d.WithholdingOpen()}
	if d.Type == receipts.Invoice {
		v.Balance = b.Outstanding(d.Serial)
	}
	if withSeries {
		if series, err := b.FindSeries(d.SeriesID); err == nil {
			copied := *series
			v.Series = &copied
		}
	}
	return v
}

func (s *Server) handleDocuments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var filter receipts.DocType
	if raw := strings.TrimSpace(q.Get("type")); raw != "" {
		t, err := receipts.ParseDocType(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		filter = t
	}
	from, to := strings.TrimSpace(q.Get("from")), strings.TrimSpace(q.Get("to"))
	for _, d := range []string{from, to} {
		if d != "" {
			if _, err := receipts.CheckDate(d); err != nil {
				writeError(w, http.StatusBadRequest, err)
				return
			}
		}
	}
	buyer := strings.ToLower(strings.TrimSpace(q.Get("buyer")))
	out := []docView{}
	s.store.Read(func(b *receipts.Book) {
		for _, d := range b.Documents {
			if filter != "" && d.Type != filter {
				continue
			}
			if (from != "" && d.Date < from) || (to != "" && d.Date > to) {
				continue
			}
			if buyer != "" && !strings.Contains(strings.ToLower(d.Buyer.Name), buyer) {
				continue
			}
			out = append(out, view(b, d, false))
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDocument(w http.ResponseWriter, r *http.Request) {
	t, serial, err := typeSerial(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out docView
	var findErr error
	s.store.Read(func(b *receipts.Book) {
		var d receipts.Document
		if d, findErr = b.Get(t, serial); findErr == nil {
			out = view(b, d, true)
		}
	})
	if findErr != nil {
		writeError(w, http.StatusNotFound, findErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReceivables(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.dateParam(r, "asOf")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out []receipts.Receivable
	s.store.Read(func(b *receipts.Book) { out = b.Receivables(asOf) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) summary(r *http.Request) (receipts.Summary, error) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if strings.TrimSpace(from) == "" {
		from = s.today()[:8] + "01"
	}
	if strings.TrimSpace(to) == "" {
		to = s.today()
	}
	var out receipts.Summary
	var err error
	s.store.Read(func(b *receipts.Book) { out, err = b.Summarise(from, to) })
	return out, err
}

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.summary(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleSalesCSV(w http.ResponseWriter, r *http.Request) {
	s.csv(w, r, "sales-journal", receipts.WriteSalesJournalCSV)
}

func (s *Server) handleReceiptsCSV(w http.ResponseWriter, r *http.Request) {
	s.csv(w, r, "cash-receipts-journal", receipts.WriteCashReceiptsCSV)
}

func (s *Server) csv(w http.ResponseWriter, r *http.Request, name string, write func(io.Writer, receipts.Summary) error) {
	sum, err := s.summary(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s-to-%s.csv"`, name, sum.From, sum.To))
	// Once the first byte is out the status is sent; a failed write can only
	// stop, and an export changes nothing, so the owner simply downloads again.
	_ = write(w, sum)
}

func (s *Server) handleEIS(w http.ResponseWriter, r *http.Request) {
	sum, err := s.summary(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out receipts.EISExport
	s.store.Read(func(b *receipts.Book) { out, err = b.ExportEIS(sum.From, sum.To) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="eis-export-%s-to-%s.json"`, sum.From, sum.To))
	writeJSON(w, http.StatusOK, out)
}

// ---------- writes ----------

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var in receipts.DocInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out docView
	var err error
	s.store.Read(func(b *receipts.Book) {
		var d receipts.Document
		if d, err = b.Preview(in); err == nil {
			out = view(b, d, true)
		}
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleIssue(w http.ResponseWriter, r *http.Request) {
	var in receipts.DocInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, func(b *receipts.Book) (any, error) {
		d, err := b.Issue(in)
		if err != nil {
			return nil, err
		}
		return view(b, d, true), nil
	})
}

type cancelRequest struct {
	Type   receipts.DocType `json:"type"`
	Serial int64            `json:"serial"`
	Reason string           `json:"reason"`
	On     string           `json:"on"`
}

func (s *Server) handleVoid(w http.ResponseWriter, r *http.Request) {
	var in cancelRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, func(b *receipts.Book) (any, error) {
		t, err := receipts.ParseDocType(string(in.Type))
		if err != nil {
			return nil, err
		}
		d, err := b.VoidDocument(t, in.Serial, in.Reason, in.On)
		if err != nil {
			return nil, err
		}
		return view(b, d, false), nil
	})
}

func (s *Server) handleSpoil(w http.ResponseWriter, r *http.Request) {
	var in cancelRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, func(b *receipts.Book) (any, error) {
		t, err := receipts.ParseDocType(string(in.Type))
		if err != nil {
			return nil, err
		}
		d, err := b.Spoil(t, in.Serial, in.Reason, in.On)
		if err != nil {
			return nil, err
		}
		return view(b, d, false), nil
	})
}

type form2307Request struct {
	Serial   int64  `json:"serial"`
	Received bool   `json:"received"`
	On       string `json:"on"`
}

func (s *Server) handle2307(w http.ResponseWriter, r *http.Request) {
	var in form2307Request
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, func(b *receipts.Book) (any, error) {
		d, err := b.Set2307(in.Serial, in.Received, in.On)
		if err != nil {
			return nil, err
		}
		return view(b, d, false), nil
	})
}

func (s *Server) handleAddSeries(w http.ResponseWriter, r *http.Request) {
	var in receipts.Series
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, func(b *receipts.Book) (any, error) { return b.AddSeries(in) })
}

type closeRequest struct {
	ID     string `json:"id"`
	Closed bool   `json:"closed"`
}

func (s *Server) handleCloseSeries(w http.ResponseWriter, r *http.Request) {
	var in closeRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, func(b *receipts.Book) (any, error) {
		return in, b.SetSeriesClosed(in.ID, in.Closed)
	})
}

func (s *Server) handleRemoveSeries(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	s.write(w, func(b *receipts.Book) (any, error) {
		return map[string]string{"removed": id}, b.RemoveSeries(id)
	})
}

// settingsRequest carries rates and amounts as typed, parsed by the domain.
type settingsRequest struct {
	RegisteredName     string `json:"registeredName"`
	TradeName          string `json:"tradeName"`
	TIN                string `json:"tin"`
	Address            string `json:"address"`
	VATRegistered      bool   `json:"vatRegistered"`
	InvoiceTitle       string `json:"invoiceTitle"`
	NonVATNotice       string `json:"nonVatNotice"`
	VATRate            string `json:"vatRate"`
	BuyerInfoThreshold string `json:"buyerInfoThreshold"`
	CWTRate            string `json:"cwtRate"`
	LowWater           int64  `json:"lowWater"`
}

func (in settingsRequest) parse() (receipts.Settings, error) {
	st := receipts.Settings{
		RegisteredName: in.RegisteredName, TradeName: in.TradeName, TIN: in.TIN, Address: in.Address,
		VATRegistered: in.VATRegistered, InvoiceTitle: in.InvoiceTitle, NonVATNotice: in.NonVATNotice,
		LowWater: in.LowWater,
	}
	var err error
	if st.VATRate, err = receipts.ParseRate(in.VATRate); err != nil {
		return st, fmt.Errorf("VAT rate: %w", err)
	}
	if st.CWTRate, err = receipts.ParseRate(in.CWTRate); err != nil {
		return st, fmt.Errorf("withholding rate: %w", err)
	}
	if st.BuyerInfoThreshold, err = receipts.ParsePesos(in.BuyerInfoThreshold); err != nil {
		return st, fmt.Errorf("buyer-information threshold: %w", err)
	}
	return st, st.Validate()
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	st, err := in.parse()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, func(b *receipts.Book) (any, error) {
		b.Settings = st
		return viewSettings(st), nil
	})
}

// ---------- plumbing ----------

// write runs a change under the store's write lock and answers with its result.
func (s *Server) write(w http.ResponseWriter, fn func(b *receipts.Book) (any, error)) {
	var out any
	if err := s.store.Write(func(b *receipts.Book) error {
		var err error
		out, err = fn(b)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) dateParam(r *http.Request, name string) (string, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return s.today(), nil
	}
	return receipts.CheckDate(raw)
}

func typeSerial(r *http.Request) (receipts.DocType, int64, error) {
	t, err := receipts.ParseDocType(r.URL.Query().Get("type"))
	if err != nil {
		return "", 0, err
	}
	serial, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("serial")), 10, 64)
	if err != nil || serial < 1 {
		return "", 0, fmt.Errorf("%q is not a serial number", r.URL.Query().Get("serial"))
	}
	return t, serial, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
