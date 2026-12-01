package intercom

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
)

type dbtx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type store struct{ db dbtx }

func (s store) put(ctx context.Context, query string, row any, args ...any) error {
	body, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, query, append(args, string(body))...)
	return err
}

func (s store) putAdmin(ctx context.Context, a admin) error {
	return s.put(ctx, "INSERT OR REPLACE INTO admins(id, body) VALUES(?, ?)", a, a.ID)
}
func (s store) putTeam(ctx context.Context, t team) error {
	return s.put(ctx, "INSERT OR REPLACE INTO teams(id, body) VALUES(?, ?)", t, t.ID)
}
func (s store) putContact(ctx context.Context, c contact) error {
	return s.put(ctx, "INSERT OR REPLACE INTO contacts(id, email, body) VALUES(?, ?, ?)", c, c.ID, lower(c.Email))
}
func (s store) putTag(ctx context.Context, t tag) error {
	return s.put(ctx, "INSERT OR REPLACE INTO tags(id, body) VALUES(?, ?)", t, t.ID)
}
func (s store) putConversation(ctx context.Context, c conversation) error {
	return s.put(ctx, "INSERT OR REPLACE INTO conversations(id, updated_at, body) VALUES(?, ?, ?)", c, c.ID, c.UpdatedAt)
}
func (s store) putPart(ctx context.Context, p part, seq int) error {
	return s.put(ctx, "INSERT OR REPLACE INTO conversation_parts(id, conversation_id, created_at, seq, body) VALUES(?, ?, ?, ?, ?)", p, p.ID, p.ConversationID, p.CreatedAt, seq)
}
func (s store) putCollection(ctx context.Context, c collection) error {
	return s.put(ctx, "INSERT OR REPLACE INTO collections(id, body) VALUES(?, ?)", c, c.ID)
}
func (s store) putArticle(ctx context.Context, a article) error {
	return s.put(ctx, "INSERT OR REPLACE INTO articles(id, body) VALUES(?, ?)", a, a.ID)
}
func (s store) putInternalArticle(ctx context.Context, a internalArticle) error {
	return s.put(ctx, "INSERT OR REPLACE INTO internal_articles(id, body) VALUES(?, ?)", a, a.ID)
}

func rows[T any](ctx context.Context, s store, table, clause string, args ...any) ([]T, error) {
	result, err := s.db.QueryContext(ctx, "SELECT body FROM "+table+" "+clause, args...)
	if err != nil {
		return nil, err
	}
	defer result.Close()
	out := []T{}
	for result.Next() {
		var body string
		if err := result.Scan(&body); err != nil {
			return nil, err
		}
		var row T
		dec := json.NewDecoder(strings.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&row); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, result.Err()
}

func one[T any](ctx context.Context, s store, table, id string) (T, bool, error) {
	list, err := rows[T](ctx, s, table, "WHERE id=?", id)
	var zero T
	if err != nil || len(list) == 0 {
		return zero, false, err
	}
	return list[0], true, nil
}

func (s store) meta(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM metadata WHERE key=?", key).Scan(&value)
	return value, err
}

// nextNumericID issues the next decimal id in a table (conversations, parts,
// tags): one more than the largest numeric id, never below floor.
func (s store) nextNumericID(ctx context.Context, table string, floor int64) (string, error) {
	var max sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT max(CAST(id AS INTEGER)) FROM "+table+" WHERE id GLOB '[0-9]*'").Scan(&max); err != nil {
		return "", err
	}
	next := max.Int64 + 1
	if next < floor {
		next = floor
	}
	return strconv.FormatInt(next, 10), nil
}

func (s store) nextPartSeq(ctx context.Context) (int, error) {
	var max sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT max(seq) FROM conversation_parts").Scan(&max)
	return int(max.Int64) + 1, err
}

func lower(v string) string { return strings.ToLower(strings.TrimSpace(v)) }
