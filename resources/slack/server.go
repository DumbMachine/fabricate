package slack

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/slack/generated"
	"github.com/getkin/kin-openapi/openapi3filter"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"
)

const maxMessageText = 40000

type server struct {
	db      *sql.DB
	clock   httpresource.Clock
	handler http.Handler
}

type callerKey struct{}

type statusError struct{ code string }

func (e statusError) Error() string { return e.code }

func fail(code string) error { return statusError{code: code} }

var _ generated.StrictServerInterface = (*server)(nil)

func newServer(ctx context.Context, dependencies httpresource.ServerDependencies) (*server, error) {
	if dependencies.DB == nil || dependencies.Clock == nil || dependencies.IDs == nil || dependencies.Secrets == nil {
		return nil, fmt.Errorf("slack: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("slack: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("slack: synthetic token is empty")
	}
	spec, err := generated.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("slack: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock}
	strict := generated.NewStrictHandler(impl, nil)
	generatedHandler := generated.Handler(strict)
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
			request := input.RequestValidationInput.Request
			presented := bearerToken(request)
			if presented == "" {
				presented = presentedToken(request)
			}
			if presented == "" {
				return input.NewError(errors.New("not_authed"))
			}
			if presented == token {
				return nil
			}
			if _, ok := impl.userForToken(request.Context(), presented); ok {
				return nil
			}
			return input.NewError(errors.New("invalid_auth"))
		}},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			if httpresource.HandleRouteMiss(err, w, r) {
				return
			}
			status := opts.StatusCode
			if status == 0 {
				status = http.StatusBadRequest
			}
			code := "invalid_arguments"
			if status == http.StatusUnauthorized {
				code = "invalid_auth"
				if strings.Contains(err.Error(), "not_authed") {
					code = "not_authed"
				}
			}
			writeSlackError(w, status, code)
		},
	})
	inner := validator(generatedHandler)
	// Identify the caller before validation: the service token acts as the
	// scenario's currentUserId; a user's own token acts as that user, so
	// a test can post as someone else.
	impl.handler = http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		presented := bearerToken(request)
		if presented == "" {
			presented = presentedToken(request)
		}
		if presented != "" && presented != token {
			if id, ok := impl.userForToken(request.Context(), presented); ok {
				request = request.WithContext(context.WithValue(request.Context(), callerKey{}, id))
			}
		}
		inner.ServeHTTP(w, request)
	})
	return impl, nil
}

func bearerToken(request *http.Request) string {
	header := request.Header.Get("Authorization")
	if header == "" {
		return ""
	}
	if rest, ok := strings.CutPrefix(header, "Bearer "); ok {
		return strings.TrimSpace(rest)
	}
	return header
}

// userForToken resolves a per-user sandbox token to its user id.
func (s *server) userForToken(ctx context.Context, token string) (string, bool) {
	if token == "" {
		return "", false
	}
	var id string
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE token=? AND token<>''`, token).Scan(&id); err != nil {
		return "", false
	}
	return id, true
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

func (s *server) AuthTest(ctx context.Context, _ generated.AuthTestRequestObject) (generated.AuthTestResponseObject, error) {
	team, err := s.loadTeam(ctx)
	if err != nil {
		return nil, err
	}
	user, err := s.currentUser(ctx)
	if err != nil {
		return nil, err
	}
	return generated.AuthTest200JSONResponse{
		Ok: true, Url: team.URL, Team: team.Name, User: user.Name, TeamId: team.ID, UserId: user.ID,
	}, nil
}

func (s *server) UsersList(ctx context.Context, request generated.UsersListRequestObject) (generated.UsersListResponseObject, error) {
	users, err := s.loadUsers(ctx)
	if err != nil {
		return nil, err
	}
	start, end, next, err := pageBounds(len(users), request.Params.Limit, request.Params.Cursor)
	if err != nil {
		return usersListError(err)
	}
	team, err := s.loadTeam(ctx)
	if err != nil {
		return nil, err
	}
	updated := int(s.clock.Now().UTC().Unix())
	members := []generated.User{}
	for _, user := range users[start:end] {
		members = append(members, user.api(team.ID, updated))
	}
	response := generated.UsersListResponse{Ok: true, Members: members, CacheTs: updated}
	if next != "" {
		response.ResponseMetadata = &generated.ResponseMetadata{NextCursor: next}
	}
	return generated.UsersList200JSONResponse(response), nil
}

func (s *server) UsersInfo(ctx context.Context, request generated.UsersInfoRequestObject) (generated.UsersInfoResponseObject, error) {
	user, err := s.loadUser(ctx, request.Params.User)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.UsersInfodefaultJSONResponse{Body: slackBody("user_not_found"), StatusCode: http.StatusOK}, nil
	}
	if err != nil {
		return nil, err
	}
	team, err := s.loadTeam(ctx)
	if err != nil {
		return nil, err
	}
	return generated.UsersInfo200JSONResponse{Ok: true, User: user.api(team.ID, int(s.clock.Now().UTC().Unix()))}, nil
}

func (s *server) UsersLookupByEmail(ctx context.Context, request generated.UsersLookupByEmailRequestObject) (generated.UsersLookupByEmailResponseObject, error) {
	user, err := s.userByEmail(ctx, request.Params.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.UsersLookupByEmaildefaultJSONResponse{Body: slackBody("users_not_found"), StatusCode: http.StatusOK}, nil
	}
	if err != nil {
		return nil, err
	}
	team, err := s.loadTeam(ctx)
	if err != nil {
		return nil, err
	}
	return generated.UsersLookupByEmail200JSONResponse{Ok: true, User: user.api(team.ID, int(s.clock.Now().UTC().Unix()))}, nil
}

func (s *server) UsersLookupByEmailPost(ctx context.Context, request generated.UsersLookupByEmailPostRequestObject) (generated.UsersLookupByEmailPostResponseObject, error) {
	email := ""
	switch {
	case request.JSONBody != nil:
		email = request.JSONBody.Email
	case request.FormdataBody != nil:
		email = request.FormdataBody.Email
	default:
		return generated.UsersLookupByEmailPostdefaultJSONResponse{Body: slackBody("invalid_arguments"), StatusCode: http.StatusBadRequest}, nil
	}
	user, err := s.userByEmail(ctx, email)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.UsersLookupByEmailPostdefaultJSONResponse{Body: slackBody("users_not_found"), StatusCode: http.StatusOK}, nil
	}
	if err != nil {
		return nil, err
	}
	team, err := s.loadTeam(ctx)
	if err != nil {
		return nil, err
	}
	return generated.UsersLookupByEmailPost200JSONResponse{Ok: true, User: user.api(team.ID, int(s.clock.Now().UTC().Unix()))}, nil
}

func (s *server) userByEmail(ctx context.Context, email string) (userRow, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT id, name, real_name, email, phone, title, is_owner, is_admin, is_bot, deleted
		FROM users WHERE lower(email)=lower(?)`, strings.TrimSpace(email)))
}

