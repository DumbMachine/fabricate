package datadog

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
		panic(fmt.Sprintf("datadog: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("datadog-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("datadog: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("datadog-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("datadog: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

type scenarioCodec struct{}

// fixtureState holds Datadog records in the shape the API returns them.
// LiveAnchor, when set, is the instant the scenario describes: a running
// sandbox shows every time shifted so the anchor is when it started, so
// "logs from the last 30 minutes" finds the scenario's logs on any day.
// Stored times never move, so load and dump round-trip.
type fixtureState struct {
	LiveAnchor string           `json:"liveAnchor,omitempty"`
	Monitors   []map[string]any `json:"monitors"`
	Events     []map[string]any `json:"events"`
	Logs       []map[string]any `json:"logs"`
	Incidents  []map[string]any `json:"incidents"`
	Downtimes  []map[string]any `json:"downtimes"`
}

func (state *fixtureState) kinds() []struct {
	kind  string
	items *[]map[string]any
} {
	return []struct {
		kind  string
		items *[]map[string]any
	}{
		{"monitors", &state.Monitors},
		{"events", &state.Events},
		{"logs", &state.Logs},
		{"incidents", &state.Incidents},
		{"downtimes", &state.Downtimes},
	}
}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "datadog" || doc.ResourceVersion != "v2" {
		return fmt.Errorf("datadog scenario: expected resource datadog v2, got %s %s", doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("datadog scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("datadog scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	if state.LiveAnchor != "" {
		if _, err := parseTime(state.LiveAnchor); err != nil {
			return fmt.Errorf("datadog scenario: liveAnchor: %w", err)
		}
	}
	monitors := map[string]bool{}
	for _, collection := range state.kinds() {
		seen := map[string]bool{}
		for i, item := range *collection.items {
			id := recordID(item)
			if seen[id] {
				return fmt.Errorf("datadog scenario: %s[%d] repeats id %s", collection.kind, i, id)
			}
			seen[id] = true
			if collection.kind == "monitors" {
				monitors[id] = true
			}
		}
	}
	for _, downtime := range state.Downtimes {
		if id, ok := monitorIDOf(downtime); ok && !monitors[id] {
			return fmt.Errorf("datadog scenario: downtime %s names missing monitor %s", recordID(downtime), id)
		}
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("datadog scenario: initialize: %w", err)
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
		return fmt.Errorf("datadog scenario: begin load: %w", err)
	}
	defer tx.Rollback()
	for _, table := range []string{"settings", "records"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("datadog scenario: clear %s: %w", table, err)
		}
	}
	if state.LiveAnchor != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES('liveAnchor', ?)`, state.LiveAnchor); err != nil {
			return err
		}
	}
	for _, collection := range state.kinds() {
		for _, item := range *collection.items {
			raw, err := json.Marshal(item)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO records(kind, id, body) VALUES(?, ?, ?)`, collection.kind, recordID(item), string(raw)); err != nil {
				return fmt.Errorf("datadog scenario: insert %s: %w", collection.kind, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("datadog scenario: commit load: %w", err)
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	var state fixtureState
	err := db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='liveAnchor'`).Scan(&state.LiveAnchor)
	if err != nil && err != sql.ErrNoRows {
		return scenario.Document{}, err
	}
	for _, collection := range state.kinds() {
		items, err := listRecords(ctx, db, collection.kind)
		if err != nil {
			return scenario.Document{}, fmt.Errorf("datadog scenario: dump %s: %w", collection.kind, err)
		}
		*collection.items = items
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{
		Contract: scenario.Contract, ContractVersion: 1, ID: metadata.ID,
		Resource: "datadog", ResourceVersion: "v2", State: raw,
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
		return fixtureState{}, fmt.Errorf("datadog scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("datadog scenario: state has trailing data")
	}
	for _, collection := range state.kinds() {
		if *collection.items == nil {
			return fixtureState{}, fmt.Errorf("datadog scenario: %s is a required array", collection.kind)
		}
	}
	return state, nil
}

// recordID renders an id that may be a JSON number (monitors, events).
func recordID(item map[string]any) string {
	switch value := item["id"].(type) {
	case string:
		return value
	case float64:
		return fmt.Sprintf("%.0f", value)
	default:
		return fmt.Sprint(value)
	}
}

func monitorIDOf(downtime map[string]any) (string, bool) {
	identifier, _ := downtime["monitor_identifier"].(map[string]any)
	switch value := identifier["monitor_id"].(type) {
	case float64:
		return fmt.Sprintf("%.0f", value), true
	case string:
		return value, true
	}
	return "", false
}
