package highlevel

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/highlevel/generated"
	"github.com/getkin/kin-openapi/openapi3filter"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"
)

type server struct {
	db      *sql.DB
	clock   httpresource.Clock
	ids     httpresource.IDGenerator
	handler http.Handler
}

var _ generated.StrictServerInterface = (*server)(nil)

// reply answers every operation with HighLevel's JSON; the strict server
// only needs each operation's Visit method.
type reply struct {
	status int
	body   any
}

func (r reply) write(w http.ResponseWriter) error {
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(r.body)
}

func (r reply) VisitGetCalendarEventsResponse(w http.ResponseWriter) error      { return r.write(w) }
func (r reply) VisitGetAppointmentResponse(w http.ResponseWriter) error         { return r.write(w) }
func (r reply) VisitEditAppointmentResponse(w http.ResponseWriter) error        { return r.write(w) }
func (r reply) VisitCreateContactResponse(w http.ResponseWriter) error          { return r.write(w) }
func (r reply) VisitSearchContactsAdvancedResponse(w http.ResponseWriter) error { return r.write(w) }
func (r reply) VisitGetContactResponse(w http.ResponseWriter) error             { return r.write(w) }
func (r reply) VisitUpdateContactResponse(w http.ResponseWriter) error          { return r.write(w) }
func (r reply) VisitSendANewMessageResponse(w http.ResponseWriter) error        { return r.write(w) }
func (r reply) VisitSearchConversationResponse(w http.ResponseWriter) error     { return r.write(w) }
func (r reply) VisitGetConversationResponse(w http.ResponseWriter) error        { return r.write(w) }
func (r reply) VisitGetMessagesResponse(w http.ResponseWriter) error            { return r.write(w) }
func (r reply) VisitGetPipelinesResponse(w http.ResponseWriter) error           { return r.write(w) }
func (r reply) VisitSearchOpportunityResponse(w http.ResponseWriter) error      { return r.write(w) }
func (r reply) VisitGetOpportunityResponse(w http.ResponseWriter) error         { return r.write(w) }
func (r reply) VisitUpdateOpportunityResponse(w http.ResponseWriter) error      { return r.write(w) }

// fail is HighLevel's error body: {"statusCode": n, "message": "..."}.
func fail(status int, message string) reply {
	return reply{status: status, body: map[string]any{"statusCode": status, "message": message}}
}

func writeError(w http.ResponseWriter, status int, message string) {
	_ = fail(status, message).write(w)
}

type rawBodyKey struct{}

func withRawBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Body == nil || request.Method == http.MethodGet {
			next.ServeHTTP(w, request)
			return
		}
		raw, err := io.ReadAll(request.Body)
		_ = request.Body.Close()
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		cloned := request.Clone(context.WithValue(request.Context(), rawBodyKey{}, raw))
		cloned.Body = io.NopCloser(bytes.NewReader(raw))
		cloned.ContentLength = int64(len(raw))
		next.ServeHTTP(w, cloned)
	})
}

func bodyMap(ctx context.Context) map[string]any {
	raw, _ := ctx.Value(rawBodyKey{}).([]byte)
	fields := map[string]any{}
	_ = json.Unmarshal(raw, &fields)
	return fields
}

func newServer(ctx context.Context, dependencies httpresource.ServerDependencies) (*server, error) {
	if dependencies.DB == nil || dependencies.Clock == nil || dependencies.IDs == nil || dependencies.Secrets == nil {
		return nil, fmt.Errorf("highlevel: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("highlevel: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("highlevel: synthetic token is empty")
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("highlevel: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock, ids: dependencies.IDs}
	generatedHandler := generated.Handler(generated.NewStrictHandler(impl, nil))
	// The validator enforces the spec's required `Version` header and its
	// per-operation value, as HighLevel does.
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{
			ExcludeRequestBody:    true,
			MultiError:            false,
			IncludeResponseStatus: false,
			AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
				if input.RequestValidationInput.Request.Header.Get("Authorization") != "Bearer "+token {
					return input.NewError(errors.New("Invalid JWT"))
				}
				return nil
			},
		},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, _ *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			status := opts.StatusCode
			if status == 0 {
				status = http.StatusBadRequest
			}
			writeError(w, status, err.Error())
		},
	})
	impl.handler = withRawBody(validator(generatedHandler))
	return impl, nil
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

