<script setup>
import { watchEffect } from 'vue'
import { applyHead, notFoundHead } from '../lib/head'

watchEffect(() => applyHead(notFoundHead))
</script>

<template>
  <div class="not-found">
    <p class="eyebrow">404</p>
    <h1>This page doesn’t exist.</h1>
    <p><RouterLink to="/">Back home</RouterLink></p>
  </div>
</template>
