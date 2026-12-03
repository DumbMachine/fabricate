package stripe

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/stripe/generated"
)

type contextKey int

const (
	keyRequestID contextKey = iota
	keyHTTP
)

type server struct {
	db      *sql.DB
	clock   httpresource.Clock
	ids     httpresource.IDGenerator
	token   string
	handler http.Handler
}

var _ generated.StrictServerInterface = (*server)(nil)

func newServer(ctx context.Context, dependencies httpresource.ServerDependencies) (*server, error) {
	if dependencies.DB == nil || dependencies.Clock == nil || dependencies.IDs == nil || dependencies.Secrets == nil {
		return nil, fmt.Errorf("stripe: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("stripe: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("stripe: synthetic token is empty")
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock, ids: dependencies.IDs, token: token}
	strict := generated.NewStrictHandlerWithOptions(impl, []generated.StrictMiddlewareFunc{impl.bindRequest}, generated.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			status, body := bindFailure(r, err)
			writeStripe(w, status, body)
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeStripe(w, http.StatusInternalServerError, stripeErrorBody("An unexpected error occurred.", "", "", "", generated.ApiError))
		},
	})
	impl.handler = generated.HandlerWithOptions(strict, generated.StdHTTPServerOptions{
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			status, body := bindFailure(r, err)
			writeStripe(w, status, body)
		},
	})
	return impl, nil
}

func (s *server) Handler() http.Handler { return s }

func (s *server) Close(context.Context) error { return nil }

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID, err := s.mint(r.Context(), "request", "req_", 14)
	if err != nil {
		writeStripe(w, http.StatusInternalServerError, stripeErrorBody("An unexpected error occurred.", "", "", "", generated.ApiError))
		return
	}
	w.Header().Set("Request-Id", requestID)
	w.Header().Set("Stripe-Version", APIVersion)
	if failure := s.authenticate(r); failure != nil {
		writeStripe(w, http.StatusUnauthorized, failure.body)
		return
	}
	ctx := context.WithValue(r.Context(), keyRequestID, requestID)
	r = r.WithContext(ctx)
	if r.Method == http.MethodPost && !isMultipartUpload(r) {
		if !formContentType(r) {
			writeStripe(w, http.StatusBadRequest, invalidRequest("Invalid request (check your POST parameters): unable to parse request body", ""))
			return
		}
		if err := r.ParseForm(); err != nil {
			writeStripe(w, http.StatusBadRequest, invalidRequest("Invalid request (check your POST parameters): unable to parse request body", ""))
			return
		}
	}
	r = r.WithContext(context.WithValue(r.Context(), keyHTTP, r))
	key := idempotencyKey(r)
	if r.Method == http.MethodPost && key != "" {
		if len(key) > 255 {
			writeStripe(w, http.StatusBadRequest, invalidRequest("Idempotency keys can be up to 255 characters.", "idempotency_key"))
			return
		}
		fp := fingerprint(r)
		existing, err := getIdempotency(r.Context(), s.db, key)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			writeStripe(w, http.StatusInternalServerError, stripeErrorBody("An unexpected error occurred.", "", "", "", generated.ApiError))
			return
		}
		if err == nil {
			if existing.Fingerprint != fp {
				writeStripe(w, http.StatusBadRequest, idempotencyMismatch(key))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(existing.Status)
			_, _ = w.Write([]byte(existing.Body))
			return
		}
		cap := &bodyCapture{ResponseWriter: w}
		s.handler.ServeHTTP(cap, r)
		status := cap.status
		if status == 0 {
			status = http.StatusOK
		}
		_ = insertIdempotency(r.Context(), s.db, idempotencyRow{Key: key, Fingerprint: fp, Status: status, Body: cap.body.String()})
		return
	}
	s.handler.ServeHTTP(w, r)
}

func (s *server) bindRequest(next generated.StrictHandlerFunc, _ string) generated.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		ctx = context.WithValue(ctx, keyHTTP, r)
		return next(ctx, w, r, request)
	}
}

func (s *server) authenticate(r *http.Request) *queryFailure {
	key, ok := apiKey(r)
	if !ok {
		return fail(http.StatusUnauthorized, missingKeyBody())
	}
	if subtle.ConstantTimeCompare([]byte(key), []byte(s.token)) != 1 {
		return fail(http.StatusUnauthorized, invalidKeyBody(key))
	}
	return nil
}

