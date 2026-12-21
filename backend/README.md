# BillW Insights — 后端与运维手册

访问统计、点赞、评论、留言板与 BillW Insights 管理后台的后端实现。Go + SQLite WAL，部署在首尔 VPS，由 Nginx 反代 `api.billw.top` 与 `insights.billw.top`；前端站点继续由 Vercel 静态托管。

## 目录结构

```
backend/
├── cmd/billw-insights/        # CLI: serve / migrate / backup / maintenance / verify-stats / admin set-password / version
├── internal/
│   ├── config/                # 环境变量校验、Turnstile 测试/正式 Key 判定
│   ├── db/                    # 双连接池（写 1 / 读 4）、WAL PRAGMA、迁移执行
│   ├── migrations/0001_init.sql
│   ├── analytics/             # 事件校验、爬虫过滤、渠道分类、写入事务、汇总、缓存、Verify
│   ├── engagement/            # 点赞、评论/留言、审核、举报、Markdown 清洗、Turnstile
│   ├── auth/                  # Argon2id、会话、CSRF
│   ├── articles/              # 同步 essays/index.json 到 articles 表
│   ├── backup/                # VACUUM INTO 一致性备份、完整性校验、保留策略、原始事件清理
│   ├── seclog/                # 异常事件聚合计数
│   ├── web/                   # go:embed 管理后台构建产物（dist/ 由 CI 生成）
│   ├── httpx/                 # JSON/错误、Body 限制、限流、IP 摘要
│   └── server/                # 路由、公开/管理 API、中间件
└── deploy/                    # systemd unit、Nginx vhost 模板、部署脚本、logrotate、env 示例
```

本地构建需要 Go 1.24+；若 `proxy.golang.org` 不可达可使用 `GOPROXY=https://goproxy.cn,direct GOSUMDB=sum.golang.google.cn`。

```sh
cd backend
go vet ./...
go test -race ./...
go run ./cmd/billw-insights serve
```

## 统计口径与技术局限

| 指标 | 口径 |
|---|---|
| 有效 PV | 页面实际可见 ≥ 1 秒后由前端上报；路径在白名单内；非爬虫 UA、非退出统计、非本地/预览构建；`eventId` 幂等；同一 `visitor_key` 同一路径 5 秒内重复上报去重。刷新、前进/后退、SPA 路由切换后可见 ≥ 1 秒均计新 PV |
| 累计 UV | 前端生成的随机匿名 UUID 经服务端 `HMAC-SHA256(INSIGHTS_VISITOR_PEPPER, uuid)` 摘要后的 `visitor_key`，在全部历史内去重（`visitors` 表），**不是每日 UV 相加** |
| 每日 UV / 趋势 | 同一 `visitor_key` 在每个自然日（`Asia/Shanghai`）只计一次 |
| 文章 PV / UV | canonical ID = 文章 front matter 的 `translationGroup`；中英文版本合并累计；公开接口只返回合并结果；管理后台可按语言查看 PV 与每日趋势 |
| 来源渠道 | 完整页面加载时 `document.referrer` 非本站 → 按域名分类为 `search` / `social` / `ai` / `external`；无或同站 referrer → `direct`；SPA 内部跳转 → `internal`。只保存小写去 `www.` 的 hostname，不保存完整 URL/query。站点渠道分布基于全部页面浏览事件（含 `internal` 单列） |
| 语言分布 | 文章 `/essays/:slug` = en、`/essays/:slug/zh` = zh；`/guestbook`、`/privacy` = en，`/zh` 后缀 = zh；其余页面 = en |
| 点赞 | `PRIMARY KEY(article_id, visitor_key)` 唯一；客户端发送明确目标状态 `like` / `unlike`，重复请求幂等；不存在 toggle 接口 |
| 新增点赞 | 所选日期范围内 `likes.created_at` 且当前仍有效的点赞数 |
| 新增评论/留言 | 所选日期范围内创建的、状态不为 `deleted` 的记录数 |

局限（如实记录）：