// ConversationsOpen opens or finds the direct message between the caller and
// one user. Group direct messages (several users) are not modelled.
func (s *server) ConversationsOpen(ctx context.Context, request generated.ConversationsOpenRequestObject) (generated.ConversationsOpenResponseObject, error) {
	body := request.JSONBody
	if body == nil && request.FormdataBody != nil {
		form := generated.OpenConversationRequest(*request.FormdataBody)
		body = &form
	}
	if body == nil {
		body = &generated.OpenConversationRequest{}
	}
	reply := func(code string) (generated.ConversationsOpenResponseObject, error) {
		return generated.ConversationsOpendefaultJSONResponse{Body: slackBody(code), StatusCode: http.StatusOK}, nil
	}
	caller, err := s.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	var channel channelRow
	created := false
	switch {
	case stringValue(body.Channel) != "":
		channel, err = s.loadReadableChannel(ctx, *body.Channel)
		if errors.Is(err, sql.ErrNoRows) || err == nil && channel.Kind != "im" {
			return reply("channel_not_found")
		}
		if err != nil {
			return nil, err
		}
	case strings.TrimSpace(stringValue(body.Users)) == "":
		return reply("users_list_not_supplied")
	default:
		ids := []string{}
		for _, id := range strings.Split(*body.Users, ",") {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return reply("users_list_not_supplied")
		}
		if len(ids) > 8 {
			return reply("too_many_users")
		}
		for _, id := range ids {
			user, err := s.loadUser(ctx, id)
			if errors.Is(err, sql.ErrNoRows) {
				return reply("user_not_found")
			}
			if err != nil {
				return nil, err
			}
			if user.Deleted {
				return reply("user_disabled")
			}
		}
		if len(ids) > 1 {
			// Group direct messages (mpim) are not modelled.
			return reply("method_not_supported_for_channel_type")
		}
		if boolValue(body.PreventCreation) {
			if _, err := s.loadChannel(ctx, imChannelID(caller, ids[0])); errors.Is(err, sql.ErrNoRows) {
				return reply("channel_not_found")
			} else if err != nil {
				return nil, err
			}
		}
		channel, created, err = s.openIM(ctx, caller, ids[0])
		if err != nil {
			return nil, err
		}
	}
	response := generated.OpenConversationResponse{Ok: true, Channel: generated.Conversation{Id: channel.ID}}
	if boolValue(body.ReturnIm) {
		if response.Channel, err = s.conversation(ctx, channel, caller); err != nil {
			return nil, err
		}
	}
	if !created {
		response.NoOp, response.AlreadyOpen = ptr(true), ptr(true)
	}
	return generated.ConversationsOpen200JSONResponse(response), nil
}

func (s *server) ConversationsList(ctx context.Context, request generated.ConversationsListRequestObject) (generated.ConversationsListResponseObject, error) {
	rows, err := s.loadChannels(ctx)
	if err != nil {
		return nil, err
	}
	current, err := s.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	filtered := []channelRow{}
	for _, channel := range rows {
		if request.Params.ExcludeArchived != nil && *request.Params.ExcludeArchived && channel.IsArchived {
			continue
		}
		if !allowsChannel(request.Params.Types, channel) {
			continue
		}
		if channel.Kind == "im" {
			// A direct message is listed only for its participants.
			member, err := s.isMember(ctx, channel.ID, current)
			if err != nil {
				return nil, err
			}
			if !member {
				continue
			}
		}
		filtered = append(filtered, channel)
	}
	start, end, next, err := pageBounds(len(filtered), request.Params.Limit, request.Params.Cursor)
	if err != nil {
		return conversationsListError(err)
	}
	channels := []generated.Conversation{}
	for _, channel := range filtered[start:end] {
		item, err := s.conversation(ctx, channel, current)
		if err != nil {
			return nil, err
		}
		channels = append(channels, item)
	}
	response := generated.ConversationsListResponse{Ok: true, Channels: channels}
	if next != "" {
		response.ResponseMetadata = &generated.ResponseMetadata{NextCursor: next}
	}
	return generated.ConversationsList200JSONResponse(response), nil
}