type bodyCapture struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (c *bodyCapture) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
	c.ResponseWriter.WriteHeader(status)
}

func (c *bodyCapture) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	c.body.Write(p)
	return c.ResponseWriter.Write(p)
}

func bindFailure(r *http.Request, err error) (int, generated.Error) {
	var invalid *generated.InvalidParamFormatError
	if errors.As(err, &invalid) {
		raw := r.URL.Query().Get(invalid.ParamName)
		if invalid.ParamName == "active" || invalid.ParamName == "delivery_success" {
			return http.StatusBadRequest, invalidRequest(fmt.Sprintf("Invalid boolean: %s", raw), invalid.ParamName)
		}
		return http.StatusBadRequest, invalidRequest(fmt.Sprintf("Invalid integer: %s", raw), invalid.ParamName)
	}
	return http.StatusBadRequest, invalidRequest("Invalid request (check your POST parameters): unable to parse request body", "")
}

func idempotencyKey(r *http.Request) string {
	if r == nil {
		return ""
	}
	return r.Header.Get("Idempotency-Key")
}

func currentRequest(ctx context.Context) *http.Request {
	if r, _ := ctx.Value(keyHTTP).(*http.Request); r != nil {
		return r
	}
	return nil
}

func currentRequestID(ctx context.Context) *string {
	r := currentRequest(ctx)
	if r == nil {
		return nil
	}
	id, _ := r.Context().Value(keyRequestID).(string)
	if id == "" {
		return nil
	}
	return &id
}

func currentIdempotency(ctx context.Context) *string {
	key := idempotencyKey(currentRequest(ctx))
	if key == "" {
		return nil
	}
	return &key
}

func (s *server) mint(ctx context.Context, kind, prefix string, n int) (string, error) {
	raw, err := s.ids.Next(ctx, kind)
	if err != nil {
		return "", err
	}
	return prefix + encodeID(raw, alnum, n), nil
}

func (s *server) mintPrefix(ctx context.Context) (string, error) {
	raw, err := s.ids.Next(ctx, "invoice_prefix")
	if err != nil {
		return "", err
	}
	return encodeID(raw, upperAlnum, 8), nil
}

