import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import MarkdownIt from 'markdown-it'

const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')

export const CONTENT_DIR = path.join(projectRoot, 'src/content/essays')
export const SITE_URL = 'https://www.billw.top'
export const AUTHOR = 'BillW Gong'
export const ESSAYS_PATH = '/essays'
export const FEED_PATH = '/essays/feed.xml'
export const PERSON_ID = `${SITE_URL}/#person`
export const ESSAYS_COLLECTION_ID = `${SITE_URL}${ESSAYS_PATH}#collection`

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
  'cover',
  'coverAlt',
]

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
  const image = `${SITE_URL}${essay.cover}`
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
      imageWidth: essay.coverWidth,
      imageHeight: essay.coverHeight,
      imageAlt: essay.coverAlt,
      locale: essay.ogLocale,
      localeAlternate: versions.filter((version) => version.id !== essay.id).map((version) => version.ogLocale),
      publishedTime: essay.publishedAt,
    },
    twitter: {
      card: 'summary_large_image',
      title: essay.title,
      description: essay.description,
      image,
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
      image: [image],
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
      image: `${SITE_URL}${primary.cover}`,
      imageWidth: primary.coverWidth,
      imageHeight: primary.coverHeight,
      imageAlt: primary.coverAlt,
      locale: 'en_US',
      localeAlternate: ['zh_CN'],
      publishedTime: '',
    },
    twitter: {
      card: 'summary_large_image',
      title: `Essays — ${AUTHOR}`,
      description,
      image: `${SITE_URL}${primary.cover}`,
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
        cover: meta.cover,
        coverAlt: meta.coverAlt,
        coverWidth: Number(meta.coverWidth),
        coverHeight: Number(meta.coverHeight),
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
