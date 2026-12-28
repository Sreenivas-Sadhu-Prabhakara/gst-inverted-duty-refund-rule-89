package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/gst-inverted-duty-refund-rule-89/internal/refund"
)

const maxBodyBytes = 4 << 20 // a CSV of a few thousand invoices fits

var errLocked = errors.New("this claim is recorded as filed: its figures are kept as filed and cannot be edited. Copy it to a new draft for a fresh application")

// Server serves the interface and a same-origin JSON API over one Store.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	today func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), today: localToday}
	s.routes()
	return s
}

func localToday() time.Time {
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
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
	s.mux.HandleFunc("GET /api/claim", s.handleGetClaim)
	s.mux.HandleFunc("POST /api/claim", s.handleNewClaim)
	s.mux.HandleFunc("PUT /api/claim", s.handlePutClaim)
	s.mux.HandleFunc("DELETE /api/claim", s.handleDeleteClaim)
	s.mux.HandleFunc("POST /api/claim/copy", s.handleCopyClaim)
	s.mux.HandleFunc("POST /api/line", s.handleLine)
	s.mux.HandleFunc("DELETE /api/line", s.handleDeleteLine)
	s.mux.HandleFunc("POST /api/import", s.handleImport)
	s.mux.HandleFunc("GET /api/statement1.csv", s.handleStatement1)
	s.mux.HandleFunc("GET /api/statement1a.csv", s.handleStatement1A)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	s.mux.HandleFunc("POST /api/event", s.handleEvent)
	s.mux.HandleFunc("GET /api/tracker", s.handleTracker)
}

// ---------- reads ----------

