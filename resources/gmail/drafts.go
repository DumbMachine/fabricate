package gmail

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strconv"
	"strings"

	"github.com/dumbmachine/fabricate/resources/gmail/generated"
)

// Drafts are messages labelled DRAFT plus a draft id in the drafts table.
// Behavior follows users.drafts in the Gmail API reference: update keeps the
// draft id and replaces its message (new message id, same thread); send moves
// the message into SENT and removes the draft; delete is permanent.

func notFound() generated.ErrorEnvelope {
	return errorEnvelope(404, "NOT_FOUND", "Requested entity was not found.")
}

// parseDraftRaw reads an optional base64url RFC 2822 message. An absent raw
// yields an empty message, which Gmail accepts as an empty draft.
func (s *server) parseDraftRaw(ctx context.Context, raw string) (mailMessage, string) {
	var from string
	_ = s.db.QueryRowContext(ctx, "SELECT value FROM metadata WHERE key='emailAddress'").Scan(&from)
	message := mailMessage{From: from, LabelIDs: []string{"DRAFT"}}
	if raw == "" {
		return message, ""
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(raw, "="))
	if err != nil {
		// Gmail also accepts standard base64 in raw.
		var stdErr error
		decoded, stdErr = base64.StdEncoding.DecodeString(raw)
		if stdErr != nil {
			return message, "Invalid value at 'message.raw' (TYPE_BYTES), Base64 decoding failed"
		}
	}
	parsed, err := mail.ReadMessage(strings.NewReader(string(decoded)))
	if err != nil {
		return message, "Invalid draft: raw is not a valid RFC 2822 message"
	}
	body, err := io.ReadAll(io.LimitReader(parsed.Body, 10<<20))
	if err != nil {
		return message, "Invalid draft: unreadable body"
	}
	if header := parsed.Header.Get("From"); header != "" {
		message.From = header
	}
	message.To, message.Subject, message.Body = parsed.Header.Get("To"), parsed.Header.Get("Subject"), string(body)
	return message, ""
}

func (s *server) loadDraft(ctx context.Context, id string) (mailMessage, error) {
	return scanMessage(s.db.QueryRowContext(ctx, "SELECT "+qualifiedMessageColumns+` FROM drafts d
		JOIN messages m ON m.id = d.message_id WHERE d.id=?`, id))
}

const qualifiedMessageColumns = "m.id, m.thread_id, m.from_addr, m.to_addr, m.subject, m.body, m.internal_date, m.label_ids"

func (s *server) GmailUsersDraftsCreate(ctx context.Context, request generated.GmailUsersDraftsCreateRequestObject) (generated.GmailUsersDraftsCreateResponseObject, error) {
	invalid := func(message string) (generated.GmailUsersDraftsCreateResponseObject, error) {
		return generated.GmailUsersDraftsCreatedefaultJSONResponse{Body: errorEnvelope(400, "INVALID_ARGUMENT", message), StatusCode: 400}, nil
	}
	if request.Body == nil || request.Body.Message == nil {
		return invalid("Invalid draft: message is required")
	}
	message, problem := s.parseDraftRaw(ctx, value(request.Body.Message.Raw))
	if problem != "" {
		return invalid(problem)
	}
	message.InternalDate = s.clock.Now().UnixMilli()
	if err := s.storeMessage(ctx, &message, value(request.Body.Message.ThreadId)); err != nil {
		return nil, err
	}
	draftID, err := s.ids.Next(ctx, "gmail.draft")
	if err != nil {
		return nil, fmt.Errorf("gmail: allocate draft ID: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO drafts(id, message_id) VALUES(?, ?)", draftID, message.ID); err != nil {
		return nil, err
	}
	return generated.GmailUsersDraftsCreate200JSONResponse{Id: draftID, Message: message.full()}, nil
}

func (s *server) GmailUsersDraftsGet(ctx context.Context, request generated.GmailUsersDraftsGetRequestObject) (generated.GmailUsersDraftsGetResponseObject, error) {
	message, err := s.loadDraft(ctx, request.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.GmailUsersDraftsGetdefaultJSONResponse{Body: notFound(), StatusCode: 404}, nil
	}
	if err != nil {
		return nil, err
	}
	return generated.GmailUsersDraftsGet200JSONResponse{Id: request.Id, Message: message.formatted(string(value(request.Params.Format)), nil)}, nil
}

func (s *server) GmailUsersDraftsUpdate(ctx context.Context, request generated.GmailUsersDraftsUpdateRequestObject) (generated.GmailUsersDraftsUpdateResponseObject, error) {
	current, err := s.loadDraft(ctx, request.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.GmailUsersDraftsUpdatedefaultJSONResponse{Body: notFound(), StatusCode: 404}, nil
	}
	if err != nil {
		return nil, err
	}
	invalid := func(message string) (generated.GmailUsersDraftsUpdateResponseObject, error) {
		return generated.GmailUsersDraftsUpdatedefaultJSONResponse{Body: errorEnvelope(400, "INVALID_ARGUMENT", message), StatusCode: 400}, nil
	}
	if request.Body == nil || request.Body.Message == nil {
		return invalid("Invalid draft: message is required")
	}
	message, problem := s.parseDraftRaw(ctx, value(request.Body.Message.Raw))
	if problem != "" {
		return invalid(problem)
	}
	message.InternalDate = s.clock.Now().UnixMilli()
	thread := value(request.Body.Message.ThreadId)
	if thread == "" {
		thread = current.ThreadID
	}
	// The draft keeps its id; its message is replaced.
	if err := s.storeMessage(ctx, &message, thread); err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE drafts SET message_id=? WHERE id=?", message.ID, request.Id); err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM messages WHERE id=?", current.ID); err != nil {
		return nil, err
	}
	return generated.GmailUsersDraftsUpdate200JSONResponse{Id: request.Id, Message: message.full()}, nil
}

