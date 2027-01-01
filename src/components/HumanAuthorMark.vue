<script setup>
// Original monochrome stamp: a small smiling face and the line "THE AUTHOR IS
// NOT AN AI". It states that the author is a person — nothing about AI
// detection, certification, or how the text was drafted.
defineProps({
  label: { type: String, default: 'The author is a human, not an AI' },
})
</script>

<template>
  <svg
    class="human-author-mark"
    xmlns="http://www.w3.org/2000/svg"
    viewBox="0 0 148 48"
    role="img"
    :aria-label="label"
    focusable="false"
  >
    <title>{{ label }}</title>
    <path
      d="M0.75 0.75H136.25A11 11 0 0 1 147.25 11.75V47.25H11.75A11 11 0 0 1 0.75 36.25Z"
      fill="none"
      stroke="currentColor"
      stroke-width="1.5"
    />
    <g fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round">
      <circle cx="25" cy="24" r="10.75" />
      <path d="M19.5 27.1C21.7 30.6 28.3 30.6 30.5 27.1" />
    </g>
    <g fill="currentColor">
      <circle cx="21.4" cy="20.6" r="1.45" />
      <circle cx="28.6" cy="20.6" r="1.45" />
    </g>
    <text
      x="44"
      y="17.4"
      fill="currentColor"
      font-family="system-ui, -apple-system, 'Segoe UI', 'Helvetica Neue', Arial, sans-serif"
      font-size="7.2"
      font-weight="600"
      letter-spacing="1.75"
    >THE AUTHOR IS</text>
    <text
      x="43.4"
      y="37.8"
      fill="currentColor"
      font-family="system-ui, -apple-system, 'Segoe UI', 'Helvetica Neue', Arial, sans-serif"
      font-size="16.8"
      font-weight="800"
      letter-spacing="-0.35"
    >NOT AN AI</text>
  </svg>
</template>
