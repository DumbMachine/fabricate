package zendesk

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// This file implements the subset of the Zendesk Support search language
// that agents use: `type:`, property filters with `:` `<` `>` `<=` `>=`,
// `-` negation, quoted phrases, `*` prefix wildcards, relative and absolute
// dates, `none`, `me`, and free text over subject, description and comments.
// Reference: https://support.zendesk.com/hc/en-us/articles/4408886879258

type term struct {
	negate bool
	key    string // empty for free text
	op     string // ":", "<", ">", "<=", ">="
	value  string
	phrase bool
}

type parsedQuery struct {
	types []string
	terms []term
}

func parseQuery(query string) (parsedQuery, error) {
	var out parsedQuery
	tokens, err := tokenize(query)
	if err != nil {
		return out, err
	}
	for _, t := range tokens {
		if t.key == "type" && t.op == ":" && !t.negate {
			kind := strings.ToLower(t.value)
			if kind != "ticket" && kind != "user" && kind != "organization" && kind != "group" {
				return out, fmt.Errorf("unsupported search type %q", t.value)
			}
			out.types = append(out.types, kind)
			continue
		}
		out.terms = append(out.terms, t)
	}
	if len(out.types) == 0 && len(out.terms) == 0 {
		return out, fmt.Errorf("query is empty")
	}
	return out, nil
}

func tokenize(query string) ([]term, error) {
	var out []term
	runes := []rune(strings.TrimSpace(query))
	i := 0
	readValue := func() (string, bool, error) {
		if i < len(runes) && runes[i] == '"' {
			end := i + 1
			for end < len(runes) && runes[end] != '"' {
				end++
			}
			if end >= len(runes) {
				return "", false, fmt.Errorf("unterminated quote in query")
			}
			value := string(runes[i+1 : end])
			i = end + 1
			return value, true, nil
		}
		start := i
		for i < len(runes) && !unicode.IsSpace(runes[i]) {
			i++
		}
		return string(runes[start:i]), false, nil
	}
	for i < len(runes) {
		if unicode.IsSpace(runes[i]) {
			i++
			continue
		}
		var t term
		if runes[i] == '-' {
			t.negate = true
			i++
		}
		if i < len(runes) && runes[i] == '"' {
			value, _, err := readValue()
			if err != nil {
				return nil, err
			}
			t.value, t.phrase = value, true
			out = append(out, t)
			continue
		}
		start := i
		for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_') {
			i++
		}
		key := string(runes[start:i])
		op := ""
		for _, candidate := range []string{"<=", ">=", ":", "<", ">"} {
			if strings.HasPrefix(string(runes[i:]), candidate) && key != "" {
				op = candidate
				break
			}
		}
		if op == "" {
			i = start
			value, _, err := readValue()
			if err != nil {
				return nil, err
			}
			t.value = value
			out = append(out, t)
			continue
		}
		i += len(op)
		value, phrase, err := readValue()
		if err != nil {
			return nil, err
		}
		t.key, t.op, t.value, t.phrase = strings.ToLower(key), op, value, phrase
		out = append(out, t)
	}
	return out, nil
}

// ---------------------------------------------------------------- index

type searchIndex struct {
	current  int64
	users    map[int64]*fixtureUser
	orgs     map[int64]*fixtureOrganization
	groups   map[int64]*fixtureGroup
	tickets  []*fixtureTicket
	comments map[int64]string
	userList []*fixtureUser
	orgList  []*fixtureOrganization
	groupLst []*fixtureGroup
}

