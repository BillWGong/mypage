<script setup>
import { computed, watchEffect } from 'vue'
import CopyForAi from '../components/CopyForAi.vue'
import { coverSrcset, findEssay, versionsOf } from '../lib/essays'
import { applyHead, notFoundHead } from '../lib/head'

const props = defineProps({
  slug: { type: String, required: true },
  language: { type: String, required: true },
})

const essay = computed(() => findEssay(props.slug, props.language))
const versions = computed(() => (essay.value ? versionsOf(essay.value) : []))

watchEffect(() => applyHead(essay.value ? essay.value.head : notFoundHead))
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
      <p class="eyebrow" lang="en">Essay · <time :datetime="essay.publishedAt">{{ essay.dateLabel }}</time></p>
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
  </article>

  <div v-else class="not-found">
    <p class="eyebrow">404</p>
    <h1>We couldn’t find that essay.</h1>
    <p>The address may be wrong, or the piece may not exist in this language.</p>
    <p><RouterLink to="/essays">Back to Essays</RouterLink></p>
  </div>
</template>
