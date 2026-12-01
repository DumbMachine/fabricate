CREATE TABLE metadata (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE organizations (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  external_id TEXT NOT NULL DEFAULT '',
  domain_names TEXT NOT NULL DEFAULT '[]',
  details TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '[]',
  organization_fields TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE groups (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT NOT NULL,
  role TEXT NOT NULL,
  organization_id INTEGER,
  default_group_id INTEGER,
  phone TEXT NOT NULL DEFAULT '',
  external_id TEXT NOT NULL DEFAULT '',
  time_zone TEXT NOT NULL DEFAULT '',
  locale TEXT NOT NULL DEFAULT '',
  details TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '[]',
  user_fields TEXT NOT NULL DEFAULT '{}',
  suspended INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX users_email ON users(lower(email));

CREATE TABLE ticket_fields (
  id INTEGER PRIMARY KEY,
  type TEXT NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  position INTEGER NOT NULL DEFAULT 0,
  active INTEGER NOT NULL DEFAULT 1,
  options TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE macros (
  id INTEGER PRIMARY KEY,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  active INTEGER NOT NULL DEFAULT 1,
  position INTEGER NOT NULL DEFAULT 0,
  actions TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE tickets (
  id INTEGER PRIMARY KEY,
  subject TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  priority TEXT NOT NULL DEFAULT '',
  type TEXT NOT NULL DEFAULT '',
  requester_id INTEGER NOT NULL,
  submitter_id INTEGER NOT NULL,
  assignee_id INTEGER,
  group_id INTEGER,
  organization_id INTEGER,
  external_id TEXT NOT NULL DEFAULT '',
  via_channel TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '[]',
  custom_fields TEXT NOT NULL DEFAULT '[]',
  due_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  FOREIGN KEY (requester_id) REFERENCES users(id)
);
CREATE INDEX tickets_requester ON tickets(requester_id);
CREATE INDEX tickets_status ON tickets(status, updated_at);

CREATE TABLE comments (
  id INTEGER PRIMARY KEY,
  ticket_id INTEGER NOT NULL,
  author_id INTEGER NOT NULL,
  body TEXT NOT NULL,
  public INTEGER NOT NULL DEFAULT 1,
  via_channel TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  FOREIGN KEY (ticket_id) REFERENCES tickets(id)
);
CREATE INDEX comments_ticket ON comments(ticket_id, created_at, id);

-- Help Center rows keep their scenario JSON.
CREATE TABLE hc_categories (id INTEGER PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE hc_sections (id INTEGER PRIMARY KEY, category_id INTEGER NOT NULL, body TEXT NOT NULL);
CREATE TABLE hc_articles (id INTEGER PRIMARY KEY, section_id INTEGER NOT NULL, body TEXT NOT NULL);
