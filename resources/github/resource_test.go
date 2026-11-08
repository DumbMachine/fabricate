package github

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/github/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const testToken = "fab_github_test_token"

var testNow = time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)

type testSecrets map[string]string

func (s testSecrets) Get(_ context.Context, key string) (string, error) {
	value, ok := s[key]
	if !ok {
		return "", fmt.Errorf("missing secret %s", key)
	}
	return value, nil
}

type testIDs struct {
	mu sync.Mutex
	n  int
}

func (ids *testIDs) Next(_ context.Context, kind string) (string, error) {
	ids.mu.Lock()
	defer ids.mu.Unlock()
	ids.n++
	return fmt.Sprintf("fab-%s-%06d", kind, ids.n), nil
}

func loadScenario(t *testing.T, name string) scenario.Document {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("scenarios", name))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := scenario.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func openTestDB(t *testing.T, doc scenario.Document) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "github.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	codec := scenarioCodec{}
	if err := codec.Initialize(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err := codec.Load(context.Background(), db, doc); err != nil {
		t.Fatal(err)
	}
	return db
}

func newTestHandler(t *testing.T, db *sql.DB) http.Handler {
	t.Helper()
	server, err := NewResource().NewServer(context.Background(), httpresource.ServerDependencies{
		DB: db, Clock: httpresource.FixedClock{Time: testNow},
		IDs: &testIDs{}, Secrets: testSecrets{"token": testToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(context.Background()) })
	return server.Handler()
}

func request(t *testing.T, handler http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	return requestAuth(t, handler, method, path, body, bearer(token))
}

func requestAuth(t *testing.T, handler http.Handler, method, path, body, authorization string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func bearer(token string) string {
	if token == "" {
		return ""
	}
	return "Bearer " + token
}

func mustJSON[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(recorder.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode %d %s: %v", recorder.Code, recorder.Body.String(), err)
	}
	return value
}

func TestScenariosValidateAndRoundTrip(t *testing.T) {
	for _, name := range []string{"minimal.v1.json", "acme-engineering.v1.json"} {
		t.Run(name, func(t *testing.T) {
			doc := loadScenario(t, name)
			codec := scenarioCodec{}
			if err := codec.Validate(context.Background(), doc); err != nil {
				t.Fatal(err)
			}
			db := openTestDB(t, doc)
			dumped, err := codec.Dump(context.Background(), db, doc.Metadata())
			if err != nil {
				t.Fatal(err)
			}
			before, err := scenario.CanonicalJSON(doc)
			if err != nil {
				t.Fatal(err)
			}
			after, err := scenario.CanonicalJSON(dumped)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatalf("load/dump changed the baseline:\nbefore=%s\nafter=%s", before, after)
			}
		})
	}
}

func TestScenarioRejectsUnknownFieldsAndInconsistentState(t *testing.T) {
	doc := loadScenario(t, "minimal.v1.json")
	codec := scenarioCodec{}
	var state map[string]any
	if err := json.Unmarshal(doc.State, &state); err != nil {
		t.Fatal(err)
	}
	state["extra"] = true
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	doc.State = raw
	if err := codec.Validate(context.Background(), doc); err == nil {
		t.Fatal("expected unknown state field to fail validation")
	}

	doc = loadScenario(t, "acme-engineering.v1.json")
	if err := json.Unmarshal(doc.State, &state); err != nil {
		t.Fatal(err)
	}
	issues := state["issues"].([]any)
	issue := issues[0].(map[string]any)
	issue["closedAt"] = "2026-01-09T09:00:00Z"
	issues[0] = issue
	state["issues"] = issues
	raw, err = json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	doc.State = raw
	if err := codec.Validate(context.Background(), doc); err == nil {
		t.Fatal("expected an open issue with closedAt to fail validation")
	}
}

func TestCompiledOpenAPIContractIsValid(t *testing.T) {
	resource := NewResource()
	spec, err := generated.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation.OperationID == "" {
				t.Fatalf("%s %s has no operationId", method, path)
			}
			if previous, exists := seen[operation.OperationID]; exists {
				t.Fatalf("operationId %q is duplicated by %s and %s %s", operation.OperationID, previous, method, path)
			}
			seen[operation.OperationID] = method + " " + path
		}
	}
	if len(seen) != 11 {
		t.Fatalf("compiled operation count = %d, want 11 (%v)", len(seen), seen)
	}
	for _, path := range []string{"GET /user", "GET /rate_limit", "GET /repos/{owner}/{repo}", "GET /repos/{owner}/{repo}/branches", "GET /repos/{owner}/{repo}/issues", "POST /repos/{owner}/{repo}/issues", "GET /repos/{owner}/{repo}/issues/{issue_number}", "PATCH /repos/{owner}/{repo}/issues/{issue_number}", "GET /repos/{owner}/{repo}/pulls", "POST /repos/{owner}/{repo}/pulls", "GET /repos/{owner}/{repo}/pulls/{pull_number}"} {
		found := false
		for _, got := range seen {
			if got == path {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing operation %s in %v", path, seen)
		}
	}
	contract := resource.Contract()
	if got, want := resource.Descriptor().OpenAPIDigest, scenario.Digest(contract.OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
	if got := resource.Descriptor().ProviderHosts; len(got) != 1 || got[0] != "api.github.com" {
		t.Fatalf("hosts = %v", got)
	}
	docs, err := resource.ScenarioDocuments()
	if err != nil {
		t.Fatal(err)
	}
	if ids := scenario.IDs(docs); len(ids) != 2 || ids[0] != "github.acme-engineering.v1" || ids[1] != "github.minimal.v1" {
		t.Fatalf("scenarios = %v", ids)
	}
}

func TestAuthenticationAndReadSurface(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-engineering.v1.json")))

	missing := request(t, handler, http.MethodGet, "/user", "", "")
	if missing.Code != http.StatusUnauthorized {
		t.Fatalf("missing token = %d %s", missing.Code, missing.Body.String())
	}
	missingBody := mustJSON[generated.Error](t, missing)
	if missingBody.Message != "Bad credentials" || missingBody.DocumentationUrl != "https://docs.github.com/rest" || missingBody.Status != "401" || missingBody.Errors != nil {
		t.Fatalf("missing token body = %+v", missingBody)
	}
	wrong := request(t, handler, http.MethodGet, "/user", "", "nope")
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d %s", wrong.Code, wrong.Body.String())
	}
	tokenScheme := requestAuth(t, handler, http.MethodGet, "/user", "", "token "+testToken)
	if tokenScheme.Code != http.StatusOK {
		t.Fatalf("token scheme = %d %s", tokenScheme.Code, tokenScheme.Body.String())
	}

	user := mustJSON[generated.PrivateUser](t, request(t, handler, http.MethodGet, "/user", "", testToken))
	if user.Login != "acme-operator" || user.Id != 101 || user.Type != "User" || user.SiteAdmin {
		t.Fatalf("viewer = %+v", user)
	}
	if user.Name == nil || *user.Name != "Acme Operator" || user.Hireable != nil || user.Bio != nil {
		t.Fatalf("private profile = %+v", user)
	}
	headers := request(t, handler, http.MethodGet, "/rate_limit", "", testToken)
	if headers.Code != http.StatusOK {
		t.Fatal(headers.Body.String())
	}
	if headers.Header().Get("X-GitHub-Media-Type") != "github.v3" || headers.Header().Get("X-GitHub-Api-Version-Selected") != "2022-11-28" {
		t.Fatalf("github headers = %v", headers.Header())
	}
	if headers.Header().Get("X-RateLimit-Limit") != "5000" || headers.Header().Get("X-RateLimit-Remaining") != "5000" || headers.Header().Get("X-RateLimit-Used") != "0" || headers.Header().Get("X-RateLimit-Resource") != "core" {
		t.Fatalf("rate headers = %v", headers.Header())
	}
	overview := mustJSON[generated.RateLimitOverview](t, headers)
	if overview.Resources.Core.Limit != 5000 || overview.Rate.Limit != 5000 || overview.Resources.Core.Remaining != 5000 || overview.Resources.Search.Limit != 30 {
		t.Fatalf("rate limit = %+v", overview)
	}

	missingRepo := request(t, handler, http.MethodGet, "/repos/acme/missing", "", testToken)
	if missingRepo.Code != http.StatusNotFound || !strings.Contains(missingRepo.Body.String(), `"message":"Not Found"`) {
		t.Fatalf("missing repo = %d %s", missingRepo.Code, missingRepo.Body.String())
	}
	repo := mustJSON[generated.Repository](t, request(t, handler, http.MethodGet, "/repos/ACME/Web", "", testToken))
	if repo.FullName != "acme/web" || repo.Owner.Login != "acme" || repo.Owner.Type != "Organization" || repo.DefaultBranch != "main" || repo.OpenIssuesCount != 6 {
		t.Fatalf("repo = %+v", repo)
	}
	branches := mustJSON[[]generated.Branch](t, request(t, handler, http.MethodGet, "/repos/acme/web/branches", "", testToken))
	if len(branches) != 3 || branches[0].Name != "fix-login" || branches[1].Name != "main" || !branches[1].Protected || branches[1].Commit.Sha != "c300000000000000000000000000000000000002" {
		t.Fatalf("branches = %+v", branches)
	}
}

