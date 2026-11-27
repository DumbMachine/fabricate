package slack

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
)

const (
	daniel = "U0DANIEL01"
	maya   = "U0MAYA0001"
	priya  = "U0PRIYA001"
	bot    = "U0CRMBOT01"

	danielToken = "xoxp-fab-daniel"
	priyaToken  = "xoxp-fab-priya"
)

type slackReply struct {
	Ok           bool   `json:"ok"`
	Error        string `json:"error"`
	NoOp         bool   `json:"no_op"`
	AlreadyOpen  bool   `json:"already_open"`
	Channel      any    `json:"channel"`
	Ts           string `json:"ts"`
	User         string `json:"user_id"`
	Members      []struct{ ID string }
	Messages     []struct{ User, Text string }
	Channels     []map[string]any
	UserAny      any                   `json:"user"`
	MessageField struct{ User string } `json:"message"`
}

func call(t *testing.T, handler http.Handler, method, path, body, token string) slackReply {
	t.Helper()
	contentType := ""
	if method == "POST" && body != "" && !strings.HasPrefix(body, "{") {
		contentType = "application/x-www-form-urlencoded"
	}
	response := request(t, handler, method, path, body, token, contentType)
	if response.Code != http.StatusOK {
		t.Fatalf("%s %s = %d %s", method, path, response.Code, response.Body)
	}
	var reply slackReply
	if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil {
		t.Fatalf("decode %s: %v", response.Body, err)
	}
	return reply
}

// userField is the id inside users.info and lookupByEmail replies.
func userField(reply slackReply) any {
	if user, ok := reply.UserAny.(map[string]any); ok {
		return user["id"]
	}
	return nil
}

func channelID(t *testing.T, reply slackReply) string {
	t.Helper()
	switch channel := reply.Channel.(type) {
	case map[string]any:
		id, _ := channel["id"].(string)
		return id
	case string:
		return channel
	}
	t.Fatalf("no channel in %+v", reply)
	return ""
}

func nextDimHandler(t *testing.T) http.Handler {
	t.Helper()
	return newTestHandler(t, openTestDB(t, loadScenario(t, "nextdim-workspace.v1.json")))
}

func TestLookupByEmail(t *testing.T) {
	handler := nextDimHandler(t)
	got := call(t, handler, "GET", "/api/users.lookupByEmail?email=Daniel@NextDim.io", "", testToken)
	if !got.Ok || userField(got) != daniel {
		t.Fatalf("lookup = %+v", got)
	}
	form := url.Values{"email": {"maya@nextdim.io"}}.Encode()
	got = call(t, handler, "POST", "/api/users.lookupByEmail", form, testToken)
	if !got.Ok || userField(got) != maya {
		t.Fatalf("form lookup = %+v", got)
	}
	got = call(t, handler, "GET", "/api/users.lookupByEmail?email=nobody@nextdim.io", "", testToken)
	if got.Ok || got.Error != "users_not_found" {
		t.Fatalf("missing user = %+v", got)
	}
}

func TestConversationsOpenAndDirectMessages(t *testing.T) {
	handler := nextDimHandler(t)
	// The service token acts as Maya (the scenario's currentUserId).
	opened := call(t, handler, "POST", "/api/conversations.open", "users="+daniel, testToken)
	dm := channelID(t, opened)
	if !opened.Ok || !strings.HasPrefix(dm, "D") || opened.AlreadyOpen || opened.NoOp {
		t.Fatalf("open = %+v", opened)
	}
	again := call(t, handler, "POST", "/api/conversations.open", `{"users":"`+daniel+`","return_im":true}`, testToken)
	if !again.Ok || !again.AlreadyOpen || !again.NoOp || channelID(t, again) != dm {
		t.Fatalf("second open = %+v", again)
	}
	full := again.Channel.(map[string]any)
	if full["is_im"] != true || full["user"] != daniel || full["name"] != nil {
		t.Fatalf("im object = %v", full)
	}
	// The other side opening the same pair gets the same conversation.
	fromDaniel := call(t, handler, "POST", "/api/conversations.open", "users="+maya, danielToken)
	if channelID(t, fromDaniel) != dm || !fromDaniel.AlreadyOpen {
		t.Fatalf("daniel open = %+v", fromDaniel)
	}

	for _, c := range []struct{ body, want string }{
		{"", "users_list_not_supplied"},
		{"users=U0NOBODY01", "user_not_found"},
		{"return_im=true", "users_list_not_supplied"},
		{"users=" + daniel + "," + priya, "method_not_supported_for_channel_type"},
		{"channel=D0MISSING01", "channel_not_found"},
	} {
		got := call(t, handler, "POST", "/api/conversations.open", c.body, testToken)
		if got.Ok || got.Error != c.want {
			t.Fatalf("open %q = %+v, want %s", c.body, got, c.want)
		}
	}
}

