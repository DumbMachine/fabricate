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

var errInsufficientFunds = errors.New("insufficient wallet balance")

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(generated.Error{Code: status, Message: message})
}

func apiError(status int, message string) generated.Error {
	return generated.Error{Code: status, Message: message}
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
	user, err := loadTyped[generated.AuthUser](ctx, s.db, "user")
	if err != nil {
		return nil, err
	}
	workspace, err := loadTyped[generated.AuthWorkspace](ctx, s.db, "workspace")
	if err != nil {
		return nil, err
	}
	return generated.AuthWhoami200JSONResponse{User: user, Workspace: &workspace}, nil
}

func (s *server) AuthWorkspaces(ctx context.Context, _ generated.AuthWorkspacesRequestObject) (generated.AuthWorkspacesResponseObject, error) {
	workspace, err := loadTyped[generated.AuthWorkspace](ctx, s.db, "workspace")
	if err != nil {
		return nil, err
	}
	return generated.AuthWorkspaces200JSONResponse{Workspaces: []generated.WorkspaceListItem{{
		WorkspaceId: workspace.WorkspaceId,
		Slug:        optionalString(workspace.Slug),
	}}}, nil
}

func (s *server) Discover(ctx context.Context, request generated.DiscoverRequestObject) (generated.DiscoverResponseObject, error) {
	if request.Body == nil || strings.TrimSpace(request.Body.Query) == "" {
		return generated.DiscoverdefaultJSONResponse{StatusCode: http.StatusBadRequest, Body: apiError(400, "query is required")}, nil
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
	minScore := float32(0.2)
	if request.Body.MinScore != nil {
		minScore = *request.Body.MinScore
	}
	endpoints, err := listTyped[catalogEndpoint](ctx, s.db, `SELECT body FROM endpoints ORDER BY provider, endpoint`)
	if err != nil {
		return nil, err
	}
	type ranked struct {
		score    float32
		endpoint catalogEndpoint
	}
	matches := []ranked{}
	for _, endpoint := range endpoints {
		score := endpoint.score(request.Body.Query)
		if score < minScore {
			continue
		}
		matches = append(matches, ranked{score: score, endpoint: endpoint})
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	if len(matches) > limit {
		matches = matches[:limit]
	}
	results := make([]generated.DiscoverResult, 0, len(matches))
	for _, match := range matches {
		results = append(results, match.endpoint.discover(match.score))
	}
	return generated.Discover200JSONResponse{
		Results: results,
		Query:   request.Body.Query,
		Count:   float32(len(results)),
	}, nil
}

func (s *server) Inspect(ctx context.Context, request generated.InspectRequestObject) (generated.InspectResponseObject, error) {
	if request.Body == nil {
		return generated.InspectdefaultJSONResponse{StatusCode: http.StatusBadRequest, Body: apiError(400, "provider and endpoint are required")}, nil
	}
	endpoint, err := getEndpoint(ctx, s.db, request.Body.Provider, request.Body.Endpoint)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.InspectdefaultJSONResponse{StatusCode: http.StatusNotFound, Body: apiError(404, "endpoint not found for provider")}, nil
	}
	if err != nil {
		return nil, err
	}
	return generated.Inspect200JSONResponse(endpoint.inspect()), nil
}

func (s *server) RunCreate(ctx context.Context, request generated.RunCreateRequestObject) (generated.RunCreateResponseObject, error) {
	if request.Body == nil {
		return generated.RunCreatedefaultJSONResponse{StatusCode: http.StatusBadRequest, Body: apiError(400, "provider and endpoint are required")}, nil
	}
	input := generated.JSONMap{}
	if request.Body.Input != nil {
		input = *request.Body.Input
	}
	endpoint, err := getEndpoint(ctx, s.db, request.Body.Provider, request.Body.Endpoint)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.RunCreatedefaultJSONResponse{StatusCode: http.StatusNotFound, Body: apiError(404, "endpoint not found for provider")}, nil
	}
	if err != nil {
		return nil, err
	}
	run, err := s.executeRun(ctx, endpoint, input)
	if errors.Is(err, errInsufficientFunds) {
		return generated.RunCreatedefaultJSONResponse{StatusCode: http.StatusPaymentRequired, Body: apiError(402, errInsufficientFunds.Error())}, nil
	}
	if err != nil {
		return nil, err
	}
	return generated.RunCreate200JSONResponse(run), nil
}

