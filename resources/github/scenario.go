package github

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/scenario"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const resourceVersion = "2022-11-28"

//go:embed schema.sql
var schemaSQL string

//go:embed scenario.schema.json
var scenarioSchema []byte

//go:embed scenarios/*.json
var builtInScenarios embed.FS

var shaPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

var authorAssociations = map[string]struct{}{
	"COLLABORATOR": {}, "CONTRIBUTOR": {}, "FIRST_TIMER": {}, "FIRST_TIME_CONTRIBUTOR": {},
	"MANNEQUIN": {}, "MEMBER": {}, "NONE": {}, "OWNER": {},
}

var closeReasons = map[string]struct{}{"completed": {}, "not_planned": {}, "duplicate": {}}

var compiledScenarioSchema = func() *jsonschema.Schema {
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(scenarioSchema))
	if err != nil {
		panic(fmt.Sprintf("github: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("github-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("github: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("github-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("github: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

type scenarioCodec struct{}

type fixtureState struct {
	Viewer        string          `json:"viewer"`
	Users         []fixtureUser   `json:"users"`
	Organizations []fixtureOrg    `json:"organizations"`
	Repositories  []fixtureRepo   `json:"repositories"`
	Branches      []fixtureBranch `json:"branches"`
	Labels        []fixtureLabel  `json:"labels"`
	Issues        []fixtureIssue  `json:"issues"`
}

type fixtureUser struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	Type      string `json:"type"`
	SiteAdmin bool   `json:"siteAdmin"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type fixtureOrg struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

type fixtureRepo struct {
	ID            int64  `json:"id"`
	Owner         string `json:"owner"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"defaultBranch"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
	PushedAt      string `json:"pushedAt"`
}

func (r fixtureRepo) fullName() string { return r.Owner + "/" + r.Name }

type fixtureBranch struct {
	Repository string `json:"repository"`
	Name       string `json:"name"`
	SHA        string `json:"sha"`
	Protected  bool   `json:"protected"`
}

type fixtureLabel struct {
	ID          int64   `json:"id"`
	Repository  string  `json:"repository"`
	Name        string  `json:"name"`
	Color       string  `json:"color"`
	Default     bool    `json:"default"`
	Description *string `json:"description"`
}

type fixturePull struct {
	ID             int64   `json:"id"`
	Draft          bool    `json:"draft"`
	MergedAt       *string `json:"mergedAt"`
	MergeCommitSHA *string `json:"mergeCommitSha"`
	Head           string  `json:"head"`
	Base           string  `json:"base"`
}

type fixtureIssue struct {
	ID                int64        `json:"id"`
	Repository        string       `json:"repository"`
	Number            int          `json:"number"`
	Title             string       `json:"title"`
	Body              *string      `json:"body"`
	State             string       `json:"state"`
	StateReason       *string      `json:"stateReason"`
	Locked            bool         `json:"locked"`
	Comments          int          `json:"comments"`
	AuthorAssociation string       `json:"authorAssociation"`
	User              string       `json:"user"`
	Labels            []string     `json:"labels"`
	CreatedAt         string       `json:"createdAt"`
	UpdatedAt         string       `json:"updatedAt"`
	ClosedAt          *string      `json:"closedAt"`
	PullRequest       *fixturePull `json:"pullRequest"`
}

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "github" || doc.ResourceVersion != resourceVersion {
		return fmt.Errorf("github scenario: expected resource github %s, got %s %s", resourceVersion, doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("github scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("github scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	return validateState(state)
}

func validateState(state fixtureState) error {
	ids := map[int64]string{}
	claim := func(id int64, what string) error {
		if id < 1 {
			return fmt.Errorf("github scenario: %s id must be positive", what)
		}
		if previous, exists := ids[id]; exists {
			return fmt.Errorf("github scenario: id %d is used by %s and %s", id, previous, what)
		}
		ids[id] = what
		return nil
	}
	logins := map[string]string{}
	users := map[string]fixtureUser{}
	for i, user := range state.Users {
		if err := claim(user.ID, "user "+user.Login); err != nil {
			return err
		}
		key := strings.ToLower(user.Login)
		if previous, exists := logins[key]; exists {
			return fmt.Errorf("github scenario: login %q duplicates %s", user.Login, previous)
		}
		logins[key] = "user " + user.Login
		if _, err := canonicalStamp(user.CreatedAt); err != nil {
			return fmt.Errorf("github scenario: users[%d].createdAt: %w", i, err)
		}
		if _, err := canonicalStamp(user.UpdatedAt); err != nil {
			return fmt.Errorf("github scenario: users[%d].updatedAt: %w", i, err)
		}
		users[user.Login] = user
	}
	if _, ok := users[state.Viewer]; !ok {
		return fmt.Errorf("github scenario: viewer %q is not a user", state.Viewer)
	}
	orgs := map[string]fixtureOrg{}
	for _, org := range state.Organizations {
		if err := claim(org.ID, "organization "+org.Login); err != nil {
			return err
		}
		key := strings.ToLower(org.Login)
		if previous, exists := logins[key]; exists {
			return fmt.Errorf("github scenario: login %q duplicates %s", org.Login, previous)
		}
		logins[key] = "organization " + org.Login
		orgs[org.Login] = org
	}
	repos := map[string]fixtureRepo{}
	for i, repo := range state.Repositories {
		if err := claim(repo.ID, "repository "+repo.fullName()); err != nil {
			return err
		}
		if _, user := users[repo.Owner]; !user {
			if _, org := orgs[repo.Owner]; !org {
				return fmt.Errorf("github scenario: repository %s owner %q does not exist", repo.fullName(), repo.Owner)
			}
		}
		for _, stamp := range []struct {
			name, value string
		}{{"createdAt", repo.CreatedAt}, {"updatedAt", repo.UpdatedAt}, {"pushedAt", repo.PushedAt}} {
			if _, err := canonicalStamp(stamp.value); err != nil {
				return fmt.Errorf("github scenario: repositories[%d].%s: %w", i, stamp.name, err)
			}
		}
		full := repo.fullName()
		if _, exists := repos[full]; exists {
			return fmt.Errorf("github scenario: duplicate repository %s", full)
		}
		repos[full] = repo
	}
	branches := map[string]map[string]fixtureBranch{}
	for _, branch := range state.Branches {
		repo, ok := repos[branch.Repository]
		if !ok {
			return fmt.Errorf("github scenario: branch %s/%s references unknown repository", branch.Repository, branch.Name)
		}
		if !shaPattern.MatchString(branch.SHA) {
			return fmt.Errorf("github scenario: branch %s/%s sha must be 40 lowercase hex characters", branch.Repository, branch.Name)
		}
		if branches[branch.Repository] == nil {
			branches[branch.Repository] = map[string]fixtureBranch{}
		}
		if _, exists := branches[branch.Repository][branch.Name]; exists {
			return fmt.Errorf("github scenario: duplicate branch %s/%s", branch.Repository, branch.Name)
		}
		branches[branch.Repository][branch.Name] = branch
		_ = repo
	}
	for full, repo := range repos {
		if _, ok := branches[full][repo.DefaultBranch]; !ok {
			return fmt.Errorf("github scenario: repository %s default branch %q does not exist", full, repo.DefaultBranch)
		}
	}
	labels := map[string]map[string]fixtureLabel{}
	for _, label := range state.Labels {
		if err := claim(label.ID, "label "+label.Repository+"/"+label.Name); err != nil {
			return err
		}
		if _, ok := repos[label.Repository]; !ok {
			return fmt.Errorf("github scenario: label %s/%s references unknown repository", label.Repository, label.Name)
		}
		if labels[label.Repository] == nil {
			labels[label.Repository] = map[string]fixtureLabel{}
		}
		for name := range labels[label.Repository] {
			if strings.EqualFold(name, label.Name) {
				return fmt.Errorf("github scenario: duplicate label %s/%s", label.Repository, label.Name)
			}
		}
		labels[label.Repository][label.Name] = label
	}
	numbers := map[string]map[int]struct{}{}
	for i, issue := range state.Issues {
		if err := claim(issue.ID, fmt.Sprintf("issue %s#%d", issue.Repository, issue.Number)); err != nil {
			return err
		}
		if _, ok := repos[issue.Repository]; !ok {
			return fmt.Errorf("github scenario: issues[%d] references unknown repository %s", i, issue.Repository)
		}
		if _, ok := users[issue.User]; !ok {
			return fmt.Errorf("github scenario: issues[%d] user %q does not exist", i, issue.User)
		}
		if _, ok := authorAssociations[issue.AuthorAssociation]; !ok {
			return fmt.Errorf("github scenario: issues[%d] authorAssociation %q is invalid", i, issue.AuthorAssociation)
		}
		if numbers[issue.Repository] == nil {
			numbers[issue.Repository] = map[int]struct{}{}
		}
		if _, exists := numbers[issue.Repository][issue.Number]; exists {
			return fmt.Errorf("github scenario: duplicate number %d in %s", issue.Number, issue.Repository)
		}
		numbers[issue.Repository][issue.Number] = struct{}{}
		for _, stamp := range []struct {
			name  string
			value string
		}{{"createdAt", issue.CreatedAt}, {"updatedAt", issue.UpdatedAt}} {
			if _, err := canonicalStamp(stamp.value); err != nil {
				return fmt.Errorf("github scenario: issues[%d].%s: %w", i, stamp.name, err)
			}
		}
		if issue.ClosedAt != nil {
			if _, err := canonicalStamp(*issue.ClosedAt); err != nil {
				return fmt.Errorf("github scenario: issues[%d].closedAt: %w", i, err)
			}
		}
		if issue.State == "open" && issue.ClosedAt != nil {
			return fmt.Errorf("github scenario: issues[%d] is open and has closedAt", i)
		}
		if issue.State == "closed" && issue.ClosedAt == nil {
			return fmt.Errorf("github scenario: issues[%d] is closed and missing closedAt", i)
		}
		if issue.StateReason != nil {
			reason := *issue.StateReason
			if issue.State == "open" && reason != "reopened" {
				return fmt.Errorf("github scenario: issues[%d] open stateReason %q is invalid", i, reason)
			}
			if issue.State == "closed" {
				if _, ok := closeReasons[reason]; !ok {
					return fmt.Errorf("github scenario: issues[%d] closed stateReason %q is invalid", i, reason)
				}
			}
		}
		for _, name := range issue.Labels {
			if _, ok := labels[issue.Repository][name]; !ok {
				return fmt.Errorf("github scenario: issues[%d] label %q does not exist on %s", i, name, issue.Repository)
			}
		}
		if issue.PullRequest != nil {
			pull := issue.PullRequest
			if err := claim(pull.ID, fmt.Sprintf("pull request %s#%d", issue.Repository, issue.Number)); err != nil {
				return err
			}
			if _, ok := branches[issue.Repository][pull.Head]; !ok {
				return fmt.Errorf("github scenario: issues[%d] head %q is not a branch", i, pull.Head)
			}
			if _, ok := branches[issue.Repository][pull.Base]; !ok {
				return fmt.Errorf("github scenario: issues[%d] base %q is not a branch", i, pull.Base)
			}
			if pull.Head == pull.Base {
				return fmt.Errorf("github scenario: issues[%d] head and base are the same branch", i)
			}
			if pull.MergedAt != nil {
				if _, err := canonicalStamp(*pull.MergedAt); err != nil {
					return fmt.Errorf("github scenario: issues[%d].pullRequest.mergedAt: %w", i, err)
				}
				if issue.State != "closed" {
					return fmt.Errorf("github scenario: issues[%d] is merged but not closed", i)
				}
			}
			if pull.MergeCommitSHA != nil && !shaPattern.MatchString(*pull.MergeCommitSHA) {
				return fmt.Errorf("github scenario: issues[%d] mergeCommitSha must be 40 lowercase hex characters", i)
			}
		}
	}
	return nil
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("github scenario: initialize: %w", err)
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
		return fmt.Errorf("github scenario: begin load: %w", err)
	}
	defer tx.Rollback()
	for _, table := range []string{"issues", "labels", "branches", "repositories", "organizations", "users", "sequences", "metadata"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("github scenario: clear %s: %w", table, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO metadata(key, value) VALUES ('viewer', ?)`, state.Viewer); err != nil {
		return fmt.Errorf("github scenario: insert viewer: %w", err)
	}
	for _, user := range state.Users {
		if _, err := tx.ExecContext(ctx, `INSERT INTO users(id, login, type, site_admin, name, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			user.ID, user.Login, user.Type, boolInt(user.SiteAdmin), user.Name, user.CreatedAt, user.UpdatedAt); err != nil {
			return fmt.Errorf("github scenario: insert user %s: %w", user.Login, err)
		}
	}
	for _, org := range state.Organizations {
		if _, err := tx.ExecContext(ctx, `INSERT INTO organizations(id, login) VALUES (?, ?)`, org.ID, org.Login); err != nil {
			return fmt.Errorf("github scenario: insert organization %s: %w", org.Login, err)
		}
	}
	repoIDs := map[string]int64{}
	var maxID int64
	for _, repo := range state.Repositories {
		if _, err := tx.ExecContext(ctx, `INSERT INTO repositories(id, owner, name, description, private, default_branch, created_at, updated_at, pushed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			repo.ID, repo.Owner, repo.Name, repo.Description, boolInt(repo.Private), repo.DefaultBranch, repo.CreatedAt, repo.UpdatedAt, repo.PushedAt); err != nil {
			return fmt.Errorf("github scenario: insert repository %s: %w", repo.fullName(), err)
		}
		repoIDs[repo.fullName()] = repo.ID
		maxID = maxInt(maxID, repo.ID)
	}
	for _, user := range state.Users {
		maxID = maxInt(maxID, user.ID)
	}
	for _, org := range state.Organizations {
		maxID = maxInt(maxID, org.ID)
	}
	for _, branch := range state.Branches {
		if _, err := tx.ExecContext(ctx, `INSERT INTO branches(repository_id, name, sha, protected) VALUES (?, ?, ?, ?)`,
			repoIDs[branch.Repository], branch.Name, branch.SHA, boolInt(branch.Protected)); err != nil {
			return fmt.Errorf("github scenario: insert branch %s/%s: %w", branch.Repository, branch.Name, err)
		}
	}
	for _, label := range state.Labels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO labels(id, repository_id, name, color, is_default, description) VALUES (?, ?, ?, ?, ?, ?)`,
			label.ID, repoIDs[label.Repository], label.Name, strings.ToLower(label.Color), boolInt(label.Default), nullString(label.Description)); err != nil {
			return fmt.Errorf("github scenario: insert label %s/%s: %w", label.Repository, label.Name, err)
		}
		maxID = maxInt(maxID, label.ID)
	}
	for _, issue := range state.Issues {
		labels, err := json.Marshal(nonNilStrings(issue.Labels))
		if err != nil {
			return err
		}
		var pull any
		if issue.PullRequest != nil {
			encoded, err := json.Marshal(issue.PullRequest)
			if err != nil {
				return err
			}
			pull = string(encoded)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO issues(
			id, repository_id, number, title, body, state, state_reason, locked, comments, author_association, user_login, labels, created_at, updated_at, closed_at, pull_request)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			issue.ID, repoIDs[issue.Repository], issue.Number, issue.Title, nullString(issue.Body), issue.State, nullString(issue.StateReason),
			boolInt(issue.Locked), issue.Comments, issue.AuthorAssociation, issue.User, string(labels), issue.CreatedAt, issue.UpdatedAt, nullString(issue.ClosedAt), pull); err != nil {
			return fmt.Errorf("github scenario: insert issue %s#%d: %w", issue.Repository, issue.Number, err)
		}
		maxID = maxInt(maxID, issue.ID)
		if issue.PullRequest != nil {
			maxID = maxInt(maxID, issue.PullRequest.ID)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sequences(name, value) VALUES ('id', ?)`, maxID); err != nil {
		return fmt.Errorf("github scenario: insert id sequence: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("github scenario: commit load: %w", err)
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	var state fixtureState
	if err := db.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key = 'viewer'`).Scan(&state.Viewer); err != nil {
		return scenario.Document{}, fmt.Errorf("github scenario: dump viewer: %w", err)
	}
	userRows, err := db.QueryContext(ctx, `SELECT id, login, type, site_admin, name, created_at, updated_at FROM users ORDER BY id`)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("github scenario: dump users: %w", err)
	}
	for userRows.Next() {
		var user fixtureUser
		var siteAdmin int
		if err := userRows.Scan(&user.ID, &user.Login, &user.Type, &siteAdmin, &user.Name, &user.CreatedAt, &user.UpdatedAt); err != nil {
			userRows.Close()
			return scenario.Document{}, err
		}
		user.SiteAdmin = siteAdmin != 0
		state.Users = append(state.Users, user)
	}
	if err := userRows.Close(); err != nil {
		return scenario.Document{}, err
	}
	orgRows, err := db.QueryContext(ctx, `SELECT id, login FROM organizations ORDER BY id`)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("github scenario: dump organizations: %w", err)
	}
	for orgRows.Next() {
		var org fixtureOrg
		if err := orgRows.Scan(&org.ID, &org.Login); err != nil {
			orgRows.Close()
			return scenario.Document{}, err
		}
		state.Organizations = append(state.Organizations, org)
	}
	if err := orgRows.Close(); err != nil {
		return scenario.Document{}, err
	}
	repoRows, err := db.QueryContext(ctx, `SELECT id, owner, name, description, private, default_branch, created_at, updated_at, pushed_at FROM repositories ORDER BY id`)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("github scenario: dump repositories: %w", err)
	}
	for repoRows.Next() {
		var repo fixtureRepo
		var private int
		if err := repoRows.Scan(&repo.ID, &repo.Owner, &repo.Name, &repo.Description, &private, &repo.DefaultBranch, &repo.CreatedAt, &repo.UpdatedAt, &repo.PushedAt); err != nil {
			repoRows.Close()
			return scenario.Document{}, err
		}
		repo.Private = private != 0
		state.Repositories = append(state.Repositories, repo)
	}
	if err := repoRows.Close(); err != nil {
		return scenario.Document{}, err
	}
	branchRows, err := db.QueryContext(ctx, `SELECT r.owner || '/' || r.name, b.name, b.sha, b.protected
		FROM branches b JOIN repositories r ON r.id = b.repository_id ORDER BY r.id, b.name`)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("github scenario: dump branches: %w", err)
	}
	for branchRows.Next() {
		var branch fixtureBranch
		var protected int
		if err := branchRows.Scan(&branch.Repository, &branch.Name, &branch.SHA, &protected); err != nil {
			branchRows.Close()
			return scenario.Document{}, err
		}
		branch.Protected = protected != 0
		state.Branches = append(state.Branches, branch)
	}
	if err := branchRows.Close(); err != nil {
		return scenario.Document{}, err
	}
	labelRows, err := db.QueryContext(ctx, `SELECT l.id, r.owner || '/' || r.name, l.name, l.color, l.is_default, l.description
		FROM labels l JOIN repositories r ON r.id = l.repository_id ORDER BY l.id`)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("github scenario: dump labels: %w", err)
	}
	for labelRows.Next() {
		var label fixtureLabel
		var isDefault int
		var description sql.NullString
		if err := labelRows.Scan(&label.ID, &label.Repository, &label.Name, &label.Color, &isDefault, &description); err != nil {
			labelRows.Close()
			return scenario.Document{}, err
		}
		label.Default = isDefault != 0
		label.Description = stringPtr(description)
		state.Labels = append(state.Labels, label)
	}
	if err := labelRows.Close(); err != nil {
		return scenario.Document{}, err
	}
	issueRows, err := db.QueryContext(ctx, `SELECT i.id, r.owner || '/' || r.name, i.number, i.title, i.body, i.state, i.state_reason, i.locked, i.comments, i.author_association, i.user_login, i.labels, i.created_at, i.updated_at, i.closed_at, i.pull_request
		FROM issues i JOIN repositories r ON r.id = i.repository_id ORDER BY i.id`)
	if err != nil {
		return scenario.Document{}, fmt.Errorf("github scenario: dump issues: %w", err)
	}
	for issueRows.Next() {
		issue, err := scanIssue(issueRows)
		if err != nil {
			issueRows.Close()
			return scenario.Document{}, err
		}
		state.Issues = append(state.Issues, issue)
	}
	if err := issueRows.Close(); err != nil {
		return scenario.Document{}, err
	}
	state.Users = nonNilUsers(state.Users)
	state.Organizations = nonNilOrgs(state.Organizations)
	state.Repositories = nonNilRepos(state.Repositories)
	state.Branches = nonNilBranches(state.Branches)
	state.Labels = nonNilLabels(state.Labels)
	state.Issues = nonNilIssues(state.Issues)
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	version := metadata.ResourceVersion
	if version == "" {
		version = resourceVersion
	}
	return scenario.Document{
		Contract: scenario.Contract, ContractVersion: 1, ID: metadata.ID,
		Resource: "github", ResourceVersion: version, State: raw,
	}, nil
}

func decodeState(raw json.RawMessage) (fixtureState, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var state fixtureState
	if err := decoder.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("github scenario: decode state: %w", err)
	}
	return state, nil
}

func canonicalStamp(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, err
	}
	if parsed.UTC().Truncate(time.Second).Format(time.RFC3339) != value {
		return time.Time{}, fmt.Errorf("must be UTC with second precision, like 2026-01-05T09:00:00Z")
	}
	return parsed, nil
}

