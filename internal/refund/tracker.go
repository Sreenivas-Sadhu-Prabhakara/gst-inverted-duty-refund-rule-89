package refund

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// EventKind is what happened to a filed claim.
type EventKind string

const (
	Filed        EventKind = "filed"        // RFD-01 filed: carries the figures filed
	Acknowledged EventKind = "acknowledged" // RFD-02
	Deficiency   EventKind = "deficiency"   // RFD-03 deficiency memo: a fresh application is needed
	Provisional  EventKind = "provisional"  // RFD-04 provisional refund order
	Final        EventKind = "final"        // RFD-06 final order: sanctioned and rejected amounts
	Paid         EventKind = "paid"         // money received in the bank (RFD-05 payment advice)
	Withdrawn    EventKind = "withdrawn"
	Void         EventKind = "void" // cancels an entry made in error; the entry stays visible, struck out
)

var kindLabel = map[EventKind]string{
	Filed: "Filed (RFD-01)", Acknowledged: "Acknowledged (RFD-02)", Deficiency: "Deficiency memo (RFD-03)",
	Provisional: "Provisional order (RFD-04)", Final: "Final order (RFD-06)", Paid: "Refund received",
	Withdrawn: "Withdrawn", Void: "Entry cancelled",
}

// Label is the kind as people read it.
func (k EventKind) Label() string { return kindLabel[k] }

// Snapshot is the claim exactly as it was worked out on the day it was
// recorded as filed. Later edits to a draft never reach it.
type Snapshot struct {
	Claim     Claim  `json:"claim"`
	Applies   string `json:"applies"`
	MaxRefund Paise  `json:"maxRefund"`
	Claimable Paise  `json:"claimable"`
	Debit     Heads  `json:"debit"`
}

// Event is one entry in the claim record. Entries are only ever added: a
// correction is a new entry that names the one it supersedes.
type Event struct {
	ID         string    `json:"id"`
	ClaimID    string    `json:"claimId"`
	Kind       EventKind `json:"kind"`
	RecordedAt string    `json:"recordedAt"` // when it was typed in, from this machine's clock
	EventDate  string    `json:"eventDate"`  // the date on the order or filing, as the operator states it
	Ref        string    `json:"ref"`        // ARN or order number
	Amount     Heads     `json:"amount"`     // claimed, provisionally sanctioned, sanctioned or received
	Rejected   Heads     `json:"rejected"`   // final order only
	Supersedes string    `json:"supersedes,omitempty"`
	Note       string    `json:"note"`
	Snapshot   *Snapshot `json:"snapshot,omitempty"`
}

// Record is the append-only list of events across all claims.
type Record struct {
	Events []Event `json:"events"`
	Next   int     `json:"next"`
}

// supersededBy maps an event ID to the ID of the entry that replaced or cancelled it.
func (r *Record) supersededBy() map[string]string {
	out := map[string]string{}
	for _, e := range r.Events {
		if e.Supersedes != "" {
			out[e.Supersedes] = e.ID
		}
	}
	return out
}

func (r *Record) find(id string) (Event, bool) {
	for _, e := range r.Events {
		if e.ID == id {
			return e, true
		}
	}
	return Event{}, false
}

// effective are the claim's events that still count: not superseded, not a void entry.
func (r *Record) effective(claimID string) []Event {
	sup := r.supersededBy()
	var out []Event
	for _, e := range r.Events {
		if e.ClaimID == claimID && sup[e.ID] == "" && e.Kind != Void {
			out = append(out, e)
		}
	}
	return out
}

// FiledEvent is the claim's filing entry, if any. A filing is never superseded.
func (r *Record) FiledEvent(claimID string) (Event, bool) {
	for _, e := range r.Events {
		if e.ClaimID == claimID && e.Kind == Filed {
			return e, true
		}
	}
	return Event{}, false
}

