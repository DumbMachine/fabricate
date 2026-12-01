package hubspot

// Extensions beyond the compiled CRM v3 contacts/companies/deals/tickets
// documents: engagement object types (notes, tasks, meetings, calls, emails),
// associations (v3 read/create and v4), batch read/create/update, and the
// shared search/paging engine. These routes follow HubSpot's public API shapes
// but are not part of the four stored OpenAPI documents.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/resources/hubspot/generated"
)

type objectKind struct {
	plural, singular, typeID string
}

var objectKinds = []objectKind{
	{"contacts", "contact", "0-1"},
	{"companies", "company", "0-2"},
	{"deals", "deal", "0-3"},
	{"tickets", "ticket", "0-5"},
	{"tasks", "task", "0-27"},
	{"notes", "note", "0-46"},
	{"meetings", "meeting", "0-47"},
	{"calls", "call", "0-48"},
	{"emails", "email", "0-49"},
}

// extraTypes are the object types served only by this extension.
var extraTypes = []string{"notes", "tasks", "meetings", "calls", "emails"}

func canonicalType(name string) (string, bool) {
	name = strings.ToLower(name)
	for _, k := range objectKinds {
		if name == k.plural || name == k.singular || name == k.typeID {
			return k.plural, true
		}
	}
	return "", false
}

func isExtraType(t string) bool {
	for _, e := range extraTypes {
		if e == t {
			return true
		}
	}
	return false
}

func singular(plural string) string {
	for _, k := range objectKinds {
		if k.plural == plural {
			return k.singular
		}
	}
	return plural
}

// HubSpot-defined association type ids, keyed by "from>to".
var assocTypeIDs = map[string]int32{
	"contacts>companies": 1, "companies>contacts": 2,
	"deals>contacts": 3, "contacts>deals": 4,
	"deals>companies": 5, "companies>deals": 6,
	"tickets>contacts": 15, "contacts>tickets": 16,
	"tickets>companies": 26, "companies>tickets": 25,
	"notes>contacts": 202, "notes>companies": 190, "notes>deals": 214, "notes>tickets": 228,
	"tasks>contacts": 204, "tasks>companies": 192, "tasks>deals": 216, "tasks>tickets": 230,
	"meetings>contacts": 200, "meetings>companies": 188, "meetings>deals": 212, "meetings>tickets": 226,
	"calls>contacts": 194, "calls>companies": 182, "calls>deals": 206, "calls>tickets": 220,
	"emails>contacts": 198, "emails>companies": 186, "emails>deals": 210, "emails>tickets": 224,
	"contacts>notes": 201, "companies>notes": 189, "deals>notes": 213, "tickets>notes": 227,
	"contacts>tasks": 203, "companies>tasks": 191, "deals>tasks": 215, "tickets>tasks": 229,
	"contacts>meetings": 199, "companies>meetings": 187, "deals>meetings": 211, "tickets>meetings": 225,
	"contacts>calls": 193, "companies>calls": 181, "deals>calls": 205, "tickets>calls": 219,
	"contacts>emails": 197, "companies>emails": 185, "deals>emails": 209, "tickets>emails": 223,
}

func assocTypeID(from, to string) int32 { return assocTypeIDs[from+">"+to] }

// toTypeFromAssocID infers the target object type from a type id given on
// create, as HubSpot does.
func toTypeFromAssocID(from string, id int32) (string, bool) {
	for key, v := range assocTypeIDs {
		if v == id && strings.HasPrefix(key, from+">") {
			return strings.TrimPrefix(key, from+">"), true
		}
	}
	return "", false
}

type assocRef struct{ toType, toID string }

// addAssociation stores one link; reads are symmetric.
func (s *server) addAssociation(ctx context.Context, fromType, fromID, toType, toID string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO associations(from_type, from_id, to_type, to_id) VALUES(?,?,?,?)`,
		fromType, fromID, toType, toID)
	return err
}

func (s *server) removeAssociation(ctx context.Context, fromType, fromID, toType, toID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM associations WHERE
		(from_type=? AND from_id=? AND to_type=? AND to_id=?) OR (from_type=? AND from_id=? AND to_type=? AND to_id=?)`,
		fromType, fromID, toType, toID, toType, toID, fromType, fromID)
	return err
}

