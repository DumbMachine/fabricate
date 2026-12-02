package slack

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dumbmachine/fabricate/scenario"
)

func TestNextDimWorkspaceScenarioValidatesAndRoundTrips(t *testing.T) {
	doc := loadScenario(t, "nextdim-workspace.v1.json")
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
	names := map[string]bool{}
	for _, c := range state.Channels {
		names[c.Name] = true
	}
	for _, want := range []string{"general", "sales", "deals", "customer-pilots"} {
		if !names[want] {
			t.Fatalf("channel #%s missing: %v", want, names)
		}
	}
	found := false
	for _, m := range state.Messages {
		found = found || strings.Contains(m.Text, "Where are we with Harbor GI?")
	}
	if !found {
		t.Fatal("CEO Harbor GI question missing")
	}
}
