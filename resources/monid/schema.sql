CREATE TABLE metadata (
  key TEXT PRIMARY KEY,
  body TEXT NOT NULL
);

CREATE TABLE activities (
  id TEXT PRIMARY KEY,
  body TEXT NOT NULL
);

CREATE TABLE categories (
  id TEXT PRIMARY KEY,
  body TEXT NOT NULL
);

CREATE TABLE endpoints (
  provider TEXT NOT NULL,
  endpoint TEXT NOT NULL,
  body TEXT NOT NULL,
  PRIMARY KEY (provider, endpoint)
);

CREATE TABLE results (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  endpoint TEXT NOT NULL,
  body TEXT NOT NULL
);

CREATE TABLE runs (
  id TEXT PRIMARY KEY,
  created_at TEXT NOT NULL,
  body TEXT NOT NULL
);
