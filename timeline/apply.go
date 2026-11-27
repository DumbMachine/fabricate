package timeline

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/environment"
)

// AppliedFile records, inside a run's directory, which events the run has
// already received, so applying a day twice never duplicates anything.
const AppliedFile = "timeline-applied.json"

const (
	StatusApplied = "applied"
	StatusSkipped = "already_applied"
	StatusFailed  = "failed"
	StatusNotRun  = "not_run"
)

// Result is the outcome of one event.
type Result struct {
	ID         string         `json:"id"`
	Day        int            `json:"day"`
	At         string         `json:"at"`
	Service    string         `json:"service"`
	As         string         `json:"as,omitempty"`
	Method     string         `json:"method"`
	Path       string         `json:"path"`
	Status     string         `json:"status"`
	HTTPStatus int            `json:"httpStatus,omitempty"`
	Created    map[string]any `json:"created,omitempty"`
	Error      string         `json:"error,omitempty"`
	AppliedAt  *time.Time     `json:"appliedAt,omitempty"`
	Note       string         `json:"note"`
}

type appliedState struct {
	Events map[string]Result `json:"events"`
}

// Applier sends events to a running environment.
type Applier struct {
	Run    environment.RunRecord
	Client *http.Client
	// Prefixes maps a service name to its resource's identity prefixes.
	Prefixes map[string][]string
}

// Apply sends every event of day, in order. An event already recorded for this
// run is reported as already_applied with its original created ids and is not
// sent again. The first failure stops the day (later events may depend on
// earlier ones); failed events are not recorded, so a retry resumes there.
func (a *Applier) Apply(ctx context.Context, tl *Timeline, day int) ([]Result, error) {
	events := tl.ForDay(day)
	if len(events) == 0 {
		return nil, fmt.Errorf("timeline: no events on day %d; days with events: %v", day, tl.Days())
	}
	state, err := a.loadState()
	if err != nil {
		return nil, err
	}
	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	results := make([]Result, 0, len(events))
	var failure error
	for _, event := range events {
		result := Result{ID: event.ID, Day: event.Day, At: event.At, Service: event.Service, As: event.As,
			Method: event.Request.Method, Path: event.Request.Path, Note: event.Note}
		if failure != nil {
			result.Status = StatusNotRun
			results = append(results, result)
			continue
		}
		if prior, ok := state.Events[event.ID]; ok {
			prior.Status = StatusSkipped
			results = append(results, prior)
			continue
		}
		if err := a.send(ctx, client, event, &result); err != nil {
			result.Status = StatusFailed
			result.Error = err.Error()
			failure = fmt.Errorf("timeline: event %q failed: %w", event.ID, err)
			results = append(results, result)
			continue
		}
		now := time.Now().UTC()
		result.Status, result.AppliedAt = StatusApplied, &now
		state.Events[event.ID] = result
		if err := a.saveState(state); err != nil {
			return results, err
		}
		results = append(results, result)
	}
	return results, failure
}

func (a *Applier) send(ctx context.Context, client *http.Client, event Event, result *Result) error {
	service, ok := a.Run.Services[event.Service]
	if !ok {
		return fmt.Errorf("service %q is not part of run %s", event.Service, a.Run.RunID)
	}
	token, err := ResolveIdentity(event.As, a.Prefixes[event.Service], service.Token)
	if err != nil {
		return err
	}
	target, err := url.Parse(service.URL + event.Request.Path)
	if err != nil {
		return err
	}
	if len(event.Request.Query) > 0 {
		values := target.Query()
		for key, value := range event.Request.Query {
			if list, ok := value.([]any); ok {
				for _, item := range list {
					values.Add(key, fmt.Sprint(item))
				}
				continue
			}
			values.Set(key, fmt.Sprint(value))
		}
		target.RawQuery = values.Encode()
	}
	var body io.Reader
	if event.Request.Body != nil {
		raw, err := json.Marshal(event.Request.Body)
		if err != nil {
			return fmt.Errorf("encode body: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, event.Request.Method, target.String(), body)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return err
	}
	result.HTTPStatus = response.StatusCode
	var decoded any
	jsonBody := json.Unmarshal(raw, &decoded) == nil
	if response.StatusCode >= 400 {
		return fmt.Errorf("%s %s answered HTTP %d: %s", event.Request.Method, event.Request.Path, response.StatusCode, snippet(raw))
	}
	if object, ok := decoded.(map[string]any); ok && jsonBody {
		// Slack-style providers answer HTTP 200 with {"ok": false, "error": "..."}.
		if okValue, present := object["ok"].(bool); present && !okValue {
			return fmt.Errorf("%s %s was rejected: %s", event.Request.Method, event.Request.Path, snippet(raw))
		}
	}
	if jsonBody {
		result.Created = createdIDs(decoded)
	}
	return nil
}

func snippet(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if len(text) > 300 {
		text = text[:300] + "..."
	}
	return text
}

var createdKeys = map[string]bool{"id": true, "threadId": true, "ts": true, "channel": true, "thread_ts": true}

// createdIDs lists the identifiers a provider response carries (message id,
// thread id, ts, object id), top level and one object deep, plus ids inside a
// "results" array, so a scorer can match them against world state later.
func createdIDs(decoded any) map[string]any {
	out := map[string]any{}
	object, ok := decoded.(map[string]any)
	if !ok {
		return nil
	}
	collect := func(prefix string, m map[string]any) {
		for key, value := range m {
			if !createdKeys[key] {
				continue
			}
			switch scalar := value.(type) {
			case string:
				out[prefix+key] = scalar
			case float64:
				out[prefix+key] = scalar
			case map[string]any:
				if id, ok := scalar["id"]; ok && key == "channel" {
					out[prefix+key] = id
				}
			}
		}
	}
	collect("", object)
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		switch nested := object[key].(type) {
		case map[string]any:
			collect(key+".", nested)
		case []any:
			if key != "results" {
				continue
			}
			var ids []any
			for _, item := range nested {
				if m, ok := item.(map[string]any); ok {
					if id, ok := m["id"]; ok {
						ids = append(ids, id)
					}
				}
			}
			if len(ids) > 0 {
				out["results.id"] = ids
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (a *Applier) statePath() string { return filepath.Join(a.Run.Dir, AppliedFile) }

func (a *Applier) loadState() (*appliedState, error) {
	state := &appliedState{Events: map[string]Result{}}
	raw, err := os.ReadFile(a.statePath())
	if os.IsNotExist(err) {
		return state, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, state); err != nil {
		return nil, fmt.Errorf("timeline: read %s: %w", a.statePath(), err)
	}
	if state.Events == nil {
		state.Events = map[string]Result{}
	}
	return state, nil
}

func (a *Applier) saveState(state *appliedState) error {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.statePath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.statePath())
}