type claimSummary struct {
	ID        string       `json:"id"`
	Label     string       `json:"label"`
	Period    string       `json:"period"`
	Filed     bool         `json:"filed"`
	Claimable refund.Paise `json:"claimable"`
	Draft     bool         `json:"draft"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Today    string          `json:"today"`
		DataFile string          `json:"dataFile"`
		Settings refund.Settings `json:"settings"`
		Claims   []claimSummary  `json:"claims"`
	}{Today: refund.Day(s.today()), DataFile: s.store.Path(), Claims: []claimSummary{}}
	s.store.Read(func(d *Data) {
		out.Settings = d.Settings
		for _, c := range d.Claims {
			res := refund.Compute(c, d.Settings)
			_, filed := d.Record.FiledEvent(c.ID)
			out.Claims = append(out.Claims, claimSummary{ID: c.ID, Label: c.Label, Period: c.PeriodFrom + " to " + c.PeriodTo,
				Filed: filed, Claimable: res.Claimable, Draft: res.Draft})
		}
	})
	writeJSON(w, http.StatusOK, out)
}

type claimResponse struct {
	Claim       refund.Claim           `json:"claim"`
	Result      refund.Result          `json:"result"`
	Statement1  []refund.Statement1Row `json:"statement1"`
	Inward1A    [][]string             `json:"inward1A"`
	Outward1A   [][]string             `json:"outward1A"`
	OutwardTax  []refund.Heads         `json:"outwardTax"`
	Locked      bool                   `json:"locked"`
	View        *refund.View           `json:"view"`
	LaterFiled  []string               `json:"laterFiled"`
	LayoutNote  string                 `json:"layoutNote"`
	InHeadings  []string               `json:"inHeadings"`
	OutHeadings []string               `json:"outHeadings"`
	S1Headings  []string               `json:"s1Headings"`
	WorkedUnder string                 `json:"workedUnder"`
}

func (s *Server) claimView(d *Data, c refund.Claim) claimResponse {
	res := refund.Compute(c, d.Settings)
	out := claimResponse{Claim: c, Result: res, Statement1: refund.Statement1(c, res.Chosen()),
		Inward1A: refund.Statement1AInward(c, res), Outward1A: refund.Statement1AOutward(c), OutwardTax: []refund.Heads{},
		LayoutNote: refund.LayoutNote, InHeadings: refund.Statement1AInwardHeadings, OutHeadings: refund.Statement1AOutwardHeadings,
		S1Headings: refund.Statement1Headings, LaterFiled: []string{}}
	for _, o := range c.Outward {
		out.OutwardTax = append(out.OutwardTax, o.Tax())
	}
	if w := res.Chosen(); w != nil {
		out.WorkedUnder = refund.WorkedUnder(c, w)
	}
	if v, ok := d.Record.ViewOf(c.ID, d.Settings, s.today()); ok {
		out.Locked, out.View = true, &v
	} else if to, err := refund.ParseMonth(c.PeriodTo); err == nil {
		out.LaterFiled = append(out.LaterFiled, d.Record.LaterFiled(to, c.ID)...)
	}
	if out.Inward1A == nil {
		out.Inward1A = [][]string{}
	}
	if out.Outward1A == nil {
		out.Outward1A = [][]string{}
	}
	return out
}

func findClaim(d *Data, id string) (int, error) {
	for i, c := range d.Claims {
		if c.ID == id {
			return i, nil
		}
	}
	return -1, fmt.Errorf("there is no claim %q", id)
}

func (s *Server) handleGetClaim(w http.ResponseWriter, r *http.Request) {
	var out claimResponse
	var err error
	s.store.Read(func(d *Data) {
		var i int
		if i, err = findClaim(d, r.URL.Query().Get("id")); err == nil {
			out = s.claimView(d, d.Claims[i])
		}
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTracker(w http.ResponseWriter, r *http.Request) {
	type row struct {
		Label string      `json:"label"`
		View  refund.View `json:"view"`
	}
	out := []row{}
	s.store.Read(func(d *Data) {
		for _, c := range d.Claims {
			if v, ok := d.Record.ViewOf(c.ID, d.Settings, s.today()); ok {
				out = append(out, row{Label: c.Label, View: v})
			}
		}
	})
	writeJSON(w, http.StatusOK, out)
}

// ---------- writes ----------

// mutate runs fn on the claim named by ?id=, refusing a filed one.
func (s *Server) mutate(w http.ResponseWriter, r *http.Request, fn func(d *Data, c *refund.Claim) error) {
	id := r.URL.Query().Get("id")
	var out claimResponse
	err := s.store.Write(func(d *Data) error {
		i, err := findClaim(d, id)
		if err != nil {
			return err
		}
		if _, filed := d.Record.FiledEvent(id); filed {
			return errLocked
		}
		if err := fn(d, &d.Claims[i]); err != nil {
			return err
		}
		out = s.claimView(d, d.Claims[i])
		return nil
	})
	switch {
	case errors.Is(err, errLocked):
		writeError(w, http.StatusConflict, err)
	case err != nil:
		writeError(w, http.StatusBadRequest, err)
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

func (s *Server) handleNewClaim(w http.ResponseWriter, r *http.Request) {
	var in struct{ Label string }
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out claimResponse
	err := s.store.Write(func(d *Data) error {
		d.NextClaim++
		c := refund.Claim{ID: "C" + strconv.Itoa(d.NextClaim), Label: strings.TrimSpace(in.Label), Inward: []refund.Inward{}, Outward: []refund.Outward{}}
		if c.Label == "" {
			c.Label = "Claim " + strconv.Itoa(d.NextClaim)
		}
		d.Claims = append(d.Claims, c)
		out = s.claimView(d, c)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCopyClaim(w http.ResponseWriter, r *http.Request) {
	var out claimResponse
	err := s.store.Write(func(d *Data) error {
		i, err := findClaim(d, r.URL.Query().Get("id"))
		if err != nil {
			return err
		}
		c := d.Claims[i]
		if e, ok := d.Record.FiledEvent(c.ID); ok && e.Snapshot != nil {
			c = e.Snapshot.Claim // the figures as filed, not any later state
		}
		raw, _ := json.Marshal(c)
		var cp refund.Claim
		_ = json.Unmarshal(raw, &cp)
		d.NextClaim++
		cp.ID = "C" + strconv.Itoa(d.NextClaim)
		cp.Label = strings.TrimSpace(c.Label + " (fresh application)")
		cp.FilingDate = ""
		d.Claims = append(d.Claims, cp)
		out = s.claimView(d, cp)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type headsInput struct{ IGST, CGST, SGST string }

func (h headsInput) parse(what string) (refund.Heads, error) {
	var out refund.Heads
	var err error
	if out.IGST, err = refund.ParsePaise(h.IGST); err != nil {
		return out, fmt.Errorf("%s IGST: %w", what, err)
	}
	if out.CGST, err = refund.ParsePaise(h.CGST); err != nil {
		return out, fmt.Errorf("%s CGST: %w", what, err)
	}
	if out.SGST, err = refund.ParsePaise(h.SGST); err != nil {
		return out, fmt.Errorf("%s SGST/UTGST: %w", what, err)
	}
	return out, nil
}

type headerInput struct {
	Label, PeriodFrom, PeriodTo, FilingDate, Basis, ReturnDueDate string
	ATTNonZero, ATTZeroGoods, ATTZeroServices                     string
	LedgerEnd, LedgerAtFiling                                     headsInput
	Confirm                                                       refund.Confirmations
}

func canonMonth(what, s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	m, err := refund.ParseMonth(s)
	if err != nil {
		return "", fmt.Errorf("%s: %w", what, err)
	}
	return m.String(), nil
}

func canonDate(what, s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	d, err := refund.ParseDate(s)
	if err != nil {
		return "", fmt.Errorf("%s: %w", what, err)
	}
	return refund.Day(d), nil
}

func (s *Server) handlePutClaim(w http.ResponseWriter, r *http.Request) {
	var in headerInput
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.mutate(w, r, func(d *Data, c *refund.Claim) error {
		var err error
		next := *c
		next.Label = strings.TrimSpace(in.Label)
		if next.PeriodFrom, err = canonMonth("first month", in.PeriodFrom); err != nil {
			return err
		}
		if next.PeriodTo, err = canonMonth("last month", in.PeriodTo); err != nil {
			return err
		}
		if next.FilingDate, err = canonDate("filing date", in.FilingDate); err != nil {
			return err
		}
		if next.ReturnDueDate, err = canonDate("GSTR-3B due date", in.ReturnDueDate); err != nil {
			return err
		}
		switch b := refund.FormulaBasis(in.Basis); b {
		case refund.BasisUnset, refund.BasisFilingDate, refund.BasisPeriod:
			next.Basis = b
		default:
			return fmt.Errorf("%q is not a reading of the formula", in.Basis)
		}
		for _, f := range []struct {
			dst   *refund.Paise
			typed string
			what  string
		}{{&next.ATTNonZero, in.ATTNonZero, "3a non zero-rated supply"}, {&next.ATTZeroGoods, in.ATTZeroGoods, "3b zero-rated goods"}, {&next.ATTZeroServices, in.ATTZeroServices, "3c zero-rated services"}} {
			if *f.dst, err = refund.ParsePaise(f.typed); err != nil {
				return fmt.Errorf("%s: %w", f.what, err)
			}
		}
		if next.LedgerEnd, err = in.LedgerEnd.parse("ledger at the end of the period,"); err != nil {
			return err
		}
		if next.LedgerAtFiling, err = in.LedgerAtFiling.parse("ledger on the filing day,"); err != nil {
			return err
		}
		next.Confirm = in.Confirm
		*c = next
		return nil
	})
}

type lineInput struct {
	Kind    string // inward or outward
	Index   int    // -1 to add
	Inward  refund.InwardInput
	Outward refund.OutwardInput
}

func (s *Server) handleLine(w http.ResponseWriter, r *http.Request) {
	var in lineInput
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.mutate(w, r, func(d *Data, c *refund.Claim) error {
		switch in.Kind {
		case "inward":
			l, err := in.Inward.Parse()
			if err != nil {
				return err
			}
			return place(&c.Inward, in.Index, l)
		case "outward":
			l, err := in.Outward.Parse()
			if err != nil {
				return err
			}
			return place(&c.Outward, in.Index, l)
		}
		return fmt.Errorf("%q is not inward or outward", in.Kind)
	})
}

func place[T any](list *[]T, i int, v T) error {
	if i < 0 {
		*list = append(*list, v)
		return nil
	}
	if i >= len(*list) {
		return fmt.Errorf("there is no line %d", i+1)
	}
	(*list)[i] = v
	return nil
}

func (s *Server) handleDeleteLine(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	i, err := strconv.Atoi(q.Get("i"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("which line?"))
		return
	}
	s.mutate(w, r, func(d *Data, c *refund.Claim) error {
		switch q.Get("kind") {
		case "inward":
			return drop(&c.Inward, i)
		case "outward":
			return drop(&c.Outward, i)
		}
		return fmt.Errorf("%q is not inward or outward", q.Get("kind"))
	})
}

func drop[T any](list *[]T, i int) error {
	if i < 0 || i >= len(*list) {
		return fmt.Errorf("there is no line %d", i+1)
	}
	*list = append((*list)[:i], (*list)[i+1:]...)
	return nil
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	kind := r.URL.Query().Get("kind")
	s.mutate(w, r, func(d *Data, c *refund.Claim) error {
		switch kind {
		case "inward":
			lines, err := refund.ImportInward(raw)
			if err != nil {
				return err
			}
			c.Inward = append(c.Inward, lines...)
		case "outward":
			lines, err := refund.ImportOutward(raw)
			if err != nil {
				return err
			}
			c.Outward = append(c.Outward, lines...)
		default:
			return fmt.Errorf("%q is not inward or outward", kind)
		}
		return nil
	})
}

func (s *Server) handleDeleteClaim(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	err := s.store.Write(func(d *Data) error {
		i, err := findClaim(d, id)
		if err != nil {
			return err
		}
		if _, filed := d.Record.FiledEvent(id); filed {
			return errLocked
		}
		d.Claims = append(d.Claims[:i], d.Claims[i+1:]...)
		return nil
	})
	if errors.Is(err, errLocked) {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) csvOf(w http.ResponseWriter, r *http.Request, name string, build func(c refund.Claim, res refund.Result) []byte) {
	var body []byte
	var period string
	var err error
	s.store.Read(func(d *Data) {
		var i int
		if i, err = findClaim(d, r.URL.Query().Get("id")); err != nil {
			return
		}
		c := d.Claims[i]
		if e, ok := d.Record.FiledEvent(c.ID); ok && e.Snapshot != nil {
			c = e.Snapshot.Claim
		}
		res := refund.Compute(c, d.Settings)
		if res.Chosen() == nil && name == "statement-1" {
			err = errors.New("no formula applies yet: fix the problems shown or choose the reading of the formula")
			return
		}
		body, period = build(c, res), c.PeriodFrom+"_"+c.PeriodTo
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// No GSTIN or ARN in the file name.
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s_%s.csv"`, name, period))
	_, _ = w.Write(body)
}

