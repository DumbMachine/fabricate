package zendesk

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/mail"
	"time"

	"github.com/dumbmachine/fabricate/scenario"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed schema.sql
var schemaSQL string

//go:embed scenario.schema.json
var scenarioSchema []byte

//go:embed scenarios/*.json
var builtInScenarios embed.FS

const resourceVersion = "v2"

var compiledScenarioSchema = func() *jsonschema.Schema {
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(scenarioSchema))
	if err != nil {
		panic(fmt.Sprintf("zendesk: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("zendesk-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("zendesk: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("zendesk-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("zendesk: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

// The scenario state uses Zendesk's own snake_case field names. Zero values
// are omitted so a load followed by a dump reproduces the document exactly.
type fixtureState struct {
	Subdomain     string                `json:"subdomain"`
	CurrentUserID int64                 `json:"current_user_id"`
	Organizations []fixtureOrganization `json:"organizations"`
	Groups        []fixtureGroup        `json:"groups"`
	Users         []fixtureUser         `json:"users"`
	TicketFields  []fixtureTicketField  `json:"ticket_fields"`
	Macros        []fixtureMacro        `json:"macros"`
	Tickets       []fixtureTicket       `json:"tickets"`
	Comments      []fixtureComment      `json:"comments"`
	// Help Center (knowledge base); optional.
	HCCategories []hcCategory `json:"hc_categories,omitempty"`
	HCSections   []hcSection  `json:"hc_sections,omitempty"`
	HCArticles   []hcArticle  `json:"hc_articles,omitempty"`
}

type fixtureOrganization struct {
	ID                 int64          `json:"id"`
	Name               string         `json:"name"`
	ExternalID         string         `json:"external_id,omitempty"`
	DomainNames        []string       `json:"domain_names,omitempty"`
	Details            string         `json:"details,omitempty"`
	Notes              string         `json:"notes,omitempty"`
	Tags               []string       `json:"tags,omitempty"`
	OrganizationFields map[string]any `json:"organization_fields,omitempty"`
	CreatedAt          string         `json:"created_at"`
	UpdatedAt          string         `json:"updated_at"`
}

type fixtureGroup struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type fixtureUser struct {
	ID             int64          `json:"id"`
	Name           string         `json:"name"`
	Email          string         `json:"email"`
	Role           string         `json:"role"`
	OrganizationID *int64         `json:"organization_id,omitempty"`
	DefaultGroupID *int64         `json:"default_group_id,omitempty"`
	Phone          string         `json:"phone,omitempty"`
	ExternalID     string         `json:"external_id,omitempty"`
	TimeZone       string         `json:"time_zone,omitempty"`
	Locale         string         `json:"locale,omitempty"`
	Details        string         `json:"details,omitempty"`
	Notes          string         `json:"notes,omitempty"`
	Tags           []string       `json:"tags,omitempty"`
	UserFields     map[string]any `json:"user_fields,omitempty"`
	Suspended      bool           `json:"suspended,omitempty"`
	CreatedAt      string         `json:"created_at"`
	UpdatedAt      string         `json:"updated_at"`
}

type fieldOption struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type fixtureTicketField struct {
	ID          int64         `json:"id"`
	Type        string        `json:"type"`
	Title       string        `json:"title"`
	Description string        `json:"description,omitempty"`
	Position    int           `json:"position,omitempty"`
	Inactive    bool          `json:"inactive,omitempty"`
	Options     []fieldOption `json:"options,omitempty"`
	CreatedAt   string        `json:"created_at"`
	UpdatedAt   string        `json:"updated_at"`
}

type macroAction struct {
	Field string `json:"field"`
	Value any    `json:"value"`
}

type fixtureMacro struct {
	ID          int64         `json:"id"`
	Title       string        `json:"title"`
	Description string        `json:"description,omitempty"`
	Inactive    bool          `json:"inactive,omitempty"`
	Position    int           `json:"position,omitempty"`
	Actions     []macroAction `json:"actions"`
	CreatedAt   string        `json:"created_at"`
	UpdatedAt   string        `json:"updated_at"`
}

type customFieldValue struct {
	ID    int64 `json:"id"`
	Value any   `json:"value"`
}

type fixtureTicket struct {
	ID             int64              `json:"id"`
	Subject        string             `json:"subject"`
	Description    string             `json:"description,omitempty"`
	Status         string             `json:"status"`
	Priority       string             `json:"priority,omitempty"`
	Type           string             `json:"type,omitempty"`
	RequesterID    int64              `json:"requester_id"`
	SubmitterID    int64              `json:"submitter_id"`
	AssigneeID     *int64             `json:"assignee_id,omitempty"`
	GroupID        *int64             `json:"group_id,omitempty"`
	OrganizationID *int64             `json:"organization_id,omitempty"`
	ExternalID     string             `json:"external_id,omitempty"`
	Via            string             `json:"via,omitempty"`
	Tags           []string           `json:"tags,omitempty"`
	CustomFields   []customFieldValue `json:"custom_fields,omitempty"`
	DueAt          string             `json:"due_at,omitempty"`
	CreatedAt      string             `json:"created_at"`
	UpdatedAt      string             `json:"updated_at"`
}

type fixtureComment struct {
	ID        int64  `json:"id"`
	TicketID  int64  `json:"ticket_id"`
	AuthorID  int64  `json:"author_id"`
	Body      string `json:"body"`
	Private   bool   `json:"private,omitempty"`
	Via       string `json:"via,omitempty"`
	CreatedAt string `json:"created_at"`
}

var (
	ticketStatuses   = map[string]int{"new": 0, "open": 1, "pending": 2, "hold": 3, "solved": 4, "closed": 5}
	ticketPriorities = map[string]int{"low": 1, "normal": 2, "high": 3, "urgent": 4}
	ticketTypes      = map[string]bool{"problem": true, "incident": true, "question": true, "task": true}
	userRoles        = map[string]bool{"end-user": true, "agent": true, "admin": true}
)

type scenarioCodec struct{}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "zendesk" || doc.ResourceVersion != resourceVersion {
		return fmt.Errorf("zendesk scenario: expected resource zendesk %s, got %s %s", resourceVersion, doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("zendesk scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("zendesk scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	return validateState(state)
}

func validateState(state fixtureState) error {
	ids := func(kind string) map[int64]bool { return map[int64]bool{} }
	orgs, groups, users, tickets := ids("org"), ids("group"), ids("user"), ids("ticket")
	unique := func(seen map[int64]bool, kind string, id int64) error {
		if id <= 0 {
			return fmt.Errorf("zendesk scenario: %s id %d must be positive", kind, id)
		}
		if seen[id] {
			return fmt.Errorf("zendesk scenario: duplicate %s id %d", kind, id)
		}
		seen[id] = true
		return nil
	}
	ref := func(seen map[int64]bool, kind string, id *int64, owner string) error {
		if id != nil && !seen[*id] {
			return fmt.Errorf("zendesk scenario: %s references unknown %s %d", owner, kind, *id)
		}
		return nil
	}
	times := func(owner string, values ...string) error {
		for _, value := range values {
			if value == "" {
				continue
			}
			if _, err := time.Parse(time.RFC3339, value); err != nil {
				return fmt.Errorf("zendesk scenario: %s: timestamp %q is not RFC 3339", owner, value)
			}
		}
		return nil
	}
	for _, org := range state.Organizations {
		if err := unique(orgs, "organization", org.ID); err != nil {
			return err
		}
		if err := times(fmt.Sprintf("organization %d", org.ID), org.CreatedAt, org.UpdatedAt); err != nil {
			return err
		}
	}
	for _, group := range state.Groups {
		if err := unique(groups, "group", group.ID); err != nil {
			return err
		}
	}
	emails := map[string]bool{}
	for _, user := range state.Users {
		owner := fmt.Sprintf("user %d", user.ID)
		if err := unique(users, "user", user.ID); err != nil {
			return err
		}
		if _, err := mail.ParseAddress(user.Email); err != nil {
			return fmt.Errorf("zendesk scenario: %s email: %w", owner, err)
		}
		if emails[lower(user.Email)] {
			return fmt.Errorf("zendesk scenario: duplicate user email %q", user.Email)
		}
		emails[lower(user.Email)] = true
		if !userRoles[user.Role] {
			return fmt.Errorf("zendesk scenario: %s role %q is not end-user, agent or admin", owner, user.Role)
		}
		if err := ref(orgs, "organization", user.OrganizationID, owner); err != nil {
			return err
		}
		if err := ref(groups, "group", user.DefaultGroupID, owner); err != nil {
			return err
		}
		if err := times(owner, user.CreatedAt, user.UpdatedAt); err != nil {
			return err
		}
	}
	current := false
	for _, user := range state.Users {
		if user.ID == state.CurrentUserID && user.Role != "end-user" {
			current = true
		}
	}
	if !current {
		return fmt.Errorf("zendesk scenario: current_user_id %d must be a seeded agent or admin", state.CurrentUserID)
	}
	fields := ids("field")
	for _, field := range state.TicketFields {
		if err := unique(fields, "ticket field", field.ID); err != nil {
			return err
		}
	}
	macros := ids("macro")
	for _, macro := range state.Macros {
		if err := unique(macros, "macro", macro.ID); err != nil {
			return err
		}
	}
	for _, ticket := range state.Tickets {
		owner := fmt.Sprintf("ticket %d", ticket.ID)
		if err := unique(tickets, "ticket", ticket.ID); err != nil {
			return err
		}
		if _, ok := ticketStatuses[ticket.Status]; !ok {
			return fmt.Errorf("zendesk scenario: %s status %q is invalid", owner, ticket.Status)
		}
		if _, ok := ticketPriorities[ticket.Priority]; ticket.Priority != "" && !ok {
			return fmt.Errorf("zendesk scenario: %s priority %q is invalid", owner, ticket.Priority)
		}
		if ticket.Type != "" && !ticketTypes[ticket.Type] {
			return fmt.Errorf("zendesk scenario: %s type %q is invalid", owner, ticket.Type)
		}
		for _, id := range []int64{ticket.RequesterID, ticket.SubmitterID} {
			if !users[id] {
				return fmt.Errorf("zendesk scenario: %s references unknown user %d", owner, id)
			}
		}
		if err := ref(users, "user", ticket.AssigneeID, owner); err != nil {
			return err
		}
		if err := ref(groups, "group", ticket.GroupID, owner); err != nil {
			return err
		}
		if err := ref(orgs, "organization", ticket.OrganizationID, owner); err != nil {
			return err
		}
		for _, value := range ticket.CustomFields {
			if !fields[value.ID] {
				return fmt.Errorf("zendesk scenario: %s sets unknown ticket field %d", owner, value.ID)
			}
		}
		if err := times(owner, ticket.CreatedAt, ticket.UpdatedAt, ticket.DueAt); err != nil {
			return err
		}
	}
	if err := validateHelpCenter(state, users); err != nil {
		return err
	}
	comments := ids("comment")
	for _, comment := range state.Comments {
		owner := fmt.Sprintf("comment %d", comment.ID)
		if err := unique(comments, "comment", comment.ID); err != nil {
			return err
		}
		if !tickets[comment.TicketID] {
			return fmt.Errorf("zendesk scenario: %s references unknown ticket %d", owner, comment.TicketID)
		}
		if !users[comment.AuthorID] {
			return fmt.Errorf("zendesk scenario: %s references unknown author %d", owner, comment.AuthorID)
		}
		if err := times(owner, comment.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("zendesk scenario: initialize: %w", err)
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
		return fmt.Errorf("zendesk scenario: begin load: %w", err)
	}
	defer tx.Rollback()
	for _, table := range []string{"comments", "tickets", "macros", "ticket_fields", "users", "groups", "organizations", "metadata"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("zendesk scenario: clear %s: %w", table, err)
		}
	}
	exec := func(what string, query string, args ...any) error {
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("zendesk scenario: insert %s: %w", what, err)
		}
		return nil
	}
	if err := exec("metadata", "INSERT INTO metadata(key, value) VALUES('subdomain', ?), ('current_user_id', ?)", state.Subdomain, fmt.Sprint(state.CurrentUserID)); err != nil {
		return err
	}
	for _, o := range state.Organizations {
		if err := exec("organization", `INSERT INTO organizations(id, name, external_id, domain_names, details, notes, tags, organization_fields, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, o.ID, o.Name, o.ExternalID, jsonText(o.DomainNames, "[]"), o.Details, o.Notes, jsonText(o.Tags, "[]"),
			jsonText(o.OrganizationFields, "{}"), o.CreatedAt, o.UpdatedAt); err != nil {
			return err
		}
	}
	for _, g := range state.Groups {
		if err := exec("group", `INSERT INTO groups(id, name, description, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`,
			g.ID, g.Name, g.Description, g.CreatedAt, g.UpdatedAt); err != nil {
			return err
		}
	}
	for _, u := range state.Users {
		if err := exec("user", `INSERT INTO users(id, name, email, role, organization_id, default_group_id, phone, external_id, time_zone, locale, details, notes, tags, user_fields, suspended, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, u.ID, u.Name, u.Email, u.Role, nullable(u.OrganizationID), nullable(u.DefaultGroupID),
			u.Phone, u.ExternalID, u.TimeZone, u.Locale, u.Details, u.Notes, jsonText(u.Tags, "[]"), jsonText(u.UserFields, "{}"), boolInt(u.Suspended), u.CreatedAt, u.UpdatedAt); err != nil {
			return err
		}
	}
	for _, f := range state.TicketFields {
		if err := exec("ticket field", `INSERT INTO ticket_fields(id, type, title, description, position, active, options, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, f.ID, f.Type, f.Title, f.Description, f.Position, boolInt(!f.Inactive), jsonText(f.Options, "[]"), f.CreatedAt, f.UpdatedAt); err != nil {
			return err
		}
	}
	for _, m := range state.Macros {
		if err := exec("macro", `INSERT INTO macros(id, title, description, active, position, actions, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, m.ID, m.Title, m.Description, boolInt(!m.Inactive), m.Position, jsonText(m.Actions, "[]"), m.CreatedAt, m.UpdatedAt); err != nil {
			return err
		}
	}
	for _, t := range state.Tickets {
		if err := exec("ticket", `INSERT INTO tickets(id, subject, description, status, priority, type, requester_id, submitter_id, assignee_id, group_id, organization_id, external_id, via_channel, tags, custom_fields, due_at, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, t.ID, t.Subject, t.Description, t.Status, t.Priority, t.Type, t.RequesterID, t.SubmitterID,
			nullable(t.AssigneeID), nullable(t.GroupID), nullable(t.OrganizationID), t.ExternalID, t.Via, jsonText(t.Tags, "[]"), jsonText(t.CustomFields, "[]"), t.DueAt, t.CreatedAt, t.UpdatedAt); err != nil {
			return err
		}
	}
	for _, c := range state.Comments {
		if err := exec("comment", `INSERT INTO comments(id, ticket_id, author_id, body, public, via_channel, created_at) VALUES(?, ?, ?, ?, ?, ?, ?)`,
			c.ID, c.TicketID, c.AuthorID, c.Body, boolInt(!c.Private), c.Via, c.CreatedAt); err != nil {
			return err
		}
	}
	if err := loadHelpCenter(ctx, tx, state); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("zendesk scenario: commit load: %w", err)
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	var state fixtureState
	var current string
	if err := db.QueryRowContext(ctx, "SELECT value FROM metadata WHERE key='subdomain'").Scan(&state.Subdomain); err != nil {
		return scenario.Document{}, fmt.Errorf("zendesk scenario: dump subdomain: %w", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT value FROM metadata WHERE key='current_user_id'").Scan(&current); err != nil {
		return scenario.Document{}, fmt.Errorf("zendesk scenario: dump current user: %w", err)
	}
	fmt.Sscan(current, &state.CurrentUserID)
	var err error
	load := func(f func() error) {
		if err == nil {
			err = f()
		}
	}
	order := "ORDER BY id"
	load(func() (e error) { state.Organizations, e = loadOrganizations(ctx, db, order); return })
	load(func() (e error) { state.Groups, e = loadGroups(ctx, db, order); return })
	load(func() (e error) { state.Users, e = loadUsers(ctx, db, order); return })
	load(func() (e error) { state.TicketFields, e = loadTicketFields(ctx, db, order); return })
	load(func() (e error) { state.Macros, e = loadMacros(ctx, db, order); return })
	load(func() (e error) { state.Tickets, e = loadTickets(ctx, db, order); return })
	load(func() (e error) { state.Comments, e = loadComments(ctx, db, order); return })
	load(func() error { return dumpHelpCenter(ctx, db, &state) })
	if err != nil {
		return scenario.Document{}, fmt.Errorf("zendesk scenario: dump: %w", err)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{
		Contract: scenario.Contract, ContractVersion: 1, ID: metadata.ID,
		Resource: "zendesk", ResourceVersion: resourceVersion, State: raw,
	}, nil
}

func decodeState(raw []byte) (fixtureState, error) {
	var state fixtureState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("zendesk scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("zendesk scenario: state has trailing data")
	}
	return state, nil
}
