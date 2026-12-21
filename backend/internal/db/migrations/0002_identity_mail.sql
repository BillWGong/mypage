-- Visitor identity, manual verification, owner mode, comment likes, pins and
-- the self-hosted mail queue. Legacy anonymous comments stay untouched and are
-- marked author_role = 'legacy'; existing admin replies become 'owner'.

CREATE TABLE visitor_accounts (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL,
  email_hash TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL,
  locale TEXT NOT NULL DEFAULT 'en' CHECK (locale IN ('en', 'zh')),
  email_verified_at INTEGER,
  verified_at INTEGER,
  verified_by TEXT,
  disabled_at INTEGER,
  disabled_reason TEXT,
  admin_note TEXT NOT NULL DEFAULT '',
  gravatar_enabled INTEGER NOT NULL DEFAULT 1,
  notify_replies INTEGER NOT NULL DEFAULT 0,
  notify_likes INTEGER NOT NULL DEFAULT 0,
  notify_moderation INTEGER NOT NULL DEFAULT 0,
  notify_account INTEGER NOT NULL DEFAULT 0,
  notify_all_paused INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  last_seen_at INTEGER
);
CREATE INDEX idx_visitor_accounts_verified ON visitor_accounts(verified_at);
CREATE INDEX idx_visitor_accounts_created ON visitor_accounts(created_at);

