package zohodesk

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

func (s store) putDepartment(ctx context.Context, d department) error {
	return s.put(ctx, "INSERT OR REPLACE INTO departments(id, body) VALUES(?, ?)", d, d.ID)
}

func (s store) putAgent(ctx context.Context, a agent) error {
	return s.put(ctx, "INSERT OR REPLACE INTO agents(id, email, body) VALUES(?, ?, ?)", a, a.ID, lower(a.EmailID))
}

func (s store) putAccount(ctx context.Context, a account) error {
	return s.put(ctx, "INSERT OR REPLACE INTO accounts(id, name, body) VALUES(?, ?, ?)", a, a.ID, a.AccountName)
}

func (s store) putContact(ctx context.Context, c contact) error {
	return s.put(ctx, "INSERT OR REPLACE INTO contacts(id, email, account_id, body) VALUES(?, ?, ?, ?)", c, c.ID, lower(c.Email), c.AccountID)
}

func (s store) putTicket(ctx context.Context, t ticket) error {
	number, _ := strconv.Atoi(t.TicketNumber)
	return s.put(ctx, `INSERT OR REPLACE INTO tickets(id, number, contact_id, account_id, status, created_time, modified_time, body)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, t, t.ID, number, t.ContactID, t.AccountID, t.Status, t.CreatedTime, t.ModifiedTime)
}

func (s store) putThread(ctx context.Context, th thread) error {
	return s.put(ctx, "INSERT OR REPLACE INTO threads(id, ticket_id, created_time, body) VALUES(?, ?, ?, ?)", th, th.ID, th.TicketID, th.CreatedTime)
}

func (s store) putComment(ctx context.Context, c comment) error {
	return s.put(ctx, "INSERT OR REPLACE INTO comments(id, ticket_id, created_time, body) VALUES(?, ?, ?, ?)", c, c.ID, c.TicketID, c.CommentedTime)
}

func (s store) putCategory(ctx context.Context, c articleCategory) error {
	return s.put(ctx, "INSERT OR REPLACE INTO article_categories(id, body) VALUES(?, ?)", c, c.ID)
}

func (s store) putArticle(ctx context.Context, a article) error {
	return s.put(ctx, "INSERT OR REPLACE INTO articles(id, body) VALUES(?, ?)", a, a.ID)
}

// rows decodes the JSON bodies of table rows matching the clause.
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

// one returns the row with the id, or ok=false.
func one[T any](ctx context.Context, s store, table, id string) (T, bool, error) {
	list, err := rows[T](ctx, s, table, "WHERE id=?", id)
	var zero T
	if err != nil || len(list) == 0 {
		return zero, false, err
	}
	return list[0], true, nil
}

func (s store) metadata(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	result, err := s.db.QueryContext(ctx, "SELECT key, value FROM metadata")
	if err != nil {
		return nil, err
	}
	defer result.Close()
	for result.Next() {
		var key, value string
		if err := result.Scan(&key, &value); err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, result.Err()
}

// nextID issues the next numeric id after the largest in the table, in the
// same 15-digit space as the seeded ids.
func (s store) nextID(ctx context.Context, table string) (string, error) {
	var max sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT max(CAST(id AS INTEGER)) FROM "+table).Scan(&max); err != nil {
		return "", err
	}
	next := max.Int64 + 1
	if next < 100000000000000 {
		next = 100000000000000 + next
	}
	return strconv.FormatInt(next, 10), nil
}

func (s store) nextTicketNumber(ctx context.Context) (string, error) {
	var max sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT max(number) FROM tickets").Scan(&max); err != nil {
		return "", err
	}
	return strconv.FormatInt(max.Int64+1, 10), nil
}

func lower(value string) string { return strings.ToLower(strings.TrimSpace(value)) }
