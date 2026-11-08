package googlecalendar

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"time"

	"github.com/dumbmachine/fabricate/resources/googlecalendar/generated"
)

const (
	stampLayout       = "2006-01-02T15:04:05.000Z"
	eventKind         = "calendar#event"
	eventsKind        = "calendar#events"
	calendarKind      = "calendar#calendar"
	calendarListKind  = "calendar#calendarList"
	calendarEntryKind = "calendar#calendarListEntry"
	defaultEventType  = "default"
)

func formatStamp(value time.Time) string {
	return value.UTC().Format(stampLayout)
}

func quoteEtag(value int64) string {
	return `"` + strconv.FormatInt(value, 10) + `"`
}

func eventHTMLLink(eventID, calendarID string) string {
	payload := eventID + " " + calendarID
	return "https://www.google.com/calendar/event?eid=" + base64.RawURLEncoding.EncodeToString([]byte(payload))
}

func renderEvent(event fixtureEvent, calendar fixtureCalendar, viewer fixtureUser, display *time.Location) generated.Event {
	kind := eventKind
	etag := quoteEtag(event.Etag)
	status := generated.EventStatus(event.Status)
	link := eventHTMLLink(event.ID, calendar.ID)
	sequence := event.Sequence
	eventType := defaultEventType
	useDefault := true
	creatorSelf := event.CreatorEmail == viewer.Email
	creator := generated.EventPerson{Email: strPtr(event.CreatorEmail), Self: boolPtr(creatorSelf)}
	if creatorSelf {
		creator.DisplayName = strPtr(viewer.DisplayName)
	}
	organizerSelf := calendar.AccessRole == "owner"
	organizer := generated.EventPerson{
		Email:       strPtr(calendar.ID),
		DisplayName: strPtr(organizerDisplayName(calendar, viewer)),
		Self:        boolPtr(organizerSelf),
	}
	start := renderWhen(event.Start, display)
	end := renderWhen(event.End, display)
	return generated.Event{
		Kind:        &kind,
		Etag:        &etag,
		Id:          strPtr(event.ID),
		Status:      &status,
		HtmlLink:    &link,
		Created:     strPtr(event.Created),
		Updated:     strPtr(event.Updated),
		Summary:     strPtr(event.Summary),
		Description: strPtr(event.Description),
		Location:    strPtr(event.Location),
		Creator:     &creator,
		Organizer:   &organizer,
		Start:       &start,
		End:         &end,
		ICalUID:     strPtr(event.ICalUID),
		Sequence:    &sequence,
		Reminders:   &generated.EventReminders{UseDefault: &useDefault},
		EventType:   &eventType,
	}
}

func organizerDisplayName(calendar fixtureCalendar, viewer fixtureUser) string {
	if calendar.Primary {
		return viewer.DisplayName
	}
	return calendar.Summary
}

func renderWhen(when fixtureWhen, display *time.Location) generated.EventDateTime {
	if when.Date != "" {
		return generated.EventDateTime{Date: strPtr(when.Date)}
	}
	value := when.DateTime
	zone := when.TimeZone
	if display != nil {
		if instant, err := whenInstant(when, time.UTC); err == nil {
			value = instant.In(display).Format(time.RFC3339)
			zone = display.String()
		}
	}
	out := generated.EventDateTime{DateTime: strPtr(value)}
	if zone != "" {
		out.TimeZone = strPtr(zone)
	}
	return out
}

func renderEventList(calendar fixtureCalendar, items []generated.Event, next string) generated.Events {
	kind := eventsKind
	etag := quoteEtag(calendar.Etag)
	role := generated.EventsAccessRole(calendar.AccessRole)
	if items == nil {
		items = []generated.Event{}
	}
	out := generated.Events{
		Kind:             &kind,
		Etag:             &etag,
		Summary:          strPtr(calendar.Summary),
		Description:      strPtr(calendar.Description),
		Updated:          strPtr(calendar.Updated),
		TimeZone:         strPtr(calendar.TimeZone),
		AccessRole:       &role,
		DefaultReminders: renderReminders(calendar.DefaultReminders),
		Items:            &items,
	}
	if next != "" {
		out.NextPageToken = strPtr(next)
	}
	return out
}

func renderCalendar(calendar fixtureCalendar, viewerEmail string) generated.Calendar {
	kind := calendarKind
	etag := quoteEtag(calendar.Etag)
	out := generated.Calendar{
		Kind:        &kind,
		Etag:        &etag,
		Id:          strPtr(calendar.ID),
		Summary:     strPtr(calendar.Summary),
		Description: strPtr(calendar.Description),
		Location:    strPtr(calendar.Location),
		TimeZone:    strPtr(calendar.TimeZone),
	}
	if !calendar.Primary && calendar.AccessRole == "owner" {
		out.DataOwner = strPtr(viewerEmail)
	}
	return out
}