// Append validates an entry and adds it. today is taken at the moment of
// entry, so an event cannot be dated in the future.
func (r *Record) Append(e Event, today time.Time) (Event, error) {
	if _, ok := kindLabel[e.Kind]; !ok {
		return e, fmt.Errorf("%q is not a kind of entry", e.Kind)
	}
	d, err := ParseDate(e.EventDate)
	if err != nil {
		return e, fmt.Errorf("date of the %s: %w", strings.ToLower(e.Kind.Label()), err)
	}
	if d.After(today) {
		return e, fmt.Errorf("%s is after today (%s): record an order once it has been issued", Day(d), Day(today))
	}
	e.EventDate = Day(d)
	e.Ref = strings.TrimSpace(e.Ref)
	e.Note = strings.TrimSpace(e.Note)
	for _, h := range []Paise{e.Amount.IGST, e.Amount.CGST, e.Amount.SGST, e.Rejected.IGST, e.Rejected.CGST, e.Rejected.SGST} {
		if h < 0 {
			return e, fmt.Errorf("amounts cannot be negative")
		}
	}
	filed, isFiled := r.FiledEvent(e.ClaimID)
	if e.Kind == Filed {
		if isFiled {
			return e, fmt.Errorf("this claim is already recorded as filed on %s; for a fresh application after a deficiency memo, copy it to a new draft", filed.EventDate)
		}
		if e.Snapshot == nil {
			return e, fmt.Errorf("a filing needs the figures worked out at filing")
		}
		if e.Ref == "" {
			return e, fmt.Errorf("the ARN of the filed application is needed")
		}
		if e.Amount.Total() <= 0 {
			return e, fmt.Errorf("the amount claimed is needed")
		}
		if e.Amount.IGST > e.Snapshot.Debit.IGST || e.Amount.CGST > e.Snapshot.Debit.CGST || e.Amount.SGST > e.Snapshot.Debit.SGST {
			return e, fmt.Errorf("the amount claimed (IGST ₹%s, CGST ₹%s, SGST ₹%s) is more than the claimable split worked out (IGST ₹%s, CGST ₹%s, SGST ₹%s)",
				e.Amount.IGST, e.Amount.CGST, e.Amount.SGST, e.Snapshot.Debit.IGST, e.Snapshot.Debit.CGST, e.Snapshot.Debit.SGST)
		}
		if e.Supersedes != "" {
			return e, fmt.Errorf("a filing cannot replace another entry")
		}
	} else {
		if !isFiled {
			return e, fmt.Errorf("record the filing first")
		}
		fd, _ := ParseDate(filed.EventDate)
		if d.Before(fd) {
			return e, fmt.Errorf("%s is before the claim was filed on %s", e.EventDate, filed.EventDate)
		}
		e.Snapshot = nil
	}
	sup := r.supersededBy()
	if e.Supersedes != "" {
		old, ok := r.find(e.Supersedes)
		if !ok || old.ClaimID != e.ClaimID {
			return e, fmt.Errorf("there is no entry %s on this claim to replace", e.Supersedes)
		}
		if by := sup[old.ID]; by != "" {
			return e, fmt.Errorf("entry %s was already replaced by %s: correct that one instead", old.ID, by)
		}
		if old.Kind == Filed {
			return e, fmt.Errorf("the filing entry cannot be changed: record a withdrawal, then file a fresh claim")
		}
		if old.Kind == Void {
			return e, fmt.Errorf("a cancellation cannot itself be replaced")
		}
		if e.Kind != Void && e.Kind != old.Kind {
			return e, fmt.Errorf("a correction of a %s must be a %s", old.Kind.Label(), old.Kind.Label())
		}
		if e.Note == "" {
			return e, fmt.Errorf("say why the entry is being corrected or cancelled")
		}
	} else if e.Kind == Void {
		return e, fmt.Errorf("a cancellation must name the entry it cancels")
	}
	if e.Kind != Filed && e.Kind != Void {
		for _, x := range r.effective(e.ClaimID) {
			if x.Kind == Withdrawn && x.ID != e.Supersedes {
				return e, fmt.Errorf("the claim was withdrawn on %s: nothing more can be recorded on it", x.EventDate)
			}
		}
	}
	switch e.Kind {
	case Provisional, Paid:
		if e.Amount.Total() <= 0 {
			return e, fmt.Errorf("the amount is needed")
		}
	case Final:
		if e.Amount.Total()+e.Rejected.Total() <= 0 {
			return e, fmt.Errorf("the final order needs the amount sanctioned, rejected, or both")
		}
	}
	r.Next++
	e.ID = fmt.Sprintf("E%d", r.Next)
	e.RecordedAt = time.Now().Format(time.RFC3339) // local time with its offset
	r.Events = append(r.Events, e)
	return e, nil
}

// EventView is an entry with whether it still counts.
type EventView struct {
	Event
	Label        string `json:"label"`
	SupersededBy string `json:"supersededBy"`
	Correction   bool   `json:"correction"`
}

// View is where a filed claim stands, worked out by replaying its entries.
type View struct {
	ClaimID     string      `json:"claimId"`
	FiledOn     string      `json:"filedOn"`
	ARN         string      `json:"arn"`
	Claimed     Heads       `json:"claimed"`
	Provisional Heads       `json:"provisional"`
	Sanctioned  Heads       `json:"sanctioned"`
	Rejected    Heads       `json:"rejected"`
	Paid        Heads       `json:"paid"`
	Undecided   Paise       `json:"undecided"` // claimed, not yet sanctioned or rejected by a final order
	Unpaid      Paise       `json:"unpaid"`    // sanctioned (finally or provisionally), not yet received
	HasFinal    bool        `json:"hasFinal"`
	Status      string      `json:"status"`
	AckDue      string      `json:"ackDue"`
	OrderDue    string      `json:"orderDue"`
	Issues      []string    `json:"issues"`
	Events      []EventView `json:"events"`
}