- 任何统计都无法百分之百识别真实人类访客；UA 规则只过滤已知爬虫/自动化客户端，不阻断其访问站点内容。
- 隐私窗口、清理站点数据会被视为新访客；内容拦截器或网络失败会丢失部分 PV。
- 来源分类依赖 Referer；直接打开、Referer 被裁剪时归为 `direct`。
- 不做历史补数或估算；正式统计从部署上线且 API 可访问后开始。
- 原始 `page_views` 保留 90 天（可配置），届时仅删除原始明细，日汇总/累计 UV/文章累计不受影响；超过 90 天的自定义范围中，页面/文章/渠道/语言聚合仍可用（来自汇总表），但"热门来源域名"仅覆盖保留窗口（接口返回 `rawFrom`）。
- 匿名访客标识存于浏览器 `localStorage['billw-vid']`；退出统计开关为 `localStorage['billw-analytics-optout'] = '1'`，开启后前端不再上报 PV。
- 不保存原始 IP、不保存完整 Referer、不使用浏览器指纹、不采集与统计无关的个人信息。IP 只在进程内存中以随机盐 HMAC 摘要形式用于限流，重启即失效。

## 数据模型

迁移文件位于 `internal/migrations/`，在单事务中执行并写入 `schema_migrations`；`serve` 启动时校验版本一致，不一致拒绝启动。部署脚本在切换前执行 `billw-insights migrate`，迁移保持向前兼容（先加列/建表），便于二进制回滚。

核心表：

- `visitors` / `daily_visitors`：匿名访客摘要与按日去重。
- `page_views`：原始 PV 事件（`event_id UNIQUE` 幂等键、`visitor_key`、`path`、`page_type`、`article_id`、`language`、`channel`、`referrer_host`、`created_at`、`day`）。
- 汇总表：`site_totals`、`daily_site`、`daily_pages`、`daily_sources`、`daily_languages`、`article_totals`、`article_visitors`、`daily_articles`、`daily_article_visitors`、`article_sources`、`daily_article_sources`。与事件写入同一事务增量维护；公开统计接口读取汇总并做 30 秒内存缓存。
- `likes` / `like_events`：当前点赞状态与审计事件（用于"新增点赞"和异常检测）。
- `comments`：文章评论与留言板统一模型；`scope` 区分；`parent_id` 最多两级（回复的回复归并到同一顶层并以 `reply_to_id`/`reply_to_name` 标记）；`body` 原文 + `body_html` 服务端清洗结果；`client_token UNIQUE` 幂等；默认 `pending`；`is_admin` 标记管理员回复。
- `reports`：举报，`UNIQUE(comment_id, reporter_key)` 幂等。
- `admin_users` / `admin_sessions`：管理员与哈希存储的会话（`SHA-256(token)`）。
- `articles` / `article_editions`：由 `https://www.billw.top/essays/index.json` 每 10 分钟同步的标题元数据（后端不因文章变更重新部署）。
- `settings`、`audit_log`、`security_events`：开关、管理操作审计、异常计数（`login_failed`、`turnstile_failed`、`like_anomaly`）。

一致性校验：`billw-insights verify-stats` 会从保留窗口内的原始 `page_views` 重算并按日/按维度对比全部汇总，同时校验 `site_totals`/`article_totals` 与汇总表一致。

## API 概览

公开 API（`https://api.billw.top`，无 Cookie；CORS 仅允许 `https://www.billw.top`、`https://billw.top`；POST 必须带 `Origin` 与 `X-Visitor-Id`，PV 另需 `X-BillW-Client: 1`）：

| 方法与路径 | 说明 |
|---|---|
| `GET /v1/health` | 健康检查 |
| `GET /v1/config` | 评论/留言开关与 Turnstile site key（生产缺少正式 Key 时均关闭且不返回 site key） |
| `POST /v1/events/pageview` | PV 上报（`eventId, path, articleId?, language, navigation, referrerHost?`），2 KB 上限，UA 过滤 + 幂等 + 5 秒去重 + 每日 300 次/访客上限 |
| `GET /v1/stats/site` | 全站累计 PV/UV（缓存 30s） |
| `GET /v1/articles/{id}/stats` | 文章合并 PV/UV、点赞、已公开评论数（缓存 30s） |
| `GET/POST /v1/articles/{id}/like` | 查询状态 / 明确目标状态点赞（`action: like\|unlike`） |
| `GET/POST /v1/articles/{id}/comments` | 已公开评论分页 / 提交评论（默认待审核） |
| `GET/POST /v1/guestbook` | 已公开留言（含管理员回复）/ 提交留言（默认待审核） |
| `POST /v1/reports` | 举报已公开评论/留言 |