func (s *server) index(ctx context.Context) (*searchIndex, error) {
	idx := &searchIndex{users: map[int64]*fixtureUser{}, orgs: map[int64]*fixtureOrganization{}, groups: map[int64]*fixtureGroup{}, comments: map[int64]string{}}
	var err error
	if idx.current, err = s.currentUserID(ctx); err != nil {
		return nil, err
	}
	users, err := loadUsers(ctx, s.db, "ORDER BY id")
	if err != nil {
		return nil, err
	}
	for i := range users {
		idx.users[users[i].ID] = &users[i]
		idx.userList = append(idx.userList, &users[i])
	}
	orgs, err := loadOrganizations(ctx, s.db, "ORDER BY id")
	if err != nil {
		return nil, err
	}
	for i := range orgs {
		idx.orgs[orgs[i].ID] = &orgs[i]
		idx.orgList = append(idx.orgList, &orgs[i])
	}
	groups, err := loadGroups(ctx, s.db, "ORDER BY id")
	if err != nil {
		return nil, err
	}
	for i := range groups {
		idx.groups[groups[i].ID] = &groups[i]
		idx.groupLst = append(idx.groupLst, &groups[i])
	}
	tickets, err := loadTickets(ctx, s.db, "ORDER BY id")
	if err != nil {
		return nil, err
	}
	for i := range tickets {
		idx.tickets = append(idx.tickets, &tickets[i])
	}
	err = eachRow(ctx, s.db, "SELECT ticket_id, group_concat(body, char(10)) FROM comments GROUP BY ticket_id", func(scan func(...any) error) error {
		var id int64
		var text string
		if err := scan(&id, &text); err != nil {
			return err
		}
		idx.comments[id] = text
		return nil
	})
	return idx, err
}

type hit struct {
	kind    string
	score   int
	ticket  *fixtureTicket
	user    *fixtureUser
	org     *fixtureOrganization
	group   *fixtureGroup
	updated string
	created string
}

func (h hit) json(base string) map[string]any {
	var out map[string]any
	switch h.kind {
	case "ticket":
		out = ticketJSON(base, *h.ticket)
	case "user":
		out = userJSON(base, *h.user)
	case "organization":
		out = orgJSON(base, *h.org)
	case "group":
		out = groupJSON(base, *h.group)
	}
	out["result_type"] = h.kind
	return out
}

func (idx *searchIndex) run(q parsedQuery, now time.Time) []hit {
	allowed := func(kind string) bool {
		if len(q.types) == 0 {
			return true
		}
		for _, t := range q.types {
			if t == kind {
				return true
			}
		}
		return false
	}
	var hits []hit
	if allowed("ticket") {
		for _, t := range idx.tickets {
			if score, ok := idx.matchTicket(t, q.terms, now); ok {
				hits = append(hits, hit{kind: "ticket", score: score, ticket: t, updated: t.UpdatedAt, created: t.CreatedAt})
			}
		}
	}
	if allowed("user") {
		for _, u := range idx.userList {
			if score, ok := idx.matchUser(u, q.terms, now); ok {
				hits = append(hits, hit{kind: "user", score: score, user: u, updated: u.UpdatedAt, created: u.CreatedAt})
			}
		}
	}
	if allowed("organization") {
		for _, o := range idx.orgList {
			if score, ok := idx.matchOrg(o, q.terms, now); ok {
				hits = append(hits, hit{kind: "organization", score: score, org: o, updated: o.UpdatedAt, created: o.CreatedAt})
			}
		}
	}
	if allowed("group") {
		for _, g := range idx.groupLst {
			if score, ok := matchAll(q.terms, func(t term) (int, bool) {
				if t.key == "" {
					return textScore(t, g.Name, g.Description)
				}
				if t.key == "name" {
					return 1, textMatch(t, g.Name)
				}
				return 0, false
			}); ok {
				hits = append(hits, hit{kind: "group", score: score, group: g, updated: g.UpdatedAt, created: g.CreatedAt})
			}
		}
	}
	sortHits(hits, "", "")
	return hits
}

// matchAll requires every term; a negated term must not match.
func matchAll(terms []term, match func(term) (int, bool)) (int, bool) {
	total := 0
	for _, t := range terms {
		score, matched := match(t)
		if t.negate {
			if matched {
				return 0, false
			}
			continue
		}
		if !matched {
			return 0, false
		}
		total += score
	}
	return total, true
}

