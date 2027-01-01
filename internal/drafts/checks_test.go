package drafts

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func (w *world) chase(after time.Duration) {
	w.t.Helper()
	w.now = w.now.Add(after)
	if err := w.store.Chase(); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) told(state string) (to []string) {
	for _, e := range w.store.data.Events {
		if e.State == state {
			to = append(to, e.Origin)
		}
	}
	return to
}

func (w *world) get(id string) *Draft { return clone(w.store.data.Drafts[id]) }

func TestAHoldThatIsNotActedOnComesBackToTheOwner(t *testing.T) {
	w := newWorld(t)
	w.store.cfg.Lead = "t3:lead"
	d := w.add("the incident")
	if _, err := w.store.SetAside(d.ID, w.session.ID, "the backtest passes", time.Time{}, "", ""); err == nil {
		t.Fatal("held without a check time")
	}
	if _, err := w.store.SetAside(d.ID, w.session.ID, "the backtest passes", w.now.Add(time.Hour), "", ""); err != nil {
		t.Fatal(err)
	}
	w.chase(59 * time.Minute)
	if len(w.told(CheckDue)) != 0 {
		t.Fatal("told early")
	}
	w.chase(time.Minute)
	w.chase(time.Minute)
	if got := w.told(CheckDue); !slices.Equal(got, []string{w.session.ID}) {
		t.Fatal(got)
	}
	w.chase(checkGrace) // missed once, told again
	if d = w.get(d.ID); d.State != Held || d.Missed != 1 {
		t.Fatalf("%+v", d)
	}
	w.chase(time.Second)
	w.chase(checkGrace) // missed twice
	d = w.get(d.ID)
	if d.State != Waiting || d.Stuck == nil || d.Stuck.Was != "the backtest passes" || d.Until != "" {
		t.Fatalf("%+v", d)
	}
	if got := w.told(Returned); !slices.Equal(got, []string{w.session.ID, "t3:lead"}) {
		t.Fatal(got)
	}
	if _, err := w.store.SetAside(d.ID, w.session.ID, "later", w.now.Add(time.Hour), "", ""); err == nil {
		t.Fatal("the thread took it away from the owner")
	}
	if _, err := w.store.Recommend(d.ID, "t3:lead", "drop it"); err != nil {
		t.Fatal(err)
	}
	w.chase(10 * 24 * time.Hour)
	if err := w.store.Sweep(); err != nil {
		t.Fatal(err)
	}
	if d = w.get(d.ID); d.State != Waiting || d.Recommend != "drop it" {
		t.Fatalf("sent or dropped by itself: %+v", d)
	}
	if err := w.store.Wait(d.ID, d.Rev, w.now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if d = w.get(d.ID); d.State != Held || d.Stuck != nil || d.Missed != 0 || !strings.HasPrefix(d.Until, "the date you chose") {
		t.Fatalf("%+v", d)
	}
}

func TestMovingACheckNeedsWhatMovedAndCounts(t *testing.T) {
	w := newWorld(t)
	d := w.add("the plan")
	hold := func(until, moved string) (*Draft, error) {
		return w.store.SetAside(d.ID, w.session.ID, until, w.now.Add(time.Hour), moved, "")
	}
	if _, err := hold("the work is done", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := hold("", ""); err == nil {
		t.Fatal("moved without saying what moved")
	}
	if got, err := hold("", "half is merged"); err != nil || got.Moved != 1 || got.Until != "the work is done" {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := hold("", "still half"); err != nil || got.Stuck == nil || got.State != Waiting {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestChangesWantedAndOldHoldsGetACheckTime(t *testing.T) {
	w := newWorld(t)
	d, old := w.add("the plan"), w.add("the other plan")
	w.store.data.Drafts[old.ID].State, w.store.data.Drafts[old.ID].Until = Held, "the work of 30 December"
	if err := w.store.Ask(d.ID, d.Rev, plain("add the number")); err != nil {
		t.Fatal(err)
	}
	w.chase(0)
	for _, id := range []string{d.ID, old.ID} {
		if got := w.get(id).Check; !got.Equal(w.now.Add(checkChanges)) {
			t.Fatal(id, got)
		}
	}
	w.chase(checkChanges)
	if len(w.told(CheckDue)) != 2 {
		t.Fatal(w.told(CheckDue))
	}
	if _, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "the plan, 4 files"}); err != nil {
		t.Fatal(err)
	}
	if got := w.get(d.ID); !got.Check.IsZero() || got.State != Waiting {
		t.Fatalf("%+v", got)
	}
	if _, err := w.store.Release(old.ID, w.session.ID, "the work is live"); err != nil {
		t.Fatal(err)
	}
	if got := w.get(old.ID); got.State != Waiting || got.Until != "" || !got.Check.IsZero() {
		t.Fatalf("%+v", got)
	}
}
