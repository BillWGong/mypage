import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { AUTHOR, ESSAYS_PATH, SITE_URL, imageSize, loadEssays } from './essays.js'
import { homeHead } from '../src/lib/head.js'

// Validates the prerendered HTML that crawlers receive. Runs after every build
// so new essays fail the build instead of shipping broken social cards.
const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const distDir = path.join(projectRoot, 'dist')
const { essays, indexHead } = loadEssays()

const failures = []
const expect = (condition, message) => {
  if (!condition) failures.push(message)
}

function decode(value) {
  return value
    .replace(/&quot;/g, '"')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, '&')
}

function parseHead(html) {
  const head = html.slice(0, html.indexOf('</head>'))
  const metas = [...head.matchAll(/<meta\s+([^>]+?)\s*\/?>/g)].map((match) => {
    const attrs = {}
    for (const attr of match[1].matchAll(/([a-z:-]+)="([^"]*)"/g)) attrs[attr[1]] = decode(attr[2])
    return attrs
  })
  return { head, metas }
}

function metaValues(metas, attribute, key) {
  return metas.filter((meta) => meta[attribute] === key).map((meta) => meta.content)
}

function checkImageUrl(url, label, declared) {
  expect(url.startsWith(`${SITE_URL}/`), `${label}: image URL must be absolute HTTPS on ${SITE_URL}: ${url}`)
  const relative = url.slice(SITE_URL.length).split(/[?#]/)[0]
  const file = path.join(distDir, relative)
  if (!fs.existsSync(file)) {
    failures.push(`${label}: image missing from dist: ${relative}`)
    return
  }
  const actual = imageSize(file)
  if (declared.width) expect(String(declared.width) === String(actual.width), `${label}: og:image:width ${declared.width} != ${actual.width}`)
  if (declared.height) expect(String(declared.height) === String(actual.height), `${label}: og:image:height ${declared.height} != ${actual.height}`)
  if (declared.type) expect(declared.type === actual.type, `${label}: og:image:type ${declared.type} != ${actual.type}`)
  return actual
}

const ogMap = {
  title: 'og:title',
  description: 'og:description',
  url: 'og:url',
  image: 'og:image',
  imageWidth: 'og:image:width',
  imageHeight: 'og:image:height',
  imageType: 'og:image:type',
  imageAlt: 'og:image:alt',
  locale: 'og:locale',
  publishedTime: 'article:published_time',
  modifiedTime: 'article:modified_time',
}
const twitterMap = {
  card: 'twitter:card',
  site: 'twitter:site',
  creator: 'twitter:creator',
  title: 'twitter:title',
  description: 'twitter:description',
  image: 'twitter:image',
  imageAlt: 'twitter:image:alt',
}

function checkPage(page) {
  const { head, essay } = page
  const label = page.label
  const file = path.join(distDir, page.output)
  if (!fs.existsSync(file)) {
    failures.push(`${label}: missing built file ${page.output}`)
    return
  }
  const html = fs.readFileSync(file, 'utf8')
  const { head: headHtml, metas } = parseHead(html)

  // Title, lang, description, canonical.
  const titles = [...headHtml.matchAll(/<title>([\s\S]*?)<\/title>/g)].map((match) => decode(match[1]))
  expect(titles.length === 1 && titles[0] === head.title, `${label}: <title> mismatch`)
  const lang = /<html lang="([^"]+)"/.exec(html)?.[1]
  expect(lang === (head.htmlLang ?? 'en'), `${label}: html lang ${lang} != ${head.htmlLang ?? 'en'}`)
  expect(metaValues(metas, 'name', 'description').length === 1 && metaValues(metas, 'name', 'description')[0] === head.description, `${label}: description mismatch`)
  expect(metaValues(metas, 'name', 'viewport').length === 1, `${label}: viewport must appear once`)
  const canonicals = [...headHtml.matchAll(/<link rel="canonical" href="([^"]*)"/g)].map((match) => decode(match[1]))
  expect(canonicals.length === 1 && canonicals[0] === head.canonical, `${label}: canonical mismatch`)

  // Open Graph.
  expect(metaValues(metas, 'property', 'og:type').length === 1 && metaValues(metas, 'property', 'og:type')[0] === head.type, `${label}: og:type mismatch`)
  expect(metaValues(metas, 'property', 'og:site_name')[0] === AUTHOR, `${label}: og:site_name mismatch`)
  for (const [field, key] of Object.entries(ogMap)) {
    const expected = head.og?.[field] ?? ''
    const values = metaValues(metas, 'property', key)
    if (expected === '') {
      expect(values.length === 0, `${label}: unexpected ${key}`)
    } else {
      expect(values.length === 1, `${label}: ${key} must appear exactly once (found ${values.length})`)
      expect(values[0] === String(expected), `${label}: ${key} expected "${expected}", got "${values[0]}"`)
    }
  }
  for (const locale of head.og?.localeAlternate ?? []) {
    expect(metaValues(metas, 'property', 'og:locale:alternate').includes(locale), `${label}: missing og:locale:alternate ${locale}`)
  }

  // X / Twitter cards.
  for (const [field, key] of Object.entries(twitterMap)) {
    const expected = head.twitter?.[field] ?? ''
    const values = metaValues(metas, 'name', key)
    if (expected === '') {
      expect(values.length === 0, `${label}: unexpected ${key}`)
    } else {
      expect(values.length === 1, `${label}: ${key} must appear exactly once (found ${values.length})`)
      expect(values[0] === String(expected), `${label}: ${key} expected "${expected}", got "${values[0]}"`)
    }
  }
  if (head.twitter?.image) {
    expect(metaValues(metas, 'name', 'twitter:card')[0] === 'summary_large_image', `${label}: card must be summary_large_image`)
    expect(head.twitter.image === head.og?.image, `${label}: twitter:image must match og:image`)
    expect(Boolean(head.twitter.imageAlt), `${label}: twitter:image:alt is required`)
  }

  // Social image bytes must exist in dist and match the declared dimensions.
  if (head.og?.image) {
    checkImageUrl(head.og.image, label, {
      width: head.og.imageWidth,
      height: head.og.imageHeight,
      type: head.og.imageType,
    })
  }

  // hreflang alternates.
  const alternates = [...headHtml.matchAll(/<link rel="alternate" hreflang="([^"]+)" href="([^"]*)"/g)].map((match) => `${match[1]} ${decode(match[2])}`)
  expect(
    alternates.join('|') === (head.alternates ?? []).map((item) => `${item.hreflang} ${item.href}`).join('|'),
    `${label}: hreflang alternates mismatch`,
  )

  // JSON-LD must mirror the head and carry a complete ImageObject for articles.
  const ld = [...headHtml.matchAll(/<script type="application\/ld\+json" data-page-head>([\s\S]*?)<\/script>/g)]
  expect(ld.length === 1, `${label}: expected one JSON-LD block`)
  if (ld.length === 1) {
    let parsed = null
    try {
      parsed = JSON.parse(ld[0][1])
    } catch (error) {
      failures.push(`${label}: invalid JSON-LD: ${error.message}`)
    }
    if (parsed) {
      expect(JSON.stringify(parsed) === JSON.stringify(head.jsonLd), `${label}: JSON-LD mismatch`)
      if (essay) {
        const image = Array.isArray(parsed.image) ? parsed.image[0] : parsed.image
        expect(parsed['@type'] === 'Article', `${label}: JSON-LD @type must be Article`)
        expect(image?.['@type'] === 'ImageObject', `${label}: JSON-LD image must be an ImageObject`)
        expect(image?.url === head.og.image, `${label}: JSON-LD image.url mismatch`)
        expect(image?.width === head.og.imageWidth && image?.height === head.og.imageHeight, `${label}: JSON-LD image dimensions mismatch`)
        expect(image?.caption === head.og.imageAlt, `${label}: JSON-LD image.caption mismatch`)
      }
    }
  }

  // Every <img> in the prerendered article body needs meaningful alt text.
  if (essay?.cover) {
    const imgs = [...html.matchAll(/<img\s[^>]*>/g)].map((match) => match[0])
    expect(imgs.length > 0, `${label}: article cover image missing from HTML`)
    for (const img of imgs) {
      const alt = /alt="([^"]*)"/.exec(img)?.[1] ?? ''
      expect(decode(alt).trim().length > 0, `${label}: <img> without alt text: ${img.slice(0, 80)}`)
    }
    expect(imgs.some((img) => decode(/alt="([^"]*)"/.exec(img)?.[1] ?? '') === essay.coverAlt), `${label}: cover alt text not rendered`)
  }
  return metaValues(metas, 'name', 'twitter:image:alt')[0]
}