func (idx *searchIndex) matchTicket(t *fixtureTicket, terms []term, now time.Time) (int, bool) {
	return matchAll(terms, func(q term) (int, bool) {
		switch q.key {
		case "":
			return textScore(q, t.Subject+" "+t.Subject, t.Description, idx.comments[t.ID])
		case "status":
			return 1, ordinalMatch(q, ticketStatuses, t.Status)
		case "priority":
			return 1, ordinalMatch(q, ticketPriorities, t.Priority)
		case "ticket_type", "tickettype":
			return 1, equalsOrNone(q.value, t.Type)
		case "tags", "tag":
			return 1, tagMatch(q.value, t.Tags)
		case "subject":
			return 2, textMatch(q, t.Subject)
		case "description":
			return 1, textMatch(q, t.Description)
		case "comment":
			return 1, textMatch(q, idx.comments[t.ID])
		case "requester":
			return 1, idx.personMatch(q.value, &t.RequesterID)
		case "submitter":
			return 1, idx.personMatch(q.value, &t.SubmitterID)
		case "assignee":
			return 1, idx.personMatch(q.value, t.AssigneeID)
		case "commenter":
			return 1, false
		case "organization":
			return 1, idx.orgMatch(q.value, t.OrganizationID)
		case "group":
			return 1, idx.groupMatch(q.value, t.GroupID)
		case "via":
			via := t.Via
			if via == "" {
				via = "email"
			}
			return 1, strings.EqualFold(q.value, via)
		case "created":
			return 1, dateMatch(q, t.CreatedAt, now)
		case "updated":
			return 1, dateMatch(q, t.UpdatedAt, now)
		case "due_date":
			return 1, t.DueAt != "" && dateMatch(q, t.DueAt, now)
		case "external_id":
			return 1, strings.EqualFold(q.value, t.ExternalID)
		case "ticket_id", "id":
			return 1, numberMatch(q, t.ID)
		}
		if id, ok := strings.CutPrefix(q.key, "custom_field_"); ok {
			fieldID, _ := strconv.ParseInt(id, 10, 64)
			for _, f := range t.CustomFields {
				if f.ID == fieldID {
					return 1, valueMatch(q, f.Value)
				}
			}
			return 1, strings.EqualFold(q.value, "none")
		}
		return 0, false
	})
}

func (idx *searchIndex) matchUser(u *fixtureUser, terms []term, now time.Time) (int, bool) {
	return matchAll(terms, func(q term) (int, bool) {
		switch q.key {
		case "":
			return textScore(q, u.Name+" "+u.Name, u.Email, u.Notes, u.Details, u.Phone, u.ExternalID)
		case "name":
			return 2, textMatch(q, u.Name)
		case "email":
			return 2, emailMatch(q.value, u.Email)
		case "role":
			return 1, strings.EqualFold(q.value, u.Role) || (q.value == "end_user" && u.Role == "end-user")
		case "organization":
			return 1, idx.orgMatch(q.value, u.OrganizationID)
		case "tags", "tag":
			return 1, tagMatch(q.value, u.Tags)
		case "phone":
			return 1, strings.Contains(digits(u.Phone), digits(q.value)) && digits(q.value) != ""
		case "external_id":
			return 1, strings.EqualFold(q.value, u.ExternalID)
		case "notes":
			return 1, textMatch(q, u.Notes)
		case "details":
			return 1, textMatch(q, u.Details)
		case "created":
			return 1, dateMatch(q, u.CreatedAt, now)
		case "updated":
			return 1, dateMatch(q, u.UpdatedAt, now)
		}
		return 0, false
	})
}

func (idx *searchIndex) matchOrg(o *fixtureOrganization, terms []term, now time.Time) (int, bool) {
	return matchAll(terms, func(q term) (int, bool) {
		switch q.key {
		case "":
			return textScore(q, o.Name+" "+o.Name, o.Notes, o.Details, strings.Join(o.DomainNames, " "))
		case "name":
			return 2, textMatch(q, o.Name)
		case "tags", "tag":
			return 1, tagMatch(q.value, o.Tags)
		case "notes":
			return 1, textMatch(q, o.Notes)
		case "details":
			return 1, textMatch(q, o.Details)
		case "external_id":
			return 1, strings.EqualFold(q.value, o.ExternalID)
		case "created":
			return 1, dateMatch(q, o.CreatedAt, now)
		case "updated":
			return 1, dateMatch(q, o.UpdatedAt, now)
		}
		return 0, false
	})
}

// personMatch accepts `none`, `me`, a user id, an email, or a name.
func (idx *searchIndex) personMatch(value string, id *int64) bool {
	switch strings.ToLower(value) {
	case "none":
		return id == nil
	case "me":
		return id != nil && *id == idx.current
	}
	if id == nil {
		return false
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		return *id == n
	}
	user := idx.users[*id]
	if user == nil {
		return false
	}
	if strings.Contains(value, "@") || strings.HasSuffix(value, "*") {
		return emailMatch(value, user.Email)
	}
	return textMatch(term{value: value}, user.Name)
}

