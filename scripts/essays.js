import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import MarkdownIt from 'markdown-it'
import { TWITTER_HANDLE } from '../src/lib/head.js'

const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')

export const CONTENT_DIR = path.join(projectRoot, 'src/content/essays')
export const PUBLIC_DIR = path.join(projectRoot, 'public')
export const SITE_URL = 'https://www.billw.top'
export const AUTHOR = 'BillW Gong'
export const ESSAYS_PATH = '/essays'
export const FEED_PATH = '/essays/feed.xml'
export const PERSON_ID = `${SITE_URL}/#person`
export const ESSAYS_COLLECTION_ID = `${SITE_URL}${ESSAYS_PATH}#collection`
// Share card fallback when an essay has no cover of its own.
export const DEFAULT_SHARE_IMAGE = '/og.png'
const DEFAULT_SHARE_ALT = {
  en: 'BillW Gong — developer & builder',
  zh: 'BillW Gong — 开发者与构建者',
}

const markdown = new MarkdownIt({
  html: false,
  linkify: false,
  typographer: false,
  breaks: false,
})

const LANGUAGES = {
  en: { htmlLang: 'en', label: 'English', ogLocale: 'en_US' },
  zh: { htmlLang: 'zh-CN', label: '简体中文', ogLocale: 'zh_CN' },
}

const requiredFields = [
  'id',
  'slug',
  'language',
  'translationGroup',
  'title',
  'description',
  'author',
  'publishedAt',
]

// Reads intrinsic dimensions straight from the file so social metadata always
// matches the bytes that are actually served (JPEG, PNG and WebP).
export function imageSize(file) {
  const buffer = fs.readFileSync(file)
  if (buffer.length > 24 && buffer.readUInt32BE(0) === 0x89504e47 && buffer.toString('ascii', 12, 16) === 'IHDR') {
    return { width: buffer.readUInt32BE(16), height: buffer.readUInt32BE(20), type: 'image/png' }
  }
  if (buffer.length > 4 && buffer[0] === 0xff && buffer[1] === 0xd8) {
    let offset = 2
    while (offset + 9 < buffer.length) {
      if (buffer[offset] !== 0xff) {
        offset += 1
        continue
      }
      const marker = buffer[offset + 1]
      if (marker >= 0xc0 && marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(marker)) {
        return { height: buffer.readUInt16BE(offset + 5), width: buffer.readUInt16BE(offset + 7), type: 'image/jpeg' }
      }
      if (marker === 0xd8 || marker === 0xd9 || (marker >= 0xd0 && marker <= 0xd7)) {
        offset += 2
        continue
      }
      offset += 2 + buffer.readUInt16BE(offset + 2)
    }
  }
  if (buffer.length > 30 && buffer.toString('ascii', 0, 4) === 'RIFF' && buffer.toString('ascii', 8, 12) === 'WEBP') {
    const format = buffer.toString('ascii', 12, 16)
    if (format === 'VP8X') return { width: 1 + buffer.readUIntLE(24, 3), height: 1 + buffer.readUIntLE(27, 3), type: 'image/webp' }
    if (format === 'VP8 ') return { width: buffer.readUInt16LE(26) & 0x3fff, height: buffer.readUInt16LE(28) & 0x3fff, type: 'image/webp' }
    if (format === 'VP8L') {
      const bits = buffer.readUInt32LE(21)
      return { width: (bits & 0x3fff) + 1, height: ((bits >> 14) & 0x3fff) + 1, type: 'image/webp' }
    }
  }
  throw new Error(`Unsupported or unreadable image: ${file}`)
}

function requirePublicImage(relativePath, context) {
  if (typeof relativePath !== 'string' || !relativePath.startsWith('/')) {
    throw new Error(`${context}: image path must be root-relative (e.g. "/essays/slug/cover.jpg")`)
  }
  const file = path.join(PUBLIC_DIR, relativePath)
  if (!file.startsWith(PUBLIC_DIR + path.sep) || !fs.existsSync(file)) {
    throw new Error(`${context}: image not found under public/: ${relativePath}`)
  }
  return imageSize(file)
}

