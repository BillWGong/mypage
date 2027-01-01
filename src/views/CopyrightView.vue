<script setup>
import { computed, watchEffect } from 'vue'
import { applyHead, copyrightHead } from '../lib/head'
import { t } from '../lib/i18n'

const props = defineProps({
  language: { type: String, required: true },
})

watchEffect(() => applyHead(copyrightHead(props.language)))

const otherPath = computed(() => (props.language === 'zh' ? '/copyright' : '/copyright/zh'))

const content = {
  en: {
    eyebrow: 'Copyright',
    title: 'Copyright & content license',
    intro: 'The writing, photographs and code on this site are different kinds of work, so each has its own terms. This page explains what you may share freely, what needs permission, and how to ask.',
    sections: [
      {
        title: 'Ownership',
        paragraphs: [
          'Unless a page states otherwise, all original essays, photographs, screenshots and other original material published on billw.top are © their publication year BillW Gong. Each essay shows its copyright notice and license at the end of the page.',
          '26:SELECTED is an original editorial publication by BillW Gong. Third-party covers, images and marks it references remain the property of their respective owners.',
        ],
      },
      {
        title: 'Sharing and quotation',
        paragraphs: [
          'You are welcome to share links to any page on this site. Links can be posted anywhere without asking.',
          'Short quotations for non-commercial commentary, criticism, teaching, research or personal sharing are permitted, provided you credit the author (BillW Gong), the article title and a link to the original URL, and do not distort the meaning of the original.',
        ],
      },
      {
        title: 'Republishing and translation',
        paragraphs: [
          'Republishing an essay in full, translating it into another language, or publishing an adaptation — including rewritten, condensed or reorganized versions — requires prior written permission. Please ask before you publish.',
        ],
      },
      {
        title: 'Photography and visual materials',
        paragraphs: [
          'Photographs, screenshots and images created by BillW Gong are original works and are not automatically licensed for reuse. A photograph may appear in a short quotation only together with the surrounding text and under the conditions above; reposting it on its own, using it as a cover or including it in another publication requires permission.',
          'Personal photographs may show other people. Please do not reuse them.',
        ],
      },
      {
        title: 'Third-party materials',
        paragraphs: [
          'Some images, screenshots, trademarks, logos, quotations and links belong to third parties and are used for commentary, identification or editorial reference only. They are not covered by BillW Gong’s copyright and remain subject to the rights and terms of their owners.',
          'If you own the rights to something published here and believe it is used improperly, email me and I will review it promptly.',
        ],
      },
      {
        title: 'Open-source software',
        paragraphs: [
          'The terms above cover writing and original visual works, not software. Independent open-source projects (for example dsh-go-mac and contextlint) follow the license stated in each project’s repository, such as AGPL-3.0.',
          'The source code of this website is published on GitHub for reference. No license is granted for the site’s code, design or brand assets unless a repository states otherwise.',
        ],
      },
      {
        title: 'Permission requests',
        paragraphs: [
          'For republishing, translation, adaptation, commercial use or any other reuse, email banlangencn@gmail.com. Please include your name and publication, the essay and material you want to use, where and how it will be used, and whether the use is commercial.',
          'Requests are reviewed individually, and permission is only granted in writing.',
        ],
      },
    ],
    note: 'Nothing on this page limits your statutory rights under applicable copyright law, including fair use or fair dealing, the right to quote, and the freedom to use facts and ideas.',
    contactLabel: 'Email permission requests',
    contact: 'banlangencn@gmail.com',
    langSwitch: '简体中文',
  },
  zh: {
    eyebrow: '版权',
    title: '版权与内容许可',
    intro: '本站的文字、照片与代码属于不同类型的作品，因此分别适用不同的条款。本页说明哪些内容可以自由分享、哪些需要事先获得授权，以及如何联系我。',
    sections: [
      {
        title: '权利归属',
        paragraphs: [
          '除页面另有说明外，billw.top 上发表的原创文章、照片、截图及其他原创内容，著作权归 BillW Gong 所有，© 发表年份。每篇文章末尾都会标明其版权声明与许可方式。',
          '26:SELECTED 是 BillW Gong 的原创年度编辑出版物；其中引用的第三方封面、图片与商标归各自权利人所有。',
        ],
      },
      {
        title: '分享与引用',
        paragraphs: [
          '欢迎分享本站任意页面的链接，无需事先询问。',
          '为非商业性的评论、批评、教学、研究或个人分享目的，可以合理短篇摘引原文，但须注明作者（BillW Gong）、文章标题并附上原文链接，且不得歪曲原文含义。',
        ],
      },
      {
        title: '转载与翻译',
        paragraphs: [
          '全文转载、翻译发布，以及改编发布（包括改写、删节或重新组织的版本）均需事先获得书面授权。请在发布前联系我。',
        ],
      },
      {
        title: '摄影与视觉素材',
        paragraphs: [
          'BillW Gong 拍摄或制作的原创照片、截图与图像属于原创作品，不自动开放转载许可。照片仅可在符合上述条件的短篇摘引中随正文一并出现；单独转载、用作封面或收入其他出版物均需获得授权。',
          '部分个人照片中可能包含其他人，请勿转载使用。',
        ],
      },
      {
        title: '第三方素材',
        paragraphs: [
          '部分图片、截图、商标、标识、引文与链接归第三方所有，仅用于评论、说明或编辑性引用，不在 BillW Gong 的著作权范围内，仍受对应权利人的权利与条款约束。',
          '如果你是本站某份素材的权利人并认为使用不当，请发邮件告知，我会尽快核查处理。',
        ],
      },
      {
        title: '开源软件',
        paragraphs: [
          '以上条款适用于文字与原创视觉作品，不适用于软件。独立开源项目（例如 dsh-go-mac、contextlint）继续遵循各自仓库声明的许可证，如 AGPL-3.0。',
          '本网站的源代码在 GitHub 公开供参考；除非仓库另有说明，否则不授予本站代码、设计或品牌素材的任何许可。',
        ],
      },
      {
        title: '申请授权',
        paragraphs: [
          '如需转载、翻译、改编、商业使用或以其他方式使用本站内容，请发送邮件至 banlangencn@gmail.com。请说明你的姓名与发布平台、希望使用的文章与素材、使用方式和用途，以及是否属于商业用途。',
          '每一份申请都会单独审阅，授权仅以书面形式作出。',
        ],
      },
    ],
    note: '本页内容不限制法律赋予你的任何权利，包括合理使用、法定许可、引用权，以及自由使用事实与思想的权利。',
    contactLabel: '发送授权申请邮件',
    contact: 'banlangencn@gmail.com',
    langSwitch: 'English',
  },
}

const copy = computed(() => content[props.language] || content.en)
</script>

<template>
  <div class="privacy-page copyright-page">
    <header class="essays-head">
      <p class="eyebrow">{{ copy.eyebrow }}</p>
      <h1>{{ copy.title }}</h1>
      <p class="essays-intro">{{ copy.intro }}</p>
      <p class="essays-feed">
        <RouterLink :to="otherPath" :lang="language === 'zh' ? 'en' : 'zh-CN'">{{ copy.langSwitch }}</RouterLink>
      </p>
    </header>

    <div class="privacy-body">
      <section v-for="section in copy.sections" :key="section.title" class="privacy-section">
        <h2>{{ section.title }}</h2>
        <p v-for="paragraph in section.paragraphs" :key="paragraph">{{ paragraph }}</p>
      </section>
      <p class="copyright-note">{{ copy.note }}</p>
      <p class="copyright-contact">
        <span>{{ copy.contactLabel }}</span>
        <a :href="`mailto:${copy.contact}`">{{ copy.contact }}</a>
      </p>
    </div>
  </div>
</template>