管理 API（`https://insights.billw.top/api/*`，会话 Cookie `__Host-billw_session`（生产，HttpOnly/Secure/SameSite=Strict）+ 非 GET 请求 `X-CSRF-Token` + 同源 Origin 校验；未登录 401）：

- 认证：`POST /api/auth/login`、`POST /api/auth/logout`、`GET /api/auth/me`、`POST /api/auth/password`、`POST /api/auth/logout-all`
- 数据：`GET /api/overview?range=today|7d|30d|90d`、`GET /api/analytics?from=&to=&view=pages|articles|sources|languages`、`GET /api/analytics/article?id=&from=&to=`、`GET /api/analytics/export?from=&to=&view=`（CSV）
- 互动：`GET /api/engagement/likes`、`GET /api/comments?scope=&status=&articleId=&q=&cursor=&limit=`、`POST /api/comments/{id}/approve|reject|delete|reply`、`GET /api/reports?status=`、`POST /api/reports/{id}/resolve`、`PATCH /api/settings`
- 系统：`GET /api/system`、`GET /api/health`

错误统一为 `{"error":{"code":"...","message":"..."}}`；健康检查与部署脚本使用 `/api/health`。

安全与隐私措施：参数化 SQL；Markdown 使用 `goldmark`（不渲染原始 HTML）+ `bluemonday` 白名单再清洗，仅允许基础格式与 http(s) 链接；请求体 `http.MaxBytesReader` 分端点限制（PV 2 KB、点赞 1 KB、评论/留言 16 KB、管理 64 KB）并拒绝未知 JSON 字段；内存令牌桶按 IP 摘要与访客双维度限流；评论/留言 30 秒最小间隔与 10 分钟内重复正文拒绝；登录 5 次/15 分钟/IP 并统一错误文案；Argon2id（64 MiB, t=3, p=2）；管理端严格 CSP 与 `Referrer-Policy: no-referrer`；Go 日志不输出 IP、访客标识、请求体或留言正文；Nginx 新 vhost `access_log off`，error_log 轮转 7 天。

## 环境变量

配置文件位于 `/etc/billw-insights/env`（`root:billw 640`），模板见 `deploy/env.example`。关键项：

- `INSIGHTS_ENV=production`：生产环境拒绝 Turnstile 测试 Key；**缺少正式 Key 时评论/留言写入关闭**（`/v1/config` 返回 `commentsEnabled=false`、`guestbookEnabled=false`），点赞与统计不受影响。
- `INSIGHTS_VISITOR_PEPPER`：≥32 字符随机值，用于 HMAC 访客标识。轮换后历史访客关联会断开（累计 UV 仍保留，但同一访客之后会被视为新访客），非必要不要轮换。
- `INSIGHTS_TURNSTILE_SITE_KEY` / `INSIGHTS_TURNSTILE_SECRET`：Cloudflare Turnstile 正式 Key。更新后 `systemctl restart billw-insights` 即生效（前端从 `/v1/config` 动态读取 site key，无需重新部署 Vercel）。
- `INSIGHTS_ALLOWED_ORIGINS`、`INSIGHTS_ESSAYS_INDEX_URL`、`INSIGHTS_SESSION_TTL_HOURS=168`、`INSIGHTS_RAW_RETENTION_DAYS=90`、`INSIGHTS_BACKUP_KEEP=30`。

## 服务器部署结构

- 账户：`billw`（系统账户，无登录，运行服务与定时任务）；`billwdeploy`（低权限部署账户，仅公钥 SSH，sudo 仅允许 `/usr/local/sbin/billw-insights-deploy` 一条命令）；**未向 `authorized_keys` 添加任何 root 部署公钥，也未修改 `sshd_config`**。
- 目录：`/opt/billw-insights/releases/<sha>/billw-insights`、`/opt/billw-insights/current`（原子符号链接）、`/opt/billw-insights/nginx/`（vhost 模板）；数据 `/var/lib/billw-insights/insights.db`（WAL）；备份 `/var/backups/billw-insights/`；配置 `/etc/billw-insights/env`。
- systemd：`billw-insights.service`（`User=billw`、`Restart=always`、`MemoryMax=192M`、`ProtectSystem=strict`、`ReadWritePaths=/var/lib/billw-insights /var/backups/billw-insights`、`UMask=0027`、journald 日志自动轮转）；`billw-insights-backup.timer` 每日 03:45（Asia/Shanghai）执行 `maintenance`（清理 90 天前原始事件 + 备份 + 保留 30 份）。
- Nginx：最终 vhost `api.billw.top.conf`、`insights.billw.top.conf` 均由项目独立维护，不经过宝塔面板保存；`access_log off`，`client_max_body_size 32k/64k`，反代 `127.0.0.1:8790`；`/etc/letsencrypt/live/billw-insights/` 为一张覆盖两个域名的 Let's Encrypt 证书，由既有 `/etc/cron.d/certbot-lmwiki` 自动续期。
- 日志：`journalctl -u billw-insights`（应用，JSON 行，无敏感字段）；`/www/wwwlogs/{api,insights}.billw.top.error.log`（Nginx，logrotate 每日保留 7 天）。