func (s *server) ConversationsInfo(ctx context.Context, request generated.ConversationsInfoRequestObject) (generated.ConversationsInfoResponseObject, error) {
	channel, err := s.loadReadableChannel(ctx, request.Params.Channel)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.ConversationsInfodefaultJSONResponse{Body: slackBody("channel_not_found"), StatusCode: http.StatusOK}, nil
	}
	if err != nil {
		return nil, err
	}
	current, err := s.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	item, err := s.conversation(ctx, channel, current)
	if err != nil {
		return nil, err
	}
	return generated.ConversationsInfo200JSONResponse{Ok: true, Channel: item}, nil
}

func (s *server) ConversationsMembers(ctx context.Context, request generated.ConversationsMembersRequestObject) (generated.ConversationsMembersResponseObject, error) {
	if _, err := s.loadReadableChannel(ctx, request.Params.Channel); errors.Is(err, sql.ErrNoRows) {
		return generated.ConversationsMembersdefaultJSONResponse{Body: slackBody("channel_not_found"), StatusCode: http.StatusOK}, nil
	} else if err != nil {
		return nil, err
	}
	members, err := s.channelMembers(ctx, request.Params.Channel)
	if err != nil {
		return nil, err
	}
	start, end, next, err := pageBounds(len(members), request.Params.Limit, request.Params.Cursor)
	if err != nil {
		return generated.ConversationsMembersdefaultJSONResponse{Body: slackBody("invalid_cursor"), StatusCode: http.StatusOK}, nil
	}
	page := []string{}
	page = append(page, members[start:end]...)
	return generated.ConversationsMembers200JSONResponse{
		Ok: true, Members: page, ResponseMetadata: generated.ResponseMetadata{NextCursor: next},
	}, nil
}

func (s *server) ConversationsHistory(ctx context.Context, request generated.ConversationsHistoryRequestObject) (generated.ConversationsHistoryResponseObject, error) {
	if err := checkBounds(request.Params.Oldest, request.Params.Latest); err != nil {
		return historyError(err)
	}
	if _, err := s.loadReadableChannel(ctx, request.Params.Channel); errors.Is(err, sql.ErrNoRows) {
		return generated.ConversationsHistorydefaultJSONResponse{Body: slackBody("channel_not_found"), StatusCode: http.StatusOK}, nil
	} else if err != nil {
		return nil, err
	}
	rows, err := s.queryMessages(ctx, `SELECT user_id, text, ts, thread_ts FROM messages
		WHERE channel_id=? AND thread_ts='' ORDER BY ts DESC`, request.Params.Channel)
	if err != nil {
		return nil, err
	}
	filtered, err := filterMessages(rows, request.Params.Oldest, request.Params.Latest, boolValue(request.Params.Inclusive))
	if err != nil {
		return historyError(err)
	}
	start, end, next, err := pageBounds(len(filtered), request.Params.Limit, request.Params.Cursor)
	if err != nil {
		return historyError(err)
	}
	messages := []generated.Message{}
	for _, row := range filtered[start:end] {
		count, err := s.replyCount(ctx, request.Params.Channel, row.Ts)
		if err != nil {
			return nil, err
		}
		messages = append(messages, apiMessage(row, count))
	}
	response := generated.HistoryResponse{Ok: true, Messages: messages, HasMore: next != "", PinCount: 0}
	if next != "" {
		response.ResponseMetadata = &generated.ResponseMetadata{NextCursor: next}
	}
	return generated.ConversationsHistory200JSONResponse(response), nil
}

