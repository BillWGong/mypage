<script setup>
import { computed, defineAsyncComponent, ref, watchEffect } from 'vue'
import NotFoundView from './NotFoundView.vue'
import CopyForAi from '../components/CopyForAi.vue'
import ArticleViews from '../components/ArticleViews.vue'
import LikeButton from '../components/LikeButton.vue'
import CommentSection from '../components/CommentSection.vue'
import RingDemo from '../components/RingDemo.vue'
import EssayContents from '../components/EssayContents.vue'
import EssayColophon from '../components/EssayColophon.vue'
import { adjacentEssays, coverSrcset, findEssay, versionsOf } from '../lib/essays'
import { applyHead } from '../lib/head'

// Loaded only when a reader opens an image.
const EssayImageViewer = defineAsyncComponent(() => import('../components/EssayImageViewer.vue'))

const props = defineProps({
  slug: { type: String, required: true },
  language: { type: String, required: true },
})

const essay = computed(() => findEssay(props.slug, props.language))
const versions = computed(() => (essay.value ? versionsOf(essay.value) : []))
const adjacent = computed(() => (essay.value ? adjacentEssays(essay.value) : { previous: null, next: null }))
const embeddedHtml = computed(() => {
  if (!essay.value || essay.value.embed !== 'ring' || !essay.value.html) return null
  const split = essay.value.html.indexOf('<h2')
  if (split < 0) return null
  return {
    before: essay.value.html.slice(0, split),
    after: essay.value.html.slice(split),
  }
})

const bodyEl = ref(null)
const viewer = ref(null)

function openViewer(event) {
  const button = event.target.closest?.('button.essay-figure')
  if (!button || !bodyEl.value?.contains(button)) return
  const buttons = [...bodyEl.value.querySelectorAll('button.essay-figure')]
  const images = buttons.map((item) => {
    const image = item.querySelector('img')
    return { src: image?.currentSrc || image?.src || '', alt: image?.alt || '' }
  })
  viewer.value = { images, index: Math.max(0, buttons.indexOf(button)) }
}

watchEffect(() => essay.value && applyHead(essay.value.head))
</script>

<template>
  <article
    v-if="essay"
    class="essay"
    :class="{ 'essay-zh': essay.language === 'zh' }"
    :lang="essay.htmlLang"
  >
    <p class="essay-back" lang="en"><RouterLink to="/essays">Back to Essays</RouterLink></p>

    <header class="essay-header">
      <p class="eyebrow" lang="en">Essay · <time :datetime="essay.publishedAt">{{ essay.dateLabel }}</time><ArticleViews :article-id="essay.translationGroup" :language="essay.language" /></p>
      <h1>{{ essay.title }}</h1>
      <p class="essay-byline">{{ essay.author }}</p>
      <p class="essay-deck">{{ essay.description }}</p>

      <div class="essay-tools" lang="en">
        <CopyForAi :text="essay.copyText" />
        <a class="essay-tool" :href="essay.markdownPath">Markdown</a>
        <span v-if="versions.length > 1" class="essay-languages">
          <RouterLink
            v-for="version in versions"
            :key="version.id"
            :to="version.path"
            :hreflang="version.htmlLang"
            :lang="version.htmlLang"
            :aria-current="version.id === essay.id ? 'page' : undefined"
          >{{ version.languageLabel }}</RouterLink>
        </span>
        <span v-else class="essay-language-note" lang="en">
          {{ essay.language === 'zh' ? 'Chinese only' : 'English only' }}
        </span>
      </div>
    </header>

    <figure v-if="essay.cover" class="essay-cover">
      <picture>
        <source
          v-if="coverSrcset(essay)"
          type="image/webp"
          :srcset="coverSrcset(essay)"
          sizes="(max-width: 600px) calc(100vw - 48px), min(calc(100vw - 64px), 704px)"
        />
        <img
          :src="essay.cover"
          :width="essay.coverWidth"
          :height="essay.coverHeight"
          :alt="essay.coverAlt"
          decoding="async"
          fetchpriority="high"
        />
      </picture>
    </figure>

    <EssayContents :key="`toc-${essay.path}`" :toc="essay.toc ?? []" :language="essay.language" />

    <template v-if="essay.embed === 'ring' && embeddedHtml">
      <section class="essay-body" v-html="embeddedHtml.before"></section>
      <RingDemo :language="essay.language" />
      <section class="essay-body" v-html="embeddedHtml.after"></section>
    </template>
    <section v-else ref="bodyEl" class="essay-body" v-html="essay.html" @click="openViewer"></section>

    <EssayColophon
      :key="`colophon-${essay.path}`"
      :essay="essay"
      :previous="adjacent.previous"
      :next="adjacent.next"
    />

    <footer class="essay-footer" lang="en">
      <p v-if="essay.externalLinks.length" class="essay-also">
        Also published on
        <template v-for="(link, index) in essay.externalLinks" :key="link.url">
          <span v-if="index" class="essay-also-separator" aria-hidden="true">·</span>
          <a :href="link.url">{{ link.label }}</a>
        </template>
      </p>
      <p class="essay-archive">This is the official archived edition of this essay, with the complete text available in HTML and Markdown.</p>
    </footer>

    <section class="essay-engagement" :aria-label="essay.language === 'zh' ? '互动' : 'Engagement'">
      <LikeButton :article-id="essay.translationGroup" :language="essay.language" />
      <CommentSection
        :key="`${essay.translationGroup}-${essay.language}`"
        :article-id="essay.translationGroup"
        :language="essay.language"
      />
    </section>

    <component
      :is="EssayImageViewer"
      v-if="viewer"
      :images="viewer.images"
      :index="viewer.index"
      :language="essay.language"
      @update:index="viewer.index = $event"
      @close="viewer = null"
    />
  </article>

  <NotFoundView v-else />
</template>
