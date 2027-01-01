const SITE = 'https://www.billw.top'
const AUTHOR = 'BillW Gong'
export const TWITTER_HANDLE = '@yankaxh1207'

export const homeHead = {
  title: 'BillW Gong — developer & builder',
  description:
    'BillW Gong — a developer in Shenzhen, China. Building dsh-go-mac, a native macOS client for DeepSeek Harness, and other open-source tools.',
  canonical: `${SITE}/`,
  type: 'website',
  alternates: [],
  og: {
    title: 'BillW Gong — developer & builder',
    description:
      'A developer in Shenzhen, China. Building dsh-go-mac, a native macOS client for DeepSeek Harness, and other open-source tools.',
    url: `${SITE}/`,
    image: `${SITE}/og.png`,
    imageWidth: 1200,
    imageHeight: 630,
    imageType: 'image/png',
    imageAlt: 'BillW Gong — developer & builder',
    locale: 'en_US',
    localeAlternate: [],
    publishedTime: '',
  },
  twitter: {
    card: 'summary_large_image',
    site: TWITTER_HANDLE,
    creator: TWITTER_HANDLE,
    title: 'BillW Gong — developer & builder',
    description: 'A developer in Shenzhen, China. Building dsh-go-mac and other open-source tools.',
    image: `${SITE}/og.png`,
    imageAlt: 'BillW Gong — developer & builder',
  },
  jsonLd: {
    '@context': 'https://schema.org',
    '@type': 'Person',
    '@id': `${SITE}/#person`,
    name: 'BillW Gong',
    url: `${SITE}/`,
    jobTitle: 'Developer',
    description: 'Developer in Shenzhen, China, building open-source tools for developers and creators.',
    sameAs: ['https://github.com/BillWGong', 'https://x.com/yankaxh1207', 'https://www.zhihu.com/people/bnv-80'],
  },
}

export const notFoundHead = {
  title: `Page not found — ${AUTHOR}`,
  description: 'The page you were looking for does not exist.',
  canonical: null,
  type: 'website',
  alternates: [],
  og: {},
  twitter: {},
  jsonLd: null,
}

function bilingualPageHead({ enPath, zhPath, enTitle, zhTitle, enDescription, zhDescription }, language) {
  const zh = language === 'zh'
  const canonical = `${SITE}${zh ? zhPath : enPath}`
  const title = zh ? zhTitle : enTitle
  const description = zh ? zhDescription : enDescription
  const imageAlt = zh ? 'BillW Gong — 开发者与构建者' : 'BillW Gong — developer & builder'
  return {
    htmlLang: zh ? 'zh-CN' : 'en',
    title,
    description,
    canonical,
    type: 'website',
    alternates: [
      { hreflang: 'en', href: `${SITE}${enPath}` },
      { hreflang: 'zh-CN', href: `${SITE}${zhPath}` },
      { hreflang: 'x-default', href: `${SITE}${enPath}` },
    ],
    og: {
      title,
      description,
      url: canonical,
      image: `${SITE}/og.png`,
      imageWidth: 1200,
      imageHeight: 630,
      imageType: 'image/png',
      imageAlt,
      locale: zh ? 'zh_CN' : 'en_US',
      localeAlternate: [zh ? 'en_US' : 'zh_CN'],
      publishedTime: '',
    },
    twitter: {
      card: 'summary_large_image',
      site: TWITTER_HANDLE,
      creator: TWITTER_HANDLE,
      title,
      description,
      image: `${SITE}/og.png`,
      imageAlt,
    },
    jsonLd: {
      '@context': 'https://schema.org',
      '@type': 'WebPage',
      '@id': `${canonical}#webpage`,
      name: title,
      url: canonical,
      inLanguage: zh ? 'zh-CN' : 'en',
      description,
      isPartOf: { '@type': 'WebSite', '@id': `${SITE}/#website`, url: `${SITE}/`, name: AUTHOR },
    },
  }
}

export function guestbookHead(language = 'en') {
  return bilingualPageHead({
    enPath: '/guestbook',
    zhPath: '/guestbook/zh',
    enTitle: `Guestbook — ${AUTHOR}`,
    zhTitle: `留言板 — ${AUTHOR}`,
    enDescription: 'Leave a note for BillW Gong. No account needed — messages appear after review.',
    zhDescription: '给 BillW 留言。无需注册，留言审核通过后显示。',
  }, language)
}

export function privacyHead(language = 'en') {
  return bilingualPageHead({
    enPath: '/privacy',
    zhPath: '/privacy/zh',
    enTitle: `Privacy & analytics — ${AUTHOR}`,
    zhTitle: `隐私与访问统计 — ${AUTHOR}`,
    enDescription: 'How billw.top collects anonymous page-view statistics and handles comments, likes and guestbook messages.',
    zhDescription: 'billw.top 如何收集匿名访问统计，以及如何处理点赞、评论与留言。',
  }, language)
}

export function copyrightHead(language = 'en') {
  return bilingualPageHead({
    enPath: '/copyright',
    zhPath: '/copyright/zh',
    enTitle: `Copyright & content license — ${AUTHOR}`,
    zhTitle: `版权与内容许可 — ${AUTHOR}`,
    enDescription: 'How BillW Gong’s essays, photographs and site code may be shared, quoted, republished or reused, and how to request permission.',
    zhDescription: 'BillW Gong 的文章、摄影作品与站点代码如何被分享、引用、转载或使用，以及如何申请授权。',
  }, language)
}

