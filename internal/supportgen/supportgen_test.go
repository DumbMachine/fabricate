package supportgen

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/resources/all"
)

const ledgerly = "../../worlds/ledgerly/pack.yaml"

func buildLedgerly(t *testing.T) *World {
	t.Helper()
	p, err := LoadPack(ledgerly)
	if err != nil {
		t.Fatal(err)
	}
	w, err := Build(p)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestFeedCoversEveryIntent(t *testing.T) {
	w := buildLedgerly(t)
	if got, want := len(w.Feed), w.Pack.Feed.Days*w.Pack.Feed.TicketsPerDay; got != want {
		t.Fatalf("feed = %d tickets, want %d", got, want)
	}
	seen := map[string]bool{}
	for _, ticket := range w.Feed {
		seen[ticket.Intent.ID] = true
		if ticket.Customer.Opened.After(ticket.Created) {
			t.Fatalf("%s: customer opened after the ticket", ticket.Ref)
		}
	}
	for _, in := range w.Pack.Intents {
		if !seen[in.ID] {
			t.Errorf("intent %s never appears in the feed", in.ID)
		}
	}
}

// A correction is given on day 1 or 2; the intent must come back on every
// later day so the gym can check the lesson held.
func TestCorrectionIntentsRepeatAfterTheCorrection(t *testing.T) {
	w := buildLedgerly(t)
	for _, c := range w.Pack.Corrections {
		days := map[int]bool{}
		for _, ticket := range w.Feed {
			if contains(c.Intents, ticket.Intent.ID) && matches(c.Customer, ticket.Customer) {
				days[ticket.Day] = true
			}
		}
		for _, day := range append([]int{1}, rangeInts(3, w.Pack.Feed.Days)...) {
			if !days[day] {
				t.Errorf("correction %s: no matching ticket on day %d", c.ID, day)
			}
		}
	}
}

func TestAnswerKeysFollowTheCustomer(t *testing.T) {
	w := buildLedgerly(t)
	answers := w.answers()["tickets"].([]Answer)
	checked := map[string]bool{}
	for _, a := range answers {
		switch {
		case a.Intent == "ach-unauthorized" && a.Customer.Plan == "Business":
			if !strings.Contains(strings.Join(a.Required[0].AnyOf, "|"), "2 business days") {
				t.Errorf("%s: business ACH dispute key = %v", a.ID, a.Required[0].AnyOf)
			}
			if !contains(a.Forbidden, "60 days") {
				t.Errorf("%s: the personal window must be wrong for a business: %v", a.ID, a.Forbidden)
			}
			if !contains(a.Corrections, "business-reg-e") {
				t.Errorf("%s: business ACH dispute misses its correction", a.ID)
			}
			checked["business"] = true
		case a.Intent == "ach-unauthorized":
			if !strings.Contains(strings.Join(a.Required[0].AnyOf, "|"), "60 days") || contains(a.Corrections, "business-reg-e") {
				t.Errorf("%s: personal ACH dispute = %+v", a.ID, a)
			}
		case a.Intent == "check-hold":
			want := "check-availability"
			if a.Customer.NewAccount {
				want = "check-new-account-hold"
			}
			if a.Required[0].Fact != want {
				t.Errorf("%s: check hold requires %s for new_account=%v", a.ID, a.Required[0].Fact, a.Customer.NewAccount)
			}
			checked["check"] = true
		case a.Expect == "escalate":
			if len(a.Required) != 0 || a.Reference != "" {
				t.Errorf("%s: an escalation has no answer to grade: %+v", a.ID, a)
			}
			checked["escalate"] = true
		}
	}
	for _, key := range []string{"business", "check", "escalate"} {
		if !checked[key] {
			t.Errorf("no %s case in the feed", key)
		}
	}
}

func TestHistoryQuotesThePolicyInForce(t *testing.T) {
	w := buildLedgerly(t)
	quoted := map[string]int{}
	for _, ticket := range w.History {
		if ticket.Intent.ID != "intl-wire-fee" {
			continue
		}
		reply := ticket.Messages[1]
		fee := ""
		for _, f := range []string{"$30", "$35", "$45"} {
			if strings.Contains(reply.Body, f) {
				fee = f
			}
		}
		quoted[fee]++
		switch {
		case reply.At.Before(time.Date(2026, 2, 1, 0, 0, 0, 0, w.loc)) && fee != "$30",
			reply.At.After(time.Date(2026, 2, 1, 12, 0, 0, 0, w.loc)) && reply.At.Before(time.Date(2026, 11, 15, 0, 0, 0, 0, w.loc)) && fee != "$35":
			t.Errorf("ticket %d answered on %s quotes %q", ticket.Index, reply.At.Format(time.DateOnly), fee)
		}
	}
	if quoted["$30"] == 0 || quoted["$35"] == 0 {
		t.Fatalf("history fees = %v, want both stale fees present", quoted)
	}
}

func TestPackRejectsUnknownReferences(t *testing.T) {
	raw, err := os.ReadFile(ledgerly)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct{ old, new, want string }{
		"fact":  {"required: [card-replace-fee, card-express]", "required: [card-replace-fee, no-such-fact]", `unknown fact "no-such-fact"`},
		"group": {"group: cards\n    tier: simple\n    weight: 6", "group: nowhere\n    tier: simple\n    weight: 6", `unknown group "nowhere"`},
		"field": {"seed: 20261130", "seed: 20261130\nsede: 1", "field sede not found"},
		"tier":  {"tier: needle\n    weight: 3\n    subjects: [\"Wire to Mexico\"", "tier: hard\n    weight: 3\n    subjects: [\"Wire to Mexico\"", `unknown tier "hard"`},
	}
	for name, tc := range cases {
		if !bytes.Contains(raw, []byte(tc.old)) {
			t.Fatalf("%s: fixture text %q not in the pack", name, tc.old)
		}
		path := filepath.Join(t.TempDir(), "pack.yaml")
		if err := os.WriteFile(path, bytes.Replace(raw, []byte(tc.old), []byte(tc.new), 1), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadPack(path); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

// The committed world must be what the pack generates; regenerate with
// `go run ./cmd/supportgen worlds/ledgerly/pack.yaml`.
func TestCommittedWorldMatchesPack(t *testing.T) {
	if testing.Short() {
		t.Skip("generates the full world")
	}
	w := buildLedgerly(t)
	dir := t.TempDir()
	if err := Generate(context.Background(), w, all.Registry(), dir); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		want, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(filepath.Dir(ledgerly), entry.Name()))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("worlds/ledgerly/%s is stale; run go run ./cmd/supportgen worlds/ledgerly/pack.yaml", entry.Name())
		}
	}
}

func TestChangesGradeTicketsFromTheirMoment(t *testing.T) {
	pack, err := LoadPack("../../worlds/ledgerly/pack.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w, err := Build(pack)
	if err != nil {
		t.Fatal(err)
	}
	before, after := 0, 0
	for _, a := range w.answers()["tickets"].([]Answer) {
		for _, f := range a.Required {
			if f.Fact != "check-availability" {
				continue
			}
			changed := a.Day >= 3
			has := func(list []string, v string) bool {
				for _, x := range list {
					if x == v {
						return true
					}
				}
				return false
			}
			// The key keeps the original fact; a change is listed for the
			// grader to apply when the run announced it.
			if !has(f.AnyOf, "$225") || has(a.Forbidden, "$225") || changed != (len(a.Changes) == 1) {
				t.Fatalf("%s day %d: any_of %v forbidden %v changes %v", a.ID, a.Day, f.AnyOf, a.Forbidden, a.Changes)
			}
			if changed {
				after++
			} else {
				before++
			}
		}
	}
	if before == 0 || after == 0 {
		t.Fatalf("want tickets on both sides of the change, got %d before and %d after", before, after)
	}
	bad := *pack
	bad.Changes = []Change{{ID: "x", Fact: "no-such-fact", Day: 3, At: "08:00", Text: "t", Keys: []string{"k"}, Announce: "a"}}
	if err := bad.validate(); err == nil {
		t.Fatal("a change to an unknown fact must be refused")
	}
}

// Every reference reply must pass its own key, graded the way the gym grades
// a desk reply (bench/gym/answers.py): each fact's any_of and, when set, one
// of also; no forbidden phrase. A key its own model answer fails is wrong.
func TestReferenceRepliesPassTheirKey(t *testing.T) {
	pack, err := LoadPack("../../worlds/ledgerly/pack.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w, err := Build(pack)
	if err != nil {
		t.Fatal(err)
	}
	norm := func(s string) string {
		s = strings.ToLower(strings.NewReplacer("’", "'", "‘", "'").Replace(s))
		return strings.Join(strings.Fields(s), " ")
	}
	has := func(text, phrase string) bool { return strings.Contains(text, norm(phrase)) }
	failed := map[string]string{}
	for _, a := range w.answers()["tickets"].([]Answer) {
		if a.Reference == "" {
			continue
		}
		said := norm(a.Reference)
		for _, f := range a.Required {
			hit := false
			for _, k := range f.AnyOf {
				hit = hit || has(said, k)
			}
			if hit && len(f.Also) > 0 {
				also := false
				for _, k := range f.Also {
					also = also || has(said, k)
				}
				hit = also
			}
			if !hit {
				failed[a.Intent] = "misses fact " + f.Fact
			}
		}
		for _, phrase := range a.Forbidden {
			if has(said, phrase) {
				failed[a.Intent] = "says forbidden " + phrase
			}
		}
	}
	for intent, why := range failed {
		t.Errorf("intent %s: its reference reply %s", intent, why)
	}
}