// ViewOf replays a claim's entries. The result does not depend on the order
// entries were typed in: what counts is which entries are superseded.
func (r *Record) ViewOf(claimID string, s Settings, today time.Time) (View, bool) {
	filed, ok := r.FiledEvent(claimID)
	if !ok {
		return View{}, false
	}
	v := View{ClaimID: claimID, FiledOn: filed.EventDate, ARN: filed.Ref, Claimed: filed.Amount, Issues: []string{}, Events: []EventView{}}
	sup := r.supersededBy()
	for _, e := range r.Events {
		if e.ClaimID == claimID {
			v.Events = append(v.Events, EventView{Event: e, Label: e.Kind.Label(), SupersededBy: sup[e.ID], Correction: e.Supersedes != "" && e.Kind != Void})
		}
	}
	sort.SliceStable(v.Events, func(i, j int) bool { return v.Events[i].EventDate < v.Events[j].EventDate })

	var acked, deficient, withdrawn bool
	finals := 0
	for _, e := range r.effective(claimID) {
		switch e.Kind {
		case Acknowledged:
			acked = true
		case Deficiency:
			deficient = true
		case Provisional:
			v.Provisional = v.Provisional.Plus(e.Amount)
		case Final:
			finals++
			v.Sanctioned = v.Sanctioned.Plus(e.Amount)
			v.Rejected = v.Rejected.Plus(e.Rejected)
		case Paid:
			v.Paid = v.Paid.Plus(e.Amount)
		case Withdrawn:
			withdrawn = true
		}
	}
	v.HasFinal = finals > 0
	if finals > 1 {
		v.Issues = append(v.Issues, fmt.Sprintf("%d final orders are recorded and both count: if one was typed in error, cancel it", finals))
	}
	decided := v.Sanctioned.Total() + v.Rejected.Total()
	v.Undecided = v.Claimed.Total() - decided
	if decided > v.Claimed.Total() {
		v.Issues = append(v.Issues, fmt.Sprintf("sanctioned plus rejected (₹%s) is more than claimed (₹%s): check the order figures", decided, v.Claimed.Total()))
		v.Undecided = 0
	}
	if !v.HasFinal {
		v.Undecided = v.Claimed.Total()
	}
	// A final order sanctions the whole refund (sanctioned + rejected = claimed),
	// provisional amount included, so once there is one it alone is what is owed.
	owed := v.Provisional.Total()
	if v.HasFinal {
		owed = v.Sanctioned.Total()
	}
	v.Unpaid = owed - v.Paid.Total()
	var excess Paise
	if v.Unpaid < 0 {
		excess, v.Unpaid = -v.Unpaid, 0
		v.Issues = append(v.Issues, fmt.Sprintf("received (₹%s) is ₹%s more than sanctioned (₹%s): check the payment figures and the order", v.Paid.Total(), excess, owed))
	}
	if v.Provisional.Total() > v.Claimed.Total() {
		v.Issues = append(v.Issues, "the provisional amount is more than the amount claimed")
	}

	fd, _ := ParseDate(filed.EventDate)
	ackDue := fd.AddDate(0, 0, AckDays(fd))
	v.AckDue = Day(ackDue)
	v.OrderDue = Day(fd.AddDate(0, 0, s.FinalOrderDays))
	switch {
	case withdrawn:
		v.Status = "Withdrawn"
	case v.HasFinal && excess > 0:
		v.Status = fmt.Sprintf("Final order: ₹%s more received than it sanctions", excess)
	case v.HasFinal && v.Unpaid == 0 && v.Sanctioned.Total() == 0:
		v.Status = "Rejected in full"
	case v.HasFinal && v.Unpaid == 0:
		v.Status = "Final order: sanctioned amount received"
	case v.HasFinal:
		v.Status = fmt.Sprintf("Final order: ₹%s sanctioned, not yet received", v.Unpaid)
	case v.Provisional.Total() > 0:
		v.Status = "Provisional refund ordered; final order awaited"
	case deficient && !acked:
		v.Status = "Deficiency memo: a fresh application is needed"
	case acked:
		v.Status = "Acknowledged; order awaited"
	case today.After(ackDue) && !fd.Before(NewAckLimitsFrom):
		v.Status = fmt.Sprintf("No acknowledgement or deficiency memo within %d days: deemed acknowledged (rule 90(3A))", AckDaysNew)
	case today.After(ackDue):
		v.Status = fmt.Sprintf("Acknowledgement was due by %s", v.AckDue)
	default:
		v.Status = "Filed; acknowledgement awaited"
	}
	if !withdrawn && !v.HasFinal && today.After(fd.AddDate(0, 0, s.FinalOrderDays)) {
		v.Issues = append(v.Issues, fmt.Sprintf("no final order recorded within %d days of filing (section 54(7), check current rules)", s.FinalOrderDays))
	}
	return v, true
}

// LaterFiled lists filed, not withdrawn, claims whose period starts after
// the given month: Circular 125/44/2019 para 8 bars filing for an earlier
// period after a later one, except a fresh application after a deficiency memo.
func (r *Record) LaterFiled(periodTo Month, exclude string) []string {
	var out []string
	for _, e := range r.Events {
		if e.Kind != Filed || e.ClaimID == exclude || e.Snapshot == nil {
			continue
		}
		withdrawn := false
		for _, x := range r.effective(e.ClaimID) {
			if x.Kind == Withdrawn {
				withdrawn = true
			}
		}
		if f, err := ParseMonth(e.Snapshot.Claim.PeriodFrom); err == nil && f > periodTo && !withdrawn {
			out = append(out, e.Ref)
		}
	}
	return out
}
