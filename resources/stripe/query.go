package stripe

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/resources/stripe/generated"
)

const (
	defaultLimit  = 10
	maxLimit      = 100
	maxEventTypes = 20
	eventWindow   = 30 * 24 * time.Hour
)

type listKind int

const (
	kindEvents listKind = iota
	kindCustomers
	kindProducts
	// kindObjects lists charges and disputes: their own filters are read
	// by the handler before the common list parameters.
	kindObjects
)

type listQuery struct {
	limit         int
	startingAfter string
	endingBefore  string
	createdExact  *int64
	gt            *int64
	gte           *int64
	lt            *int64
	lte           *int64
	email         *string
	active        *bool
	eventType     *string
	eventTypes    []string
	delivery      *bool
}

type timedRow struct {
	ID      string
	Created int64
	Seq     int64
}

type queryFailure struct {
	status int
	body   generated.Error
}

func (f *queryFailure) Error() string { return f.body.Error.Message }

func fail(status int, body generated.Error) *queryFailure {
	return &queryFailure{status: status, body: body}
}

func parseListQuery(values url.Values, kind listKind) (listQuery, *queryFailure) {
	if failure := rejectUnknown(values, kind); failure != nil {
		return listQuery{}, failure
	}
	out := listQuery{limit: defaultLimit}
	if raw, ok := single(values, "limit"); ok {
		n, failure := parseIntParam(raw, "limit")
		if failure != nil {
			return listQuery{}, failure
		}
		if n < 1 || n > maxLimit {
			return listQuery{}, fail(400, invalidRequest("Invalid limit: must be between 1 and 100.", "limit"))
		}
		out.limit = int(n)
	}
	if raw, ok := single(values, "starting_after"); ok {
		out.startingAfter = raw
	}
	if raw, ok := single(values, "ending_before"); ok {
		out.endingBefore = raw
	}
	if out.startingAfter != "" && out.endingBefore != "" {
		return listQuery{}, fail(400, invalidRequest("You may only specify one of these parameters: ending_before, starting_after.", "starting_after"))
	}
	exact, hasExact := values["created"]
	var ranged bool
	for _, name := range []string{"created[gt]", "created[gte]", "created[lt]", "created[lte]"} {
		if _, ok := values[name]; ok {
			ranged = true
		}
	}
	if hasExact && ranged {
		return listQuery{}, fail(400, invalidRequest("Invalid created: must be either an integer or a hash.", "created"))
	}
	if hasExact {
		raw, failure := oneValue(exact, "created")
		if failure != nil {
			return listQuery{}, failure
		}
		n, failure := parseIntParam(raw, "created")
		if failure != nil {
			return listQuery{}, failure
		}
		out.createdExact = &n
	}
	var err *queryFailure
	if out.gt, err = optionalInt(values, "created[gt]"); err != nil {
		return listQuery{}, err
	}
	if out.gte, err = optionalInt(values, "created[gte]"); err != nil {
		return listQuery{}, err
	}
	if out.lt, err = optionalInt(values, "created[lt]"); err != nil {
		return listQuery{}, err
	}
	if out.lte, err = optionalInt(values, "created[lte]"); err != nil {
		return listQuery{}, err
	}
	switch kind {
	case kindCustomers:
		if raw, ok := single(values, "email"); ok {
			if len(raw) > 512 {
				return listQuery{}, fail(400, invalidRequest("Invalid email: must be at most 512 characters.", "email"))
			}
			out.email = &raw
		}
	case kindProducts:
		if raw, ok := single(values, "active"); ok {
			value, failure := parseBoolParam(raw, "active")
			if failure != nil {
				return listQuery{}, failure
			}
			out.active = &value
		}
	case kindEvents:
		_, hasType := values["type"]
		_, hasTypes := values["types[]"]
		if hasType && hasTypes {
			return listQuery{}, fail(400, invalidRequest("You may pass either type or types, but not both.", "type"))
		}
		if raw, ok := single(values, "type"); ok {
			out.eventType = &raw
		}
		if hasTypes {
			types := append([]string(nil), values["types[]"]...)
			if len(types) > maxEventTypes {
				return listQuery{}, fail(400, invalidRequest("Invalid types: you may specify at most 20 event types.", "types"))
			}
			out.eventTypes = types
		}
		if raw, ok := single(values, "delivery_success"); ok {
			value, failure := parseBoolParam(raw, "delivery_success")
			if failure != nil {
				return listQuery{}, failure
			}
			out.delivery = &value
		}
	}
	return out, nil
}

