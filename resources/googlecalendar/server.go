package googlecalendar

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/googlecalendar/generated"
	"github.com/getkin/kin-openapi/openapi3filter"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"
)

type server struct {
	db      *sql.DB
	clock   httpresource.Clock
	ids     httpresource.IDGenerator
	handler http.Handler
}

type httpError struct {
	Status       int
	Message      string
	Reason       string
	Domain       string
	GoogleStatus string
}

func (e httpError) Error() string { return e.Message }

func bad(status int, reason, message string) error {
	domain := "global"
	if reason == "timeRangeEmpty" || reason == "requiredAccessLevel" {
		domain = "calendar"
	}
	return httpError{Status: status, Message: message, Reason: reason, Domain: domain}
}

func notFound() error {
	return bad(http.StatusNotFound, "notFound", "Not Found")
}

var _ generated.StrictServerInterface = (*server)(nil)

func newServer(ctx context.Context, dependencies httpresource.ServerDependencies) (*server, error) {
	if dependencies.DB == nil || dependencies.Clock == nil || dependencies.IDs == nil || dependencies.Secrets == nil {
		return nil, fmt.Errorf("googlecalendar: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("googlecalendar: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("googlecalendar: synthetic token is empty")
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("googlecalendar: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock, ids: dependencies.IDs}
	strict := generated.NewStrictHandler(impl, nil)
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
			request := input.RequestValidationInput.Request
			switch input.SecuritySchemeName {
			case "bearerAuth":
				if bearerMatches(request.Header.Get("Authorization"), token) {
					return nil
				}
			case "accessToken":
				if request.URL.Query().Get("access_token") == token {
					return nil
				}
			}
			return input.NewError(errors.New("Invalid Credentials"))
		}},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			if httpresource.HandleRouteMiss(err, w, r) {
				return
			}
			status := opts.StatusCode
			if status == 0 {
				status = http.StatusBadRequest
			}
			message := err.Error()
			reason := "invalid"
			googleStatus := ""
			if status == http.StatusUnauthorized {
				reason = "authError"
				googleStatus = "UNAUTHENTICATED"
				message = "Invalid Credentials"
			}
			writeError(w, httpError{Status: status, Message: message, Reason: reason, Domain: "global", GoogleStatus: googleStatus})
		},
	})
	impl.handler = validator(generated.Handler(strict))
	return impl, nil
}

func bearerMatches(header, token string) bool {
	scheme, value, ok := strings.Cut(strings.TrimSpace(header), " ")
	return ok && strings.EqualFold(scheme, "bearer") && value == token
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

func (s *server) CalendarCalendarListList(ctx context.Context, request generated.CalendarCalendarListListRequestObject) (generated.CalendarCalendarListListResponseObject, error) {
	calendars, err := loadCalendars(ctx, s.db)
	if err != nil {
		return nil, err
	}
	showHidden := false
	if request.Params.ShowHidden != nil {
		showHidden = *request.Params.ShowHidden
	}
	minimum := 0
	minRole := ""
	if request.Params.MinAccessRole != nil {
		minRole = string(*request.Params.MinAccessRole)
		rank, ok := roleRank(minRole)
		if !ok {
			return calendarListErr(bad(http.StatusBadRequest, "invalid", "Invalid value for minAccessRole."))
		}
		minimum = rank
	}
	filtered := make([]fixtureCalendar, 0, len(calendars))
	for _, calendar := range calendars {
		if calendar.Hidden && !showHidden {
			continue
		}
		if minimum > 0 {
			rank, ok := roleRank(calendar.AccessRole)
			if !ok || rank < minimum {
				continue
			}
		}
		filtered = append(filtered, calendar)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].Primary != filtered[j].Primary {
			return filtered[i].Primary
		}
		left, right := strings.ToLower(filtered[i].Summary), strings.ToLower(filtered[j].Summary)
		if left != right {
			return left < right
		}
		return filtered[i].ID < filtered[j].ID
	})
	limit, err := clampLimit(request.Params.MaxResults, listPageDefault, listPageMax)
	if err != nil {
		return calendarListErr(err)
	}
	fingerprint := pageTokenFingerprint("calendarList", minRole, strconv.FormatBool(showHidden))
	offset, err := decodePage(str(request.Params.PageToken), fingerprint, len(filtered))
	if err != nil {
		return calendarListErr(err)
	}
	page, next := pageSlice(filtered, offset, limit, fingerprint)
	items := make([]generated.CalendarListEntry, 0, len(page))
	maxEtag := int64(1)
	for _, calendar := range calendars {
		if calendar.Etag > maxEtag {
			maxEtag = calendar.Etag
		}
	}
	for _, calendar := range page {
		items = append(items, renderCalendarEntry(calendar))
	}
	return generated.CalendarCalendarListList200JSONResponse(renderCalendarList(maxEtag, items, next)), nil
}