func (idx *searchIndex) orgMatch(value string, id *int64) bool {
	if strings.EqualFold(value, "none") {
		return id == nil
	}
	if id == nil {
		return false
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		return *id == n
	}
	org := idx.orgs[*id]
	return org != nil && textMatch(term{value: value}, org.Name)
}

func (idx *searchIndex) groupMatch(value string, id *int64) bool {
	if strings.EqualFold(value, "none") {
		return id == nil
	}
	if id == nil {
		return false
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		return *id == n
	}
	group := idx.groups[*id]
	return group != nil && textMatch(term{value: value}, group.Name)
}

// ---------------------------------------------------------------- matching

func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '@' && r != '.' && r != '_' && r != '-'
	})
}

func normalizeWord(w string) string { return strings.Trim(w, ".-_@") }

// textMatch: a phrase matches as a case-insensitive substring; a word
// matches whole words, or word prefixes when it ends in `*`.
func textMatch(q term, fields ...string) bool {
	score, ok := textScore(q, fields...)
	return ok && score > 0
}

func textScore(q term, fields ...string) (int, bool) {
	needle := strings.ToLower(strings.TrimSpace(q.value))
	if needle == "" {
		return 0, false
	}
	score := 0
	if q.phrase || strings.ContainsAny(needle, " ") {
		for _, field := range fields {
			score += strings.Count(strings.ToLower(field), needle)
		}
		return score, score > 0
	}
	prefix := strings.HasSuffix(needle, "*")
	needle = normalizeWord(strings.TrimSuffix(needle, "*"))
	for _, field := range fields {
		for _, w := range words(field) {
			w = normalizeWord(w)
			if sameWord(w, needle) || (prefix && strings.HasPrefix(w, needle)) {
				score++
				continue
			}
			// Compound tokens such as "card-4821" or "ref.ab12" also match
			// on their parts.
			for _, part := range strings.FieldsFunc(w, func(r rune) bool { return r == '-' || r == '.' || r == '_' || r == '@' }) {
				if sameWord(part, needle) || (prefix && strings.HasPrefix(part, needle)) {
					score++
					break
				}
			}
		}
	}
	return score, score > 0
}

func emailMatch(value, email string) bool {
	value, email = strings.ToLower(value), strings.ToLower(email)
	if strings.HasSuffix(value, "*") {
		return strings.HasPrefix(email, strings.TrimSuffix(value, "*"))
	}
	if strings.HasPrefix(value, "*") {
		return strings.HasSuffix(email, strings.TrimPrefix(value, "*"))
	}
	return email == value
}

func tagMatch(value string, tags []string) bool {
	if strings.EqualFold(value, "none") {
		return len(tags) == 0
	}
	value = strings.ToLower(value)
	prefix := strings.HasSuffix(value, "*")
	value = strings.TrimSuffix(value, "*")
	for _, tag := range tags {
		if tag == value || (prefix && strings.HasPrefix(tag, value)) {
			return true
		}
	}
	return false
}

func equalsOrNone(value, actual string) bool {
	if strings.EqualFold(value, "none") {
		return actual == ""
	}
	return strings.EqualFold(value, actual)
}

func ordinalMatch(q term, order map[string]int, actual string) bool {
	if q.op == ":" {
		return equalsOrNone(q.value, actual)
	}
	want, ok := order[strings.ToLower(q.value)]
	have, present := order[actual]
	if !ok || !present {
		return false
	}
	return compare(q.op, have-want)
}

func compare(op string, diff int) bool {
	switch op {
	case "<":
		return diff < 0
	case ">":
		return diff > 0
	case "<=":
		return diff <= 0
	case ">=":
		return diff >= 0
	}
	return diff == 0
}

func numberMatch(q term, actual int64) bool {
	n, err := strconv.ParseInt(q.value, 10, 64)
	if err != nil {
		return false
	}
	switch {
	case actual < n:
		return compare(q.op, -1)
	case actual > n:
		return compare(q.op, 1)
	}
	return compare(q.op, 0)
}

