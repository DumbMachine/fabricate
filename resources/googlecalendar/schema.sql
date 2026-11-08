CREATE TABLE metadata (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE calendars (
  id TEXT PRIMARY KEY,
  summary TEXT NOT NULL,
  description TEXT NOT NULL,
  location TEXT NOT NULL,
  time_zone TEXT NOT NULL,
  access_role TEXT NOT NULL,
  primary_calendar INTEGER NOT NULL CHECK (primary_calendar IN (0, 1)),
  hidden INTEGER NOT NULL CHECK (hidden IN (0, 1)),
  selected INTEGER NOT NULL CHECK (selected IN (0, 1)),
  background_color TEXT NOT NULL,
  foreground_color TEXT NOT NULL,
  color_id TEXT NOT NULL,
  default_reminders TEXT NOT NULL,
  updated TEXT NOT NULL,
  etag INTEGER NOT NULL
);

CREATE TABLE events (
  calendar_id TEXT NOT NULL REFERENCES calendars(id),
  id TEXT NOT NULL,
  status TEXT NOT NULL,
  summary TEXT NOT NULL,
  description TEXT NOT NULL,
  location TEXT NOT NULL,
  start_json TEXT NOT NULL,
  end_json TEXT NOT NULL,
  created TEXT NOT NULL,
  updated TEXT NOT NULL,
  sequence INTEGER NOT NULL,
  ical_uid TEXT NOT NULL,
  etag INTEGER NOT NULL,
  creator_email TEXT NOT NULL,
  PRIMARY KEY (calendar_id, id)
);

CREATE INDEX events_calendar_updated ON events(calendar_id, updated, id);
