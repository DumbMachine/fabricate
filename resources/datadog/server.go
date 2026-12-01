package datadog

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/datadog/generated"
	"github.com/getkin/kin-openapi/openapi3filter"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"
)

type server struct {
	db      *sql.DB
	clock   httpresource.Clock
	ids     httpresource.IDGenerator
	shift   time.Duration // scenario time + shift = shown time
	handler http.Handler
}

var _ generated.StrictServerInterface = (*server)(nil)

type reply struct {
	status int
	body   any
}

func (r reply) write(w http.ResponseWriter) error {
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(r.body)
}

func (r reply) VisitListEventsResponse(w http.ResponseWriter) error     { return r.write(w) }
func (r reply) VisitListMonitorsResponse(w http.ResponseWriter) error   { return r.write(w) }
func (r reply) VisitGetMonitorResponse(w http.ResponseWriter) error     { return r.write(w) }
func (r reply) VisitCreateDowntimeResponse(w http.ResponseWriter) error { return r.write(w) }
func (r reply) VisitListIncidentsResponse(w http.ResponseWriter) error  { return r.write(w) }
func (r reply) VisitCreateIncidentResponse(w http.ResponseWriter) error { return r.write(w) }
func (r reply) VisitGetIncidentResponse(w http.ResponseWriter) error    { return r.write(w) }
func (r reply) VisitUpdateIncidentResponse(w http.ResponseWriter) error { return r.write(w) }
func (r reply) VisitListLogsGetResponse(w http.ResponseWriter) error    { return r.write(w) }
func (r reply) VisitListLogsResponse(w http.ResponseWriter) error       { return r.write(w) }

// fail is Datadog's error body: {"errors": ["..."]}.
func fail(status int, message string) reply {
	return reply{status: status, body: map[string]any{"errors": []string{message}}}
}

type rawBodyKey struct{}

func bodyMap(ctx context.Context) map[string]any {
	raw, _ := ctx.Value(rawBodyKey{}).([]byte)
	fields := map[string]any{}
	_ = json.Unmarshal(raw, &fields)
	return fields
}