func (s *server) ConversationsReplies(ctx context.Context, request generated.ConversationsRepliesRequestObject) (generated.ConversationsRepliesResponseObject, error) {
	if err := checkBounds(request.Params.Oldest, request.Params.Latest); err != nil {
		return repliesError(err)
	}
	if _, err := s.loadReadableChannel(ctx, request.Params.Channel); errors.Is(err, sql.ErrNoRows) {
		return generated.ConversationsRepliesdefaultJSONResponse{Body: slackBody("channel_not_found"), StatusCode: http.StatusOK}, nil
	} else if err != nil {
		return nil, err
	}
	target, err := s.loadMessage(ctx, request.Params.Channel, request.Params.Ts)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.ConversationsRepliesdefaultJSONResponse{Body: slackBody("thread_not_found"), StatusCode: http.StatusOK}, nil
	}
	if err != nil {
		return nil, err
	}
	rootTS := target.Ts
	if target.ThreadTs != "" {
		rootTS = target.ThreadTs
	}
	parent, err := s.loadMessage(ctx, request.Params.Channel, rootTS)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.ConversationsRepliesdefaultJSONResponse{Body: slackBody("thread_not_found"), StatusCode: http.StatusOK}, nil
	}
	if err != nil {
		return nil, err
	}
	replies, err := s.queryMessages(ctx, `SELECT user_id, text, ts, thread_ts FROM messages
		WHERE channel_id=? AND thread_ts=? ORDER BY ts ASC`, request.Params.Channel, rootTS)
	if err != nil {
		return nil, err
	}
	combined := append([]messageRow{parent}, replies...)
	filtered, err := filterMessages(combined, request.Params.Oldest, request.Params.Latest, boolValue(request.Params.Inclusive))
	if err != nil {
		return repliesError(err)
	}
	start, end, next, err := pageBounds(len(filtered), request.Params.Limit, request.Params.Cursor)
	if err != nil {
		return repliesError(err)
	}
	count := len(replies)
	messages := []generated.Message{}
	for _, row := range filtered[start:end] {
		repliesOnRow := 0
		if row.Ts == rootTS {
			repliesOnRow = count
		}
		messages = append(messages, apiMessage(row, repliesOnRow))
	}
	response := generated.RepliesResponse{Ok: true, Messages: messages}
	if next != "" {
		hasMore := true
		response.HasMore = &hasMore
		response.ResponseMetadata = &generated.ResponseMetadata{NextCursor: next}
	}
	return generated.ConversationsReplies200JSONResponse(response), nil
}

func (s *server) ChatPostMessage(ctx context.Context, request generated.ChatPostMessageRequestObject) (generated.ChatPostMessageResponseObject, error) {
	body := request.JSONBody
	if body == nil {
		body = request.FormdataBody
	}
	if body == nil {
		return generated.ChatPostMessagedefaultJSONResponse{Body: slackBody("invalid_arguments"), StatusCode: http.StatusBadRequest}, nil
	}
	channel, err := s.writableChannel(ctx, body.Channel)
	if err != nil {
		return postError(err)
	}
	text := stringValue(body.Text)
	if strings.TrimSpace(text) == "" {
		return generated.ChatPostMessagedefaultJSONResponse{Body: slackBody("no_text"), StatusCode: http.StatusOK}, nil
	}
	if len(text) > maxMessageText {
		return generated.ChatPostMessagedefaultJSONResponse{Body: slackBody("msg_too_long"), StatusCode: http.StatusOK}, nil
	}
	thread, err := s.resolveThread(ctx, channel.ID, stringValue(body.ThreadTs))
	if err != nil {
		return postError(err)
	}
	user, err := s.currentUser(ctx)
	if err != nil {
		return nil, err
	}
	ts, err := s.nextTS(ctx, channel.ID)
	if err != nil {
		return nil, err
	}
	row := messageRow{UserID: user.ID, Text: text, Ts: ts, ThreadTs: thread}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO messages(channel_id, user_id, text, ts, thread_ts) VALUES(?, ?, ?, ?, ?)`,
		channel.ID, row.UserID, row.Text, row.Ts, row.ThreadTs); err != nil {
		return nil, err
	}
	return generated.ChatPostMessage200JSONResponse{Ok: true, Channel: channel.ID, Ts: ts, Message: apiMessage(row, 0)}, nil
}

func (s *server) ChatUpdate(ctx context.Context, request generated.ChatUpdateRequestObject) (generated.ChatUpdateResponseObject, error) {
	body := request.JSONBody
	if body == nil {
		body = request.FormdataBody
	}
	if body == nil {
		return generated.ChatUpdatedefaultJSONResponse{Body: slackBody("invalid_arguments"), StatusCode: http.StatusBadRequest}, nil
	}
	text := stringValue(body.Text)
	if strings.TrimSpace(text) == "" {
		return generated.ChatUpdatedefaultJSONResponse{Body: slackBody("no_text"), StatusCode: http.StatusOK}, nil
	}
	if len(text) > maxMessageText {
		return generated.ChatUpdatedefaultJSONResponse{Body: slackBody("msg_too_long"), StatusCode: http.StatusOK}, nil
	}
	if _, err := s.writableChannel(ctx, body.Channel); err != nil {
		return updateError(err)
	}
	message, err := s.authoredMessage(ctx, body.Channel, body.Ts, "cant_update_message")
	if err != nil {
		return updateError(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE messages SET text=? WHERE channel_id=? AND ts=?`, text, body.Channel, message.Ts); err != nil {
		return nil, err
	}
	return generated.ChatUpdate200JSONResponse{
		Ok: true, Channel: body.Channel, Ts: message.Ts, Text: text, Message: generated.UpdateMessageBody{Text: text},
	}, nil
}

