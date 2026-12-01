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
	// Activity, relationships and account settings are optional so older
	// scenarios keep their digest.
	Notes        []fixtureObject      `json:"notes,omitempty"`
	Tasks        []fixtureObject      `json:"tasks,omitempty"`
	Associations []fixtureAssociation `json:"associations,omitempty"`
	Owners       []fixtureOwner       `json:"owners,omitempty"`
	Pipelines    []fixturePipeline    `json:"pipelines,omitempty"`
}

type fixtureRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type fixtureAssociation struct {
	From fixtureRef `json:"from"`
	To   fixtureRef `json:"to"`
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
	CreatedAt string        `json:"createdAt,omitempty"`
	UpdatedAt string        `json:"updatedAt,omitempty"`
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
	CreatedAt    string         `json:"createdAt,omitempty"`
	Stages       []fixtureStage `json:"stages"`
}

// objectSets lists every object kind the objects table holds, in dump order.
func (state fixtureState) objectSets() []struct {
	kind    string
	objects []fixtureObject
} {
	return []struct {
		kind    string
		objects []fixtureObject
	}{
		{"contacts", state.Contacts},
		{"companies", state.Companies},
		{"deals", state.Deals},
		{"tickets", state.Tickets},
		{"notes", state.Notes},
		{"tasks", state.Tasks},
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
	for _, item := range state.objectSets() {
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
	pairs := map[string]struct{}{}
	for i, association := range state.Associations {
		for _, end := range []fixtureRef{association.From, association.To} {
			if _, ok := seen[end.Type+"/"+end.ID]; !ok {
				return fmt.Errorf("hubspot scenario: associations[%d] names missing %s %q", i, end.Type, end.ID)
			}
		}
		if association.From == association.To {
			return fmt.Errorf("hubspot scenario: associations[%d] associates an object with itself", i)
		}
		key, reverse := pairKey(association.From, association.To), pairKey(association.To, association.From)
		if _, dup := pairs[key]; dup {
			return fmt.Errorf("hubspot scenario: associations[%d] is declared twice", i)
		}
		if _, dup := pairs[reverse]; dup {
			return fmt.Errorf("hubspot scenario: associations[%d] is declared twice", i)
		}
		pairs[key] = struct{}{}
	}
	owners := map[string]struct{}{}
	for i, owner := range state.Owners {
		if _, dup := owners[owner.ID]; dup {
			return fmt.Errorf("hubspot scenario: owners[%d] duplicates id %q", i, owner.ID)
		}
		owners[owner.ID] = struct{}{}
	}
	for _, item := range state.objectSets() {
		for _, object := range item.objects {
			if ownerID := object.Properties["hubspot_owner_id"]; ownerID != "" && len(state.Owners) > 0 {
				if _, ok := owners[ownerID]; !ok {
					return fmt.Errorf("hubspot scenario: %s %q names missing owner %q", item.kind, object.ID, ownerID)
				}
			}
		}
	}
	pipelines := map[string]struct{}{}
	for i, pipeline := range state.Pipelines {
		key := pipeline.ObjectType + "/" + pipeline.ID
		if _, dup := pipelines[key]; dup {
			return fmt.Errorf("hubspot scenario: pipelines[%d] duplicates %s pipeline %q", i, pipeline.ObjectType, pipeline.ID)
		}
		pipelines[key] = struct{}{}
		stages := map[string]struct{}{}
		for _, stage := range pipeline.Stages {
			if _, dup := stages[stage.ID]; dup {
				return fmt.Errorf("hubspot scenario: pipeline %q repeats stage %q", pipeline.ID, stage.ID)
			}
			stages[stage.ID] = struct{}{}
		}
	}
	return nil
}

func pairKey(from, to fixtureRef) string {
	return from.Type + "/" + from.ID + ">" + to.Type + "/" + to.ID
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
	for _, table := range []string{"objects", "associations", "owners", "pipelines"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("hubspot scenario: clear %s: %w", table, err)
		}
	}
	for _, item := range state.objectSets() {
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
	for _, association := range state.Associations {
		if _, err := tx.ExecContext(ctx, `INSERT INTO associations(from_type, from_id, to_type, to_id) VALUES(?, ?, ?, ?)`,
			association.From.Type, association.From.ID, association.To.Type, association.To.ID); err != nil {
			return fmt.Errorf("hubspot scenario: insert association: %w", err)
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
		createdAt := defaultTime(owner.CreatedAt)
		updatedAt := createdAt
		if owner.UpdatedAt != "" {
			updatedAt = owner.UpdatedAt
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO owners(id, email, first_name, last_name, user_id, teams, archived, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, owner.ID, owner.Email, owner.FirstName, owner.LastName, owner.UserID,
			string(rawTeams), boolInt(owner.Archived), createdAt, updatedAt); err != nil {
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
			string(rawStages), defaultTime(pipeline.CreatedAt)); err != nil {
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
		FROM objects ORDER BY object_type, id`)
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
		default:
			return scenario.Document{}, fmt.Errorf("hubspot scenario: unknown object type %q", objectType)
		}
	}
	if err := rows.Err(); err != nil {
		return scenario.Document{}, err
	}
	if err := dumpRelations(ctx, db, &state); err != nil {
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

// dumpRelations reads associations, owners and pipelines back in the order
// Load wrote them, so a load/dump round trip keeps the scenario digest.
func dumpRelations(ctx context.Context, db *sql.DB, state *fixtureState) error {
	rows, err := db.QueryContext(ctx, `SELECT from_type, from_id, to_type, to_id FROM associations ORDER BY rowid`)
	if err != nil {
		return fmt.Errorf("hubspot scenario: dump associations: %w", err)
	}
	for rows.Next() {
		var association fixtureAssociation
		if err := rows.Scan(&association.From.Type, &association.From.ID, &association.To.Type, &association.To.ID); err != nil {
			rows.Close()
			return err
		}
		state.Associations = append(state.Associations, association)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = db.QueryContext(ctx, `SELECT id, email, first_name, last_name, user_id, teams, archived, created_at, updated_at FROM owners ORDER BY rowid`)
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