func TestPostToUserIDLandsInDirectMessage(t *testing.T) {
	handler := nextDimHandler(t)
	// The CRM bot DMs Daniel by user id, as a bot token does in Slack.
	posted := call(t, handler, "POST", "/api/chat.postMessage", `{"channel":"`+daniel+`","text":"Harbor GI is stale"}`, "xoxb-fab-crm-bot")
	dm := channelID(t, posted)
	if !posted.Ok || !strings.HasPrefix(dm, "D") || posted.MessageField.User != bot {
		t.Fatalf("post = %+v", posted)
	}
	// The recipient sees it in conversations.list types=im and in history.
	listed := call(t, handler, "GET", "/api/conversations.list?types=im", "", danielToken)
	if len(listed.Channels) != 1 || listed.Channels[0]["id"] != dm || listed.Channels[0]["user"] != bot || listed.Channels[0]["is_im"] != true {
		t.Fatalf("daniel im list = %+v", listed)
	}
	history := call(t, handler, "GET", "/api/conversations.history?channel="+dm, "", danielToken)
	if len(history.Messages) != 1 || history.Messages[0].User != bot || history.Messages[0].Text != "Harbor GI is stale" {
		t.Fatalf("history = %+v", history)
	}
	// Daniel replies in the same DM: posting to the bot's user id reuses it.
	reply := call(t, handler, "POST", "/api/chat.postMessage", `{"channel":"`+bot+`","text":"On it"}`, danielToken)
	if channelID(t, reply) != dm || reply.MessageField.User != daniel {
		t.Fatalf("reply = %+v", reply)
	}
	thread := call(t, handler, "GET", "/api/conversations.replies?channel="+dm+"&ts="+posted.Ts, "", testToken)
	_ = thread // maya is not in the DM: see below
	if thread.Ok || thread.Error != "channel_not_found" {
		t.Fatalf("outsider replies = %+v", thread)
	}
	// Default list types stay public channels only; Maya sees no IM.
	if public := call(t, handler, "GET", "/api/conversations.list", "", testToken); len(public.Channels) != 4 {
		t.Fatalf("default list = %d channels", len(public.Channels))
	}
	if mine := call(t, handler, "GET", "/api/conversations.list?types=im", "", testToken); len(mine.Channels) != 0 {
		t.Fatalf("maya im list = %+v", mine)
	}
	// Outsiders cannot read, post into, or inspect someone else's DM.
	for _, path := range []string{"/api/conversations.history?channel=" + dm, "/api/conversations.info?channel=" + dm, "/api/conversations.members?channel=" + dm} {
		if got := call(t, handler, "GET", path, "", priyaToken); got.Ok || got.Error != "channel_not_found" {
			t.Fatalf("priya %s = %+v", path, got)
		}
	}
	if got := call(t, handler, "POST", "/api/chat.postMessage", `{"channel":"`+dm+`","text":"hi"}`, priyaToken); got.Ok || got.Error != "channel_not_found" {
		t.Fatalf("outsider post = %+v", got)
	}
	// Unknown targets fail like Slack.
	if got := call(t, handler, "POST", "/api/chat.postMessage", `{"channel":"U0NOBODY01","text":"x"}`, testToken); got.Ok || got.Error != "channel_not_found" {
		t.Fatalf("unknown user post = %+v", got)
	}
}

