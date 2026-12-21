-- Anonymous visitors: only an HMAC digest of the client-generated random ID is stored.
CREATE TABLE visitors (
  visitor_key TEXT PRIMARY KEY,
  first_seen_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE daily_visitors (
  day TEXT NOT NULL,
  visitor_key TEXT NOT NULL,
  PRIMARY KEY (day, visitor_key)
) WITHOUT ROWID;

CREATE TABLE page_views (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  event_id TEXT NOT NULL UNIQUE,
  visitor_key TEXT NOT NULL,
  path TEXT NOT NULL,
  page_type TEXT NOT NULL,
  article_id TEXT,
  language TEXT NOT NULL,
  channel TEXT NOT NULL,
  referrer_host TEXT,
  created_at INTEGER NOT NULL,
  day TEXT NOT NULL
);
CREATE INDEX idx_pv_day ON page_views(day);
CREATE INDEX idx_pv_article ON page_views(article_id, language, day);
CREATE INDEX idx_pv_path ON page_views(path, day);
CREATE INDEX idx_pv_channel ON page_views(day, channel);
CREATE INDEX idx_pv_referrer ON page_views(referrer_host, day);
CREATE INDEX idx_pv_visitor ON page_views(visitor_key, path, created_at);
CREATE INDEX idx_pv_visitor_rec ON page_views(visitor_key, created_at);

CREATE TABLE site_totals (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  pv INTEGER NOT NULL,
  uv INTEGER NOT NULL
);

CREATE TABLE daily_site (
  day TEXT PRIMARY KEY,
  pv INTEGER NOT NULL,
  uv INTEGER NOT NULL
);

CREATE TABLE daily_pages (
  day TEXT NOT NULL,
  path TEXT NOT NULL,
  pv INTEGER NOT NULL,
  PRIMARY KEY (day, path)
) WITHOUT ROWID;

CREATE TABLE daily_sources (
  day TEXT NOT NULL,
  channel TEXT NOT NULL,
  pv INTEGER NOT NULL,
  PRIMARY KEY (day, channel)
) WITHOUT ROWID;

CREATE TABLE daily_languages (
  day TEXT NOT NULL,
  language TEXT NOT NULL,
  pv INTEGER NOT NULL,
  PRIMARY KEY (day, language)
) WITHOUT ROWID;

CREATE TABLE article_totals (
  article_id TEXT PRIMARY KEY,
  pv INTEGER NOT NULL,
  uv INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE article_visitors (
  article_id TEXT NOT NULL,
  visitor_key TEXT NOT NULL,
  first_seen_at INTEGER NOT NULL,
  PRIMARY KEY (article_id, visitor_key)
) WITHOUT ROWID;

CREATE TABLE daily_articles (
  day TEXT NOT NULL,
  article_id TEXT NOT NULL,
  language TEXT NOT NULL,
  pv INTEGER NOT NULL,
  PRIMARY KEY (day, article_id, language)
) WITHOUT ROWID;

CREATE TABLE daily_article_visitors (
  day TEXT NOT NULL,
  article_id TEXT NOT NULL,
  visitor_key TEXT NOT NULL,
  PRIMARY KEY (day, article_id, visitor_key)
) WITHOUT ROWID;

CREATE TABLE article_sources (
  article_id TEXT NOT NULL,
  channel TEXT NOT NULL,
  pv INTEGER NOT NULL,
  PRIMARY KEY (article_id, channel)
) WITHOUT ROWID;

CREATE TABLE daily_article_sources (
  day TEXT NOT NULL,
  article_id TEXT NOT NULL,
  channel TEXT NOT NULL,
  pv INTEGER NOT NULL,
  PRIMARY KEY (day, article_id, channel)
) WITHOUT ROWID;

-- Article metadata synced from https://www.billw.top/essays/index.json.
CREATE TABLE articles (
  article_id TEXT PRIMARY KEY,
  updated_at INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE article_editions (
  article_id TEXT NOT NULL REFERENCES articles(article_id) ON DELETE CASCADE,
  language TEXT NOT NULL,
  title TEXT NOT NULL,
  url TEXT NOT NULL,
  published_at TEXT,
  PRIMARY KEY (article_id, language)
) WITHOUT ROWID;

CREATE TABLE likes (
  article_id TEXT NOT NULL,
  visitor_key TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (article_id, visitor_key)
) WITHOUT ROWID;

CREATE TABLE like_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  article_id TEXT NOT NULL,
  visitor_key TEXT NOT NULL,
  action TEXT NOT NULL CHECK (action IN ('like', 'unlike')),
  day TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_like_evt_created ON like_events(created_at);
CREATE INDEX idx_like_evt_article ON like_events(article_id, created_at);

CREATE TABLE comments (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  scope TEXT NOT NULL CHECK (scope IN ('article', 'guestbook')),
  article_id TEXT,
  language TEXT NOT NULL,
  parent_id INTEGER REFERENCES comments(id),
  reply_to_id INTEGER REFERENCES comments(id),
  visitor_key TEXT NOT NULL,
  nickname TEXT,
  body TEXT NOT NULL,
  body_html TEXT NOT NULL,
  client_token TEXT NOT NULL UNIQUE,
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'published', 'rejected', 'deleted')),
  is_admin INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  reviewed_at INTEGER,
  CHECK ((scope = 'article' AND article_id IS NOT NULL) OR (scope = 'guestbook' AND article_id IS NULL))
);
CREATE INDEX idx_comments_article ON comments(scope, article_id, status, parent_id, created_at);
CREATE INDEX idx_comments_status ON comments(status, created_at);
CREATE INDEX idx_comments_parent ON comments(parent_id, status, created_at);

CREATE TABLE reports (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  comment_id INTEGER NOT NULL REFERENCES comments(id),
  reporter_key TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT 'other' CHECK (reason IN ('spam', 'abuse', 'other')),
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'dismissed')),
  created_at INTEGER NOT NULL,
  resolved_at INTEGER,
  UNIQUE (comment_id, reporter_key)
);
CREATE INDEX idx_reports_status ON reports(status, created_at);

CREATE TABLE admin_users (
  id INTEGER PRIMARY KEY,
  username TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE admin_sessions (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
  csrf_token TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE audit_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  admin_user TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT,
  detail TEXT,
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_audit_created ON audit_log(created_at);

CREATE TABLE security_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL,
  subject TEXT,
  day TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_security_day ON security_events(day, kind);

INSERT INTO site_totals (id, pv, uv) VALUES (1, 0, 0);
INSERT INTO settings (key, value) VALUES ('comments_enabled', '1'), ('guestbook_enabled', '1');