export function essayFiles() {
  return fs
    .readdirSync(CONTENT_DIR)
    .filter((name) => name.endsWith('.md'))
    .sort()
    .map((name) => path.join(CONTENT_DIR, name))
}

function parseFrontMatter(file, text) {
  const match = /^---\n([\s\S]*?)\n---\n?/.exec(text)
  if (!match) throw new Error(`${file}: missing front matter`)

  const meta = {}
  for (const line of match[1].split('\n')) {
    if (!line.trim() || line.startsWith('#')) continue
    const separator = line.indexOf(':')
    if (separator === -1) throw new Error(`${file}: bad front matter line "${line}"`)
    const key = line.slice(0, separator).trim()
    let value = line.slice(separator + 1).trim()
    if (value.startsWith('"') || value.startsWith('[')) value = JSON.parse(value)
    else if (value === 'true') value = true
    else if (value === 'false') value = false
    meta[key] = value
  }

  for (const field of requiredFields) {
    if (meta[field] === undefined || meta[field] === '') {
      throw new Error(`${file}: missing "${field}" in front matter`)
    }
  }

  return { meta, article: text.slice(match[0].length) }
}

function extractArticleBody(article, meta, file) {
  const lines = article.replace(/^\n+/, '').split('\n')
  if (lines[0] !== `# ${meta.title}`) {
    throw new Error(`${file}: first line must be "# ${meta.title}"`)
  }

  let index = 1
  while (lines[index] === '') index += 1
  if (lines[index] !== meta.author) {
    throw new Error(`${file}: expected author line "${meta.author}" after the title`)
  }

  index += 1
  while (lines[index] === '') index += 1
  return lines.slice(index).join('\n').trimEnd()
}

function formatDate(isoDate) {
  return new Intl.DateTimeFormat('en-US', {
    year: 'numeric',
    month: 'long',
    day: 'numeric',
    timeZone: 'UTC',
  }).format(new Date(`${isoDate}T00:00:00Z`))
}

function buildHead(essay, versions) {
  const canonical = `${SITE_URL}${essay.path}`
  const image = `${SITE_URL}${essay.shareImage}`
  const alternates = versions.map((version) => ({
    hreflang: version.htmlLang,
    href: `${SITE_URL}${version.path}`,
  }))
  const defaultVersion = versions.find((version) => version.language === 'en') ?? versions[0]
  alternates.push({ hreflang: 'x-default', href: `${SITE_URL}${defaultVersion.path}` })

  return {
    htmlLang: essay.htmlLang,
    title: `${essay.title} — ${AUTHOR}`,
    description: essay.description,
    canonical,
    type: 'article',
    markdown: essay.markdownUrl,
    alternates,
    og: {
      title: essay.title,
      description: essay.description,
      url: canonical,
      image,
      imageWidth: essay.shareImageWidth,
      imageHeight: essay.shareImageHeight,
      imageType: essay.shareImageType,
      imageAlt: essay.shareAlt,
      locale: essay.ogLocale,
      localeAlternate: versions.filter((version) => version.id !== essay.id).map((version) => version.ogLocale),
      publishedTime: essay.publishedAt,
      modifiedTime: essay.updatedAt ?? essay.publishedAt,
    },
    twitter: {
      card: 'summary_large_image',
      site: TWITTER_HANDLE,
      creator: TWITTER_HANDLE,
      title: essay.title,
      description: essay.description,
      image,
      imageAlt: essay.shareAlt,
    },
    jsonLd: {
      '@context': 'https://schema.org',
      '@type': 'Article',
      '@id': `${canonical}#article`,
      headline: essay.title,
      description: essay.description,
      inLanguage: essay.htmlLang,
      datePublished: essay.publishedAt,
      dateModified: essay.updatedAt ?? essay.publishedAt,
      author: {
        '@type': 'Person',
        '@id': PERSON_ID,
        name: essay.author,
        url: `${SITE_URL}/`,
      },
      publisher: {
        '@type': 'Person',
        '@id': PERSON_ID,
        name: essay.author,
        url: `${SITE_URL}/`,
      },
      image: [
        {
          '@type': 'ImageObject',
          url: image,
          contentUrl: image,
          width: essay.shareImageWidth,
          height: essay.shareImageHeight,
          caption: essay.shareAlt,
        },
      ],
      url: canonical,
      mainEntityOfPage: { '@type': 'WebPage', '@id': canonical },
      isPartOf: {
        '@type': 'CollectionPage',
        '@id': ESSAYS_COLLECTION_ID,
        url: `${SITE_URL}${ESSAYS_PATH}`,
        name: 'Essays',
      },
      ...(essay.externalLinks.length ? { sameAs: essay.externalLinks.map((link) => link.url) } : {}),
    },
  }
}