func (s *Server) handleStatement1(w http.ResponseWriter, r *http.Request) {
	s.csvOf(w, r, "statement-1", func(c refund.Claim, res refund.Result) []byte {
		return refund.Statement1CSV(c, res.Chosen(), res.Draft)
	})
}

func (s *Server) handleStatement1A(w http.ResponseWriter, r *http.Request) {
	s.csvOf(w, r, "statement-1a", refund.Statement1ACSV)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in refund.Settings
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.TimeLimitYears < 1 || in.TimeLimitYears > 10 || in.FinalOrderDays < 1 || in.FinalOrderDays > 365 {
		writeError(w, http.StatusBadRequest, errors.New("time limit must be 1 to 10 years and order days 1 to 365"))
		return
	}
	err := s.store.Write(func(d *Data) error { d.Settings = in; return nil })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

type eventInput struct {
	ClaimID, Kind, EventDate, Ref, Supersedes, Note string
	Amount, Rejected                                headsInput
}

func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request) {
	var in eventInput
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	amount, err := in.Amount.parse("amount")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rejected, err := in.Rejected.parse("rejected")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved refund.Event
	err = s.store.Write(func(d *Data) error {
		i, err := findClaim(d, in.ClaimID)
		if err != nil {
			return err
		}
		e := refund.Event{ClaimID: in.ClaimID, Kind: refund.EventKind(in.Kind), EventDate: in.EventDate, Ref: in.Ref,
			Amount: amount, Rejected: rejected, Supersedes: strings.TrimSpace(in.Supersedes), Note: in.Note}
		if e.Kind == refund.Filed {
			c := d.Claims[i]
			// Recorded as filed on the date typed: the worked figures must use that date.
			fd, err := canonDate("filing date", in.EventDate)
			if err != nil {
				return err
			}
			c.FilingDate = fd
			res := refund.Compute(c, d.Settings)
			if res.Draft {
				return fmt.Errorf("the pack is still a DRAFT, so it cannot be recorded as filed: %s", strings.Join(res.DraftReasons, "; "))
			}
			if e.Amount.Total() == 0 {
				e.Amount = res.Debit
			}
			e.Snapshot = &refund.Snapshot{Claim: c, Applies: res.Applies, MaxRefund: res.MaxRefund, Claimable: res.Claimable, Debit: res.Debit}
			d.Claims[i] = c
		}
		saved, err = d.Record.Append(e, s.today())
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