CREATE TABLE visitor_sessions (
  token_hash TEXT PRIMARY KEY,
  visitor_id TEXT NOT NULL REFERENCES visitor_accounts(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX idx_visitor_sessions_visitor ON visitor_sessions(visitor_id);

CREATE TABLE visitor_email_tokens (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  token_hash TEXT NOT NULL UNIQUE,
  visitor_id TEXT NOT NULL REFERENCES visitor_accounts(id) ON DELETE CASCADE,
  purpose TEXT NOT NULL DEFAULT 'verify' CHECK (purpose IN ('verify', 'restore')),
  pending_comment_id INTEGER,
  expires_at INTEGER NOT NULL,
  used_at INTEGER,
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_vet_visitor ON visitor_email_tokens(visitor_id, created_at);
CREATE INDEX idx_vet_created ON visitor_email_tokens(created_at);

CREATE TABLE visitor_verifications (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  visitor_id TEXT NOT NULL REFERENCES visitor_accounts(id) ON DELETE CASCADE,
  action TEXT NOT NULL CHECK (action IN ('grant', 'revoke')),
  admin_user TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_visitor_verifications_created ON visitor_verifications(created_at);
CREATE INDEX idx_visitor_verifications_visitor ON visitor_verifications(visitor_id, created_at);

CREATE TABLE thread_mutes (
  visitor_id TEXT NOT NULL REFERENCES visitor_accounts(id) ON DELETE CASCADE,
  thread_key TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (visitor_id, thread_key)
) WITHOUT ROWID;

CREATE TABLE article_mutes (
  visitor_id TEXT NOT NULL REFERENCES visitor_accounts(id) ON DELETE CASCADE,
  article_id TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (visitor_id, article_id)
) WITHOUT ROWID;

CREATE TABLE owner_grants (
  code_hash TEXT PRIMARY KEY,
  admin_user TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  used_at INTEGER
) WITHOUT ROWID;

CREATE TABLE owner_sessions (
  token_hash TEXT PRIMARY KEY,
  admin_user TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL
) WITHOUT ROWID;

-- Comments: link to stable visitor identity, role and pinning.
ALTER TABLE comments ADD COLUMN visitor_id TEXT REFERENCES visitor_accounts(id);
ALTER TABLE comments ADD COLUMN author_role TEXT NOT NULL DEFAULT 'visitor';
ALTER TABLE comments ADD COLUMN pinned_at INTEGER;
ALTER TABLE comments ADD COLUMN edited_at INTEGER;

UPDATE comments SET author_role = 'owner' WHERE is_admin = 1;
UPDATE comments SET author_role = 'legacy' WHERE is_admin = 0 AND visitor_id IS NULL;

CREATE UNIQUE INDEX idx_comments_pin ON comments(scope, IFNULL(article_id, '')) WHERE pinned_at IS NOT NULL;
CREATE INDEX idx_comments_visitor ON comments(visitor_id, created_at);

CREATE TABLE comment_likes (
  comment_id INTEGER NOT NULL REFERENCES comments(id) ON DELETE CASCADE,
  visitor_id TEXT NOT NULL REFERENCES visitor_accounts(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (comment_id, visitor_id)
) WITHOUT ROWID;

CREATE TABLE comment_like_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  comment_id INTEGER NOT NULL,
  visitor_id TEXT NOT NULL,
  action TEXT NOT NULL CHECK (action IN ('like', 'unlike')),
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_cle_created ON comment_like_events(created_at);
CREATE INDEX idx_cle_comment ON comment_like_events(comment_id, created_at);

-- Persistent email queue. Optional notifications are rendered at send time so
-- template edits and unsubscribe actions take effect immediately.
CREATE TABLE email_jobs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL,
  dedupe_key TEXT UNIQUE,
  recipient_email TEXT NOT NULL,
  recipient_name TEXT NOT NULL DEFAULT '',
  visitor_id TEXT,
  locale TEXT NOT NULL DEFAULT 'en' CHECK (locale IN ('en', 'zh')),
  template_key TEXT,
  vars_json TEXT NOT NULL DEFAULT '{}',
  thread_key TEXT,
  article_id TEXT,
  optional INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sending', 'sent', 'failed', 'cancelled')),
  attempts INTEGER NOT NULL DEFAULT 0,
  max_attempts INTEGER NOT NULL DEFAULT 5,
  next_attempt_at INTEGER NOT NULL,
  last_error TEXT,
  message_id TEXT,
  raw_subject TEXT,
  raw_html TEXT,
  raw_text TEXT,
  envelope_json TEXT,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  sent_at INTEGER
);
CREATE INDEX idx_email_jobs_due ON email_jobs(status, next_attempt_at);
CREATE INDEX idx_email_jobs_recipient ON email_jobs(recipient_email, created_at);
CREATE INDEX idx_email_jobs_created ON email_jobs(created_at);
CREATE INDEX idx_email_jobs_visitor ON email_jobs(visitor_id, created_at);

CREATE TABLE email_suppressions (
  email_hash TEXT PRIMARY KEY,
  email TEXT NOT NULL,
  reason TEXT NOT NULL CHECK (reason IN ('bounce', 'complaint', 'manual', 'unsubscribe_all')),
  detail TEXT,
  created_at INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE mail_templates (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  template_key TEXT NOT NULL,
  category TEXT NOT NULL DEFAULT 'personal' CHECK (category IN ('system', 'personal')),
  locale TEXT NOT NULL CHECK (locale IN ('en', 'zh')),
  name TEXT NOT NULL,
  subject TEXT NOT NULL,
  html TEXT NOT NULL,
  text TEXT NOT NULL,
  is_active INTEGER NOT NULL DEFAULT 1,
  version INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE (template_key, locale)
);

CREATE TABLE mail_template_versions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  template_id INTEGER NOT NULL REFERENCES mail_templates(id) ON DELETE CASCADE,
  version INTEGER NOT NULL,
  subject TEXT NOT NULL,
  html TEXT NOT NULL,
  text TEXT NOT NULL,
  author TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_mail_template_versions ON mail_template_versions(template_id, version);

CREATE TABLE email_attachments (
  id TEXT PRIMARY KEY,
  filename TEXT NOT NULL,
  content_type TEXT NOT NULL,
  size INTEGER NOT NULL,
  stored_path TEXT NOT NULL,
  created_at INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE mail_contacts (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL UNIQUE,
  note TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

INSERT OR IGNORE INTO settings (key, value) VALUES
  ('owner_display_name', 'BillW Gong'),
  ('owner_avatar_url', '/v1/avatars/owner'),
  ('comments_require_moderation', '1'),
  ('email_from_name', 'BillW Gong'),
  ('email_from_address', 'notifications@billw.top');
