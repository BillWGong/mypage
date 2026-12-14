<script setup>
import { onUnmounted, ref } from 'vue'

const props = defineProps({
  text: { type: String, required: true },
})

const status = ref('')
let timer

function legacyCopy(value) {
  const area = document.createElement('textarea')
  area.value = value
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.top = '-1000px'
  document.body.appendChild(area)
  area.select()
  try {
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    area.remove()
  }
}

async function copy() {
  let copied = false
  try {
    await navigator.clipboard.writeText(props.text)
    copied = true
  } catch {
    copied = legacyCopy(props.text)
  }

  status.value = copied ? 'Copied to clipboard' : 'Copy failed — open Markdown instead'
  clearTimeout(timer)
  timer = setTimeout(() => {
    status.value = ''
  }, 3000)
}

onUnmounted(() => clearTimeout(timer))
</script>

<template>
  <button class="essay-tool" type="button" @click="copy">Copy for AI</button>
  <span class="essay-tool-status" role="status">{{ status }}</span>
</template>