func (s *server) CalendarCalendarsGet(ctx context.Context, request generated.CalendarCalendarsGetRequestObject) (generated.CalendarCalendarsGetResponseObject, error) {
	calendar, user, err := s.resolve(ctx, s.db, request.CalendarId)
	if err != nil {
		return calendarErr(err)
	}
	return generated.CalendarCalendarsGet200JSONResponse(renderCalendar(calendar, user.Email)), nil
}

func (s *server) CalendarEventsList(ctx context.Context, request generated.CalendarEventsListRequestObject) (generated.CalendarEventsListResponseObject, error) {
	calendar, user, err := s.resolve(ctx, s.db, request.CalendarId)
	if err != nil {
		return eventsErr(err)
	}
	display, err := responseZone(request.Params.TimeZone)
	if err != nil {
		return eventsErr(err)
	}
	limit, err := clampLimit(request.Params.MaxResults, eventPageDefault, eventPageMax)
	if err != nil {
		return eventsErr(err)
	}
	query, err := eventQuery(request.Params)
	if err != nil {
		return eventsErr(err)
	}
	loc, err := time.LoadLocation(calendar.TimeZone)
	if err != nil {
		return nil, err
	}
	events, err := loadEvents(ctx, s.db, calendar.ID)
	if err != nil {
		return nil, err
	}
	filtered, err := query.apply(events, loc, calendar.ID, organizerDisplayName(calendar, user))
	if err != nil {
		return eventsErr(err)
	}
	fingerprint := eventFingerprint(calendar.ID, request.Params)
	offset, err := decodePage(str(request.Params.PageToken), fingerprint, len(filtered))
	if err != nil {
		return eventsErr(err)
	}
	page, next := pageSlice(filtered, offset, limit, fingerprint)
	rendered := make([]generated.Event, 0, len(page))
	for _, event := range page {
		rendered = append(rendered, renderEvent(event, calendar, user, display))
	}
	return generated.CalendarEventsList200JSONResponse(renderEventList(calendar, rendered, next)), nil
}

func (s *server) CalendarEventsGet(ctx context.Context, request generated.CalendarEventsGetRequestObject) (generated.CalendarEventsGetResponseObject, error) {
	calendar, user, err := s.resolve(ctx, s.db, request.CalendarId)
	if err != nil {
		return eventErr(err)
	}
	display, err := responseZone(request.Params.TimeZone)
	if err != nil {
		return eventErr(err)
	}
	event, err := loadEvent(ctx, s.db, calendar.ID, request.EventId)
	if err == sql.ErrNoRows {
		return eventErr(notFound())
	}
	if err != nil {
		return nil, err
	}
	return generated.CalendarEventsGet200JSONResponse(renderEvent(event, calendar, user, display)), nil
}

