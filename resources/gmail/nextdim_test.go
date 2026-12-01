package gmail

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
	if state.EmailAddress != "maya@nextdim.io" || len(state.Messages) < 60 || len(state.Messages) > 100 {
		t.Fatalf("mailbox %s has %d messages", state.EmailAddress, len(state.Messages))
	}
	// planted: bounce, unanswered security question, inbound demo request.
	var bounce, security, inbound bool
	lastInThread := map[string]string{}
	for _, m := range state.Messages {
		lastInThread[m.ThreadID] = m.From
		bounce = bounce || (strings.Contains(m.From, "mailer-daemon") && strings.Contains(m.Body, "leah.okafor@cedarvalleydigestive.example"))
		security = security || (m.ThreadID == "thr-summit-gi-proposal" && strings.Contains(m.Body, "SOC 2 Type II"))
		inbound = inbound || (m.ThreadID == "thr-ridgeline-demo-request" && strings.Contains(m.Subject, "demo request"))
	}
	if !bounce || !security || !inbound {
		t.Fatalf("planted messages missing: bounce=%v security=%v inbound=%v", bounce, security, inbound)
	}
	if !strings.Contains(lastInThread["thr-summit-gi-proposal"], "summitgi.example") {
		t.Fatalf("security question should be the last message in its thread, got %s", lastInThread["thr-summit-gi-proposal"])
	}
	if strings.Contains(string(doc.State), "ridgelinedigestive") == false {
		t.Fatal("expected inbound prospect domain")
	}
}
