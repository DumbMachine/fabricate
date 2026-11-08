package github

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/resources/github/generated"
)

const (
	apiRoot = "https://api.github.com"
	webRoot = "https://github.com"
	docsURL = "https://docs.github.com/rest"
)

type account struct {
	ID        int64
	Login     string
	Type      string
	SiteAdmin bool
	Name      string
	CreatedAt string
	UpdatedAt string
}

func formatTime(value time.Time) string {
	return value.UTC().Truncate(time.Second).Format(time.RFC3339)
}

func nodeID(kind string, id int64) string {
	prefix := "X_kwDO"
	switch kind {
	case "User":
		prefix = "U_kgDO"
	case "Organization":
		prefix = "O_kgDO"
	case "Repository":
		prefix = "R_kgDO"
	case "Issue":
		prefix = "I_kwDO"
	case "PullRequest":
		prefix = "PR_kwDO"
	case "Label":
		prefix = "LA_kwDO"
	}
	return prefix + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s:%d", kind, id)))
}

func userAPI(login string) string {
	return apiRoot + "/users/" + url.PathEscape(login)
}

func repoAPI(owner, name string) string {
	return apiRoot + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

func repoWeb(owner, name string) string {
	return webRoot + "/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

func simpleUser(owner account) generated.SimpleUser {
	kind := "User"
	if owner.Type == "Organization" {
		kind = "Organization"
	}
	api := userAPI(owner.Login)
	return generated.SimpleUser{
		Login: owner.Login, Id: owner.ID, NodeId: nodeID(kind, owner.ID),
		AvatarUrl:         fmt.Sprintf("https://avatars.githubusercontent.com/u/%d?v=4", owner.ID),
		GravatarId:        "",
		Url:               api,
		HtmlUrl:           webRoot + "/" + url.PathEscape(owner.Login),
		FollowersUrl:      api + "/followers",
		FollowingUrl:      api + "/following{/other_user}",
		GistsUrl:          api + "/gists{/gist_id}",
		StarredUrl:        api + "/starred{/owner}{/repo}",
		SubscriptionsUrl:  api + "/subscriptions",
		OrganizationsUrl:  api + "/orgs",
		ReposUrl:          api + "/repos",
		EventsUrl:         api + "/events{/privacy}",
		ReceivedEventsUrl: api + "/received_events",
		Type:              owner.Type,
		SiteAdmin:         owner.SiteAdmin,
	}
}

func privateUser(user fixtureUser) generated.PrivateUser {
	owner := simpleUser(account{ID: user.ID, Login: user.Login, Type: user.Type, SiteAdmin: user.SiteAdmin})
	return generated.PrivateUser{
		Login: user.Login, Id: user.ID, NodeId: owner.NodeId, AvatarUrl: owner.AvatarUrl, GravatarId: "",
		Url: owner.Url, HtmlUrl: owner.HtmlUrl, FollowersUrl: owner.FollowersUrl, FollowingUrl: owner.FollowingUrl,
		GistsUrl: owner.GistsUrl, StarredUrl: owner.StarredUrl, SubscriptionsUrl: owner.SubscriptionsUrl,
		OrganizationsUrl: owner.OrganizationsUrl, ReposUrl: owner.ReposUrl, EventsUrl: owner.EventsUrl,
		ReceivedEventsUrl: owner.ReceivedEventsUrl, Type: user.Type, SiteAdmin: user.SiteAdmin,
		Name: strPtr(user.Name), CreatedAt: user.CreatedAt, UpdatedAt: user.UpdatedAt,
	}
}

func labelWire(repo fixtureRepo, label fixtureLabel) generated.Label {
	return generated.Label{
		Id: label.ID, NodeId: nodeID("Label", label.ID),
		Url:  repoAPI(repo.Owner, repo.Name) + "/labels/" + url.PathEscape(label.Name),
		Name: label.Name, Color: label.Color, Default: label.Default, Description: label.Description,
	}
}

func issueLabels(repo fixtureRepo, issue fixtureIssue, labels map[string]fixtureLabel) ([]generated.Label, error) {
	out := make([]generated.Label, 0, len(issue.Labels))
	for _, name := range issue.Labels {
		label, ok := labels[strings.ToLower(name)]
		if !ok {
			return nil, fmt.Errorf("github: %s#%d label %s is missing", repo.fullName(), issue.Number, name)
		}
		out = append(out, labelWire(repo, label))
	}
	return out, nil
}

func issueWire(repo fixtureRepo, issue fixtureIssue, author account, labels map[string]fixtureLabel) (generated.Issue, error) {
	wireLabels, err := issueLabels(repo, issue, labels)
	if err != nil {
		return generated.Issue{}, err
	}
	number := strconv.Itoa(issue.Number)
	api := repoAPI(repo.Owner, repo.Name)
	web := repoWeb(repo.Owner, repo.Name)
	html := web + "/issues/" + number
	kind := "Issue"
	if issue.PullRequest != nil {
		html = web + "/pull/" + number
		kind = "PullRequest"
	}
	wire := generated.Issue{
		Id: issue.ID, NodeId: nodeID(kind, issue.ID), Url: api + "/issues/" + number,
		RepositoryUrl: api, LabelsUrl: api + "/issues/" + number + "/labels{/name}",
		CommentsUrl: api + "/issues/" + number + "/comments", EventsUrl: api + "/issues/" + number + "/events",
		HtmlUrl: html, Number: issue.Number, State: issue.State, StateReason: issue.StateReason,
		Title: issue.Title, Body: issue.Body, User: simpleUser(author), Labels: wireLabels,
		Assignees: []generated.SimpleUser{}, Locked: issue.Locked, Comments: issue.Comments,
		CreatedAt: issue.CreatedAt, UpdatedAt: issue.UpdatedAt, ClosedAt: issue.ClosedAt,
		AuthorAssociation: issue.AuthorAssociation,
	}
	if issue.PullRequest != nil {
		pullWeb := web + "/pull/" + number
		wire.PullRequest = &generated.IssuePullRequest{
			Url: api + "/pulls/" + number, HtmlUrl: pullWeb, DiffUrl: pullWeb + ".diff", PatchUrl: pullWeb + ".patch",
			MergedAt: issue.PullRequest.MergedAt,
		}
	}
	return wire, nil
}

func pullWire(repo fixtureRepo, issue fixtureIssue, owner, author account, labels map[string]fixtureLabel, branches []branchRow) (generated.PullRequest, error) {
	if issue.PullRequest == nil {
		return generated.PullRequest{}, notFound()
	}
	head, ok := branchByName(branches, issue.PullRequest.Head)
	if !ok {
		return generated.PullRequest{}, fmt.Errorf("github: pull %s#%d head %s is missing", repo.fullName(), issue.Number, issue.PullRequest.Head)
	}
	base, ok := branchByName(branches, issue.PullRequest.Base)
	if !ok {
		return generated.PullRequest{}, fmt.Errorf("github: pull %s#%d base %s is missing", repo.fullName(), issue.Number, issue.PullRequest.Base)
	}
	wireLabels, err := issueLabels(repo, issue, labels)
	if err != nil {
		return generated.PullRequest{}, err
	}
	number := strconv.Itoa(issue.Number)
	api := repoAPI(repo.Owner, repo.Name)
	web := repoWeb(repo.Owner, repo.Name)
	ref := func(branch branchRow) generated.PullRef {
		return generated.PullRef{
			Label: repo.Owner + ":" + branch.Name, Ref: branch.Name, Sha: branch.SHA, User: simpleUser(owner),
			Repo: generated.PullRepository{Id: repo.ID, Name: repo.Name, FullName: repo.fullName(), Owner: simpleUser(owner)},
		}
	}
	return generated.PullRequest{
		Url: api + "/pulls/" + number, Id: issue.ID, NodeId: nodeID("PullRequest", issue.ID),
		HtmlUrl: web + "/pull/" + number, DiffUrl: web + "/pull/" + number + ".diff",
		PatchUrl: web + "/pull/" + number + ".patch", IssueUrl: api + "/issues/" + number,
		Number: issue.Number, State: issue.State, Locked: issue.Locked, Title: issue.Title,
		User: simpleUser(author), Body: issue.Body, Labels: wireLabels,
		Assignees: []generated.SimpleUser{}, RequestedReviewers: []generated.SimpleUser{},
		CreatedAt: issue.CreatedAt, UpdatedAt: issue.UpdatedAt, ClosedAt: issue.ClosedAt,
		MergedAt: issue.PullRequest.MergedAt, MergeCommitSha: issue.PullRequest.MergeCommitSHA,
		Head: ref(head), Base: ref(base), AuthorAssociation: issue.AuthorAssociation, Draft: issue.PullRequest.Draft,
	}, nil
}

func repositoryWire(repo fixtureRepo, owner account, openCount int) generated.Repository {
	visibility := "public"
	if repo.Private {
		visibility = "private"
	}
	return generated.Repository{
		Id: repo.ID, NodeId: nodeID("Repository", repo.ID), Name: repo.Name, FullName: repo.fullName(),
		Private: repo.Private, Owner: simpleUser(owner), HtmlUrl: repoWeb(repo.Owner, repo.Name),
		Description: strPtr(repo.Description), Fork: false, Url: repoAPI(repo.Owner, repo.Name),
		CreatedAt: repo.CreatedAt, UpdatedAt: repo.UpdatedAt, PushedAt: repo.PushedAt,
		DefaultBranch: repo.DefaultBranch, Visibility: visibility, Archived: false, Disabled: false,
		OpenIssuesCount: openCount, OpenIssues: openCount,
	}
}

func strPtr(value string) *string {
	copied := value
	return &copied
}