export function verifyHead(language = 'en') {
  const zh = language === 'zh'
  return {
    htmlLang: zh ? 'zh-CN' : 'en',
    title: zh ? `邮箱验证 — ${AUTHOR}` : `Email verification — ${AUTHOR}`,
    description: zh ? '确认一次性邮箱验证链接，完成 billw.top 访客身份验证。' : 'Confirm your one-time email verification link for billw.top.',
    canonical: `${SITE}${zh ? '/verify/zh' : '/verify'}`,
    robots: 'noindex, nofollow',
    type: 'website',
    alternates: [],
    og: {},
    twitter: {},
    jsonLd: null,
  }
}

export function accountHead(language = 'en') {
  const zh = language === 'zh'
  return {
    htmlLang: zh ? 'zh-CN' : 'en',
    title: zh ? `账户 — ${AUTHOR}` : `Account — ${AUTHOR}`,
    description: zh ? '管理你的 billw.top 访客身份、通知偏好、Gravatar 与个人数据。' : 'Manage your billw.top visitor identity, notification preferences, Gravatar and personal data.',
    canonical: `${SITE}${zh ? '/account/zh' : '/account'}`,
    robots: 'noindex, nofollow',
    type: 'website',
    alternates: [],
    og: {},
    twitter: {},
    jsonLd: null,
  }
}

export function ownerHead() {
  return {
    htmlLang: 'en',
    title: `Owner mode — ${AUTHOR}`,
    description: 'Activate owner mode for billw.top.',
    canonical: `${SITE}/owner`,
    robots: 'noindex, nofollow',
    type: 'website',
    alternates: [],
    og: {},
    twitter: {},
    jsonLd: null,
  }
}

function setMeta(attribute, key, value) {
  const selector = `meta[${attribute}="${key}"]`
  let element = document.head.querySelector(selector)

  if (value === undefined || value === null || value === '') {
    element?.remove()
    return
  }

  if (!element) {
    element = document.createElement('meta')
    element.setAttribute(attribute, key)
    document.head.appendChild(element)
  }
  element.setAttribute('content', String(value))
}

function setCanonical(href) {
  let element = document.head.querySelector('link[rel="canonical"]')
  if (!href) {
    element?.remove()
    return
  }
  if (!element) {
    element = document.createElement('link')
    element.setAttribute('rel', 'canonical')
    document.head.appendChild(element)
  }
  element.setAttribute('href', href)
}

function removeAll(selector) {
  for (const element of document.head.querySelectorAll(selector)) element.remove()
}

// The generated document already contains its complete head. Avoid rewriting
// it on hydration, but always refresh metadata after client-side navigation.
let firstRender = true
export function applyHead(head) {
  if (typeof document === 'undefined' || !head) return

  if (firstRender) {
    firstRender = false
    if (document.getElementById('app')?.hasChildNodes() && document.title === head.title &&
      (document.querySelector('link[rel="canonical"]')?.href ?? null) === head.canonical) return
  }
  document.documentElement.lang = head.htmlLang ?? 'en'
  document.title = head.title
  setMeta('name', 'description', head.description)
  setMeta('name', 'copyright', head.copyright)
  setMeta('name', 'author', AUTHOR)
  setMeta('name', 'robots', head.robots)
  setCanonical(head.canonical)

  const og = head.og ?? {}
  setMeta('property', 'og:type', head.type)
  setMeta('property', 'og:site_name', AUTHOR)
  setMeta('property', 'og:title', og.title)
  setMeta('property', 'og:description', og.description)
  setMeta('property', 'og:url', og.url)
  setMeta('property', 'og:image', og.image)
  setMeta('property', 'og:image:width', og.imageWidth)
  setMeta('property', 'og:image:height', og.imageHeight)
  setMeta('property', 'og:image:type', og.imageType)
  setMeta('property', 'og:image:alt', og.imageAlt)
  setMeta('property', 'og:locale', og.locale)
  setMeta('property', 'article:published_time', og.publishedTime)
  setMeta('property', 'article:modified_time', og.modifiedTime)

  removeAll('meta[property="og:locale:alternate"]')
  for (const locale of og.localeAlternate ?? []) {
    const element = document.createElement('meta')
    element.setAttribute('property', 'og:locale:alternate')
    element.setAttribute('content', locale)
    document.head.appendChild(element)
  }

  const twitter = head.twitter ?? {}
  setMeta('name', 'twitter:card', twitter.card)
  setMeta('name', 'twitter:site', twitter.site)
  setMeta('name', 'twitter:creator', twitter.creator)
  setMeta('name', 'twitter:title', twitter.title)
  setMeta('name', 'twitter:description', twitter.description)
  setMeta('name', 'twitter:image', twitter.image)
  setMeta('name', 'twitter:image:alt', twitter.imageAlt)

  removeAll('link[rel="alternate"][hreflang]')
  for (const alternate of head.alternates ?? []) {
    const element = document.createElement('link')
    element.setAttribute('rel', 'alternate')
    element.setAttribute('hreflang', alternate.hreflang)
    element.setAttribute('href', alternate.href)
    document.head.appendChild(element)
  }

  removeAll('link[rel="alternate"][type="text/markdown"]')
  if (head.markdown) {
    const element = document.createElement('link')
    element.setAttribute('rel', 'alternate')
    element.setAttribute('type', 'text/markdown')
    element.setAttribute('href', head.markdown)
    element.setAttribute('title', 'Markdown')
    document.head.appendChild(element)
  }

  removeAll('script[data-page-head]')
  if (head.jsonLd) {
    const script = document.createElement('script')
    script.type = 'application/ld+json'
    script.dataset.pageHead = ''
    script.textContent = JSON.stringify(head.jsonLd)
    document.head.appendChild(script)
  }
}
