<script setup>
import { computed, onMounted, ref, watchEffect } from 'vue'
import { applyHead, privacyHead } from '../lib/head'
import { isOptedOut, setOptedOut } from '../lib/insights'
import { t } from '../lib/i18n'

const props = defineProps({
  language: { type: String, required: true },
})

watchEffect(() => applyHead(privacyHead(props.language)))

const optedOut = ref(false)
onMounted(() => {
  optedOut.value = isOptedOut()
})

function toggle() {
  optedOut.value = !optedOut.value
  setOptedOut(optedOut.value)
}

const otherPath = computed(() => (props.language === 'zh' ? '/privacy' : '/privacy/zh'))

const content = {
  en: {
    intro: 'This site uses a small, self-hosted analytics and interaction system together with an email-based visitor identity. No third-party trackers, advertising networks or browser fingerprinting are used, and your email is never used for marketing.',
    sections: [
      {
        title: 'What is collected',
        paragraphs: [
          'Page views: the page path, page language, the referring website hostname (never the full URL or query string), and the time of the visit. These records use only a random anonymous identifier stored in your browser and are kept completely separate from your visitor identity.',
          'Visitor identity (when you comment, leave a guestbook message or like a comment): your email address, display name, optional notification preferences, language, email verification time, and the time you first and last interacted. Your email is required to prove you control the address and to deliver notifications you choose; it is stored on our own server and is never shown publicly.',
          'Your interactions: comment and guestbook text (rendered from sanitized Markdown), replies, comment likes, timestamps, and — only if the site owner grants it — a manual verification badge and a private admin note.',
          'Short-lived security data: an in-memory counter derived from your IP address (a keyed hash, discarded automatically) to stop abuse and email bombing. Raw IP addresses are not stored in the database.',
        ],
      },
      {
        title: 'What is not collected',
        paragraphs: [
          'No browser fingerprints, device identifiers, phone numbers or real names are requested.',
          'Your email is never linked to page-view analytics or used to build a browsing profile. Identity tables and anonymous statistics are stored separately.',
          'Your email is never sold, rented, used for marketing, advertising, bulk promotion, external identity investigation or automatic linking with other platforms.',
        ],
      },
      {
        title: 'How email is used',
        paragraphs: [
          'Email is used only for: verifying that you control the address (a one-time link valid for 30 minutes, stored only as a hash), account and identity management by the site owner, and the notifications you explicitly choose to receive.',
          'Transactional emails (email verification, confirmation that a submission was received) are always sent. Optional notifications (replies, likes, moderation results, verification status) are sent only if you enable them. You can pause all of them, mute a specific thread or article, or unsubscribe from any email without signing in — every optional email contains unsubscribe and preference links.',
          'Unsubscribing never deletes your identity, comments or verification status.',
        ],
      },
      {
        title: 'Avatars and Gravatar',
        paragraphs: [
          'Avatars are optional. If you keep “Use my Gravatar photo” enabled, our server asks Gravatar (a third-party service operated by Automattic) whether the normalized MD5 hash of your email has a custom avatar. We use the official secure Gravatar endpoint with d=404 so that Gravatar’s generic default avatar is never used, and we only show a custom image when one exists.',
          'Requests go through a server-side proxy with a strict target, file type, size and timeout limit. Your email address and its hash are never sent to other visitors or exposed in public API responses or image URLs. Avatar responses are cached briefly to avoid repeated lookups.',
          'If you have no custom Gravatar, disabled the option, or the service is unavailable, the site shows its own minimal initial avatar. You can turn Gravatar off at any time in your Account page.',
        ],
      },
      {
        title: 'Manual verification badge',
        paragraphs: [
          'Email verification proves only that you control an email address. A separate blue Verified badge can be granted manually by the site owner (BillW Gong) to recognise a visitor’s identity on billw.top. It is not a legal identity verification, background check or proof of real-world identity, and it can be revoked at any time; when revoked, the badge disappears from past and future content.',
          'Grant and revoke actions, notes and times are recorded in a private admin audit log. Only an authenticated administrator can see your email address and private notes.',
        ],
      },
      {
        title: 'Cookies and local storage',
        paragraphs: [
          'When you sign in or verify your email, a random session token is stored in an HttpOnly cookie scoped to api.billw.top (it is never readable by page scripts). Owner mode uses a separate short-lived HttpOnly cookie and never shares administrator credentials or the administrator session cookie.',
          'Your browser also keeps a random anonymous analytics identifier, your display name for convenience, and the analytics opt-out flag in local storage. You can clear site data at any time.',
        ],
      },
      {
        title: 'Retention and deletion',
        paragraphs: [
          'Raw page-view events are kept for 90 days and then automatically deleted. Long-term aggregate statistics are retained without raw event details.',
          'Visitor identity data is kept while your identity exists. You can export all personal data or delete it yourself from the Account page. Deletion removes your email, display name, preferences, sessions and likes; published comments stay online but are detached from your identity and shown like legacy anonymous comments.',
          'Daily local database backups are kept for 30 days and are only accessible to the server administrator.',
        ],
      },
      {
        title: 'Your control',
        paragraphs: [
          'You can stop page-view reporting for this browser at any time with the switch below, manage notification preferences in Account, export your data, sign out, or delete your visitor identity.',
          'Opting out of analytics stops page-view reporting only. Comments, guestbook messages and likes are voluntary actions that use your verified visitor identity so duplicates and impersonation can be prevented.',
        ],
      },
      {
        title: 'Limitations',
        paragraphs: [
          'No analytics system can identify real human visitors with complete certainty. Views from private windows or after clearing site data are counted as new visitors, and some visits may be missed when content blockers block requests.',
          'Statistics begin when the system goes live; no historical visits are fabricated or estimated.',
        ],
      },
    ],
  },
  zh: {
    intro: '本站使用一套自建的轻量访问统计、互动系统与基于邮箱的访客身份系统，不接入第三方统计、广告网络，也不使用浏览器指纹；你的邮箱不会被用于任何营销用途。',
    sections: [
      {
        title: '收集哪些数据',
        paragraphs: [
          '页面浏览：页面路径、页面语言、来源网站域名（不保存完整 URL 与查询参数）以及访问时间。这些记录只使用保存在浏览器中的随机匿名标识，并与访客身份数据完全隔离保存。',
          '访客身份（当你发表评论、留言或点赞评论时）：邮箱地址、显示名称、可选的邮件通知偏好、语言、邮箱验证时间以及首次和最近互动时间。邮箱用于证明你控制该地址并发送你选择接收的通知，仅保存在本站服务器，绝不公开展示。',
          '你的互动：评论与留言正文（由清洗后的 Markdown 渲染）、回复、评论点赞、时间戳；以及仅在站主授予时存在的人工认证标识和仅管理员可见的备注。',
          '短期安全数据：由 IP 地址派生的内存计数（带密钥摘要，自动清除），仅用于防止滥用与邮件轰炸；数据库不保存原始 IP 地址。',
        ],
      },
      {
        title: '不收集哪些数据',
        paragraphs: [
          '不采集浏览器指纹、设备标识、手机号或真实姓名。',
          '不会将邮箱与页面浏览统计关联，也不会形成个人访问画像。访客身份表与匿名统计表分开存储。',
          '不会出售、出租邮箱，也不会将其用于营销、广告、群发推广、外部身份调查或自动关联其他平台账户。',
        ],
      },
      {
        title: '邮箱的用途',
        paragraphs: [
          '邮箱仅用于：验证你控制该地址（一次性链接，30 分钟有效，数据库中只保存摘要）、站主进行访客身份管理，以及发送你明确选择接收的通知。',
          '事务邮件（邮箱验证、提交成功确认）会始终发送；非必要通知（回复、点赞、审核结果、认证状态）只在你主动开启后才发送。你可以暂停全部非必要通知、暂停某个评论线程或某篇文章的通知，也可以无需登录直接从任意邮件底部退订——每封非必要邮件都带有退订和偏好管理链接。',
          '退订不会删除你的访客身份、历史评论或认证状态。',
        ],
      },
      {
        title: '头像与 Gravatar',
        paragraphs: [
          '头像属于可选功能。如果你保持开启“使用我的 Gravatar 头像”，本站服务器会向第三方服务 Gravatar（由 Automattic 运营）查询标准化邮箱的 MD5 哈希是否存在自定义头像。我们使用官方安全端点并带上 d=404 参数，因此不会使用 Gravatar 的通用默认头像，只在你确实设置了自定义头像时显示它。',
          '查询通过服务端代理完成，并严格限制目标地址、文件类型、响应大小与超时时间。你的邮箱地址及其哈希不会出现在公开接口响应或图片 URL 中，头像响应会短暂缓存以避免重复请求。',
          '如果没有自定义 Gravatar、你关闭了该选项或第三方服务不可用，本站会显示自己的简洁字母头像。你可以随时在“账户”页面关闭 Gravatar。',
        ],
      },
      {
        title: '人工认证标识',
        paragraphs: [
          '邮箱验证只证明你能够控制该邮箱。站主（BillW Gong）可以单独人工授予蓝色认证标识，用于认可访客在 billw.top 的身份。它不等同于法定实名验证、背景调查或对现实身份的绝对证明，并可以随时撤销；撤销后历史及未来内容都不再显示该标识。',
          '授予、撤销、时间与备注会记录在仅管理员可见的操作日志中。只有经过认证的管理员才能查看你的邮箱地址和备注。',
        ],
      },
      {
        title: 'Cookie 与本地存储',
        paragraphs: [
          '完成邮箱验证后，随机访客会话令牌保存在仅作用于 api.billw.top 的 HttpOnly Cookie 中，页面脚本无法读取。站主模式使用单独的短时 HttpOnly Cookie，绝不共享管理员凭据或管理员会话 Cookie。',
          '浏览器本地存储中还保存随机匿名统计标识、用于方便填写的显示名称以及退出统计开关。你可以随时清除站点数据。',
        ],
      },
      {
        title: '保留期限与删除',
        paragraphs: [
          '原始页面浏览事件保留 90 天后自动删除；长期聚合统计不包含原始事件明细。',
          '访客身份数据在身份存续期间保留。你可以在“账户”页面导出全部个人数据或自行删除：删除会移除邮箱、显示名称、偏好、会话与点赞记录；已公开的评论会保留，但会像历史匿名评论一样与身份解除关联。',
          '每日本地数据库备份保留 30 天，仅服务器管理员可访问。',
        ],
      },
      {
        title: '你的控制',
        paragraphs: [
          '你可以随时用下方开关让当前浏览器退出页面浏览统计，在“账户”页面管理通知偏好、导出数据、退出身份或删除访客数据。',
          '退出仅停止页面浏览统计。评论、留言和点赞是你主动提交的操作，会使用经过邮箱验证的访客身份以防止重复与冒充。',
        ],
      },
      {
        title: '技术局限',
        paragraphs: [
          '任何统计系统都无法百分之百识别真实人类访客。隐私窗口或清除站点数据后的访问会被视为新访客，内容拦截器也可能导致部分访问未被统计。',
          '统计从系统上线后开始，不伪造、不估算历史访问量。',
        ],
      },
    ],
  },
}