func TestTokensIdentifyThePoster(t *testing.T) {
	handler := nextDimHandler(t)
	for token, want := range map[string]string{testToken: maya, danielToken: daniel, priyaToken: priya} {
		got := call(t, handler, "GET", "/api/auth.test", "", token)
		if !got.Ok || got.User != want {
			t.Fatalf("auth.test as %s = %+v", token, got)
		}
	}
	posted := call(t, handler, "POST", "/api/chat.postMessage", `{"channel":"C0SALES0001","text":"Where are we with Cedar Valley?"}`, danielToken)
	if !posted.Ok || posted.MessageField.User != daniel {
		t.Fatalf("daniel post = %+v", posted)
	}
	history := call(t, handler, "GET", "/api/conversations.history?channel=C0SALES0001&oldest="+posted.Ts+"&inclusive=true", "", testToken)
	if len(history.Messages) == 0 || history.Messages[len(history.Messages)-1].User != daniel {
		t.Fatalf("posted message = %+v", history)
	}
	// Only the author may edit it.
	body := `{"channel":"C0SALES0001","ts":"` + posted.Ts + `","text":"edited"}`
	if got := call(t, handler, "POST", "/api/chat.update", body, testToken); got.Ok || got.Error != "cant_update_message" {
		t.Fatalf("maya edit = %+v", got)
	}
	if got := call(t, handler, "POST", "/api/chat.update", body, danielToken); !got.Ok {
		t.Fatalf("daniel edit = %+v", got)
	}
	// Unknown tokens are rejected; a missing one is not_authed.
	response := request(t, handler, "GET", "/api/auth.test", "", "xoxp-fab-nobody", "")
	if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "invalid_auth") {
		t.Fatalf("unknown token = %d %s", response.Code, response.Body)
	}
	if response := request(t, handler, "GET", "/api/auth.test", "", "", ""); !strings.Contains(response.Body.String(), "not_authed") {
		t.Fatalf("no token = %d %s", response.Code, response.Body)
	}
}

func TestDirectMessagesAreIsolatedPerInstanceAndRoundTrip(t *testing.T) {
	doc := loadScenario(t, "nextdim-workspace.v1.json")
	dbA, dbB := openTestDB(t, doc), openTestDB(t, doc)
	a, b := newTestHandler(t, dbA), newTestHandler(t, dbB)
	call(t, a, "POST", "/api/chat.postMessage", `{"channel":"`+daniel+`","text":"only in A"}`, testToken)
	if got := call(t, b, "GET", "/api/conversations.list?types=im", "", testToken); len(got.Channels) != 0 {
		t.Fatalf("instance B saw instance A's DM: %+v", got)
	}
	dumped, err := (scenarioCodec{}).Dump(t.Context(), dbA, doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	var state fixtureState
	if err := json.Unmarshal(dumped.State, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Ims) != 1 || len(state.Ims[0].Users) != 2 || state.Ims[0].Users[0] != maya {
		t.Fatalf("dumped ims = %+v", state.Ims)
	}
	reloaded := newTestHandler(t, openTestDB(t, dumped))
	history := call(t, reloaded, "GET", "/api/conversations.history?channel="+state.Ims[0].ID, "", testToken)
	if len(history.Messages) != 1 || history.Messages[0].Text != "only in A" {
		t.Fatalf("reloaded history = %+v", history)
	}
	for _, user := range state.Ims {
		_ = user
	}
	// Tokens survive the dump.
	if !strings.Contains(string(dumped.State), `"token":"xoxp-fab-daniel"`) {
		t.Fatal("user tokens lost in dump")
	}
}

func TestUnknownMethodLooksLikeSlack(t *testing.T) {
	resource := NewResource()
	server, err := resource.NewServer(t.Context(), httpresource.ServerDependencies{
		DB: openTestDB(t, loadScenario(t, "nextdim-workspace.v1.json")), Clock: httpresource.FixedClock{Time: time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)},
		IDs: testIDs{}, Secrets: testSecrets{"token": testToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := httpresource.UnimplementedMiddleware(resource.Descriptor(), server.Handler())
	for _, path := range []string{"/api/reactions.add", "/api/files.upload"} {
		response := request(t, handler, "POST", path, `{"x":1}`, testToken, "")
		if response.Code != 200 || strings.TrimSpace(response.Body.String()) != `{"ok":false,"error":"unknown_method"}` {
			t.Fatalf("%s = %d %q", path, response.Code, response.Body)
		}
		if got := response.Header().Get(httpresource.UnimplementedHeader); got != "POST "+path {
			t.Fatalf("diagnostic header = %q", got)
		}
	}
}
