package hubspot

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/dumbmachine/fabricate/scenario"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed schema.sql
var schemaSQL string

//go:embed scenario.schema.json
var scenarioSchema []byte

//go:embed scenarios/*.json
var builtInScenarios embed.FS

var compiledScenarioSchema = func() *jsonschema.Schema {
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(scenarioSchema))
	if err != nil {
		panic(fmt.Sprintf("hubspot: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("hubspot-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("hubspot: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("hubspot-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("hubspot: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

type scenarioCodec struct{}

type fixtureState struct {
	Contacts  []fixtureObject `json:"contacts"`
	Companies []fixtureObject `json:"companies"`
	Deals     []fixtureObject `json:"deals"`
	Tickets   []fixtureObject `json:"tickets"`
	Notes     []fixtureObject `json:"notes,omitempty"`
	Tasks     []fixtureObject `json:"tasks,omitempty"`
	Meetings  []fixtureObject `json:"meetings,omitempty"`
	Calls     []fixtureObject `json:"calls,omitempty"`
	Emails    []fixtureObject `json:"emails,omitempty"`
	// Associations link two objects; reads are symmetric.
	Associations []fixtureAssociation `json:"associations,omitempty"`
	// Owners and deal/ticket pipelines (activity.go) are optional too.
	Owners    []fixtureOwner    `json:"owners,omitempty"`
	Pipelines []fixturePipeline `json:"pipelines,omitempty"`
}

type fixtureTeam struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Primary bool   `json:"primary,omitempty"`
}

type fixtureOwner struct {
	ID        string        `json:"id"`
	Email     string        `json:"email"`
	FirstName string        `json:"firstName"`
	LastName  string        `json:"lastName"`
	UserID    int32         `json:"userId"`
	Teams     []fixtureTeam `json:"teams,omitempty"`
	Archived  bool          `json:"archived,omitempty"`
	CreatedAt string        `json:"createdAt"`
	UpdatedAt string        `json:"updatedAt"`
}

type fixtureStage struct {
	ID           string            `json:"id"`
	Label        string            `json:"label"`
	DisplayOrder int32             `json:"displayOrder,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

type fixturePipeline struct {
	ObjectType   string         `json:"objectType"`
	ID           string         `json:"id"`
	Label        string         `json:"label"`
	DisplayOrder int32          `json:"displayOrder,omitempty"`
	CreatedAt    string         `json:"createdAt"`
	Stages       []fixtureStage `json:"stages"`
}

type fixtureAssociation struct {
	FromType string `json:"fromType"`
	FromID   string `json:"fromId"`
	ToType   string `json:"toType"`
	ToID     string `json:"toId"`
}

// objectGroups lists every object collection in a fixed order.
func (state fixtureState) objectGroups() []struct {
	kind    string
	objects []fixtureObject
} {
	return []struct {
		kind    string
		objects []fixtureObject
	}{
		{"contacts", state.Contacts}, {"companies", state.Companies},
		{"deals", state.Deals}, {"tickets", state.Tickets},
		{"notes", state.Notes}, {"tasks", state.Tasks}, {"meetings", state.Meetings},
		{"calls", state.Calls}, {"emails", state.Emails},
	}
}

type fixtureObject struct {
	ID         string            `json:"id"`
	Properties map[string]string `json:"properties"`
	Archived   bool              `json:"archived,omitempty"`
	CreatedAt  string            `json:"createdAt,omitempty"`
	UpdatedAt  string            `json:"updatedAt,omitempty"`
}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "hubspot" || doc.ResourceVersion != "v3" {
		return fmt.Errorf("hubspot scenario: expected resource hubspot v3, got %s %s", doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("hubspot scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("hubspot scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	seen := map[string]struct{}{}
	for _, item := range state.objectGroups() {
		for i, object := range item.objects {
			if object.ID == "" || object.Properties == nil {
				return fmt.Errorf("hubspot scenario: %s[%d] requires id and properties", item.kind, i)
			}
			key := item.kind + "/" + object.ID
			if _, exists := seen[key]; exists {
				return fmt.Errorf("hubspot scenario: duplicate %s id %q", item.kind, object.ID)
			}
			seen[key] = struct{}{}
		}
	}
	for i, a := range state.Associations {
		for _, end := range []struct{ t, id string }{{a.FromType, a.FromID}, {a.ToType, a.ToID}} {
			if _, ok := seen[end.t+"/"+end.id]; !ok {
				return fmt.Errorf("hubspot scenario: associations[%d] references unknown %s %q", i, end.t, end.id)
			}
		}
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("hubspot scenario: initialize: %w", err)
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
		return fmt.Errorf("hubspot scenario: begin load: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM objects"); err != nil {
		return fmt.Errorf("hubspot scenario: clear objects: %w", err)
	}
	for _, item := range state.objectGroups() {
		for _, object := range item.objects {
			raw, err := json.Marshal(object.Properties)
			if err != nil {
				return err
			}
			createdAt := defaultTime(object.CreatedAt)
			updatedAt := defaultTime(object.UpdatedAt)
			if object.UpdatedAt == "" {
				updatedAt = createdAt
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO objects(object_type, id, properties, archived, created_at, updated_at)
				VALUES(?, ?, ?, ?, ?, ?)`, item.kind, object.ID, string(raw), boolInt(object.Archived), createdAt, updatedAt); err != nil {
				return fmt.Errorf("hubspot scenario: insert %s %s: %w", item.kind, object.ID, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM associations"); err != nil {
		return fmt.Errorf("hubspot scenario: clear associations: %w", err)
	}
	for _, a := range state.Associations {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO associations(from_type, from_id, to_type, to_id) VALUES(?,?,?,?)`,
			a.FromType, a.FromID, a.ToType, a.ToID); err != nil {
			return fmt.Errorf("hubspot scenario: insert association: %w", err)
		}
	}
	for _, table := range []string{"owners", "pipelines"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("hubspot scenario: clear %s: %w", table, err)
		}
	}
	for _, owner := range state.Owners {
		teams := owner.Teams
		if teams == nil {
			teams = []fixtureTeam{}
		}
		rawTeams, err := json.Marshal(teams)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO owners(id, email, first_name, last_name, user_id, teams, archived, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, owner.ID, owner.Email, owner.FirstName, owner.LastName, owner.UserID,
			string(rawTeams), boolInt(owner.Archived), owner.CreatedAt, owner.UpdatedAt); err != nil {
			return fmt.Errorf("hubspot scenario: insert owner %s: %w", owner.ID, err)
		}
	}
	for _, pipeline := range state.Pipelines {
		rawStages, err := json.Marshal(pipeline.Stages)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO pipelines(object_type, id, label, display_order, stages, created_at)
			VALUES(?, ?, ?, ?, ?, ?)`, pipeline.ObjectType, pipeline.ID, pipeline.Label, pipeline.DisplayOrder,
			string(rawStages), pipeline.CreatedAt); err != nil {
			return fmt.Errorf("hubspot scenario: insert pipeline %s: %w", pipeline.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("hubspot scenario: commit load: %w", err)
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	state := fixtureState{
		Contacts: []fixtureObject{}, Companies: []fixtureObject{},
		Deals: []fixtureObject{}, Tickets: []fixtureObject{},
	}
	rows, err := db.QueryContext(ctx, `SELECT object_type, id, properties, archived, created_at, updated_at
		FROM objects ORDER BY object_type, CAST(id AS INTEGER), id`)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("hubspot scenario: dump objects: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var objectType, id, raw, createdAt, updatedAt string
		var archived int
		if err := rows.Scan(&objectType, &id, &raw, &archived, &createdAt, &updatedAt); err != nil {
			return scenario.Document{}, err
		}
		object := fixtureObject{ID: id, CreatedAt: createdAt, UpdatedAt: updatedAt, Archived: archived != 0}
		if err := json.Unmarshal([]byte(raw), &object.Properties); err != nil {
			return scenario.Document{}, err
		}
		if object.Properties == nil {
			object.Properties = map[string]string{}
		}
		switch objectType {
		case "contacts":
			state.Contacts = append(state.Contacts, object)
		case "companies":
			state.Companies = append(state.Companies, object)
		case "deals":
			state.Deals = append(state.Deals, object)
		case "tickets":
			state.Tickets = append(state.Tickets, object)
		case "notes":
			state.Notes = append(state.Notes, object)
		case "tasks":
			state.Tasks = append(state.Tasks, object)
		case "meetings":
			state.Meetings = append(state.Meetings, object)
		case "calls":
			state.Calls = append(state.Calls, object)
		case "emails":
			state.Emails = append(state.Emails, object)
		default:
			return scenario.Document{}, fmt.Errorf("hubspot scenario: unknown object type %q", objectType)
		}
	}
	if err := rows.Err(); err != nil {
		return scenario.Document{}, err
	}
	assocRows, err := db.QueryContext(ctx, `SELECT from_type, from_id, to_type, to_id FROM associations ORDER BY from_type, CAST(from_id AS INTEGER), from_id, to_type, CAST(to_id AS INTEGER), to_id`)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("hubspot scenario: dump associations: %w", err)
	}
	defer assocRows.Close()
	for assocRows.Next() {
		var a fixtureAssociation
		if err := assocRows.Scan(&a.FromType, &a.FromID, &a.ToType, &a.ToID); err != nil {
			return scenario.Document{}, err
		}
		state.Associations = append(state.Associations, a)
	}
	if err := assocRows.Err(); err != nil {
		return scenario.Document{}, err
	}
	if err := dumpOwnersAndPipelines(ctx, db, &state); err != nil {
		return scenario.Document{}, err
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{
		Contract: ContractName(), ContractVersion: 1, ID: metadata.ID,
		Resource: "hubspot", ResourceVersion: "v3", State: raw,
	}, nil
}

func decodeState(raw []byte) (fixtureState, error) {
	var state fixtureState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("hubspot scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("hubspot scenario: state has trailing data")
	}
	if state.Contacts == nil || state.Companies == nil || state.Deals == nil || state.Tickets == nil {
		return fixtureState{}, fmt.Errorf("hubspot scenario: contacts, companies, deals, and tickets are required arrays")
	}
	return state, nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func defaultTime(value string) string {
	if strings.TrimSpace(value) == "" {
		return "2026-08-01T00:00:00Z"
	}
	return value
}

func ContractName() string { return scenario.Contract }

// dumpOwnersAndPipelines reads owners and pipelines back in load order.
func dumpOwnersAndPipelines(ctx context.Context, db *sql.DB, state *fixtureState) error {
	rows, err := db.QueryContext(ctx, `SELECT id, email, first_name, last_name, user_id, teams, archived, created_at, updated_at FROM owners ORDER BY rowid`)
	if err != nil {
		return fmt.Errorf("hubspot scenario: dump owners: %w", err)
	}
	for rows.Next() {
		var owner fixtureOwner
		var teams string
		var archived int
		if err := rows.Scan(&owner.ID, &owner.Email, &owner.FirstName, &owner.LastName, &owner.UserID, &teams, &archived, &owner.CreatedAt, &owner.UpdatedAt); err != nil {
			rows.Close()
			return err
		}
		owner.Archived = archived != 0
		if err := json.Unmarshal([]byte(teams), &owner.Teams); err != nil {
			rows.Close()
			return err
		}
		if len(owner.Teams) == 0 {
			owner.Teams = nil
		}
		state.Owners = append(state.Owners, owner)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = db.QueryContext(ctx, `SELECT object_type, id, label, display_order, stages, created_at FROM pipelines ORDER BY rowid`)
	if err != nil {
		return fmt.Errorf("hubspot scenario: dump pipelines: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var pipeline fixturePipeline
		var stages string
		if err := rows.Scan(&pipeline.ObjectType, &pipeline.ID, &pipeline.Label, &pipeline.DisplayOrder, &stages, &pipeline.CreatedAt); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(stages), &pipeline.Stages); err != nil {
			return err
		}
		state.Pipelines = append(state.Pipelines, pipeline)
	}
	return rows.Err()
}
