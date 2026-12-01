CREATE TABLE objects (
  object_type TEXT NOT NULL,
  id TEXT NOT NULL,
  properties TEXT NOT NULL,
  archived INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (object_type, id)
);

CREATE INDEX objects_type ON objects(object_type, id);

-- One row per associated pair, as declared or created; reads match either end.
CREATE TABLE associations (
  from_type TEXT NOT NULL,
  from_id TEXT NOT NULL,
  to_type TEXT NOT NULL,
  to_id TEXT NOT NULL,
  PRIMARY KEY (from_type, from_id, to_type, to_id)
);

CREATE TABLE owners (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL,
  first_name TEXT NOT NULL,
  last_name TEXT NOT NULL,
  user_id INTEGER NOT NULL,
  teams TEXT NOT NULL,
  archived INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE pipelines (
  object_type TEXT NOT NULL,
  id TEXT NOT NULL,
  label TEXT NOT NULL,
  display_order INTEGER NOT NULL,
  stages TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (object_type, id)
);
