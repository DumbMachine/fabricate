package github

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/resources/github/generated"
)

const (
	defaultPerPage    = 30
	maxPerPage        = 100
	defaultLabelColor = "ededed"
)

func clampPage(page *generated.Page, perPage *generated.PerPage) (int, int) {
	number := 1
	if page != nil && *page > 1 {
		number = *page
	}
	size := defaultPerPage
	if perPage != nil {
		switch {
		case *perPage < 1:
			size = defaultPerPage
		case *perPage > maxPerPage:
			size = maxPerPage
		default:
			size = *perPage
		}
	}
	return number, size
}

func normalizeState(value *generated.State, resource string) (string, error) {
	state := "open"
	if value != nil && strings.TrimSpace(string(*value)) != "" {
		state = string(*value)
	}
	switch state {
	case "open", "closed", "all":
		return state, nil
	default:
		return "", invalid(resource, "state", "invalid")
	}
}

func normalizeIssueSort(value *string) (string, error) {
	sortKey := "created"
	if value != nil && strings.TrimSpace(*value) != "" {
		sortKey = *value
	}
	switch sortKey {
	case "created", "updated", "comments":
		return sortKey, nil
	default:
		return "", invalid("Issue", "sort", "invalid")
	}
}

func normalizePullSort(value *string) (string, error) {
	sortKey := "created"
	if value != nil && strings.TrimSpace(*value) != "" {
		sortKey = *value
	}
	switch sortKey {
	case "created", "updated", "popularity", "long-running":
		return sortKey, nil
	default:
		return "", invalid("PullRequest", "sort", "invalid")
	}
}

func normalizeDirection(value *generated.Direction, fallback, resource string) (string, error) {
	direction := fallback
	if value != nil && strings.TrimSpace(string(*value)) != "" {
		direction = string(*value)
	}
	switch direction {
	case "asc", "desc":
		return direction, nil
	default:
		return "", invalid(resource, "direction", "invalid")
	}
}

func pullDirectionDefault(sortKey string) string {
	if sortKey == "created" {
		return "desc"
	}
	return "asc"
}

func filterIssues(rows []fixtureIssue, state, creator string, labelNames []string, since *time.Time, pullsOnly bool) []fixtureIssue {
	out := make([]fixtureIssue, 0, len(rows))
	for _, row := range rows {
		if pullsOnly && row.PullRequest == nil {
			continue
		}
		if state != "all" && row.State != state {
			continue
		}
		if creator != "" && !strings.EqualFold(row.User, creator) {
			continue
		}
		if len(labelNames) > 0 && !hasAllLabels(row.Labels, labelNames) {
			continue
		}
		if since != nil {
			updated, err := time.Parse(time.RFC3339, row.UpdatedAt)
			if err != nil || updated.Before(*since) {
				continue
			}
		}
		out = append(out, row)
	}
	return out
}

func filterPulls(rows []fixtureIssue, headOwner, head, base string, longRunning bool, now time.Time) []fixtureIssue {
	out := make([]fixtureIssue, 0, len(rows))
	for _, row := range rows {
		if row.PullRequest == nil {
			continue
		}
		if head != "" && !headMatches(headOwner, row.PullRequest.Head, head) {
			continue
		}
		if base != "" && row.PullRequest.Base != base {
			continue
		}
		if longRunning && !isLongRunning(row, now) {
			continue
		}
		out = append(out, row)
	}
	return out
}

func headMatches(owner, ref, filter string) bool {
	wantOwner, wantRef, ok := strings.Cut(filter, ":")
	if !ok || wantOwner == "" || wantRef == "" {
		return false
	}
	return strings.EqualFold(wantOwner, owner) && wantRef == ref
}

func isLongRunning(row fixtureIssue, now time.Time) bool {
	if row.State != "open" || row.PullRequest == nil {
		return false
	}
	created, err := time.Parse(time.RFC3339, row.CreatedAt)
	if err != nil {
		return false
	}
	updated, err := time.Parse(time.RFC3339, row.UpdatedAt)
	if err != nil {
		return false
	}
	cutoff := now.UTC().AddDate(0, -1, 0)
	return created.Before(cutoff) && !updated.Before(cutoff)
}

func sortIssues(rows []fixtureIssue, sortKey, direction string) {
	less := func(left, right fixtureIssue) bool {
		switch sortKey {
		case "updated":
			if left.UpdatedAt != right.UpdatedAt {
				return left.UpdatedAt < right.UpdatedAt
			}
		case "comments", "popularity":
			if left.Comments != right.Comments {
				return left.Comments < right.Comments
			}
		default:
			if left.CreatedAt != right.CreatedAt {
				return left.CreatedAt < right.CreatedAt
			}
		}
		return left.ID < right.ID
	}
	sort.Slice(rows, func(i, j int) bool {
		if direction == "desc" {
			return less(rows[j], rows[i])
		}
		return less(rows[i], rows[j])
	})
}

func paginate[T any](rows []T, page, perPage int) []T {
	if page < 1 {
		page = 1
	}
	start := (page - 1) * perPage
	if start >= len(rows) {
		return []T{}
	}
	end := start + perPage
	if end > len(rows) {
		end = len(rows)
	}
	out := make([]T, end-start)
	copy(out, rows[start:end])
	return out
}

func linkHeader(path string, query url.Values, page, perPage, total int) string {
	if total <= 0 {
		return ""
	}
	last := (total + perPage - 1) / perPage
	if last <= 1 && page <= 1 {
		return ""
	}
	build := func(number int) string {
		values := url.Values{}
		for key, items := range query {
			values[key] = append([]string(nil), items...)
		}
		values.Set("page", strconv.Itoa(number))
		values.Set("per_page", strconv.Itoa(perPage))
		return "https://api.github.com" + path + "?" + values.Encode()
	}
	var parts []string
	add := func(rel string, number int) {
		parts = append(parts, "<"+build(number)+`>; rel="`+rel+`"`)
	}
	if page < last {
		add("next", page+1)
	}
	if page != last {
		add("last", last)
	}
	if page > 1 {
		add("prev", page-1)
		add("first", 1)
	}
	return strings.Join(parts, ", ")
}

func splitLabels(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func hasAllLabels(have, want []string) bool {
	for _, name := range want {
		found := false
		for _, got := range have {
			if strings.EqualFold(got, name) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func parseSince(value string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, nil
	}
	return time.Parse(time.RFC3339Nano, value)
}

func resolveHead(owner, head string) (string, bool) {
	head = strings.TrimSpace(head)
	if head == "" {
		return "", false
	}
	if user, ref, ok := strings.Cut(head, ":"); ok {
		if !strings.EqualFold(user, owner) || strings.TrimSpace(ref) == "" {
			return "", false
		}
		return ref, true
	}
	return head, true
}

func branchByName(branches []branchRow, name string) (branchRow, bool) {
	for _, branch := range branches {
		if branch.Name == name {
			return branch, true
		}
	}
	return branchRow{}, false
}
