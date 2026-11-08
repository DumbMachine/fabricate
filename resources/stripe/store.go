package stripe

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

const customerCols = `id, seq, created, email, name, description, metadata, invoice_prefix, deleted, balance, currency, delinquent, tax_exempt, preferred_locales`

const productCols = `id, seq, active, created, updated, name, description, metadata, url, images, marketing_features`

const eventCols = `id, seq, type, created, api_version, request_id, idempotency_key, delivery_success, pending_webhooks, data_object, previous_attributes`

const idempotencyCols = `key, fingerprint, status, body`

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func nextSeq(ctx context.Context, db execer, table string) (int64, error) {
	var seq int64
	err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) + 1 FROM "+table).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("stripe: next %s seq: %w", table, err)
	}
	return seq, nil
}

func insertCustomer(ctx context.Context, db execer, row customerRow) error {
	meta, err := json.Marshal(metaOrEmpty(row.Metadata))
	if err != nil {
		return err
	}
	locales, err := json.Marshal(sliceOrEmpty(row.PreferredLocales))
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO customers (`+customerCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		row.ID, row.Seq, row.Created, strPtr(row.Email), strPtr(row.Name), strPtr(row.Description), string(meta),
		row.InvoicePrefix, boolArg(row.Deleted), row.Balance, strPtr(row.Currency), boolArg(row.Delinquent),
		row.TaxExempt, string(locales))
	if err != nil {
		return fmt.Errorf("stripe: insert customer %s: %w", row.ID, err)
	}
	return nil
}

func updateCustomer(ctx context.Context, db execer, row customerRow) error {
	meta, err := json.Marshal(metaOrEmpty(row.Metadata))
	if err != nil {
		return err
	}
	locales, err := json.Marshal(sliceOrEmpty(row.PreferredLocales))
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE customers SET seq=?, created=?, email=?, name=?, description=?, metadata=?, invoice_prefix=?, deleted=?, balance=?, currency=?, delinquent=?, tax_exempt=?, preferred_locales=? WHERE id=?`,
		row.Seq, row.Created, strPtr(row.Email), strPtr(row.Name), strPtr(row.Description), string(meta),
		row.InvoicePrefix, boolArg(row.Deleted), row.Balance, strPtr(row.Currency), boolArg(row.Delinquent),
		row.TaxExempt, string(locales), row.ID)
	if err != nil {
		return fmt.Errorf("stripe: update customer %s: %w", row.ID, err)
	}
	return nil
}

func insertProduct(ctx context.Context, db execer, row productRow) error {
	meta, err := json.Marshal(metaOrEmpty(row.Metadata))
	if err != nil {
		return err
	}
	images, err := json.Marshal(sliceOrEmpty(row.Images))
	if err != nil {
		return err
	}
	features, err := json.Marshal(sliceOrEmpty(row.MarketingFeatures))
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO products (`+productCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		row.ID, row.Seq, boolArg(row.Active), row.Created, row.Updated, row.Name, strPtr(row.Description),
		string(meta), strPtr(row.URL), string(images), string(features))
	if err != nil {
		return fmt.Errorf("stripe: insert product %s: %w", row.ID, err)
	}
	return nil
}

func updateProduct(ctx context.Context, db execer, row productRow) error {
	meta, err := json.Marshal(metaOrEmpty(row.Metadata))
	if err != nil {
		return err
	}
	images, err := json.Marshal(sliceOrEmpty(row.Images))
	if err != nil {
		return err
	}
	features, err := json.Marshal(sliceOrEmpty(row.MarketingFeatures))
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE products SET seq=?, active=?, created=?, updated=?, name=?, description=?, metadata=?, url=?, images=?, marketing_features=? WHERE id=?`,
		row.Seq, boolArg(row.Active), row.Created, row.Updated, row.Name, strPtr(row.Description),
		string(meta), strPtr(row.URL), string(images), string(features), row.ID)
	if err != nil {
		return fmt.Errorf("stripe: update product %s: %w", row.ID, err)
	}
	return nil
}

func insertEvent(ctx context.Context, db execer, row eventRow) error {
	_, err := db.ExecContext(ctx, `INSERT INTO events (`+eventCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		row.ID, row.Seq, row.Type, row.Created, row.APIVersion, strPtr(row.RequestID), strPtr(row.IdempotencyKey),
		boolArg(row.DeliverySuccess), row.PendingWebhooks, string(row.DataObject), rawPtr(row.Previous))
	if err != nil {
		return fmt.Errorf("stripe: insert event %s: %w", row.ID, err)
	}
	return nil
}

func insertIdempotency(ctx context.Context, db execer, row idempotencyRow) error {
	_, err := db.ExecContext(ctx, `INSERT INTO idempotency_keys (`+idempotencyCols+`) VALUES (?,?,?,?)`,
		row.Key, row.Fingerprint, row.Status, row.Body)
	if err != nil {
		return fmt.Errorf("stripe: insert idempotency key: %w", err)
	}
	return nil
}

