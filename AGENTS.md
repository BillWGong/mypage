# AGENTS.md

本仓库包含两个独立构建、独立部署的前端/后端产物：

- 站点前端（仓库根目录 `src/`、`scripts/`、`public/`）：Vue 3 + Vite，构建时预渲染为静态站点，由 Vercel 托管 `main` 分支。**不添加 Vercel Functions 或其他平台后端。**
- BillW Insights 后端（`backend/`）与管理后台（`insights/`）：Go + SQLite WAL，部署在首尔 VPS（Nginx 反代 `api.billw.top` / `insights.billw.top`），通过 `.github/workflows/backend.yml` 独立部署。管理后台构建产物通过 `go:embed` 嵌入 Go 二进制。

## 常用命令

```sh
# 站点
npm install
npm run dev
npm run build            # 客户端构建 + SSR 构建 + 预渲染（scripts/prerender.js）

# 后端（Go 1.24+；本机访问 proxy.golang.org 受限时用 GOPROXY=https://goproxy.cn,direct）
cd backend && go vet ./... && go test -race ./...
go run ./cmd/billw-insights serve

# 管理后台
cd insights && npm install && npm run build   # 产物 dist/ 需复制到 backend/internal/web/dist/ 后再 go build
```

## 约束与约定

- **设计系统**：新增前端组件必须复用 `src/style.css` 的 CSS 变量（明/暗主题）、Spectral + `system-ui` 字体、1px `var(--line)` 边框、3–6px 圆角、600px/359px 断点与 `prefers-reduced-motion`；不引入渐变、玻璃拟态、装饰卡片、第三方 UI/图表库。管理后台保持同一视觉语言。
- **文章 canonical ID**：`src/content/essays/*.md` 的 `translationGroup` 是跨语言稳定文章 ID（评论、点赞、统计共用）；`id` 是语言版本 ID。不要用 `slug` 当主键。新增文章只需加同名 `.en.md`/`.zh.md`；后端不因文章变更重新部署，管理后台通过 `https://www.billw.top/essays/index.json` 同步标题（`articles` 表）。
- **SEO 与分享卡片**：文章 OG / X Card / JSON-LD / sitemap 图片全部由 `scripts/essays.js` 从 front matter 自动生成，分享图优先用 `shareImage`（1200×630、1200px 宽），其次 `cover`，都没有则回退 `/og.png`；`cover` 必须配套 `coverAlt` 且尺寸与真实文件一致（构建时校验，`scripts/check-seo.js` 在每次 build 末尾验证预渲染 HTML 与图片）。
- **双语**：现有站点 UI 为英文；新增组件使用 `src/lib/i18n.js` 最小字典，语言由路由决定（`/zh` 结尾为 `zh`）。管理后台默认中文并支持中英切换。
- **统计口径**（详见 `backend/README.md`）：日界 `Asia/Shanghai`；PV 在页面可见 ≥1s 后上报，`eventId` 幂等 + 同访客同路径 5 秒去重；累计 UV 为 `visitor_key`（HMAC-SHA256，不存原始访客 ID、不存 IP）全周期去重；原始事件保留 90 天，聚合永久保留；不补数、不伪造历史。
- **隐私**：不存原始 IP（仅内存限流哈希）、不使用浏览器指纹、Referrer 只存 hostname；公开接口只返回聚合值；退出统计开关为 `localStorage['billw-analytics-optout']='1'`。
- **安全**：公开写入必须幂等/原子（点赞使用明确目标状态 `like`/`unlike`，不依赖 toggle）；评论/留言默认 `pending`，Markdown 仅服务端 `goldmark` + `bluemonday` 清洗后输出；管理 API 必须会话 + CSRF + 同源校验；Turnstile 在缺少正式 Key 的生产环境禁用评论/留言写入，测试 Key 仅限非生产。
- **部署**：GitHub Actions 使用低权限 `billwdeploy` 账户（仅允许执行 `/usr/local/sbin/billw-insights-deploy <sha>`），禁止配置 root SSH。服务以 `billw` 系统用户运行。不得修改现有 DSH Insights、LMWiki、MySQL、Nginx 其他 vhost、SSH 配置、UFW。
- **测试**：后端改动必须通过 `go vet ./...` 与 `go test -race ./...`；数据库迁移、WAL 备份恢复、XSS/SQLi/限流/CSRF 必须有自动化测试；正式数据只来自真实访问，测试使用临时数据库。
- **身份与邮件（v2）**：访客身份使用邮箱验证（令牌仅存 SHA-256 摘要、30 分钟一次性、数据库+内存双重限流），与匿名分析 `visitors` 表严格隔离；公开 API 不返回邮箱或哈希；人工认证与邮箱验证是两个独立状态，认证必须绑定稳定 `visitor_id`；站主公开身份为 `BillW Gong`，管理员用户名不得出现在公开接口；前台站主模式只用一次性授权码换取 host-only HttpOnly Cookie，绝不跨子域共享管理员 Cookie，也不在 localStorage 存管理员 Token；评论/留言点赞使用显式 `like`/`unlike` 幂等接口并禁止自赞；置顶每个区块最多 1 条（部分唯一索引）；邮件队列必须持久化、幂等、遵守偏好与退订、失败可重试且不伪造成功；模板变量用 `html/template` 自动转义；外部邮件 HTML 必须净化并默认阻止远程图片；不得购买第三方付费邮件服务、不得绕过服务商端口限制。
- **敏感信息**：不得提交密钥、密码、服务器凭据；服务器环境配置在 `/etc/billw-insights/env`（`root:billw 640`），GitHub Secrets 仅保存部署主机与部署密钥。
