import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { AUTHOR, ESSAYS_PATH, FEED_PATH, SITE_URL, loadEssays } from './essays.js'
import { qrSvg } from './qr.js'
import { accountHead, copyrightHead, guestbookHead, homeHead, notFoundHead, ownerHead, privacyHead, verifyHead } from '../src/lib/head.js'

const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const distDir = path.join(projectRoot, 'dist')
const ssrDir = path.join(projectRoot, 'dist-ssr')

const { render } = await import(pathToFileURL(path.join(ssrDir, 'entry-server.js')).href)
const { essays, works, indexHead } = loadEssays()

const manifestPath = path.join(distDir, '.vite/manifest.json')
const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8'))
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
  if (head.robots) tags.push(`<meta name="robots" content="${escapeHtml(head.robots)}" />`)
  if (head.copyright) tags.push(`<meta name="copyright" content="${escapeHtml(head.copyright)}" />`)
  if (head.canonical) tags.push(`<link rel="canonical" href="${escapeHtml(head.canonical)}" />`)
  if (head.markdown) {
    tags.push(
      `<link rel="alternate" type="text/markdown" href="${escapeHtml(head.markdown)}" title="Markdown" />`,
    )
  }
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
  if (og.imageType) tags.push(`<meta property="og:image:type" content="${escapeHtml(og.imageType)}" />`)
  if (og.imageAlt) tags.push(`<meta property="og:image:alt" content="${escapeHtml(og.imageAlt)}" />`)
  if (og.locale) tags.push(`<meta property="og:locale" content="${escapeHtml(og.locale)}" />`)
  for (const locale of og.localeAlternate ?? []) {
    tags.push(`<meta property="og:locale:alternate" content="${escapeHtml(locale)}" />`)
  }
  if (og.publishedTime) {
    tags.push(`<meta property="article:published_time" content="${escapeHtml(og.publishedTime)}" />`)
  }
  if (og.modifiedTime) {
    tags.push(`<meta property="article:modified_time" content="${escapeHtml(og.modifiedTime)}" />`)
  }

  if (twitter.card) tags.push(`<meta name="twitter:card" content="${escapeHtml(twitter.card)}" />`)
  if (twitter.site) tags.push(`<meta name="twitter:site" content="${escapeHtml(twitter.site)}" />`)
  if (twitter.creator) tags.push(`<meta name="twitter:creator" content="${escapeHtml(twitter.creator)}" />`)
  if (twitter.title) tags.push(`<meta name="twitter:title" content="${escapeHtml(twitter.title)}" />`)
  if (twitter.description) {
    tags.push(`<meta name="twitter:description" content="${escapeHtml(twitter.description)}" />`)
  }
  if (twitter.image) tags.push(`<meta name="twitter:image" content="${escapeHtml(twitter.image)}" />`)
  if (twitter.imageAlt) tags.push(`<meta name="twitter:image:alt" content="${escapeHtml(twitter.imageAlt)}" />`)

  if (head.jsonLd) {
    tags.push(
      `<script type="application/ld+json" data-page-head>${JSON.stringify(head.jsonLd).replace(/</g, '\\u003c')}</script>`,
    )
  }

  return tags.join('\n    ')
}

// Start the exact route's modules alongside the entry, even on a cold deep link.
// Follow static imports only; following dynamicImports would fetch every edition.
function preloadLinks(modules) {
  const files = new Set()
  function visit(key) {
    const chunk = manifest[key]
    if (!chunk) throw new Error(`Missing route chunk: ${key}`)
    if (chunk.isEntry || files.has(chunk.file)) return
    files.add(chunk.file)
    for (const child of chunk.imports ?? []) visit(child)
  }
  modules.forEach(visit)
  const base = (process.env.VITE_BASE_PATH || '/').replace(/\/?$/, '/')
  return [...files].map(file =>
    `<link rel="modulepreload" crossorigin href="${escapeHtml(base + file)}" />\n    `
  ).join('')
}

function buildPage(head, html, modules = []) {
  return template
    .replace('<html lang="en">', `<html lang="${escapeHtml(head.htmlLang ?? 'en')}">`)
    .replace('<script type="module"', tag => preloadLinks(modules) + tag)
    .replace(seoPattern, () => `<!-- seo -->\n    ${renderHead(head)}\n    <!-- /seo -->`)
    .replace('<div id="app"></div>', () => `<div id="app">${html}</div>`)
}

function writeFile(relativePath, contents) {
  const target = path.join(distDir, relativePath)
  fs.mkdirSync(path.dirname(target), { recursive: true })
  fs.writeFileSync(target, contents)
}

