package github

import (
	"net/http"
	"testing"

	"github.com/dumbmachine/fabricate/resources/github/generated"
)

func TestIssueListFiltersAndOrdering(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-engineering.v1.json")))

	openDesc := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?sort=created&direction=desc", "", testToken))
	if got := numbers(openDesc); !sameInts(got, []int{8, 7, 6, 4, 2, 1}) {
		t.Fatalf("open created desc = %v", got)
	}
	allAsc := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=all&sort=created&direction=asc", "", testToken))
	if got := numbers(allAsc); !sameInts(got, []int{5, 3, 1, 2, 4, 6, 7, 8}) {
		t.Fatalf("all created asc = %v", got)
	}
	byComments := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=all&sort=comments&direction=desc", "", testToken))
	if byComments[0].Number != 6 || byComments[1].Number != 5 {
		t.Fatalf("comments desc = %v", numbers(byComments))
	}
	labeled := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=all&labels=enhancement,ops", "", testToken))
	if len(labeled) != 1 || labeled[0].Number != 4 {
		t.Fatalf("labels = %v", numbers(labeled))
	}
	creator := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=all&creator=Riley-QA", "", testToken))
	if got := numbers(creator); !sameInts(got, []int{6, 3}) {
		t.Fatalf("creator = %v", got)
	}
	openCreator := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?creator=riley-qa", "", testToken))
	if len(openCreator) != 1 || openCreator[0].Number != 6 {
		t.Fatalf("open creator = %v", numbers(openCreator))
	}
	since := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues?state=all&since=2026-03-01T00:00:00Z", "", testToken))
	if len(since) != 1 || since[0].Number != 2 {
		t.Fatalf("since = %v", numbers(since))
	}
	defaultOpen := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/web/issues", "", testToken))
	for _, issue := range defaultOpen {
		if issue.State != "open" {
			t.Fatalf("default state included %d %s", issue.Number, issue.State)
		}
	}
}

func TestPullListFiltersSortsAndLongRunning(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-engineering.v1.json")))

	head := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/web/pulls?state=open&head=acme:fix-login", "", testToken))
	if len(head) != 1 || head[0].Number != 2 || head[0].Head.Ref != "fix-login" {
		t.Fatalf("head = %+v", head)
	}
	base := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/web/pulls?state=all&base=main&head=acme:release-2026-01", "", testToken))
	if len(base) != 1 || base[0].Number != 5 || base[0].MergedAt == nil || base[0].MergeCommitSha == nil {
		t.Fatalf("merged = %+v", base)
	}
	popularDesc := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/web/pulls?state=all&sort=popularity&direction=desc", "", testToken))
	if got := pullNumbers(popularDesc); !sameInts(got, []int{5, 2}) {
		t.Fatalf("popularity desc = %v", got)
	}
	popularDefault := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/web/pulls?state=all&sort=popularity", "", testToken))
	if got := pullNumbers(popularDefault); !sameInts(got, []int{2, 5}) {
		t.Fatalf("popularity default = %v", got)
	}
	updatedDefault := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/web/pulls?state=all&sort=updated", "", testToken))
	if got := pullNumbers(updatedDefault); !sameInts(got, []int{5, 2}) {
		t.Fatalf("updated default = %v", got)
	}
	createdDefault := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/web/pulls?state=all", "", testToken))
	if got := pullNumbers(createdDefault); !sameInts(got, []int{2, 5}) {
		t.Fatalf("created default = %v", got)
	}
	longRunning := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/web/pulls?state=open&sort=long-running", "", testToken))
	if len(longRunning) != 1 || longRunning[0].Number != 2 {
		t.Fatalf("web long-running = %v", pullNumbers(longRunning))
	}
	apiLong := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/api/pulls?state=open&sort=long-running", "", testToken))
	if len(apiLong) != 0 {
		t.Fatalf("api long-running = %v", pullNumbers(apiLong))
	}
	infraLong := mustJSON[[]generated.PullRequest](t, request(t, handler, http.MethodGet, "/repos/acme/infra/pulls?sort=long-running", "", testToken))
	if len(infraLong) != 1 || infraLong[0].Number != 3 || !infraLong[0].Draft {
		t.Fatalf("infra long-running = %+v", infraLong)
	}
}

func TestSameCreatedSecondBreaksTiesByID(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "minimal.v1.json")))
	for _, title := range []string{"First", "Second"} {
		response := request(t, handler, http.MethodPost, "/repos/acme/app/issues", `{"title":"`+title+`"}`, testToken)
		if response.Code != http.StatusCreated {
			t.Fatal(response.Body.String())
		}
	}
	listed := mustJSON[[]generated.Issue](t, request(t, handler, http.MethodGet, "/repos/acme/app/issues?sort=created&direction=desc", "", testToken))
	if len(listed) != 2 || listed[0].Title != "Second" || listed[1].Title != "First" || listed[0].Id <= listed[1].Id || listed[0].CreatedAt != listed[1].CreatedAt {
		t.Fatalf("tie break = %+v", listed)
	}
}

func sameInts(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
