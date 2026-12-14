import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { AUTHOR, ESSAYS_PATH, FEED_PATH, SITE_URL, loadEssays } from './essays.js'

const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const distDir = path.join(projectRoot, 'dist')
const ssrDir = path.join(projectRoot, 'dist-ssr')

const { render } = await import(pathToFileURL(path.join(ssrDir, 'entry-server.js')).href)
const { essays, indexHead } = loadEssays()

const template = fs.readFileSync(path.join(distDir, 'index.html'), 'utf8')
const seoPattern = /<!-- seo -->[\s\S]*?<!-- \/seo -->/
if (!seoPattern.test(template)) throw new Error('dist/index.html is missing the <!-- seo --> markers')

function escapeHtml(value) {
  return String(value)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

function renderHead(head) {
  const og = head.og ?? {}
  const twitter = head.twitter ?? {}
  const tags = [`<title>${escapeHtml(head.title)}</title>`]

  if (head.description) tags.push(`<meta name="description" content="${escapeHtml(head.description)}" />`)
  if (head.canonical) tags.push(`<link rel="canonical" href="${escapeHtml(head.canonical)}" />`)
  for (const alternate of head.alternates ?? []) {
    tags.push(
      `<link rel="alternate" hreflang="${escapeHtml(alternate.hreflang)}" href="${escapeHtml(alternate.href)}" />`,
    )
  }

  tags.push(`<meta property="og:type" content="${escapeHtml(head.type)}" />`)
  tags.push(`<meta property="og:site_name" content="${escapeHtml(AUTHOR)}" />`)
  if (og.title) tags.push(`<meta property="og:title" content="${escapeHtml(og.title)}" />`)
  if (og.description) tags.push(`<meta property="og:description" content="${escapeHtml(og.description)}" />`)
  if (og.url) tags.push(`<meta property="og:url" content="${escapeHtml(og.url)}" />`)
  if (og.image) tags.push(`<meta property="og:image" content="${escapeHtml(og.image)}" />`)
  if (og.imageWidth) tags.push(`<meta property="og:image:width" content="${escapeHtml(og.imageWidth)}" />`)
  if (og.imageHeight) tags.push(`<meta property="og:image:height" content="${escapeHtml(og.imageHeight)}" />`)
  if (og.imageAlt) tags.push(`<meta property="og:image:alt" content="${escapeHtml(og.imageAlt)}" />`)
  if (og.locale) tags.push(`<meta property="og:locale" content="${escapeHtml(og.locale)}" />`)
  for (const locale of og.localeAlternate ?? []) {
    tags.push(`<meta property="og:locale:alternate" content="${escapeHtml(locale)}" />`)
  }
  if (og.publishedTime) {
    tags.push(`<meta property="article:published_time" content="${escapeHtml(og.publishedTime)}" />`)
  }

  if (twitter.card) tags.push(`<meta name="twitter:card" content="${escapeHtml(twitter.card)}" />`)
  if (twitter.title) tags.push(`<meta name="twitter:title" content="${escapeHtml(twitter.title)}" />`)
  if (twitter.description) {
    tags.push(`<meta name="twitter:description" content="${escapeHtml(twitter.description)}" />`)
  }
  if (twitter.image) tags.push(`<meta name="twitter:image" content="${escapeHtml(twitter.image)}" />`)

  if (head.jsonLd) {
    tags.push(
      `<script type="application/ld+json" data-page-head>${JSON.stringify(head.jsonLd).replace(/</g, '\\u003c')}</script>`,
    )
  }

  return tags.join('\n    ')
}

function buildPage(head, html) {
  return template
    .replace(seoPattern, () => `<!-- seo -->\n    ${renderHead(head)}\n    <!-- /seo -->`)
    .replace('<div id="app"></div>', () => `<div id="app">${html}</div>`)
}

function writeFile(relativePath, contents) {
  const target = path.join(distDir, relativePath)
  fs.mkdirSync(path.dirname(target), { recursive: true })
  fs.writeFileSync(target, contents)
}

const pages = [
  { url: ESSAYS_PATH, head: indexHead, output: 'essays/index.html' },
  ...essays.map((essay) => ({
    url: essay.path,
    head: essay.head,
    output: `${essay.path.slice(1)}/index.html`,
  })),
]

for (const page of pages) {
  const html = await render(page.url)
  writeFile(page.output, buildPage(page.head, html))
}

for (const essay of essays) {
  writeFile(essay.markdownPath.slice(1), essay.raw)
}

function escapeXml(value) {
  return String(value)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;')
}

const latestUpdate = essays
  .map((essay) => essay.updatedAt)
  .sort()
  .at(-1)

const feedItems = essays
  .map(
    (essay) => `    <item>
      <title>${escapeXml(essay.title)}</title>
      <link>${SITE_URL}${essay.path}</link>
      <guid isPermaLink="true">${SITE_URL}${essay.path}</guid>
      <pubDate>${new Date(`${essay.publishedAt}T12:00:00+08:00`).toUTCString()}</pubDate>
      <dc:creator>${escapeXml(essay.author)}</dc:creator>
      <description>${escapeXml(essay.description)}</description>
    </item>`,
  )
  .join('\n')

const feed = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:dc="http://purl.org/dc/elements/1.1/">
  <channel>
    <title>${escapeXml(AUTHOR)} — Essays</title>
    <link>${SITE_URL}${ESSAYS_PATH}</link>
    <description>Essays by ${escapeXml(AUTHOR)}, in English and Simplified Chinese.</description>
    <atom:link href="${SITE_URL}${FEED_PATH}" rel="self" type="application/rss+xml" />
    <lastBuildDate>${new Date(`${latestUpdate}T12:00:00+08:00`).toUTCString()}</lastBuildDate>
${feedItems}
  </channel>
</rss>
`

writeFile(FEED_PATH.slice(1), feed)

const sitemapEntries = [
  `  <url>
    <loc>${SITE_URL}/</loc>
    <lastmod>2026-11-04</lastmod>
    <changefreq>monthly</changefreq>
    <priority>1.0</priority>
  </url>`,
  `  <url>
    <loc>${SITE_URL}${ESSAYS_PATH}</loc>
    <lastmod>${latestUpdate}</lastmod>
    <changefreq>monthly</changefreq>
    <priority>0.8</priority>
  </url>`,
]

for (const essay of essays) {
  const versions = essays.filter((candidate) => candidate.translationGroup === essay.translationGroup)
  const alternates = versions
    .map(
      (version) =>
        `\n    <xhtml:link rel="alternate" hreflang="${escapeXml(version.htmlLang)}" href="${SITE_URL}${version.path}" />`,
    )
    .join('')
  sitemapEntries.push(`  <url>
    <loc>${SITE_URL}${essay.path}</loc>
    <lastmod>${essay.updatedAt}</lastmod>${alternates}
    <changefreq>yearly</changefreq>
    <priority>0.7</priority>
  </url>`)
}

const sitemap = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">
${sitemapEntries.join('\n')}
</urlset>
`

writeFile('sitemap.xml', sitemap)

const essayLines = essays
  .map(
    (essay) => `- [${essay.title}](${SITE_URL}${essay.path}): ${
      essay.language === 'zh' ? 'Simplified Chinese edition' : 'English edition'
    }, published ${essay.publishedAt}.
  - [Markdown](${essay.markdownUrl})`,
  )
  .join('\n')

const llms = `# ${AUTHOR}

> ${AUTHOR} is a developer in Shenzhen, China. He builds open-source tools for developers and creators and writes occasional essays about work, memory, and the parts of a project worth doing again.

## Pages

- [Home](${SITE_URL}/): Personal site, projects, and contact details.
- [Essays](${SITE_URL}${ESSAYS_PATH}): All essays, with English and Simplified Chinese editions.
- [Essays RSS feed](${SITE_URL}${FEED_PATH}): Single feed covering every essay version.

## Essays

${essayLines}
`

writeFile('llms.txt', llms)

fs.rmSync(ssrDir, { recursive: true, force: true })

console.log(`Prerendered ${pages.length} pages and ${essays.length} markdown files.`)
