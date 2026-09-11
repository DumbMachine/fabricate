package monid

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
		panic(fmt.Sprintf("monid: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("monid-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("monid: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("monid-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("monid: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

type scenarioCodec struct{}

type fixtureState struct {
	User       map[string]any   `json:"user"`
	Workspace  map[string]any   `json:"workspace"`
	Wallet     map[string]any   `json:"wallet"`
	Activities []map[string]any `json:"activities"`
	Categories []map[string]any `json:"categories"`
	Endpoints  []map[string]any `json:"endpoints"`
	Results    []map[string]any `json:"results"`
	Runs       []map[string]any `json:"runs"`
}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "monid" || doc.ResourceVersion != "v1" {
		return fmt.Errorf("monid scenario: expected resource monid v1, got %s %s", doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("monid scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("monid scenario: schema validation: %w", err)
	}
	if _, err := decodeState(doc.State); err != nil {
		return err
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("monid scenario: initialize: %w", err)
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
		return fmt.Errorf("monid scenario: begin load: %w", err)
	}
	defer tx.Rollback()
	for _, table := range []string{"metadata", "activities", "categories", "endpoints", "results", "runs"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("monid scenario: clear %s: %w", table, err)
		}
	}
	if err := insertMetadata(tx, "user", state.User); err != nil {
		return err
	}
	if err := insertMetadata(tx, "workspace", state.Workspace); err != nil {
		return err
	}
	if err := insertMetadata(tx, "wallet", state.Wallet); err != nil {
		return err
	}
	for _, item := range state.Activities {
		if err := insertJSON(tx, `INSERT INTO activities(id, body) VALUES(?, ?)`, itemID(item, "id"), item); err != nil {
			return fmt.Errorf("monid scenario: insert activity: %w", err)
		}
	}
	for _, item := range state.Categories {
		if err := insertJSON(tx, `INSERT INTO categories(id, body) VALUES(?, ?)`, itemID(item, "id"), item); err != nil {
			return fmt.Errorf("monid scenario: insert category: %w", err)
		}
	}
	for _, item := range state.Endpoints {
		provider := itemString(item, "provider")
		endpoint := itemString(item, "endpoint")
		if provider == "" || endpoint == "" {
			return fmt.Errorf("monid scenario: endpoint requires provider and endpoint")
		}
		if err := insertJSON(tx, `INSERT INTO endpoints(provider, endpoint, body) VALUES(?, ?, ?)`, provider, endpoint, item); err != nil {
			return fmt.Errorf("monid scenario: insert endpoint %s %s: %w", provider, endpoint, err)
		}
	}
	for i, item := range state.Results {
		id := itemID(item, "id")
		if id == "" {
			id = fmt.Sprintf("result-%04d", i+1)
		}
		provider := itemString(item, "provider")
		endpoint := itemString(item, "endpoint")
		if provider == "" || endpoint == "" {
			return fmt.Errorf("monid scenario: result requires provider and endpoint")
		}
		if err := insertJSON(tx, `INSERT INTO results(id, provider, endpoint, body) VALUES(?, ?, ?, ?)`, id, provider, endpoint, item); err != nil {
			return fmt.Errorf("monid scenario: insert result %s: %w", id, err)
		}
	}
	for _, item := range state.Runs {
		id := itemID(item, "runId")
		created := itemString(item, "createdAt")
		if id == "" || created == "" {
			return fmt.Errorf("monid scenario: run requires runId and createdAt")
		}
		if err := insertJSON(tx, `INSERT INTO runs(id, created_at, body) VALUES(?, ?, ?)`, id, created, item); err != nil {
			return fmt.Errorf("monid scenario: insert run %s: %w", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("monid scenario: commit load: %w", err)
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	state := fixtureState{
		Activities: []map[string]any{},
		Categories: []map[string]any{},
		Endpoints:  []map[string]any{},
		Results:    []map[string]any{},
		Runs:       []map[string]any{},
	}
	var err error
	if state.User, err = loadMetadata(ctx, db, "user"); err != nil {
		return scenario.Document{}, err
	}
	if state.Workspace, err = loadMetadata(ctx, db, "workspace"); err != nil {
		return scenario.Document{}, err
	}
	if state.Wallet, err = loadMetadata(ctx, db, "wallet"); err != nil {
		return scenario.Document{}, err
	}
	if state.Activities, err = listJSON(ctx, db, `SELECT body FROM activities ORDER BY id`); err != nil {
		return scenario.Document{}, fmt.Errorf("monid scenario: dump activities: %w", err)
	}
	if state.Categories, err = listJSON(ctx, db, `SELECT body FROM categories ORDER BY id`); err != nil {
		return scenario.Document{}, fmt.Errorf("monid scenario: dump categories: %w", err)
	}
	if state.Endpoints, err = listJSON(ctx, db, `SELECT body FROM endpoints ORDER BY provider, endpoint`); err != nil {
		return scenario.Document{}, fmt.Errorf("monid scenario: dump endpoints: %w", err)
	}
	if state.Results, err = listJSON(ctx, db, `SELECT body FROM results ORDER BY id`); err != nil {
		return scenario.Document{}, fmt.Errorf("monid scenario: dump results: %w", err)
	}
	if state.Runs, err = listJSON(ctx, db, `SELECT body FROM runs ORDER BY created_at, id`); err != nil {
		return scenario.Document{}, fmt.Errorf("monid scenario: dump runs: %w", err)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{
		Contract: ContractName(), ContractVersion: 1, ID: metadata.ID,
		Resource: "monid", ResourceVersion: "v1", State: raw,
	}, nil
}

func decodeState(raw []byte) (fixtureState, error) {
	var state fixtureState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("monid scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("monid scenario: state has trailing data")
	}
	if state.User == nil || state.Workspace == nil || state.Wallet == nil || state.Activities == nil || state.Categories == nil || state.Endpoints == nil || state.Results == nil || state.Runs == nil {
		return fixtureState{}, fmt.Errorf("monid scenario: required objects or arrays are missing")
	}
	return state, nil
}

func insertMetadata(tx *sql.Tx, key string, item map[string]any) error {
	return insertJSON(tx, `INSERT INTO metadata(key, body) VALUES(?, ?)`, key, item)
}

func insertJSON(tx *sql.Tx, query string, args ...any) error {
	item := args[len(args)-1]
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	args[len(args)-1] = string(raw)
	_, err = tx.Exec(query, args...)
	return err
}

func loadMetadata(ctx context.Context, db *sql.DB, key string) (map[string]any, error) {
	item, err := scanJSON(db.QueryRowContext(ctx, `SELECT body FROM metadata WHERE key=?`, key))
	if err != nil {
		return nil, fmt.Errorf("monid scenario: dump %s: %w", key, err)
	}
	return item, nil
}

func listJSON(ctx context.Context, db *sql.DB, query string, args ...any) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, query, args...)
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
		item, err := decodeMap(raw)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanJSON(row *sql.Row) (map[string]any, error) {
	var raw string
	if err := row.Scan(&raw); err != nil {
		return nil, err
	}
	return decodeMap(raw)
}

func decodeMap(raw string) (map[string]any, error) {
	item := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &item); err != nil {
		return nil, err
	}
	return item, nil
}

func itemID(item map[string]any, key string) string {
	return itemString(item, key)
}

func itemString(item map[string]any, key string) string {
	switch value := item[key].(type) {
	case string:
		return value
	case float64:
		return fmt.Sprintf("%.0f", value)
	case json.Number:
		return value.String()
	default:
		if value == nil {
			return ""
		}
		return fmt.Sprint(value)
	}
}

func ContractName() string { return scenario.Contract }
