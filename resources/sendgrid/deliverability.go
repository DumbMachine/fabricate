package sendgrid

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/dumbmachine/fabricate/resources/sendgrid/generated"
)

func (r jsonResponse) VisitListSuppressionBouncesResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitGetSuppressionBouncesResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitDeleteSuppressionBounceResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitListSuppressionBlockResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitGetSuppressionBlockResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitListSpamReportResponse(w http.ResponseWriter) error { return r.write(w) }
func (r jsonResponse) VisitGetSpamReportResponse(w http.ResponseWriter) error  { return r.write(w) }
func (r jsonResponse) VisitGetGlobalSuppressionResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r jsonResponse) VisitListTemplateResponse(w http.ResponseWriter) error       { return r.write(w) }
func (r jsonResponse) VisitGetTemplateResponse(w http.ResponseWriter) error        { return r.write(w) }
func (r jsonResponse) VisitUpdateContactResponse(w http.ResponseWriter) error      { return r.write(w) }
func (r jsonResponse) VisitListContactByEmailResponse(w http.ResponseWriter) error { return r.write(w) }
func (r jsonResponse) VisitGetContactResponse(w http.ResponseWriter) error         { return r.write(w) }
func (r jsonResponse) VisitListMarketingListResponse(w http.ResponseWriter) error  { return r.write(w) }
func (r jsonResponse) VisitGetMarketingListResponse(w http.ResponseWriter) error   { return r.write(w) }

func sendgridErrors(status int, field, message string) jsonResponse {
	entry := map[string]any{"message": message}
	if field != "" {
		entry["field"] = field
	}
	return jsonResponse{status: status, body: map[string]any{"errors": []map[string]any{entry}}}
}

func (s *server) records(ctx context.Context, kind string) ([]map[string]any, error) {
	return listJSON(ctx, s.db, `SELECT body FROM records WHERE kind=? ORDER BY rowid`, kind)
}

func (s *server) record(ctx context.Context, kind, id string) (map[string]any, error) {
	return scanJSON(s.db.QueryRowContext(ctx, `SELECT body FROM records WHERE kind=? AND id=?`, kind, id))
}

func (s *server) putRecord(ctx context.Context, kind, id string, item map[string]any) error {
	raw, err := jsonString(item)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO records(kind, id, body) VALUES(?, ?, ?)
		ON CONFLICT(kind, id) DO UPDATE SET body=excluded.body`, kind, id, raw)
	return err
}

// ---- suppressions ---------------------------------------------------------

// listSuppressions filters one suppression list the way SendGrid does:
// `email` matches part of the address, start_time/end_time bound `created`
// (unix seconds), newest first, then offset and limit.
func (s *server) listSuppressions(ctx context.Context, kind string, email *string, start, end, limit, offset *int) ([]map[string]any, error) {
	items, err := s.records(ctx, kind)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, item := range items {
		address, _ := item["email"].(string)
		if email != nil && *email != "" && !strings.Contains(strings.ToLower(address), strings.ToLower(*email)) {
			continue
		}
		created := createdUnix(item)
		if start != nil && created < *start || end != nil && created > *end {
			continue
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool { return createdUnix(out[i]) > createdUnix(out[j]) })
	if offset != nil && *offset > 0 {
		if *offset >= len(out) {
			return []map[string]any{}, nil
		}
		out = out[*offset:]
	}
	if limit != nil && *limit > 0 && *limit < len(out) {
		out = out[:*limit]
	}
	return out, nil
}

func createdUnix(item map[string]any) int {
	switch value := item["created"].(type) {
	case float64:
		return int(value)
	case int:
		return value
	}
	return 0
}

// suppressionFor returns the one-element array SendGrid answers for an
// address, or an empty array when it is not on the list.
func (s *server) suppressionFor(ctx context.Context, kind, email string) ([]map[string]any, error) {
	item, err := s.record(ctx, kind, strings.ToLower(email))
	if errors.Is(err, sql.ErrNoRows) {
		return []map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	return []map[string]any{item}, nil
}

func (s *server) ListSuppressionBounces(ctx context.Context, request generated.ListSuppressionBouncesRequestObject) (generated.ListSuppressionBouncesResponseObject, error) {
	p := request.Params
	items, err := s.listSuppressions(ctx, "bounces", p.Email, p.StartTime, p.EndTime, p.Limit, p.Offset)
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: items}, nil
}

func (s *server) GetSuppressionBounces(ctx context.Context, request generated.GetSuppressionBouncesRequestObject) (generated.GetSuppressionBouncesResponseObject, error) {
	items, err := s.suppressionFor(ctx, "bounces", string(request.Email))
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: items}, nil
}

// DeleteSuppressionBounce removes an address from the bounce list so mail
// to it is delivered again; SendGrid answers 204 even when it was not there.
func (s *server) DeleteSuppressionBounce(ctx context.Context, request generated.DeleteSuppressionBounceRequestObject) (generated.DeleteSuppressionBounceResponseObject, error) {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM records WHERE kind='bounces' AND id=?`, strings.ToLower(string(request.Email))); err != nil {
		return nil, err
	}
	return jsonResponse{status: http.StatusNoContent}, nil
}

