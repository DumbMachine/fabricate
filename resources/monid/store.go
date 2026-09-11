package monid

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type queryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func decodeValue[T any](item map[string]any) (T, error) {
	var out T
	raw, err := json.Marshal(item)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

func listJSON(ctx context.Context, db queryer, query string, args ...any) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		item, err := decodeMap(raw)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func listTyped[T any](ctx context.Context, db queryer, query string, args ...any) ([]T, error) {
	items, err := listJSON(ctx, db, query, args...)
	if err != nil {
		return nil, err
	}
	out := make([]T, 0, len(items))
	for _, item := range items {
		value, err := decodeValue[T](item)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

func scanJSON(row *sql.Row) (map[string]any, error) {
	var raw string
	if err := row.Scan(&raw); err != nil {
		return nil, err
	}
	return decodeMap(raw)
}

func scanTyped[T any](row *sql.Row) (T, error) {
	var out T
	item, err := scanJSON(row)
	if err != nil {
		return out, err
	}
	return decodeValue[T](item)
}

func decodeMap(raw string) (map[string]any, error) {
	item := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &item); err != nil {
		return nil, err
	}
	return item, nil
}

func insertJSON(ctx context.Context, db queryer, query string, args ...any) error {
	item := args[len(args)-1]
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	args[len(args)-1] = string(raw)
	_, err = db.ExecContext(ctx, query, args...)
	return err
}

func loadMetadata(ctx context.Context, db queryer, key string) (map[string]any, error) {
	item, err := scanJSON(db.QueryRowContext(ctx, `SELECT body FROM metadata WHERE key=?`, key))
	if err != nil {
		return nil, fmt.Errorf("monid: load metadata %s: %w", key, err)
	}
	return item, nil
}

func loadTyped[T any](ctx context.Context, db queryer, key string) (T, error) {
	var out T
	item, err := loadMetadata(ctx, db, key)
	if err != nil {
		return out, err
	}
	return decodeValue[T](item)
}

func saveMetadata(ctx context.Context, db queryer, key string, item any) error {
	return insertJSON(ctx, db, `INSERT INTO metadata(key, body) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET body=excluded.body`, key, item)
}
