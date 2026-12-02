package zendesk

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func eachRow(ctx context.Context, db queryer, query string, visit func(scan func(...any) error) error, args ...any) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := visit(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

const (
	orgColumns     = `id, name, external_id, domain_names, details, notes, tags, organization_fields, created_at, updated_at`
	groupColumns   = `id, name, description, created_at, updated_at`
	userColumns    = `id, name, email, role, organization_id, default_group_id, phone, external_id, time_zone, locale, details, notes, tags, user_fields, suspended, created_at, updated_at`
	fieldColumns   = `id, type, title, description, position, active, options, created_at, updated_at`
	macroColumns   = `id, title, description, active, position, actions, created_at, updated_at`
	ticketColumns  = `id, subject, description, status, priority, type, requester_id, submitter_id, assignee_id, group_id, organization_id, external_id, via_channel, tags, custom_fields, due_at, created_at, updated_at`
	commentColumns = `id, ticket_id, author_id, body, public, via_channel, created_at`
)

func loadOrganizations(ctx context.Context, db queryer, where string, args ...any) ([]fixtureOrganization, error) {
	out := []fixtureOrganization{}
	err := eachRow(ctx, db, "SELECT "+orgColumns+" FROM organizations "+where, func(scan func(...any) error) error {
		var o fixtureOrganization
		var domains, tags, fields string
		if err := scan(&o.ID, &o.Name, &o.ExternalID, &domains, &o.Details, &o.Notes, &tags, &fields, &o.CreatedAt, &o.UpdatedAt); err != nil {
			return err
		}
		fromJSON(domains, &o.DomainNames)
		fromJSON(tags, &o.Tags)
		fromJSON(fields, &o.OrganizationFields)
		out = append(out, o)
		return nil
	}, args...)
	return out, err
}

func loadGroups(ctx context.Context, db queryer, where string, args ...any) ([]fixtureGroup, error) {
	out := []fixtureGroup{}
	err := eachRow(ctx, db, "SELECT "+groupColumns+" FROM groups "+where, func(scan func(...any) error) error {
		var g fixtureGroup
		if err := scan(&g.ID, &g.Name, &g.Description, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return err
		}
		out = append(out, g)
		return nil
	}, args...)
	return out, err
}

func loadUsers(ctx context.Context, db queryer, where string, args ...any) ([]fixtureUser, error) {
	out := []fixtureUser{}
	err := eachRow(ctx, db, "SELECT "+userColumns+" FROM users "+where, func(scan func(...any) error) error {
		var u fixtureUser
		var org, group sql.NullInt64
		var tags, fields string
		var suspended int
		if err := scan(&u.ID, &u.Name, &u.Email, &u.Role, &org, &group, &u.Phone, &u.ExternalID, &u.TimeZone, &u.Locale,
			&u.Details, &u.Notes, &tags, &fields, &suspended, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return err
		}
		u.OrganizationID, u.DefaultGroupID, u.Suspended = ptr(org), ptr(group), suspended != 0
		fromJSON(tags, &u.Tags)
		fromJSON(fields, &u.UserFields)
		out = append(out, u)
		return nil
	}, args...)
	return out, err
}

func loadTicketFields(ctx context.Context, db queryer, where string, args ...any) ([]fixtureTicketField, error) {
	out := []fixtureTicketField{}
	err := eachRow(ctx, db, "SELECT "+fieldColumns+" FROM ticket_fields "+where, func(scan func(...any) error) error {
		var f fixtureTicketField
		var active int
		var options string
		if err := scan(&f.ID, &f.Type, &f.Title, &f.Description, &f.Position, &active, &options, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return err
		}
		f.Inactive = active == 0
		fromJSON(options, &f.Options)
		out = append(out, f)
		return nil
	}, args...)
	return out, err
}

func loadMacros(ctx context.Context, db queryer, where string, args ...any) ([]fixtureMacro, error) {
	out := []fixtureMacro{}
	err := eachRow(ctx, db, "SELECT "+macroColumns+" FROM macros "+where, func(scan func(...any) error) error {
		var m fixtureMacro
		var active int
		var actions string
		if err := scan(&m.ID, &m.Title, &m.Description, &active, &m.Position, &actions, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return err
		}
		m.Inactive = active == 0
		fromJSON(actions, &m.Actions)
		if m.Actions == nil {
			m.Actions = []macroAction{}
		}
		out = append(out, m)
		return nil
	}, args...)
	return out, err
}

func loadTickets(ctx context.Context, db queryer, where string, args ...any) ([]fixtureTicket, error) {
	out := []fixtureTicket{}
	err := eachRow(ctx, db, "SELECT "+ticketColumns+" FROM tickets "+where, func(scan func(...any) error) error {
		var t fixtureTicket
		var assignee, group, org sql.NullInt64
		var tags, fields string
		if err := scan(&t.ID, &t.Subject, &t.Description, &t.Status, &t.Priority, &t.Type, &t.RequesterID, &t.SubmitterID,
			&assignee, &group, &org, &t.ExternalID, &t.Via, &tags, &fields, &t.DueAt, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return err
		}
		t.AssigneeID, t.GroupID, t.OrganizationID = ptr(assignee), ptr(group), ptr(org)
		fromJSON(tags, &t.Tags)
		fromJSON(fields, &t.CustomFields)
		out = append(out, t)
		return nil
	}, args...)
	return out, err
}

func loadComments(ctx context.Context, db queryer, where string, args ...any) ([]fixtureComment, error) {
	out := []fixtureComment{}
	err := eachRow(ctx, db, "SELECT "+commentColumns+" FROM comments "+where, func(scan func(...any) error) error {
		var c fixtureComment
		var public int
		if err := scan(&c.ID, &c.TicketID, &c.AuthorID, &c.Body, &public, &c.Via, &c.CreatedAt); err != nil {
			return err
		}
		c.Private = public == 0
		out = append(out, c)
		return nil
	}, args...)
	return out, err
}

func jsonText(value any, empty string) string {
	raw, err := json.Marshal(value)
	if err != nil || string(raw) == "null" {
		return empty
	}
	return string(raw)
}

func fromJSON(text string, out any) {
	if text == "" || text == "[]" || text == "{}" || text == "null" {
		return
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	_ = dec.Decode(out)
}

func nullable(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func ptr(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	v := value.Int64
	return &v
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func lower(value string) string { return strings.ToLower(strings.TrimSpace(value)) }