func (s *server) CalendarEventsInsert(ctx context.Context, request generated.CalendarEventsInsertRequestObject) (generated.CalendarEventsInsertResponseObject, error) {
	if request.Body == nil {
		return insertErr(bad(http.StatusBadRequest, "required", "Missing start time."))
	}
	var created fixtureEvent
	var calendar fixtureCalendar
	var user fixtureUser
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		calendar, user, err = s.resolve(ctx, tx, request.CalendarId)
		if err != nil {
			return err
		}
		if err = requireWrite(calendar); err != nil {
			return err
		}
		created, err = s.buildEvent(ctx, tx, calendar, user, *request.Body)
		if err != nil {
			return err
		}
		if err = insertEvent(ctx, tx, created); err != nil {
			return err
		}
		return touchCalendar(ctx, tx, calendar.ID, created.Updated)
	})
	if err != nil {
		return insertErr(err)
	}
	return generated.CalendarEventsInsert200JSONResponse(renderEvent(created, calendar, user, nil)), nil
}

func (s *server) CalendarEventsPatch(ctx context.Context, request generated.CalendarEventsPatchRequestObject) (generated.CalendarEventsPatchResponseObject, error) {
	body := generated.Event{}
	if request.Body != nil {
		body = *request.Body
	}
	var updated fixtureEvent
	var calendar fixtureCalendar
	var user fixtureUser
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		calendar, user, err = s.resolve(ctx, tx, request.CalendarId)
		if err != nil {
			return err
		}
		event, err := loadEvent(ctx, tx, calendar.ID, request.EventId)
		if err == sql.ErrNoRows {
			return notFound()
		}
		if err != nil {
			return err
		}
		if err = requireWrite(calendar); err != nil {
			return err
		}
		next, changed, err := applyPatch(event, body, calendar.TimeZone)
		if err != nil {
			return err
		}
		if changed {
			next.Updated = formatStamp(s.clock.Now())
			next.Etag++
			if err = updateEvent(ctx, tx, next); err != nil {
				return err
			}
			if err = touchCalendar(ctx, tx, calendar.ID, next.Updated); err != nil {
				return err
			}
		}
		updated = next
		return nil
	})
	if err != nil {
		return patchErr(err)
	}
	return generated.CalendarEventsPatch200JSONResponse(renderEvent(updated, calendar, user, nil)), nil
}

func (s *server) CalendarEventsDelete(ctx context.Context, request generated.CalendarEventsDeleteRequestObject) (generated.CalendarEventsDeleteResponseObject, error) {
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		calendar, _, err := s.resolve(ctx, tx, request.CalendarId)
		if err != nil {
			return err
		}
		event, err := loadEvent(ctx, tx, calendar.ID, request.EventId)
		if err == sql.ErrNoRows {
			return notFound()
		}
		if err != nil {
			return err
		}
		if err = requireWrite(calendar); err != nil {
			return err
		}
		if event.Status == "cancelled" {
			return bad(http.StatusGone, "deleted", "Resource has been deleted")
		}
		event.Status = "cancelled"
		event.Updated = formatStamp(s.clock.Now())
		event.Etag++
		if err = updateEvent(ctx, tx, event); err != nil {
			return err
		}
		return touchCalendar(ctx, tx, calendar.ID, event.Updated)
	})
	if err != nil {
		return deleteErr(err)
	}
	return generated.CalendarEventsDelete204Response{}, nil
}

func (s *server) resolve(ctx context.Context, conn sqlConn, calendarID string) (fixtureCalendar, fixtureUser, error) {
	user, err := loadViewer(ctx, conn)
	if err != nil {
		return fixtureCalendar{}, fixtureUser{}, err
	}
	id := calendarID
	if id == "primary" {
		id = user.Email
	}
	calendar, err := loadCalendar(ctx, conn, id)
	if err == sql.ErrNoRows {
		return fixtureCalendar{}, user, notFound()
	}
	if err != nil {
		return fixtureCalendar{}, user, err
	}
	return calendar, user, nil
}