func (s *server) GmailUsersDraftsDelete(ctx context.Context, request generated.GmailUsersDraftsDeleteRequestObject) (generated.GmailUsersDraftsDeleteResponseObject, error) {
	message, err := s.loadDraft(ctx, request.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.GmailUsersDraftsDeletedefaultJSONResponse{Body: notFound(), StatusCode: 404}, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM drafts WHERE id=?", request.Id); err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM messages WHERE id=?", message.ID); err != nil {
		return nil, err
	}
	return generated.GmailUsersDraftsDelete204Response{}, nil
}

func (s *server) GmailUsersDraftsList(ctx context.Context, request generated.GmailUsersDraftsListRequestObject) (generated.GmailUsersDraftsListResponseObject, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT d.id, "+qualifiedMessageColumns+` FROM drafts d
		JOIN messages m ON m.id = d.message_id ORDER BY m.internal_date DESC, d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	query := parseQuery(value(request.Params.Q))
	includeTrash := boolValue((*bool)(request.Params.IncludeSpamTrash)) || query.wantsTrash()
	type draftRow struct {
		id      string
		message mailMessage
	}
	var matches []draftRow
	for rows.Next() {
		var id string
		var message mailMessage
		var labels string
		if err := rows.Scan(&id, &message.ID, &message.ThreadID, &message.From, &message.To, &message.Subject, &message.Body, &message.InternalDate, &labels); err != nil {
			return nil, err
		}
		if err := decodeLabels(labels, &message); err != nil {
			return nil, err
		}
		if (!includeTrash && (message.hasLabel("TRASH") || message.hasLabel("SPAM"))) || !query.matches(message, s.clock.Now()) {
			continue
		}
		matches = append(matches, draftRow{id, message})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	offset, err := pageOffset((*string)(request.Params.PageToken), len(matches))
	if err != nil {
		return generated.GmailUsersDraftsListdefaultJSONResponse{Body: errorEnvelope(400, "INVALID_ARGUMENT", err.Error()), StatusCode: 400}, nil
	}
	limit := 100
	if request.Params.MaxResults != nil {
		limit = int(*request.Params.MaxResults)
	}
	end := min(offset+limit, len(matches))
	response := generated.ListDraftsResponse{ResultSizeEstimate: len(matches)}
	if end > offset {
		refs := make([]generated.DraftRef, 0, end-offset)
		for _, draft := range matches[offset:end] {
			refs = append(refs, generated.DraftRef{Id: draft.id, Message: generated.MessageRef{Id: draft.message.ID, ThreadId: draft.message.ThreadID}})
		}
		response.Drafts = &refs
	}
	if end < len(matches) {
		next := strconv.Itoa(end)
		response.NextPageToken = &next
	}
	return generated.GmailUsersDraftsList200JSONResponse(response), nil
}

func (s *server) GmailUsersDraftsSend(ctx context.Context, request generated.GmailUsersDraftsSendRequestObject) (generated.GmailUsersDraftsSendResponseObject, error) {
	fail := func(status int, code, message string) (generated.GmailUsersDraftsSendResponseObject, error) {
		return generated.GmailUsersDraftsSenddefaultJSONResponse{Body: errorEnvelope(status, code, message), StatusCode: status}, nil
	}
	if request.Body == nil || value(request.Body.Id) == "" {
		return fail(404, "NOT_FOUND", "Requested entity was not found.")
	}
	message, err := s.loadDraft(ctx, *request.Body.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(404, "NOT_FOUND", "Requested entity was not found.")
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(message.To) == "" {
		return fail(400, "INVALID_ARGUMENT", "Recipient address required")
	}
	message.LabelIDs = []string{"SENT"}
	message.InternalDate = s.clock.Now().UnixMilli()
	labels, _ := jsonLabels(message.LabelIDs)
	if _, err := s.db.ExecContext(ctx, "UPDATE messages SET label_ids=?, internal_date=? WHERE id=?", labels, message.InternalDate, message.ID); err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM drafts WHERE id=?", *request.Body.Id); err != nil {
		return nil, err
	}
	return generated.GmailUsersDraftsSend200JSONResponse(message.full()), nil
}
