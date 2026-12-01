package googlecalendar

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dumbmachine/fabricate/scenario"
)

func TestNextDimSalesScenarioValidatesAndRoundTrips(t *testing.T) {
	doc := loadScenario(t, "nextdim-sales.v1.json")
	codec := scenarioCodec{}
	if err := codec.Validate(context.Background(), doc); err != nil {
		t.Fatal(err)
	}
	dumped, err := codec.Dump(context.Background(), openTestDB(t, doc), doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	before, _ := scenario.CanonicalJSON(doc)
	after, _ := scenario.CanonicalJSON(dumped)
	if string(before) != string(after) {
		t.Fatal("load/dump changed the baseline")
	}
	var state fixtureState
	if err := json.Unmarshal(dumped.State, &state); err != nil {
		t.Fatal(err)
	}
	if state.User.Email != "maya@nextdim.io" || len(state.Events) < 50 {
		t.Fatalf("user %s with %d events", state.User.Email, len(state.Events))
	}
	noShows, upcoming := 0, 0
	for _, e := range state.Events {
		if strings.Contains(e.Description, "Outcome: no-show") {
			noShows++
		}
		if e.Start.DateTime != "" && e.Start.DateTime > "2026-11-26T15:00:00Z" && strings.HasPrefix(e.Summary, "Walkthrough") {
			upcoming++
		}
	}
	if noShows != 2 || upcoming == 0 {
		t.Fatalf("no-shows = %d upcoming walkthroughs = %d", noShows, upcoming)
	}
}
