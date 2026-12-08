package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type harness struct {
	t    *testing.T
	srv  *httptest.Server
	data string
}

func newHarness(t *testing.T, data string) *harness {
	t.Helper()
	store, err := OpenStore(data)
	if err != nil {
		t.Fatal(err)
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(store, ui, func() string { return "2026-03-15" }))
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, data: data}
}

func (h *harness) do(method, path string, body any, want int) []byte {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, reader)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		h.t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, want, out)
	}
	return out
}

func (h *harness) json(method, path string, body any, want int, target any) {
	h.t.Helper()
	if err := json.Unmarshal(h.do(method, path, body, want), target); err != nil {
		h.t.Fatal(err)
	}
}

func setUp(h *harness) {
	h.do("PUT", "/api/settings", map[string]any{
		"registeredName": "Bagwis Trucking Services", "tin": "123456789", "address": "Calamba, Laguna",
		"vatRegistered": true, "invoiceTitle": "SERVICE INVOICE", "vatRate": "12", "cwtRate": "2",
		"buyerInfoThreshold": "1,000", "lowWater": 5,
	}, http.StatusOK)
	h.do("POST", "/api/series", map[string]any{"type": "SI", "atpNumber": "OCN-1", "atpDate": "2026-01-02", "from": 1, "to": 500}, http.StatusOK)
	h.do("POST", "/api/series", map[string]any{"type": "OR", "atpNumber": "OCN-2", "atpDate": "2026-01-02", "from": 1, "to": 500}, http.StatusOK)
}

var buyer = map[string]any{"name": "Lakbay Foods Corp.", "tin": "987654321", "address": "Pasig City", "vatRegistered": true}