func (s *server) ChatDelete(ctx context.Context, request generated.ChatDeleteRequestObject) (generated.ChatDeleteResponseObject, error) {
	body := request.JSONBody
	if body == nil {
		body = request.FormdataBody
	}
	if body == nil {
		return generated.ChatDeletedefaultJSONResponse{Body: slackBody("invalid_arguments"), StatusCode: http.StatusBadRequest}, nil
	}
	if _, err := s.loadReadableChannel(ctx, body.Channel); errors.Is(err, sql.ErrNoRows) {
		return generated.ChatDeletedefaultJSONResponse{Body: slackBody("channel_not_found"), StatusCode: http.StatusOK}, nil
	} else if err != nil {
		return nil, err
	}
	message, err := s.authoredMessage(ctx, body.Channel, body.Ts, "cant_delete_message")
	if err != nil {
		return deleteError(err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM messages WHERE channel_id=? AND ts=?`, body.Channel, message.Ts); err != nil {
		return nil, err
	}
	return generated.ChatDelete200JSONResponse{Ok: true, Channel: body.Channel, Ts: message.Ts}, nil
}

// loadReadableChannel is loadChannel, except a direct message is invisible
// (sql.ErrNoRows) to anyone who is not in it.
func (s *server) loadReadableChannel(ctx context.Context, id string) (channelRow, error) {
	channel, err := s.loadChannel(ctx, id)
	if err != nil || channel.Kind != "im" {
		return channel, err
	}
	caller, err := s.currentUserID(ctx)
	if err != nil {
		return channelRow{}, err
	}
	member, err := s.isMember(ctx, channel.ID, caller)
	if err != nil {
		return channelRow{}, err
	}
	if !member {
		return channelRow{}, sql.ErrNoRows
	}
	return channel, nil
}

func (s *server) writableChannel(ctx context.Context, id string) (channelRow, error) {
	channel, err := s.loadChannel(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		// Posting to a user id posts into the direct message between the
		// caller and that user, opening it if needed, as Slack does.
		if user, userErr := s.loadUser(ctx, id); userErr == nil && !user.Deleted {
			caller, err := s.currentUserID(ctx)
			if err != nil {
				return channelRow{}, err
			}
			channel, _, err = s.openIM(ctx, caller, user.ID)
			if err != nil {
				return channelRow{}, err
			}
			return channel, nil
		}
		return channelRow{}, fail("channel_not_found")
	}
	if err != nil {
		return channelRow{}, err
	}
	if channel.IsArchived {
		return channelRow{}, fail("is_archived")
	}
	userID, err := s.currentUserID(ctx)
	if err != nil {
		return channelRow{}, err
	}
	member, err := s.isMember(ctx, channel.ID, userID)
	if err != nil {
		return channelRow{}, err
	}
	if !member {
		if channel.Kind == "im" {
			return channelRow{}, fail("channel_not_found")
		}
		return channelRow{}, fail("not_in_channel")
	}
	return channel, nil
}

func (s *server) authoredMessage(ctx context.Context, channel, ts, forbidden string) (messageRow, error) {
	message, err := s.loadMessage(ctx, channel, ts)
	if errors.Is(err, sql.ErrNoRows) {
		return messageRow{}, fail("message_not_found")
	}
	if err != nil {
		return messageRow{}, err
	}
	userID, err := s.currentUserID(ctx)
	if err != nil {
		return messageRow{}, err
	}
	if message.UserID != userID {
		return messageRow{}, fail(forbidden)
	}
	return message, nil
}

func (s *server) resolveThread(ctx context.Context, channel, thread string) (string, error) {
	thread = strings.TrimSpace(thread)
	if thread == "" {
		return "", nil
	}
	target, err := s.loadMessage(ctx, channel, thread)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fail("thread_not_found")
	}
	if err != nil {
		return "", err
	}
	if target.ThreadTs == "" {
		return target.Ts, nil
	}
	if _, err := s.loadMessage(ctx, channel, target.ThreadTs); errors.Is(err, sql.ErrNoRows) {
		return "", fail("thread_not_found")
	} else if err != nil {
		return "", err
	}
	return target.ThreadTs, nil
}

func (s *server) nextTS(ctx context.Context, channel string) (string, error) {
	now := s.clock.Now().UTC()
	sec := now.Unix()
	micro := int64(now.Nanosecond() / 1000)
	for range 1000000 {
		ts := fmt.Sprintf("%d.%06d", sec, micro)
		var count int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE channel_id=? AND ts=?`, channel, ts).Scan(&count); err != nil {
			return "", err
		}
		if count == 0 {
			return ts, nil
		}
		micro++
		if micro > 999999 {
			sec++
			micro = 0
		}
	}
	return "", fmt.Errorf("slack: timestamp space exhausted")
}

type teamRow struct {
	ID, Name, Domain, URL string
}

type userRow struct {
	ID, Name, RealName, Email, Phone, Title string
	IsOwner, IsAdmin, IsBot, Deleted        bool
}

type channelRow struct {
	ID, Name, Creator, Topic, Purpose, Kind string
	IsPrivate, IsArchived                   bool
	Created                                 int
}

type messageRow struct {
	UserID, Text, Ts, ThreadTs string
}

func (s *server) loadTeam(ctx context.Context) (teamRow, error) {
	var team teamRow
	err := s.db.QueryRowContext(ctx, `SELECT id, name, domain, url FROM team`).Scan(&team.ID, &team.Name, &team.Domain, &team.URL)
	return team, err
}

func (s *server) currentUserID(ctx context.Context) (string, error) {
	if id, ok := ctx.Value(callerKey{}).(string); ok && id != "" {
		return id, nil
	}
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key='currentUserId'`).Scan(&id)
	return id, err
}

func (s *server) currentUser(ctx context.Context) (userRow, error) {
	id, err := s.currentUserID(ctx)
	if err != nil {
		return userRow{}, err
	}
	return s.loadUser(ctx, id)
}

func (s *server) loadUsers(ctx context.Context) ([]userRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, real_name, email, phone, title, is_owner, is_admin, is_bot, deleted
		FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []userRow{}
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *server) loadUser(ctx context.Context, id string) (userRow, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT id, name, real_name, email, phone, title, is_owner, is_admin, is_bot, deleted
		FROM users WHERE id=?`, id))
}

