package freshdesk

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

const (
	kindAgent        = "agent"
	kindGroup        = "group"
	kindCompany      = "company"
	kindContact      = "contact"
	kindField        = "ticket_field"
	kindTicket       = "ticket"
	kindConversation = "conversation"
	kindCategory     = "solution_category"
	kindFolder       = "solution_folder"
	kindArticle      = "solution_article"
	kindCannedFolder = "canned_folder"
	kindCanned       = "canned_response"
)

type dbtx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type store struct{ db dbtx }

func (s store) put(ctx context.Context, kind string, id, parent int64, seq int, row any) error {
	body, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO records(kind, id, parent, seq, body) VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(kind, id) DO UPDATE SET parent=excluded.parent, body=excluded.body`, kind, id, parent, seq, string(body))
	return err
}

// save writes a record keeping its position (or appending a new one).
func (s store) save(ctx context.Context, kind string, id, parent int64, row any) error {
	var seq int
	if err := s.db.QueryRowContext(ctx, "SELECT coalesce((SELECT seq FROM records WHERE kind=? AND id=?), (SELECT coalesce(max(seq), 0) + 1 FROM records))", kind, id).Scan(&seq); err != nil {
		return err
	}
	return s.put(ctx, kind, id, parent, seq, row)
}

func all[T any](ctx context.Context, s store, kind, order string) ([]T, error) {
	return where[T](ctx, s, kind, "", order)
}

func children[T any](ctx context.Context, s store, kind string, parent int64) ([]T, error) {
	return where[T](ctx, s, kind, "AND parent=?", "seq", parent)
}

func where[T any](ctx context.Context, s store, kind, clause, order string, args ...any) ([]T, error) {
	result, err := s.db.QueryContext(ctx, "SELECT body FROM records WHERE kind=? "+clause+" ORDER BY "+order, append([]any{kind}, args...)...)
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

func one[T any](ctx context.Context, s store, kind string, id int64) (T, bool, error) {
	list, err := where[T](ctx, s, kind, "AND id=?", "id", id)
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

func (s store) nextID(ctx context.Context, kind string, floor int64) (int64, error) {
	var max sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT max(id) FROM records WHERE kind=?", kind).Scan(&max); err != nil {
		return 0, err
	}
	return maxInt(max.Int64+1, floor), nil
}

func maxInt(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
