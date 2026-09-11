package monid

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/monid/generated"
	"github.com/getkin/kin-openapi/openapi3filter"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"
)

type server struct {
	db      *sql.DB
	clock   httpresource.Clock
	ids     httpresource.IDGenerator
	handler http.Handler
}

var _ generated.StrictServerInterface = (*server)(nil)

type jsonResponse struct {
	status int
	body   any
}

func (r jsonResponse) write(w http.ResponseWriter) error {
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	if r.body == nil {
		w.WriteHeader(status)
		return nil
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(r.body)
}

func (r jsonResponse) VisitAuthWhoamiResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitAuthWorkspacesResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitDiscoverResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitInspectResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitRunCreateResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitRunsListResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitRunsGetResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitRunsStopResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitWalletBalanceResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitWalletActivitiesResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitPublicCategoriesResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitPublicEndpointsResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": status, "message": message})
}

func errorBody(status int, message string) map[string]any {
	return map[string]any{"code": status, "message": message}
}

func newServer(ctx context.Context, dependencies httpresource.ServerDependencies) (*server, error) {
	if dependencies.DB == nil || dependencies.Clock == nil || dependencies.IDs == nil || dependencies.Secrets == nil {
		return nil, fmt.Errorf("monid: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("monid: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("monid: synthetic token is empty")
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("monid: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock, ids: dependencies.IDs}
	strict := generated.NewStrictHandler(impl, nil)
	generatedHandler := generated.Handler(strict)
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{
			AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
				header := input.RequestValidationInput.Request.Header.Get("Authorization")
				if header != "Bearer "+token {
					return input.NewError(errors.New("invalid synthetic bearer token"))
				}
				return nil
			},
		},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, _ *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			status := opts.StatusCode
			if status == 0 {
				status = http.StatusBadRequest
			}
			writeError(w, status, err.Error())
		},
	})
	impl.handler = validator(generatedHandler)
	return impl, nil
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

func (s *server) AuthWhoami(ctx context.Context, _ generated.AuthWhoamiRequestObject) (generated.AuthWhoamiResponseObject, error) {
	user, err := loadMetadata(ctx, s.db, "user")
	if err != nil {
		return nil, err
	}
	workspace, err := loadMetadata(ctx, s.db, "workspace")
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: map[string]any{"user": user, "workspace": workspace}}, nil
}

func (s *server) AuthWorkspaces(ctx context.Context, _ generated.AuthWorkspacesRequestObject) (generated.AuthWorkspacesResponseObject, error) {
	workspace, err := loadMetadata(ctx, s.db, "workspace")
	if err != nil {
		return nil, err
	}
	item := map[string]any{"workspaceId": workspace["workspaceId"]}
	if slug, ok := workspace["slug"]; ok {
		item["slug"] = slug
	} else {
		item["slug"] = nil
	}
	return jsonResponse{body: map[string]any{"workspaces": []any{item}}}, nil
}