func scanUser(row interface{ Scan(...any) error }) (userRow, error) {
	var user userRow
	var owner, admin, bot, deleted int
	err := row.Scan(&user.ID, &user.Name, &user.RealName, &user.Email, &user.Phone, &user.Title, &owner, &admin, &bot, &deleted)
	if err != nil {
		return userRow{}, err
	}
	user.IsOwner, user.IsAdmin, user.IsBot, user.Deleted = owner != 0, admin != 0, bot != 0, deleted != 0
	return user, nil
}

func (u userRow) api(teamID string, updated int) generated.User {
	first, last, _ := strings.Cut(strings.TrimSpace(u.RealName), " ")
	team := teamID
	return generated.User{
		Id: u.ID, Name: u.Name, RealName: u.RealName, Deleted: u.Deleted,
		IsAdmin: u.IsAdmin, IsOwner: u.IsOwner, IsPrimaryOwner: u.IsOwner, IsBot: u.IsBot,
		IsAppUser: false, Updated: updated, TeamId: teamID,
		Profile: generated.UserProfile{
			RealName: u.RealName, DisplayName: u.RealName,
			RealNameNormalized: strings.ToLower(u.RealName), DisplayNameNormalized: strings.ToLower(u.RealName),
			Email: u.Email, Phone: u.Phone, Title: u.Title, FirstName: first, LastName: last, Team: &team,
		},
	}
}

func (s *server) loadChannels(ctx context.Context) ([]channelRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, creator, is_private, is_archived, topic, purpose, created, kind
		FROM channels ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	channels := []channelRow{}
	for rows.Next() {
		channel, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		channels = append(channels, channel)
	}
	return channels, rows.Err()
}

func (s *server) loadChannel(ctx context.Context, id string) (channelRow, error) {
	return scanChannel(s.db.QueryRowContext(ctx, `SELECT id, name, creator, is_private, is_archived, topic, purpose, created, kind
		FROM channels WHERE id=?`, id))
}

func scanChannel(row interface{ Scan(...any) error }) (channelRow, error) {
	var channel channelRow
	var private, archived int
	err := row.Scan(&channel.ID, &channel.Name, &channel.Creator, &private, &archived, &channel.Topic, &channel.Purpose, &channel.Created, &channel.Kind)
	if err != nil {
		return channelRow{}, err
	}
	channel.IsPrivate, channel.IsArchived = private != 0, archived != 0
	return channel, nil
}

func (s *server) channelMembers(ctx context.Context, channelID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT user_id FROM channel_members WHERE channel_id=? ORDER BY user_id`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := []string{}
	for rows.Next() {
		var member string
		if err := rows.Scan(&member); err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	return members, rows.Err()
}

func (s *server) isMember(ctx context.Context, channelID, userID string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_members WHERE channel_id=? AND user_id=?`, channelID, userID).Scan(&count)
	return count > 0, err
}

func (s *server) conversation(ctx context.Context, channel channelRow, currentUser string) (generated.Conversation, error) {
	members, err := s.channelMembers(ctx, channel.ID)
	if err != nil {
		return generated.Conversation{}, err
	}
	if channel.Kind == "im" {
		return s.imConversation(ctx, channel, members, currentUser)
	}
	member := false
	for _, id := range members {
		if id == currentUser {
			member = true
			break
		}
	}
	topic := generated.TopicPurpose{Value: channel.Topic, Creator: channel.Creator, LastSet: channel.Created}
	purpose := generated.TopicPurpose{Value: channel.Purpose, Creator: channel.Creator, LastSet: channel.Created}
	name, normalized := channel.Name, strings.ToLower(channel.Name)
	return generated.Conversation{
		Id: channel.ID, Name: &name, NameNormalized: &normalized,
		Created: &channel.Created, Creator: &channel.Creator, IsChannel: ptr(true), IsPrivate: ptr(channel.IsPrivate),
		IsArchived: ptr(channel.IsArchived), IsMpim: ptr(false), IsIm: ptr(false), IsMember: ptr(member), IsGeneral: ptr(false),
		IsShared: ptr(false), IsOrgShared: ptr(false), NumMembers: ptr(len(members)), Topic: &topic, Purpose: &purpose,
	}, nil
}

func ptr[T any](value T) *T { return &value }

// imConversation renders a direct message the way Slack does: no name, the
// other participant in `user`.
func (s *server) imConversation(ctx context.Context, channel channelRow, members []string, currentUser string) (generated.Conversation, error) {
	other := currentUser
	for _, id := range members {
		if id != currentUser {
			other = id
		}
	}
	deleted := false
	if user, err := s.loadUser(ctx, other); err == nil {
		deleted = user.Deleted
	}
	team, err := s.loadTeam(ctx)
	if err != nil {
		return generated.Conversation{}, err
	}
	return generated.Conversation{
		Id: channel.ID, Created: &channel.Created, IsIm: ptr(true), IsOrgShared: ptr(false), IsArchived: ptr(false),
		IsOpen: ptr(true), User: &other, IsUserDeleted: &deleted, Priority: ptr(float32(0)), ContextTeamId: &team.ID,
	}, nil
}

