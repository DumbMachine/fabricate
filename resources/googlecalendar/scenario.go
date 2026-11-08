package googlecalendar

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

func validEventID(id string) bool {
	if len(id) < 5 || len(id) > 1024 {
		return false
	}
	for _, char := range id {
		if char < '0' || (char > '9' && char < 'a') || char > 'v' {
			return false
		}
	}
	return true
}

var compiledScenarioSchema = func() *jsonschema.Schema {
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(scenarioSchema))
	if err != nil {
		panic(fmt.Sprintf("googlecalendar: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("googlecalendar-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("googlecalendar: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("googlecalendar-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("googlecalendar: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

type scenarioCodec struct{}

type fixtureState struct {
	User      fixtureUser       `json:"user"`
	Calendars []fixtureCalendar `json:"calendars"`
	Events    []fixtureEvent    `json:"events"`
}

type fixtureUser struct {
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

type fixtureCalendar struct {
	ID               string            `json:"id"`
	Summary          string            `json:"summary"`
	Description      string            `json:"description"`
	Location         string            `json:"location"`
	TimeZone         string            `json:"timeZone"`
	AccessRole       string            `json:"accessRole"`
	Primary          bool              `json:"primary"`
	Hidden           bool              `json:"hidden"`
	Selected         bool              `json:"selected"`
	BackgroundColor  string            `json:"backgroundColor"`
	ForegroundColor  string            `json:"foregroundColor"`
	ColorID          string            `json:"colorId"`
	DefaultReminders []fixtureReminder `json:"defaultReminders"`
	Updated          string            `json:"updated"`
	Etag             int64             `json:"etag"`
}

type fixtureReminder struct {
	Method  string `json:"method"`
	Minutes int    `json:"minutes"`
}

type fixtureEvent struct {
	ID           string      `json:"id"`
	CalendarID   string      `json:"calendarId"`
	Status       string      `json:"status"`
	Summary      string      `json:"summary"`
	Description  string      `json:"description"`
	Location     string      `json:"location"`
	Start        fixtureWhen `json:"start"`
	End          fixtureWhen `json:"end"`
	Created      string      `json:"created"`
	Updated      string      `json:"updated"`
	Sequence     int         `json:"sequence"`
	ICalUID      string      `json:"iCalUID"`
	Etag         int64       `json:"etag"`
	CreatorEmail string      `json:"creatorEmail"`
}

type fixtureWhen struct {
	Date     string `json:"date,omitempty"`
	DateTime string `json:"dateTime,omitempty"`
	TimeZone string `json:"timeZone,omitempty"`
}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "googlecalendar" || doc.ResourceVersion != "v3" {
		return fmt.Errorf("googlecalendar scenario: expected resource googlecalendar v3, got %s %s", doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("googlecalendar scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("googlecalendar scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	if _, err := mail.ParseAddress(state.User.Email); err != nil {
		return fmt.Errorf("googlecalendar scenario: user.email: %w", err)
	}
	calendars := map[string]fixtureCalendar{}
	primary := 0
	for i, calendar := range state.Calendars {
		if _, exists := calendars[calendar.ID]; exists {
			return fmt.Errorf("googlecalendar scenario: duplicate calendar id %q", calendar.ID)
		}
		if _, err := time.LoadLocation(calendar.TimeZone); err != nil {
			return fmt.Errorf("googlecalendar scenario: calendars[%d].timeZone: %w", i, err)
		}
		if _, err := parseStamp(calendar.Updated); err != nil {
			return fmt.Errorf("googlecalendar scenario: calendars[%d].updated: %w", i, err)
		}
		if _, ok := roleRank(calendar.AccessRole); !ok {
			return fmt.Errorf("googlecalendar scenario: calendars[%d].accessRole %q is unknown", i, calendar.AccessRole)
		}
		if calendar.Primary {
			primary++
			if calendar.ID != state.User.Email {
				return fmt.Errorf("googlecalendar scenario: primary calendar id must be %s", state.User.Email)
			}
			if calendar.Summary != state.User.Email {
				return fmt.Errorf("googlecalendar scenario: primary calendar summary must be the owner's email")
			}
		}
		if calendar.DefaultReminders == nil {
			return fmt.Errorf("googlecalendar scenario: calendars[%d].defaultReminders is required", i)
		}
		calendars[calendar.ID] = calendar
	}
	if primary != 1 {
		return fmt.Errorf("googlecalendar scenario: exactly one primary calendar is required")
	}
	seen := map[string]struct{}{}
	for i, event := range state.Events {
		calendar, ok := calendars[event.CalendarID]
		if !ok {
			return fmt.Errorf("googlecalendar scenario: events[%d] references unknown calendar %q", i, event.CalendarID)
		}
		if !validEventID(event.ID) {
			return fmt.Errorf("googlecalendar scenario: events[%d].id must be base32hex", i)
		}
		key := event.CalendarID + "\x00" + event.ID
		if _, exists := seen[key]; exists {
			return fmt.Errorf("googlecalendar scenario: duplicate event id %q on %s", event.ID, event.CalendarID)
		}
		seen[key] = struct{}{}
		if _, err := mail.ParseAddress(event.CreatorEmail); err != nil {
			return fmt.Errorf("googlecalendar scenario: events[%d].creatorEmail: %w", i, err)
		}
		if _, err := parseStamp(event.Created); err != nil {
			return fmt.Errorf("googlecalendar scenario: events[%d].created: %w", i, err)
		}
		if _, err := parseStamp(event.Updated); err != nil {
			return fmt.Errorf("googlecalendar scenario: events[%d].updated: %w", i, err)
		}
		if err := validateWhenPair(event.Start, event.End, calendar.TimeZone); err != nil {
			return fmt.Errorf("googlecalendar scenario: events[%d]: %w", i, err)
		}
	}
	return nil
}

func validateWhenPair(start, end fixtureWhen, calendarZone string) error {
	if err := validateWhen(start); err != nil {
		return fmt.Errorf("start: %w", err)
	}
	if err := validateWhen(end); err != nil {
		return fmt.Errorf("end: %w", err)
	}
	if (start.Date != "") != (end.Date != "") {
		return fmt.Errorf("start and end must both be dates or both be dateTimes")
	}
	loc, err := time.LoadLocation(calendarZone)
	if err != nil {
		return err
	}
	startAt, err := whenInstant(start, loc)
	if err != nil {
		return err
	}
	endAt, err := whenInstant(end, loc)
	if err != nil {
		return err
	}
	if !endAt.After(startAt) {
		return fmt.Errorf("end must be after start")
	}
	return nil
}

func validateWhen(when fixtureWhen) error {
	switch {
	case when.Date != "" && when.DateTime != "":
		return fmt.Errorf("date and dateTime are mutually exclusive")
	case when.Date == "" && when.DateTime == "":
		return fmt.Errorf("date or dateTime is required")
	case when.Date != "":
		if _, err := time.Parse("2006-01-02", when.Date); err != nil {
			return err
		}
	default:
		if _, err := whenInstant(when, time.UTC); err != nil {
			return err
		}
	}
	if when.TimeZone != "" {
		if _, err := time.LoadLocation(when.TimeZone); err != nil {
			return fmt.Errorf("timeZone: %w", err)
		}
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("googlecalendar scenario: initialize: %w", err)
	}
	return nil
}

func (codec scenarioCodec) Load(ctx context.Context, db *sql.DB, doc scenario.Document) error {
	if err := codec.Validate(ctx, doc); err != nil {
		return err
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("googlecalendar scenario: begin load: %w", err)
	}
	defer tx.Rollback()
	for _, table := range []string{"events", "calendars", "metadata"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("googlecalendar scenario: clear %s: %w", table, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO metadata(key, value) VALUES('email', ?), ('displayName', ?)`, state.User.Email, state.User.DisplayName); err != nil {
		return fmt.Errorf("googlecalendar scenario: insert user: %w", err)
	}
	for _, calendar := range state.Calendars {
		if err := insertCalendar(ctx, tx, calendar); err != nil {
			return fmt.Errorf("googlecalendar scenario: insert calendar %s: %w", calendar.ID, err)
		}
	}
	for _, event := range state.Events {
		if err := insertEvent(ctx, tx, event); err != nil {
			return fmt.Errorf("googlecalendar scenario: insert event %s: %w", event.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("googlecalendar scenario: commit load: %w", err)
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	user, err := loadViewer(ctx, db)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("googlecalendar scenario: dump user: %w", err)
	}
	calendars, err := loadCalendars(ctx, db)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("googlecalendar scenario: dump calendars: %w", err)
	}
	events, err := loadAllEvents(ctx, db)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("googlecalendar scenario: dump events: %w", err)
	}
	if calendars == nil {
		calendars = []fixtureCalendar{}
	}
	if events == nil {
		events = []fixtureEvent{}
	}
	for i := range calendars {
		if calendars[i].DefaultReminders == nil {
			calendars[i].DefaultReminders = []fixtureReminder{}
		}
	}
	raw, err := json.Marshal(fixtureState{User: user, Calendars: calendars, Events: events})
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{
		Contract: ContractName(), ContractVersion: 1, ID: metadata.ID,
		Resource: "googlecalendar", ResourceVersion: "v3", State: raw,
	}, nil
}

func decodeState(raw []byte) (fixtureState, error) {
	var state fixtureState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("googlecalendar scenario: decode state: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fixtureState{}, fmt.Errorf("googlecalendar scenario: state has trailing data")
	}
	if state.Calendars == nil || state.Events == nil {
		return fixtureState{}, fmt.Errorf("googlecalendar scenario: calendars and events are required arrays")
	}
	return state, nil
}

func ContractName() string { return scenario.Contract }
