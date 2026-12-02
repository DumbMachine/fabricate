package timeline

import (
	"strings"
	"testing"
)

const header = "apiVersion: fabricate.dev/v1alpha1\nkind: Timeline\nevents:\n"

func event(id, day, at, service, extra string) string {
	return "  - id: " + id + "\n    day: " + day + "\n    at: \"" + at + "\"\n    service: " + service + extra +
		"\n    request: {method: POST, path: /x}\n    note: a note\n"
}

func TestParseRejectsBadTimelines(t *testing.T) {
	cases := map[string]struct{ doc, want string }{
		"day zero":      {header + event("a", "0", "09:00", "gmail", ""), "day must be an integer >= 1"},
		"negative day":  {header + event("a", "-2", "09:00", "gmail", ""), "day must be"},
		"bad time":      {header + event("a", "1", "25:00", "gmail", ""), "HH:MM"},
		"duplicate id":  {header + event("a", "1", "09:00", "gmail", "") + event("a", "2", "09:00", "gmail", ""), "duplicate id"},
		"bad id":        {header + event("A b", "1", "09:00", "gmail", ""), "id must match"},
		"unknown field": {header + event("a", "1", "09:00", "gmail", "\n    bogus: 1"), "bogus"},
		"wrong kind":    {strings.Replace(header, "Timeline", "Environment", 1) + event("a", "1", "09:00", "gmail", ""), "kind must be"},
		"empty":         {"apiVersion: fabricate.dev/v1alpha1\nkind: Timeline\nevents: []\n", "at least one event"},
		"query in path": {header + strings.Replace(event("a", "1", "09:00", "gmail", ""), "path: /x", "path: \"/x?y=1\"", 1), "request.path"},
		"bad method":    {header + strings.Replace(event("a", "1", "09:00", "gmail", ""), "POST", "TRACE", 1), "request.method"},
		"no note":       {header + strings.Replace(event("a", "1", "09:00", "gmail", ""), "note: a note", "note: ''", 1), "note is required"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tc.doc))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestValidateAgainstServices(t *testing.T) {
	services := map[string]ServiceInfo{"gmail": {}, "slack": {IdentityPrefixes: []string{"xoxp-fab-", "xoxb-fab-"}}}
	tl, err := Parse([]byte(header + event("a", "1", "09:00", "nope", "")))
	if err != nil {
		t.Fatal(err)
	}
	if err := tl.Validate(services); err == nil || !strings.Contains(err.Error(), `unknown service "nope"`) {
		t.Fatalf("unknown service: %v", err)
	}
	tl, _ = Parse([]byte(header + event("a", "1", "09:00", "gmail", "\n    as: daniel")))
	if err := tl.Validate(services); err == nil || !strings.Contains(err.Error(), "only its owner identity") {
		t.Fatalf("identity on a service without identities: %v", err)
	}
	tl, _ = Parse([]byte(header + event("a", "1", "09:00", "slack", "\n    as: daniel")))
	if err := tl.Validate(services); err != nil {
		t.Fatal(err)
	}
}

func TestResolveIdentity(t *testing.T) {
	prefixes := []string{"xoxp-fab-", "xoxb-fab-"}
	for as, want := range map[string]string{"": "OWN", "owner": "OWN", "daniel": "xoxp-fab-daniel", "xoxb-fab-crm-bot": "xoxb-fab-crm-bot"} {
		got, err := ResolveIdentity(as, prefixes, "OWN")
		if err != nil || got != want {
			t.Fatalf("%q: got %q, %v want %q", as, got, err, want)
		}
	}
	if _, err := ResolveIdentity("daniel", nil, "OWN"); err == nil {
		t.Fatal("identity without prefixes must fail")
	}
}

func TestOrderingAndBase64Body(t *testing.T) {
	doc := header + event("late", "1", "15:00", "gmail", "") + event("early", "1", "08:30", "gmail", "") + event("next", "2", "07:00", "gmail", "") +
		"  - id: mail\n    day: 1\n    at: \"08:30\"\n    service: gmail\n    request:\n      method: POST\n      path: /m\n      body:\n        raw: !base64url |\n          From: a@x.example\n          Subject: hi\n    note: n\n"
	tl, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range tl.ForDay(1) {
		ids = append(ids, e.ID)
	}
	if got := strings.Join(ids, ","); got != "early,mail,late" {
		t.Fatalf("order %s (ties keep file order)", got)
	}
	if days := tl.Days(); len(days) != 2 || days[1] != 2 {
		t.Fatalf("days %v", days)
	}
	raw := tl.Events[3].Request.Body.(map[string]any)["raw"].(string)
	if raw != "RnJvbTogYUB4LmV4YW1wbGUNClN1YmplY3Q6IGhpDQo" {
		t.Fatalf("base64url body %q", raw)
	}
}
