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

// Neighbouring works in publication order, preferring the edition in the
// reader's current language so single-language essays never lead to a dead end.
export function adjacentEssays(essay) {
  const works = essayWorks()
  const index = works.findIndex((work) => work.primary.translationGroup === essay.translationGroup)
  if (index === -1) return { previous: null, next: null }
  const pick = (work) => {
    if (!work) return null
    const target = work.versions.find((version) => version.language === essay.language) ?? work.primary
    return { title: target.title, path: target.path, htmlLang: target.htmlLang }
  }
  return { previous: pick(works[index + 1]), next: pick(works[index - 1]) }
}