func TestCreateIssueAndPullAreVisible(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-engineering.v1.json")))

	created := request(t, handler, http.MethodPost, "/repos/acme/web/issues", `{"title":"Checkout fails on retry","body":"The retry drops the cart.","labels":["bug","regression"]}`, testToken)
	if created.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", created.Code, created.Body.String())
	}
	issue := mustJSON[generated.Issue](t, created)
	if issue.Number != 9 || issue.User.Login != "acme-operator" || issue.State != "open" || issue.PullRequest != nil || created.Header().Get("Location") != issue.Url {
		t.Fatalf("created = %+v location %s", issue, created.Header().Get("Location"))
	}
	if len(issue.Labels) != 2 || issue.Labels[0].Name != "bug" || issue.Labels[1].Name != "regression" || issue.Labels[1].Color != "ededed" || issue.Labels[1].Default {
		t.Fatalf("labels = %+v", issue.Labels)
	}
	if issue.Body == nil || *issue.Body != "The retry drops the cart." || issue.CreatedAt != "2026-03-15T12:00:00Z" {
		t.Fatalf("body/time = %+v", issue)
	}

	listed := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=all&sort=created&direction=desc&per_page=100", "", testToken))
	if listed[0].Number != 9 {
		t.Fatalf("new issue is not first: %+v", numbers(listed))
	}

	pull := request(t, handler, http.MethodPost, "/repos/acme/web/pulls", `{"title":"Retry the checkout","head":"fix-login","base":"main","body":"Retries keep the cart.","draft":true}`, testToken)
	if pull.Code != http.StatusCreated {
		t.Fatalf("pull = %d %s", pull.Code, pull.Body.String())
	}
	createdPull := mustJSON[generated.PullRequest](t, pull)
	if createdPull.Number != 10 || !createdPull.Draft || createdPull.Head.Ref != "fix-login" || createdPull.Head.Sha != "c300000000000000000000000000000000000001" || createdPull.Base.Ref != "main" || createdPull.Head.Label != "acme:fix-login" {
		t.Fatalf("pull = %+v", createdPull)
	}
	pulls := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/web/pulls?state=all&sort=created&direction=desc&per_page=100", "", testToken))
	if pulls[0].Number != 10 {
		t.Fatalf("new pull is not first: %+v", pullNumbers(pulls))
	}
	issues := mustJSON[[]map[string]any](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=all&sort=created&direction=desc&per_page=1", "", testToken))
	pullKey, _ := issues[0]["pull_request"].(map[string]any)
	if issues[0]["number"] != float64(10) || pullKey["html_url"] != "https://github.com/acme/web/pull/10" {
		t.Fatalf("issue list pull = %#v", issues[0])
	}
	plain := request(t, handler, http.MethodGet, "/repos/acme/web/pulls/1", "", testToken)
	if plain.Code != http.StatusNotFound {
		t.Fatalf("plain issue as pull = %d %s", plain.Code, plain.Body.String())
	}
	asIssue := mustJSON[map[string]any](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues/2", "", testToken))
	if _, ok := asIssue["pull_request"].(map[string]any); !ok || asIssue["html_url"] != "https://github.com/acme/web/pull/2" {
		t.Fatalf("pr as issue = %#v", asIssue)
	}
	plainIssue := mustJSON[map[string]any](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues/1", "", testToken))
	if _, ok := plainIssue["pull_request"]; ok {
		t.Fatalf("plain issue includes pull_request: %#v", plainIssue)
	}
}

func TestIssueUpdateChangesStateAndTimestamps(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-engineering.v1.json")))
	closed := mustJSON[generated.Issue](t, request(t, handler, http.MethodPatch, "/repos/acme/web/issues/1", `{"state":"closed"}`, testToken))
	if closed.State != "closed" || closed.StateReason == nil || *closed.StateReason != "completed" || closed.ClosedAt == nil || *closed.ClosedAt != "2026-03-15T12:00:00Z" || closed.UpdatedAt != "2026-03-15T12:00:00Z" {
		t.Fatalf("closed = %+v", closed)
	}
	reopened := mustJSON[generated.Issue](t, request(t, handler, http.MethodPatch, "/repos/acme/web/issues/1", `{"state":"open","state_reason":"reopened","title":"Login redirect still drops the session"}`, testToken))
	if reopened.State != "open" || reopened.ClosedAt != nil || reopened.StateReason == nil || *reopened.StateReason != "reopened" || reopened.Title != "Login redirect still drops the session" {
		t.Fatalf("reopened = %+v", reopened)
	}
	duplicate := mustJSON[generated.Issue](t, request(t, handler, http.MethodPatch, "/repos/acme/web/issues/1", `{"state":"closed","state_reason":"duplicate"}`, testToken))
	if duplicate.StateReason == nil || *duplicate.StateReason != "duplicate" {
		t.Fatalf("duplicate = %+v", duplicate)
	}
}

func TestValidationErrorsUseGitHubBodies(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-engineering.v1.json")))
	cases := []struct {
		method, path, body, field string
	}{
		{http.MethodPost, "/repos/acme/web/issues", `{}`, "title"},
		{http.MethodPost, "/repos/acme/web/pulls", `{"head":"fix-login","base":"main"}`, "title"},
		{http.MethodPost, "/repos/acme/web/pulls", `{"title":"Missing head","head":"no-such-branch","base":"main"}`, "head"},
		{http.MethodPost, "/repos/acme/web/pulls", `{"title":"Same branch","head":"main","base":"main"}`, "head"},
		{http.MethodPost, "/repos/acme/web/pulls", `{"title":"Other owner","head":"someone:fix-login","base":"main"}`, "head"},
		{http.MethodPatch, "/repos/acme/web/issues/1", `{"state":"archived"}`, "state"},
	}
	for _, tc := range cases {
		response := request(t, handler, tc.method, tc.path, tc.body, testToken)
		if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"message":"Validation Failed"`) || !strings.Contains(response.Body.String(), `"field":"`+tc.field+`"`) {
			t.Fatalf("%s %s %s = %d %s", tc.method, tc.path, tc.body, response.Code, response.Body.String())
		}
	}
	since := request(t, handler, http.MethodGet, "/repos/acme/web/issues?since=yesterday", "", testToken)
	if since.Code != http.StatusUnprocessableEntity || !strings.Contains(since.Body.String(), `"field":"since"`) {
		t.Fatalf("since = %d %s", since.Code, since.Body.String())
	}
}

func TestPaginationLinkHeader(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-engineering.v1.json")))
	page := request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=open&sort=created&direction=desc&per_page=1", "", testToken)
	if page.Code != http.StatusOK {
		t.Fatal(page.Body.String())
	}
	link := page.Header().Get("Link")
	if !strings.Contains(link, `rel="next"`) || !strings.Contains(link, "https://api.github.com/repos/acme/web/issues?") || !strings.Contains(link, "per_page=1") || !strings.Contains(link, "page=2") {
		t.Fatalf("link = %s", link)
	}
	issues := mustJSON[[]generated.Issue](t, page)
	if len(issues) != 1 || issues[0].Number != 8 {
		t.Fatalf("first page = %+v", issues)
	}
	second := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=open&sort=created&direction=desc&per_page=1&page=2", "", testToken))
	if len(second) != 1 || second[0].Number != 7 {
		t.Fatalf("second page = %+v", second)
	}
	past := request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=open&page=50", "", testToken)
	if past.Code != http.StatusOK || strings.TrimSpace(past.Body.String()) != "[]" {
		t.Fatalf("past end = %d %s", past.Code, past.Body.String())
	}
	clamped := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=all&per_page=500", "", testToken))
	if len(clamped) != 8 {
		t.Fatalf("clamped page length = %d", len(clamped))
	}
	onePage := request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=all&per_page=100", "", testToken)
	if onePage.Header().Get("Link") != "" {
		t.Fatalf("unexpected link %s", onePage.Header().Get("Link"))
	}
}

func TestTwoGitHubInstancesAreIsolated(t *testing.T) {
	doc := loadScenario(t, "minimal.v1.json")
	first := newTestHandler(t, openTestDB(t, doc))
	second := newTestHandler(t, openTestDB(t, doc))
	created := request(t, first, http.MethodPost, "/repos/acme/app/issues", `{"title":"Only on the first copy"}`, testToken)
	if created.Code != http.StatusCreated {
		t.Fatal(created.Body.String())
	}
	other := mustJSON[[]generated.Issue](t, request(t, second, http.MethodGet, "/repos/acme/app/issues?state=all", "", testToken))
	if len(other) != 0 {
		t.Fatalf("second instance saw %d issues", len(other))
	}
}

func TestAPIFixLoginBranchAcceptsPulls(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-engineering.v1.json")))
	branches := mustJSON[[]generated.Branch](t, request(t, handler, http.MethodGet, "/repos/acme/api/branches", "", testToken))
	var fixLogin *generated.Branch
	for i := range branches {
		if branches[i].Name == "fix-login" {
			fixLogin = &branches[i]
		}
	}
	if fixLogin == nil || fixLogin.Commit.Sha != "a100000000000000000000000000000000000003" || branches[0].Name != "fix-login" {
		t.Fatalf("api branches = %+v", branches)
	}
	for _, body := range []string{
		`{"title":"Fix login against main","head":"fix-login","base":"main"}`,
		`{"title":"Fix login against the release","head":"fix-login","base":"release-2026-01"}`,
	} {
		created := request(t, handler, http.MethodPost, "/repos/acme/api/pulls", body, testToken)
		if created.Code != http.StatusCreated {
			t.Fatalf("create %s = %d %s", body, created.Code, created.Body.String())
		}
		pull := mustJSON[generated.PullRequest](t, created)
		if pull.Head.Ref != "fix-login" || pull.Head.Sha != fixLogin.Commit.Sha {
			t.Fatalf("pull = %+v", pull)
		}
	}
}

func TestPullRequestIDDiffersFromIssueID(t *testing.T) {
	doc := loadScenario(t, "acme-engineering.v1.json")
	db := openTestDB(t, doc)
	handler := newTestHandler(t, db)

	assertDistinctStablePull(t, handler, "/repos/acme/web", 2)

	created := request(t, handler, http.MethodPost, "/repos/acme/api/pulls", `{"title":"Allocated pull id","head":"fix-login","base":"main"}`, testToken)
	if created.Code != http.StatusCreated {
		t.Fatal(created.Body.String())
	}
	createdPull := mustJSON[generated.PullRequest](t, created)
	assertDistinctStablePull(t, handler, "/repos/acme/api", createdPull.Number)

	codec := scenarioCodec{}
	dumped, err := codec.Dump(context.Background(), db, doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	reloaded := newTestHandler(t, openTestDB(t, dumped))
	issue, pull := readIssueAndPull(t, reloaded, "/repos/acme/web", 2)
	if issue.Id == pull.Id || issue.Id != 522 || pull.Id != 531 {
		t.Fatalf("reloaded ids issue=%d pull=%d", issue.Id, pull.Id)
	}
	if issue.NodeId != nodeID("Issue", issue.Id) || pull.NodeId != nodeID("PullRequest", pull.Id) {
		t.Fatalf("reloaded node ids %s %s", issue.NodeId, pull.NodeId)
	}
	reloadedIssue, reloadedPull := readIssueAndPull(t, reloaded, "/repos/acme/api", createdPull.Number)
	if reloadedPull.Id != createdPull.Id || reloadedIssue.Id == reloadedPull.Id || reloadedIssue.NodeId != nodeID("Issue", reloadedIssue.Id) || reloadedPull.NodeId != nodeID("PullRequest", reloadedPull.Id) {
		t.Fatalf("created ids drifted: issue %d pull %d created pull %d", reloadedIssue.Id, reloadedPull.Id, createdPull.Id)
	}
}

func assertDistinctStablePull(t *testing.T, handler http.Handler, repo string, number int) {
	t.Helper()
	firstIssue, firstPull := readIssueAndPull(t, handler, repo, number)
	secondIssue, secondPull := readIssueAndPull(t, handler, repo, number)
	if firstIssue.Id == firstPull.Id {
		t.Fatalf("%s#%d uses one id %d", repo, number, firstIssue.Id)
	}
	if firstIssue.Id != secondIssue.Id || firstPull.Id != secondPull.Id || firstIssue.NodeId != secondIssue.NodeId || firstPull.NodeId != secondPull.NodeId {
		t.Fatalf("ids changed across reads: %d/%d then %d/%d", firstIssue.Id, firstPull.Id, secondIssue.Id, secondPull.Id)
	}
	if firstIssue.NodeId != nodeID("Issue", firstIssue.Id) || firstPull.NodeId != nodeID("PullRequest", firstPull.Id) {
		t.Fatalf("node ids = %s %s", firstIssue.NodeId, firstPull.NodeId)
	}
	listedIssue, listedPull := listedIssueAndPull(t, handler, repo, number)
	if listedIssue.Id != firstIssue.Id || listedPull.Id != firstPull.Id {
		t.Fatalf("list ids issue %d/%d pull %d/%d", listedIssue.Id, firstIssue.Id, listedPull.Id, firstPull.Id)
	}
}

func readIssueAndPull(t *testing.T, handler http.Handler, repo string, number int) (generated.Issue, generated.PullRequest) {
	t.Helper()
	path := fmt.Sprintf("%s/issues/%d", repo, number)
	issueResp := request(t, handler, http.MethodGet, path, "", testToken)
	if issueResp.Code != http.StatusOK {
		t.Fatalf("issue %s = %d %s", path, issueResp.Code, issueResp.Body.String())
	}
	pullPath := fmt.Sprintf("%s/pulls/%d", repo, number)
	pullResp := request(t, handler, http.MethodGet, pullPath, "", testToken)
	if pullResp.Code != http.StatusOK {
		t.Fatalf("pull %s = %d %s", pullPath, pullResp.Code, pullResp.Body.String())
	}
	return mustJSON[generated.Issue](t, issueResp), mustJSON[generated.PullRequest](t, pullResp)
}

func listedIssueAndPull(t *testing.T, handler http.Handler, repo string, number int) (generated.Issue, generated.PullRequest) {
	t.Helper()
	issues := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, repo+"/issues?state=all&per_page=100", "", testToken))
	pulls := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, repo+"/pulls?state=all&per_page=100", "", testToken))
	var issue generated.Issue
	var pull generated.PullRequest
	foundIssue, foundPull := false, false
	for _, item := range issues {
		if item.Number == number {
			issue = item
			foundIssue = true
		}
	}
	for _, item := range pulls {
		if item.Number == number {
			pull = item
			foundPull = true
		}
	}
	if !foundIssue || !foundPull {
		t.Fatalf("%s#%d missing from lists", repo, number)
	}
	return issue, pull
}

func numbers(issues []generated.Issue) []int {
	out := make([]int, len(issues))
	for i, issue := range issues {
		out[i] = issue.Number
	}
	return out
}

func pullNumbers(pulls []generated.PullRequest) []int {
	out := make([]int, len(pulls))
	for i, pull := range pulls {
		out[i] = pull.Number
	}
	return out
}