// imChannelID is the stable D... id of the direct message between two users,
// so the same pair always maps to the same conversation.
func imChannelID(a, b string) string {
	if b < a {
		a, b = b, a
	}
	sum := sha256.Sum256([]byte("fabricate-slack-im|" + a + "|" + b))
	return "D" + strings.ToUpper(hex.EncodeToString(sum[:]))[:10]
}

// openIM returns the direct message between two users, creating it when
// missing. created reports whether it did.
func (s *server) openIM(ctx context.Context, a, b string) (channelRow, bool, error) {
	id := imChannelID(a, b)
	existing, err := s.loadChannel(ctx, id)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return channelRow{}, false, err
	}
	created := int(s.clock.Now().UTC().Unix())
	if _, err := s.db.ExecContext(ctx, `INSERT INTO channels
		(id, name, creator, is_private, is_archived, topic, purpose, created, kind)
		VALUES(?, ?, ?, 1, 0, '', '', ?, 'im')`, id, id, a, created); err != nil {
		return channelRow{}, false, err
	}
	for _, member := range uniqueStrings(a, b) {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO channel_members(channel_id, user_id) VALUES(?, ?)`, id, member); err != nil {
			return channelRow{}, false, err
		}
	}
	channel, err := s.loadChannel(ctx, id)
	return channel, true, err
}

func uniqueStrings(values ...string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

func (s *server) loadMessage(ctx context.Context, channel, ts string) (messageRow, error) {
	var row messageRow
	err := s.db.QueryRowContext(ctx, `SELECT user_id, text, ts, thread_ts FROM messages WHERE channel_id=? AND ts=?`, channel, ts).
		Scan(&row.UserID, &row.Text, &row.Ts, &row.ThreadTs)
	return row, err
}

func (s *server) queryMessages(ctx context.Context, query string, args ...any) ([]messageRow, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := []messageRow{}
	for rows.Next() {
		var row messageRow
		if err := rows.Scan(&row.UserID, &row.Text, &row.Ts, &row.ThreadTs); err != nil {
			return nil, err
		}
		messages = append(messages, row)
	}
	return messages, rows.Err()
}

func (s *server) replyCount(ctx context.Context, channel, ts string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE channel_id=? AND thread_ts=?`, channel, ts).Scan(&count)
	return count, err
}

func apiMessage(row messageRow, replyCount int) generated.Message {
	message := generated.Message{Type: "message", User: row.UserID, Text: row.Text, Ts: row.Ts}
	if replyCount > 0 {
		message.ReplyCount = &replyCount
		thread := row.Ts
		message.ThreadTs = &thread
	} else if row.ThreadTs != "" {
		thread := row.ThreadTs
		message.ThreadTs = &thread
	}
	return message
}

// allowsChannel applies conversations.list's types filter. The default is
// public_channel only, as in Slack.
func allowsChannel(types *string, channel channelRow) bool {
	raw := "public_channel"
	if types != nil && strings.TrimSpace(*types) != "" {
		raw = *types
	}
	for _, part := range strings.Split(raw, ",") {
		switch strings.TrimSpace(part) {
		case "public_channel":
			if channel.Kind == "channel" && !channel.IsPrivate {
				return true
			}
		case "private_channel":
			if channel.Kind == "channel" && channel.IsPrivate {
				return true
			}
		case "im":
			if channel.Kind == "im" {
				return true
			}
		}
	}
	return false
}

type slackTS struct{ sec, micro int64 }

func parseTS(raw string) (slackTS, bool) {
	raw = strings.TrimSpace(raw)
	secPart, frac, hasFrac := strings.Cut(raw, ".")
	if raw == "" || strings.Contains(frac, ".") {
		return slackTS{}, false
	}
	sec, err := strconv.ParseInt(secPart, 10, 64)
	if err != nil || sec < 0 {
		return slackTS{}, false
	}
	var micro int64
	if hasFrac {
		if frac == "" || len(frac) > 6 {
			return slackTS{}, false
		}
		for _, r := range frac {
			if r < '0' || r > '9' {
				return slackTS{}, false
			}
		}
		padded := frac + "000000"
		micro, err = strconv.ParseInt(padded[:6], 10, 64)
		if err != nil {
			return slackTS{}, false
		}
	}
	return slackTS{sec: sec, micro: micro}, true
}

func (t slackTS) cmp(other slackTS) int {
	if t.sec != other.sec {
		if t.sec < other.sec {
			return -1
		}
		return 1
	}
	if t.micro != other.micro {
		if t.micro < other.micro {
			return -1
		}
		return 1
	}
	return 0
}

func checkBounds(oldest, latest *string) error {
	if _, present, ok := optionalTS(oldest); present && !ok {
		return fail("invalid_ts_oldest")
	}
	if _, present, ok := optionalTS(latest); present && !ok {
		return fail("invalid_ts_latest")
	}
	return nil
}

func optionalTS(raw *string) (slackTS, bool, bool) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return slackTS{}, false, true
	}
	parsed, ok := parseTS(*raw)
	return parsed, true, ok
}