func valueMatch(q term, value any) bool {
	text := strings.ToLower(fmt.Sprint(value))
	if value == nil {
		text = ""
	}
	if strings.EqualFold(q.value, "none") {
		return text == ""
	}
	if q.op != ":" {
		a, errA := strconv.ParseFloat(text, 64)
		b, errB := strconv.ParseFloat(q.value, 64)
		if errA != nil || errB != nil {
			return false
		}
		switch {
		case a < b:
			return compare(q.op, -1)
		case a > b:
			return compare(q.op, 1)
		}
		return compare(q.op, 0)
	}
	want := strings.ToLower(q.value)
	if strings.HasSuffix(want, "*") {
		return strings.HasPrefix(text, strings.TrimSuffix(want, "*"))
	}
	return text == want
}

// dateMatch compares at the reference's precision: `created:2026-11-03`
// means that UTC day; `created>2days` is relative to the sandbox clock.
func dateMatch(q term, actual string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, actual)
	if err != nil {
		return false
	}
	start, end, ok := dateRange(q.value, now)
	if !ok {
		return false
	}
	switch q.op {
	case ":":
		return !at.Before(start) && at.Before(end)
	case "<":
		return at.Before(start)
	case "<=":
		return at.Before(end)
	case ">":
		return !at.Before(end)
	case ">=":
		return !at.Before(start)
	}
	return false
}

func dateRange(value string, now time.Time) (time.Time, time.Time, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if t, err := time.Parse(time.RFC3339, strings.ToUpper(value)); err == nil {
		return t, t.Add(time.Second), true
	}
	if t, err := time.Parse("2006-01-02", value); err == nil {
		return t, t.AddDate(0, 0, 1), true
	}
	units := []struct {
		suffix string
		apply  func(int) time.Time
	}{
		{"minutes", func(n int) time.Time { return now.Add(-time.Duration(n) * time.Minute) }},
		{"hours", func(n int) time.Time { return now.Add(-time.Duration(n) * time.Hour) }},
		{"days", func(n int) time.Time { return now.AddDate(0, 0, -n) }},
		{"weeks", func(n int) time.Time { return now.AddDate(0, 0, -7*n) }},
		{"months", func(n int) time.Time { return now.AddDate(0, -n, 0) }},
		{"years", func(n int) time.Time { return now.AddDate(-n, 0, 0) }},
	}
	for _, unit := range units {
		for _, suffix := range []string{unit.suffix, strings.TrimSuffix(unit.suffix, "s")} {
			if number, ok := strings.CutSuffix(value, suffix); ok {
				if n, err := strconv.Atoi(number); err == nil {
					// `created>2days` means newer than two days ago: the
					// point acts as an instant.
					t := unit.apply(n)
					return t, t, true
				}
			}
		}
	}
	return time.Time{}, time.Time{}, false
}

func digits(s string) string {
	var out strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// sortHits orders by relevance (score, then most recently updated) unless a
// sort_by is given.
func sortHits(hits []hit, by, order string) {
	desc := order != "asc"
	key := func(h hit) string {
		switch by {
		case "created_at":
			return h.created
		case "updated_at":
			return h.updated
		case "status":
			if h.ticket != nil {
				return fmt.Sprintf("%d", ticketStatuses[h.ticket.Status])
			}
		case "priority":
			if h.ticket != nil {
				return fmt.Sprintf("%d", ticketPriorities[h.ticket.Priority])
			}
		case "ticket_type":
			if h.ticket != nil {
				return h.ticket.Type
			}
		}
		return ""
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if by != "" {
			a, b := key(hits[i]), key(hits[j])
			if a != b {
				if desc {
					return a > b
				}
				return a < b
			}
			return hits[i].updated > hits[j].updated
		}
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].updated > hits[j].updated
	})
}

// sameWord matches whole words with light stemming, as Zendesk search does:
// singular and plural forms (refund, refunds; fee, fees; charge, charges)
// match each other.
func sameWord(a, b string) bool {
	if a == b {
		return true
	}
	return stem(a) == stem(b) && len(stem(a)) > 2
}

func stem(w string) string {
	switch {
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "es") && len(w) > 4 && strings.ContainsAny(w[len(w)-3:len(w)-2], "sxz"):
		return w[:len(w)-2]
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && len(w) > 3:
		return w[:len(w)-1]
	}
	return w
}
