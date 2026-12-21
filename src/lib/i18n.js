const messages = {
  en: {
    'nav.guestbook': 'Guestbook',
    'footer.privacy': 'Privacy',
    'footer.views': '{n} views',
    'footer.visitors': '{n} visitors',
    'stats.views': '{n} reads',
    'like.button': 'Like',
    'like.liked': 'Liked',
    'like.aria': 'Like this essay',
    'like.error': "Couldn't update your like. Try again.",
    'comments.title': 'Comments',
    'comments.loading': 'Loading comments…',
    'comments.empty': 'No comments yet. Be the first to write one.',
    'comments.error': 'Comments are unavailable right now.',
    'comments.retry': 'Retry',
    'comments.loadMore': 'Load more',
    'comments.reply': 'Reply',
    'comments.report': 'Report',
    'comments.reported': 'Reported',
    'comments.reportError': "Couldn't send the report. Try again.",
    'comments.anonymous': 'Anonymous',
    'comments.author': 'Author',
    'comments.replyingTo': 'Replying to {name}',
    'comments.cancel': 'Cancel',
    'comments.nickname': 'Nickname (optional)',
    'comments.nicknamePlaceholder': 'Leave empty to post anonymously',
    'comments.bodyPlaceholder': 'Write a comment… Basic Markdown is supported.',
    'comments.submit': 'Post comment',
    'comments.submitting': 'Posting…',
    'comments.submitted': 'Submitted — it will appear after review.',
    'comments.closed': 'Comments are currently closed.',
    'comments.offline': 'Comments are temporarily unavailable.',
    'comments.verifyFailed': 'Verification failed. Please try again.',
    'comments.rateLimited': 'You are posting too quickly. Please wait a moment.',
    'comments.duplicate': 'You already submitted this message.',
    'comments.invalid': 'Please check your message (1–2000 characters, up to 2 links).',
    'comments.genericError': 'Something went wrong. Please try again.',
    'comments.verifyLoading': 'Loading verification…',
    'comments.verifyUnavailable': 'Verification is unavailable. Please try again later.',
    'guestbook.eyebrow': 'Guestbook',
    'guestbook.title': 'Guestbook',
    'guestbook.intro': 'Leave a note for BillW. No account needed — messages appear after review.',
    'guestbook.empty': 'No messages yet. Say hi!',
    'guestbook.error': 'The guestbook is unavailable right now.',
    'guestbook.closed': 'The guestbook is currently closed.',
    'guestbook.bodyPlaceholder': 'Write a message… Basic Markdown is supported.',
    'guestbook.submit': 'Leave a message',
    'guestbook.submitting': 'Posting…',
    'guestbook.submitted': 'Submitted — it will appear after review.',
    'guestbook.langSwitch': '简体中文',
    'privacy.eyebrow': 'Privacy',
    'privacy.title': 'Privacy & analytics',
    'privacy.optOut': 'Opt out of analytics on this browser',
    'privacy.optIn': 'Resume analytics on this browser',
    'privacy.optedOut': 'Analytics is currently off for this browser.',
    'privacy.optedIn': 'Analytics is currently on for this browser.',
    'privacy.optOutNote': 'Opting out stops page-view reporting immediately. Likes, comments and guestbook messages are active actions you choose to submit and still use a random anonymous identifier to prevent duplicate likes.',
    'privacy.langSwitch': '简体中文',
  },
  zh: {
    'nav.guestbook': '留言板',
    'footer.privacy': '隐私',
    'footer.views': '{n} 次浏览',
    'footer.visitors': '{n} 位访客',
    'stats.views': '{n} 次阅读',
    'like.button': '赞',
    'like.liked': '已赞',
    'like.aria': '喜欢这篇文章',
    'like.error': '点赞失败，请重试。',
    'comments.title': '评论',
    'comments.loading': '正在加载评论…',
    'comments.empty': '还没有评论，来写第一条吧。',
    'comments.error': '评论暂时无法加载。',
    'comments.retry': '重试',
    'comments.loadMore': '加载更多',
    'comments.reply': '回复',
    'comments.report': '举报',
    'comments.reported': '已举报',
    'comments.reportError': '举报失败，请重试。',
    'comments.anonymous': '匿名',
    'comments.author': '作者',
    'comments.replyingTo': '回复 {name}',
    'comments.cancel': '取消',
    'comments.nickname': '昵称（可选）',
    'comments.nicknamePlaceholder': '留空则匿名发布',
    'comments.bodyPlaceholder': '写下评论… 支持基础 Markdown。',
    'comments.submit': '发表评论',
    'comments.submitting': '提交中…',
    'comments.submitted': '已提交，审核通过后显示。',
    'comments.closed': '评论暂未开放。',
    'comments.offline': '评论功能暂时不可用。',
    'comments.verifyFailed': '验证失败，请重试。',
    'comments.rateLimited': '发送太频繁，请稍后再试。',
    'comments.duplicate': '你已经提交过相同内容。',
    'comments.invalid': '请检查内容（1–2000 字，最多 2 个链接）。',
    'comments.genericError': '出了点问题，请重试。',
    'comments.verifyLoading': '正在加载验证…',
    'comments.verifyUnavailable': '验证服务暂不可用，请稍后再试。',
    'guestbook.eyebrow': '留言板',
    'guestbook.title': '留言板',
    'guestbook.intro': '给 BillW 留句话。无需注册，留言审核通过后显示。',
    'guestbook.empty': '还没有留言，来说句话吧。',
    'guestbook.error': '留言板暂时无法加载。',
    'guestbook.closed': '留言板暂未开放。',
    'guestbook.bodyPlaceholder': '写下留言… 支持基础 Markdown。',
    'guestbook.submit': '发布留言',
    'guestbook.submitting': '提交中…',
    'guestbook.submitted': '已提交，审核通过后显示。',
    'guestbook.langSwitch': 'English',
    'privacy.eyebrow': '隐私',
    'privacy.title': '隐私与访问统计',
    'privacy.optOut': '在此浏览器退出访问统计',
    'privacy.optIn': '在此浏览器恢复访问统计',
    'privacy.optedOut': '当前浏览器已退出访问统计。',
    'privacy.optedIn': '当前浏览器正在参与访问统计。',
    'privacy.optOutNote': '退出后立即停止上报页面浏览。点赞、评论与留言是你主动提交的互动，仍会使用随机匿名标识来防止重复点赞。',
    'privacy.langSwitch': 'English',
  },
}

export function t(lang, key, params) {
  const table = messages[lang] || messages.en
  let value = table[key] ?? messages.en[key] ?? key
  if (params) {
    for (const [name, replacement] of Object.entries(params)) {
      value = value.replaceAll(`{${name}}`, String(replacement))
    }
  }
  return value
}

// Language of new localized UI follows the route convention used by essays.
export function routeLanguage(route) {
  const path = route?.path || (typeof window !== 'undefined' ? window.location.pathname : '/')
  if (path === '/guestbook/zh' || path === '/privacy/zh') return 'zh'
  if (path.startsWith('/essays/') && path.endsWith('/zh')) return 'zh'
  return 'en'
}

export function formatCount(value, lang) {
  return new Intl.NumberFormat(lang === 'zh' ? 'zh-CN' : 'en-US').format(Number(value) || 0)
}

export function formatCommentTime(unixSeconds, lang) {
  if (!unixSeconds) return ''
  return new Intl.DateTimeFormat(lang === 'zh' ? 'zh-CN' : 'en-US', {
    year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false,
  }).format(new Date(unixSeconds * 1000))
}