func (s *server) Discover(ctx context.Context, request generated.DiscoverRequestObject) (generated.DiscoverResponseObject, error) {
	if request.Body == nil || strings.TrimSpace(request.Body.Query) == "" {
		return jsonResponse{status: http.StatusBadRequest, body: errorBody(400, "query is required")}, nil
	}
	limit := 5
	if request.Body.Limit != nil {
		limit = *request.Body.Limit
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 40 {
		limit = 40
	}
	minScore := 0.2
	if request.Body.MinScore != nil {
		minScore = float64(*request.Body.MinScore)
	}
	endpoints, err := listJSON(ctx, s.db, `SELECT body FROM endpoints ORDER BY provider, endpoint`)
	if err != nil {
		return nil, err
	}
	query := request.Body.Query
	type ranked struct {
		score float64
		item  map[string]any
	}
	matches := []ranked{}
	for _, endpoint := range endpoints {
		score := discoverScore(query, endpoint)
		if score < minScore {
			continue
		}
		matches = append(matches, ranked{score: score, item: endpoint})
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	if len(matches) > limit {
		matches = matches[:limit]
	}
	results := make([]map[string]any, 0, len(matches))
	for _, match := range matches {
		results = append(results, discoverCard(match.item, match.score))
	}
	return jsonResponse{body: map[string]any{"results": results, "query": query, "count": len(results)}}, nil
}

func (s *server) Inspect(ctx context.Context, request generated.InspectRequestObject) (generated.InspectResponseObject, error) {
	if request.Body == nil {
		return jsonResponse{status: http.StatusBadRequest, body: errorBody(400, "provider and endpoint are required")}, nil
	}
	item, err := getEndpoint(ctx, s.db, request.Body.Provider, request.Body.Endpoint)
	if errors.Is(err, sql.ErrNoRows) {
		return jsonResponse{status: http.StatusNotFound, body: errorBody(404, "endpoint not found for provider")}, nil
	}
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: inspectView(item)}, nil
}

func (s *server) RunCreate(ctx context.Context, request generated.RunCreateRequestObject) (generated.RunCreateResponseObject, error) {
	if request.Body == nil {
		return jsonResponse{status: http.StatusBadRequest, body: errorBody(400, "provider and endpoint are required")}, nil
	}
	input := map[string]any{}
	if request.Body.Input != nil {
		input = map[string]any(*request.Body.Input)
	}
	endpoint, err := getEndpoint(ctx, s.db, request.Body.Provider, request.Body.Endpoint)
	if errors.Is(err, sql.ErrNoRows) {
		return jsonResponse{status: http.StatusNotFound, body: errorBody(404, "endpoint not found for provider")}, nil
	}
	if err != nil {
		return nil, err
	}
	run, err := s.executeRun(ctx, endpoint, input)
	if err != nil {
		return nil, err
	}
	status := http.StatusOK
	if strings.EqualFold(stringValue(endpoint["execution"]), "async") {
		status = http.StatusAccepted
	} else if nested, ok := run["providerResponse"].(map[string]any); ok {
		if code := intValue(nested["httpStatus"]); code >= 400 {
			status = code
			if code == http.StatusPaymentRequired {
				status = http.StatusBadGateway
			}
		}
	}
	return jsonResponse{status: status, body: run}, nil
}

func (s *server) RunsList(ctx context.Context, request generated.RunsListRequestObject) (generated.RunsListResponseObject, error) {
	items, err := listJSON(ctx, s.db, `SELECT body FROM runs ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	if request.Params.Status != nil && string(*request.Params.Status) != "" {
		wanted := string(*request.Params.Status)
		filtered := items[:0]
		for _, item := range items {
			if stringValue(item["status"]) == wanted {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	limit := 10
	if request.Params.Limit != nil && *request.Params.Limit > 0 {
		limit = *request.Params.Limit
	}
	offset, err := decodeCursor(request.Params.Cursor)
	if err != nil {
		return jsonResponse{status: http.StatusBadRequest, body: errorBody(400, err.Error())}, nil
	}
	page, cursor := paginate(items, offset, limit)
	return jsonResponse{body: map[string]any{"items": page, "cursor": cursor}}, nil
}

func (s *server) RunsGet(ctx context.Context, request generated.RunsGetRequestObject) (generated.RunsGetResponseObject, error) {
	item, err := scanJSON(s.db.QueryRowContext(ctx, `SELECT body FROM runs WHERE id=?`, string(request.RunId)))
	if errors.Is(err, sql.ErrNoRows) {
		return jsonResponse{status: http.StatusNotFound, body: errorBody(404, "run not found")}, nil
	}
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: item}, nil
}

func (s *server) RunsStop(ctx context.Context, request generated.RunsStopRequestObject) (generated.RunsStopResponseObject, error) {
	item, err := scanJSON(s.db.QueryRowContext(ctx, `SELECT body FROM runs WHERE id=?`, string(request.RunId)))
	if errors.Is(err, sql.ErrNoRows) {
		return jsonResponse{status: http.StatusNotFound, body: errorBody(404, "run not found")}, nil
	}
	if err != nil {
		return nil, err
	}
	status := stringValue(item["status"])
	switch status {
	case "READY", "RUNNING":
	default:
		return jsonResponse{status: http.StatusConflict, body: errorBody(409, "run cannot be stopped")}, nil
	}
	now := s.clock.Now().UTC().Format(time.RFC3339Nano)
	item["status"] = "STOPPING"
	item["stoppable"] = false
	if err := saveRun(ctx, s.db, item); err != nil {
		return nil, err
	}
	item["status"] = "STOPPED"
	item["completedAt"] = now
	item["billedUnits"] = 0
	item["resultCount"] = 0
	if err := saveRun(ctx, s.db, item); err != nil {
		return nil, err
	}
	return jsonResponse{status: http.StatusAccepted, body: map[string]any{
		"runId": item["runId"], "status": "STOPPING", "message": "Stop requested",
	}}, nil
}

func (s *server) WalletBalance(ctx context.Context, _ generated.WalletBalanceRequestObject) (generated.WalletBalanceResponseObject, error) {
	wallet, err := loadMetadata(ctx, s.db, "wallet")
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: wallet}, nil
}

func (s *server) WalletActivities(ctx context.Context, request generated.WalletActivitiesRequestObject) (generated.WalletActivitiesResponseObject, error) {
	items, err := listJSON(ctx, s.db, `SELECT body FROM activities ORDER BY id`)
	if err != nil {
		return nil, err
	}
	limit := 25
	if request.Params.Limit != nil && *request.Params.Limit > 0 {
		limit = *request.Params.Limit
	}
	if limit > 25 {
		limit = 25
	}
	offset, err := decodeCursor(request.Params.Cursor)
	if err != nil {
		return jsonResponse{status: http.StatusBadRequest, body: errorBody(400, err.Error())}, nil
	}
	page, cursor := paginate(items, offset, limit)
	return jsonResponse{body: map[string]any{"items": page, "cursor": cursor}}, nil
}

func (s *server) PublicCategories(ctx context.Context, _ generated.PublicCategoriesRequestObject) (generated.PublicCategoriesResponseObject, error) {
	categories, err := listJSON(ctx, s.db, `SELECT body FROM categories ORDER BY id`)
	if err != nil {
		return nil, err
	}
	endpoints, err := listJSON(ctx, s.db, `SELECT body FROM endpoints`)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(categories))
	for _, category := range categories {
		item := cloneMap(category)
		item["endpointCount"] = countCategory(endpoints, stringValue(category["id"]))
		items = append(items, item)
	}
	return jsonResponse{body: map[string]any{"items": items, "totalEndpointCount": len(endpoints)}}, nil
}

func (s *server) PublicEndpoints(ctx context.Context, request generated.PublicEndpointsRequestObject) (generated.PublicEndpointsResponseObject, error) {
	items, err := listJSON(ctx, s.db, `SELECT body FROM endpoints ORDER BY provider, endpoint`)
	if err != nil {
		return nil, err
	}
	if request.Params.Category != nil && strings.TrimSpace(*request.Params.Category) != "" {
		wanted := strings.TrimSpace(*request.Params.Category)
		filtered := items[:0]
		for _, item := range items {
			if hasCategory(item, wanted) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	limit := 24
	if request.Params.Limit != nil && *request.Params.Limit > 0 {
		limit = *request.Params.Limit
	}
	if limit > 100 {
		limit = 100
	}
	offset, err := decodeCursor(request.Params.Cursor)
	if err != nil {
		return jsonResponse{status: http.StatusBadRequest, body: errorBody(400, err.Error())}, nil
	}
	cards := make([]map[string]any, 0, len(items))
	for _, item := range items {
		cards = append(cards, publicEndpointView(item))
	}
	page, cursor := paginate(cards, offset, limit)
	return jsonResponse{body: map[string]any{"items": page, "cursor": cursor, "total": len(cards)}}, nil
}

func (s *server) executeRun(ctx context.Context, endpoint, input map[string]any) (map[string]any, error) {
	id, err := s.ids.Next(ctx, "monid.run")
	if err != nil {
		return nil, err
	}
	now := s.clock.Now().UTC()
	stamp := now.Format(time.RFC3339Nano)
	provider := stringValue(endpoint["provider"])
	path := stringValue(endpoint["endpoint"])
	run := map[string]any{
		"runId":     id,
		"caller":    "USER#synthetic",
		"provider":  provider,
		"endpoint":  path,
		"status":    "COMPLETED",
		"input":     input,
		"createdAt": stamp,
		"startedAt": stamp,
	}
	if name := stringValue(endpoint["providerDisplayName"]); name != "" {
		run["providerName"] = name
	}
	if price, ok := endpoint["price"]; ok {
		run["price"] = price
	}
	async := strings.EqualFold(stringValue(endpoint["execution"]), "async")
	if async {
		run["status"] = "READY"
		run["stoppable"] = true
		delete(run, "startedAt")
		if err := insertRun(ctx, s.db, run); err != nil {
			return nil, err
		}
		return run, nil
	}
	result, err := matchResult(ctx, s.db, provider, path, input)
	if err != nil {
		return nil, err
	}
	httpStatus := 404
	var output any
	if result != nil {
		if raw, ok := result["httpStatus"]; ok {
			httpStatus = intValue(raw)
		} else {
			httpStatus = 200
		}
		if value, exists := result["output"]; exists {
			output = value
		}
	}
	run["output"] = output
	run["providerResponse"] = map[string]any{"httpStatus": httpStatus}
	if errBody, ok := result["error"].(map[string]any); ok && httpStatus >= 400 {
		run["providerResponse"] = map[string]any{"httpStatus": httpStatus, "error": errBody}
	}
	units := 0.0
	if httpStatus < 400 {
		units = 1
	}
	run["billedUnits"] = units
	run["resultCount"] = units
	run["completedAt"] = stamp
	if err := insertRun(ctx, s.db, run); err != nil {
		return nil, err
	}
	return run, nil
}

func insertRun(ctx context.Context, db *sql.DB, run map[string]any) error {
	raw, err := json.Marshal(run)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO runs(id, created_at, body) VALUES(?, ?, ?)`, stringValue(run["runId"]), stringValue(run["createdAt"]), string(raw))
	return err
}

func saveRun(ctx context.Context, db *sql.DB, run map[string]any) error {
	raw, err := json.Marshal(run)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE runs SET body=? WHERE id=?`, string(raw), stringValue(run["runId"]))
	return err
}

func getEndpoint(ctx context.Context, db *sql.DB, provider, endpoint string) (map[string]any, error) {
	return scanJSON(db.QueryRowContext(ctx, `SELECT body FROM endpoints WHERE provider=? AND endpoint=?`, provider, endpoint))
}

func matchResult(ctx context.Context, db *sql.DB, provider, endpoint string, input map[string]any) (map[string]any, error) {
	items, err := listJSON(ctx, db, `SELECT body FROM results WHERE provider=? AND endpoint=? ORDER BY id`, provider, endpoint)
	if err != nil {
		return nil, err
	}
	var fallback map[string]any
	for _, item := range items {
		when, _ := item["when"].(map[string]any)
		if len(when) == 0 {
			if fallback == nil {
				fallback = item
			}
			continue
		}
		if inputMatches(when, input) {
			return item, nil
		}
	}
	return fallback, nil
}

func inputMatches(when, input map[string]any) bool {
	for key, wanted := range when {
		if !valueMatches(wanted, input[key]) {
			return false
		}
	}
	return true
}

func valueMatches(wanted, got any) bool {
	if wanted == nil {
		return got == nil
	}
	switch typed := wanted.(type) {
	case []any:
		gotList, ok := got.([]any)
		if !ok {
			return false
		}
		for _, item := range typed {
			found := false
			for _, candidate := range gotList {
				if valueMatches(item, candidate) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	case map[string]any:
		gotMap, ok := got.(map[string]any)
		if !ok {
			return false
		}
		return inputMatches(typed, gotMap)
	default:
		return strings.EqualFold(strings.TrimSpace(fmt.Sprint(wanted)), strings.TrimSpace(fmt.Sprint(got)))
	}
}

func discoverScore(query string, endpoint map[string]any) float64 {
	tokens := strings.Fields(strings.ToLower(query))
	if len(tokens) == 0 {
		return 0
	}
	haystack := strings.ToLower(strings.Join([]string{
		stringValue(endpoint["provider"]),
		stringValue(endpoint["providerDisplayName"]),
		stringValue(endpoint["endpoint"]),
		stringValue(endpoint["displayName"]),
		stringValue(endpoint["displayDescription"]),
		stringValue(endpoint["description"]),
		strings.Join(stringSlice(endpoint["tags"]), " "),
		strings.Join(stringSlice(endpoint["categories"]), " "),
	}, " "))
	matched := 0
	for _, token := range tokens {
		if strings.Contains(haystack, token) {
			matched++
		}
	}
	return float64(matched) / float64(len(tokens))
}

func discoverCard(endpoint map[string]any, score float64) map[string]any {
	card := map[string]any{
		"provider":    endpoint["provider"],
		"endpoint":    endpoint["endpoint"],
		"description": firstNonEmpty(stringValue(endpoint["displayDescription"]), stringValue(endpoint["description"])),
		"score":       score,
		"tags":        stringSlice(endpoint["tags"]),
		"scoreBreakdown": map[string]any{
			"querierScore": score,
		},
	}
	if name := stringValue(endpoint["providerDisplayName"]); name != "" {
		card["providerName"] = name
	}
	if price, ok := endpoint["price"]; ok {
		card["price"] = price
	}
	return card
}

func inspectView(endpoint map[string]any) map[string]any {
	provider := stringValue(endpoint["provider"])
	path := stringValue(endpoint["endpoint"])
	view := map[string]any{
		"id":          provider + ":" + path,
		"provider":    provider,
		"endpoint":    path,
		"description": firstNonEmpty(stringValue(endpoint["description"]), stringValue(endpoint["displayDescription"])),
		"tags":        stringSlice(endpoint["tags"]),
	}
	if name := stringValue(endpoint["providerDisplayName"]); name != "" {
		view["providerName"] = name
	}
	if method := stringValue(endpoint["method"]); method != "" {
		view["method"] = method
	}
	if summary := firstNonEmpty(stringValue(endpoint["summary"]), stringValue(endpoint["displayName"])); summary != "" {
		view["summary"] = summary
	}
	if input, ok := endpoint["input"]; ok {
		view["input"] = input
	}
	if price, ok := endpoint["price"]; ok {
		view["price"] = price
	}
	if doc := stringValue(endpoint["docUrl"]); doc != "" {
		view["docUrl"] = doc
	}
	if notes := stringSlice(endpoint["notes"]); len(notes) > 0 {
		view["notes"] = notes
	}
	return view
}

func publicEndpointView(endpoint map[string]any) map[string]any {
	view := map[string]any{
		"provider": endpoint["provider"],
		"endpoint": endpoint["endpoint"],
	}
	for _, key := range []string{
		"providerDisplayName", "providerDisplayDescription", "displayName", "displayDescription",
		"price", "tags", "categories", "supportedX402Networks",
	} {
		if value, ok := endpoint[key]; ok {
			view[key] = value
		}
	}
	if view["tags"] == nil {
		view["tags"] = []string{}
	}
	if view["categories"] == nil {
		view["categories"] = []string{}
	}
	if view["supportedX402Networks"] == nil {
		view["supportedX402Networks"] = []string{}
	}
	return view
}

func hasCategory(endpoint map[string]any, wanted string) bool {
	if stringValue(endpoint["provider"]) == wanted {
		return true
	}
	for _, category := range stringSlice(endpoint["categories"]) {
		if category == wanted {
			return true
		}
	}
	return false
}

func countCategory(endpoints []map[string]any, id string) int {
	count := 0
	for _, endpoint := range endpoints {
		if hasCategory(endpoint, id) {
			count++
		}
	}
	return count
}

func paginate(items []map[string]any, offset, limit int) ([]map[string]any, any) {
	if offset < 0 {
		offset = 0
	}
	if offset > len(items) {
		offset = len(items)
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	page := items[offset:end]
	if page == nil {
		page = []map[string]any{}
	}
	if end < len(items) {
		return page, encodeCursor(end)
	}
	return page, nil
}

func encodeCursor(offset int) string {
	return base64.StdEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
}

func decodeCursor(raw *string) (int, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return 0, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(*raw)
	if err != nil {
		return 0, fmt.Errorf("invalid cursor")
	}
	offset, err := strconv.Atoi(string(decoded))
	if err != nil || offset < 0 {
		return 0, fmt.Errorf("invalid cursor")
	}
	return offset, nil
}

func cloneMap(item map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range item {
		out[key] = value
	}
	return out
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	default:
		if value == nil {
			return ""
		}
		return fmt.Sprint(value)
	}
}

func intValue(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int32:
		return int(typed)
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case float32:
		return int(typed)
	case json.Number:
		n, _ := typed.Int64()
		return int(n)
	default:
		n, _ := strconv.Atoi(fmt.Sprint(value))
		return n
	}
}

func stringSlice(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			out = append(out, stringValue(item))
		}
		return out
	default:
		return []string{}
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
