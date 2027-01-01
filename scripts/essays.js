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

function escapeAttr(value) {
  return String(value)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

// Readable, stable anchors derived from the heading text itself so links keep
// working when the article grows. CJK characters are kept as-is.
function headingSlug(text) {
  return (
    text
      .toLowerCase()
      .replace(/['’"“”]/g, '')
      .replace(/[^\p{L}\p{N}]+/gu, '-')
      .replace(/^-+|-+$/g, '') || 'section'
  )
}

function inlineText(token) {
  let text = ''
  for (const child of token.children ?? []) {
    if (child.type === 'text' || child.type === 'code_inline') text += child.content
    else if (child.type === 'softbreak' || child.type === 'hardbreak') text += ' '
  }
  return text.replace(/\s+/g, ' ').trim()
}

// Adds stable ids to H2/H3 (and collects the table of contents), marks
// image-only paragraphs, and records every article image for validation.
markdown.core.ruler.after('inline', 'essay_structure', (state) => {
  const toc = []
  const used = new Map()
  const tokens = state.tokens
  for (let index = 0; index < tokens.length; index += 1) {
    const token = tokens[index]
    if (token.type === 'heading_open' && (token.tag === 'h2' || token.tag === 'h3')) {
      const text = inlineText(tokens[index + 1])
      const base = headingSlug(text)
      const seen = used.get(base) ?? 0
      used.set(base, seen + 1)
      const id = seen ? `${base}-${seen + 1}` : base
      token.attrSet('id', id)
      toc.push({ id, text, level: Number(token.tag.slice(1)) })
    }
    if (token.type === 'paragraph_open' && tokens[index + 1]?.type === 'inline') {
      const children = (tokens[index + 1].children ?? []).filter(
        (child) => !(child.type === 'text' && !child.content.trim()),
      )
      if (children.length === 1 && children[0].type === 'image') token.attrJoin('class', 'essay-figure-row')
    }
  }
  state.env.toc = toc
})

// Images keep their intrinsic aspect ratio (width/height prevent layout shift),
// stay inside the reading column, and open the photo viewer on click.
markdown.renderer.rules.image = (tokens, idx, options, env, self) => {
  const token = tokens[idx]
  const src = token.attrGet('src') ?? ''
  const alt = self.renderInlineAsText(token.children, options, env).trim()
  const size = requirePublicImage(src, `essay image (${env.file})`)
  const portrait = size.height > size.width
  const first = env.images.length === 0
  env.images.push({ src, alt, width: size.width, height: size.height })
  const label = env.language === 'zh' ? `查看大图：${alt}` : `View image: ${alt}`
  const attrs = [
    `src="${escapeAttr(src)}"`,
    `alt="${escapeAttr(alt)}"`,
    `width="${size.width}"`,
    `height="${size.height}"`,
    `class="essay-image${portrait ? ' essay-image--portrait' : ''}"`,
    portrait ? `style="--ratio:${(size.width / size.height).toFixed(4)}"` : '',
    `loading="${first ? 'eager' : 'lazy'}"`,
    'decoding="async"',
  ].filter(Boolean).join(' ')
  return `<button type="button" class="essay-figure" data-essay-figure aria-label="${escapeAttr(label)}"><img ${attrs} /></button>`
}

const LANGUAGES = {
  en: { htmlLang: 'en', label: 'English', ogLocale: 'en_US' },
  zh: { htmlLang: 'zh-CN', label: '简体中文', ogLocale: 'zh_CN' },
}

export const COPYRIGHT_PAGES = { en: '/copyright', zh: '/copyright/zh' }

// Default terms for every essay. Other licenses can be opted into per essay
// with `license:` in front matter; nothing is relicensed globally.
const LICENSES = {
  'all-rights-reserved': {
    label: 'All Rights Reserved',
    url: null,
    notice: (year, author) => `Copyright © ${year} ${author}. All Rights Reserved.`,
  },
  'cc-by-4.0': {
    label: 'CC BY 4.0',
    url: 'https://creativecommons.org/licenses/by/4.0/',
    notice: (year, author) => `Copyright © ${year} ${author}. Licensed under CC BY 4.0.`,
  },
  'cc-by-nc-4.0': {
    label: 'CC BY-NC 4.0',
    url: 'https://creativecommons.org/licenses/by-nc/4.0/',
    notice: (year, author) => `Copyright © ${year} ${author}. Licensed under CC BY-NC 4.0.`,
  },
  'cc-by-nc-nd-4.0': {
    label: 'CC BY-NC-ND 4.0',
    url: 'https://creativecommons.org/licenses/by-nc-nd/4.0/',
    notice: (year, author) => `Copyright © ${year} ${author}. Licensed under CC BY-NC-ND 4.0.`,
  },
}

const AUTHOR_MARKS = ['human', 'none']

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

const CJK_PATTERN = /[\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff]/g
const countFormat = new Intl.NumberFormat('en-US')

// Rough reading estimate from the plain text (images and markup excluded).
function readingStats(body, language) {
  const text = body
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/!\[[^\]]*\]\([^)]*\)/g, ' ')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/^#{1,6}\s+/gm, '')
    .replace(/^>\s?/gm, '')
    .replace(/[*_`~]/g, ' ')
  const cjk = (text.match(CJK_PATTERN) ?? []).length
  const words = (text.replace(CJK_PATTERN, ' ').match(/[A-Za-z0-9]+(?:['’-][A-Za-z0-9]+)*/g) ?? []).length
  const minutes = Math.max(1, Math.round(cjk / 400 + words / 220))
  const characters = cjk + words
  const label =
    language === 'zh'
      ? `${countFormat.format(characters)} characters · ${minutes} min read`
      : `${countFormat.format(words)} words · ${minutes} min read`
  return { characters, words, minutes, label }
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
    copyright: essay.copyrightNotice,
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
      copyrightHolder: {
        '@type': 'Person',
        '@id': PERSON_ID,
        name: essay.author,
        url: `${SITE_URL}/`,
      },
      copyrightYear: essay.copyrightYear,
      copyrightNotice: essay.copyrightNotice,
      usageInfo: essay.licenseUrl,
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

      // Copyright terms are opt-in per essay; every essay defaults to
      // "all rights reserved" and links to the site's copyright page.
      const licenseKey = typeof meta.license === 'string' && meta.license ? meta.license : 'all-rights-reserved'
      const license = LICENSES[licenseKey]
      if (!license) throw new Error(`${file}: unknown license "${licenseKey}"`)
      const copyrightYear = Number(meta.publishedAt.slice(0, 4))
      const copyrightNotice = license.notice(copyrightYear, meta.author)
      const copyrightPath = license.url ? '' : COPYRIGHT_PAGES[meta.language]
      const licenseUrl = license.url || `${SITE_URL}${copyrightPath}`

      // Opt-in only: every essay stays unmarked unless it explicitly asks for
      // the human-author mark in its front matter.
      const authorMark = meta.authorMark === undefined ? 'none' : meta.authorMark
      if (!AUTHOR_MARKS.includes(authorMark)) {
        throw new Error(`${file}: "authorMark" must be one of ${AUTHOR_MARKS.join(', ')}`)
      }
      if (meta.writing !== undefined && meta.writing !== 'human-only') {
        throw new Error(`${file}: "writing" only supports "human-only"`)
      }

      const copyFooter = [
        `Published: ${meta.publishedAt}`,
        `Official edition: ${SITE_URL}${essayPath}`,
        copyrightNotice,
        ...(externalLinks.length ? ['Also published on:', ...externalLinks.map((link) => `- ${link.label}: ${link.url}`)] : []),
      ].join('\n')

      const env = { file, language: meta.language, images: [], toc: [] }
      const html = markdown.render(body, env)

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
        updatedLabel: formatDate(meta.updatedAt ?? meta.publishedAt),
        copyrightYear,
        copyrightNotice,
        license: licenseKey,
        licenseLabel: license.label,
        licenseUrl,
        copyrightPath,
        authorMark,
        writing: meta.writing ?? '',
        readingLabel: readingStats(body, meta.language).label,
        toc: env.toc,
        images: env.images,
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
        html,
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
