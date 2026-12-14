# BillW's personal page

Vue 3 + Vite 个人主页。保留 Spectral 衬线字体、简洁排版及明暗配色，支持跟随系统或手动选择主题。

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
- `src/content/essays/*.md`：Essays 正文与 front matter，是文章页面、Markdown 输出、RSS、llms 文件和列表的唯一数据源。新增文章时添加同名 `.en.md` / `.zh.md` 即可；`externalLinks` 维护外部发表地址。
- `scripts/essays.js`：解析 front matter、渲染正文、生成 SEO 结构化数据。
- `scripts/prerender.js`：生产构建后预渲染页面并生成 `/essays/*.md`、`/essays/feed.xml`、`/essays/index.json`、`sitemap.xml`、`llms.txt`、`llms-full.txt`。
- `scripts/indexnow.js`：`npm run indexnow` 向 IndexNow 提交本站公开页面。
- `src/style.css`：主题颜色、字体、布局和响应式样式。
- `src/components/ThemeSwitcher.vue`：主题选择及本地保存。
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

## 部署

线上站点 <https://www.billw.top> 由 Vercel 托管，仓库关联 `main` 分支。推送到 `main` 后 Vercel 会自动执行 `npm run build` 并发布 `dist/`。

其他托管平台默认使用根路径 `/`；部署在子路径时通过 `VITE_BASE_PATH=/your-path/ npm run build` 指定。

仓库不再包含 GitHub Pages 工作流（该仓库未启用 Pages）。若以后想改用 GitHub Pages，需要在 **Settings → Pages → Source** 选择 **GitHub Actions**，并重新添加构建发布工作流。