const copy = computed(() => content[props.language] || content.en)
</script>

<template>
  <div class="privacy-page">
    <header class="essays-head">
      <p class="eyebrow">{{ t(language, 'privacy.eyebrow') }}</p>
      <h1>{{ t(language, 'privacy.title') }}</h1>
      <p class="essays-intro">{{ copy.intro }}</p>
      <p class="essays-feed">
        <RouterLink :to="otherPath" :lang="language === 'zh' ? 'en' : 'zh-CN'">{{ t(language, 'privacy.langSwitch') }}</RouterLink>
      </p>
    </header>

    <section class="privacy-optout" aria-live="polite">
      <p class="privacy-optout-status">{{ optedOut ? t(language, 'privacy.optedOut') : t(language, 'privacy.optedIn') }}</p>
      <button class="text-btn strong" type="button" :aria-pressed="optedOut ? 'true' : 'false'" @click="toggle">
        {{ optedOut ? t(language, 'privacy.optIn') : t(language, 'privacy.optOut') }}
      </button>
      <p class="form-note">{{ t(language, 'privacy.optOutNote') }}</p>
    </section>

    <div class="privacy-body">
      <section v-for="section in copy.sections" :key="section.title" class="privacy-section">
        <h2>{{ section.title }}</h2>
        <p v-for="paragraph in section.paragraphs" :key="paragraph">{{ paragraph }}</p>
      </section>
    </div>
  </div>
</template>
