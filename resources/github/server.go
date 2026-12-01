package github

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/github/generated"
	"github.com/getkin/kin-openapi/openapi3filter"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"
)

type server struct {
	db      *sql.DB
	clock   httpresource.Clock
	ids     httpresource.IDGenerator
	handler http.Handler
}

type responseMeta struct {
	now      time.Time
	location string
	link     string
}

type (
	responseMetaKey struct{}
	rawBodyKey      struct{}
	requestKey      struct{}
)

type statusError struct {
	status int
	body   generated.Error
}

func (e statusError) Error() string { return e.body.Message }

var _ generated.StrictServerInterface = (*server)(nil)

func newServer(ctx context.Context, dependencies httpresource.ServerDependencies) (*server, error) {
	if dependencies.DB == nil || dependencies.Clock == nil || dependencies.IDs == nil || dependencies.Secrets == nil {
		return nil, fmt.Errorf("github: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("github: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("github: synthetic token is empty")
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("github: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock, ids: dependencies.IDs}
	strict := generated.NewStrictHandler(impl, nil)
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{
			AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
				if !authorized(input.RequestValidationInput.Request.Header.Get("Authorization"), token) {
					return input.NewError(errors.New("bad credentials"))
				}
				return nil
			},
		},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			if httpresource.HandleRouteMiss(err, w, r) {
				return
			}
			status := opts.StatusCode
			if status == 0 {
				status = http.StatusBadRequest
			}
			writeError(w, status, providerErrorMessage(status, err), nil)
		},
	})
	inner := validator(generated.Handler(strict))
	impl.handler = http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		meta := &responseMeta{now: dependencies.Clock.Now()}
		ctx := context.WithValue(request.Context(), responseMetaKey{}, meta)
		ctx = context.WithValue(ctx, requestKey{}, request)
		if request.Body != nil && request.Body != http.NoBody && (request.Method == http.MethodPost || request.Method == http.MethodPatch) {
			raw, err := io.ReadAll(request.Body)
			_ = request.Body.Close()
			if err != nil {
				writeError(w, http.StatusBadRequest, "Problems parsing JSON", nil)
				return
			}
			request.Body = io.NopCloser(bytes.NewReader(raw))
			request.GetBody = func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(raw)), nil
			}
			request.ContentLength = int64(len(raw))
			ctx = context.WithValue(ctx, rawBodyKey{}, raw)
		}
		inner.ServeHTTP(&gitHubWriter{ResponseWriter: w, meta: meta}, request.WithContext(ctx))
	})
	return impl, nil
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

func (s *server) UsersGetAuthenticated(ctx context.Context, _ generated.UsersGetAuthenticatedRequestObject) (generated.UsersGetAuthenticatedResponseObject, error) {
	user, err := s.viewer(ctx)
	if err != nil {
		return userError(err)
	}
	return generated.UsersGetAuthenticated200JSONResponse(privateUser(user)), nil
}

func (s *server) RateLimitGet(ctx context.Context, _ generated.RateLimitGetRequestObject) (generated.RateLimitGetResponseObject, error) {
	return generated.RateLimitGet200JSONResponse(rateLimitOverview(requestNow(ctx, s.clock))), nil
}

