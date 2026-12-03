CREATE TABLE customers (
  id TEXT PRIMARY KEY,
  seq INTEGER NOT NULL UNIQUE,
  created INTEGER NOT NULL,
  email TEXT,
  name TEXT,
  description TEXT,
  metadata TEXT NOT NULL,
  invoice_prefix TEXT NOT NULL,
  deleted INTEGER NOT NULL,
  balance INTEGER NOT NULL,
  currency TEXT,
  delinquent INTEGER NOT NULL,
  tax_exempt TEXT NOT NULL,
  preferred_locales TEXT NOT NULL
);

CREATE TABLE products (
  id TEXT PRIMARY KEY,
  seq INTEGER NOT NULL UNIQUE,
  active INTEGER NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL,
  name TEXT NOT NULL,
  description TEXT,
  metadata TEXT NOT NULL,
  url TEXT,
  images TEXT NOT NULL,
  marketing_features TEXT NOT NULL
);

CREATE TABLE events (
  id TEXT PRIMARY KEY,
  seq INTEGER NOT NULL UNIQUE,
  type TEXT NOT NULL,
  created INTEGER NOT NULL,
  api_version TEXT NOT NULL,
  request_id TEXT,
  idempotency_key TEXT,
  delivery_success INTEGER NOT NULL,
  pending_webhooks INTEGER NOT NULL,
  data_object TEXT NOT NULL,
  previous_attributes TEXT
);

CREATE TABLE idempotency_keys (
  key TEXT PRIMARY KEY,
  fingerprint TEXT NOT NULL,
  status INTEGER NOT NULL,
  body TEXT NOT NULL
);

-- Payment intents, charges, disputes and files, each as its Stripe JSON
-- document. content holds an uploaded file's bytes.
CREATE TABLE objects (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  seq INTEGER NOT NULL UNIQUE,
  created INTEGER NOT NULL,
  doc TEXT NOT NULL,
  content BLOB
);
