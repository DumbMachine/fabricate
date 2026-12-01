package freshdesk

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
-- Every record keeps its scenario JSON; kind names the collection.
CREATE TABLE records (kind TEXT NOT NULL, id INTEGER NOT NULL, parent INTEGER NOT NULL DEFAULT 0, seq INTEGER NOT NULL, body TEXT NOT NULL, PRIMARY KEY (kind, id));
CREATE INDEX records_parent ON records(kind, parent, seq);
`

var compiledScenarioSchema = func() *jsonschema.Schema {
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(scenarioSchema))
	if err != nil {
		panic(fmt.Sprintf("freshdesk: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("freshdesk-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("freshdesk: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("freshdesk-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("freshdesk: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

// Scenario rows use Freshdesk's own snake_case names. Ticket status is 2
// open, 3 pending, 4 resolved, 5 closed; priority 1 low to 4 urgent.
type fixtureState struct {
	Domain           string             `json:"domain"`
	CurrentAgentID   int64              `json:"current_agent_id"`
	Agents           []agent            `json:"agents"`
	Groups           []group            `json:"groups"`
	Companies        []company          `json:"companies"`
	Contacts         []contact          `json:"contacts"`
	TicketFields     []customField      `json:"ticket_fields,omitempty"`
	Tickets          []ticket           `json:"tickets"`
	Conversations    []conversationItem `json:"conversations"`
	SolutionCategory []category         `json:"solution_categories,omitempty"`
	SolutionFolders  []folder           `json:"solution_folders,omitempty"`
	SolutionArticles []solutionArticle  `json:"solution_articles,omitempty"`
	CannedFolders    []cannedFolder     `json:"canned_response_folders,omitempty"`
	CannedResponses  []cannedResponse   `json:"canned_responses,omitempty"`
}

type agent struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	GroupIDs []int64 `json:"group_ids,omitempty"`
}

type group struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type company struct {
	ID           int64          `json:"id"`
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	Domains      []string       `json:"domains,omitempty"`
	CustomFields map[string]any `json:"custom_fields,omitempty"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
}

type contact struct {
	ID           int64          `json:"id"`
	Name         string         `json:"name"`
	Email        string         `json:"email"`
	Phone        string         `json:"phone,omitempty"`
	CompanyID    int64          `json:"company_id,omitempty"`
	Tags         []string       `json:"tags,omitempty"`
	CustomFields map[string]any `json:"custom_fields,omitempty"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
}

type customField struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Type    string   `json:"type"` // custom_text, custom_dropdown, custom_number, custom_checkbox
	Choices []string `json:"choices,omitempty"`
}

type ticket struct {
	ID           int64          `json:"id"`
	Subject      string         `json:"subject"`
	Description  string         `json:"description"`
	Status       int            `json:"status"`
	Priority     int            `json:"priority"`
	Source       int            `json:"source"`
	Type         string         `json:"type,omitempty"`
	RequesterID  int64          `json:"requester_id"`
	ResponderID  int64          `json:"responder_id,omitempty"`
	GroupID      int64          `json:"group_id,omitempty"`
	CompanyID    int64          `json:"company_id,omitempty"`
	Tags         []string       `json:"tags,omitempty"`
	CustomFields map[string]any `json:"custom_fields,omitempty"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
}

// conversationItem is a reply, a customer message or a note on a ticket.
type conversationItem struct {
	ID        int64    `json:"id"`
	TicketID  int64    `json:"ticket_id"`
	Body      string   `json:"body"`
	Incoming  bool     `json:"incoming,omitempty"`
	Private   bool     `json:"private,omitempty"`
	UserID    int64    `json:"user_id"`
	FromEmail string   `json:"from_email,omitempty"`
	ToEmails  []string `json:"to_emails,omitempty"`
	CreatedAt string   `json:"created_at"`
}