func TestEndToEnd(t *testing.T) {
	data := filepath.Join(t.TempDir(), "book.json")
	h := newHarness(t, data)

	// Nothing can be issued before the seller's details are set.
	var state stateResponse
	h.json("GET", "/api/state", nil, http.StatusOK, &state)
	if state.Ready == "" || state.Today != "2026-03-15" {
		t.Fatalf("state %+v", state)
	}
	setUp(h)
	h.json("GET", "/api/state", nil, http.StatusOK, &state)
	if state.Ready != "" || state.Settings.TIN != "123-456-789-000" || state.Types[0].Next != "001" || len(state.Series) != 2 {
		t.Fatalf("state after setup %+v", state)
	}

	invoice := map[string]any{"type": "SI", "date": "2026-03-01", "buyer": buyer,
		"lines": []map[string]any{{"description": "Trucking Calamba–Pasig", "quantity": "1", "unit": "trip", "unitPrice": "10,000"}}}

	var preview docView
	h.json("POST", "/api/preview", invoice, http.StatusOK, &preview)
	if preview.Totals.Total != 1120000 || preview.Display != "001" {
		t.Fatalf("preview %+v", preview)
	}

	var issued docView
	h.json("POST", "/api/issue", invoice, http.StatusOK, &issued)
	if issued.Serial != 1 || issued.Balance != 1120000 || issued.Series == nil || issued.Series.ATPNumber != "OCN-1" {
		t.Fatalf("issued %+v", issued)
	}

	// A receipt settling it, with 2% withheld on the net.
	var or docView
	h.json("POST", "/api/issue", map[string]any{"type": "OR", "date": "2026-03-10", "buyer": buyer,
		"applied": []map[string]any{{"invoiceSerial": 1, "cash": "11,000", "cwt": "200"}}}, http.StatusOK, &or)
	if or.Totals.Total != 1100000 {
		t.Fatalf("receipt %+v", or)
	}

	var sum struct {
		Sales       struct{ Total int64 }
		Collections struct{ CWT int64 }
		Pending2307 []struct{ Quarter string }
	}
	h.json("GET", "/api/summary?from=2026-01-01&to=2026-03-31", nil, http.StatusOK, &sum)
	if sum.Sales.Total != 1120000 || sum.Collections.CWT != 20000 || len(sum.Pending2307) != 1 {
		t.Fatalf("summary %+v", sum)
	}
	h.do("POST", "/api/2307", map[string]any{"serial": 1, "received": true, "on": "2026-03-14"}, http.StatusOK)
	h.json("GET", "/api/summary?from=2026-01-01&to=2026-03-31", nil, http.StatusOK, &sum)
	if len(sum.Pending2307) != 0 {
		t.Fatalf("2307 still pending %+v", sum)
	}

	csv := string(h.do("GET", "/api/sales-journal.csv?from=2026-03-01&to=2026-03-31", nil, http.StatusOK))
	if !strings.Contains(csv, "2026-03-01,001,issued,Lakbay Foods Corp.") {
		t.Errorf("sales CSV %s", csv)
	}
	receiptsCSV := string(h.do("GET", "/api/cash-receipts.csv?from=2026-03-01&to=2026-03-31", nil, http.StatusOK))
	if !strings.Contains(receiptsCSV, "11000.00,200.00,yes") {
		t.Errorf("receipts CSV %s", receiptsCSV)
	}
	var eis struct {
		Format    string
		Documents []struct{ TotalAmount string }
	}
	h.json("GET", "/api/eis.json?from=2026-03-01&to=2026-03-31", nil, http.StatusOK, &eis)
	if len(eis.Documents) != 2 || eis.Documents[0].TotalAmount != "11200.00" {
		t.Errorf("eis %+v", eis)
	}

	// Refusals come back as 400 with a reason.
	h.do("POST", "/api/void", map[string]any{"type": "SI", "serial": 1, "reason": "x", "on": "2026-03-11"}, http.StatusBadRequest)
	h.do("POST", "/api/issue", map[string]any{"type": "SI", "date": "2026-02-01", "buyer": buyer,
		"lines": []map[string]any{{"description": "x", "quantity": "1", "unitPrice": "1"}}}, http.StatusBadRequest)
	h.do("POST", "/api/issue", map[string]any{"type": "XX"}, http.StatusBadRequest)
	h.do("POST", "/api/issue", map[string]any{"bogus": 1}, http.StatusBadRequest)
	h.do("GET", "/api/document?type=SI&serial=9", nil, http.StatusNotFound)
	h.do("GET", "/api/summary?from=2026-04-01&to=2026-03-01", nil, http.StatusBadRequest)
	h.do("PUT", "/api/settings", map[string]any{"vatRate": "abc", "cwtRate": "2", "buyerInfoThreshold": "1"}, http.StatusBadRequest)

	h.do("POST", "/api/void", map[string]any{"type": "OR", "serial": 1, "reason": "bounced", "on": "2026-03-12"}, http.StatusOK)
	h.do("POST", "/api/spoil", map[string]any{"type": "SI", "serial": 2, "reason": "torn", "on": "2026-03-12"}, http.StatusOK)

	var docs []docView
	h.json("GET", "/api/documents?type=SI", nil, http.StatusOK, &docs)
	if len(docs) != 2 || docs[1].Status != "spoiled" || docs[0].Balance != 1120000 {
		t.Fatalf("documents %+v", docs)
	}
	var recv []struct{ Days int }
	h.json("GET", "/api/receivables", nil, http.StatusOK, &recv)
	if len(recv) != 1 || recv[0].Days != 14 {
		t.Fatalf("receivables %+v", recv)
	}

	// Series: a used one cannot be removed, an unused one can.
	h.do("DELETE", "/api/series?id=S1", nil, http.StatusBadRequest)
	h.do("POST", "/api/series", map[string]any{"type": "DR", "atpNumber": "", "atpDate": "2026-01-02", "from": 1, "to": 100}, http.StatusOK)
	h.do("PUT", "/api/series", map[string]any{"id": "S3", "closed": true}, http.StatusOK)
	h.do("DELETE", "/api/series?id=S3", nil, http.StatusOK)

	// Everything is on disk, private, and comes back on restart.
	info, err := os.Stat(data)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v", info.Mode().Perm())
	}
	h2 := newHarness(t, data)
	h2.json("GET", "/api/documents", nil, http.StatusOK, &docs)
	if len(docs) != 3 {
		t.Fatalf("after reopen: %d documents", len(docs))
	}
}

func TestInterfaceIsServed(t *testing.T) {
	h := newHarness(t, filepath.Join(t.TempDir(), "book.json"))
	page := string(h.do("GET", "/", nil, http.StatusOK))
	if !strings.Contains(page, "<title>BIR Serial-Compliant Receipt Book") {
		t.Error("index page missing its title")
	}
	for _, asset := range []string{"/assets/app.js", "/assets/style.css", "/assets/ui.js"} {
		h.do("GET", asset, nil, http.StatusOK)
	}
	if _, err := os.Stat(h.data); err == nil {
		t.Error("looking at the tool created the data file")
	}
}

func TestBadDataFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Error("a corrupt data file was accepted")
	}
}
