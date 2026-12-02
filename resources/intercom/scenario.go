package intercom

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/mail"

	"github.com/dumbmachine/fabricate/scenario"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed schema.sql
var schemaSQL string

//go:embed scenario.schema.json
var scenarioSchema []byte

//go:embed scenarios/*.json
var builtInScenarios embed.FS

const resourceVersion = "2.18"

var compiledScenarioSchema = func() *jsonschema.Schema {
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(scenarioSchema))
	if err != nil {
		panic(fmt.Sprintf("intercom: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("intercom-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("intercom: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("intercom-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("intercom: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

// A conversation's opening message is its earliest part; later parts are
// replies, notes and state changes. Times are Unix seconds, as Intercom's.
type fixtureState struct {
	CurrentAdminID   string            `json:"currentAdminId"`
	Admins           []admin           `json:"admins"`
	Teams            []team            `json:"teams,omitempty"`
	Contacts         []contact         `json:"contacts"`
	Tags             []tag             `json:"tags,omitempty"`
	Conversations    []conversation    `json:"conversations"`
	Parts            []part            `json:"parts"`
	Collections      []collection      `json:"collections,omitempty"`
	Articles         []article         `json:"articles,omitempty"`
	InternalArticles []internalArticle `json:"internalArticles,omitempty"`
}

type admin struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Email   string   `json:"email"`
	TeamIDs []string `json:"teamIds,omitempty"`
}

type team struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	AdminIDs []string `json:"adminIds,omitempty"`
}

type contact struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Email            string         `json:"email"`
	Role             string         `json:"role,omitempty"`
	Phone            string         `json:"phone,omitempty"`
	ExternalID       string         `json:"externalId,omitempty"`
	CompanyName      string         `json:"companyName,omitempty"`
	CustomAttributes map[string]any `json:"customAttributes,omitempty"`
	CreatedAt        int64          `json:"createdAt"`
	UpdatedAt        int64          `json:"updatedAt"`
}

type tag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type conversation struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	State           string   `json:"state"`
	ContactID       string   `json:"contactId"`
	AdminAssigneeID string   `json:"adminAssigneeId,omitempty"`
	TeamAssigneeID  string   `json:"teamAssigneeId,omitempty"`
	Priority        string   `json:"priority,omitempty"`
	TagIDs          []string `json:"tagIds,omitempty"`
	Read            bool     `json:"read,omitempty"`
	SnoozedUntil    int64    `json:"snoozedUntil,omitempty"`
	CreatedAt       int64    `json:"createdAt"`
	UpdatedAt       int64    `json:"updatedAt"`
}

type part struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversationId"`
	PartType       string `json:"partType,omitempty"` // comment (default), note, close, open, snoozed, assignment
	AuthorType     string `json:"authorType"`         // user, admin, bot
	AuthorID       string `json:"authorId"`
	Body           string `json:"body"`
	AssignedToID   string `json:"assignedToId,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
}

type collection struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

type article struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Body        string `json:"body"`
	AuthorID    string `json:"authorId"`
	State       string `json:"state"` // published, draft
	ParentID    string `json:"parentId,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

type internalArticle struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	AuthorID  string `json:"authorId"`
	OwnerID   string `json:"ownerId,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

type scenarioCodec struct{}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "intercom" || doc.ResourceVersion != resourceVersion {
		return fmt.Errorf("intercom scenario: expected resource intercom %s, got %s %s", resourceVersion, doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("intercom scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("intercom scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	return validateState(state)
}

func validateState(s fixtureState) error {
	unique := func(kind string, ids []string) (map[string]bool, error) {
		seen := map[string]bool{}
		for _, id := range ids {
			if id == "" || seen[id] {
				return nil, fmt.Errorf("intercom scenario: %s id %q is empty or duplicated", kind, id)
			}
			seen[id] = true
		}
		return seen, nil
	}
	collect := func(n int, at func(int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = at(i)
		}
		return out
	}
	admins, err := unique("admin", collect(len(s.Admins), func(i int) string { return s.Admins[i].ID }))
	if err != nil {
		return err
	}
	teams, err := unique("team", collect(len(s.Teams), func(i int) string { return s.Teams[i].ID }))
	if err != nil {
		return err
	}
	contacts, err := unique("contact", collect(len(s.Contacts), func(i int) string { return s.Contacts[i].ID }))
	if err != nil {
		return err
	}
	tags, err := unique("tag", collect(len(s.Tags), func(i int) string { return s.Tags[i].ID }))
	if err != nil {
		return err
	}
	conversations, err := unique("conversation", collect(len(s.Conversations), func(i int) string { return s.Conversations[i].ID }))
	if err != nil {
		return err
	}
	if _, err := unique("part", collect(len(s.Parts), func(i int) string { return s.Parts[i].ID })); err != nil {
		return err
	}
	collections, err := unique("collection", collect(len(s.Collections), func(i int) string { return s.Collections[i].ID }))
	if err != nil {
		return err
	}
	if _, err := unique("article", collect(len(s.Articles), func(i int) string { return s.Articles[i].ID })); err != nil {
		return err
	}
	if _, err := unique("internal article", collect(len(s.InternalArticles), func(i int) string { return s.InternalArticles[i].ID })); err != nil {
		return err
	}
	if !admins[s.CurrentAdminID] {
		return fmt.Errorf("intercom scenario: currentAdminId %q is not a seeded admin", s.CurrentAdminID)
	}
	for _, a := range s.Admins {
		if _, err := mail.ParseAddress(a.Email); err != nil {
			return fmt.Errorf("intercom scenario: admin %s email: %w", a.ID, err)
		}
		for _, t := range a.TeamIDs {
			if !teams[t] {
				return fmt.Errorf("intercom scenario: admin %s references unknown team %s", a.ID, t)
			}
		}
	}
	for _, c := range s.Contacts {
		if _, err := mail.ParseAddress(c.Email); err != nil {
			return fmt.Errorf("intercom scenario: contact %s email: %w", c.ID, err)
		}
		if c.Role != "" && c.Role != "user" && c.Role != "lead" {
			return fmt.Errorf("intercom scenario: contact %s role %q is not user or lead", c.ID, c.Role)
		}
	}
	for _, c := range s.Conversations {
		if !contacts[c.ContactID] {
			return fmt.Errorf("intercom scenario: conversation %s references unknown contact %s", c.ID, c.ContactID)
		}
		switch c.State {
		case "open", "closed", "snoozed":
		default:
			return fmt.Errorf("intercom scenario: conversation %s state %q is not open, closed or snoozed", c.ID, c.State)
		}
		if c.AdminAssigneeID != "" && !admins[c.AdminAssigneeID] {
			return fmt.Errorf("intercom scenario: conversation %s assigned to unknown admin %s", c.ID, c.AdminAssigneeID)
		}
		if c.TeamAssigneeID != "" && !teams[c.TeamAssigneeID] {
			return fmt.Errorf("intercom scenario: conversation %s assigned to unknown team %s", c.ID, c.TeamAssigneeID)
		}
		for _, t := range c.TagIDs {
			if !tags[t] {
				return fmt.Errorf("intercom scenario: conversation %s references unknown tag %s", c.ID, t)
			}
		}
	}
	for _, p := range s.Parts {
		if !conversations[p.ConversationID] {
			return fmt.Errorf("intercom scenario: part %s references unknown conversation %s", p.ID, p.ConversationID)
		}
		known := (p.AuthorType == "user" && contacts[p.AuthorID]) || (p.AuthorType != "user" && admins[p.AuthorID])
		if !known {
			return fmt.Errorf("intercom scenario: part %s author %s %s is not seeded", p.ID, p.AuthorType, p.AuthorID)
		}
	}
	for _, a := range s.Articles {
		if !admins[a.AuthorID] {
			return fmt.Errorf("intercom scenario: article %s references unknown author %s", a.ID, a.AuthorID)
		}
		if a.ParentID != "" && !collections[a.ParentID] {
			return fmt.Errorf("intercom scenario: article %s references unknown collection %s", a.ID, a.ParentID)
		}
	}
	for _, a := range s.InternalArticles {
		if !admins[a.AuthorID] {
			return fmt.Errorf("intercom scenario: internal article %s references unknown author %s", a.ID, a.AuthorID)
		}
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("intercom scenario: initialize: %w", err)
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
	for _, table := range []string{"internal_articles", "articles", "collections", "conversation_parts", "conversations", "tags", "contacts", "teams", "admins", "metadata"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO metadata(key, value) VALUES('currentAdminId', ?)", state.CurrentAdminID); err != nil {
		return err
	}
	st := store{tx}
	steps := []func() error{
		func() error { return each(state.Admins, func(a admin) error { return st.putAdmin(ctx, a) }) },
		func() error { return each(state.Teams, func(t team) error { return st.putTeam(ctx, t) }) },
		func() error { return each(state.Contacts, func(c contact) error { return st.putContact(ctx, c) }) },
		func() error { return each(state.Tags, func(t tag) error { return st.putTag(ctx, t) }) },
		func() error {
			return each(state.Conversations, func(c conversation) error { return st.putConversation(ctx, c) })
		},
		func() error {
			for i, p := range state.Parts {
				if err := st.putPart(ctx, p, i+1); err != nil {
					return err
				}
			}
			return nil
		},
		func() error {
			return each(state.Collections, func(c collection) error { return st.putCollection(ctx, c) })
		},
		func() error { return each(state.Articles, func(a article) error { return st.putArticle(ctx, a) }) },
		func() error {
			return each(state.InternalArticles, func(a internalArticle) error { return st.putInternalArticle(ctx, a) })
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return fmt.Errorf("intercom scenario: load: %w", err)
		}
	}
	return tx.Commit()
}

func each[T any](items []T, f func(T) error) error {
	for _, item := range items {
		if err := f(item); err != nil {
			return err
		}
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	st := store{db}
	var state fixtureState
	var err error
	if state.CurrentAdminID, err = st.meta(ctx, "currentAdminId"); err != nil {
		return scenario.Document{}, fmt.Errorf("intercom scenario: dump current admin: %w", err)
	}
	byID := "ORDER BY id"
	steps := []func() error{
		func() (e error) { state.Admins, e = rows[admin](ctx, st, "admins", byID); return },
		func() (e error) { state.Teams, e = rows[team](ctx, st, "teams", byID); return },
		func() (e error) { state.Contacts, e = rows[contact](ctx, st, "contacts", byID); return },
		func() (e error) { state.Tags, e = rows[tag](ctx, st, "tags", byID); return },
		func() (e error) { state.Conversations, e = rows[conversation](ctx, st, "conversations", byID); return },
		func() (e error) { state.Parts, e = rows[part](ctx, st, "conversation_parts", "ORDER BY seq"); return },
		func() (e error) { state.Collections, e = rows[collection](ctx, st, "collections", byID); return },
		func() (e error) { state.Articles, e = rows[article](ctx, st, "articles", byID); return },
		func() (e error) {
			state.InternalArticles, e = rows[internalArticle](ctx, st, "internal_articles", byID)
			return
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return scenario.Document{}, fmt.Errorf("intercom scenario: dump: %w", err)
		}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{Contract: scenario.Contract, ContractVersion: 1, ID: metadata.ID,
		Resource: "intercom", ResourceVersion: resourceVersion, State: raw}, nil
}

func decodeState(raw []byte) (fixtureState, error) {
	var state fixtureState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("intercom scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("intercom scenario: state has trailing data")
	}
	return state, nil
}

func ContractName() string { return scenario.Contract }
