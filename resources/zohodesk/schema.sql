CREATE TABLE metadata (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

-- Every table keeps its scenario row as JSON next to the columns the API
-- filters and sorts on, so new optional fields need no migration.
CREATE TABLE departments (id TEXT PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE agents (id TEXT PRIMARY KEY, email TEXT NOT NULL, body TEXT NOT NULL);
CREATE TABLE accounts (id TEXT PRIMARY KEY, name TEXT NOT NULL, body TEXT NOT NULL);
CREATE TABLE contacts (id TEXT PRIMARY KEY, email TEXT NOT NULL, account_id TEXT NOT NULL DEFAULT '', body TEXT NOT NULL);
CREATE INDEX contacts_email ON contacts(lower(email));
CREATE TABLE tickets (
  id TEXT PRIMARY KEY,
  number INTEGER NOT NULL UNIQUE,
  contact_id TEXT NOT NULL,
  account_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  created_time TEXT NOT NULL,
  modified_time TEXT NOT NULL,
  body TEXT NOT NULL
);
CREATE INDEX tickets_contact ON tickets(contact_id);
CREATE TABLE threads (id TEXT PRIMARY KEY, ticket_id TEXT NOT NULL, created_time TEXT NOT NULL, body TEXT NOT NULL);
CREATE INDEX threads_ticket ON threads(ticket_id, created_time, id);
CREATE TABLE comments (id TEXT PRIMARY KEY, ticket_id TEXT NOT NULL, created_time TEXT NOT NULL, body TEXT NOT NULL);
CREATE INDEX comments_ticket ON comments(ticket_id, created_time, id);
CREATE TABLE article_categories (id TEXT PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE articles (id TEXT PRIMARY KEY, body TEXT NOT NULL);