func (s *server) ListSuppressionBlock(ctx context.Context, request generated.ListSuppressionBlockRequestObject) (generated.ListSuppressionBlockResponseObject, error) {
	p := request.Params
	items, err := s.listSuppressions(ctx, "blocks", p.Email, p.StartTime, p.EndTime, p.Limit, p.Offset)
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: items}, nil
}

func (s *server) GetSuppressionBlock(ctx context.Context, request generated.GetSuppressionBlockRequestObject) (generated.GetSuppressionBlockResponseObject, error) {
	items, err := s.suppressionFor(ctx, "blocks", string(request.Email))
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: items}, nil
}

func (s *server) ListSpamReport(ctx context.Context, request generated.ListSpamReportRequestObject) (generated.ListSpamReportResponseObject, error) {
	p := request.Params
	items, err := s.listSuppressions(ctx, "spam_reports", p.Email, p.StartTime, p.EndTime, p.Limit, p.Offset)
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: items}, nil
}

func (s *server) GetSpamReport(ctx context.Context, request generated.GetSpamReportRequestObject) (generated.GetSpamReportResponseObject, error) {
	items, err := s.suppressionFor(ctx, "spam_reports", string(request.Email))
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: items}, nil
}

// GetGlobalSuppression answers {"recipient_email": ...} for a globally
// unsubscribed address and {} otherwise, as SendGrid does.
func (s *server) GetGlobalSuppression(ctx context.Context, request generated.GetGlobalSuppressionRequestObject) (generated.GetGlobalSuppressionResponseObject, error) {
	item, err := s.record(ctx, "global_unsubscribes", strings.ToLower(request.Email))
	if errors.Is(err, sql.ErrNoRows) {
		return jsonResponse{body: map[string]any{}}, nil
	}
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: map[string]any{"recipient_email": item["email"]}}, nil
}

// ---- templates ------------------------------------------------------------

// ListTemplate lists one template generation. SendGrid defaults to legacy
// templates, so dynamic ones appear only with generations=dynamic.
func (s *server) ListTemplate(ctx context.Context, request generated.ListTemplateRequestObject) (generated.ListTemplateResponseObject, error) {
	wanted := map[string]bool{"legacy": true}
	if request.Params.Generations != nil {
		wanted = map[string]bool{}
		for _, generation := range strings.Split(string(*request.Params.Generations), ",") {
			wanted[strings.TrimSpace(generation)] = true
		}
	}
	items, err := s.records(ctx, "templates")
	if err != nil {
		return nil, err
	}
	result := []map[string]any{}
	for _, item := range items {
		if generation, _ := item["generation"].(string); wanted[generation] {
			result = append(result, templateSummary(item))
		}
	}
	size := int(request.Params.PageSize)
	if size > 0 && size < len(result) {
		result = result[:size]
	}
	return jsonResponse{body: map[string]any{"result": result, "_metadata": map[string]any{"count": len(result)}}}, nil
}

// templateSummary drops version bodies, which the list omits.
func templateSummary(item map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range item {
		out[key] = value
	}
	versions, _ := item["versions"].([]any)
	brief := make([]any, 0, len(versions))
	for _, raw := range versions {
		version, _ := raw.(map[string]any)
		trimmed := map[string]any{}
		for key, value := range version {
			if key != "html_content" && key != "plain_content" {
				trimmed[key] = value
			}
		}
		brief = append(brief, trimmed)
	}
	out["versions"] = brief
	return out
}

func (s *server) GetTemplate(ctx context.Context, request generated.GetTemplateRequestObject) (generated.GetTemplateResponseObject, error) {
	item, err := s.record(ctx, "templates", request.TemplateId)
	if errors.Is(err, sql.ErrNoRows) {
		return sendgridErrors(http.StatusNotFound, "", "Not Found"), nil
	}
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: item}, nil
}

