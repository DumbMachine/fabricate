package helpscout

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/scenario"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed scenario.schema.json
var scenarioSchema []byte

//go:embed scenarios/*.json
var builtInScenarios embed.FS

const resourceVersion = "v2"

const schemaSQL = `
CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE records (kind TEXT NOT NULL, id INTEGER NOT NULL, parent INTEGER NOT NULL DEFAULT 0, seq INTEGER NOT NULL, body TEXT NOT NULL, PRIMARY KEY (kind, id));
CREATE INDEX records_parent ON records(kind, parent, seq);
`

var compiledScenarioSchema = func() *jsonschema.Schema {
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(scenarioSchema))
	if err != nil {
		panic(fmt.Sprintf("helpscout: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("helpscout-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("helpscout: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("helpscout-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("helpscout: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

// Rows use Help Scout's camelCase names. A conversation's threads are its
// customer messages, replies and notes; status is active, pending, closed or
// spam.
type fixtureState struct {
	CurrentUserID int64          `json:"currentUserId"`
	Users         []user         `json:"users"`
	Mailboxes     []mailbox      `json:"mailboxes"`
	Customers     []customer     `json:"customers"`
	Tags          []tagRow       `json:"tags,omitempty"`
	Conversations []conversation `json:"conversations"`
	Threads       []thread       `json:"threads"`
	SavedReplies  []savedReply   `json:"savedReplies,omitempty"`
}

type user struct {
	ID        int64  `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Role      string `json:"role,omitempty"`
}

type mailbox struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type customer struct {
	ID           int64          `json:"id"`
	FirstName    string         `json:"firstName"`
	LastName     string         `json:"lastName"`
	Emails       []string       `json:"emails"`
	Phones       []string       `json:"phones,omitempty"`
	Organization string         `json:"organization,omitempty"`
	Properties   map[string]any `json:"properties,omitempty"`
	CreatedAt    string         `json:"createdAt"`
	UpdatedAt    string         `json:"updatedAt"`
}

type tagRow struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

type conversation struct {
	ID         int64   `json:"id"`
	Number     int64   `json:"number"`
	MailboxID  int64   `json:"mailboxId"`
	Subject    string  `json:"subject"`
	Status     string  `json:"status"`
	Type       string  `json:"type,omitempty"`
	CustomerID int64   `json:"customerId"`
	AssigneeID int64   `json:"assigneeId,omitempty"`
	TagIDs     []int64 `json:"tagIds,omitempty"`
	CreatedAt  string  `json:"createdAt"`
	UpdatedAt  string  `json:"updatedAt"`
	ClosedAt   string  `json:"closedAt,omitempty"`
}

type thread struct {
	ID             int64  `json:"id"`
	ConversationID int64  `json:"conversationId"`
	Type           string `json:"type"` // customer, reply, note
	Body           string `json:"body"`
	AuthorType     string `json:"authorType"` // customer, user
	AuthorID       int64  `json:"authorId"`
	Draft          bool   `json:"draft,omitempty"`
	CreatedAt      string `json:"createdAt"`
}

type savedReply struct {
	ID        int64  `json:"id"`
	MailboxID int64  `json:"mailboxId"`
	Name      string `json:"name"`
	Text      string `json:"text"`
}

type scenarioCodec struct{}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "helpscout" || doc.ResourceVersion != resourceVersion {
		return fmt.Errorf("helpscout scenario: expected resource helpscout %s, got %s %s", resourceVersion, doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("helpscout scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("helpscout scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	return validateState(state)
}

func validateState(s fixtureState) error {
	set := func(kind string, ids []int64) (map[int64]bool, error) {
		seen := map[int64]bool{}
		for _, id := range ids {
			if id <= 0 || seen[id] {
				return nil, fmt.Errorf("helpscout scenario: %s id %d is not positive or duplicated", kind, id)
			}
			seen[id] = true
		}
		return seen, nil
	}
	idsOf := func(n int, at func(int) int64) []int64 {
		out := make([]int64, n)
		for i := range out {
			out[i] = at(i)
		}
		return out
	}
	users, err := set("user", idsOf(len(s.Users), func(i int) int64 { return s.Users[i].ID }))
	if err != nil {
		return err
	}
	mailboxes, err := set("mailbox", idsOf(len(s.Mailboxes), func(i int) int64 { return s.Mailboxes[i].ID }))
	if err != nil {
		return err
	}
	customers, err := set("customer", idsOf(len(s.Customers), func(i int) int64 { return s.Customers[i].ID }))
	if err != nil {
		return err
	}
	tags, err := set("tag", idsOf(len(s.Tags), func(i int) int64 { return s.Tags[i].ID }))
	if err != nil {
		return err
	}
	conversations, err := set("conversation", idsOf(len(s.Conversations), func(i int) int64 { return s.Conversations[i].ID }))
	if err != nil {
		return err
	}
	if _, err := set("thread", idsOf(len(s.Threads), func(i int) int64 { return s.Threads[i].ID })); err != nil {
		return err
	}
	if _, err := set("saved reply", idsOf(len(s.SavedReplies), func(i int) int64 { return s.SavedReplies[i].ID })); err != nil {
		return err
	}
	if !users[s.CurrentUserID] {
		return fmt.Errorf("helpscout scenario: currentUserId %d is not a seeded user", s.CurrentUserID)
	}
	when := func(owner string, values ...string) error {
		for _, v := range values {
			if v == "" {
				continue
			}
			if _, err := time.Parse(time.RFC3339, v); err != nil {
				return fmt.Errorf("helpscout scenario: %s: %q is not RFC 3339", owner, v)
			}
		}
		return nil
	}
	for _, u := range s.Users {
		if _, err := mail.ParseAddress(u.Email); err != nil {
			return fmt.Errorf("helpscout scenario: user %d email: %w", u.ID, err)
		}
	}
	emails := map[string]bool{}
	for _, c := range s.Customers {
		for _, e := range c.Emails {
			if _, err := mail.ParseAddress(e); err != nil {
				return fmt.Errorf("helpscout scenario: customer %d email: %w", c.ID, err)
			}
			if emails[strings.ToLower(e)] {
				return fmt.Errorf("helpscout scenario: email %s belongs to two customers", e)
			}
			emails[strings.ToLower(e)] = true
		}
		if err := when(fmt.Sprintf("customer %d", c.ID), c.CreatedAt, c.UpdatedAt); err != nil {
			return err
		}
	}
	numbers := map[int64]bool{}
	for _, c := range s.Conversations {
		owner := fmt.Sprintf("conversation %d", c.ID)
		if numbers[c.Number] {
			return fmt.Errorf("helpscout scenario: duplicate conversation number %d", c.Number)
		}
		numbers[c.Number] = true
		if !mailboxes[c.MailboxID] || !customers[c.CustomerID] {
			return fmt.Errorf("helpscout scenario: %s references an unknown mailbox or customer", owner)
		}
		if c.AssigneeID != 0 && !users[c.AssigneeID] {
			return fmt.Errorf("helpscout scenario: %s assigned to unknown user %d", owner, c.AssigneeID)
		}
		for _, t := range c.TagIDs {
			if !tags[t] {
				return fmt.Errorf("helpscout scenario: %s references unknown tag %d", owner, t)
			}
		}
		if err := when(owner, c.CreatedAt, c.UpdatedAt, c.ClosedAt); err != nil {
			return err
		}
	}
	for _, t := range s.Threads {
		if !conversations[t.ConversationID] {
			return fmt.Errorf("helpscout scenario: thread %d references unknown conversation %d", t.ID, t.ConversationID)
		}
		known := (t.AuthorType == "customer" && customers[t.AuthorID]) || (t.AuthorType == "user" && users[t.AuthorID])
		if !known {
			return fmt.Errorf("helpscout scenario: thread %d author %s %d is not seeded", t.ID, t.AuthorType, t.AuthorID)
		}
	}
	for _, r := range s.SavedReplies {
		if !mailboxes[r.MailboxID] {
			return fmt.Errorf("helpscout scenario: saved reply %d references unknown mailbox %d", r.ID, r.MailboxID)
		}
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("helpscout scenario: initialize: %w", err)
	}
	return nil
}

func (codec scenarioCodec) Load(ctx context.Context, db *sql.DB, doc scenario.Document) error {
	if err := codec.Validate(ctx, doc); err != nil {
		return err
	}
	state, _ := decodeState(doc.State)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range []string{"DELETE FROM records", "DELETE FROM metadata"} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO metadata(key, value) VALUES('currentUserId', ?)", fmt.Sprint(state.CurrentUserID)); err != nil {
		return err
	}
	st := store{tx}
	seq := 0
	put := func(kind string, id, parent int64, row any) error {
		seq++
		return st.put(ctx, kind, id, parent, seq, row)
	}
	var steps []func() error
	for _, r := range state.Users {
		steps = append(steps, func() error { return put(kindUser, r.ID, 0, r) })
	}
	for _, r := range state.Mailboxes {
		steps = append(steps, func() error { return put(kindMailbox, r.ID, 0, r) })
	}
	for _, r := range state.Customers {
		steps = append(steps, func() error { return put(kindCustomer, r.ID, 0, r) })
	}
	for _, r := range state.Tags {
		steps = append(steps, func() error { return put(kindTag, r.ID, 0, r) })
	}
	for _, r := range state.Conversations {
		steps = append(steps, func() error { return put(kindConversation, r.ID, r.MailboxID, r) })
	}
	for _, r := range state.Threads {
		steps = append(steps, func() error { return put(kindThread, r.ID, r.ConversationID, r) })
	}
	for _, r := range state.SavedReplies {
		steps = append(steps, func() error { return put(kindSavedReply, r.ID, r.MailboxID, r) })
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return fmt.Errorf("helpscout scenario: load: %w", err)
		}
	}
	return tx.Commit()
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	st := store{db}
	var state fixtureState
	current, err := st.meta(ctx, "currentUserId")
	if err != nil {
		return scenario.Document{}, err
	}
	fmt.Sscan(current, &state.CurrentUserID)
	steps := []func() error{
		func() (e error) { state.Users, e = all[user](ctx, st, kindUser, "id"); return },
		func() (e error) { state.Mailboxes, e = all[mailbox](ctx, st, kindMailbox, "id"); return },
		func() (e error) { state.Customers, e = all[customer](ctx, st, kindCustomer, "id"); return },
		func() (e error) { state.Tags, e = all[tagRow](ctx, st, kindTag, "id"); return },
		func() (e error) { state.Conversations, e = all[conversation](ctx, st, kindConversation, "id"); return },
		func() (e error) { state.Threads, e = all[thread](ctx, st, kindThread, "id"); return },
		func() (e error) { state.SavedReplies, e = all[savedReply](ctx, st, kindSavedReply, "id"); return },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return scenario.Document{}, fmt.Errorf("helpscout scenario: dump: %w", err)
		}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{Contract: scenario.Contract, ContractVersion: 1, ID: metadata.ID,
		Resource: "helpscout", ResourceVersion: resourceVersion, State: raw}, nil
}

func decodeState(raw []byte) (fixtureState, error) {
	var state fixtureState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("helpscout scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("helpscout scenario: state has trailing data")
	}
	return state, nil
}