func rejectUnknown(values url.Values, kind listKind) *queryFailure {
	allowed := map[string]struct{}{
		"limit": {}, "starting_after": {}, "ending_before": {},
		"created": {}, "created[gt]": {}, "created[gte]": {}, "created[lt]": {}, "created[lte]": {},
	}
	switch kind {
	case kindCustomers:
		allowed["email"] = struct{}{}
	case kindProducts:
		allowed["active"] = struct{}{}
	case kindEvents:
		allowed["type"] = struct{}{}
		allowed["types"] = struct{}{}
		allowed["delivery_success"] = struct{}{}
	}
	for key := range values {
		name := key
		if strings.HasSuffix(key, "[]") && strings.Count(key, "[") == 1 {
			name = strings.TrimSuffix(key, "[]")
		}
		if _, ok := allowed[name]; !ok {
			return fail(400, invalidRequest("Received unknown parameter: "+name, name))
		}
		if name != key && name != "types" {
			return fail(400, invalidRequest("Received unknown parameter: "+key, key))
		}
	}
	return nil
}

func single(values url.Values, name string) (string, bool) {
	raw, ok := values[name]
	if !ok || len(raw) == 0 {
		return "", false
	}
	return raw[0], true
}

func oneValue(raw []string, name string) (string, *queryFailure) {
	if len(raw) == 0 {
		return "", fail(400, invalidRequest("Invalid integer: ", name))
	}
	return raw[0], nil
}

func optionalInt(values url.Values, name string) (*int64, *queryFailure) {
	raw, ok := values[name]
	if !ok {
		return nil, nil
	}
	value, failure := oneValue(raw, name)
	if failure != nil {
		return nil, failure
	}
	n, failure := parseIntParam(value, name)
	if failure != nil {
		return nil, failure
	}
	return &n, nil
}

func parseIntParam(raw, name string) (int64, *queryFailure) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fail(400, invalidRequest(fmt.Sprintf("Invalid integer: %s", raw), name))
	}
	return n, nil
}

func parseBoolParam(raw, name string) (bool, *queryFailure) {
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fail(400, invalidRequest(fmt.Sprintf("Invalid boolean: %s", raw), name))
	}
	return value, nil
}

func createdMatch(created int64, q listQuery) bool {
	if q.createdExact != nil && created != *q.createdExact {
		return false
	}
	if q.gt != nil && created <= *q.gt {
		return false
	}
	if q.gte != nil && created < *q.gte {
		return false
	}
	if q.lt != nil && created >= *q.lt {
		return false
	}
	if q.lte != nil && created > *q.lte {
		return false
	}
	return true
}

func eventVisible(created int64, now time.Time) bool {
	return created >= now.Add(-eventWindow).Unix()
}

func typeMatches(pattern, eventType string) bool {
	if !strings.Contains(pattern, "*") {
		return pattern == eventType
	}
	var b strings.Builder
	b.WriteByte('^')
	for _, r := range pattern {
		if r == '*' {
			b.WriteString(".*")
			continue
		}
		b.WriteString(regexp.QuoteMeta(string(r)))
	}
	b.WriteByte('$')
	return regexp.MustCompile(b.String()).MatchString(eventType)
}

func typesMatch(types []string, eventType string) bool {
	if types == nil {
		return true
	}
	for _, name := range types {
		if name == eventType {
			return true
		}
	}
	return false
}

// paginate returns the page of rows, which are already newest-first, and
// whether another page exists in the requested direction. cursor is the
// position of a known id. The caller rejects an unknown cursor first.
func paginate(rows []timedRow, q listQuery, cursor timedRow) ([]timedRow, bool) {
	start, end := 0, len(rows)
	if q.startingAfter != "" {
		i := 0
		for i < len(rows) && !olderThan(rows[i], cursor) {
			i++
		}
		start = i
	}
	if q.endingBefore != "" {
		i := 0
		for i < len(rows) && newerThan(rows[i], cursor) {
			i++
		}
		end = i
	}
	if start > end {
		start = end
	}
	window := rows[start:end]
	if q.endingBefore != "" && q.startingAfter == "" {
		if len(window) > q.limit {
			return append([]timedRow(nil), window[len(window)-q.limit:]...), true
		}
		return append([]timedRow(nil), window...), false
	}
	if len(window) > q.limit {
		return append([]timedRow(nil), window[:q.limit]...), true
	}
	return append([]timedRow(nil), window...), false
}

func olderThan(a, b timedRow) bool {
	if a.Created != b.Created {
		return a.Created < b.Created
	}
	return a.Seq < b.Seq
}

func newerThan(a, b timedRow) bool { return olderThan(b, a) }

func findTimed(rows []timedRow, id string) (timedRow, bool) {
	for _, row := range rows {
		if row.ID == id {
			return row, true
		}
	}
	return timedRow{}, false
}