func renderCalendarList(etag int64, items []generated.CalendarListEntry, next string) generated.CalendarList {
	kind := calendarListKind
	value := quoteEtag(etag)
	if items == nil {
		items = []generated.CalendarListEntry{}
	}
	out := generated.CalendarList{Kind: &kind, Etag: &value, Items: &items}
	if next != "" {
		out.NextPageToken = strPtr(next)
	}
	return out
}

func renderCalendarEntry(calendar fixtureCalendar) generated.CalendarListEntry {
	kind := calendarEntryKind
	etag := quoteEtag(calendar.Etag)
	role := generated.CalendarListEntryAccessRole(calendar.AccessRole)
	entry := generated.CalendarListEntry{
		Kind:             &kind,
		Etag:             &etag,
		Id:               strPtr(calendar.ID),
		Summary:          strPtr(calendar.Summary),
		Description:      strPtr(calendar.Description),
		Location:         strPtr(calendar.Location),
		TimeZone:         strPtr(calendar.TimeZone),
		ColorId:          strPtr(calendar.ColorID),
		BackgroundColor:  strPtr(calendar.BackgroundColor),
		ForegroundColor:  strPtr(calendar.ForegroundColor),
		Selected:         boolPtr(calendar.Selected),
		AccessRole:       &role,
		DefaultReminders: renderReminders(calendar.DefaultReminders),
	}
	if calendar.Primary {
		entry.Primary = boolPtr(true)
	}
	if calendar.Hidden {
		entry.Hidden = boolPtr(true)
	}
	return entry
}

func renderReminders(reminders []fixtureReminder) *[]generated.EventReminder {
	out := make([]generated.EventReminder, len(reminders))
	for i, reminder := range reminders {
		method := generated.EventReminderMethod(reminder.Method)
		minutes := reminder.Minutes
		out[i] = generated.EventReminder{Method: &method, Minutes: &minutes}
	}
	return &out
}

func normalizeWhen(in *generated.EventDateTime, missing string) (fixtureWhen, error) {
	if in == nil || (str(in.Date) == "" && str(in.DateTime) == "") {
		return fixtureWhen{}, bad(http.StatusBadRequest, "required", missing)
	}
	when := fixtureWhen{Date: str(in.Date), DateTime: str(in.DateTime), TimeZone: str(in.TimeZone)}
	if when.Date != "" && when.DateTime != "" {
		return fixtureWhen{}, bad(http.StatusBadRequest, "invalid", "Start and end time must either both be date or both be dateTime.")
	}
	if err := validateWhen(when); err != nil {
		if when.TimeZone != "" {
			if _, locErr := time.LoadLocation(when.TimeZone); locErr != nil {
				return fixtureWhen{}, bad(http.StatusBadRequest, "invalid", "Invalid time zone definition for start or end time.")
			}
		}
		return fixtureWhen{}, bad(http.StatusBadRequest, "invalid", "Invalid start or end time.")
	}
	return when, nil
}

func mergeWhen(current fixtureWhen, patch *generated.EventDateTime) (fixtureWhen, bool, error) {
	if patch == nil {
		return current, false, nil
	}
	date, dateTime, zone := str(patch.Date), str(patch.DateTime), str(patch.TimeZone)
	if date == "" && dateTime == "" && zone == "" {
		return current, false, nil
	}
	if date == "" && dateTime == "" {
		next := current
		next.TimeZone = zone
		if _, err := time.LoadLocation(zone); err != nil {
			return fixtureWhen{}, false, bad(http.StatusBadRequest, "invalid", "Invalid time zone definition for start or end time.")
		}
		return next, next != current, nil
	}
	next, err := normalizeWhen(patch, "Invalid start or end time.")
	if err != nil {
		return fixtureWhen{}, false, err
	}
	return next, next != current, nil
}

func ensureSpan(start, end fixtureWhen, zone string) error {
	if start.Date == "" && start.DateTime == "" {
		return bad(http.StatusBadRequest, "required", "Missing start time.")
	}
	if end.Date == "" && end.DateTime == "" {
		return bad(http.StatusBadRequest, "required", "Missing end time.")
	}
	if (start.Date != "") != (end.Date != "") {
		return bad(http.StatusBadRequest, "invalid", "Start and end time must either both be date or both be dateTime.")
	}
	if err := validateWhen(start); err != nil || validateWhen(end) != nil {
		return bad(http.StatusBadRequest, "invalid", "Invalid start or end time.")
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return err
	}
	startAt, err := whenInstant(start, loc)
	if err != nil {
		return bad(http.StatusBadRequest, "invalid", "Invalid start or end time.")
	}
	endAt, err := whenInstant(end, loc)
	if err != nil {
		return bad(http.StatusBadRequest, "invalid", "Invalid start or end time.")
	}
	if !endAt.After(startAt) {
		return bad(http.StatusBadRequest, "timeRangeEmpty", "The specified time range is empty.")
	}
	return nil
}

func strPtr(value string) *string { return &value }

func boolPtr(value bool) *bool { return &value }

func str(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
