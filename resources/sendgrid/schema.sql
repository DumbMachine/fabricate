CREATE TABLE batches (
  id TEXT PRIMARY KEY,
  body TEXT NOT NULL
);

CREATE TABLE messages (
  id TEXT PRIMARY KEY,
  body TEXT NOT NULL
);

-- Suppressions, templates, and Marketing Campaigns contacts and lists, one
-- JSON body per record in the shape SendGrid returns. Suppressions are keyed
-- by lower-cased email.
CREATE TABLE records (
  kind TEXT NOT NULL,
  id TEXT NOT NULL,
  body TEXT NOT NULL,
  PRIMARY KEY (kind, id)
);
