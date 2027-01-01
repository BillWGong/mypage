<script setup>
import { watchEffect } from 'vue'
import { essaysIndexHead } from 'virtual:essays'
import { coverSrcset, essayWorks } from '../lib/essays'
import { applyHead } from '../lib/head'

const works = essayWorks()

watchEffect(() => applyHead(essaysIndexHead))
</script>

<template>
  <div class="essays-page">
    <header class="essays-head">
      <p class="eyebrow">Writing</p>
      <h1>Essays</h1>
      <p class="essays-intro">Occasional notes on the work we keep, the parts we miss, and the evidence we use to decide what any of it was worth.</p>
      <p class="essays-feed"><a href="/essays/feed.xml">RSS feed</a></p>
    </header>

    <ul class="essay-list">
      <li
        v-for="work in works"
        :key="work.primary.translationGroup"
        class="essay-card"
        :class="{ 'essay-card--no-cover': !work.primary.cover }"
      >
        <picture v-if="work.primary.cover" class="essay-card-cover">
          <source
            v-if="coverSrcset(work.primary)"
            type="image/webp"
            :srcset="coverSrcset(work.primary)"
            sizes="(max-width: 600px) calc(100vw - 48px), 220px"
          />
          <img
            :src="work.primary.cover"
            :width="work.primary.coverWidth"
            :height="work.primary.coverHeight"
            :alt="work.primary.coverAlt"
            decoding="async"
            loading="lazy"
          />
        </picture>
        <div class="essay-card-body">
          <p class="essay-card-meta">
            <time :datetime="work.primary.publishedAt">{{ work.primary.dateLabel }}</time>
          </p>
          <h2>
            <RouterLink :to="work.primary.path">{{ work.primary.title }}</RouterLink>
          </h2>
          <p class="essay-card-description">{{ work.primary.description }}</p>
          <p class="essay-card-languages">
            <template v-if="work.versions.length > 1">
              <RouterLink
                v-for="version in work.versions"
                :key="version.id"
                :to="version.path"
                :hreflang="version.htmlLang"
                :lang="version.htmlLang"
              >{{ version.languageLabel }}</RouterLink>
            </template>
            <span v-else class="essay-card-language-note" lang="en">
              {{ work.primary.language === 'zh' ? 'Chinese only' : 'English only' }}
            </span>
          </p>
        </div>
      </li>
    </ul>
  </div>
</template>
