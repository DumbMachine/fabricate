package highlevel

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io"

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
		panic(fmt.Sprintf("highlevel: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("highlevel-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("highlevel: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("highlevel-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("highlevel: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

type scenarioCodec struct{}

type fixtureLocation struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
}

type fixtureState struct {
	Location      fixtureLocation  `json:"location"`
	Contacts      []map[string]any `json:"contacts"`
	Conversations []map[string]any `json:"conversations"`
	Messages      []map[string]any `json:"messages"`
	Pipelines     []map[string]any `json:"pipelines"`
	Opportunities []map[string]any `json:"opportunities"`
	Calendars     []map[string]any `json:"calendars"`
	Events        []map[string]any `json:"events"`
}

// kinds lists every record collection in dump order.
func (state *fixtureState) kinds() []struct {
	kind  string
	items *[]map[string]any
} {
	return []struct {
		kind  string
		items *[]map[string]any
	}{
		{"contacts", &state.Contacts},
		{"conversations", &state.Conversations},
		{"messages", &state.Messages},
		{"pipelines", &state.Pipelines},
		{"opportunities", &state.Opportunities},
		{"calendars", &state.Calendars},
		{"events", &state.Events},
	}
}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "highlevel" || doc.ResourceVersion != "2021-07-28" {
		return fmt.Errorf("highlevel scenario: expected resource highlevel 2021-07-28, got %s %s", doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("highlevel scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("highlevel scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	ids := map[string]map[string]map[string]any{}
	for _, collection := range state.kinds() {
		ids[collection.kind] = map[string]map[string]any{}
		for i, item := range *collection.items {
			id := str(item, "id")
			if _, dup := ids[collection.kind][id]; dup {
				return fmt.Errorf("highlevel scenario: %s[%d] repeats id %q", collection.kind, i, id)
			}
			ids[collection.kind][id] = item
		}
	}
	refs := []struct{ kind, field, target string }{
		{"conversations", "contactId", "contacts"},
		{"messages", "conversationId", "conversations"},
		{"opportunities", "contactId", "contacts"},
		{"opportunities", "pipelineId", "pipelines"},
		{"events", "contactId", "contacts"},
		{"events", "calendarId", "calendars"},
	}
	for _, ref := range refs {
		for id, item := range ids[ref.kind] {
			if _, ok := ids[ref.target][str(item, ref.field)]; !ok {
				return fmt.Errorf("highlevel scenario: %s %q names missing %s %q", ref.kind, id, ref.field, str(item, ref.field))
			}
		}
	}
	for id, opportunity := range ids["opportunities"] {
		if !pipelineHasStage(ids["pipelines"][str(opportunity, "pipelineId")], str(opportunity, "pipelineStageId")) {
			return fmt.Errorf("highlevel scenario: opportunity %q is in a stage its pipeline does not have", id)
		}
	}
	return nil
}

func pipelineHasStage(pipeline map[string]any, stageID string) bool {
	stages, _ := pipeline["stages"].([]any)
	for _, raw := range stages {
		if stage, _ := raw.(map[string]any); str(stage, "id") == stageID {
			return true
		}
	}
	return false
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("highlevel scenario: initialize: %w", err)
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
		return fmt.Errorf("highlevel scenario: begin load: %w", err)
	}
	defer tx.Rollback()
	for _, table := range []string{"location", "records"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("highlevel scenario: clear %s: %w", table, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO location(id, name, timezone) VALUES(?, ?, ?)`,
		state.Location.ID, state.Location.Name, state.Location.Timezone); err != nil {
		return fmt.Errorf("highlevel scenario: insert location: %w", err)
	}
	for _, collection := range state.kinds() {
		for _, item := range *collection.items {
			raw, err := json.Marshal(item)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO records(kind, id, body) VALUES(?, ?, ?)`, collection.kind, str(item, "id"), string(raw)); err != nil {
				return fmt.Errorf("highlevel scenario: insert %s: %w", collection.kind, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("highlevel scenario: commit load: %w", err)
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	var state fixtureState
	if err := db.QueryRowContext(ctx, `SELECT id, name, timezone FROM location`).Scan(&state.Location.ID, &state.Location.Name, &state.Location.Timezone); err != nil {
		return scenario.Document{}, fmt.Errorf("highlevel scenario: dump location: %w", err)
	}
	for _, collection := range state.kinds() {
		items, err := listRecords(ctx, db, collection.kind)
		if err != nil {
			return scenario.Document{}, fmt.Errorf("highlevel scenario: dump %s: %w", collection.kind, err)
		}
		*collection.items = items
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{
		Contract: scenario.Contract, ContractVersion: 1, ID: metadata.ID,
		Resource: "highlevel", ResourceVersion: "2021-07-28", State: raw,
	}, nil
}

func listRecords(ctx context.Context, db *sql.DB, kind string) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, `SELECT body FROM records WHERE kind=? ORDER BY rowid`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		item := map[string]any{}
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func decodeState(raw []byte) (fixtureState, error) {
	var state fixtureState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("highlevel scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("highlevel scenario: state has trailing data")
	}
	for _, collection := range state.kinds() {
		if *collection.items == nil {
			return fixtureState{}, fmt.Errorf("highlevel scenario: %s is a required array", collection.kind)
		}
	}
	return state, nil
}

func str(item map[string]any, key string) string {
	value, _ := item[key].(string)
	return value
}