type issueScanner interface {
	Scan(dest ...any) error
}

func scanIssue(row issueScanner) (fixtureIssue, error) {
	var issue fixtureIssue
	var body, stateReason, closedAt, pull sql.NullString
	var locked int
	var labels string
	if err := row.Scan(&issue.ID, &issue.Repository, &issue.Number, &issue.Title, &body, &issue.State, &stateReason, &locked, &issue.Comments, &issue.AuthorAssociation, &issue.User, &labels, &issue.CreatedAt, &issue.UpdatedAt, &closedAt, &pull); err != nil {
		return fixtureIssue{}, err
	}
	issue.Body = stringPtr(body)
	issue.StateReason = stringPtr(stateReason)
	issue.ClosedAt = stringPtr(closedAt)
	issue.Locked = locked != 0
	if err := json.Unmarshal([]byte(labels), &issue.Labels); err != nil {
		return fixtureIssue{}, fmt.Errorf("github scenario: issue %d labels: %w", issue.ID, err)
	}
	issue.Labels = nonNilStrings(issue.Labels)
	if pull.Valid {
		var decoded fixturePull
		if err := json.Unmarshal([]byte(pull.String), &decoded); err != nil {
			return fixtureIssue{}, fmt.Errorf("github scenario: issue %d pull request: %w", issue.ID, err)
		}
		issue.PullRequest = &decoded
	}
	return issue, nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func nullString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func stringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}

func maxInt(left, right int64) int64 {
	if left > right {
		return left
	}
	return right
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func nonNilUsers(values []fixtureUser) []fixtureUser {
	if values == nil {
		return []fixtureUser{}
	}
	return values
}

func nonNilOrgs(values []fixtureOrg) []fixtureOrg {
	if values == nil {
		return []fixtureOrg{}
	}
	return values
}

func nonNilRepos(values []fixtureRepo) []fixtureRepo {
	if values == nil {
		return []fixtureRepo{}
	}
	return values
}

func nonNilBranches(values []fixtureBranch) []fixtureBranch {
	if values == nil {
		return []fixtureBranch{}
	}
	return values
}

func nonNilLabels(values []fixtureLabel) []fixtureLabel {
	if values == nil {
		return []fixtureLabel{}
	}
	return values
}

func nonNilIssues(values []fixtureIssue) []fixtureIssue {
	if values == nil {
		return []fixtureIssue{}
	}
	return values
}
