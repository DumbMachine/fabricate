CREATE TABLE metadata (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE sequences (
  name TEXT PRIMARY KEY,
  value INTEGER NOT NULL
);

CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  login TEXT NOT NULL UNIQUE,
  type TEXT NOT NULL,
  site_admin INTEGER NOT NULL CHECK (site_admin IN (0, 1)),
  name TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE organizations (
  id INTEGER PRIMARY KEY,
  login TEXT NOT NULL UNIQUE
);

CREATE TABLE repositories (
  id INTEGER PRIMARY KEY,
  owner TEXT NOT NULL,
  name TEXT NOT NULL,
  description TEXT NOT NULL,
  private INTEGER NOT NULL CHECK (private IN (0, 1)),
  default_branch TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  pushed_at TEXT NOT NULL,
  UNIQUE (owner, name)
);

CREATE TABLE branches (
  repository_id INTEGER NOT NULL REFERENCES repositories(id),
  name TEXT NOT NULL,
  sha TEXT NOT NULL,
  protected INTEGER NOT NULL CHECK (protected IN (0, 1)),
  PRIMARY KEY (repository_id, name)
);

CREATE TABLE labels (
  id INTEGER PRIMARY KEY,
  repository_id INTEGER NOT NULL REFERENCES repositories(id),
  name TEXT NOT NULL,
  color TEXT NOT NULL,
  is_default INTEGER NOT NULL CHECK (is_default IN (0, 1)),
  description TEXT,
  UNIQUE (repository_id, name)
);

CREATE TABLE issues (
  id INTEGER PRIMARY KEY,
  repository_id INTEGER NOT NULL REFERENCES repositories(id),
  number INTEGER NOT NULL,
  title TEXT NOT NULL,
  body TEXT,
  state TEXT NOT NULL,
  state_reason TEXT,
  locked INTEGER NOT NULL CHECK (locked IN (0, 1)),
  comments INTEGER NOT NULL,
  author_association TEXT NOT NULL,
  user_login TEXT NOT NULL,
  labels TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  closed_at TEXT,
  pull_request TEXT,
  UNIQUE (repository_id, number)
);

CREATE INDEX issues_repo ON issues(repository_id, number);
CREATE INDEX labels_repo ON labels(repository_id, name);