const pages = [
  { output: 'index.html', head: homeHead, label: 'home' },
  { output: `${ESSAYS_PATH.slice(1)}/index.html`, head: indexHead, label: 'essays index' },
  ...essays.map((essay) => ({
    output: `${essay.path.slice(1)}/index.html`,
    head: essay.head,
    essay,
    label: `essay ${essay.language}:${essay.slug}`,
  })),
]

for (const page of pages) checkPage(page)

// Sitemap: every edition must be listed with its localized image entry.
const escapeXml = (value) =>
  String(value).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&apos;')
const sitemap = fs.readFileSync(path.join(distDir, 'sitemap.xml'), 'utf8')
expect(sitemap.includes('xmlns:image="http://www.google.com/schemas/sitemap-image/1.1"'), 'sitemap: missing image namespace')
for (const essay of essays) {
  const imagePath = essay.cover || essay.shareImage
  expect(sitemap.includes(`<loc>${escapeXml(`${SITE_URL}${essay.path}`)}</loc>`), `sitemap: missing ${essay.path}`)
  expect(sitemap.includes(`<image:loc>${escapeXml(`${SITE_URL}${imagePath}`)}</image:loc>`), `sitemap: missing image for ${essay.path}`)
  expect(
    sitemap.includes(`<image:caption>${escapeXml(essay.cover ? essay.coverAlt : essay.shareAlt)}</image:caption>`),
    `sitemap: missing localized caption for ${essay.path}`,
  )
}
const robots = fs.readFileSync(path.join(distDir, 'robots.txt'), 'utf8')
expect(robots.includes(`Sitemap: ${SITE_URL}/sitemap.xml`), 'robots.txt: sitemap reference missing')

if (failures.length) {
  console.error(`SEO check failed with ${failures.length} problem(s):`)
  for (const failure of failures) console.error(`  - ${failure}`)
  process.exit(1)
}

console.log(`SEO check passed: ${pages.length} pages, ${essays.length} essay editions, ${essays.length} sitemap image entries.`)