// templateExists lets mail send reject a template_id SendGrid would.
func (s *server) templateExists(ctx context.Context, id string) (bool, error) {
	_, err := s.record(ctx, "templates", id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// ---- Marketing Campaigns contacts and lists -------------------------------

// UpdateContact upserts contacts by email and adds them to list_ids. SendGrid
// queues the job and answers 202 with a job_id; the sandbox applies it at once.
func (s *server) UpdateContact(ctx context.Context, _ generated.UpdateContactRequestObject) (generated.UpdateContactResponseObject, error) {
	body := bodyMap(ctx)
	contacts, _ := body["contacts"].([]any)
	if len(contacts) == 0 {
		return sendgridErrors(http.StatusBadRequest, "contacts", "contacts is required and must contain at least one contact"), nil
	}
	var listIDs []string
	if raw, ok := body["list_ids"].([]any); ok {
		for _, id := range raw {
			listID := fmt.Sprint(id)
			if _, err := s.record(ctx, "lists", listID); errors.Is(err, sql.ErrNoRows) {
				return sendgridErrors(http.StatusBadRequest, "list_ids", "list_id "+listID+" does not exist"), nil
			} else if err != nil {
				return nil, err
			}
			listIDs = append(listIDs, listID)
		}
	}
	existing, err := s.records(ctx, "contacts")
	if err != nil {
		return nil, err
	}
	byEmail := map[string]map[string]any{}
	for _, contact := range existing {
		email, _ := contact["email"].(string)
		byEmail[strings.ToLower(email)] = contact
	}
	now := s.clock.Now().UTC().Format("2006-01-02T15:04:05Z")
	for i, raw := range contacts {
		input, _ := raw.(map[string]any)
		email, _ := input["email"].(string)
		if strings.TrimSpace(email) == "" {
			return sendgridErrors(http.StatusBadRequest, fmt.Sprintf("contacts[%d].email", i), "email is required"), nil
		}
		contact := byEmail[strings.ToLower(email)]
		if contact == nil {
			id, err := s.ids.Next(ctx, "sendgrid.contact")
			if err != nil {
				return nil, err
			}
			contact = map[string]any{"id": id, "created_at": now, "list_ids": []any{}}
			byEmail[strings.ToLower(email)] = contact
		}
		for key, value := range input {
			contact[key] = value
		}
		contact["email"] = strings.ToLower(email)
		contact["updated_at"] = now
		current, _ := contact["list_ids"].([]any)
		have := map[string]bool{}
		for _, id := range current {
			have[fmt.Sprint(id)] = true
		}
		for _, id := range listIDs {
			if !have[id] {
				current = append(current, id)
				have[id] = true
			}
		}
		contact["list_ids"] = current
		if err := s.putRecord(ctx, "contacts", itemID(contact), contact); err != nil {
			return nil, err
		}
	}
	job, err := s.ids.Next(ctx, "sendgrid.job")
	if err != nil {
		return nil, err
	}
	return jsonResponse{status: http.StatusAccepted, body: map[string]any{"job_id": job}}, nil
}

// ListContactByEmail answers each address with its contact or an error, and
// 404 when none match.
func (s *server) ListContactByEmail(ctx context.Context, _ generated.ListContactByEmailRequestObject) (generated.ListContactByEmailResponseObject, error) {
	emails, _ := bodyMap(ctx)["emails"].([]any)
	if len(emails) == 0 {
		return sendgridErrors(http.StatusBadRequest, "emails", "emails is required"), nil
	}
	contacts, err := s.records(ctx, "contacts")
	if err != nil {
		return nil, err
	}
	result := map[string]any{}
	found := 0
	for _, raw := range emails {
		email := strings.ToLower(fmt.Sprint(raw))
		result[email] = map[string]any{"error": "contact not found"}
		for _, contact := range contacts {
			if address, _ := contact["email"].(string); strings.EqualFold(address, email) {
				result[email] = map[string]any{"contact": contact}
				found++
				break
			}
		}
	}
	if found == 0 {
		return sendgridErrors(http.StatusNotFound, "", "No contacts found"), nil
	}
	return jsonResponse{body: map[string]any{"result": result}}, nil
}

func (s *server) GetContact(ctx context.Context, request generated.GetContactRequestObject) (generated.GetContactResponseObject, error) {
	contact, err := s.record(ctx, "contacts", request.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return sendgridErrors(http.StatusNotFound, "", "Contact not found"), nil
	}
	if err != nil {
		return nil, err
	}
	return jsonResponse{body: contact}, nil
}

func (s *server) ListMarketingList(ctx context.Context, _ generated.ListMarketingListRequestObject) (generated.ListMarketingListResponseObject, error) {
	lists, err := s.records(ctx, "lists")
	if err != nil {
		return nil, err
	}
	counts, err := s.listCounts(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(lists))
	for _, list := range lists {
		id := itemID(list)
		result = append(result, map[string]any{"id": id, "name": list["name"], "contact_count": counts[id]})
	}
	return jsonResponse{body: map[string]any{"result": result, "_metadata": map[string]any{"count": len(result)}}}, nil
}

func (s *server) GetMarketingList(ctx context.Context, request generated.GetMarketingListRequestObject) (generated.GetMarketingListResponseObject, error) {
	list, err := s.record(ctx, "lists", request.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return sendgridErrors(http.StatusNotFound, "", "list not found"), nil
	}
	if err != nil {
		return nil, err
	}
	counts, err := s.listCounts(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"id": request.Id, "name": list["name"], "contact_count": counts[request.Id]}
	if request.Params.ContactSample != nil && *request.Params.ContactSample {
		contacts, err := s.records(ctx, "contacts")
		if err != nil {
			return nil, err
		}
		sample := []map[string]any{}
		for _, contact := range contacts {
			ids, _ := contact["list_ids"].([]any)
			for _, id := range ids {
				if fmt.Sprint(id) == request.Id && len(sample) < 50 {
					sample = append(sample, contact)
				}
			}
		}
		out["contact_sample"] = sample
	}
	return jsonResponse{body: out}, nil
}

func (s *server) listCounts(ctx context.Context) (map[string]int, error) {
	contacts, err := s.records(ctx, "contacts")
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, contact := range contacts {
		ids, _ := contact["list_ids"].([]any)
		for _, id := range ids {
			counts[fmt.Sprint(id)]++
		}
	}
	return counts, nil
}
