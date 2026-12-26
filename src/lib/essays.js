import { essays, editions } from 'virtual:essays'

export function coverSrcset(essay) {
  if (!essay.cover || !essay.cover.endsWith('.jpg')) return ''
  const base = essay.cover.slice(0, -4)
  return `${base}-344.webp 344w, ${base}-688.webp 688w, ${base}-1200.webp 1200w`
}

export function findEssay(slug, language) {
  return essays.find((essay) => essay.slug === slug && essay.language === language) ?? null
}

export async function prepareEssay(slug, language) {
  const essay = findEssay(slug, language)
  if (!essay || essay.html !== undefined) return
  const { default: content } = await editions[essay.path]()
  Object.assign(essay, content)
}

export function versionsOf(essay) {
  return essays.filter((candidate) => candidate.translationGroup === essay.translationGroup)
}

export function essayWorks() {
  const groups = new Map()
  for (const essay of essays) {
    if (!groups.has(essay.translationGroup)) groups.set(essay.translationGroup, [])
    groups.get(essay.translationGroup).push(essay)
  }

  return [...groups.values()]
    .map((versions) => ({
      primary: versions.find((version) => version.language === 'en') ?? versions[0],
      versions: versions
        .slice()
        .sort((a, b) => ['en', 'zh'].indexOf(a.language) - ['en', 'zh'].indexOf(b.language)),
    }))
    .sort((a, b) => b.primary.publishedAt.localeCompare(a.primary.publishedAt))
}
