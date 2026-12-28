package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/gst-inverted-duty-refund-rule-89/internal/refund"
)

func newTestServer(t *testing.T, path string) *Server {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	s := NewServer(store, ui)
	s.today = func() time.Time { return time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC) }
	return s
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		raw, _ := json.Marshal(b)
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

type heads map[string]string

func header(confirm bool) map[string]any {
	return map[string]any{"Label": "Nov footwear", "PeriodFrom": "2026-11", "PeriodTo": "2026-11", "FilingDate": "2026-12-24", "ReturnDueDate": "2026-12-20",
		"ATTNonZero": "16,00,000", "LedgerEnd": heads{"IGST": "50,000", "CGST": "10,000", "SGST": "10,000"},
		"LedgerAtFiling": heads{"IGST": "20,000", "CGST": "15,000", "SGST": "9,000"},
		"Confirm":        map[string]bool{"notExcluded": confirm, "notSameGoods": confirm, "returnsFiled": confirm}}
}

// The browser walkthrough's case, through the API: a November 2026 claim filed 24 December 2026.
func TestClaimFlow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	srv := newTestServer(t, path)
	if rec := do(t, srv, "GET", "/", nil); rec.Code != 200 {
		t.Fatalf("GET / = %d", rec.Code)
	}
	c := decode[claimResponse](t, do(t, srv, "POST", "/api/claim", map[string]string{"Label": ""}))
	id := c.Claim.ID
	q := "?id=" + id

	bad := header(false)
	bad["ATTNonZero"] = "16,00,00"
	if rec := do(t, srv, "PUT", "/api/claim"+q, bad); rec.Code != 400 || !strings.Contains(rec.Body.String(), "16,00,00") {
		t.Fatalf("a misplaced comma must be refused naming what was typed: %d %s", rec.Code, rec.Body)
	}
	bad = header(false)
	bad["Basis"] = "Not chosen"
	if rec := do(t, srv, "PUT", "/api/claim"+q, bad); rec.Code != 400 {
		t.Fatal("an option label submitted as a value must be refused")
	}
	if rec := do(t, srv, "PUT", "/api/claim"+q, header(false)); rec.Code != 200 {
		t.Fatalf("header: %s", rec.Body)
	}
	lines := []map[string]any{
		{"Kind": "inward", "Index": -1, "Inward": map[string]string{"Category": "inputs", "SupplierGSTIN": "27AAPFU0939F1ZV", "DocNo": "S-101", "DocDate": "2026-11-05", "HSN": "3921", "Rate": "18", "Taxable": "6,00,000", "IGST": "1,08,000", "AvailedPeriod": "2026-11", "Blocked": "no"}},
		{"Kind": "inward", "Index": -1, "Inward": map[string]string{"Category": "input-services", "SupplierGSTIN": "27AAPFU0939F1ZV", "DocNo": "JW-9", "DocDate": "2026-11-20", "HSN": "9988", "Rate": "18", "Taxable": "1,00,000", "CGST": "9,000", "SGST": "9,000", "AvailedPeriod": "2026-11", "AvailedOn": "2026-12-20"}},
		{"Kind": "outward", "Index": -1, "Outward": map[string]string{"DocNo": "F-1", "DocDate": "2026-11-10", "HSN": "6402", "Taxable": "10,00,000", "Rate": "5", "InterState": "no"}},
	}
	for _, l := range lines {
		if rec := do(t, srv, "POST", "/api/line"+q, l); rec.Code != 200 {
			t.Fatalf("line: %s", rec.Body)
		}
	}
	csv := "doc_no,doc_date,hsn,taxable_value,rate,inter_state\nF-2,2026-11-25,6402,\"4,00,000\",5,yes\n"
	r := decode[claimResponse](t, do(t, srv, "POST", "/api/import"+q+"&kind=outward", csv))
	if r.Result.Claimable != 40_250_00 || r.Result.Debit != (refund.Heads{IGST: 20_000_00, CGST: 11_250_00, SGST: 9_000_00}) {
		t.Fatalf("claimable %s debit %+v errors %+v", r.Result.Claimable, r.Result.Debit, r.Result.Errors)
	}
	if !r.Result.Draft {
		t.Fatal("unconfirmed: must be a draft")
	}
	file := map[string]any{"ClaimID": id, "Kind": "filed", "EventDate": "2026-12-24", "Ref": "AA2712260000017"}
	if rec := do(t, srv, "POST", "/api/event", file); rec.Code != 400 || !strings.Contains(rec.Body.String(), "DRAFT") {
		t.Fatalf("a draft must not be recorded as filed: %s", rec.Body)
	}
	do(t, srv, "PUT", "/api/claim"+q, header(true))
	do(t, srv, "PUT", "/api/settings", refund.Settings{TimeLimitYears: 2, FinalOrderDays: 60, Confirmed: true})
	if rec := do(t, srv, "POST", "/api/event", file); rec.Code != 200 {
		t.Fatalf("filing: %s", rec.Body)
	}
	// Filed: the draft is locked.
	if rec := do(t, srv, "PUT", "/api/claim"+q, header(true)); rec.Code != http.StatusConflict {
		t.Fatalf("editing a filed claim must be refused, got %d", rec.Code)
	}
	if rec := do(t, srv, "DELETE", "/api/claim"+q, nil); rec.Code != http.StatusConflict {
		t.Fatal("deleting a filed claim must be refused")
	}
	if rec := do(t, srv, "POST", "/api/event", map[string]any{"ClaimID": id, "Kind": "provisional", "EventDate": "2026-12-28", "Amount": heads{"IGST": "18,000", "CGST": "10,125", "SGST": "8,100"}}); rec.Code != 200 {
		t.Fatalf("provisional: %s", rec.Body)
	}
	tr := decode[[]struct {
		View refund.View `json:"view"`
	}](t, do(t, srv, "GET", "/api/tracker", nil))
	if len(tr) != 1 || tr[0].View.Claimed.Total() != 40_250_00 || tr[0].View.Provisional.Total() != 36_225_00 || tr[0].View.Unpaid != 36_225_00 {
		t.Fatalf("tracker %+v", tr)
	}
	// The CSV carries no ARN or GSTIN in its name.
	rec := do(t, srv, "GET", "/api/statement1.csv"+q, nil)
	cd := rec.Header().Get("Content-Disposition")
	if rec.Code != 200 || strings.Contains(cd, "AA27") || !strings.Contains(cd, "statement-1_2026-11_2026-11") || !strings.Contains(rec.Body.String(), "40250.00") {
		t.Fatalf("statement 1: %d %s %s", rec.Code, cd, rec.Body)
	}

	// Restart: everything is still there.
	srv2 := newTestServer(t, path)
	r2 := decode[claimResponse](t, do(t, srv2, "GET", "/api/claim"+q, nil))
	if !r2.Locked || r2.View == nil || r2.View.Provisional.Total() != 36_225_00 || len(r2.Claim.Outward) != 2 {
		t.Fatalf("after restart: %+v", r2.View)
	}
	// A fresh application after a deficiency memo starts from the figures filed.
	cp := decode[claimResponse](t, do(t, srv2, "POST", "/api/claim/copy"+q, nil))
	if cp.Locked || cp.Claim.FilingDate != "" || len(cp.Claim.Inward) != 2 {
		t.Fatalf("copy: %+v", cp.Claim)
	}
}

func TestDamagedFileRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty.json": "", "cut.json": `{"version":1,"claims":[{"id":"C1"`} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(p); err == nil {
			t.Errorf("%s opened as if it were fine", name)
		}
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	srv := newTestServer(t, path)
	c := decode[claimResponse](t, do(t, srv, "POST", "/api/claim", map[string]string{"Label": "keep"}))
	// A bad line leaves the claim as it was, in memory and on disk.
	rec := do(t, srv, "POST", "/api/line?id="+c.Claim.ID, map[string]any{"Kind": "outward", "Index": -1, "Outward": map[string]string{"DocNo": "X", "DocDate": "2026-11-10", "Taxable": "1,00", "Rate": "5"}})
	if rec.Code != 400 {
		t.Fatalf("bad amount accepted: %s", rec.Body)
	}
	r := decode[claimResponse](t, do(t, srv, "GET", "/api/claim?id="+c.Claim.ID, nil))
	if len(r.Claim.Outward) != 0 {
		t.Fatal("a refused line changed the claim")
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), `"docNo": "X"`) {
		t.Fatal("a refused line reached the file")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v, want owner-only", info.Mode().Perm())
	}
}

// Review (MSME-672): a file that parses but is not this tool's data (null, {}, another
// tool's JSON) used to open as empty and be overwritten by the first save.
func TestForeignOrBlankJSONRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"null.json": "null", "obj.json": "{}", "other.json": `{"version":1,"permits":[{"id":"P1"}]}`, "trail.json": `{"version":1}}`} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(p); err == nil {
			t.Errorf("%s opened as if it were this tool's data", name)
		}
		if raw, _ := os.ReadFile(p); string(raw) != content {
			t.Errorf("%s was changed", name)
		}
	}
	// A file this tool wrote still opens.
	p := filepath.Join(dir, "ours.json")
	s, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(func(d *Data) error { d.NextClaim = 3; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(p); err != nil {
		t.Fatalf("this tool's own file refused: %v", err)
	}
}