// associatedIDs lists objects of toType linked to (fromType, fromID).
func (s *server) associatedIDs(ctx context.Context, fromType, fromID, toType string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT to_id FROM associations WHERE from_type=? AND from_id=? AND to_type=?
		UNION SELECT from_id FROM associations WHERE to_type=? AND to_id=? AND from_type=?`,
		fromType, fromID, toType, fromType, fromID, toType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return idLess(ids[i], ids[j]) })
	return ids, rows.Err()
}

func idLess(a, b string) bool {
	x, e1 := strconv.ParseInt(a, 10, 64)
	y, e2 := strconv.ParseInt(b, 10, 64)
	if e1 == nil && e2 == nil && x != y {
		return x < y
	}
	return a < b
}

// withAssoc attaches ?associations=<types> to an object.
func (s *server) withAssoc(ctx context.Context, objectType string, object generated.SimplePublicObject, requested *[]string) (generated.SimplePublicObjectWithAssociations, error) {
	out := withAssociations(object)
	if requested == nil || len(*requested) == 0 {
		return out, nil
	}
	result := map[string]generated.CollectionResponseAssociatedId{}
	for _, name := range *requested {
		for _, part := range strings.Split(name, ",") {
			toType, ok := canonicalType(strings.TrimSpace(part))
			if !ok {
				continue
			}
			ids, err := s.associatedIDs(ctx, objectType, object.Id, toType)
			if err != nil {
				return out, err
			}
			if len(ids) == 0 {
				continue
			}
			list := make([]generated.AssociatedId, 0, len(ids))
			for _, id := range ids {
				list = append(list, generated.AssociatedId{Id: id, Type: singular(objectType) + "_to_" + singular(toType)})
			}
			result[toType] = generated.CollectionResponseAssociatedId{Results: list}
		}
	}
	if len(result) > 0 {
		out.Associations = &result
	}
	return out, nil
}

func (s *server) applyCreateAssociations(ctx context.Context, objectType, id string, specs []generated.PublicAssociationsForObject) error {
	for _, spec := range specs {
		for _, t := range spec.Types {
			toType, ok := toTypeFromAssocID(objectType, t.AssociationTypeId)
			if !ok {
				continue
			}
			if err := s.addAssociation(ctx, objectType, id, toType, spec.To.Id); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- value comparison and search ----

func parseTimeValue(v string) (time.Time, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, false
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		switch {
		case len(v) >= 12:
			return time.UnixMilli(n).UTC(), true
		case len(v) == 10:
			return time.Unix(n, 0).UTC(), true
		}
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05.000Z", "2006-01-02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func compareValues(a, b string) int {
	if ta, ok := parseTimeValue(a); ok {
		if tb, ok := parseTimeValue(b); ok {
			switch {
			case ta.Before(tb):
				return -1
			case ta.After(tb):
				return 1
			}
			return 0
		}
	}
	if fa, err := strconv.ParseFloat(a, 64); err == nil {
		if fb, err := strconv.ParseFloat(b, 64); err == nil {
			switch {
			case fa < fb:
				return -1
			case fa > fb:
				return 1
			}
			return 0
		}
	}
	return strings.Compare(a, b)
}

// propertyValue reads a property, falling back to HubSpot's built-ins.
func propertyValue(object generated.SimplePublicObject, name string) (string, bool) {
	if v, ok := object.Properties[name]; ok && v != "" {
		return v, true
	}
	switch name {
	case "hs_object_id":
		return object.Id, true
	case "createdate", "hs_createdate":
		return object.CreatedAt.UTC().Format(time.RFC3339), true
	case "hs_lastmodifieddate", "lastmodifieddate":
		return object.UpdatedAt.UTC().Format(time.RFC3339), true
	}
	return "", false
}

func matchFilter(object generated.SimplePublicObject, filter generated.Filter) bool {
	value, has := propertyValue(object, filter.PropertyName)
	wanted := ""
	if filter.Value != nil {
		wanted = *filter.Value
	}
	switch filter.Operator {
	case generated.HASPROPERTY:
		return has
	case generated.NOTHASPROPERTY:
		return !has
	case generated.EQ:
		return has && compareValues(value, wanted) == 0
	case generated.NEQ:
		return !has || compareValues(value, wanted) != 0
	case generated.GT:
		return has && compareValues(value, wanted) > 0
	case generated.GTE:
		return has && compareValues(value, wanted) >= 0
	case generated.LT:
		return has && compareValues(value, wanted) < 0
	case generated.LTE:
		return has && compareValues(value, wanted) <= 0
	case generated.BETWEEN:
		high := ""
		if filter.HighValue != nil {
			high = *filter.HighValue
		}
		return has && compareValues(value, wanted) >= 0 && compareValues(value, high) <= 0
	case generated.IN, generated.NOTIN:
		found := false
		if filter.Values != nil {
			for _, candidate := range *filter.Values {
				if has && compareValues(value, candidate) == 0 {
					found = true
				}
			}
		}
		if filter.Operator == generated.IN {
			return found
		}
		return !found
	case generated.CONTAINSTOKEN:
		return strings.Contains(strings.ToLower(value), strings.ToLower(strings.Trim(wanted, "*")))
	case generated.NOTCONTAINSTOKEN:
		return !strings.Contains(strings.ToLower(value), strings.ToLower(strings.Trim(wanted, "*")))
	}
	return has && value == wanted
}

func sortObjects(objects []generated.SimplePublicObject, sorts []string) {
	if len(sorts) == 0 {
		return
	}
	sort.SliceStable(objects, func(i, j int) bool {
		for _, spec := range sorts {
			desc := false
			name := spec
			if strings.HasPrefix(name, "-") {
				desc, name = true, name[1:]
			}
			if idx := strings.LastIndex(name, ":"); idx > 0 {
				desc = strings.EqualFold(name[idx+1:], "DESC") || strings.EqualFold(name[idx+1:], "DESCENDING")
				name = name[:idx]
			}
			a, _ := propertyValue(objects[i], name)
			b, _ := propertyValue(objects[j], name)
			if c := compareValues(a, b); c != 0 {
				if desc {
					return c > 0
				}
				return c < 0
			}
		}
		return false
	})
}

// page slices a result set by HubSpot's offset-style "after" cursor.
func page[T any](items []T, after string, limit, defaultLimit, maxLimit int) ([]T, *generated.NextPage) {
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	start, _ := strconv.Atoi(after)
	if start < 0 || start > len(items) {
		start = len(items)
	}
	end := start + limit
	if end >= len(items) {
		return items[start:], nil
	}
	return items[start:end], &generated.NextPage{After: strconv.Itoa(end)}
}

// ---- HTTP extension router ----

func (s *server) authorized(r *http.Request) bool {
	return r.Header.Get("Authorization") == "Bearer "+s.token
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func notFound(w http.ResponseWriter, message string) {
	writeJSON(w, http.StatusNotFound, map[string]any{"status": "error", "message": message, "category": "OBJECT_NOT_FOUND"})
}

func badRequest(w http.ResponseWriter, message string) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"status": "error", "message": message, "category": "VALIDATION_ERROR"})
}

// normalizeSearchBody rewrites object-form sorts
// ({"propertyName":"x","direction":"DESCENDING"}) into the string form the
// compiled schema declares, and returns the body for the generated handler.
func normalizeSearchBody(r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/search") || r.Body == nil {
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(raw, &body) == nil {
		if sorts, ok := body["sorts"]; ok {
			var items []json.RawMessage
			if json.Unmarshal(sorts, &items) == nil {
				out := make([]string, 0, len(items))
				for _, item := range items {
					var str string
					if json.Unmarshal(item, &str) == nil {
						out = append(out, str)
						continue
					}
					var obj struct {
						PropertyName string `json:"propertyName"`
						Direction    string `json:"direction"`
					}
					if json.Unmarshal(item, &obj) == nil && obj.PropertyName != "" {
						if strings.HasPrefix(strings.ToUpper(obj.Direction), "DESC") {
							out = append(out, "-"+obj.PropertyName)
						} else {
							out = append(out, obj.PropertyName)
						}
					}
				}
				body["sorts"], _ = json.Marshal(out)
				raw, _ = json.Marshal(body)
			}
		}
	}
	r.Body = io.NopCloser(strings.NewReader(string(raw)))
	r.ContentLength = int64(len(raw))
}

// handleExt serves extension routes; it reports whether it handled the request.
func (s *server) handleExt(w http.ResponseWriter, r *http.Request) bool {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 3 || parts[0] != "crm" {
		return false
	}
	switch {
	case parts[1] == "v4" && len(parts) >= 3:
		return s.v4(w, r, parts[2:])
	case parts[1] == "v3" && parts[2] == "objects" && len(parts) >= 4:
		t, ok := canonicalType(parts[3])
		if !ok {
			return false
		}
		rest := parts[4:]
		isBatch := len(rest) == 2 && rest[0] == "batch"
		if !isExtraType(t) && !isBatch {
			return false
		}
		if !s.authorized(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"status": "error", "message": "Authentication credentials not found.", "category": "INVALID_AUTHENTICATION"})
			return true
		}
		s.v3(w, r, t, rest)
		return true
	}
	return false
}

func (s *server) v3(w http.ResponseWriter, r *http.Request, t string, rest []string) {
	ctx := r.Context()
	q := r.URL.Query()
	assocParam := splitList(q["associations"])
	props := splitList(q["properties"])
	switch {
	case len(rest) == 0 && r.Method == http.MethodGet:
		objects, err := s.listObjects(ctx, t, q.Get("archived") == "true")
		if err != nil {
			writeJSON(w, 500, map[string]any{"message": err.Error()})
			return
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		slice, next := page(objects, q.Get("after"), limit, 10, 100)
		results := make([]generated.SimplePublicObjectWithAssociations, 0, len(slice))
		for _, o := range slice {
			ow, _ := s.withAssoc(ctx, t, selectProperties(o, optional(props)), optional(assocParam))
			results = append(results, ow)
		}
		resp := generated.CollectionResponseSimplePublicObjectWithAssociationsForwardPaging{Results: results}
		if next != nil {
			resp.Paging = &generated.ForwardPaging{Next: next}
		}
		writeJSON(w, 200, resp)
	case len(rest) == 0 && r.Method == http.MethodPost:
		var body generated.SimplePublicObjectInputForCreate
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			badRequest(w, "invalid JSON body")
			return
		}
		object, err := s.createObject(ctx, t, body.Properties)
		if err == nil {
			err = s.applyCreateAssociations(ctx, t, object.Id, body.Associations)
		}
		if err != nil {
			writeJSON(w, 500, map[string]any{"message": err.Error()})
			return
		}
		writeJSON(w, 201, object)
	case len(rest) == 1 && rest[0] == "search" && r.Method == http.MethodPost:
		var body generated.PublicObjectSearchRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF {
			badRequest(w, "invalid JSON body")
			return
		}
		resp, err := s.searchPage(ctx, t, &body)
		if err != nil {
			writeJSON(w, 500, map[string]any{"message": err.Error()})
			return
		}
		writeJSON(w, 200, resp)
	case len(rest) == 2 && rest[0] == "batch":
		s.batch(w, r, t, rest[1])
	case len(rest) == 1:
		id := rest[0]
		switch r.Method {
		case http.MethodGet:
			object, err := s.getObject(ctx, t, id)
			if errors.Is(err, sql.ErrNoRows) {
				notFound(w, singular(t)+" not found")
				return
			}
			ow, _ := s.withAssoc(ctx, t, selectProperties(object, optional(props)), optional(assocParam))
			writeJSON(w, 200, ow)
		case http.MethodPatch:
			var body generated.SimplePublicObjectInput
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				badRequest(w, "invalid JSON body")
				return
			}
			object, err := s.updateObject(ctx, t, id, body.Properties)
			if errors.Is(err, sql.ErrNoRows) {
				notFound(w, singular(t)+" not found")
				return
			}
			writeJSON(w, 200, object)
		case http.MethodDelete:
			res, err := s.db.ExecContext(ctx, `UPDATE objects SET archived=1 WHERE object_type=? AND id=?`, t, id)
			if n, _ := res.RowsAffected(); err != nil || n == 0 {
				notFound(w, singular(t)+" not found")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	default:
		notFound(w, "no such route")
	}
}

func (s *server) batch(w http.ResponseWriter, r *http.Request, t, op string) {
	ctx := r.Context()
	var body struct {
		Inputs []struct {
			ID           string                                  `json:"id"`
			Properties   map[string]string                       `json:"properties"`
			Associations []generated.PublicAssociationsForObject `json:"associations"`
		} `json:"inputs"`
		Properties []string `json:"properties"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		badRequest(w, "invalid JSON body")
		return
	}
	now := s.clock.Now().UTC()
	results := []generated.SimplePublicObject{}
	for _, in := range body.Inputs {
		switch op {
		case "read":
			if o, err := s.getObject(ctx, t, in.ID); err == nil {
				results = append(results, selectProperties(o, optional(body.Properties)))
			}
		case "create":
			o, err := s.createObject(ctx, t, in.Properties)
			if err == nil {
				err = s.applyCreateAssociations(ctx, t, o.Id, in.Associations)
			}
			if err != nil {
				writeJSON(w, 500, map[string]any{"message": err.Error()})
				return
			}
			results = append(results, o)
		case "update":
			if o, err := s.updateObject(ctx, t, in.ID, in.Properties); err == nil {
				results = append(results, o)
			}
		default:
			notFound(w, "no such route")
			return
		}
	}
	status := 200
	if op == "create" {
		status = 201
	}
	writeJSON(w, status, map[string]any{"status": "COMPLETE", "results": results, "startedAt": now, "completedAt": now})
}

