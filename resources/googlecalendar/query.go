package googlecalendar

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	eventPageDefault = 250
	eventPageMax     = 2500
	listPageDefault  = 100
	listPageMax      = 250
)

func clampLimit(value *int, fallback, maximum int) (int, error) {
	if value == nil {
		return fallback, nil
	}
	if *value < 1 {
		return 0, bad(http.StatusBadRequest, "invalid", fmt.Sprintf("Invalid value for maxResults. Must be between 1 and %d.", maximum))
	}
	if *value > maximum {
		return maximum, nil
	}
	return *value, nil
}

func splitTerms(query string) []string {
	var terms []string
	var current strings.Builder
	quoted := false
	for _, r := range query {
		switch {
		case r == '"':
			quoted = !quoted
		case !quoted && unicode.IsSpace(r):
			if current.Len() > 0 {
				terms = append(terms, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		terms = append(terms, current.String())
	}
	return terms
}

func matchesText(query, summary, description, location, organizerEmail, organizerName string) bool {
	terms := splitTerms(query)
	if len(terms) == 0 {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{summary, description, location, organizerEmail, organizerName}, "\n"))
	for _, term := range terms {
		if !strings.Contains(haystack, strings.ToLower(term)) {
			return false
		}
	}
	return true
}

type listQuery struct {
	OrderBy      string
	SingleEvents bool
	ShowDeleted  bool
	Query        string
	ICalUID      string
	TimeMin      *time.Time
	TimeMax      *time.Time
	UpdatedMin   *time.Time
}

func (q listQuery) apply(events []fixtureEvent, loc *time.Location, organizerEmail, organizerName string) ([]fixtureEvent, error) {
	switch q.OrderBy {
	case "", "startTime", "updated":
	default:
		return nil, bad(http.StatusBadRequest, "invalid", "Invalid value for orderBy.")
	}
	if q.OrderBy == "startTime" && !q.SingleEvents {
		return nil, bad(http.StatusBadRequest, "badRequest", "The requested ordering is not available for the particular query.")
	}
	if q.TimeMin != nil && q.TimeMax != nil && !q.TimeMin.Before(*q.TimeMax) {
		return nil, bad(http.StatusBadRequest, "badRequest", "timeMax must be greater than timeMin.")
	}
	matched := make([]fixtureEvent, 0, len(events))
	for _, event := range events {
		ok, err := q.include(event, loc, organizerEmail, organizerName)
		if err != nil {
			return nil, err
		}
		if ok {
			matched = append(matched, event)
		}
	}
	sortEvents(matched, q.OrderBy, loc)
	return matched, nil
}

func (q listQuery) include(event fixtureEvent, loc *time.Location, organizerEmail, organizerName string) (bool, error) {
	if q.ICalUID != "" && event.ICalUID != q.ICalUID {
		return false, nil
	}
	if !q.visible(event) {
		return false, nil
	}
	if !matchesText(q.Query, event.Summary, event.Description, event.Location, organizerEmail, organizerName) {
		return false, nil
	}
	if q.TimeMin == nil && q.TimeMax == nil {
		return true, nil
	}
	start, end, err := eventBounds(event, loc)
	if err != nil {
		return false, err
	}
	if q.TimeMin != nil && !end.After(*q.TimeMin) {
		return false, nil
	}
	if q.TimeMax != nil && !start.Before(*q.TimeMax) {
		return false, nil
	}
	return true, nil
}

func (q listQuery) visible(event fixtureEvent) bool {
	if event.Status != "cancelled" {
		return q.updatedOK(event)
	}
	if !q.ShowDeleted && q.UpdatedMin == nil {
		return false
	}
	return q.updatedOK(event)
}

func (q listQuery) updatedOK(event fixtureEvent) bool {
	if q.UpdatedMin == nil {
		return true
	}
	updated, err := parseStamp(event.Updated)
	if err != nil {
		return false
	}
	return !updated.Before(*q.UpdatedMin)
}

func sortEvents(events []fixtureEvent, order string, loc *time.Location) {
	sort.SliceStable(events, func(i, j int) bool {
		left, right := events[i], events[j]
		switch order {
		case "updated":
			li, lei := parseStamp(left.Updated)
			ri, rei := parseStamp(right.Updated)
			if lei == nil && rei == nil && !li.Equal(ri) {
				return li.Before(ri)
			}
		case "startTime":
			ls, _, lerr := eventBounds(left, loc)
			rs, _, rerr := eventBounds(right, loc)
			if lerr == nil && rerr == nil && !ls.Equal(rs) {
				return ls.Before(rs)
			}
		}
		return left.ID < right.ID
	})
}

func parseStamp(value string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, value)
}

func roleRank(role string) (int, bool) {
	switch role {
	case "freeBusyReader":
		return 1, true
	case "reader":
		return 2, true
	case "writerWithoutPrivateAccess":
		return 3, true
	case "writer":
		return 4, true
	case "owner":
		return 5, true
	default:
		return 0, false
	}
}

func canWrite(role string) bool {
	rank, ok := roleRank(role)
	minimum, _ := roleRank("writerWithoutPrivateAccess")
	return ok && rank >= minimum
}

func eventBounds(event fixtureEvent, loc *time.Location) (time.Time, time.Time, error) {
	start, err := whenInstant(event.Start, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	end, err := whenInstant(event.End, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return start.Truncate(time.Second), end.Truncate(time.Second), nil
}

func whenInstant(when fixtureWhen, loc *time.Location) (time.Time, error) {
	if when.Date != "" {
		if loc == nil {
			loc = time.UTC
		}
		return time.ParseInLocation("2006-01-02", when.Date, loc)
	}
	if when.DateTime == "" {
		return time.Time{}, fmt.Errorf("event time is missing")
	}
	if parsed, err := time.Parse(time.RFC3339Nano, when.DateTime); err == nil {
		return parsed, nil
	}
	zone := loc
	if when.TimeZone != "" {
		loaded, err := time.LoadLocation(when.TimeZone)
		if err != nil {
			return time.Time{}, err
		}
		zone = loaded
	}
	if zone == nil {
		zone = time.UTC
	}
	return time.ParseInLocation("2006-01-02T15:04:05", when.DateTime, zone)
}

func parseOptionalBound(value *string, name string) (*time.Time, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, *value)
	if err != nil {
		return nil, bad(http.StatusBadRequest, "invalid", "Invalid value for "+name+".")
	}
	truncated := parsed.Truncate(time.Second)
	return &truncated, nil
}

func parseOptionalInstant(value *string, name string) (*time.Time, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, *value)
	if err != nil {
		return nil, bad(http.StatusBadRequest, "invalid", "Invalid value for "+name+".")
	}
	return &parsed, nil
}

func pageTokenFingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:8])
}

func encodePage(offset int, fingerprint string) string {
	payload := fmt.Sprintf("v1:%d:%s", offset, fingerprint)
	return base64.RawURLEncoding.EncodeToString([]byte(payload))
}

func decodePage(token, fingerprint string, size int) (int, error) {
	if token == "" {
		return 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return 0, invalidPage()
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 3 || parts[0] != "v1" || parts[2] != fingerprint {
		return 0, invalidPage()
	}
	offset, err := strconv.Atoi(parts[1])
	if err != nil || offset < 0 || offset > size {
		return 0, invalidPage()
	}
	return offset, nil
}

func invalidPage() error {
	return bad(http.StatusBadRequest, "invalid", "Invalid page token value.")
}

func pageSlice[T any](items []T, offset, limit int, fingerprint string) ([]T, string) {
	if offset > len(items) {
		offset = len(items)
	}
	end := offset + limit
	next := ""
	if end < len(items) {
		next = encodePage(end, fingerprint)
	} else {
		end = len(items)
	}
	out := append([]T(nil), items[offset:end]...)
	if out == nil {
		out = []T{}
	}
	return out, next
}
