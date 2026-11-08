package googlecalendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type sqlConn interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func loadViewer(ctx context.Context, conn sqlConn) (fixtureUser, error) {
	var user fixtureUser
	if err := conn.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key = 'email'`).Scan(&user.Email); err != nil {
		return fixtureUser{}, err
	}
	if err := conn.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key = 'displayName'`).Scan(&user.DisplayName); err != nil {
		return fixtureUser{}, err
	}
	return user, nil
}

func loadCalendars(ctx context.Context, conn sqlConn) ([]fixtureCalendar, error) {
	rows, err := conn.QueryContext(ctx, `SELECT id, summary, description, location, time_zone, access_role,
		primary_calendar, hidden, selected, background_color, foreground_color, color_id, default_reminders, updated, etag
		FROM calendars ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var calendars []fixtureCalendar
	for rows.Next() {
		calendar, err := scanCalendar(rows)
		if err != nil {
			return nil, err
		}
		calendars = append(calendars, calendar)
	}
	return calendars, rows.Err()
}

func loadCalendar(ctx context.Context, conn sqlConn, id string) (fixtureCalendar, error) {
	row := conn.QueryRowContext(ctx, `SELECT id, summary, description, location, time_zone, access_role,
		primary_calendar, hidden, selected, background_color, foreground_color, color_id, default_reminders, updated, etag
		FROM calendars WHERE id = ?`, id)
	return scanCalendar(row)
}

func loadAllEvents(ctx context.Context, conn sqlConn) ([]fixtureEvent, error) {
	rows, err := conn.QueryContext(ctx, `SELECT calendar_id, id, status, summary, description, location, start_json, end_json,
		created, updated, sequence, ical_uid, etag, creator_email
		FROM events ORDER BY calendar_id, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEvents(rows)
}

func loadEvents(ctx context.Context, conn sqlConn, calendarID string) ([]fixtureEvent, error) {
	rows, err := conn.QueryContext(ctx, `SELECT calendar_id, id, status, summary, description, location, start_json, end_json,
		created, updated, sequence, ical_uid, etag, creator_email
		FROM events WHERE calendar_id = ? ORDER BY id`, calendarID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEvents(rows)
}

func loadEvent(ctx context.Context, conn sqlConn, calendarID, eventID string) (fixtureEvent, error) {
	row := conn.QueryRowContext(ctx, `SELECT calendar_id, id, status, summary, description, location, start_json, end_json,
		created, updated, sequence, ical_uid, etag, creator_email
		FROM events WHERE calendar_id = ? AND id = ?`, calendarID, eventID)
	return scanEvent(row)
}

func insertCalendar(ctx context.Context, conn sqlConn, calendar fixtureCalendar) error {
	reminders, err := json.Marshal(nonNilReminders(calendar.DefaultReminders))
	if err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO calendars(
		id, summary, description, location, time_zone, access_role, primary_calendar, hidden, selected,
		background_color, foreground_color, color_id, default_reminders, updated, etag)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		calendar.ID, calendar.Summary, calendar.Description, calendar.Location, calendar.TimeZone, calendar.AccessRole,
		boolInt(calendar.Primary), boolInt(calendar.Hidden), boolInt(calendar.Selected),
		calendar.BackgroundColor, calendar.ForegroundColor, calendar.ColorID, string(reminders), calendar.Updated, calendar.Etag)
	return err
}

func insertEvent(ctx context.Context, conn sqlConn, event fixtureEvent) error {
	start, end, err := marshalWhen(event.Start, event.End)
	if err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO events(
		calendar_id, id, status, summary, description, location, start_json, end_json,
		created, updated, sequence, ical_uid, etag, creator_email)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		event.CalendarID, event.ID, event.Status, event.Summary, event.Description, event.Location, start, end,
		event.Created, event.Updated, event.Sequence, event.ICalUID, event.Etag, event.CreatorEmail)
	return err
}

func updateEvent(ctx context.Context, conn sqlConn, event fixtureEvent) error {
	start, end, err := marshalWhen(event.Start, event.End)
	if err != nil {
		return err
	}
	result, err := conn.ExecContext(ctx, `UPDATE events SET status = ?, summary = ?, description = ?, location = ?,
		start_json = ?, end_json = ?, updated = ?, sequence = ?, ical_uid = ?, etag = ?
		WHERE calendar_id = ? AND id = ?`,
		event.Status, event.Summary, event.Description, event.Location, start, end,
		event.Updated, event.Sequence, event.ICalUID, event.Etag, event.CalendarID, event.ID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func touchCalendar(ctx context.Context, conn sqlConn, id, updated string) error {
	_, err := conn.ExecContext(ctx, `UPDATE calendars SET etag = etag + 1, updated = ? WHERE id = ?`, updated, id)
	return err
}

func eventExists(ctx context.Context, conn sqlConn, calendarID, eventID string) (bool, error) {
	var one int
	err := conn.QueryRowContext(ctx, `SELECT 1 FROM events WHERE calendar_id = ? AND id = ?`, calendarID, eventID).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanCalendar(row scanner) (fixtureCalendar, error) {
	var calendar fixtureCalendar
	var primary, hidden, selected int
	var reminders string
	if err := row.Scan(&calendar.ID, &calendar.Summary, &calendar.Description, &calendar.Location, &calendar.TimeZone,
		&calendar.AccessRole, &primary, &hidden, &selected, &calendar.BackgroundColor, &calendar.ForegroundColor,
		&calendar.ColorID, &reminders, &calendar.Updated, &calendar.Etag); err != nil {
		return fixtureCalendar{}, err
	}
	calendar.Primary = primary == 1
	calendar.Hidden = hidden == 1
	calendar.Selected = selected == 1
	if err := json.Unmarshal([]byte(reminders), &calendar.DefaultReminders); err != nil {
		return fixtureCalendar{}, fmt.Errorf("calendar %s reminders: %w", calendar.ID, err)
	}
	if calendar.DefaultReminders == nil {
		calendar.DefaultReminders = []fixtureReminder{}
	}
	return calendar, nil
}

func scanEvents(rows *sql.Rows) ([]fixtureEvent, error) {
	var events []fixtureEvent
	for rows.Next() {
		event, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func scanEvent(row scanner) (fixtureEvent, error) {
	var event fixtureEvent
	var start, end string
	if err := row.Scan(&event.CalendarID, &event.ID, &event.Status, &event.Summary, &event.Description, &event.Location,
		&start, &end, &event.Created, &event.Updated, &event.Sequence, &event.ICalUID, &event.Etag, &event.CreatorEmail); err != nil {
		return fixtureEvent{}, err
	}
	if err := json.Unmarshal([]byte(start), &event.Start); err != nil {
		return fixtureEvent{}, fmt.Errorf("event %s start: %w", event.ID, err)
	}
	if err := json.Unmarshal([]byte(end), &event.End); err != nil {
		return fixtureEvent{}, fmt.Errorf("event %s end: %w", event.ID, err)
	}
	return event, nil
}

func marshalWhen(start, end fixtureWhen) (string, string, error) {
	startJSON, err := json.Marshal(start)
	if err != nil {
		return "", "", err
	}
	endJSON, err := json.Marshal(end)
	if err != nil {
		return "", "", err
	}
	return string(startJSON), string(endJSON), nil
}

func nonNilReminders(reminders []fixtureReminder) []fixtureReminder {
	if reminders == nil {
		return []fixtureReminder{}
	}
	return reminders
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
