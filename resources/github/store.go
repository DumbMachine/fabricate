package github

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

type branchRow struct {
	Name      string
	SHA       string
	Protected bool
}

func (s *server) viewer(ctx context.Context) (fixtureUser, error) {
	var login string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key = 'viewer'`).Scan(&login); err != nil {
		return fixtureUser{}, err
	}
	return s.userByLogin(ctx, login)
}

func (s *server) userByLogin(ctx context.Context, login string) (fixtureUser, error) {
	var user fixtureUser
	var siteAdmin int
	err := s.db.QueryRowContext(ctx, `SELECT id, login, type, site_admin, name, created_at, updated_at FROM users WHERE login = ? COLLATE NOCASE`, login).
		Scan(&user.ID, &user.Login, &user.Type, &siteAdmin, &user.Name, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		return fixtureUser{}, err
	}
	user.SiteAdmin = siteAdmin != 0
	return user, nil
}

func (s *server) accountByLogin(ctx context.Context, login string) (account, error) {
	user, err := s.userByLogin(ctx, login)
	if err == nil {
		return account{ID: user.ID, Login: user.Login, Type: user.Type, SiteAdmin: user.SiteAdmin, Name: user.Name, CreatedAt: user.CreatedAt, UpdatedAt: user.UpdatedAt}, nil
	}
	if err != sql.ErrNoRows {
		return account{}, err
	}
	var org fixtureOrg
	err = s.db.QueryRowContext(ctx, `SELECT id, login FROM organizations WHERE login = ? COLLATE NOCASE`, login).Scan(&org.ID, &org.Login)
	if err != nil {
		return account{}, err
	}
	return account{ID: org.ID, Login: org.Login, Type: "Organization"}, nil
}

func (s *server) repository(ctx context.Context, owner, name string) (fixtureRepo, error) {
	var repo fixtureRepo
	var private int
	err := s.db.QueryRowContext(ctx, `SELECT id, owner, name, description, private, default_branch, created_at, updated_at, pushed_at
		FROM repositories WHERE owner = ? COLLATE NOCASE AND name = ? COLLATE NOCASE`, owner, name).
		Scan(&repo.ID, &repo.Owner, &repo.Name, &repo.Description, &private, &repo.DefaultBranch, &repo.CreatedAt, &repo.UpdatedAt, &repo.PushedAt)
	if err != nil {
		return fixtureRepo{}, err
	}
	repo.Private = private != 0
	return repo, nil
}

func (s *server) openIssueCount(ctx context.Context, repoID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM issues WHERE repository_id = ? AND state = 'open'`, repoID).Scan(&count)
	return count, err
}

func (s *server) branches(ctx context.Context, repoID int64) ([]branchRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, sha, protected FROM branches WHERE repository_id = ? ORDER BY name`, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []branchRow
	for rows.Next() {
		var branch branchRow
		var protected int
		if err := rows.Scan(&branch.Name, &branch.SHA, &protected); err != nil {
			return nil, err
		}
		branch.Protected = protected != 0
		out = append(out, branch)
	}
	return out, rows.Err()
}

func (s *server) labels(ctx context.Context, repoID int64) (map[string]fixtureLabel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, color, is_default, description FROM labels WHERE repository_id = ? ORDER BY id`, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]fixtureLabel{}
	for rows.Next() {
		var label fixtureLabel
		var isDefault int
		var description sql.NullString
		if err := rows.Scan(&label.ID, &label.Name, &label.Color, &isDefault, &description); err != nil {
			return nil, err
		}
		label.Default = isDefault != 0
		label.Description = stringPtr(description)
		out[strings.ToLower(label.Name)] = label
	}
	return out, rows.Err()
}