### 部署流程（GitHub Actions）

`.github/workflows/backend.yml` 仅在 `backend/**`、`insights/**`、工作流文件变化时触发；PR 只跑测试与构建；`main` 推送后：

1. `go vet ./...`、`go test -race ./...`；
2. 构建 `insights/` 并嵌入 `backend/internal/web/dist/`；
3. `CGO_ENABLED=0 GOOS=linux GOARCH=amd64` 构建静态二进制（注入版本与 commit）；
4. 通过 `billwdeploy` + SSH 密钥 `scp` 上传 `~/incoming/<sha>.tar.gz`；
5. 执行 `sudo /usr/local/sbin/billw-insights-deploy <sha>`：校验 sha 与校验和 → 备份当前数据库（`pre-deploy`）→ 运行迁移 → 原子切换 `current` 符号链接 → `systemctl restart` → 轮询健康检查（15s）→ 失败自动切回上一版本并重启 → 清理旧版本（保留 5 个）与旧上传包。

不使用 root SSH。GitHub Secrets：`VPS_HOST`、`VPS_USER`、`VPS_SSH_KEY`、`VPS_KNOWN_HOSTS`（固定主机指纹，`StrictHostKeyChecking=yes`）。

### 首次部署后的一次性操作

```bash
# 设置管理员密码（交互输入，不回显，不落盘）
runuser -u billw -p -- bash -c 'set -a; . /etc/billw-insights/env; set +a; exec /opt/billw-insights/current/billw-insights admin set-password --username admin'
```

如通过脚本传入：`printf '%s\n' "$PASSWORD" | ... admin set-password --username admin --password-stdin`。

### DNS 与 HTTPS（`api.billw.top`、`insights.billw.top`）

在阿里云 DNS（`billw.top` 区域）添加两条 A 记录指向 VPS 公网 IP。解析生效后在服务器以 root 执行：

```bash
/usr/local/sbin/billw-insights-enable-tls
```

脚本行为：校验两条域名解析 → 确保 ACME webroot 与临时 80 vhost → 通过既有 certbot 账户签发覆盖两个域名的证书 `billw-insights` → 写入最终 HTTPS vhost 并移除临时 vhost → `nginx -t` 失败自动回滚 → 重载 Nginx 并本地 HTTPS 验证。已签发后重复执行安全（幂等）。DNS 未生效前，`api.billw.top` / `insights.billw.top` 的 80 端口仅提供 ACME 挑战并对其他请求返回 503。

### 启用正式评论/留言（Turnstile）

在 Cloudflare 控制台创建 Turnstile 站点（域名 `www.billw.top`、`billw.top`），将 Site Key 与 Secret Key 写入 `/etc/billw-insights/env` 的 `INSIGHTS_TURNSTILE_SITE_KEY`、`INSIGHTS_TURNSTILE_SECRET`，然后：

```bash
systemctl restart billw-insights
curl -s https://api.billw.top/v1/config   # 应返回 commentsEnabled:true 与 siteKey
```

未配置或仍为测试 Key 时，服务端拒绝所有评论/留言提交并返回 `writes_unavailable`，前端显示"评论/留言暂未开放"，不会出现无法通过验证的死表单。Cloudflare 官方测试 Key 只允许在 `INSIGHTS_ENV=development` 使用。

## 备份、恢复与保留策略