func listCustomers(ctx context.Context, db execer) ([]customerRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+customerCols+` FROM customers ORDER BY created DESC, seq DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []customerRow{}
	for rows.Next() {
		row, err := scanCustomer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func listCustomersByID(ctx context.Context, db execer) ([]customerRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+customerCols+` FROM customers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []customerRow{}
	for rows.Next() {
		row, err := scanCustomer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func getCustomer(ctx context.Context, db execer, id string) (customerRow, error) {
	return scanCustomer(db.QueryRowContext(ctx, `SELECT `+customerCols+` FROM customers WHERE id=?`, id))
}

func listProducts(ctx context.Context, db execer) ([]productRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+productCols+` FROM products ORDER BY created DESC, seq DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []productRow{}
	for rows.Next() {
		row, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func listProductsByID(ctx context.Context, db execer) ([]productRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+productCols+` FROM products ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []productRow{}
	for rows.Next() {
		row, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func getProduct(ctx context.Context, db execer, id string) (productRow, error) {
	return scanProduct(db.QueryRowContext(ctx, `SELECT `+productCols+` FROM products WHERE id=?`, id))
}

func listEvents(ctx context.Context, db execer) ([]eventRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+eventCols+` FROM events ORDER BY created DESC, seq DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEvents(rows)
}

func listEventsByID(ctx context.Context, db execer) ([]eventRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+eventCols+` FROM events ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEvents(rows)
}

func getEvent(ctx context.Context, db execer, id string) (eventRow, error) {
	return scanEvent(db.QueryRowContext(ctx, `SELECT `+eventCols+` FROM events WHERE id=?`, id))
}

func listIdempotency(ctx context.Context, db execer) ([]idempotencyRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+idempotencyCols+` FROM idempotency_keys ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []idempotencyRow{}
	for rows.Next() {
		var row idempotencyRow
		if err := rows.Scan(&row.Key, &row.Fingerprint, &row.Status, &row.Body); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func getIdempotency(ctx context.Context, db execer, key string) (idempotencyRow, error) {
	var row idempotencyRow
	err := db.QueryRowContext(ctx, `SELECT `+idempotencyCols+` FROM idempotency_keys WHERE key=?`, key).Scan(&row.Key, &row.Fingerprint, &row.Status, &row.Body)
	return row, err
}

func scanEvents(rows *sql.Rows) ([]eventRow, error) {
	out := []eventRow{}
	for rows.Next() {
		row, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

type scanner interface{ Scan(...any) error }

func scanCustomer(row scanner) (customerRow, error) {
	var out customerRow
	var email, name, description, currency sql.NullString
	var meta, locales string
	var deleted, delinquent int
	if err := row.Scan(&out.ID, &out.Seq, &out.Created, &email, &name, &description, &meta, &out.InvoicePrefix, &deleted, &out.Balance, &currency, &delinquent, &out.TaxExempt, &locales); err != nil {
		return customerRow{}, err
	}
	out.Email = nullString(email)
	out.Name = nullString(name)
	out.Description = nullString(description)
	out.Currency = nullString(currency)
	out.Deleted = deleted != 0
	out.Delinquent = delinquent != 0
	if err := json.Unmarshal([]byte(meta), &out.Metadata); err != nil {
		return customerRow{}, fmt.Errorf("stripe: customer %s metadata: %w", out.ID, err)
	}
	if err := json.Unmarshal([]byte(locales), &out.PreferredLocales); err != nil {
		return customerRow{}, fmt.Errorf("stripe: customer %s locales: %w", out.ID, err)
	}
	out.Metadata = metaOrEmpty(out.Metadata)
	out.PreferredLocales = sliceOrEmpty(out.PreferredLocales)
	return out, nil
}

func scanProduct(row scanner) (productRow, error) {
	var out productRow
	var description, url sql.NullString
	var meta, images, features string
	var active int
	if err := row.Scan(&out.ID, &out.Seq, &active, &out.Created, &out.Updated, &out.Name, &description, &meta, &url, &images, &features); err != nil {
		return productRow{}, err
	}
	out.Active = active != 0
	out.Description = nullString(description)
	out.URL = nullString(url)
	if err := json.Unmarshal([]byte(meta), &out.Metadata); err != nil {
		return productRow{}, fmt.Errorf("stripe: product %s metadata: %w", out.ID, err)
	}
	if err := json.Unmarshal([]byte(images), &out.Images); err != nil {
		return productRow{}, fmt.Errorf("stripe: product %s images: %w", out.ID, err)
	}
	if err := json.Unmarshal([]byte(features), &out.MarketingFeatures); err != nil {
		return productRow{}, fmt.Errorf("stripe: product %s features: %w", out.ID, err)
	}
	out.Metadata = metaOrEmpty(out.Metadata)
	out.Images = sliceOrEmpty(out.Images)
	out.MarketingFeatures = sliceOrEmpty(out.MarketingFeatures)
	return out, nil
}

func scanEvent(row scanner) (eventRow, error) {
	var out eventRow
	var requestID, idem, previous sql.NullString
	var data string
	var success int
	if err := row.Scan(&out.ID, &out.Seq, &out.Type, &out.Created, &out.APIVersion, &requestID, &idem, &success, &out.PendingWebhooks, &data, &previous); err != nil {
		return eventRow{}, err
	}
	out.RequestID = nullString(requestID)
	out.IdempotencyKey = nullString(idem)
	out.DeliverySuccess = success != 0
	out.DataObject = json.RawMessage(data)
	if previous.Valid {
		out.Previous = json.RawMessage(previous.String)
	}
	return out, nil
}

func nullString(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

func strPtr(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func rawPtr(v json.RawMessage) any {
	if len(v) == 0 {
		return nil
	}
	return string(v)
}

func boolArg(v bool) int {
	if v {
		return 1
	}
	return 0
}