type category struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type folder struct {
	ID          int64  `json:"id"`
	CategoryID  int64  `json:"category_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Visibility  int    `json:"visibility,omitempty"` // 1 all users, 2 logged-in users, 3 agents
}

type solutionArticle struct {
	ID          int64    `json:"id"`
	FolderID    int64    `json:"folder_id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Status      int      `json:"status"` // 1 draft, 2 published
	AgentID     int64    `json:"agent_id"`
	Tags        []string `json:"tags,omitempty"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

type cannedFolder struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type cannedResponse struct {
	ID          int64  `json:"id"`
	FolderID    int64  `json:"folder_id"`
	Title       string `json:"title"`
	ContentHTML string `json:"content_html"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type scenarioCodec struct{}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "freshdesk" || doc.ResourceVersion != resourceVersion {
		return fmt.Errorf("freshdesk scenario: expected resource freshdesk %s, got %s %s", resourceVersion, doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("freshdesk scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("freshdesk scenario: schema validation: %w", err)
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
				return nil, fmt.Errorf("freshdesk scenario: %s id %d is not positive or duplicated", kind, id)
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
	agents, err := set("agent", idsOf(len(s.Agents), func(i int) int64 { return s.Agents[i].ID }))
	if err != nil {
		return err
	}
	groups, err := set("group", idsOf(len(s.Groups), func(i int) int64 { return s.Groups[i].ID }))
	if err != nil {
		return err
	}
	companies, err := set("company", idsOf(len(s.Companies), func(i int) int64 { return s.Companies[i].ID }))
	if err != nil {
		return err
	}
	contacts, err := set("contact", idsOf(len(s.Contacts), func(i int) int64 { return s.Contacts[i].ID }))
	if err != nil {
		return err
	}
	tickets, err := set("ticket", idsOf(len(s.Tickets), func(i int) int64 { return s.Tickets[i].ID }))
	if err != nil {
		return err
	}
	if _, err := set("conversation", idsOf(len(s.Conversations), func(i int) int64 { return s.Conversations[i].ID })); err != nil {
		return err
	}
	categories, err := set("solution category", idsOf(len(s.SolutionCategory), func(i int) int64 { return s.SolutionCategory[i].ID }))
	if err != nil {
		return err
	}
	folders, err := set("solution folder", idsOf(len(s.SolutionFolders), func(i int) int64 { return s.SolutionFolders[i].ID }))
	if err != nil {
		return err
	}
	if _, err := set("solution article", idsOf(len(s.SolutionArticles), func(i int) int64 { return s.SolutionArticles[i].ID })); err != nil {
		return err
	}
	cannedFolders, err := set("canned response folder", idsOf(len(s.CannedFolders), func(i int) int64 { return s.CannedFolders[i].ID }))
	if err != nil {
		return err
	}
	if _, err := set("canned response", idsOf(len(s.CannedResponses), func(i int) int64 { return s.CannedResponses[i].ID })); err != nil {
		return err
	}
	if !agents[s.CurrentAgentID] {
		return fmt.Errorf("freshdesk scenario: current_agent_id %d is not a seeded agent", s.CurrentAgentID)
	}
	when := func(owner string, values ...string) error {
		for _, v := range values {
			if _, err := time.Parse(time.RFC3339, v); err != nil {
				return fmt.Errorf("freshdesk scenario: %s: %q is not RFC 3339", owner, v)
			}
		}
		return nil
	}
	for _, a := range s.Agents {
		if _, err := mail.ParseAddress(a.Email); err != nil {
			return fmt.Errorf("freshdesk scenario: agent %d email: %w", a.ID, err)
		}
		for _, g := range a.GroupIDs {
			if !groups[g] {
				return fmt.Errorf("freshdesk scenario: agent %d references unknown group %d", a.ID, g)
			}
		}
	}
	emails := map[string]bool{}
	for _, c := range s.Contacts {
		if _, err := mail.ParseAddress(c.Email); err != nil {
			return fmt.Errorf("freshdesk scenario: contact %d email: %w", c.ID, err)
		}
		if emails[strings.ToLower(c.Email)] {
			return fmt.Errorf("freshdesk scenario: duplicate contact email %s", c.Email)
		}
		emails[strings.ToLower(c.Email)] = true
		if c.CompanyID != 0 && !companies[c.CompanyID] {
			return fmt.Errorf("freshdesk scenario: contact %d references unknown company %d", c.ID, c.CompanyID)
		}
		if err := when(fmt.Sprintf("contact %d", c.ID), c.CreatedAt, c.UpdatedAt); err != nil {
			return err
		}
	}
	for _, t := range s.Tickets {
		owner := fmt.Sprintf("ticket %d", t.ID)
		if t.Status < 2 || t.Status > 5 || t.Priority < 1 || t.Priority > 4 {
			return fmt.Errorf("freshdesk scenario: %s status %d or priority %d is out of range", owner, t.Status, t.Priority)
		}
		if !contacts[t.RequesterID] {
			return fmt.Errorf("freshdesk scenario: %s references unknown requester %d", owner, t.RequesterID)
		}
		if t.ResponderID != 0 && !agents[t.ResponderID] {
			return fmt.Errorf("freshdesk scenario: %s references unknown agent %d", owner, t.ResponderID)
		}
		if t.GroupID != 0 && !groups[t.GroupID] {
			return fmt.Errorf("freshdesk scenario: %s references unknown group %d", owner, t.GroupID)
		}
		if t.CompanyID != 0 && !companies[t.CompanyID] {
			return fmt.Errorf("freshdesk scenario: %s references unknown company %d", owner, t.CompanyID)
		}
		if err := when(owner, t.CreatedAt, t.UpdatedAt); err != nil {
			return err
		}
	}
	for _, c := range s.Conversations {
		if !tickets[c.TicketID] {
			return fmt.Errorf("freshdesk scenario: conversation %d references unknown ticket %d", c.ID, c.TicketID)
		}
		if !agents[c.UserID] && !contacts[c.UserID] {
			return fmt.Errorf("freshdesk scenario: conversation %d references unknown user %d", c.ID, c.UserID)
		}
	}
	for _, f := range s.SolutionFolders {
		if !categories[f.CategoryID] {
			return fmt.Errorf("freshdesk scenario: folder %d references unknown category %d", f.ID, f.CategoryID)
		}
	}
	for _, a := range s.SolutionArticles {
		if !folders[a.FolderID] || !agents[a.AgentID] {
			return fmt.Errorf("freshdesk scenario: article %d references an unknown folder or agent", a.ID)
		}
	}
	for _, r := range s.CannedResponses {
		if !cannedFolders[r.FolderID] {
			return fmt.Errorf("freshdesk scenario: canned response %d references unknown folder %d", r.ID, r.FolderID)
		}
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("freshdesk scenario: initialize: %w", err)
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
	if _, err := tx.ExecContext(ctx, "INSERT INTO metadata(key, value) VALUES('domain', ?), ('current_agent_id', ?)", state.Domain, fmt.Sprint(state.CurrentAgentID)); err != nil {
		return err
	}
	st := store{tx}
	seq := 0
	put := func(kind string, id, parent int64, row any) error {
		seq++
		return st.put(ctx, kind, id, parent, seq, row)
	}
	for _, r := range state.Agents {
		if err := put(kindAgent, r.ID, 0, r); err != nil {
			return err
		}
	}
	for _, r := range state.Groups {
		if err := put(kindGroup, r.ID, 0, r); err != nil {
			return err
		}
	}
	for _, r := range state.Companies {
		if err := put(kindCompany, r.ID, 0, r); err != nil {
			return err
		}
	}
	for _, r := range state.Contacts {
		if err := put(kindContact, r.ID, 0, r); err != nil {
			return err
		}
	}
	for i, r := range state.TicketFields {
		if err := put(kindField, int64(i+1), 0, r); err != nil {
			return err
		}
	}
	for _, r := range state.Tickets {
		if err := put(kindTicket, r.ID, 0, r); err != nil {
			return err
		}
	}
	for _, r := range state.Conversations {
		if err := put(kindConversation, r.ID, r.TicketID, r); err != nil {
			return err
		}
	}
	for _, r := range state.SolutionCategory {
		if err := put(kindCategory, r.ID, 0, r); err != nil {
			return err
		}
	}
	for _, r := range state.SolutionFolders {
		if err := put(kindFolder, r.ID, r.CategoryID, r); err != nil {
			return err
		}
	}
	for _, r := range state.SolutionArticles {
		if err := put(kindArticle, r.ID, r.FolderID, r); err != nil {
			return err
		}
	}
	for _, r := range state.CannedFolders {
		if err := put(kindCannedFolder, r.ID, 0, r); err != nil {
			return err
		}
	}
	for _, r := range state.CannedResponses {
		if err := put(kindCanned, r.ID, r.FolderID, r); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	st := store{db}
	var state fixtureState
	domain, err := st.meta(ctx, "domain")
	if err != nil {
		return scenario.Document{}, err
	}
	current, err := st.meta(ctx, "current_agent_id")
	if err != nil {
		return scenario.Document{}, err
	}
	state.Domain = domain
	fmt.Sscan(current, &state.CurrentAgentID)
	steps := []func() error{
		func() (e error) { state.Agents, e = all[agent](ctx, st, kindAgent, "id"); return },
		func() (e error) { state.Groups, e = all[group](ctx, st, kindGroup, "id"); return },
		func() (e error) { state.Companies, e = all[company](ctx, st, kindCompany, "id"); return },
		func() (e error) { state.Contacts, e = all[contact](ctx, st, kindContact, "id"); return },
		func() (e error) { state.TicketFields, e = all[customField](ctx, st, kindField, "id"); return },
		func() (e error) { state.Tickets, e = all[ticket](ctx, st, kindTicket, "id"); return },
		func() (e error) {
			state.Conversations, e = all[conversationItem](ctx, st, kindConversation, "id")
			return
		},
		func() (e error) { state.SolutionCategory, e = all[category](ctx, st, kindCategory, "id"); return },
		func() (e error) { state.SolutionFolders, e = all[folder](ctx, st, kindFolder, "id"); return },
		func() (e error) { state.SolutionArticles, e = all[solutionArticle](ctx, st, kindArticle, "id"); return },
		func() (e error) { state.CannedFolders, e = all[cannedFolder](ctx, st, kindCannedFolder, "id"); return },
		func() (e error) { state.CannedResponses, e = all[cannedResponse](ctx, st, kindCanned, "id"); return },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return scenario.Document{}, fmt.Errorf("freshdesk scenario: dump: %w", err)
		}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{Contract: scenario.Contract, ContractVersion: 1, ID: metadata.ID,
		Resource: "freshdesk", ResourceVersion: resourceVersion, State: raw}, nil
}

func decodeState(raw []byte) (fixtureState, error) {
	var state fixtureState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("freshdesk scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("freshdesk scenario: state has trailing data")
	}
	return state, nil
}