// ---- storage --------------------------------------------------------------

func (s *server) all(ctx context.Context, kind string) ([]map[string]any, error) {
	return listRecords(ctx, s.db, kind)
}

func (s *server) get(ctx context.Context, kind, id string) (map[string]any, error) {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT body FROM records WHERE kind=? AND id=?`, kind, id).Scan(&raw); err != nil {
		return nil, err
	}
	item := map[string]any{}
	return item, json.Unmarshal([]byte(raw), &item)
}

func (s *server) put(ctx context.Context, kind string, item map[string]any) error {
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO records(kind, id, body) VALUES(?, ?, ?)
		ON CONFLICT(kind, id) DO UPDATE SET body=excluded.body`, kind, str(item, "id"), string(raw))
	return err
}

func (s *server) locationID(ctx context.Context) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM location`).Scan(&id)
	return id, err
}

// checkLocation answers 403 for a location the token cannot reach, as
// HighLevel does for a sub-account token.
func (s *server) checkLocation(ctx context.Context, requested string) (*reply, error) {
	id, err := s.locationID(ctx)
	if err != nil {
		return nil, err
	}
	if requested != id {
		denied := fail(http.StatusForbidden, "The token does not have access to this location.")
		return &denied, nil
	}
	return nil, nil
}

func (s *server) now() time.Time { return s.clock.Now().UTC() }

func isoNow(t time.Time) string { return t.Format("2006-01-02T15:04:05.000Z") }

func (s *server) newID(ctx context.Context, kind string) (string, error) {
	return s.ids.Next(ctx, "highlevel."+kind)
}

// ---- contacts -------------------------------------------------------------

func (s *server) SearchContactsAdvanced(ctx context.Context, _ generated.SearchContactsAdvancedRequestObject) (generated.SearchContactsAdvancedResponseObject, error) {
	body := bodyMap(ctx)
	location, _ := body["locationId"].(string)
	if location == "" {
		return fail(http.StatusUnprocessableEntity, "locationId should not be empty"), nil
	}
	if denied, err := s.checkLocation(ctx, location); denied != nil || err != nil {
		return orReply(denied), err
	}
	contacts, err := s.all(ctx, "contacts")
	if err != nil {
		return nil, err
	}
	query := strings.ToLower(strings.TrimSpace(fmt.Sprint(body["query"])))
	if body["query"] == nil {
		query = ""
	}
	filters, _ := body["filters"].([]any)
	matched := []map[string]any{}
	for _, contact := range contacts {
		if query != "" && !contactMatches(contact, query) {
			continue
		}
		if !matchesFilters(contact, filters) {
			continue
		}
		matched = append(matched, contact)
	}
	limit := 20
	if n, ok := body["pageLimit"].(float64); ok && n > 0 {
		limit = int(n)
	}
	total := len(matched)
	if len(matched) > limit {
		matched = matched[:limit]
	}
	return reply{body: map[string]any{"contacts": matched, "total": total}}, nil
}

func contactMatches(contact map[string]any, query string) bool {
	digits := onlyDigits(query)
	for _, key := range []string{"firstName", "lastName", "email", "companyName"} {
		if strings.Contains(strings.ToLower(str(contact, key)), query) {
			return true
		}
	}
	full := strings.ToLower(str(contact, "firstName") + " " + str(contact, "lastName"))
	if strings.Contains(full, query) {
		return true
	}
	return digits != "" && len(digits) >= 4 && strings.Contains(onlyDigits(str(contact, "phone")), digits)
}

// matchesFilters applies HighLevel search filters {field, operator, value}
// with the eq, not_eq, contains and exists operators.
func matchesFilters(contact map[string]any, filters []any) bool {
	for _, raw := range filters {
		filter, _ := raw.(map[string]any)
		field, _ := filter["field"].(string)
		operator, _ := filter["operator"].(string)
		var actual string
		switch value := contact[field].(type) {
		case []any:
			parts := make([]string, 0, len(value))
			for _, v := range value {
				parts = append(parts, strings.ToLower(fmt.Sprint(v)))
			}
			actual = "|" + strings.Join(parts, "|") + "|"
		case nil:
			actual = ""
		default:
			actual = strings.ToLower(fmt.Sprint(value))
		}
		wanted := strings.ToLower(fmt.Sprint(filter["value"]))
		_, isList := contact[field].([]any)
		switch operator {
		case "eq":
			if isList && !strings.Contains(actual, "|"+wanted+"|") || !isList && actual != wanted {
				return false
			}
		case "not_eq":
			if isList && strings.Contains(actual, "|"+wanted+"|") || !isList && actual == wanted {
				return false
			}
		case "contains":
			if !strings.Contains(actual, wanted) {
				return false
			}
		case "exists":
			if actual == "" || actual == "||" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func onlyDigits(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *server) GetContact(ctx context.Context, request generated.GetContactRequestObject) (generated.GetContactResponseObject, error) {
	contact, err := s.get(ctx, "contacts", request.ContactId)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Contact not found"), nil
	}
	if err != nil {
		return nil, err
	}
	return reply{body: map[string]any{"contact": contact}}, nil
}

// CreateContact refuses a second contact with the same email or phone, as a
// location with duplicate prevention (the default) does.
func (s *server) CreateContact(ctx context.Context, _ generated.CreateContactRequestObject) (generated.CreateContactResponseObject, error) {
	body := bodyMap(ctx)
	location, _ := body["locationId"].(string)
	if denied, err := s.checkLocation(ctx, location); denied != nil || err != nil {
		return orReply(denied), err
	}
	contacts, err := s.all(ctx, "contacts")
	if err != nil {
		return nil, err
	}
	email := strings.ToLower(strings.TrimSpace(fmt.Sprint(valueOr(body["email"], ""))))
	phone := onlyDigits(fmt.Sprint(valueOr(body["phone"], "")))
	for _, contact := range contacts {
		field := ""
		if email != "" && strings.EqualFold(str(contact, "email"), email) {
			field = "email"
		} else if phone != "" && onlyDigits(str(contact, "phone")) == phone {
			field = "phone"
		}
		if field != "" {
			return reply{status: http.StatusBadRequest, body: map[string]any{
				"statusCode": 400, "message": "This location does not allow duplicated contacts.",
				"meta": map[string]any{"contactId": str(contact, "id"), "matchingField": field},
			}}, nil
		}
	}
	id, err := s.newID(ctx, "contact")
	if err != nil {
		return nil, err
	}
	contact := map[string]any{}
	for key, value := range body {
		contact[key] = value
	}
	contact["id"] = id
	if email != "" {
		contact["email"] = email
	}
	if _, ok := contact["tags"]; !ok {
		contact["tags"] = []any{}
	}
	if _, ok := contact["dnd"]; !ok {
		contact["dnd"] = false
	}
	contact["dateAdded"] = isoNow(s.now())
	contact["dateUpdated"] = contact["dateAdded"]
	if err := s.put(ctx, "contacts", contact); err != nil {
		return nil, err
	}
	return reply{status: http.StatusCreated, body: map[string]any{"contact": contact}}, nil
}

func (s *server) UpdateContact(ctx context.Context, request generated.UpdateContactRequestObject) (generated.UpdateContactResponseObject, error) {
	contact, err := s.get(ctx, "contacts", request.ContactId)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Contact not found"), nil
	}
	if err != nil {
		return nil, err
	}
	for key, value := range bodyMap(ctx) {
		if key == "id" || key == "locationId" {
			continue
		}
		contact[key] = value
	}
	contact["dateUpdated"] = isoNow(s.now())
	if err := s.put(ctx, "contacts", contact); err != nil {
		return nil, err
	}
	// HighLevel spells it "succeded".
	return reply{body: map[string]any{"succeded": true, "contact": contact}}, nil
}

// ---- conversations --------------------------------------------------------

func (s *server) SearchConversation(ctx context.Context, request generated.SearchConversationRequestObject) (generated.SearchConversationResponseObject, error) {
	p := request.Params
	if denied, err := s.checkLocation(ctx, p.LocationId); denied != nil || err != nil {
		return orReply(denied), err
	}
	conversations, err := s.all(ctx, "conversations")
	if err != nil {
		return nil, err
	}
	matched := []map[string]any{}
	for _, conversation := range conversations {
		if p.ContactId != nil && str(conversation, "contactId") != *p.ContactId {
			continue
		}
		if p.Id != nil && str(conversation, "id") != *p.Id {
			continue
		}
		if p.Status != nil {
			unread, _ := conversation["unreadCount"].(float64)
			switch string(*p.Status) {
			case "unread":
				if unread == 0 {
					continue
				}
			case "read":
				if unread > 0 {
					continue
				}
			case "starred":
				if starred, _ := conversation["starred"].(bool); !starred {
					continue
				}
			}
		}
		if p.Query != nil && *p.Query != "" {
			needle := strings.ToLower(*p.Query)
			hay := strings.ToLower(str(conversation, "fullName") + " " + str(conversation, "email") + " " + str(conversation, "phone") + " " + str(conversation, "lastMessageBody"))
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		matched = append(matched, conversation)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		a, _ := matched[i]["lastMessageDate"].(float64)
		b, _ := matched[j]["lastMessageDate"].(float64)
		return a > b
	})
	total := len(matched)
	if p.Limit != nil && int(*p.Limit) > 0 && int(*p.Limit) < len(matched) {
		matched = matched[:int(*p.Limit)]
	}
	return reply{body: map[string]any{"conversations": matched, "total": total}}, nil
}

func (s *server) GetConversation(ctx context.Context, request generated.GetConversationRequestObject) (generated.GetConversationResponseObject, error) {
	conversation, err := s.get(ctx, "conversations", request.ConversationId)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Conversation not found"), nil
	}
	if err != nil {
		return nil, err
	}
	return reply{body: conversation}, nil
}

// GetMessages lists a conversation's messages newest first, 20 at a time,
// paging with lastMessageId. The shape follows HighLevel's published schema.
func (s *server) GetMessages(ctx context.Context, request generated.GetMessagesRequestObject) (generated.GetMessagesResponseObject, error) {
	if _, err := s.get(ctx, "conversations", request.ConversationId); errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Conversation not found"), nil
	} else if err != nil {
		return nil, err
	}
	all, err := s.all(ctx, "messages")
	if err != nil {
		return nil, err
	}
	messages := []map[string]any{}
	for _, message := range all {
		if str(message, "conversationId") != request.ConversationId {
			continue
		}
		if request.Params.Type != nil && !strings.Contains(string(*request.Params.Type), str(message, "messageType")) {
			continue
		}
		messages = append(messages, message)
	}
	sort.SliceStable(messages, func(i, j int) bool { return str(messages[i], "dateAdded") > str(messages[j], "dateAdded") })
	if request.Params.LastMessageId != nil {
		for i, message := range messages {
			if str(message, "id") == *request.Params.LastMessageId {
				messages = messages[i+1:]
				break
			}
		}
	}
	limit := 20
	if request.Params.Limit != nil && int(*request.Params.Limit) > 0 {
		limit = int(*request.Params.Limit)
	}
	nextPage := len(messages) > limit
	if nextPage {
		messages = messages[:limit]
	}
	last := ""
	if len(messages) > 0 {
		last = str(messages[len(messages)-1], "id")
	}
	return reply{body: map[string]any{"lastMessageId": last, "nextPage": nextPage, "messages": messages}}, nil
}

// SendANewMessage sends an SMS or email to a contact, opening a conversation
// when none exists. HighLevel refuses SMS to a contact without a phone or
// with DND on.
func (s *server) SendANewMessage(ctx context.Context, _ generated.SendANewMessageRequestObject) (generated.SendANewMessageResponseObject, error) {
	body := bodyMap(ctx)
	kind, _ := body["type"].(string)
	contactID, _ := body["contactId"].(string)
	text, _ := body["message"].(string)
	contact, err := s.get(ctx, "contacts", contactID)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Contact not found"), nil
	}
	if err != nil {
		return nil, err
	}
	var messageType string
	switch kind {
	case "SMS":
		messageType = "TYPE_SMS"
		if str(contact, "phone") == "" {
			return fail(http.StatusBadRequest, "Contact does not have a phone number."), nil
		}
		if dndFor(contact, "SMS") {
			return fail(http.StatusBadRequest, "Cannot send message as DND is active for SMS."), nil
		}
		if strings.TrimSpace(text) == "" {
			return fail(http.StatusUnprocessableEntity, "message should not be empty"), nil
		}
	case "Email":
		messageType = "TYPE_EMAIL"
		if str(contact, "email") == "" {
			return fail(http.StatusBadRequest, "Contact does not have an email address."), nil
		}
		if dndFor(contact, "Email") {
			return fail(http.StatusBadRequest, "Cannot send message as DND is active for Email."), nil
		}
		if strings.TrimSpace(text) == "" && strings.TrimSpace(fmt.Sprint(valueOr(body["html"], ""))) == "" {
			return fail(http.StatusUnprocessableEntity, "message or html should not be empty"), nil
		}
	default:
		return fail(http.StatusUnprocessableEntity, "type must be one of SMS, Email"), nil
	}
	conversation, err := s.conversationFor(ctx, contact)
	if err != nil {
		return nil, err
	}
	messageID, err := s.newID(ctx, "message")
	if err != nil {
		return nil, err
	}
	now := s.now()
	message := map[string]any{
		"id": messageID, "conversationId": str(conversation, "id"), "contactId": contactID,
		"locationId": str(conversation, "locationId"), "direction": "outbound", "messageType": messageType,
		"body": text, "status": "sent", "dateAdded": isoNow(now),
	}
	if subject, ok := body["subject"].(string); ok {
		message["subject"] = subject
	}
	if html, ok := body["html"].(string); ok {
		message["html"] = html
	}
	if err := s.put(ctx, "messages", message); err != nil {
		return nil, err
	}
	conversation["lastMessageBody"] = text
	conversation["lastMessageDate"] = float64(now.UnixMilli())
	conversation["lastMessageType"] = messageType
	conversation["lastMessageDirection"] = "outbound"
	conversation["unreadCount"] = float64(0)
	if err := s.put(ctx, "conversations", conversation); err != nil {
		return nil, err
	}
	return reply{body: map[string]any{"conversationId": str(conversation, "id"), "messageId": messageID, "msg": "Message queued successfully."}}, nil
}

func dndFor(contact map[string]any, channel string) bool {
	if dnd, _ := contact["dnd"].(bool); dnd {
		return true
	}
	settings, _ := contact["dndSettings"].(map[string]any)
	entry, _ := settings[channel].(map[string]any)
	return str(entry, "status") == "active"
}

func (s *server) conversationFor(ctx context.Context, contact map[string]any) (map[string]any, error) {
	conversations, err := s.all(ctx, "conversations")
	if err != nil {
		return nil, err
	}
	for _, conversation := range conversations {
		if str(conversation, "contactId") == str(contact, "id") {
			return conversation, nil
		}
	}
	id, err := s.newID(ctx, "conversation")
	if err != nil {
		return nil, err
	}
	location, err := s.locationID(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": id, "contactId": str(contact, "id"), "locationId": location, "type": "TYPE_PHONE",
		"fullName": strings.TrimSpace(str(contact, "firstName") + " " + str(contact, "lastName")),
		"email":    str(contact, "email"), "phone": str(contact, "phone"), "unreadCount": float64(0),
	}, nil
}

// ---- opportunities --------------------------------------------------------

func (s *server) GetPipelines(ctx context.Context, request generated.GetPipelinesRequestObject) (generated.GetPipelinesResponseObject, error) {
	if denied, err := s.checkLocation(ctx, request.Params.LocationId); denied != nil || err != nil {
		return orReply(denied), err
	}
	pipelines, err := s.all(ctx, "pipelines")
	if err != nil {
		return nil, err
	}
	return reply{body: map[string]any{"pipelines": pipelines}}, nil
}

func (s *server) SearchOpportunity(ctx context.Context, request generated.SearchOpportunityRequestObject) (generated.SearchOpportunityResponseObject, error) {
	p := request.Params
	if denied, err := s.checkLocation(ctx, p.LocationId); denied != nil || err != nil {
		return orReply(denied), err
	}
	opportunities, err := s.all(ctx, "opportunities")
	if err != nil {
		return nil, err
	}
	matched := []map[string]any{}
	for _, opportunity := range opportunities {
		if p.PipelineId != nil && str(opportunity, "pipelineId") != *p.PipelineId ||
			p.PipelineStageId != nil && str(opportunity, "pipelineStageId") != *p.PipelineStageId ||
			p.ContactId != nil && str(opportunity, "contactId") != *p.ContactId ||
			p.AssignedTo != nil && str(opportunity, "assignedTo") != *p.AssignedTo ||
			p.Id != nil && str(opportunity, "id") != *p.Id {
			continue
		}
		if p.Status != nil && string(*p.Status) != "all" && str(opportunity, "status") != string(*p.Status) {
			continue
		}
		if p.Q != nil && *p.Q != "" && !strings.Contains(strings.ToLower(str(opportunity, "name")), strings.ToLower(*p.Q)) {
			continue
		}
		matched = append(matched, opportunity)
	}
	total := len(matched)
	if p.Limit != nil && int(*p.Limit) > 0 && int(*p.Limit) < len(matched) {
		matched = matched[:int(*p.Limit)]
	}
	return reply{body: map[string]any{"opportunities": matched, "meta": map[string]any{"total": total, "currentPage": 1}, "aggregations": map[string]any{}}}, nil
}

func (s *server) GetOpportunity(ctx context.Context, request generated.GetOpportunityRequestObject) (generated.GetOpportunityResponseObject, error) {
	opportunity, err := s.get(ctx, "opportunities", request.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Opportunity not found"), nil
	}
	if err != nil {
		return nil, err
	}
	return reply{body: map[string]any{"opportunity": opportunity}}, nil
}

// UpdateOpportunity moves an opportunity; a stage must belong to its
// pipeline (or to the pipelineId sent with it).
func (s *server) UpdateOpportunity(ctx context.Context, request generated.UpdateOpportunityRequestObject) (generated.UpdateOpportunityResponseObject, error) {
	opportunity, err := s.get(ctx, "opportunities", request.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Opportunity not found"), nil
	}
	if err != nil {
		return nil, err
	}
	body := bodyMap(ctx)
	pipelineID := str(opportunity, "pipelineId")
	if next, ok := body["pipelineId"].(string); ok && next != "" {
		pipelineID = next
	}
	stageID := str(opportunity, "pipelineStageId")
	if next, ok := body["pipelineStageId"].(string); ok && next != "" {
		stageID = next
	}
	pipeline, err := s.get(ctx, "pipelines", pipelineID)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Pipeline not found"), nil
	}
	if err != nil {
		return nil, err
	}
	if !pipelineHasStage(pipeline, stageID) {
		return fail(http.StatusBadRequest, "Pipeline stage "+stageID+" does not belong to pipeline "+pipelineID), nil
	}
	if status, ok := body["status"].(string); ok {
		switch status {
		case "open", "won", "lost", "abandoned":
		default:
			return fail(http.StatusUnprocessableEntity, "status must be one of open, won, lost, abandoned"), nil
		}
	}
	for key, value := range body {
		if key == "id" || key == "locationId" {
			continue
		}
		opportunity[key] = value
	}
	opportunity["pipelineId"] = pipelineID
	opportunity["pipelineStageId"] = stageID
	opportunity["updatedAt"] = isoNow(s.now())
	if err := s.put(ctx, "opportunities", opportunity); err != nil {
		return nil, err
	}
	return reply{body: map[string]any{"opportunity": opportunity}}, nil
}

// ---- calendars ------------------------------------------------------------

// GetCalendarEvents lists events that overlap [startTime, endTime] (epoch
// milliseconds) for a calendar, user or group; HighLevel needs one of them.
func (s *server) GetCalendarEvents(ctx context.Context, request generated.GetCalendarEventsRequestObject) (generated.GetCalendarEventsResponseObject, error) {
	p := request.Params
	if denied, err := s.checkLocation(ctx, p.LocationId); denied != nil || err != nil {
		return orReply(denied), err
	}
	if p.CalendarId == nil && p.UserId == nil && p.GroupId == nil {
		return fail(http.StatusUnprocessableEntity, "Either of calendarId, userId or groupId is required"), nil
	}
	start, errStart := strconv.ParseInt(p.StartTime, 10, 64)
	end, errEnd := strconv.ParseInt(p.EndTime, 10, 64)
	if errStart != nil || errEnd != nil {
		return fail(http.StatusUnprocessableEntity, "startTime and endTime must be epoch milliseconds"), nil
	}
	events, err := s.all(ctx, "events")
	if err != nil {
		return nil, err
	}
	matched := []map[string]any{}
	for _, event := range events {
		if p.CalendarId != nil && str(event, "calendarId") != *p.CalendarId ||
			p.UserId != nil && str(event, "assignedUserId") != *p.UserId {
			continue
		}
		eventStart, _ := time.Parse(time.RFC3339, str(event, "startTime"))
		eventEnd, _ := time.Parse(time.RFC3339, str(event, "endTime"))
		if eventEnd.UnixMilli() < start || eventStart.UnixMilli() > end {
			continue
		}
		matched = append(matched, event)
	}
	sort.SliceStable(matched, func(i, j int) bool { return str(matched[i], "startTime") < str(matched[j], "startTime") })
	return reply{body: map[string]any{"events": matched}}, nil
}

func (s *server) GetAppointment(ctx context.Context, request generated.GetAppointmentRequestObject) (generated.GetAppointmentResponseObject, error) {
	event, err := s.get(ctx, "events", request.EventId)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Appointment not found"), nil
	}
	if err != nil {
		return nil, err
	}
	return reply{body: map[string]any{"event": event}}, nil
}

// EditAppointment reschedules or changes an appointment. The new slot must
// end after it starts and must not overlap another booked appointment on the
// same calendar.
func (s *server) EditAppointment(ctx context.Context, request generated.EditAppointmentRequestObject) (generated.EditAppointmentResponseObject, error) {
	event, err := s.get(ctx, "events", request.EventId)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusBadRequest, "Appointment not found"), nil
	}
	if err != nil {
		return nil, err
	}
	body := bodyMap(ctx)
	startText := str(event, "startTime")
	if next, ok := body["startTime"].(string); ok && next != "" {
		startText = next
	}
	endText := str(event, "endTime")
	if next, ok := body["endTime"].(string); ok && next != "" {
		endText = next
	}
	start, errStart := time.Parse(time.RFC3339, startText)
	end, errEnd := time.Parse(time.RFC3339, endText)
	if errStart != nil || errEnd != nil {
		return fail(http.StatusUnprocessableEntity, "startTime and endTime must be ISO 8601 date-times"), nil
	}
	if !end.After(start) {
		return fail(http.StatusUnprocessableEntity, "endTime must be after startTime"), nil
	}
	if status, ok := body["appointmentStatus"].(string); ok {
		switch status {
		case "new", "confirmed", "cancelled", "showed", "noshow", "invalid":
		default:
			return fail(http.StatusUnprocessableEntity, "appointmentStatus is not valid"), nil
		}
	}
	calendarID := str(event, "calendarId")
	if next, ok := body["calendarId"].(string); ok && next != "" {
		calendarID = next
	}
	ignoreSlots, _ := body["ignoreFreeSlotValidation"].(bool)
	if !ignoreSlots && str(event, "appointmentStatus") != "cancelled" && body["appointmentStatus"] != "cancelled" {
		events, err := s.all(ctx, "events")
		if err != nil {
			return nil, err
		}
		for _, other := range events {
			if str(other, "id") == request.EventId || str(other, "calendarId") != calendarID || str(other, "appointmentStatus") == "cancelled" {
				continue
			}
			otherStart, _ := time.Parse(time.RFC3339, str(other, "startTime"))
			otherEnd, _ := time.Parse(time.RFC3339, str(other, "endTime"))
			if start.Before(otherEnd) && otherStart.Before(end) {
				return fail(http.StatusBadRequest, "The slot you have selected is no longer available."), nil
			}
		}
	}
	for key, value := range body {
		if key == "id" || key == "locationId" || key == "ignoreFreeSlotValidation" {
			continue
		}
		event[key] = value
	}
	event["calendarId"] = calendarID
	event["startTime"] = start.UTC().Format(time.RFC3339)
	event["endTime"] = end.UTC().Format(time.RFC3339)
	event["dateUpdated"] = isoNow(s.now())
	if err := s.put(ctx, "events", event); err != nil {
		return nil, err
	}
	return reply{body: event}, nil
}

// ---- helpers --------------------------------------------------------------

// orReply turns a possibly-nil denial into the response the caller returns
// alongside an error.
func orReply(denied *reply) reply {
	if denied == nil {
		return reply{}
	}
	return *denied
}

func valueOr(value, fallback any) any {
	if value == nil {
		return fallback
	}
	return value
}