const pages = [
  { url: '/404.html', head: notFoundHead, output: '404.html' },
  { url: '/', head: homeHead, output: 'index.html' },
  { url: ESSAYS_PATH, head: indexHead, modules: ['src/views/EssaysView.vue'], output: 'essays/index.html' },
  ...essays.map((essay) => ({
    url: essay.path,
    head: essay.head,
    modules: ['src/views/EssayView.vue', `virtual:edition${essay.path}`],
    output: `${essay.path.slice(1)}/index.html`,
  })),
  { url: '/guestbook', head: guestbookHead('en'), modules: ['src/views/GuestbookView.vue'], output: 'guestbook/index.html' },
  { url: '/guestbook/zh', head: guestbookHead('zh'), modules: ['src/views/GuestbookView.vue'], output: 'guestbook/zh/index.html' },
  { url: '/privacy', head: privacyHead('en'), modules: ['src/views/PrivacyView.vue'], output: 'privacy/index.html' },
  { url: '/privacy/zh', head: privacyHead('zh'), modules: ['src/views/PrivacyView.vue'], output: 'privacy/zh/index.html' },
  { url: '/copyright', head: copyrightHead('en'), modules: ['src/views/CopyrightView.vue'], output: 'copyright/index.html' },
  { url: '/copyright/zh', head: copyrightHead('zh'), modules: ['src/views/CopyrightView.vue'], output: 'copyright/zh/index.html' },
  { url: '/verify', head: verifyHead('en'), modules: ['src/views/VerifyView.vue'], output: 'verify/index.html' },
  { url: '/verify/zh', head: verifyHead('zh'), modules: ['src/views/VerifyView.vue'], output: 'verify/zh/index.html' },
  { url: '/account', head: accountHead('en'), modules: ['src/views/AccountView.vue'], output: 'account/index.html' },
  { url: '/account/zh', head: accountHead('zh'), modules: ['src/views/AccountView.vue'], output: 'account/zh/index.html' },
  { url: '/owner', head: ownerHead(), modules: ['src/views/OwnerView.vue'], output: 'owner/index.html' },
]

for (const page of pages) {
  const html = await render(page.url)
  writeFile(page.output, buildPage(page.head, html, page.modules))
}

for (const essay of essays) {
  writeFile(essay.markdownPath.slice(1), essay.raw)
  // QR code for the canonical URL, generated at build time next to the page.
  writeFile(`${essay.path.slice(1)}/qr.svg`, qrSvg(`${SITE_URL}${essay.path}`))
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
    <copyright>Copyright © ${new Date().getFullYear()} ${escapeXml(AUTHOR)}. All Rights Reserved.</copyright>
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
    <lastmod>${latestUpdate}</lastmod>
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
  // Mirror the page head: only languages that exist, plus x-default pointing
  // at a real edition (English when present, otherwise the Chinese original).
  const alternates = essay.head.alternates
    .map(
      (alternate) =>
        `\n    <xhtml:link rel="alternate" hreflang="${escapeXml(alternate.hreflang)}" href="${escapeXml(alternate.href)}" />`,
    )
    .join('')
  const imagePath = essay.cover || essay.shareImage
  const imageAlt = essay.cover ? essay.coverAlt : essay.shareAlt
  const image = `\n    <image:image>
      <image:loc>${escapeXml(`${SITE_URL}${imagePath}`)}</image:loc>
      <image:caption>${escapeXml(imageAlt)}</image:caption>
      <image:title>${escapeXml(essay.title)}</image:title>
    </image:image>`
  sitemapEntries.push(`  <url>
    <loc>${SITE_URL}${essay.path}</loc>
    <lastmod>${essay.updatedAt}</lastmod>${alternates}
    <changefreq>yearly</changefreq>
    <priority>0.7</priority>${image}
  </url>`)
}

for (const page of [
  { en: '/guestbook', zh: '/guestbook/zh' },
  { en: '/privacy', zh: '/privacy/zh' },
  { en: '/copyright', zh: '/copyright/zh' },
]) {
  sitemapEntries.push(`  <url>
    <loc>${SITE_URL}${page.en}</loc>
    <lastmod>${latestUpdate}</lastmod>
    <xhtml:link rel="alternate" hreflang="en" href="${SITE_URL}${page.en}" />
    <xhtml:link rel="alternate" hreflang="zh-CN" href="${SITE_URL}${page.zh}" />
    <xhtml:link rel="alternate" hreflang="x-default" href="${SITE_URL}${page.en}" />
    <changefreq>monthly</changefreq>
    <priority>0.5</priority>
  </url>`)
  sitemapEntries.push(`  <url>
    <loc>${SITE_URL}${page.zh}</loc>
    <lastmod>${latestUpdate}</lastmod>
    <xhtml:link rel="alternate" hreflang="en" href="${SITE_URL}${page.en}" />
    <xhtml:link rel="alternate" hreflang="zh-CN" href="${SITE_URL}${page.zh}" />
    <xhtml:link rel="alternate" hreflang="x-default" href="${SITE_URL}${page.en}" />
    <changefreq>monthly</changefreq>
    <priority>0.5</priority>
  </url>`)
}