func (s *server) ReposGet(ctx context.Context, request generated.ReposGetRequestObject) (generated.ReposGetResponseObject, error) {
	repo, owner, err := s.repoWithOwner(ctx, request.Owner, request.Repo)
	if err != nil {
		return repoError(err)
	}
	count, err := s.openIssueCount(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	return generated.ReposGet200JSONResponse(repositoryWire(repo, owner, count)), nil
}

func (s *server) ReposListBranches(ctx context.Context, request generated.ReposListBranchesRequestObject) (generated.ReposListBranchesResponseObject, error) {
	repo, _, err := s.repoWithOwner(ctx, request.Owner, request.Repo)
	if err != nil {
		return branchesError(err)
	}
	rows, err := s.branches(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	if request.Params.Protected != nil {
		filtered := make([]branchRow, 0, len(rows))
		for _, row := range rows {
			if row.Protected == *request.Params.Protected {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	page, perPage := clampPage(request.Params.Page, request.Params.PerPage)
	total := len(rows)
	rows = paginate(rows, page, perPage)
	setLink(ctx, linkHeader(repoAPIPath(repo)+"/branches", listQuery(ctx), page, perPage, total))
	out := make([]generated.Branch, 0, len(rows))
	for _, row := range rows {
		api := repoAPI(repo.Owner, repo.Name)
		out = append(out, generated.Branch{
			Name:      row.Name,
			Protected: row.Protected,
			Commit: struct {
				Sha string `json:"sha"`
				Url string `json:"url"`
			}{Sha: row.SHA, Url: api + "/commits/" + row.SHA},
		})
	}
	return generated.ReposListBranches200JSONResponse(out), nil
}

func (s *server) IssuesListForRepo(ctx context.Context, request generated.IssuesListForRepoRequestObject) (generated.IssuesListForRepoResponseObject, error) {
	repo, err := s.mustRepo(ctx, request.Owner, request.Repo)
	if err != nil {
		return issuesError(err)
	}
	state, err := normalizeState(request.Params.State, "Issue")
	if err != nil {
		return issuesError(err)
	}
	sortKey, err := normalizeIssueSort(request.Params.Sort)
	if err != nil {
		return issuesError(err)
	}
	direction, err := normalizeDirection(request.Params.Direction, "desc", "Issue")
	if err != nil {
		return issuesError(err)
	}
	var since *time.Time
	if request.Params.Since != nil && strings.TrimSpace(string(*request.Params.Since)) != "" {
		parsed, err := parseSince(string(*request.Params.Since))
		if err != nil {
			return issuesError(invalid("Issue", "since", "invalid"))
		}
		since = &parsed
	}
	creator := ""
	if request.Params.Creator != nil {
		creator = *request.Params.Creator
	}
	labels := []string(nil)
	if request.Params.Labels != nil {
		labels = splitLabels(string(*request.Params.Labels))
	}
	rows, err := s.issues(ctx, repo)
	if err != nil {
		return nil, err
	}
	rows = filterIssues(rows, state, creator, labels, since, false)
	sortIssues(rows, sortKey, direction)
	page, perPage := clampPage(request.Params.Page, request.Params.PerPage)
	total := len(rows)
	rows = paginate(rows, page, perPage)
	wire, err := s.issuePage(ctx, repo, rows)
	if err != nil {
		return issuesError(err)
	}
	setLink(ctx, linkHeader(repoAPIPath(repo)+"/issues", listQuery(ctx), page, perPage, total))
	return generated.IssuesListForRepo200JSONResponse(wire), nil
}

func (s *server) IssuesGet(ctx context.Context, request generated.IssuesGetRequestObject) (generated.IssuesGetResponseObject, error) {
	repo, err := s.mustRepo(ctx, request.Owner, request.Repo)
	if err != nil {
		return issueError(err)
	}
	issue, err := s.issueByNumber(ctx, repo, request.IssueNumber)
	if errors.Is(err, sql.ErrNoRows) {
		return issueError(notFound())
	}
	if err != nil {
		return nil, err
	}
	wire, err := s.oneIssue(ctx, repo, issue)
	if err != nil {
		return issueError(err)
	}
	return generated.IssuesGet200JSONResponse(wire), nil
}

func (s *server) IssuesCreate(ctx context.Context, request generated.IssuesCreateRequestObject) (generated.IssuesCreateResponseObject, error) {
	repo, err := s.mustRepo(ctx, request.Owner, request.Repo)
	if err != nil {
		return createIssueError(err)
	}
	fields, err := objectFields(rawBody(ctx))
	if err != nil {
		return createIssueError(badJSON())
	}
	title, err := requiredTitle(fields, "Issue")
	if err != nil {
		return createIssueError(err)
	}
	body, _, err := optionalText(fields, "body")
	if err != nil {
		return createIssueError(invalid("Issue", "body", "invalid"))
	}
	var labelNames []string
	if raw, ok := fields["labels"]; ok {
		labelNames, _, err = labelNamesFrom(raw)
		if err != nil {
			return createIssueError(err)
		}
	}
	issue, err := s.createIssue(ctx, repo, title, body, labelNames, nil)
	if err != nil {
		return createIssueError(err)
	}
	wire, err := s.oneIssue(ctx, repo, issue)
	if err != nil {
		return nil, err
	}
	setLocation(ctx, wire.Url)
	return generated.IssuesCreate201JSONResponse(wire), nil
}

func (s *server) IssuesUpdate(ctx context.Context, request generated.IssuesUpdateRequestObject) (generated.IssuesUpdateResponseObject, error) {
	repo, err := s.mustRepo(ctx, request.Owner, request.Repo)
	if err != nil {
		return updateIssueError(err)
	}
	fields, err := objectFields(rawBody(ctx))
	if err != nil {
		return updateIssueError(badJSON())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	issue, err := s.issueByNumberTx(ctx, tx, repo, request.IssueNumber)
	if errors.Is(err, sql.ErrNoRows) {
		return updateIssueError(notFound())
	}
	if err != nil {
		return nil, err
	}
	if raw, ok := fields["title"]; ok {
		title, present, err := decodeString(raw)
		if err != nil || !present || title == nil || strings.TrimSpace(*title) == "" {
			return updateIssueError(missingField("Issue", "title"))
		}
		issue.Title = *title
	}
	if raw, ok := fields["body"]; ok {
		body, _, err := decodeString(raw)
		if err != nil {
			return updateIssueError(invalid("Issue", "body", "invalid"))
		}
		issue.Body = body
	}
	if raw, ok := fields["labels"]; ok {
		names, _, err := labelNamesFrom(raw)
		if err != nil {
			return updateIssueError(err)
		}
		canonical, err := s.ensureLabels(ctx, tx, repo.ID, names)
		if err != nil {
			return updateIssueError(err)
		}
		issue.Labels = canonical
	}
	if raw, ok := fields["state"]; ok {
		state, present, err := decodeString(raw)
		if err != nil || !present || state == nil {
			return updateIssueError(invalid("Issue", "state", "invalid"))
		}
		next := *state
		if next != "open" && next != "closed" {
			return updateIssueError(invalid("Issue", "state", "invalid"))
		}
		if next != issue.State {
			reasonRaw, hasReason := fields["state_reason"]
			var reason *string
			if hasReason {
				decoded, _, err := decodeString(reasonRaw)
				if err != nil {
					return updateIssueError(invalid("Issue", "state_reason", "invalid"))
				}
				reason = decoded
			}
			now := formatTime(requestNow(ctx, s.clock))
			if next == "closed" {
				chosen := "completed"
				if reason != nil {
					if _, ok := closeReasons[*reason]; !ok {
						return updateIssueError(invalid("Issue", "state_reason", "invalid"))
					}
					chosen = *reason
				}
				issue.State = "closed"
				issue.StateReason = &chosen
				issue.ClosedAt = &now
			} else {
				if reason != nil && *reason != "reopened" {
					return updateIssueError(invalid("Issue", "state_reason", "invalid"))
				}
				reopened := "reopened"
				issue.State = "open"
				issue.StateReason = &reopened
				issue.ClosedAt = nil
			}
		}
	}
	issue.UpdatedAt = formatTime(requestNow(ctx, s.clock))
	if err := s.updateIssue(ctx, tx, repo.ID, issue); err != nil {
		return updateIssueError(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	wire, err := s.oneIssue(ctx, repo, issue)
	if err != nil {
		return nil, err
	}
	return generated.IssuesUpdate200JSONResponse(wire), nil
}

func (s *server) PullsList(ctx context.Context, request generated.PullsListRequestObject) (generated.PullsListResponseObject, error) {
	repo, owner, err := s.repoWithOwner(ctx, request.Owner, request.Repo)
	if err != nil {
		return pullsError(err)
	}
	state, err := normalizeState(request.Params.State, "PullRequest")
	if err != nil {
		return pullsError(err)
	}
	sortKey, err := normalizePullSort(request.Params.Sort)
	if err != nil {
		return pullsError(err)
	}
	direction, err := normalizeDirection(request.Params.Direction, pullDirectionDefault(sortKey), "PullRequest")
	if err != nil {
		return pullsError(err)
	}
	rows, err := s.issues(ctx, repo)
	if err != nil {
		return nil, err
	}
	rows = filterIssues(rows, state, "", nil, nil, true)
	head := ""
	if request.Params.Head != nil {
		head = *request.Params.Head
	}
	base := ""
	if request.Params.Base != nil {
		base = *request.Params.Base
	}
	orderKey := sortKey
	if sortKey == "long-running" {
		orderKey = "created"
	}
	rows = filterPulls(rows, repo.Owner, head, base, sortKey == "long-running", requestNow(ctx, s.clock))
	sortIssues(rows, orderKey, direction)
	page, perPage := clampPage(request.Params.Page, request.Params.PerPage)
	total := len(rows)
	rows = paginate(rows, page, perPage)
	wire, err := s.pullPage(ctx, repo, owner, rows)
	if err != nil {
		return pullsError(err)
	}
	setLink(ctx, linkHeader(repoAPIPath(repo)+"/pulls", listQuery(ctx), page, perPage, total))
	return generated.PullsList200JSONResponse(wire), nil
}

func (s *server) PullsGet(ctx context.Context, request generated.PullsGetRequestObject) (generated.PullsGetResponseObject, error) {
	repo, owner, err := s.repoWithOwner(ctx, request.Owner, request.Repo)
	if err != nil {
		return pullError(err)
	}
	issue, err := s.issueByNumber(ctx, repo, request.PullNumber)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && issue.PullRequest == nil) {
		return pullError(notFound())
	}
	if err != nil {
		return nil, err
	}
	wire, err := s.onePull(ctx, repo, owner, issue)
	if err != nil {
		return pullError(err)
	}
	return generated.PullsGet200JSONResponse(wire), nil
}

func (s *server) PullsCreate(ctx context.Context, request generated.PullsCreateRequestObject) (generated.PullsCreateResponseObject, error) {
	repo, err := s.mustRepo(ctx, request.Owner, request.Repo)
	if err != nil {
		return createPullError(err)
	}
	fields, err := objectFields(rawBody(ctx))
	if err != nil {
		return createPullError(badJSON())
	}
	title, err := requiredTitle(fields, "PullRequest")
	if err != nil {
		return createPullError(err)
	}
	headRaw, _, err := requiredRef(fields, "head")
	if err != nil {
		return createPullError(err)
	}
	baseRaw, _, err := requiredRef(fields, "base")
	if err != nil {
		return createPullError(err)
	}
	head, ok := resolveHead(repo.Owner, headRaw)
	if !ok {
		return createPullError(invalid("PullRequest", "head", "invalid"))
	}
	base := baseRaw
	branches, err := s.branches(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	if _, ok := branchByName(branches, head); !ok {
		return createPullError(invalid("PullRequest", "head", "invalid"))
	}
	if _, ok := branchByName(branches, base); !ok {
		return createPullError(invalid("PullRequest", "base", "invalid"))
	}
	if head == base {
		return createPullError(invalid("PullRequest", "head", "invalid"))
	}
	body, _, err := optionalText(fields, "body")
	if err != nil {
		return createPullError(invalid("PullRequest", "body", "invalid"))
	}
	draft := false
	if raw, ok := fields["draft"]; ok {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return createPullError(invalid("PullRequest", "draft", "invalid"))
		}
		if err := json.Unmarshal(raw, &draft); err != nil {
			return createPullError(invalid("PullRequest", "draft", "invalid"))
		}
	}
	pull := &fixturePull{Draft: draft, Head: head, Base: base}
	issue, err := s.createIssue(ctx, repo, title, body, nil, pull)
	if err != nil {
		return createPullError(err)
	}
	owner, err := s.accountByLogin(ctx, repo.Owner)
	if err != nil {
		return nil, err
	}
	wire, err := s.onePull(ctx, repo, owner, issue)
	if err != nil {
		return nil, err
	}
	setLocation(ctx, wire.Url)
	return generated.PullsCreate201JSONResponse(wire), nil
}

func (s *server) createIssue(ctx context.Context, repo fixtureRepo, title string, body *string, labelNames []string, pull *fixturePull) (fixtureIssue, error) {
	viewer, err := s.viewer(ctx)
	if err != nil {
		return fixtureIssue{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fixtureIssue{}, err
	}
	defer tx.Rollback()
	labels, err := s.ensureLabels(ctx, tx, repo.ID, labelNames)
	if err != nil {
		return fixtureIssue{}, err
	}
	number, err := s.nextNumber(ctx, tx, repo.ID)
	if err != nil {
		return fixtureIssue{}, err
	}
	id, err := s.nextID(ctx, tx, "issue")
	if err != nil {
		return fixtureIssue{}, err
	}
	if pull != nil {
		pullID, err := s.nextID(ctx, tx, "pull")
		if err != nil {
			return fixtureIssue{}, err
		}
		pull.ID = pullID
	}
	now := formatTime(requestNow(ctx, s.clock))
	issue := fixtureIssue{
		ID: id, Repository: repo.fullName(), Number: number, Title: title, Body: body,
		State: "open", Locked: false, Comments: 0, AuthorAssociation: "MEMBER",
		User: viewer.Login, Labels: labels, CreatedAt: now, UpdatedAt: now, PullRequest: pull,
	}
	if err := s.insertIssue(ctx, tx, repo, issue); err != nil {
		return fixtureIssue{}, err
	}
	if err := tx.Commit(); err != nil {
		return fixtureIssue{}, err
	}
	return issue, nil
}

func (s *server) repoWithOwner(ctx context.Context, owner, name string) (fixtureRepo, account, error) {
	repo, err := s.mustRepo(ctx, owner, name)
	if err != nil {
		return fixtureRepo{}, account{}, err
	}
	ownerAccount, err := s.accountByLogin(ctx, repo.Owner)
	if err != nil {
		return fixtureRepo{}, account{}, err
	}
	return repo, ownerAccount, nil
}

func (s *server) mustRepo(ctx context.Context, owner, name string) (fixtureRepo, error) {
	repo, err := s.repository(ctx, owner, name)
	if errors.Is(err, sql.ErrNoRows) {
		return fixtureRepo{}, notFound()
	}
	return repo, err
}

func (s *server) issuePage(ctx context.Context, repo fixtureRepo, rows []fixtureIssue) ([]generated.Issue, error) {
	if len(rows) == 0 {
		return []generated.Issue{}, nil
	}
	labels, users, err := s.wireLookups(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	out := make([]generated.Issue, 0, len(rows))
	for _, row := range rows {
		author, ok := users[row.User]
		if !ok {
			return nil, fmt.Errorf("github: issue %d author %s is missing", row.ID, row.User)
		}
		wire, err := issueWire(repo, row, author, labels)
		if err != nil {
			return nil, err
		}
		out = append(out, wire)
	}
	return out, nil
}

func (s *server) oneIssue(ctx context.Context, repo fixtureRepo, issue fixtureIssue) (generated.Issue, error) {
	page, err := s.issuePage(ctx, repo, []fixtureIssue{issue})
	if err != nil {
		return generated.Issue{}, err
	}
	return page[0], nil
}

func (s *server) pullPage(ctx context.Context, repo fixtureRepo, owner account, rows []fixtureIssue) ([]generated.PullRequest, error) {
	if len(rows) == 0 {
		return []generated.PullRequest{}, nil
	}
	labels, users, err := s.wireLookups(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	branches, err := s.branches(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	out := make([]generated.PullRequest, 0, len(rows))
	for _, row := range rows {
		author, ok := users[row.User]
		if !ok {
			return nil, fmt.Errorf("github: pull %d author %s is missing", row.ID, row.User)
		}
		wire, err := pullWire(repo, row, owner, author, labels, branches)
		if err != nil {
			return nil, err
		}
		out = append(out, wire)
	}
	return out, nil
}

func (s *server) onePull(ctx context.Context, repo fixtureRepo, owner account, issue fixtureIssue) (generated.PullRequest, error) {
	page, err := s.pullPage(ctx, repo, owner, []fixtureIssue{issue})
	if err != nil {
		return generated.PullRequest{}, err
	}
	return page[0], nil
}

func (s *server) wireLookups(ctx context.Context, repoID int64) (map[string]fixtureLabel, map[string]account, error) {
	labels, err := s.labels(ctx, repoID)
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, login, type, site_admin, name, created_at, updated_at FROM users`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	users := map[string]account{}
	for rows.Next() {
		var user account
		var siteAdmin int
		if err := rows.Scan(&user.ID, &user.Login, &user.Type, &siteAdmin, &user.Name, &user.CreatedAt, &user.UpdatedAt); err != nil {
			return nil, nil, err
		}
		user.SiteAdmin = siteAdmin != 0
		users[user.Login] = user
	}
	return labels, users, rows.Err()
}

func (s *server) issueByNumberTx(ctx context.Context, tx *sql.Tx, repo fixtureRepo, number int64) (fixtureIssue, error) {
	row := tx.QueryRowContext(ctx, `SELECT id, ?, number, title, body, state, state_reason, locked, comments, author_association, user_login, labels, created_at, updated_at, closed_at, pull_request
		FROM issues WHERE repository_id = ? AND number = ?`, repo.fullName(), repo.ID, number)
	return scanIssue(row)
}

func authorized(header, token string) bool {
	scheme, value, ok := strings.Cut(strings.TrimSpace(header), " ")
	if !ok || value != token || strings.Contains(value, " ") {
		return false
	}
	scheme = strings.ToLower(scheme)
	return scheme == "bearer" || scheme == "token"
}

func requestNow(ctx context.Context, clock httpresource.Clock) time.Time {
	if meta, ok := ctx.Value(responseMetaKey{}).(*responseMeta); ok && meta != nil {
		return meta.now
	}
	return clock.Now()
}

func rawBody(ctx context.Context) []byte {
	raw, _ := ctx.Value(rawBodyKey{}).([]byte)
	return raw
}

func setLink(ctx context.Context, link string) {
	if meta, ok := ctx.Value(responseMetaKey{}).(*responseMeta); ok && meta != nil {
		meta.link = link
	}
}

func setLocation(ctx context.Context, location string) {
	if meta, ok := ctx.Value(responseMetaKey{}).(*responseMeta); ok && meta != nil {
		meta.location = location
	}
}

func listQuery(ctx context.Context) url.Values {
	query := url.Values{}
	request, _ := ctx.Value(requestKey{}).(*http.Request)
	if request != nil {
		for key, values := range request.URL.Query() {
			query[key] = append([]string(nil), values...)
		}
	}
	return query
}

func repoAPIPath(repo fixtureRepo) string {
	return "/repos/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name)
}

func notFound() error {
	return statusError{status: http.StatusNotFound, body: generated.Error{Message: "Not Found", DocumentationUrl: docsURL, Status: "404"}}
}

func badJSON() error {
	return statusError{status: http.StatusBadRequest, body: generated.Error{Message: "Problems parsing JSON", DocumentationUrl: docsURL, Status: "400"}}
}

func invalid(resource, field, code string) error {
	details := []generated.ErrorDetail{{Resource: resource, Field: field, Code: code}}
	return statusError{status: http.StatusUnprocessableEntity, body: generated.Error{
		Message: "Validation Failed", DocumentationUrl: docsURL, Status: "422", Errors: &details,
	}}
}

func missingField(resource, field string) error {
	return invalid(resource, field, "missing_field")
}

func statusBody(err error) (generated.Error, int, bool) {
	var status statusError
	if errors.As(err, &status) {
		return status.body, status.status, true
	}
	if errors.Is(err, sql.ErrNoRows) {
		body, code, _ := statusBody(notFound())
		return body, code, true
	}
	return generated.Error{}, 0, false
}

func userError(err error) (generated.UsersGetAuthenticatedResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.UsersGetAuthenticateddefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func repoError(err error) (generated.ReposGetResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.ReposGetdefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func branchesError(err error) (generated.ReposListBranchesResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.ReposListBranchesdefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func issuesError(err error) (generated.IssuesListForRepoResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.IssuesListForRepodefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func issueError(err error) (generated.IssuesGetResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.IssuesGetdefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func createIssueError(err error) (generated.IssuesCreateResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.IssuesCreatedefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func updateIssueError(err error) (generated.IssuesUpdateResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.IssuesUpdatedefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func pullsError(err error) (generated.PullsListResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.PullsListdefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func pullError(err error) (generated.PullsGetResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.PullsGetdefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func createPullError(err error) (generated.PullsCreateResponseObject, error) {
	if body, status, ok := statusBody(err); ok {
		return generated.PullsCreatedefaultJSONResponse{Body: body, StatusCode: status}, nil
	}
	return nil, err
}

func objectFields(raw []byte) (map[string]json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("empty body")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var fields map[string]json.RawMessage
	if err := decoder.Decode(&fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, errors.New("null body")
	}
	return fields, nil
}

func requiredTitle(fields map[string]json.RawMessage, resource string) (string, error) {
	raw, ok := fields["title"]
	if !ok {
		return "", missingField(resource, "title")
	}
	value, present, err := decodeString(raw)
	if err != nil || !present || value == nil || strings.TrimSpace(*value) == "" {
		return "", missingField(resource, "title")
	}
	return *value, nil
}

func requiredRef(fields map[string]json.RawMessage, field string) (string, bool, error) {
	raw, ok := fields[field]
	if !ok {
		return "", false, missingField("PullRequest", field)
	}
	value, present, err := decodeString(raw)
	if err != nil || !present || value == nil || strings.TrimSpace(*value) == "" {
		return "", false, missingField("PullRequest", field)
	}
	return *value, true, nil
}

func optionalText(fields map[string]json.RawMessage, field string) (*string, bool, error) {
	raw, ok := fields[field]
	if !ok {
		return nil, false, nil
	}
	return decodeString(raw)
}

func decodeString(raw json.RawMessage) (*string, bool, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, true, nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, false, err
	}
	return &value, true, nil
}

func labelNamesFrom(raw json.RawMessage) ([]string, bool, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, false, invalid("Issue", "labels", "invalid")
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return nil, false, invalid("Issue", "labels", "invalid")
	}
	return nonNilStrings(names), true, nil
}

func providerErrorMessage(status int, err error) string {
	if status == http.StatusUnauthorized {
		return "Bad credentials"
	}
	text := ""
	if err != nil {
		text = err.Error()
	}
	if strings.Contains(text, "decode") || strings.Contains(text, "JSON") || strings.Contains(text, "EOF") {
		return "Problems parsing JSON"
	}
	if status == http.StatusNotFound {
		return "Not Found"
	}
	return "Bad Request"
}

func writeError(w http.ResponseWriter, status int, message string, details *[]generated.ErrorDetail) {
	body := generated.Error{Message: message, DocumentationUrl: docsURL, Status: strconv.Itoa(status), Errors: details}
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(body)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func rateLimitOverview(now time.Time) generated.RateLimitOverview {
	reset := now.UTC().Truncate(time.Second).Add(time.Hour).Unix()
	limit := func(value int64) generated.RateLimit {
		return generated.RateLimit{Limit: value, Used: 0, Remaining: value, Reset: reset}
	}
	core := limit(5000)
	return generated.RateLimitOverview{
		Rate: core,
		Resources: generated.RateLimitResources{
			Core: core, Search: limit(30), Graphql: limit(5000), IntegrationManifest: limit(5000),
			SourceImport: limit(100), ActionsRunnerRegistration: limit(10000), Scim: limit(15000),
			DependencySnapshots: limit(100), CodeSearch: limit(10), CodeScanningAutofix: limit(10),
		},
	}
}

type gitHubWriter struct {
	http.ResponseWriter
	meta  *responseMeta
	wrote bool
}

func (w *gitHubWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.wrote = true
	header := w.Header()
	header.Set("Content-Type", "application/json; charset=utf-8")
	header.Set("X-GitHub-Media-Type", "github.v3")
	header.Set("X-GitHub-Api-Version-Selected", resourceVersion)
	header.Set("X-RateLimit-Limit", "5000")
	header.Set("X-RateLimit-Remaining", "5000")
	header.Set("X-RateLimit-Used", "0")
	header.Set("X-RateLimit-Resource", "core")
	reset := w.meta.now.UTC().Truncate(time.Second).Add(time.Hour).Unix()
	header.Set("X-RateLimit-Reset", strconv.FormatInt(reset, 10))
	if w.meta.location != "" {
		header.Set("Location", w.meta.location)
	}
	if w.meta.link != "" {
		header.Set("Link", w.meta.link)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *gitHubWriter) Write(body []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}