- 每日 03:45 自动执行 `billw-insights maintenance`：删除 90 天前的 `page_views`/`like_events`/`security_events` 原始明细（汇总表、`visitors`、`article_visitors` 永久保留），然后使用 `VACUUM INTO` 生成一致性快照（WAL 下包含所有已提交事务），对新文件执行 `PRAGMA integrity_check` 通过后原子重命名；仅保留最近 30 份（`INSIGHTS_BACKUP_KEEP`）。部署前额外生成 `pre-deploy` 备份。备份文件位于 `/var/backups/billw-insights/insights-<UTC时间>[-tag].db`，权限 640 `billw`。
- 手动备份：`runuser -u billw -p -- bash -c 'set -a; . /etc/billw-insights/env; set +a; exec /opt/billw-insights/current/billw-insights backup --dir /var/backups/billw-insights --keep 30'`
- 恢复流程（会替换生产数据，需先确认并停止服务）：
  1. `systemctl stop billw-insights`
  2. 备份当前文件：`cp -a /var/lib/billw-insights/insights.db /var/lib/billw-insights/insights.db.before-restore-$(date +%s)`，并删除旧的 `insights.db-wal`、`insights.db-shm`
  3. 校验并复制备份：`sqlite3 /var/backups/billw-insights/<file>.db 'PRAGMA integrity_check;'`，然后 `install -m 640 -o billw -g billw <file> /var/lib/billw-insights/insights.db`
  4. `systemctl start billw-insights`，检查 `curl -fsS http://127.0.0.1:8790/api/health`、`journalctl -u billw-insights -n 30` 与管理员后台 System 页计数
- 非破坏性恢复演练（不触碰线上数据）：
  ```bash
  TMP=$(mktemp -d /tmp/billw-restore.XXXXXX)
  cp /var/backups/billw-insights/<latest>.db "$TMP/insights.db"
  sqlite3 "$TMP/insights.db" 'PRAGMA integrity_check; SELECT pv, uv FROM site_totals;'
  rm -rf "$TMP"
  ```
- 自动化测试覆盖：WAL 并发写入期间备份、备份文件完整性、恢复后可读且汇总一致（`internal/backup/backup_test.go`）。
- 原始事件清理可用 `sqlite3` 查询验证：清理后 `daily_site`/`site_totals` 等聚合不变；`verify-stats` 通过。

## 运维排障

```bash
systemctl status billw-insights
journalctl -u billw-insights -n 50 --no-pager
ss -tlnp | grep 8790
curl -fsS http://127.0.0.1:8790/api/health
runuser -u billw -p -- bash -c 'set -a; . /etc/billw-insights/env; set +a; exec /opt/billw-insights/current/billw-insights verify-stats'
systemctl list-timers billw-insights-backup.timer
ls -lt /var/backups/billw-insights | head
tail -n 50 /www/wwwlogs/api.billw.top.error.log
nginx -t && systemctl reload nginx
```

- **前端正常但互动区不可用**：前端与后端完全隔离（Vercel 静态页不受 VPS 影响），检查 DNS、Nginx、service 与 `/v1/health`；前端所有请求 4–8 秒超时且不会无限重试，只影响对应互动区。
- **评论/留言提交被拒**：查看 `/api/system` 的 `turnstile.mode`；`disabled` 表示未配置正式 Key，`test` 仅可能出现在开发环境；查看 `security.last24h.turnstile_failed` 与 Nginx error log。
- **管理后台 401/403**：确认访问的是 `https://insights.billw.top`；会话 Cookie 为 host-only + Secure，本地 HTTP 调试时 `INSIGHTS_ENV=development` 才会使用非 Secure 的 `billw_session`。403 `csrf_failed` 表示缺少 `X-CSRF-Token` 或 Origin 与 Host 不一致。
- **管理员密码重置**：服务器上执行 `admin set-password`（会同时失效该账号全部会话）。
- **回滚二进制**：`deploy.sh` 在健康检查失败时自动回滚上一次 release；手动回滚可 `ln -sfn releases/<prev> /opt/billw-insights/current.new && mv -T /opt/billw-insights/current.new /opt/billw-insights/current && systemctl restart billw-insights`（迁移保持向前兼容）。
- **紧急停用写入**：管理员后台 System 页关闭评论/留言开关；或临时 `systemctl stop billw-insights`（前端优雅降级，站点正文与 SEO 不受影响）。

## 测试

```sh
cd backend && go test -race ./...        # 单元 + 集成：幂等/去重/UV、并发点赞、审核回复、XSS/SQLi、CSRF/限流、备份恢复、同步
cd insights && npm ci && npm run build   # 管理后台构建
cd .. && npm run build                   # 站点构建与预渲染
```

测试全部使用临时数据库与本地 httptest 服务，不接触生产数据；生产数据库仅由真实访问产生数据。