func (s *server) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *server) buildEvent(ctx context.Context, conn sqlConn, calendar fixtureCalendar, user fixtureUser, body generated.Event) (fixtureEvent, error) {
	start, err := normalizeWhen(body.Start, "Missing start time.")
	if err != nil {
		return fixtureEvent{}, err
	}
	end, err := normalizeWhen(body.End, "Missing end time.")
	if err != nil {
		return fixtureEvent{}, err
	}
	if err = ensureSpan(start, end, calendar.TimeZone); err != nil {
		return fixtureEvent{}, err
	}
	id := str(body.Id)
	if id == "" {
		raw, err := s.ids.Next(ctx, "event")
		if err != nil {
			return fixtureEvent{}, err
		}
		id = newEventID(raw)
	} else if !validEventID(id) {
		return fixtureEvent{}, bad(http.StatusBadRequest, "invalid", "Invalid resource id value.")
	}
	exists, err := eventExists(ctx, conn, calendar.ID, id)
	if err != nil {
		return fixtureEvent{}, err
	}
	if exists {
		return fixtureEvent{}, bad(http.StatusConflict, "duplicate", "The requested identifier already exists.")
	}
	status := "confirmed"
	if body.Status != nil {
		status = string(*body.Status)
	}
	icalUID := id + "@google.com"
	if body.ICalUID != nil && *body.ICalUID != "" {
		icalUID = *body.ICalUID
	}
	now := formatStamp(s.clock.Now())
	return fixtureEvent{
		ID: id, CalendarID: calendar.ID, Status: status, Summary: str(body.Summary),
		Description: str(body.Description), Location: str(body.Location), Start: start, End: end,
		Created: now, Updated: now, Sequence: 0, ICalUID: icalUID, Etag: 1, CreatorEmail: user.Email,
	}, nil
}

func applyPatch(event fixtureEvent, body generated.Event, zone string) (fixtureEvent, bool, error) {
	next := event
	changed := false
	if body.Summary != nil && *body.Summary != event.Summary {
		next.Summary = *body.Summary
		changed = true
	}
	if body.Description != nil && *body.Description != event.Description {
		next.Description = *body.Description
		changed = true
	}
	if body.Location != nil && *body.Location != event.Location {
		next.Location = *body.Location
		changed = true
	}
	if body.Status != nil && string(*body.Status) != event.Status {
		next.Status = string(*body.Status)
		changed = true
	}
	if body.ICalUID != nil && *body.ICalUID != "" && *body.ICalUID != event.ICalUID {
		next.ICalUID = *body.ICalUID
		changed = true
	}
	start, startChanged, err := mergeWhen(event.Start, body.Start)
	if err != nil {
		return fixtureEvent{}, false, err
	}
	end, endChanged, err := mergeWhen(event.End, body.End)
	if err != nil {
		return fixtureEvent{}, false, err
	}
	if startChanged || endChanged {
		if err = ensureSpan(start, end, zone); err != nil {
			return fixtureEvent{}, false, err
		}
		next.Start, next.End = start, end
		next.Sequence++
		changed = true
	}
	return next, changed, nil
}

func requireWrite(calendar fixtureCalendar) error {
	if canWrite(calendar.AccessRole) {
		return nil
	}
	return bad(http.StatusForbidden, "requiredAccessLevel", "You need to have writer access to this calendar.")
}

func responseZone(requested *string) (*time.Location, error) {
	if requested == nil || strings.TrimSpace(*requested) == "" {
		return nil, nil
	}
	loc, err := time.LoadLocation(strings.TrimSpace(*requested))
	if err != nil {
		return nil, bad(http.StatusBadRequest, "invalid", "Invalid time zone.")
	}
	return loc, nil
}

func eventQuery(params generated.CalendarEventsListParams) (listQuery, error) {
	timeMin, err := parseOptionalBound(params.TimeMin, "timeMin")
	if err != nil {
		return listQuery{}, err
	}
	timeMax, err := parseOptionalBound(params.TimeMax, "timeMax")
	if err != nil {
		return listQuery{}, err
	}
	updatedMin, err := parseOptionalInstant(params.UpdatedMin, "updatedMin")
	if err != nil {
		return listQuery{}, err
	}
	return listQuery{
		OrderBy: str(params.OrderBy), SingleEvents: boolValue(params.SingleEvents), ShowDeleted: boolValue(params.ShowDeleted),
		Query: str(params.Q), ICalUID: str(params.ICalUID), TimeMin: timeMin, TimeMax: timeMax, UpdatedMin: updatedMin,
	}, nil
}