func (s *server) RunsList(ctx context.Context, request generated.RunsListRequestObject) (generated.RunsListResponseObject, error) {
	items, err := listTyped[generated.Run](ctx, s.db, `SELECT body FROM runs ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	if request.Params.Status != nil && string(*request.Params.Status) != "" {
		wanted := string(*request.Params.Status)
		filtered := items[:0]
		for _, item := range items {
			if item.Status == wanted {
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
		return generated.RunsListdefaultJSONResponse{StatusCode: http.StatusBadRequest, Body: apiError(400, err.Error())}, nil
	}
	page, cursor := paginate(items, offset, limit)
	return generated.RunsList200JSONResponse{Items: page, Cursor: cursor}, nil
}

func (s *server) RunsGet(ctx context.Context, request generated.RunsGetRequestObject) (generated.RunsGetResponseObject, error) {
	item, err := scanTyped[generated.Run](s.db.QueryRowContext(ctx, `SELECT body FROM runs WHERE id=?`, string(request.RunId)))
	if errors.Is(err, sql.ErrNoRows) {
		return generated.RunsGetdefaultJSONResponse{StatusCode: http.StatusNotFound, Body: apiError(404, "run not found")}, nil
	}
	if err != nil {
		return nil, err
	}
	return generated.RunsGet200JSONResponse(item), nil
}

func (s *server) RunsStop(ctx context.Context, request generated.RunsStopRequestObject) (generated.RunsStopResponseObject, error) {
	_, err := scanTyped[generated.Run](s.db.QueryRowContext(ctx, `SELECT body FROM runs WHERE id=?`, string(request.RunId)))
	if errors.Is(err, sql.ErrNoRows) {
		return generated.RunsStopdefaultJSONResponse{StatusCode: http.StatusNotFound, Body: apiError(404, "run not found")}, nil
	}
	if err != nil {
		return nil, err
	}
	return generated.RunsStopdefaultJSONResponse{StatusCode: http.StatusConflict, Body: apiError(409, "run cannot be stopped")}, nil
}

func (s *server) WalletBalance(ctx context.Context, _ generated.WalletBalanceRequestObject) (generated.WalletBalanceResponseObject, error) {
	wallet, err := loadTyped[generated.WalletBalance](ctx, s.db, "wallet")
	if err != nil {
		return nil, err
	}
	return generated.WalletBalance200JSONResponse(wallet), nil
}

func (s *server) WalletActivities(ctx context.Context, request generated.WalletActivitiesRequestObject) (generated.WalletActivitiesResponseObject, error) {
	items, err := listTyped[generated.WalletActivity](ctx, s.db, `SELECT body FROM activities ORDER BY id`)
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
		return generated.WalletActivitiesdefaultJSONResponse{StatusCode: http.StatusBadRequest, Body: apiError(400, err.Error())}, nil
	}
	page, cursor := paginate(items, offset, limit)
	return generated.WalletActivities200JSONResponse{Items: page, Cursor: cursor}, nil
}

func (s *server) PublicCategories(ctx context.Context, _ generated.PublicCategoriesRequestObject) (generated.PublicCategoriesResponseObject, error) {
	categories, err := listTyped[categoryRecord](ctx, s.db, `SELECT body FROM categories ORDER BY id`)
	if err != nil {
		return nil, err
	}
	endpoints, err := listTyped[catalogEndpoint](ctx, s.db, `SELECT body FROM endpoints`)
	if err != nil {
		return nil, err
	}
	items := make([]generated.Category, 0, len(categories))
	for _, category := range categories {
		count := 0
		for _, endpoint := range endpoints {
			if endpoint.hasCategory(category.ID) {
				count++
			}
		}
		items = append(items, category.public(count))
	}
	return generated.PublicCategories200JSONResponse{Items: items, TotalEndpointCount: len(endpoints)}, nil
}

func (s *server) PublicEndpoints(ctx context.Context, request generated.PublicEndpointsRequestObject) (generated.PublicEndpointsResponseObject, error) {
	endpoints, err := listTyped[catalogEndpoint](ctx, s.db, `SELECT body FROM endpoints ORDER BY provider, endpoint`)
	if err != nil {
		return nil, err
	}
	if request.Params.Category != nil && strings.TrimSpace(*request.Params.Category) != "" {
		wanted := strings.TrimSpace(*request.Params.Category)
		filtered := endpoints[:0]
		for _, endpoint := range endpoints {
			if endpoint.hasCategory(wanted) {
				filtered = append(filtered, endpoint)
			}
		}
		endpoints = filtered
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
		return generated.PublicEndpointsdefaultJSONResponse{StatusCode: http.StatusBadRequest, Body: apiError(400, err.Error())}, nil
	}
	cards := make([]generated.PublicEndpoint, 0, len(endpoints))
	for _, endpoint := range endpoints {
		cards = append(cards, endpoint.public())
	}
	page, cursor := paginate(cards, offset, limit)
	total := len(cards)
	return generated.PublicEndpoints200JSONResponse{Items: page, Cursor: cursor, Total: &total}, nil
}

func (s *server) executeRun(ctx context.Context, endpoint catalogEndpoint, input generated.JSONMap) (generated.Run, error) {
	id, err := s.ids.Next(ctx, "monid.run")
	if err != nil {
		return generated.Run{}, err
	}
	result, err := matchResult(ctx, s.db, endpoint.Provider, endpoint.Endpoint, input)
	if err != nil {
		return generated.Run{}, err
	}
	httpStatus := 404
	var output any
	var providerError *generated.JSONMap
	if result != nil {
		httpStatus = result.HTTPStatus
		output = result.Output
		if httpStatus >= 400 && result.Error != nil {
			providerError = &result.Error
		}
	}
	units := float32(0)
	if httpStatus < 400 {
		units = 1
	}
	now := s.clock.Now().UTC()
	run := generated.Run{
		RunId:            id,
		Caller:           optionalString("USER#synthetic"),
		Provider:         endpoint.Provider,
		ProviderName:     optionalString(endpoint.ProviderName),
		Endpoint:         endpoint.Endpoint,
		Status:           "COMPLETED",
		Output:           output,
		Price:            endpoint.Price,
		BilledUnits:      &units,
		ResultCount:      &units,
		CreatedAt:        now,
		StartedAt:        &now,
		CompletedAt:      &now,
		ProviderResponse: &generated.ProviderResponse{HttpStatus: &httpStatus, Error: providerError},
	}
	if len(input) > 0 {
		run.Input = &input
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return generated.Run{}, err
	}
	defer tx.Rollback()
	if units > 0 {
		if err := debitWallet(ctx, tx, s.ids, now, endpoint.Price); err != nil {
			return generated.Run{}, err
		}
	}
	if err := insertJSON(ctx, tx, `INSERT INTO runs(id, created_at, body) VALUES(?, ?, ?)`, run.RunId, run.CreatedAt.Format(time.RFC3339Nano), run); err != nil {
		return generated.Run{}, err
	}
	if err := tx.Commit(); err != nil {
		return generated.Run{}, err
	}
	return run, nil
}

func debitWallet(ctx context.Context, tx *sql.Tx, ids httpresource.IDGenerator, now time.Time, price *generated.Price) error {
	cost := priceAmount(price)
	if cost == 0 {
		return nil
	}
	wallet, err := loadTyped[generated.WalletBalance](ctx, tx, "wallet")
	if err != nil {
		return err
	}
	if wallet.Balance.Value < cost {
		return errInsufficientFunds
	}
	wallet.Balance.Value -= cost
	if err := saveMetadata(ctx, tx, "wallet", wallet); err != nil {
		return err
	}
	activityID, err := ids.Next(ctx, "monid.activity")
	if err != nil {
		return err
	}
	kind := "Spend"
	activity := generated.WalletActivity{
		Id:        activityID,
		Type:      &kind,
		Amount:    cost,
		Currency:  wallet.Balance.Currency,
		CreatedAt: &now,
	}
	return insertJSON(ctx, tx, `INSERT INTO activities(id, body) VALUES(?, ?)`, activity.Id, activity)
}

func priceAmount(price *generated.Price) float32 {
	if price == nil || price.Amount == nil {
		return 0
	}
	return price.Amount.Value
}

func getEndpoint(ctx context.Context, db queryer, provider, endpoint string) (catalogEndpoint, error) {
	return scanTyped[catalogEndpoint](db.QueryRowContext(ctx, `SELECT body FROM endpoints WHERE provider=? AND endpoint=?`, provider, endpoint))
}

func matchResult(ctx context.Context, db queryer, provider, endpoint string, input generated.JSONMap) (*resultRecord, error) {
	items, err := listTyped[resultRecord](ctx, db, `SELECT body FROM results WHERE provider=? AND endpoint=? ORDER BY id`, provider, endpoint)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if inputMatches(items[i].When, input) {
			return &items[i], nil
		}
	}
	return nil, nil
}

func inputMatches(when map[string]string, input generated.JSONMap) bool {
	if len(when) == 0 {
		return false
	}
	for key, wanted := range when {
		if !strings.EqualFold(strings.TrimSpace(wanted), inputString(input, key)) {
			return false
		}
	}
	return true
}

func inputString(input generated.JSONMap, key string) string {
	if input == nil {
		return ""
	}
	value, ok := input[key]
	if !ok || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func paginate[T any](items []T, offset, limit int) ([]T, *string) {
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
		page = []T{}
	}
	if end < len(items) {
		cursor := encodeCursor(end)
		return page, &cursor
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