func newServer(ctx context.Context, dependencies httpresource.ServerDependencies) (*server, error) {
	if dependencies.DB == nil || dependencies.Clock == nil || dependencies.IDs == nil || dependencies.Secrets == nil {
		return nil, fmt.Errorf("datadog: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("datadog: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("datadog: synthetic token is empty")
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("datadog: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock, ids: dependencies.IDs}
	var anchor string
	if err := dependencies.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='liveAnchor'`).Scan(&anchor); err == nil {
		at, err := parseTime(anchor)
		if err != nil {
			return nil, fmt.Errorf("datadog: liveAnchor: %w", err)
		}
		impl.shift = impl.clock.Now().Sub(at).Truncate(time.Second)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{
			ExcludeRequestBody: true,
			// Keys are checked below, before validation.
			AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
		},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, _ *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			status := opts.StatusCode
			if status == 0 {
				status = http.StatusBadRequest
			}
			_ = fail(status, err.Error()).write(w)
		},
	})
	inner := validator(generated.Handler(generated.NewStrictHandler(impl, nil)))
	impl.handler = http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		// Datadog takes DD-API-KEY and DD-APPLICATION-KEY. The sandbox has one
		// secret, so both keys are the environment token; the transparent
		// proxy's injected bearer token is accepted too.
		apiKey, appKey := request.Header.Get("DD-API-KEY"), request.Header.Get("DD-APPLICATION-KEY")
		bearer := request.Header.Get("Authorization") == "Bearer "+token
		if !bearer && apiKey != token {
			_ = fail(http.StatusForbidden, "Forbidden").write(w)
			return
		}
		if !bearer && appKey != token {
			_ = fail(http.StatusForbidden, "Forbidden: an application key is required").write(w)
			return
		}
		if request.Body != nil && request.Method != http.MethodGet {
			raw, err := io.ReadAll(request.Body)
			_ = request.Body.Close()
			if err != nil {
				_ = fail(http.StatusBadRequest, err.Error()).write(w)
				return
			}
			request = request.Clone(context.WithValue(request.Context(), rawBodyKey{}, raw))
			request.Body = io.NopCloser(bytes.NewReader(raw))
			request.ContentLength = int64(len(raw))
		}
		inner.ServeHTTP(w, request)
	})
	return impl, nil
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

// ---- time -----------------------------------------------------------------

// now is the current instant in scenario time.
func (s *server) now() time.Time { return s.clock.Now().UTC().Add(-s.shift) }

func (s *server) shown(scenarioTime string) string {
	at, err := parseTime(scenarioTime)
	if err != nil {
		return scenarioTime
	}
	return at.Add(s.shift).UTC().Format(time.RFC3339)
}

func parseTime(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if at, err := time.Parse(layout, value); err == nil {
			return at.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not an RFC 3339 time", value)
}

var relativeTime = regexp.MustCompile(`^now(?:\s*([-+])\s*(\d+)\s*([smhdw]))?$`)

// parseQueryTime reads Datadog's time forms (now, now-15m, RFC 3339, epoch
// milliseconds) as a shown instant and returns it in scenario time.
func (s *server) parseQueryTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if match := relativeTime.FindStringSubmatch(value); match != nil {
		at := s.clock.Now().UTC()
		if match[1] != "" {
			n, _ := strconv.Atoi(match[2])
			unit := map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour}[match[3]]
			delta := time.Duration(n) * unit
			if match[1] == "-" {
				delta = -delta
			}
			at = at.Add(delta)
		}
		return at.Add(-s.shift), nil
	}
	if millis, err := strconv.ParseInt(value, 10, 64); err == nil {
		return time.UnixMilli(millis).UTC().Add(-s.shift), nil
	}
	at, err := parseTime(value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid time %q: use now-15m, RFC 3339 or epoch milliseconds", value)
	}
	return at.Add(-s.shift), nil
}

// ---- storage --------------------------------------------------------------

func (s *server) all(ctx context.Context, kind string) ([]map[string]any, error) {
	return listRecords(ctx, s.db, kind)
}

func (s *server) get(ctx context.Context, kind, id string) (map[string]any, error) {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT body FROM records WHERE kind=? AND id=?`, kind, id).Scan(&raw); err != nil {
		return nil, err
	}
	item := map[string]any{}
	return item, json.Unmarshal([]byte(raw), &item)
}

func (s *server) put(ctx context.Context, kind string, item map[string]any) error {
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO records(kind, id, body) VALUES(?, ?, ?)
		ON CONFLICT(kind, id) DO UPDATE SET body=excluded.body`, kind, recordID(item), string(raw))
	return err
}

func str(item map[string]any, key string) string {
	value, _ := item[key].(string)
	return value
}

func copyMap(item map[string]any) map[string]any {
	out := make(map[string]any, len(item))
	for key, value := range item {
		out[key] = value
	}
	return out
}

// ---- monitors (v1) --------------------------------------------------------

func (s *server) showMonitor(ctx context.Context, monitor map[string]any, withDowntimes bool) (map[string]any, error) {
	out := copyMap(monitor)
	for _, key := range []string{"created", "modified", "overall_state_modified"} {
		if value := str(monitor, key); value != "" {
			out[key] = s.shown(value)
		}
	}
	if withDowntimes {
		downtimes, err := s.all(ctx, "downtimes")
		if err != nil {
			return nil, err
		}
		matching := []map[string]any{}
		for _, downtime := range downtimes {
			if s.downtimeCovers(downtime, monitor) {
				shown := s.showDowntime(downtime)
				matching = append(matching, map[string]any{"id": shown["id"], "scope": downtime["scope"], "start": shown["attributes"].(map[string]any)["schedule"], "active": shown["attributes"].(map[string]any)["status"] == "active"})
			}
		}
		out["matching_downtimes"] = matching
	}
	return out, nil
}

// ListMonitors filters by name (substring), monitor_tags (every tag on the
// monitor) and tags (scope tags in its query).
func (s *server) ListMonitors(ctx context.Context, request generated.ListMonitorsRequestObject) (generated.ListMonitorsResponseObject, error) {
	p := request.Params
	monitors, err := s.all(ctx, "monitors")
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, monitor := range monitors {
		if p.Name != nil && !strings.Contains(strings.ToLower(str(monitor, "name")), strings.ToLower(*p.Name)) {
			continue
		}
		if p.MonitorTags != nil && !hasAllTags(monitor["tags"], *p.MonitorTags) {
			continue
		}
		if p.Tags != nil && !queryHasScopes(str(monitor, "query"), *p.Tags) {
			continue
		}
		shown, err := s.showMonitor(ctx, monitor, p.WithDowntimes != nil && *p.WithDowntimes)
		if err != nil {
			return nil, err
		}
		out = append(out, shown)
	}
	if p.PageSize != nil && *p.PageSize > 0 {
		page := 0
		if p.Page != nil {
			page = int(*p.Page)
		}
		start := page * int(*p.PageSize)
		if start >= len(out) {
			out = []map[string]any{}
		} else {
			out = out[start:min(len(out), start+int(*p.PageSize))]
		}
	}
	return reply{body: out}, nil
}

func hasAllTags(raw any, wanted string) bool {
	tags, _ := raw.([]any)
	have := map[string]bool{}
	for _, tag := range tags {
		have[fmt.Sprint(tag)] = true
	}
	for _, tag := range strings.Split(wanted, ",") {
		if tag = strings.TrimSpace(tag); tag != "" && !have[tag] {
			return false
		}
	}
	return true
}

func queryHasScopes(query, wanted string) bool {
	for _, scope := range strings.Split(wanted, ",") {
		if scope = strings.TrimSpace(scope); scope != "" && !strings.Contains(query, scope) {
			return false
		}
	}
	return true
}

func (s *server) GetMonitor(ctx context.Context, request generated.GetMonitorRequestObject) (generated.GetMonitorResponseObject, error) {
	monitor, err := s.get(ctx, "monitors", strconv.FormatInt(request.MonitorId, 10))
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusNotFound, "Monitor not found"), nil
	}
	if err != nil {
		return nil, err
	}
	shown, err := s.showMonitor(ctx, monitor, request.Params.WithDowntimes != nil && *request.Params.WithDowntimes)
	if err != nil {
		return nil, err
	}
	return reply{body: shown}, nil
}

// ---- events (v1) ----------------------------------------------------------

// ListEvents lists events between start and end (unix seconds), newest
// first, filtered by priority, sources and tags.
func (s *server) ListEvents(ctx context.Context, request generated.ListEventsRequestObject) (generated.ListEventsResponseObject, error) {
	p := request.Params
	start := time.Unix(p.Start, 0).Add(-s.shift).Unix()
	end := time.Unix(p.End, 0).Add(-s.shift).Unix()
	events, err := s.all(ctx, "events")
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, event := range events {
		happened, _ := event["date_happened"].(float64)
		if int64(happened) < start || int64(happened) > end {
			continue
		}
		if p.Priority != nil && str(event, "priority") != string(*p.Priority) {
			continue
		}
		if p.Sources != nil && !containsFold(strings.Split(*p.Sources, ","), str(event, "source_type_name")) {
			continue
		}
		if p.Tags != nil && !hasAllTags(event["tags"], *p.Tags) {
			continue
		}
		shown := copyMap(event)
		shown["date_happened"] = int64(happened) + int64(s.shift/time.Second)
		out = append(out, shown)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i]["date_happened"].(int64) > out[j]["date_happened"].(int64) })
	return reply{body: map[string]any{"events": out, "status": "ok"}}, nil
}

func containsFold(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), want) {
			return true
		}
	}
	return false
}

// ---- logs (v2) ------------------------------------------------------------

type logQuery struct {
	query, from, to, sort, cursor string
	limit                         int
	indexes                       []string
}

func (s *server) ListLogs(ctx context.Context, _ generated.ListLogsRequestObject) (generated.ListLogsResponseObject, error) {
	body := bodyMap(ctx)
	filter, _ := body["filter"].(map[string]any)
	page, _ := body["page"].(map[string]any)
	q := logQuery{query: str(filter, "query"), from: str(filter, "from"), to: str(filter, "to"), sort: str(body, "sort"), cursor: str(page, "cursor"), limit: 10}
	if limit, ok := page["limit"].(float64); ok {
		q.limit = int(limit)
	}
	return s.searchLogs(ctx, q, "/api/v2/logs/events/search")
}

func (s *server) ListLogsGet(ctx context.Context, request generated.ListLogsGetRequestObject) (generated.ListLogsGetResponseObject, error) {
	p := request.Params
	q := logQuery{limit: 10}
	if p.FilterQuery != nil {
		q.query = *p.FilterQuery
	}
	if p.FilterFrom != nil {
		q.from = p.FilterFrom.UTC().Format(time.RFC3339Nano)
	}
	if p.FilterTo != nil {
		q.to = p.FilterTo.UTC().Format(time.RFC3339Nano)
	}
	if p.Sort != nil {
		q.sort = string(*p.Sort)
	}
	if p.PageCursor != nil {
		q.cursor = *p.PageCursor
	}
	if p.PageLimit != nil {
		q.limit = int(*p.PageLimit)
	}
	return s.searchLogs(ctx, q, "/api/v2/logs/events")
}

// searchLogs matches Datadog log search syntax over [from, to] (default the
// last 15 minutes), newest first unless sort is "timestamp", paging with an
// opaque cursor.
func (s *server) searchLogs(ctx context.Context, q logQuery, path string) (reply, error) {
	if q.from == "" {
		q.from = "now-15m"
	}
	if q.to == "" {
		q.to = "now"
	}
	from, err := s.parseQueryTime(q.from)
	if err != nil {
		return fail(http.StatusBadRequest, err.Error()), nil
	}
	to, err := s.parseQueryTime(q.to)
	if err != nil {
		return fail(http.StatusBadRequest, err.Error()), nil
	}
	if q.limit <= 0 || q.limit > 5000 {
		return fail(http.StatusBadRequest, "page[limit] must be between 1 and 5000"), nil
	}
	matcher, err := parseLogQuery(q.query)
	if err != nil {
		return fail(http.StatusBadRequest, err.Error()), nil
	}
	logs, err := s.all(ctx, "logs")
	if err != nil {
		return reply{}, err
	}
	matched := []map[string]any{}
	for _, log := range logs {
		at, err := parseTime(str(log, "timestamp"))
		if err != nil || at.Before(from) || at.After(to) || !matcher(log) {
			continue
		}
		matched = append(matched, log)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if q.sort == "timestamp" {
			return str(matched[i], "timestamp") < str(matched[j], "timestamp")
		}
		return str(matched[i], "timestamp") > str(matched[j], "timestamp")
	})
	offset := 0
	if q.cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(q.cursor)
		if err == nil {
			offset, err = strconv.Atoi(string(raw))
		}
		if err != nil || offset < 0 {
			return fail(http.StatusBadRequest, "invalid page cursor"), nil
		}
	}
	if offset > len(matched) {
		offset = len(matched)
	}
	pageItems := matched[offset:min(len(matched), offset+q.limit)]
	data := make([]map[string]any, 0, len(pageItems))
	for _, log := range pageItems {
		attributes := map[string]any{"timestamp": s.shown(str(log, "timestamp"))}
		for _, key := range []string{"status", "service", "host", "message", "tags", "attributes"} {
			if value, ok := log[key]; ok {
				attributes[key] = value
			}
		}
		data = append(data, map[string]any{"id": log["id"], "type": "log", "attributes": attributes})
	}
	out := map[string]any{"data": data, "meta": map[string]any{"status": "done", "elapsed": 12, "request_id": "fab-logs"}}
	if next := offset + len(pageItems); next < len(matched) {
		cursor := base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(next)))
		out["meta"].(map[string]any)["page"] = map[string]any{"after": cursor}
		out["links"] = map[string]any{"next": "https://api.datadoghq.com" + path + "?page[cursor]=" + cursor}
	}
	return reply{body: out}, nil
}

// parseLogQuery supports Datadog's common search syntax: free text, key:value
// on reserved attributes (service, status, host, source), @attribute.path
// facets, tags (env:prod), trailing * wildcards, quoted phrases, - negation,
// AND (implicit) and OR between terms.
func parseLogQuery(query string) (func(map[string]any) bool, error) {
	query = strings.TrimSpace(query)
	if query == "" || query == "*" {
		return func(map[string]any) bool { return true }, nil
	}
	tokens, err := tokenize(query)
	if err != nil {
		return nil, err
	}
	var groups [][]string
	current := []string{}
	for _, token := range tokens {
		switch token {
		case "OR":
			groups = append(groups, current)
			current = []string{}
		case "AND":
		default:
			current = append(current, token)
		}
	}
	groups = append(groups, current)
	return func(log map[string]any) bool {
		for _, group := range groups {
			all := true
			for _, term := range group {
				if !matchTerm(log, term) {
					all = false
					break
				}
			}
			if all && len(group) > 0 {
				return true
			}
		}
		return false
	}, nil
}

func tokenize(query string) ([]string, error) {
	var tokens []string
	var b strings.Builder
	quoted := false
	for _, r := range query {
		switch {
		case r == '"':
			quoted = !quoted
			b.WriteRune(r)
		case r == ' ' && !quoted:
			if b.Len() > 0 {
				tokens = append(tokens, b.String())
				b.Reset()
			}
		default:
			b.WriteRune(r)
		}
	}
	if quoted {
		return nil, errors.New("unterminated quote in query")
	}
	if b.Len() > 0 {
		tokens = append(tokens, b.String())
	}
	return tokens, nil
}

func matchTerm(log map[string]any, term string) bool {
	if strings.HasPrefix(term, "-") && len(term) > 1 {
		return !matchTerm(log, term[1:])
	}
	key, value, hasKey := strings.Cut(term, ":")
	if !hasKey || strings.HasPrefix(term, "\"") {
		return wildcard(strings.ToLower(str(log, "message")), strings.ToLower(strings.Trim(term, "\"")), true)
	}
	value = strings.Trim(value, "\"")
	switch {
	case key == "service" || key == "status" || key == "host" || key == "source":
		return wildcard(strings.ToLower(str(log, key)), strings.ToLower(value), false)
	case strings.HasPrefix(key, "@"):
		var current any = log["attributes"]
		for _, part := range strings.Split(key[1:], ".") {
			next, _ := current.(map[string]any)
			current = next[part]
		}
		if current == nil {
			return false
		}
		actual := fmt.Sprint(current)
		if number, ok := current.(float64); ok {
			actual = strconv.FormatFloat(number, 'f', -1, 64)
		}
		return wildcard(strings.ToLower(actual), strings.ToLower(value), false)
	default:
		tags, _ := log["tags"].([]any)
		for _, tag := range tags {
			if wildcard(strings.ToLower(fmt.Sprint(tag)), strings.ToLower(key+":"+value), false) {
				return true
			}
		}
		return false
	}
}

// wildcard matches with a trailing or leading *; contains is for free text.
func wildcard(actual, pattern string, contains bool) bool {
	switch {
	case pattern == "*":
		return actual != ""
	case strings.HasPrefix(pattern, "*") && strings.HasSuffix(pattern, "*") && len(pattern) > 1:
		return strings.Contains(actual, strings.Trim(pattern, "*"))
	case strings.HasSuffix(pattern, "*"):
		return strings.HasPrefix(actual, strings.TrimSuffix(pattern, "*"))
	case strings.HasPrefix(pattern, "*"):
		return strings.HasSuffix(actual, strings.TrimPrefix(pattern, "*"))
	case contains:
		return strings.Contains(actual, pattern)
	}
	return actual == pattern
}

// ---- incidents (v2) -------------------------------------------------------

var severities = map[string]bool{"SEV-1": true, "SEV-2": true, "SEV-3": true, "SEV-4": true, "SEV-5": true, "UNKNOWN": true}
var incidentStates = map[string]bool{"active": true, "stable": true, "resolved": true}

func (s *server) showIncident(incident map[string]any) map[string]any {
	attributes := map[string]any{
		"title": incident["title"], "public_id": incident["public_id"], "customer_impacted": incident["customer_impacted"],
		"customer_impact_scope": incident["customer_impact_scope"], "severity": incident["severity"], "state": incident["state"],
		"fields": map[string]any{
			"severity": map[string]any{"type": "dropdown", "value": incident["severity"]},
			"state":    map[string]any{"type": "dropdown", "value": incident["state"]},
		},
	}
	for _, key := range []string{"created", "modified", "detected", "resolved"} {
		if value := str(incident, key); value != "" {
			attributes[key] = s.shown(value)
		} else {
			attributes[key] = nil
		}
	}
	return map[string]any{"id": incident["id"], "type": "incidents", "attributes": attributes}
}

func (s *server) ListIncidents(ctx context.Context, request generated.ListIncidentsRequestObject) (generated.ListIncidentsResponseObject, error) {
	incidents, err := s.all(ctx, "incidents")
	if err != nil {
		return nil, err
	}
	sort.SliceStable(incidents, func(i, j int) bool { return str(incidents[i], "created") > str(incidents[j], "created") })
	size, offset := 10, 0
	if request.Params.PageSize != nil {
		size = int(*request.Params.PageSize)
	}
	if request.Params.PageOffset != nil {
		offset = int(*request.Params.PageOffset)
	}
	data := []map[string]any{}
	for i := offset; i < len(incidents) && i < offset+size; i++ {
		data = append(data, s.showIncident(incidents[i]))
	}
	pagination := map[string]any{"offset": offset, "size": len(data)}
	if offset+size < len(incidents) {
		pagination["next_offset"] = offset + size
	}
	return reply{body: map[string]any{"data": data, "meta": map[string]any{"pagination": pagination}}}, nil
}

func (s *server) GetIncident(ctx context.Context, request generated.GetIncidentRequestObject) (generated.GetIncidentResponseObject, error) {
	incident, err := s.get(ctx, "incidents", string(request.IncidentId))
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusNotFound, "Incident not found"), nil
	}
	if err != nil {
		return nil, err
	}
	return reply{body: map[string]any{"data": s.showIncident(incident)}}, nil
}

// incidentInput reads a JSON:API incident body: data.type must be
// "incidents"; severity and state come from attributes.fields (or the
// top-level attributes Datadog also accepts).
func incidentInput(body map[string]any) (map[string]any, map[string]any, *reply) {
	data, _ := body["data"].(map[string]any)
	if str(data, "type") != "incidents" {
		bad := fail(http.StatusBadRequest, "data.type must be \"incidents\"")
		return nil, nil, &bad
	}
	attributes, _ := data["attributes"].(map[string]any)
	if attributes == nil {
		attributes = map[string]any{}
	}
	fields, _ := attributes["fields"].(map[string]any)
	values := map[string]any{}
	for _, name := range []string{"severity", "state"} {
		if field, ok := fields[name].(map[string]any); ok {
			values[name] = field["value"]
		} else if value, ok := attributes[name]; ok {
			values[name] = value
		}
	}
	return attributes, values, nil
}

func (s *server) CreateIncident(ctx context.Context, _ generated.CreateIncidentRequestObject) (generated.CreateIncidentResponseObject, error) {
	attributes, values, bad := incidentInput(bodyMap(ctx))
	if bad != nil {
		return *bad, nil
	}
	title, _ := attributes["title"].(string)
	if strings.TrimSpace(title) == "" {
		return fail(http.StatusBadRequest, "attributes.title is required"), nil
	}
	impacted, ok := attributes["customer_impacted"].(bool)
	if !ok {
		return fail(http.StatusBadRequest, "attributes.customer_impacted is required"), nil
	}
	severity, state := "UNKNOWN", "active"
	if value, ok := values["severity"].(string); ok {
		severity = value
	}
	if value, ok := values["state"].(string); ok {
		state = value
	}
	if !severities[severity] || !incidentStates[state] {
		return fail(http.StatusBadRequest, "severity must be SEV-1 to SEV-5 or UNKNOWN, and state active, stable or resolved"), nil
	}
	incidents, err := s.all(ctx, "incidents")
	if err != nil {
		return nil, err
	}
	publicID := 1.0
	for _, incident := range incidents {
		if n, _ := incident["public_id"].(float64); n >= publicID {
			publicID = n + 1
		}
	}
	id, err := s.ids.Next(ctx, "datadog.incident")
	if err != nil {
		return nil, err
	}
	now := s.now().Format(time.RFC3339)
	incident := map[string]any{
		"id": id, "public_id": publicID, "title": title, "customer_impacted": impacted,
		"severity": severity, "state": state, "created": now, "modified": now, "detected": now,
	}
	if scope, ok := attributes["customer_impact_scope"].(string); ok {
		incident["customer_impact_scope"] = scope
	}
	if state == "resolved" {
		incident["resolved"] = now
	}
	if err := s.put(ctx, "incidents", incident); err != nil {
		return nil, err
	}
	return reply{status: http.StatusCreated, body: map[string]any{"data": s.showIncident(incident)}}, nil
}

func (s *server) UpdateIncident(ctx context.Context, request generated.UpdateIncidentRequestObject) (generated.UpdateIncidentResponseObject, error) {
	incident, err := s.get(ctx, "incidents", string(request.IncidentId))
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusNotFound, "Incident not found"), nil
	}
	if err != nil {
		return nil, err
	}
	attributes, values, bad := incidentInput(bodyMap(ctx))
	if bad != nil {
		return *bad, nil
	}
	if value, ok := values["severity"].(string); ok {
		if !severities[value] {
			return fail(http.StatusBadRequest, "severity must be SEV-1 to SEV-5 or UNKNOWN"), nil
		}
		incident["severity"] = value
	}
	now := s.now().Format(time.RFC3339)
	if value, ok := values["state"].(string); ok {
		if !incidentStates[value] {
			return fail(http.StatusBadRequest, "state must be active, stable or resolved"), nil
		}
		if value == "resolved" && incident["state"] != "resolved" {
			incident["resolved"] = now
		}
		incident["state"] = value
	}
	for _, key := range []string{"title", "customer_impacted", "customer_impact_scope"} {
		if value, ok := attributes[key]; ok {
			incident[key] = value
		}
	}
	incident["modified"] = now
	if err := s.put(ctx, "incidents", incident); err != nil {
		return nil, err
	}
	return reply{body: map[string]any{"data": s.showIncident(incident)}}, nil
}

// ---- downtimes (v2) -------------------------------------------------------

func (s *server) showDowntime(downtime map[string]any) map[string]any {
	attributes := copyMap(downtime)
	delete(attributes, "id")
	schedule, _ := downtime["schedule"].(map[string]any)
	shownSchedule := map[string]any{}
	for key, value := range schedule {
		if text, ok := value.(string); ok {
			shownSchedule[key] = s.shown(text)
		} else {
			shownSchedule[key] = value
		}
	}
	attributes["schedule"] = shownSchedule
	for _, key := range []string{"created", "modified"} {
		if value := str(downtime, key); value != "" {
			attributes[key] = s.shown(value)
		}
	}
	status := "active"
	if start, err := parseTime(str(schedule, "start")); err == nil && start.After(s.now()) {
		status = "scheduled"
	}
	if end, err := parseTime(str(schedule, "end")); err == nil && end.Before(s.now()) {
		status = "ended"
	}
	attributes["status"] = status
	return map[string]any{"id": downtime["id"], "type": "downtime", "attributes": attributes}
}

func (s *server) downtimeCovers(downtime, monitor map[string]any) bool {
	if id, ok := monitorIDOf(downtime); ok {
		return id == recordID(monitor)
	}
	identifier, _ := downtime["monitor_identifier"].(map[string]any)
	tags, _ := identifier["monitor_tags"].([]any)
	wanted := make([]string, 0, len(tags))
	for _, tag := range tags {
		wanted = append(wanted, fmt.Sprint(tag))
	}
	return len(wanted) > 0 && hasAllTags(monitor["tags"], strings.Join(wanted, ","))
}

// CreateDowntime silences a monitor (by id or tags) for a scope. A start in
// the past or omitted means now; a monitor id must exist.
func (s *server) CreateDowntime(ctx context.Context, _ generated.CreateDowntimeRequestObject) (generated.CreateDowntimeResponseObject, error) {
	data, _ := bodyMap(ctx)["data"].(map[string]any)
	if str(data, "type") != "downtime" {
		return fail(http.StatusBadRequest, "data.type must be \"downtime\""), nil
	}
	attributes, _ := data["attributes"].(map[string]any)
	if strings.TrimSpace(str(attributes, "scope")) == "" {
		return fail(http.StatusBadRequest, "attributes.scope is required"), nil
	}
	identifier, _ := attributes["monitor_identifier"].(map[string]any)
	if identifier == nil {
		return fail(http.StatusBadRequest, "attributes.monitor_identifier is required"), nil
	}
	downtime := copyMap(attributes)
	if id, ok := monitorIDOf(downtime); ok {
		if _, err := s.get(ctx, "monitors", id); errors.Is(err, sql.ErrNoRows) {
			return fail(http.StatusBadRequest, "Monitor "+id+" not found"), nil
		} else if err != nil {
			return nil, err
		}
	}
	now := s.now()
	schedule := map[string]any{"start": now.Format(time.RFC3339)}
	if raw, ok := attributes["schedule"].(map[string]any); ok {
		for _, key := range []string{"start", "end"} {
			if text, ok := raw[key].(string); ok && text != "" {
				at, err := s.parseQueryTime(text)
				if err != nil {
					return fail(http.StatusBadRequest, "schedule."+key+": "+err.Error()), nil
				}
				schedule[key] = at.Format(time.RFC3339)
			}
		}
	}
	if end, ok := schedule["end"].(string); ok && end <= schedule["start"].(string) {
		return fail(http.StatusBadRequest, "schedule.end must be after schedule.start"), nil
	}
	id, err := s.ids.Next(ctx, "datadog.downtime")
	if err != nil {
		return nil, err
	}
	downtime["id"] = id
	downtime["schedule"] = schedule
	downtime["created"] = now.Format(time.RFC3339)
	downtime["modified"] = downtime["created"]
	if _, ok := downtime["display_timezone"]; !ok {
		downtime["display_timezone"] = "UTC"
	}
	if err := s.put(ctx, "downtimes", downtime); err != nil {
		return nil, err
	}
	return reply{body: map[string]any{"data": s.showDowntime(downtime)}}, nil
}
