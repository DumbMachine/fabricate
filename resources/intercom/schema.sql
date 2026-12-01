CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
-- Rows keep their scenario JSON next to the columns the API sorts and joins on.
CREATE TABLE admins (id TEXT PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE teams (id TEXT PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE contacts (id TEXT PRIMARY KEY, email TEXT NOT NULL, body TEXT NOT NULL);
CREATE INDEX contacts_email ON contacts(lower(email));
CREATE TABLE tags (id TEXT PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE conversations (id TEXT PRIMARY KEY, updated_at INTEGER NOT NULL, body TEXT NOT NULL);
CREATE TABLE conversation_parts (id TEXT PRIMARY KEY, conversation_id TEXT NOT NULL, created_at INTEGER NOT NULL, seq INTEGER NOT NULL, body TEXT NOT NULL);
CREATE INDEX conversation_parts_conv ON conversation_parts(conversation_id, created_at, seq);
CREATE TABLE collections (id TEXT PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE articles (id TEXT PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE internal_articles (id TEXT PRIMARY KEY, body TEXT NOT NULL);