func eventFingerprint(calendarID string, params generated.CalendarEventsListParams) string {
	return pageTokenFingerprint(calendarID, str(params.OrderBy), str(params.Q), strconv.FormatBool(boolValue(params.ShowDeleted)),
		strconv.FormatBool(boolValue(params.SingleEvents)), str(params.TimeMin), str(params.TimeMax), str(params.UpdatedMin), str(params.ICalUID))
}

func newEventID(source string) string {
	sum := sha256.Sum256([]byte(source))
	return strings.ToLower(base32.HexEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:16]))
}

func boolValue(value *bool) bool { return value != nil && *value }

func respondErr[R any](err error, wrap func(generated.ErrorEnvelope, int) R) (R, error) {
	var zero R
	var httpErr httpError
	if errors.As(err, &httpErr) {
		return wrap(errorEnvelope(httpErr), httpErr.Status), nil
	}
	return zero, err
}

func eventsErr(err error) (generated.CalendarEventsListResponseObject, error) {
	return respondErr(err, func(body generated.ErrorEnvelope, status int) generated.CalendarEventsListResponseObject {
		return generated.CalendarEventsListdefaultJSONResponse{Body: body, StatusCode: status}
	})
}

func eventErr(err error) (generated.CalendarEventsGetResponseObject, error) {
	return respondErr(err, func(body generated.ErrorEnvelope, status int) generated.CalendarEventsGetResponseObject {
		return generated.CalendarEventsGetdefaultJSONResponse{Body: body, StatusCode: status}
	})
}

func insertErr(err error) (generated.CalendarEventsInsertResponseObject, error) {
	return respondErr(err, func(body generated.ErrorEnvelope, status int) generated.CalendarEventsInsertResponseObject {
		return generated.CalendarEventsInsertdefaultJSONResponse{Body: body, StatusCode: status}
	})
}

func patchErr(err error) (generated.CalendarEventsPatchResponseObject, error) {
	return respondErr(err, func(body generated.ErrorEnvelope, status int) generated.CalendarEventsPatchResponseObject {
		return generated.CalendarEventsPatchdefaultJSONResponse{Body: body, StatusCode: status}
	})
}

func deleteErr(err error) (generated.CalendarEventsDeleteResponseObject, error) {
	return respondErr(err, func(body generated.ErrorEnvelope, status int) generated.CalendarEventsDeleteResponseObject {
		return generated.CalendarEventsDeletedefaultJSONResponse{Body: body, StatusCode: status}
	})
}

func calendarErr(err error) (generated.CalendarCalendarsGetResponseObject, error) {
	return respondErr(err, func(body generated.ErrorEnvelope, status int) generated.CalendarCalendarsGetResponseObject {
		return generated.CalendarCalendarsGetdefaultJSONResponse{Body: body, StatusCode: status}
	})
}

func calendarListErr(err error) (generated.CalendarCalendarListListResponseObject, error) {
	return respondErr(err, func(body generated.ErrorEnvelope, status int) generated.CalendarCalendarListListResponseObject {
		return generated.CalendarCalendarListListdefaultJSONResponse{Body: body, StatusCode: status}
	})
}

func errorEnvelope(err httpError) generated.ErrorEnvelope {
	body := generated.ErrorBody{
		Code: err.Status, Message: err.Message,
		Errors: []generated.ErrorDetail{{Domain: err.Domain, Reason: err.Reason, Message: err.Message}},
	}
	if err.GoogleStatus != "" {
		status := err.GoogleStatus
		body.Status = &status
	}
	return generated.ErrorEnvelope{Error: body}
}

func writeError(w http.ResponseWriter, err httpError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(err.Status)
	_ = json.NewEncoder(w).Encode(errorEnvelope(err))
}