function buildIndexHead(published) {
  const primary = published.find((essay) => essay.language === 'en') ?? published[0]
  const description =
    'Essays by BillW Gong on work, memory, and the parts of a project worth doing again. Available in English and Simplified Chinese.'
  const image = `${SITE_URL}${primary.shareImage}`

  return {
    title: `Essays — ${AUTHOR}`,
    description,
    canonical: `${SITE_URL}${ESSAYS_PATH}`,
    type: 'website',
    alternates: [],
    og: {
      title: `Essays — ${AUTHOR}`,
      description,
      url: `${SITE_URL}${ESSAYS_PATH}`,
      image,
      imageWidth: primary.shareImageWidth,
      imageHeight: primary.shareImageHeight,
      imageType: primary.shareImageType,
      imageAlt: primary.shareAlt,
      locale: 'en_US',
      localeAlternate: ['zh_CN'],
      publishedTime: '',
    },
    twitter: {
      card: 'summary_large_image',
      site: TWITTER_HANDLE,
      creator: TWITTER_HANDLE,
      title: `Essays — ${AUTHOR}`,
      description,
      image,
      imageAlt: primary.shareAlt,
    },
    jsonLd: {
      '@context': 'https://schema.org',
      '@type': 'CollectionPage',
      '@id': ESSAYS_COLLECTION_ID,
      name: 'Essays',
      url: `${SITE_URL}${ESSAYS_PATH}`,
      description,
      inLanguage: 'en',
      hasPart: published.map((essay) => ({
        '@type': 'Article',
        headline: essay.title,
        url: `${SITE_URL}${essay.path}`,
        inLanguage: essay.htmlLang,
      })),
    },
  }
}

