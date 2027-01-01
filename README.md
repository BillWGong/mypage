# BillW's personal page

自豪的使用 Vue3+Vite。

站点包含首页、Essays（英文、中文或双语版本）、留言板 `/guestbook`（`/guestbook/zh`）、隐私说明 `/privacy`（`/privacy/zh`）、版权说明 `/copyright`（`/copyright/zh`），并在文章页提供阅读量、点赞与评论。访问统计、点赞、评论、留言与 BillW Insights 管理后台的后端位于 `backend/`，管理后台源码位于 `insights/`，详见 [backend/README.md](backend/README.md) 与 [AGENTS.md](AGENTS.md)。

## 本地开发

Node.js `^22.18.0` 或 `>=24.12.0`。

```sh
npm install
npm run dev
```

## 构建与预览

```sh
npm run build
npm run preview
```

构建结果位于 `dist/`。构建会先做客户端构建，再用 `src/entry-server.js` 预渲染首页、Essays 列表与文章页，并生成 Markdown、RSS、sitemap、`llms.txt`、`llms-full.txt` 与 `essays/index.json`。生产环境部署该目录，不能直接发布源码根目录或双击 `index.html`。

## 修改内容

- `src/views/HomeView.vue`：个人介绍、项目、近况、联系方式；项目列表在 `projects` 数组中，`featured: true` 为主推项目。
- `src/content/essays/*.md`：Essays 正文与 front matter，是文章页面、Markdown 输出、RSS、llms 文件和列表的唯一数据源。新增文章时添加 `.en.md`、`.zh.md` 或只添加其中一种即可；`externalLinks` 维护外部发表地址。目录由 H2/H3 自动生成，图片查看器、分享与二维码自动启用。可选 front matter：`embed: "ring"` 在第一个二级标题前嵌入 `RingDemo`；`authorMark: human|none` 控制文章末尾的真人作者标识（默认 `none`，只有明确写 `human` 才显示）；`license` 默认 `all-rights-reserved`，也可设为 `cc-by-4.0`、`cc-by-nc-4.0` 或 `cc-by-nc-nd-4.0`；`writing: human-only` 仅在全文确由人工撰写时使用。独立作者标识文件为 `public/brand/human-author.svg`。
- `scripts/essays.js`：解析 front matter、渲染正文、生成 SEO 结构化数据。
- `scripts/prerender.js`：生产构建后预渲染页面并生成 `/essays/*.md`、`/essays/feed.xml`、`/essays/index.json`、`sitemap.xml`、`llms.txt`、`llms-full.txt`。
- `scripts/indexnow.js`：`npm run indexnow` 向 IndexNow 提交本站公开页面。
- `src/style.css`：主题颜色、字体、布局和响应式样式。
- `src/components/ThemeSwitcher.vue`：主题选择及本地保存。
- `src/lib/insights.js`：匿名访客标识、PV 上报（可见 1 秒后触发、幂等、不无限重试）、公开 API 客户端；`src/lib/i18n.js`：新增组件的中英文文案。
- `src/components/{SiteStats,ArticleViews,LikeButton,CommentSection,CommentComposer,TurnstileWidget}.vue`：Footer 统计、文章阅读量、点赞、评论与留言表单。
- `src/views/{GuestbookView,PrivacyView,CopyrightView}.vue`：双语留言板、隐私/退出统计与版权说明页面；`src/components/EssayColophon.vue` 及同系列文章目录、分享、图片查看器组件由所有文章复用。
- `backend/`：Go + SQLite WAL 后端与运维部署文件（`deploy/`）；`insights/`：BillW Insights 管理后台（Vue 3，独立构建并嵌入后端二进制）。
- `.github/workflows/backend.yml`：后端测试、构建与低权限部署（仅 `backend/**`、`insights/**` 变更触发）。
- `avatar.jpg`：原始头像；页面实际加载 `avatar-152.jpg` / `avatar-304.jpg`（按 1x/2x 裁切压缩，源图变更后需重新生成）。
- `public/essays/`：Essays 封面，`.jpg` 供社交预览，`.webp` 供页面响应式加载。
- `public/og.png`：1200×630 社交预览图（Open Graph / Twitter Card）。
- `vercel.json`：静态资源长缓存、Markdown / llms / JSON 响应类型与基础安全响应头。

## 搜索引擎与 AI 抓取

- `robots.txt` 允许所有爬虫访问公开内容，未设置 `noindex`、`X-Robots-Tag` 或针对 AI User-Agent 的拒绝规则。
- `sitemap.xml` 包含首页、Essays 列表与全部文章版本；`llms.txt`、`llms-full.txt` 和 `essays/index.json` 由文章数据自动生成。
- IndexNow：`npm run indexnow` 提交首页、Essays 列表与文章页面；密钥文件位于 `public/`，线上可通过 `https://www.billw.top/<key>.txt` 校验。
- Google Search Console：验证站点后，在 **索引 → Sitemap** 提交 `https://www.billw.top/sitemap.xml`，再用 **网址检查** 请求编入索引。
- Bing Webmaster Tools：验证站点后，在 **Sitemaps** 提交同一地址；IndexNow 提交记录可在 **IndexNow** 面板查看。

当然，你愿意的话可以自己改。
## 部署

线上站点 <https://www.billw.top> 由 Vercel 托管，仓库关联 `main` 分支。推送到 `main` 后 Vercel 会自动执行 `npm run build` 并发布 `dist/`。前端生产构建默认请求 `https://api.billw.top`；仅在生产域名（`www.billw.top`、`billw.top`）启用页面统计，Vercel Preview 与本地开发不会上报。

后端与管理后台部署在首尔 VPS（Nginx 反代 `api.billw.top` 与 `insights.billw.top`），由 `main` 分支的后端工作流独立部署：测试 → 构建管理后台并嵌入 Go 二进制 → 通过低权限 `billwdeploy` 账户上传 → 备份 → 迁移 → 切换 → 健康检查（失败自动回滚）。部署结构、统计口径、备份恢复与排障见 [backend/README.md](backend/README.md)。

其他托管平台默认使用根路径 `/`；部署在子路径时通过 `VITE_BASE_PATH=/your-path/ npm run build` 指定。