func (s *server) issues(ctx context.Context, repo fixtureRepo) ([]fixtureIssue, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, ?, number, title, body, state, state_reason, locked, comments, author_association, user_login, labels, created_at, updated_at, closed_at, pull_request
		FROM issues WHERE repository_id = ? ORDER BY id`, repo.fullName(), repo.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []fixtureIssue
	for rows.Next() {
		issue, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, issue)
	}
	return out, rows.Err()
}

func (s *server) issueByNumber(ctx context.Context, repo fixtureRepo, number int64) (fixtureIssue, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, ?, number, title, body, state, state_reason, locked, comments, author_association, user_login, labels, created_at, updated_at, closed_at, pull_request
		FROM issues WHERE repository_id = ? AND number = ?`, repo.fullName(), repo.ID, number)
	issue, err := scanIssue(row)
	if err != nil {
		return fixtureIssue{}, err
	}
	return issue, nil
}

func (s *server) nextID(ctx context.Context, tx *sql.Tx, kind string) (int64, error) {
	if _, err := s.ids.Next(ctx, kind); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `UPDATE sequences SET value = value + 1 WHERE name = 'id' RETURNING value`).Scan(&id); err != nil {
		return 0, fmt.Errorf("github: allocate id: %w", err)
	}
	return id, nil
}

func (s *server) ensureLabels(ctx context.Context, tx *sql.Tx, repoID int64, names []string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name, color, is_default, description FROM labels WHERE repository_id = ?`, repoID)
	if err != nil {
		return nil, err
	}
	existing := map[string]fixtureLabel{}
	for rows.Next() {
		var label fixtureLabel
		var isDefault int
		var description sql.NullString
		if err := rows.Scan(&label.ID, &label.Name, &label.Color, &isDefault, &description); err != nil {
			rows.Close()
			return nil, err
		}
		label.Default = isDefault != 0
		label.Description = stringPtr(description)
		existing[strings.ToLower(label.Name)] = label
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	canonical := make([]string, 0, len(names))
	seen := map[string]struct{}{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, invalid("Issue", "labels", "invalid")
		}
		key := strings.ToLower(name)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if label, ok := existing[key]; ok {
			canonical = append(canonical, label.Name)
			continue
		}
		id, err := s.nextID(ctx, tx, "label")
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO labels(id, repository_id, name, color, is_default, description) VALUES (?, ?, ?, ?, 0, NULL)`,
			id, repoID, name, defaultLabelColor); err != nil {
			return nil, err
		}
		existing[key] = fixtureLabel{ID: id, Name: name, Color: defaultLabelColor}
		canonical = append(canonical, name)
	}
	return canonical, nil
}

func (s *server) insertIssue(ctx context.Context, tx *sql.Tx, repo fixtureRepo, issue fixtureIssue) error {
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
	_, err = tx.ExecContext(ctx, `INSERT INTO issues(
		id, repository_id, number, title, body, state, state_reason, locked, comments, author_association, user_login, labels, created_at, updated_at, closed_at, pull_request)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		issue.ID, repo.ID, issue.Number, issue.Title, nullString(issue.Body), issue.State, nullString(issue.StateReason),
		boolInt(issue.Locked), issue.Comments, issue.AuthorAssociation, issue.User, string(labels), issue.CreatedAt, issue.UpdatedAt, nullString(issue.ClosedAt), pull)
	return err
}

func (s *server) updateIssue(ctx context.Context, tx *sql.Tx, repoID int64, issue fixtureIssue) error {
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
	result, err := tx.ExecContext(ctx, `UPDATE issues SET title = ?, body = ?, state = ?, state_reason = ?, labels = ?, updated_at = ?, closed_at = ?, pull_request = ?
		WHERE repository_id = ? AND id = ?`,
		issue.Title, nullString(issue.Body), issue.State, nullString(issue.StateReason), string(labels), issue.UpdatedAt, nullString(issue.ClosedAt), pull, repoID, issue.ID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return notFound()
	}
	return nil
}

func (s *server) nextNumber(ctx context.Context, tx *sql.Tx, repoID int64) (int, error) {
	var number int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(number), 0) + 1 FROM issues WHERE repository_id = ?`, repoID).Scan(&number)
	return number, err
}
