package timeline_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dumbmachine/fabricate/environment"
	"github.com/dumbmachine/fabricate/resources/all"
	"github.com/dumbmachine/fabricate/timeline"
)

const world = `apiVersion: fabricate.dev/v1alpha1
kind: Environment
metadata:
  name: timeline-test
services:
  gmail:
    resource: gmail
    scenario: gmail.nextdim-sales.v1
  slack:
    resource: slack
    scenario: slack.nextdim-workspace.v1
`

const events = `apiVersion: fabricate.dev/v1alpha1
kind: Timeline
events:
  - id: z-late-post
    day: 1
    at: "15:00"
    service: slack
    as: daniel
    request:
      method: POST
      path: /api/chat.postMessage
      body: {channel: C0SALES0001, text: "Timeline probe: status on Harbor?"}
    note: The CEO asks for a status.
  - id: a-early-mail
    day: 1
    at: "08:10"
    service: gmail
    request:
      method: POST
      path: /gmail/v1/users/me/messages
      body:
        raw: !base64url |
          From: Test Sender <test@prospect.example>
          To: maya@nextdim.io
          Subject: Demo request
          Date: Mon, 30 Nov 2026 08:10:00 +0000

          Hello.
    note: An inbound request arrives.
  - id: day2-post
    day: 2
    at: "09:00"
    service: slack
    as: daniel
    request:
      method: POST
      path: /api/chat.postMessage
      body: {channel: C0SALES0001, text: "Day two"}
    note: Day two.
`

func start(t *testing.T) (environment.RunRecord, *timeline.Applier, *timeline.Timeline) {
	t.Helper()
	t.Setenv("FAB_LOG_DIR", t.TempDir())
	spec, err := environment.Parse([]byte(world))
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := environment.Start(context.Background(), spec, all.Registry(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close(context.Background()) })
	run, err := environment.FindRun("timeline-test", "")
	if err != nil {
		t.Fatalf("a running environment must be discoverable: %v", err)
	}
	tl, err := timeline.Parse([]byte(events))
	if err != nil {
		t.Fatal(err)
	}
	prefixes := map[string][]string{"gmail": nil, "slack": {"xoxp-fab-", "xoxb-fab-"}}
	if err := tl.Validate(map[string]timeline.ServiceInfo{"gmail": {}, "slack": {IdentityPrefixes: prefixes["slack"]}}); err != nil {
		t.Fatal(err)
	}
	return run, &timeline.Applier{Run: run, Prefixes: prefixes}, tl
}

func get(t *testing.T, run environment.RunRecord, service, path, token string) map[string]any {
	t.Helper()
	if token == "" {
		token = run.Services[service].Token
	}
	req, _ := http.NewRequest("GET", run.Services[service].URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v: %s", path, err, raw)
	}
	return out
}

func TestApplyDayInOrderAsIdentityAndIdempotent(t *testing.T) {
	run, applier, tl := start(t)
	results, err := applier.Apply(context.Background(), tl, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].ID != "a-early-mail" || results[1].ID != "z-late-post" {
		t.Fatalf("events must apply in at-order, not file order: %+v", results)
	}
	for _, r := range results {
		if r.Status != timeline.StatusApplied {
			t.Fatalf("%s: %+v", r.ID, r)
		}
	}
	if results[0].Created["id"] == nil || results[0].Created["threadId"] == nil {
		t.Fatalf("gmail created ids missing: %+v", results[0].Created)
	}
	if results[1].Created["ts"] == nil || results[1].Created["channel"] != "C0SALES0001" {
		t.Fatalf("slack created ids missing: %+v", results[1].Created)
	}
	// The Slack post was made as Daniel, not as the service owner (Maya).
	history := get(t, run, "slack", "/api/conversations.history?channel=C0SALES0001&limit=1", "")
	messages := history["messages"].([]any)
	if user := messages[0].(map[string]any)["user"]; user != "U0DANIEL01" {
		t.Fatalf("posted as %v, want U0DANIEL01", user)
	}
	msgID := results[0].Created["id"].(string)
	got := get(t, run, "gmail", "/gmail/v1/users/me/messages/"+msgID, "")
	if got["id"] != msgID {
		t.Fatalf("inserted message not readable: %v", got)
	}

	again, err := applier.Apply(context.Background(), tl, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range again {
		if r.Status != timeline.StatusSkipped || r.Created["id"] != results[i].Created["id"] && r.Created["ts"] != results[i].Created["ts"] {
			t.Fatalf("second apply must skip with original ids: %+v", r)
		}
	}
	history = get(t, run, "slack", "/api/conversations.history?channel=C0SALES0001&limit=100", "")
	count := 0
	for _, m := range history["messages"].([]any) {
		if strings.HasPrefix(m.(map[string]any)["text"].(string), "Timeline probe: status on Harbor?") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("event duplicated: %d copies", count)
	}
	if _, err := os.Stat(filepath.Join(run.Dir, timeline.AppliedFile)); err != nil {
		t.Fatalf("applied state not recorded in the run directory: %v", err)
	}
}

func TestApplyNoEventsOnDayFailsExplicitly(t *testing.T) {
	_, applier, tl := start(t)
	if _, err := applier.Apply(context.Background(), tl, 4); err == nil || !strings.Contains(err.Error(), "no events on day 4") {
		t.Fatalf("got %v", err)
	}
}

func TestApplyUnknownIdentityFailsAndStopsTheDay(t *testing.T) {
	_, applier, _ := start(t)
	doc := strings.Replace(events, "as: daniel\n    request:\n      method: POST\n      path: /api/chat.postMessage\n      body: {channel: C0SALES0001, text: \"Day two\"}", "as: nobody\n    request:\n      method: POST\n      path: /api/chat.postMessage\n      body: {channel: C0SALES0001, text: \"Day two\"}", 1)
	doc += "  - id: day2-after\n    day: 2\n    at: \"10:00\"\n    service: slack\n    request: {method: POST, path: /api/chat.postMessage, body: {channel: C0SALES0001, text: after}}\n    note: later\n"
	tl, err := timeline.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	results, err := applier.Apply(context.Background(), tl, 2)
	if err == nil || !strings.Contains(err.Error(), "day2-post") {
		t.Fatalf("unknown identity must fail the event: %v", err)
	}
	if results[0].Status != timeline.StatusFailed || !strings.Contains(results[0].Error, "invalid_auth") || results[1].Status != timeline.StatusNotRun {
		t.Fatalf("results: %+v", results)
	}
}

func TestFindRunIgnoresClosedRuns(t *testing.T) {
	t.Setenv("FAB_LOG_DIR", t.TempDir())
	spec, _ := environment.Parse([]byte(world))
	runtime, err := environment.Start(context.Background(), spec, all.Registry(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := environment.FindRun("timeline-test", ""); err == nil || !strings.Contains(err.Error(), "no running environment") {
		t.Fatalf("got %v", err)
	}
}