const sitemap = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml" xmlns:image="http://www.google.com/schemas/sitemap-image/1.1">
${sitemapEntries.join('\n')}
</urlset>
`

writeFile('sitemap.xml', sitemap)

function editionLabel(essay) {
  return essay.language === 'zh' ? 'Simplified Chinese edition' : 'English edition'
}

const llmsEssayLines = essays
  .map((essay) =>
    [
      `- ${SITE_URL}${essay.path}: ${editionLabel(essay)}, complete article.`,
      `  - Markdown: ${essay.markdownUrl}`,
      ...essay.externalLinks.map((link) => `  - Also published on ${link.label}: ${link.url}`),
    ].join('\n'),
  )
  .join('\n')

const externalLines = essays
  .flatMap((essay) =>
    essay.externalLinks.map((link) => `- ${link.url} — ${editionLabel(essay)}, ${link.label}.`),
  )
  .join('\n')

const llms = `# ${AUTHOR}

> Official personal website of BillW Gong, containing projects and original essays.

## Pages

- [Home](${SITE_URL}/): Personal site, projects, and contact details.
- [Essays](${SITE_URL}${ESSAYS_PATH}): All essays, with English and Simplified Chinese editions.
- [Guestbook](${SITE_URL}/guestbook): Public guestbook with English and Simplified Chinese pages.
- [Privacy](${SITE_URL}/privacy): How anonymous page-view statistics and interactions handle data.
- [Copyright](${SITE_URL}/copyright): How essays, photographs and code may be shared, quoted or reused (English and Simplified Chinese).
- [Essays RSS feed](${SITE_URL}${FEED_PATH}): Single feed covering every essay version.
- [Essay index (JSON)](${SITE_URL}${ESSAYS_PATH}/index.json): Machine-readable map of every edition, its Markdown file and external publications.

## Essays

${llmsEssayLines}

## External publications

${externalLines}

## Full text

- ${SITE_URL}/llms-full.txt: Complete public essay texts with official, Markdown and external URLs.
`

writeFile('llms.txt', llms)

const llmsFullSections = essays.map((essay) => {
  const metaLines = [
    `- Language: ${essay.htmlLang}`,
    `- Official URL: ${SITE_URL}${essay.path}`,
    `- Markdown: ${essay.markdownUrl}`,
    `- Published: ${essay.publishedAt}`,
    `- Copyright: ${essay.copyrightNotice}`,
    `- License: ${essay.licenseUrl}`,
  ]

  if (essay.externalLinks.length) {
    metaLines.push('- Also published on:')
    for (const link of essay.externalLinks) metaLines.push(`  - ${link.label}: ${link.url}`)
  }

  return `## ${essay.title} — ${editionLabel(essay)}

${metaLines.join('\n')}

<!-- article:${essay.translationGroup}:${essay.htmlLang}:start -->

${essay.raw.trimEnd()}

<!-- article:${essay.translationGroup}:${essay.htmlLang}:end -->`
})

const llmsFull = `# ${AUTHOR} — Essays (full text)

> Complete public essay texts from ${SITE_URL}. Every edition below includes its official URL, Markdown URL and external publication links. This file is generated from the same source as the website.

${llmsFullSections.join('\n\n---\n\n')}
`

writeFile('llms-full.txt', llmsFull)

const essaysIndex = {
  author: AUTHOR,
  site: SITE_URL,
  essays: works.map((work) => ({
    id: work.id,
    editions: work.editions.map((edition) => ({
      language: edition.htmlLang,
      title: edition.title,
      url: `${SITE_URL}${edition.path}`,
      markdown: edition.markdownUrl,
      publishedAt: edition.publishedAt,
      externalUrls: edition.externalLinks.map((link) => link.url),
    })),
  })),
}

writeFile('essays/index.json', `${JSON.stringify(essaysIndex, null, 2)}\n`)

fs.unlinkSync(manifestPath)
fs.rmSync(ssrDir, { recursive: true, force: true })

console.log(`Prerendered ${pages.length} pages, ${essays.length} markdown files, llms.txt, llms-full.txt and essays/index.json.`)