func (s *server) withTx(ctx context.Context, fn func(execer) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *server) GetEvents(ctx context.Context, _ generated.GetEventsRequestObject) (generated.GetEventsResponseObject, error) {
	q, failure := parseListQuery(currentRequest(ctx).URL.Query(), kindEvents)
	if failure != nil {
		return generated.GetEventsdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	rows, err := listEvents(ctx, s.db)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	var visible, filtered []timedRow
	byID := map[string]eventRow{}
	for _, row := range rows {
		if !eventVisible(row.Created, now) {
			continue
		}
		visible = append(visible, row.timed())
		byID[row.ID] = row
		if !createdMatch(row.Created, q) || !eventSelected(row, q) {
			continue
		}
		filtered = append(filtered, row.timed())
	}
	page, hasMore, failure := pageRows(filtered, visible, q, "event")
	if failure != nil {
		return generated.GetEventsdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	data := make([]generated.Event, 0, len(page))
	for _, item := range page {
		data = append(data, byID[item.ID].api())
	}
	return generated.GetEvents200JSONResponse{Object: generated.EventListObjectList, Data: data, HasMore: hasMore, Url: "/v1/events"}, nil
}

func eventSelected(row eventRow, q listQuery) bool {
	if q.eventType != nil && !typeMatches(*q.eventType, row.Type) {
		return false
	}
	if q.eventTypes != nil && !typesMatch(q.eventTypes, row.Type) {
		return false
	}
	if q.delivery != nil && row.DeliverySuccess != *q.delivery {
		return false
	}
	return true
}

func (s *server) GetEventsId(ctx context.Context, request generated.GetEventsIdRequestObject) (generated.GetEventsIdResponseObject, error) {
	row, err := getEvent(ctx, s.db, request.Id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !eventVisible(row.Created, s.clock.Now())) {
		return generated.GetEventsIddefaultJSONResponse{Body: resourceMissing("event", request.Id, "id"), StatusCode: http.StatusNotFound}, nil
	}
	if err != nil {
		return nil, err
	}
	return generated.GetEventsId200JSONResponse(row.api()), nil
}

func (s *server) GetCustomers(ctx context.Context, _ generated.GetCustomersRequestObject) (generated.GetCustomersResponseObject, error) {
	q, failure := parseListQuery(currentRequest(ctx).URL.Query(), kindCustomers)
	if failure != nil {
		return generated.GetCustomersdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	rows, err := listCustomers(ctx, s.db)
	if err != nil {
		return nil, err
	}
	var all, filtered []timedRow
	byID := map[string]customerRow{}
	for _, row := range rows {
		all = append(all, row.timed())
		byID[row.ID] = row
		if row.Deleted || !createdMatch(row.Created, q) {
			continue
		}
		if q.email != nil && (row.Email == nil || *row.Email != *q.email) {
			continue
		}
		filtered = append(filtered, row.timed())
	}
	page, hasMore, failure := pageRows(filtered, all, q, "customer")
	if failure != nil {
		return generated.GetCustomersdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	data := make([]generated.Customer, 0, len(page))
	for _, item := range page {
		data = append(data, byID[item.ID].api())
	}
	return generated.GetCustomers200JSONResponse{Object: generated.CustomerListObjectList, Data: data, HasMore: hasMore, Url: "/v1/customers"}, nil
}

func (s *server) PostCustomers(ctx context.Context, _ generated.PostCustomersRequestObject) (generated.PostCustomersResponseObject, error) {
	values, failure := writeValues(currentRequest(ctx))
	if failure != nil {
		return generated.PostCustomersdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	form, failure := parseWriteForm(values, customerFields)
	if failure != nil {
		return generated.PostCustomersdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	var created customerRow
	err := s.withTx(ctx, func(tx execer) error {
		row, err := s.newCustomer(ctx, tx, form)
		if err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, "customer.created", row.api(), nil, row.Created); err != nil {
			return err
		}
		created = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return generated.PostCustomers200JSONResponse(created.api()), nil
}

func (s *server) GetCustomersCustomer(ctx context.Context, request generated.GetCustomersCustomerRequestObject) (generated.GetCustomersCustomerResponseObject, error) {
	row, err := getCustomer(ctx, s.db, request.Customer)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.GetCustomersCustomerdefaultJSONResponse{Body: resourceMissing("customer", request.Customer, "id"), StatusCode: http.StatusNotFound}, nil
	}
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if row.Deleted {
		raw, err = json.Marshal(row.deletedAPI())
	} else {
		raw, err = json.Marshal(row.api())
	}
	if err != nil {
		return nil, err
	}
	return rawCustomerResponse{body: raw}, nil
}

// rawCustomerResponse writes a customer or deleted-customer document.
// The generated 200 type is a named []byte, which encoding/json would base64.
type rawCustomerResponse struct{ body []byte }

func (r rawCustomerResponse) VisitGetCustomersCustomerResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(append(append([]byte(nil), r.body...), '\n'))
	return err
}

func (s *server) PostCustomersCustomer(ctx context.Context, request generated.PostCustomersCustomerRequestObject) (generated.PostCustomersCustomerResponseObject, error) {
	values, failure := writeValues(currentRequest(ctx))
	if failure != nil {
		return generated.PostCustomersCustomerdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	form, failure := parseWriteForm(values, customerFields)
	if failure != nil {
		return generated.PostCustomersCustomerdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	var updated customerRow
	missing := false
	err := s.withTx(ctx, func(tx execer) error {
		row, err := getCustomer(ctx, tx, request.Customer)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && row.Deleted) {
			missing = true
			return nil
		}
		if err != nil {
			return err
		}
		before := row
		row.Metadata = cloneMeta(before.Metadata)
		applyCustomer(&row, form)
		if err := updateCustomer(ctx, tx, row); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, "customer.updated", row.api(), customerPrevious(before, row), s.clock.Now().Unix()); err != nil {
			return err
		}
		updated = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	if missing {
		return generated.PostCustomersCustomerdefaultJSONResponse{Body: resourceMissing("customer", request.Customer, "id"), StatusCode: http.StatusNotFound}, nil
	}
	return generated.PostCustomersCustomer200JSONResponse(updated.api()), nil
}

func (s *server) DeleteCustomersCustomer(ctx context.Context, request generated.DeleteCustomersCustomerRequestObject) (generated.DeleteCustomersCustomerResponseObject, error) {
	var deleted customerRow
	missing := false
	err := s.withTx(ctx, func(tx execer) error {
		row, err := getCustomer(ctx, tx, request.Customer)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && row.Deleted) {
			missing = true
			return nil
		}
		if err != nil {
			return err
		}
		row.Deleted = true
		if err := updateCustomer(ctx, tx, row); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, "customer.deleted", row.deletedAPI(), nil, s.clock.Now().Unix()); err != nil {
			return err
		}
		deleted = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	if missing {
		return generated.DeleteCustomersCustomerdefaultJSONResponse{Body: resourceMissing("customer", request.Customer, "id"), StatusCode: http.StatusNotFound}, nil
	}
	return generated.DeleteCustomersCustomer200JSONResponse(deleted.deletedAPI()), nil
}

func (s *server) GetProducts(ctx context.Context, _ generated.GetProductsRequestObject) (generated.GetProductsResponseObject, error) {
	q, failure := parseListQuery(currentRequest(ctx).URL.Query(), kindProducts)
	if failure != nil {
		return generated.GetProductsdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	rows, err := listProducts(ctx, s.db)
	if err != nil {
		return nil, err
	}
	var all, filtered []timedRow
	byID := map[string]productRow{}
	for _, row := range rows {
		all = append(all, row.timed())
		byID[row.ID] = row
		if !createdMatch(row.Created, q) {
			continue
		}
		if q.active != nil && row.Active != *q.active {
			continue
		}
		filtered = append(filtered, row.timed())
	}
	page, hasMore, failure := pageRows(filtered, all, q, "product")
	if failure != nil {
		return generated.GetProductsdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	data := make([]generated.Product, 0, len(page))
	for _, item := range page {
		data = append(data, byID[item.ID].api())
	}
	return generated.GetProducts200JSONResponse{Object: generated.ProductListObjectList, Data: data, HasMore: hasMore, Url: "/v1/products"}, nil
}

func (s *server) PostProducts(ctx context.Context, _ generated.PostProductsRequestObject) (generated.PostProductsResponseObject, error) {
	values, failure := writeValues(currentRequest(ctx))
	if failure != nil {
		return generated.PostProductsdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	form, failure := parseWriteForm(values, productFields)
	if failure != nil {
		return generated.PostProductsdefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	if _, ok := form.values["name"]; !ok || form.values["name"] == "" {
		return generated.PostProductsdefaultJSONResponse{Body: invalidRequest("Missing required param: name.", "name"), StatusCode: http.StatusBadRequest}, nil
	}
	var created productRow
	err := s.withTx(ctx, func(tx execer) error {
		row, err := s.newProduct(ctx, tx, form)
		if err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, "product.created", row.api(), nil, row.Created); err != nil {
			return err
		}
		created = row
		return nil
	})
	var rejected *queryFailure
	if errors.As(err, &rejected) {
		return generated.PostProductsdefaultJSONResponse{Body: rejected.body, StatusCode: rejected.status}, nil
	}
	if err != nil {
		return nil, err
	}
	return generated.PostProducts200JSONResponse(created.api()), nil
}

func (s *server) GetProductsId(ctx context.Context, request generated.GetProductsIdRequestObject) (generated.GetProductsIdResponseObject, error) {
	row, err := getProduct(ctx, s.db, request.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.GetProductsIddefaultJSONResponse{Body: resourceMissing("product", request.Id, "id"), StatusCode: http.StatusNotFound}, nil
	}
	if err != nil {
		return nil, err
	}
	return generated.GetProductsId200JSONResponse(row.api()), nil
}

func (s *server) PostProductsId(ctx context.Context, request generated.PostProductsIdRequestObject) (generated.PostProductsIdResponseObject, error) {
	values, failure := writeValues(currentRequest(ctx))
	if failure != nil {
		return generated.PostProductsIddefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	form, failure := parseWriteForm(values, productFields)
	if failure != nil {
		return generated.PostProductsIddefaultJSONResponse{Body: failure.body, StatusCode: failure.status}, nil
	}
	var updated productRow
	missing := false
	err := s.withTx(ctx, func(tx execer) error {
		row, err := getProduct(ctx, tx, request.Id)
		if errors.Is(err, sql.ErrNoRows) {
			missing = true
			return nil
		}
		if err != nil {
			return err
		}
		before := row
		row.Metadata = cloneMeta(before.Metadata)
		if failure := applyProduct(&row, form); failure != nil {
			return failure
		}
		row.Updated = s.clock.Now().Unix()
		if err := updateProduct(ctx, tx, row); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, "product.updated", row.api(), productPrevious(before, row), row.Updated); err != nil {
			return err
		}
		updated = row
		return nil
	})
	var rejected *queryFailure
	if errors.As(err, &rejected) {
		return generated.PostProductsIddefaultJSONResponse{Body: rejected.body, StatusCode: rejected.status}, nil
	}
	if err != nil {
		return nil, err
	}
	if missing {
		return generated.PostProductsIddefaultJSONResponse{Body: resourceMissing("product", request.Id, "id"), StatusCode: http.StatusNotFound}, nil
	}
	return generated.PostProductsId200JSONResponse(updated.api()), nil
}

func pageRows(filtered, lookup []timedRow, q listQuery, noun string) ([]timedRow, bool, *queryFailure) {
	var cursor timedRow
	if q.startingAfter != "" || q.endingBefore != "" {
		id := q.startingAfter
		param := "starting_after"
		if q.endingBefore != "" {
			id = q.endingBefore
			param = "ending_before"
		}
		found, ok := findTimed(lookup, id)
		if !ok {
			return nil, false, fail(400, resourceMissing(noun, id, param))
		}
		cursor = found
	}
	page, more := paginate(filtered, q, cursor)
	return page, more, nil
}

func (s *server) newCustomer(ctx context.Context, tx execer, form formFields) (customerRow, error) {
	id, err := s.mint(ctx, "customer", "cus_", 14)
	if err != nil {
		return customerRow{}, err
	}
	prefix, err := s.mintPrefix(ctx)
	if err != nil {
		return customerRow{}, err
	}
	seq, err := nextSeq(ctx, tx, "customers")
	if err != nil {
		return customerRow{}, err
	}
	row := customerRow{
		ID: id, Seq: seq, Created: s.clock.Now().Unix(), Metadata: map[string]string{},
		InvoicePrefix: prefix, TaxExempt: "none", PreferredLocales: []string{},
	}
	applyCustomer(&row, form)
	if err := insertCustomer(ctx, tx, row); err != nil {
		return customerRow{}, err
	}
	return row, nil
}

func (s *server) newProduct(ctx context.Context, tx execer, form formFields) (productRow, error) {
	id, err := s.mint(ctx, "product", "prod_", 14)
	if err != nil {
		return productRow{}, err
	}
	seq, err := nextSeq(ctx, tx, "products")
	if err != nil {
		return productRow{}, err
	}
	now := s.clock.Now().Unix()
	row := productRow{
		ID: id, Seq: seq, Active: true, Created: now, Updated: now, Name: form.values["name"],
		Metadata: map[string]string{}, Images: []string{}, MarketingFeatures: []string{},
	}
	if failure := applyProduct(&row, form); failure != nil {
		return productRow{}, failure
	}
	if err := insertProduct(ctx, tx, row); err != nil {
		return productRow{}, err
	}
	return row, nil
}

func (s *server) addEvent(ctx context.Context, tx execer, eventType string, snapshot any, previous json.RawMessage, created int64) error {
	id, err := s.mint(ctx, "event", "evt_", 24)
	if err != nil {
		return err
	}
	seq, err := nextSeq(ctx, tx, "events")
	if err != nil {
		return err
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	return insertEvent(ctx, tx, eventRow{
		ID: id, Seq: seq, Type: eventType, Created: created, APIVersion: APIVersion,
		RequestID: currentRequestID(ctx), IdempotencyKey: currentIdempotency(ctx),
		DeliverySuccess: true, PendingWebhooks: 0, DataObject: raw, Previous: previous,
	})
}
