<script setup>
import { computed, watchEffect } from 'vue'
import NotFoundView from './NotFoundView.vue'
import CopyForAi from '../components/CopyForAi.vue'
import ArticleViews from '../components/ArticleViews.vue'
import LikeButton from '../components/LikeButton.vue'
import CommentSection from '../components/CommentSection.vue'
import { coverSrcset, findEssay, versionsOf } from '../lib/essays'
import { applyHead } from '../lib/head'

const props = defineProps({
  slug: { type: String, required: true },
  language: { type: String, required: true },
})

const essay = computed(() => findEssay(props.slug, props.language))
const versions = computed(() => (essay.value ? versionsOf(essay.value) : []))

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
        <span class="essay-languages">
          <RouterLink
            v-for="version in versions"
            :key="version.id"
            :to="version.path"
            :hreflang="version.htmlLang"
            :lang="version.htmlLang"
            :aria-current="version.id === essay.id ? 'page' : undefined"
          >{{ version.languageLabel }}</RouterLink>
        </span>
      </div>
    </header>

    <figure class="essay-cover">
      <picture>
        <source
          type="image/webp"
          :srcset="coverSrcset(essay)"
          sizes="(max-width: 600px) calc(100vw - 48px), min(calc(100vw - 64px), 704px)"
        />
        <img
          :src="essay.cover"
          :width="essay.coverWidth"
          :height="essay.coverHeight"
          :alt="essay.coverAlt"
          fetchpriority="high"
        />
      </picture>
    </figure>

    <section class="essay-body" v-html="essay.html"></section>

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
  </article>

  <NotFoundView v-else />
</template>
