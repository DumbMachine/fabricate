package zohodesk

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/mail"
	"strconv"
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

const resourceVersion = "v1"

var compiledScenarioSchema = func() *jsonschema.Schema {
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(scenarioSchema))
	if err != nil {
		panic(fmt.Sprintf("zohodesk: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("zohodesk-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("zohodesk: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("zohodesk-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("zohodesk: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

// Scenario rows use Zoho Desk's own camelCase names. Ids are the numeric
// strings Zoho issues. Zero values are omitted so load+dump is exact.
type fixtureState struct {
	OrgID             string            `json:"orgId"`
	OrgName           string            `json:"orgName"`
	PortalName        string            `json:"portalName"`
	CurrentAgentID    string            `json:"currentAgentId"`
	Departments       []department      `json:"departments"`
	Agents            []agent           `json:"agents"`
	Accounts          []account         `json:"accounts"`
	Contacts          []contact         `json:"contacts"`
	Tickets           []ticket          `json:"tickets"`
	Threads           []thread          `json:"threads"`
	Comments          []comment         `json:"comments"`
	ArticleCategories []articleCategory `json:"articleCategories"`
	Articles          []article         `json:"articles"`
}

type department struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	CreatedTime string `json:"createdTime"`
}

type agent struct {
	ID            string   `json:"id"`
	FirstName     string   `json:"firstName"`
	LastName      string   `json:"lastName"`
	EmailID       string   `json:"emailId"`
	RoleName      string   `json:"roleName,omitempty"`
	DepartmentIDs []string `json:"departmentIds,omitempty"`
	CreatedTime   string   `json:"createdTime"`
}

type account struct {
	ID           string         `json:"id"`
	AccountName  string         `json:"accountName"`
	Website      string         `json:"website,omitempty"`
	Industry     string         `json:"industry,omitempty"`
	Description  string         `json:"description,omitempty"`
	CustomFields map[string]any `json:"cf,omitempty"`
	CreatedTime  string         `json:"createdTime"`
	ModifiedTime string         `json:"modifiedTime"`
}

type contact struct {
	ID           string         `json:"id"`
	FirstName    string         `json:"firstName,omitempty"`
	LastName     string         `json:"lastName"`
	Email        string         `json:"email"`
	Phone        string         `json:"phone,omitempty"`
	AccountID    string         `json:"accountId,omitempty"`
	Description  string         `json:"description,omitempty"`
	CustomFields map[string]any `json:"cf,omitempty"`
	CreatedTime  string         `json:"createdTime"`
	ModifiedTime string         `json:"modifiedTime"`
}

type ticket struct {
	ID             string         `json:"id"`
	TicketNumber   string         `json:"ticketNumber"`
	Subject        string         `json:"subject"`
	Description    string         `json:"description,omitempty"`
	Status         string         `json:"status"`
	Priority       string         `json:"priority,omitempty"`
	Channel        string         `json:"channel"`
	Category       string         `json:"category,omitempty"`
	SubCategory    string         `json:"subCategory,omitempty"`
	Classification string         `json:"classification,omitempty"`
	DepartmentID   string         `json:"departmentId"`
	ContactID      string         `json:"contactId"`
	AccountID      string         `json:"accountId,omitempty"`
	AssigneeID     string         `json:"assigneeId,omitempty"`
	Email          string         `json:"email,omitempty"`
	Phone          string         `json:"phone,omitempty"`
	Language       string         `json:"language,omitempty"`
	Tags           []string       `json:"tags,omitempty"`
	CustomFields   map[string]any `json:"cf,omitempty"`
	DueDate        string         `json:"dueDate,omitempty"`
	ClosedTime     string         `json:"closedTime,omitempty"`
	CreatedTime    string         `json:"createdTime"`
	ModifiedTime   string         `json:"modifiedTime"`
}

type thread struct {
	ID          string `json:"id"`
	TicketID    string `json:"ticketId"`
	Direction   string `json:"direction"`
	Channel     string `json:"channel"`
	AuthorType  string `json:"authorType"`
	AuthorID    string `json:"authorId"`
	FromEmail   string `json:"fromEmailAddress,omitempty"`
	To          string `json:"to,omitempty"`
	Content     string `json:"content"`
	ContentType string `json:"contentType,omitempty"`
	Description bool   `json:"isDescriptionThread,omitempty"`
	Private     bool   `json:"isPrivate,omitempty"`
	CreatedTime string `json:"createdTime"`
}

type comment struct {
	ID            string `json:"id"`
	TicketID      string `json:"ticketId"`
	CommenterID   string `json:"commenterId"`
	Content       string `json:"content"`
	ContentType   string `json:"contentType,omitempty"`
	Public        bool   `json:"isPublic,omitempty"`
	CommentedTime string `json:"commentedTime"`
}

type articleCategory struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type article struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Answer       string   `json:"answer"`
	Summary      string   `json:"summary,omitempty"`
	CategoryID   string   `json:"categoryId"`
	DepartmentID string   `json:"departmentId,omitempty"`
	Status       string   `json:"status"`
	Permission   string   `json:"permission,omitempty"`
	Permalink    string   `json:"permalink"`
	Tags         []string `json:"tags,omitempty"`
	AuthorID     string   `json:"authorId"`
	CreatedTime  string   `json:"createdTime"`
	ModifiedTime string   `json:"modifiedTime"`
}

var (
	ticketChannels = map[string]bool{"Email": true, "Web": true, "Phone": true, "Chat": true, "Twitter": true, "Facebook": true, "Forums": true, "Feedback Widget": true}
	ticketPriority = map[string]bool{"High": true, "Medium": true, "Low": true}
)

type scenarioCodec struct{}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "zohodesk" || doc.ResourceVersion != resourceVersion {
		return fmt.Errorf("zohodesk scenario: expected resource zohodesk %s, got %s %s", resourceVersion, doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("zohodesk scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("zohodesk scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	return validateState(state)
}

func validateState(s fixtureState) error {
	set := func(kind string, ids []string) (map[string]bool, error) {
		seen := map[string]bool{}
		for _, id := range ids {
			if _, err := strconv.ParseUint(id, 10, 64); err != nil {
				return nil, fmt.Errorf("zohodesk scenario: %s id %q must be a numeric string", kind, id)
			}
			if seen[id] {
				return nil, fmt.Errorf("zohodesk scenario: duplicate %s id %s", kind, id)
			}
			seen[id] = true
		}
		return seen, nil
	}
	ids := func(n int, at func(int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = at(i)
		}
		return out
	}
	departments, err := set("department", ids(len(s.Departments), func(i int) string { return s.Departments[i].ID }))
	if err != nil {
		return err
	}
	agents, err := set("agent", ids(len(s.Agents), func(i int) string { return s.Agents[i].ID }))
	if err != nil {
		return err
	}
	accounts, err := set("account", ids(len(s.Accounts), func(i int) string { return s.Accounts[i].ID }))
	if err != nil {
		return err
	}
	contacts, err := set("contact", ids(len(s.Contacts), func(i int) string { return s.Contacts[i].ID }))
	if err != nil {
		return err
	}
	tickets, err := set("ticket", ids(len(s.Tickets), func(i int) string { return s.Tickets[i].ID }))
	if err != nil {
		return err
	}
	if _, err := set("thread", ids(len(s.Threads), func(i int) string { return s.Threads[i].ID })); err != nil {
		return err
	}
	if _, err := set("comment", ids(len(s.Comments), func(i int) string { return s.Comments[i].ID })); err != nil {
		return err
	}
	categories, err := set("article category", ids(len(s.ArticleCategories), func(i int) string { return s.ArticleCategories[i].ID }))
	if err != nil {
		return err
	}
	if _, err := set("article", ids(len(s.Articles), func(i int) string { return s.Articles[i].ID })); err != nil {
		return err
	}
	if !agents[s.CurrentAgentID] {
		return fmt.Errorf("zohodesk scenario: currentAgentId %q is not a seeded agent", s.CurrentAgentID)
	}
	times := func(owner string, values ...string) error {
		for _, value := range values {
			if value == "" {
				continue
			}
			if _, err := time.Parse(time.RFC3339, value); err != nil {
				return fmt.Errorf("zohodesk scenario: %s: timestamp %q is not RFC 3339", owner, value)
			}
		}
		return nil
	}
	for _, a := range s.Agents {
		if _, err := mail.ParseAddress(a.EmailID); err != nil {
			return fmt.Errorf("zohodesk scenario: agent %s emailId: %w", a.ID, err)
		}
		for _, d := range a.DepartmentIDs {
			if !departments[d] {
				return fmt.Errorf("zohodesk scenario: agent %s references unknown department %s", a.ID, d)
			}
		}
	}
	emails := map[string]bool{}
	for _, c := range s.Contacts {
		if _, err := mail.ParseAddress(c.Email); err != nil {
			return fmt.Errorf("zohodesk scenario: contact %s email: %w", c.ID, err)
		}
		if emails[lower(c.Email)] {
			return fmt.Errorf("zohodesk scenario: duplicate contact email %q", c.Email)
		}
		emails[lower(c.Email)] = true
		if c.AccountID != "" && !accounts[c.AccountID] {
			return fmt.Errorf("zohodesk scenario: contact %s references unknown account %s", c.ID, c.AccountID)
		}
		if err := times("contact "+c.ID, c.CreatedTime, c.ModifiedTime); err != nil {
			return err
		}
	}
	numbers := map[string]bool{}
	for _, t := range s.Tickets {
		owner := "ticket " + t.ID
		if numbers[t.TicketNumber] {
			return fmt.Errorf("zohodesk scenario: duplicate ticketNumber %s", t.TicketNumber)
		}
		numbers[t.TicketNumber] = true
		if !departments[t.DepartmentID] {
			return fmt.Errorf("zohodesk scenario: %s references unknown department %s", owner, t.DepartmentID)
		}
		if !contacts[t.ContactID] {
			return fmt.Errorf("zohodesk scenario: %s references unknown contact %s", owner, t.ContactID)
		}
		if t.AccountID != "" && !accounts[t.AccountID] {
			return fmt.Errorf("zohodesk scenario: %s references unknown account %s", owner, t.AccountID)
		}
		if t.AssigneeID != "" && !agents[t.AssigneeID] {
			return fmt.Errorf("zohodesk scenario: %s references unknown agent %s", owner, t.AssigneeID)
		}
		if !ticketChannels[t.Channel] {
			return fmt.Errorf("zohodesk scenario: %s channel %q is invalid", owner, t.Channel)
		}
		if t.Priority != "" && !ticketPriority[t.Priority] {
			return fmt.Errorf("zohodesk scenario: %s priority %q is invalid", owner, t.Priority)
		}
		if err := times(owner, t.CreatedTime, t.ModifiedTime, t.DueDate, t.ClosedTime); err != nil {
			return err
		}
	}
	for _, th := range s.Threads {
		if !tickets[th.TicketID] {
			return fmt.Errorf("zohodesk scenario: thread %s references unknown ticket %s", th.ID, th.TicketID)
		}
		known := (th.AuthorType == "AGENT" && agents[th.AuthorID]) || (th.AuthorType == "END_USER" && contacts[th.AuthorID])
		if !known {
			return fmt.Errorf("zohodesk scenario: thread %s author %s %s is not seeded", th.ID, th.AuthorType, th.AuthorID)
		}
		if err := times("thread "+th.ID, th.CreatedTime); err != nil {
			return err
		}
	}
	for _, c := range s.Comments {
		if !tickets[c.TicketID] {
			return fmt.Errorf("zohodesk scenario: comment %s references unknown ticket %s", c.ID, c.TicketID)
		}
		if !agents[c.CommenterID] {
			return fmt.Errorf("zohodesk scenario: comment %s references unknown agent %s", c.ID, c.CommenterID)
		}
	}
	for _, a := range s.Articles {
		if !categories[a.CategoryID] {
			return fmt.Errorf("zohodesk scenario: article %s references unknown category %s", a.ID, a.CategoryID)
		}
		if !agents[a.AuthorID] {
			return fmt.Errorf("zohodesk scenario: article %s references unknown author %s", a.ID, a.AuthorID)
		}
		if a.DepartmentID != "" && !departments[a.DepartmentID] {
			return fmt.Errorf("zohodesk scenario: article %s references unknown department %s", a.ID, a.DepartmentID)
		}
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("zohodesk scenario: initialize: %w", err)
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
		return fmt.Errorf("zohodesk scenario: begin load: %w", err)
	}
	defer tx.Rollback()
	for _, table := range []string{"articles", "article_categories", "comments", "threads", "tickets", "contacts", "accounts", "agents", "departments", "metadata"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("zohodesk scenario: clear %s: %w", table, err)
		}
	}
	for key, value := range map[string]string{"orgId": state.OrgID, "orgName": state.OrgName, "portalName": state.PortalName, "currentAgentId": state.CurrentAgentID} {
		if _, err := tx.ExecContext(ctx, "INSERT INTO metadata(key, value) VALUES(?, ?)", key, value); err != nil {
			return err
		}
	}
	st := store{tx}
	for _, d := range state.Departments {
		if err := st.putDepartment(ctx, d); err != nil {
			return err
		}
	}
	for _, a := range state.Agents {
		if err := st.putAgent(ctx, a); err != nil {
			return err
		}
	}
	for _, a := range state.Accounts {
		if err := st.putAccount(ctx, a); err != nil {
			return err
		}
	}
	for _, c := range state.Contacts {
		if err := st.putContact(ctx, c); err != nil {
			return err
		}
	}
	for _, t := range state.Tickets {
		if err := st.putTicket(ctx, t); err != nil {
			return err
		}
	}
	for _, th := range state.Threads {
		if err := st.putThread(ctx, th); err != nil {
			return err
		}
	}
	for _, c := range state.Comments {
		if err := st.putComment(ctx, c); err != nil {
			return err
		}
	}
	for _, c := range state.ArticleCategories {
		if err := st.putCategory(ctx, c); err != nil {
			return err
		}
	}
	for _, a := range state.Articles {
		if err := st.putArticle(ctx, a); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("zohodesk scenario: commit load: %w", err)
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	st := store{db}
	var state fixtureState
	meta, err := st.metadata(ctx)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("zohodesk scenario: dump metadata: %w", err)
	}
	state.OrgID, state.OrgName, state.PortalName, state.CurrentAgentID = meta["orgId"], meta["orgName"], meta["portalName"], meta["currentAgentId"]
	order := "ORDER BY CAST(id AS INTEGER)"
	steps := []func() error{
		func() (e error) { state.Departments, e = rows[department](ctx, st, "departments", order); return },
		func() (e error) { state.Agents, e = rows[agent](ctx, st, "agents", order); return },
		func() (e error) { state.Accounts, e = rows[account](ctx, st, "accounts", order); return },
		func() (e error) { state.Contacts, e = rows[contact](ctx, st, "contacts", order); return },
		func() (e error) { state.Tickets, e = rows[ticket](ctx, st, "tickets", order); return },
		func() (e error) { state.Threads, e = rows[thread](ctx, st, "threads", order); return },
		func() (e error) { state.Comments, e = rows[comment](ctx, st, "comments", order); return },
		func() (e error) {
			state.ArticleCategories, e = rows[articleCategory](ctx, st, "article_categories", order)
			return
		},
		func() (e error) { state.Articles, e = rows[article](ctx, st, "articles", order); return },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return scenario.Document{}, fmt.Errorf("zohodesk scenario: dump: %w", err)
		}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{
		Contract: scenario.Contract, ContractVersion: 1, ID: metadata.ID,
		Resource: "zohodesk", ResourceVersion: resourceVersion, State: raw,
	}, nil
}

func decodeState(raw []byte) (fixtureState, error) {
	var state fixtureState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("zohodesk scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("zohodesk scenario: state has trailing data")
	}
	return state, nil
}