func (s *server) v4(w http.ResponseWriter, r *http.Request, p []string) bool {
	// /crm/v4/objects/{from}/{id}/associations[/default]/{to}[/{toId}]
	// /crm/v4/associations/{from}/{to}/batch/read
	if !s.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"status": "error", "message": "Authentication credentials not found.", "category": "INVALID_AUTHENTICATION"})
		return true
	}
	ctx := r.Context()
	if len(p) == 5 && p[0] == "associations" && p[3] == "batch" && p[4] == "read" && r.Method == http.MethodPost {
		from, ok1 := canonicalType(p[1])
		to, ok2 := canonicalType(p[2])
		if !ok1 || !ok2 {
			notFound(w, "unknown object type")
			return true
		}
		var body struct {
			Inputs []struct {
				ID string `json:"id"`
			} `json:"inputs"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		results := []map[string]any{}
		for _, in := range body.Inputs {
			ids, _ := s.associatedIDs(ctx, from, in.ID, to)
			targets := []map[string]any{}
			for _, id := range ids {
				targets = append(targets, assocTarget(from, to, id))
			}
			results = append(results, map[string]any{"from": map[string]string{"id": in.ID}, "to": targets})
		}
		now := s.clock.Now().UTC()
		writeJSON(w, 200, map[string]any{"status": "COMPLETE", "results": results, "startedAt": now, "completedAt": now})
		return true
	}
	if p[0] != "objects" || len(p) < 5 || p[3] != "associations" {
		notFound(w, "no such route")
		return true
	}
	from, ok := canonicalType(p[1])
	if !ok {
		notFound(w, "unknown object type")
		return true
	}
	id := p[2]
	tail := p[4:]
	if len(tail) > 0 && tail[0] == "default" {
		tail = tail[1:]
	}
	if len(tail) == 0 {
		notFound(w, "no such route")
		return true
	}
	to, ok := canonicalType(tail[0])
	if !ok {
		notFound(w, "unknown object type")
		return true
	}
	switch {
	case len(tail) == 1 && r.Method == http.MethodGet:
		ids, err := s.associatedIDs(ctx, from, id, to)
		if err != nil {
			writeJSON(w, 500, map[string]any{"message": err.Error()})
			return true
		}
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		slice, next := page(ids, q.Get("after"), limit, 500, 500)
		results := []map[string]any{}
		for _, tid := range slice {
			results = append(results, assocTarget(from, to, tid))
		}
		resp := map[string]any{"results": results}
		if next != nil {
			resp["paging"] = map[string]any{"next": next}
		}
		writeJSON(w, 200, resp)
	case len(tail) == 2 && (r.Method == http.MethodPut):
		if _, err := s.getObject(ctx, from, id); err != nil {
			notFound(w, singular(from)+" not found")
			return true
		}
		if err := s.addAssociation(ctx, from, id, to, tail[1]); err != nil {
			writeJSON(w, 500, map[string]any{"message": err.Error()})
			return true
		}
		o, _ := s.getObject(ctx, from, id)
		ow, _ := s.withAssoc(ctx, from, o, &[]string{to})
		writeJSON(w, 200, map[string]any{"fromObjectTypeId": typeIDOf(from), "fromObjectId": id, "toObjectTypeId": typeIDOf(to), "toObjectId": tail[1],
			"labels": []string{}, "_object": ow.Id})
	case len(tail) == 2 && r.Method == http.MethodDelete:
		_ = s.removeAssociation(ctx, from, id, to, tail[1])
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
	return true
}

func typeIDOf(plural string) string {
	for _, k := range objectKinds {
		if k.plural == plural {
			return k.typeID
		}
	}
	return ""
}

func assocTarget(from, to, id string) map[string]any {
	n, err := strconv.ParseInt(id, 10, 64)
	var target any = id
	if err == nil {
		target = n
	}
	return map[string]any{
		"toObjectId": target,
		"associationTypes": []map[string]any{{
			"category": "HUBSPOT_DEFINED", "typeId": assocTypeID(from, to), "label": nil,
		}},
	}
}

func splitList(values []string) []string {
	var out []string
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func optional(v []string) *[]string {
	if len(v) == 0 {
		return nil
	}
	return &v
}