export function loadEssays() {
  const published = essayFiles()
    .map((file) => {
      const text = fs.readFileSync(file, 'utf8').replace(/\r\n/g, '\n')
      const { meta, article } = parseFrontMatter(file, text)
      const language = LANGUAGES[meta.language]
      if (!language) throw new Error(`${file}: unsupported language "${meta.language}"`)

      const body = extractArticleBody(article, meta, file)
      const raw = `${article.replace(/^\n+/, '').trimEnd()}\n`
      const essayPath = meta.language === 'zh' ? `${ESSAYS_PATH}/${meta.slug}/zh` : `${ESSAYS_PATH}/${meta.slug}`
      const markdownPath = meta.language === 'zh' ? `${ESSAYS_PATH}/${meta.slug}/zh.md` : `${ESSAYS_PATH}/${meta.slug}.md`
      const externalLinks = Array.isArray(meta.externalLinks) ? meta.externalLinks : []

      for (const link of externalLinks) {
        if (!link || !link.label || !link.url || typeof link.label !== 'string' || typeof link.url !== 'string') {
          throw new Error(`${file}: each externalLinks entry needs a "label" and a "url"`)
        }
      }

      // The on-page cover is optional. When present it must carry alt text and
      // its declared dimensions must match the real file.
      const cover = typeof meta.cover === 'string' ? meta.cover : ''
      const coverAlt = typeof meta.coverAlt === 'string' ? meta.coverAlt : ''
      if (cover && !coverAlt) throw new Error(`${file}: "cover" needs "coverAlt" for image alt text`)
      if (!cover && coverAlt) throw new Error(`${file}: "coverAlt" is set without "cover"`)

      let coverImage = null
      if (cover) {
        coverImage = requirePublicImage(cover, file)
        if (meta.coverWidth !== undefined && Number(meta.coverWidth) !== coverImage.width) {
          throw new Error(`${file}: coverWidth is ${meta.coverWidth}, but public${cover} is ${coverImage.width}px wide`)
        }
        if (meta.coverHeight !== undefined && Number(meta.coverHeight) !== coverImage.height) {
          throw new Error(`${file}: coverHeight is ${meta.coverHeight}, but public${cover} is ${coverImage.height}px tall`)
        }
      }

      // Social card image: an explicit `shareImage` (1200×630 card), else the
      // article cover, else the site's default brand card.
      const sharePath = typeof meta.shareImage === 'string' && meta.shareImage ? meta.shareImage : cover || DEFAULT_SHARE_IMAGE
      const shareImage = coverImage && sharePath === cover ? coverImage : requirePublicImage(sharePath, file)
      const shareAlt =
        (typeof meta.shareAlt === 'string' && meta.shareAlt) || coverAlt || DEFAULT_SHARE_ALT[meta.language]

      const copyFooter = [
        `Published: ${meta.publishedAt}`,
        `Official edition: ${SITE_URL}${essayPath}`,
        ...(externalLinks.length ? ['Also published on:', ...externalLinks.map((link) => `- ${link.label}: ${link.url}`)] : []),
      ].join('\n')

      return {
        id: meta.id,
        slug: meta.slug,
        language: meta.language,
        htmlLang: language.htmlLang,
        languageLabel: language.label,
        ogLocale: language.ogLocale,
        translationGroup: meta.translationGroup,
        title: meta.title,
        description: meta.description,
        author: meta.author,
        publishedAt: meta.publishedAt,
        updatedAt: meta.updatedAt ?? meta.publishedAt,
        dateLabel: formatDate(meta.publishedAt),
        cover,
        coverAlt,
        coverWidth: coverImage?.width ?? 0,
        coverHeight: coverImage?.height ?? 0,
        shareImage: sharePath,
        shareImageWidth: shareImage.width,
        shareImageHeight: shareImage.height,
        shareImageType: shareImage.type,
        shareAlt,
        externalLinks,
        embed: typeof meta.embed === 'string' ? meta.embed : '',
        draft: meta.draft === true,
        path: essayPath,
        markdownPath,
        markdownUrl: `${SITE_URL}${markdownPath}`,
        html: markdown.render(body),
        raw,
        copyText: `${raw.trimEnd()}\n\n---\n\n${copyFooter}\n`,
      }
    })
    .filter((essay) => !essay.draft)
    .sort(
      (a, b) =>
        b.publishedAt.localeCompare(a.publishedAt) ||
        a.language.localeCompare(b.language) ||
        a.title.localeCompare(b.title),
    )

  const groups = new Map()
  for (const essay of published) {
    if (!groups.has(essay.translationGroup)) groups.set(essay.translationGroup, [])
    groups.get(essay.translationGroup).push(essay)
  }

  const essays = published.map((essay) => ({
    ...essay,
    head: buildHead(essay, groups.get(essay.translationGroup)),
  }))

  const languageOrder = { en: 0, zh: 1 }
  const works = [...groups.entries()].map(([id, editions]) => ({
    id,
    editions: editions
      .slice()
      .sort((a, b) => (languageOrder[a.language] ?? 9) - (languageOrder[b.language] ?? 9)),
  }))

  return { essays, works, indexHead: buildIndexHead(essays) }
}
