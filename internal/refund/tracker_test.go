package refund

import (
	"strings"
	"testing"
	"time"
)

var today = day(2027, time.March, 31)

func filedRecord(t *testing.T) (*Record, Event) {
	t.Helper()
	r := &Record{}
	snap := &Snapshot{Claim: Claim{ID: "c1", PeriodFrom: "2026-11", PeriodTo: "2026-12"}, Applies: "2026", Claimable: 54_250_00, Debit: Heads{30_000_00, 12_250_00, 12_000_00}}
	f, err := r.Append(Event{ClaimID: "c1", Kind: Filed, EventDate: "2027-01-25", Ref: "AA270127000001X", Amount: snap.Debit, Snapshot: snap}, today)
	if err != nil {
		t.Fatal(err)
	}
	return r, f
}

// Hazard: the claim record rewritten, or a total that depends on the order entries were typed.
func TestTrackerAppendOnlyAndOrder(t *testing.T) {
	r, _ := filedRecord(t)
	must := func(e Event) Event {
		t.Helper()
		out, err := r.Append(e, today)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	must(Event{ClaimID: "c1", Kind: Acknowledged, EventDate: "2027-01-30"})
	prov := must(Event{ClaimID: "c1", Kind: Provisional, EventDate: "2027-02-03", Amount: Heads{IGST: 27_000_00, CGST: 11_025_00, SGST: 10_800_00}})
	must(Event{ClaimID: "c1", Kind: Paid, EventDate: "2027-02-10", Amount: Heads{IGST: 27_000_00, CGST: 11_025_00, SGST: 10_800_00}})
	fin := must(Event{ClaimID: "c1", Kind: Final, EventDate: "2027-03-15", Amount: Heads{IGST: 30_000_00, CGST: 12_250_00, SGST: 10_000_00}, Rejected: Heads{SGST: 2_000_00}})
	// The final order was typed wrong; correct it late, after a payment entry.
	must(Event{ClaimID: "c1", Kind: Paid, EventDate: "2027-03-20", Amount: Heads{IGST: 3_000_00, CGST: 1_225_00}})
	must(Event{ClaimID: "c1", Kind: Final, EventDate: "2027-03-15", Supersedes: fin.ID, Note: "SGST rejected was 1,500 not 2,000",
		Amount: Heads{IGST: 30_000_00, CGST: 12_250_00, SGST: 10_500_00}, Rejected: Heads{SGST: 1_500_00}})

	v, _ := r.ViewOf("c1", confirmed, today)
	if v.Sanctioned.Total() != 52_750_00 || v.Rejected.Total() != 1_500_00 || v.Undecided != 0 {
		t.Fatalf("sanctioned %s rejected %s undecided %s", v.Sanctioned.Total(), v.Rejected.Total(), v.Undecided)
	}
	// Paid 48,825 + 4,225 = 53,050? No: 27,000+11,025+10,800 = 48,825; + 4,225 = 53,050 > 52,750 sanctioned.
	if v.Paid.Total() != 53_050_00 || v.Unpaid != 0 || len(v.Issues) == 0 {
		t.Fatalf("paid %s unpaid %s issues %v", v.Paid.Total(), v.Unpaid, v.Issues)
	}
	// Same entries, typed in reverse order: same totals.
	rev := &Record{}
	for i := len(r.Events) - 1; i >= 0; i-- {
		rev.Events = append(rev.Events, r.Events[i])
	}
	v2, _ := rev.ViewOf("c1", confirmed, today)
	if v2.Sanctioned != v.Sanctioned || v2.Rejected != v.Rejected || v2.Paid != v.Paid || v2.Provisional != v.Provisional {
		t.Fatal("totals depend on entry order")
	}
	// The superseded entry is still there, marked.
	var marked bool
	for _, e := range v.Events {
		if e.ID == fin.ID && e.SupersededBy != "" {
			marked = true
		}
	}
	if !marked || len(r.Events) != 7 {
		t.Fatal("a correction must leave the original visible and superseded")
	}
	// Correcting an already-corrected entry, the filing, or across kinds is refused.
	for _, bad := range []Event{
		{ClaimID: "c1", Kind: Final, EventDate: "2027-03-15", Supersedes: fin.ID, Note: "again", Amount: Heads{IGST: 1}},
		{ClaimID: "c1", Kind: Void, EventDate: "2027-03-15", Supersedes: "E1", Note: "oops"},
		{ClaimID: "c1", Kind: Paid, EventDate: "2027-03-15", Supersedes: prov.ID, Note: "x", Amount: Heads{IGST: 1}},
		{ClaimID: "c1", Kind: Final, EventDate: "2027-03-15", Supersedes: prov.ID, Amount: Heads{IGST: 1}},
	} {
		if _, err := r.Append(bad, today); err == nil {
			t.Errorf("should refuse %+v", bad)
		}
	}
	// Void a provisional: totals drop it, entry stays.
	must(Event{ClaimID: "c1", Kind: Void, EventDate: "2027-03-25", Supersedes: prov.ID, Note: "typed on the wrong claim"})
	if v, _ = r.ViewOf("c1", confirmed, today); v.Provisional.Total() != 0 {
		t.Fatal("a voided entry must not count")
	}
}

func TestTrackerRefusals(t *testing.T) {
	r, _ := filedRecord(t)
	cases := map[string]Event{
		"future":        {ClaimID: "c1", Kind: Acknowledged, EventDate: "2027-04-01"},
		"before filing": {ClaimID: "c1", Kind: Acknowledged, EventDate: "2027-01-20"},
		"not filed":     {ClaimID: "c2", Kind: Acknowledged, EventDate: "2027-02-01"},
		"no amount":     {ClaimID: "c1", Kind: Paid, EventDate: "2027-02-01"},
		"refile":        {ClaimID: "c1", Kind: Filed, EventDate: "2027-02-01", Ref: "X", Amount: Heads{IGST: 1}, Snapshot: &Snapshot{Debit: Heads{IGST: 5}}},
		"bad kind":      {ClaimID: "c1", Kind: "sanctioned", EventDate: "2027-02-01"},
	}
	for name, e := range cases {
		if _, err := r.Append(e, today); err == nil {
			t.Errorf("%s: should be refused", name)
		}
	}
	// Claiming more than worked out.
	r2 := &Record{}
	if _, err := r2.Append(Event{ClaimID: "c9", Kind: Filed, EventDate: "2027-01-25", Ref: "A", Amount: Heads{IGST: 101}, Snapshot: &Snapshot{Debit: Heads{IGST: 100}}}, today); err == nil {
		t.Error("claimed above the claimable split must be refused")
	}
	// After withdrawal nothing more, except cancelling the withdrawal.
	w, err := r.Append(Event{ClaimID: "c1", Kind: Withdrawn, EventDate: "2027-02-01"}, today)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Append(Event{ClaimID: "c1", Kind: Acknowledged, EventDate: "2027-02-02"}, today); err == nil {
		t.Error("an entry after withdrawal must be refused")
	}
	if _, err := r.Append(Event{ClaimID: "c1", Kind: Void, EventDate: "2027-02-02", Supersedes: w.ID, Note: "typed in error"}, today); err != nil {
		t.Errorf("cancelling the withdrawal: %v", err)
	}
}

func TestTrackerStatus(t *testing.T) {
	r, _ := filedRecord(t)
	v, _ := r.ViewOf("c1", confirmed, day(2027, time.January, 30))
	if v.Status != "Filed; acknowledgement awaited" || v.AckDue != "2027-02-04" || v.OrderDue != "2027-03-26" {
		t.Fatalf("%+v", v)
	}
	v, _ = r.ViewOf("c1", confirmed, day(2027, time.February, 10))
	if !strings.Contains(v.Status, "deemed acknowledged") {
		t.Fatalf("after 10 days with nothing: %s", v.Status)
	}
	v, _ = r.ViewOf("c1", confirmed, today)
	if len(v.Issues) == 0 || !strings.Contains(v.Issues[0], "no final order") {
		t.Fatalf("60 days without an order must be flagged: %v", v.Issues)
	}
	if v.Undecided != 54_250_00 {
		t.Fatal("without a final order everything claimed is undecided")
	}
	// Chronological filing: a later period already filed.
	if got := r.LaterFiled(Month(2026*12+9), ""); len(got) != 1 {
		t.Fatalf("filing October after November-December: %v", got)
	}
}

// Review (MSME-672): a 90% provisional refund received, then a final order
// sanctioning less. The final order sanctions the whole refund, so the excess
// received must show; it used to read "sanctioned amount received".
func TestTrackerProvisionalAboveFinal(t *testing.T) {
	r, _ := filedRecord(t)
	for _, e := range []Event{
		{ClaimID: "c1", Kind: Provisional, EventDate: "2027-02-03", Amount: Heads{IGST: 48_825_00}},
		{ClaimID: "c1", Kind: Paid, EventDate: "2027-02-10", Amount: Heads{IGST: 48_825_00}},
		{ClaimID: "c1", Kind: Final, EventDate: "2027-03-15", Amount: Heads{IGST: 40_000_00}, Rejected: Heads{IGST: 14_250_00}},
	} {
		if _, err := r.Append(e, today); err != nil {
			t.Fatal(err)
		}
	}
	v, _ := r.ViewOf("c1", confirmed, today)
	if v.Unpaid != 0 || !strings.Contains(v.Status, "8,825.00 more received") {
		t.Fatalf("unpaid %s status %q", v.Unpaid, v.Status)
	}
	if len(v.Issues) == 0 || !strings.Contains(strings.Join(v.Issues, " "), "8,825.00 more than") {
		t.Fatalf("the excess must be named: %v", v.Issues)
	}
	// Without a final order, the provisional amount is what is owed.
	r2, _ := filedRecord(t)
	r2.Append(Event{ClaimID: "c1", Kind: Provisional, EventDate: "2027-02-03", Amount: Heads{IGST: 48_825_00}}, today)
	r2.Append(Event{ClaimID: "c1", Kind: Paid, EventDate: "2027-02-10", Amount: Heads{IGST: 40_000_00}}, today)
	if v2, _ := r2.ViewOf("c1", confirmed, today); v2.Unpaid != 8_825_00 {
		t.Fatalf("provisional not yet fully received: unpaid %s", v2.Unpaid)
	}
}
