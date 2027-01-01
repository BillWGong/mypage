<script setup>
import { computed } from 'vue'
import HumanAuthorMark from './HumanAuthorMark.vue'
import EssayShare from './EssayShare.vue'

const props = defineProps({
  essay: { type: Object, required: true },
  previous: { type: Object, default: null },
  next: { type: Object, default: null },
})

const canonical = computed(() => props.essay.head?.canonical ?? '')
</script>

<template>
  <aside class="colophon" lang="en" :aria-label="`About this essay: ${essay.title}`">
    <div class="colophon-card">
      <span class="colophon-watermark" aria-hidden="true">©</span>

      <div class="colophon-head">
        <p class="colophon-title">{{ essay.title }}</p>
        <p class="colophon-url">{{ canonical }}</p>
      </div>

      <div class="colophon-main" :class="{ 'colophon-main--no-mark': essay.authorMark !== 'human' }">
        <dl class="colophon-facts">
          <div class="colophon-row">
            <dt>Author</dt>
            <dd>{{ essay.author }}</dd>
          </div>
          <div class="colophon-row">
            <dt>Published</dt>
            <dd><time :datetime="essay.publishedAt">{{ essay.dateLabel }}</time></dd>
          </div>
          <div v-if="essay.updatedAt !== essay.publishedAt" class="colophon-row">
            <dt>Updated</dt>
            <dd><time :datetime="essay.updatedAt">{{ essay.updatedLabel }}</time></dd>
          </div>
          <div class="colophon-row">
            <dt>Copyright</dt>
            <dd>
              <RouterLink v-if="essay.copyrightPath" :to="essay.copyrightPath">{{ essay.licenseLabel }}</RouterLink>
              <a v-else :href="essay.licenseUrl" target="_blank" rel="noopener noreferrer">{{ essay.licenseLabel }}</a>
            </dd>
          </div>
          <div class="colophon-row">
            <dt>Reading</dt>
            <dd>{{ essay.readingLabel }}</dd>
          </div>
        </dl>

        <div v-if="essay.authorMark === 'human'" class="colophon-mark">
          <HumanAuthorMark />
        </div>
      </div>

      <p v-if="essay.writing === 'human-only'" class="colophon-writing">
        Written entirely by a human, without AI assistance.
      </p>

      <EssayShare :url="canonical" :title="essay.title" :qr-src="`${essay.path}/qr.svg`" />

      <nav v-if="previous || next" class="colophon-nav" :class="{ 'colophon-nav--single': !previous || !next }" aria-label="More essays">
        <RouterLink v-if="previous" class="colophon-nav-link" :to="previous.path" :hreflang="previous.htmlLang">
          <span class="colophon-nav-label">← Previous essay</span>
          <span class="colophon-nav-title">{{ previous.title }}</span>
        </RouterLink>
        <RouterLink v-if="next" class="colophon-nav-link colophon-nav-next" :to="next.path" :hreflang="next.htmlLang">
          <span class="colophon-nav-label">Next essay →</span>
          <span class="colophon-nav-title">{{ next.title }}</span>
        </RouterLink>
      </nav>
    </div>
  </aside>
</template>