func filterMessages(rows []messageRow, oldest, latest *string, inclusive bool) ([]messageRow, error) {
	lower, hasLower, lowerOK := optionalTS(oldest)
	if hasLower && !lowerOK {
		return nil, fail("invalid_ts_oldest")
	}
	upper, hasUpper, upperOK := optionalTS(latest)
	if hasUpper && !upperOK {
		return nil, fail("invalid_ts_latest")
	}
	filtered := []messageRow{}
	for _, row := range rows {
		parsed, ok := parseTS(row.Ts)
		if !ok {
			return nil, fmt.Errorf("slack: stored timestamp %q is invalid", row.Ts)
		}
		if hasLower {
			cmp := parsed.cmp(lower)
			if inclusive && cmp < 0 || !inclusive && cmp <= 0 {
				continue
			}
		}
		if hasUpper {
			cmp := parsed.cmp(upper)
			if inclusive && cmp > 0 || !inclusive && cmp >= 0 {
				continue
			}
		}
		filtered = append(filtered, row)
	}
	return filtered, nil
}

func pageBounds(n int, limit *int, cursor *string) (int, int, string, error) {
	start := 0
	if cursor != nil && *cursor != "" {
		value, err := strconv.Atoi(*cursor)
		if err != nil || value < 0 || value > n {
			return 0, 0, "", fail("invalid_cursor")
		}
		start = value
	}
	end := n
	if limit != nil && *limit > 0 && start+*limit < end {
		end = start + *limit
	}
	next := ""
	if end < n {
		next = strconv.Itoa(end)
	}
	return start, end, next, nil
}

func slackBody(code string) generated.ErrorResponse {
	return generated.ErrorResponse{Ok: false, Error: code}
}

func writeSlackError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(slackBody(code))
}

func apiStatus(err error) (statusError, bool) {
	var status statusError
	if errors.As(err, &status) {
		return status, true
	}
	return statusError{}, false
}

func usersListError(err error) (generated.UsersListResponseObject, error) {
	if status, ok := apiStatus(err); ok {
		return generated.UsersListdefaultJSONResponse{Body: slackBody(status.code), StatusCode: http.StatusOK}, nil
	}
	return nil, err
}

func conversationsListError(err error) (generated.ConversationsListResponseObject, error) {
	if status, ok := apiStatus(err); ok {
		return generated.ConversationsListdefaultJSONResponse{Body: slackBody(status.code), StatusCode: http.StatusOK}, nil
	}
	return nil, err
}

func historyError(err error) (generated.ConversationsHistoryResponseObject, error) {
	if status, ok := apiStatus(err); ok {
		return generated.ConversationsHistorydefaultJSONResponse{Body: slackBody(status.code), StatusCode: http.StatusOK}, nil
	}
	return nil, err
}

func repliesError(err error) (generated.ConversationsRepliesResponseObject, error) {
	if status, ok := apiStatus(err); ok {
		return generated.ConversationsRepliesdefaultJSONResponse{Body: slackBody(status.code), StatusCode: http.StatusOK}, nil
	}
	return nil, err
}

func postError(err error) (generated.ChatPostMessageResponseObject, error) {
	if status, ok := apiStatus(err); ok {
		return generated.ChatPostMessagedefaultJSONResponse{Body: slackBody(status.code), StatusCode: http.StatusOK}, nil
	}
	return nil, err
}

func updateError(err error) (generated.ChatUpdateResponseObject, error) {
	if status, ok := apiStatus(err); ok {
		return generated.ChatUpdatedefaultJSONResponse{Body: slackBody(status.code), StatusCode: http.StatusOK}, nil
	}
	return nil, err
}

func deleteError(err error) (generated.ChatDeleteResponseObject, error) {
	if status, ok := apiStatus(err); ok {
		return generated.ChatDeletedefaultJSONResponse{Body: slackBody(status.code), StatusCode: http.StatusOK}, nil
	}
	return nil, err
}

func presentedToken(request *http.Request) string {
	if request == nil {
		return ""
	}
	if value := strings.TrimSpace(request.URL.Query().Get("token")); value != "" {
		return value
	}
	if value := strings.TrimSpace(request.Header.Get("token")); value != "" {
		return value
	}
	return bodyToken(request)
}

func bodyToken(request *http.Request) string {
	if request.Body == nil || request.Body == http.NoBody || request.GetBody == nil {
		return ""
	}
	reader, err := request.GetBody()
	if err != nil {
		return ""
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, 1<<20))
	if err != nil || len(data) == 0 {
		return ""
	}
	mediaType := request.Header.Get("Content-Type")
	switch {
	case strings.Contains(mediaType, "application/json"), mediaType == "" && data[0] == '{':
		var payload map[string]json.RawMessage
		if json.Unmarshal(data, &payload) != nil {
			return ""
		}
		raw, ok := payload["token"]
		if !ok {
			return ""
		}
		var token string
		if json.Unmarshal(raw, &token) != nil {
			return ""
		}
		return token
	case strings.Contains(mediaType, "application/x-www-form-urlencoded"):
		values, err := url.ParseQuery(string(data))
		if err != nil {
			return ""
		}
		return values.Get("token")
	default:
		return ""
	}
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func boolValue(value *bool) bool { return value != nil && *value }
