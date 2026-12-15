<script setup>
import { watchEffect } from 'vue'
import { applyHead, notFoundHead } from '../lib/head'

watchEffect(() => applyHead(notFoundHead))
</script>

<template>
  <section class="not-found">
    <h1>404<span class="title-dot">.</span></h1>
    <p>This page doesn’t exist.</p>
    <nav aria-label="Find another page">
      <RouterLink to="/">Back home</RouterLink>
      <RouterLink to="/essays">Read essays</RouterLink>
    </nav>
  </section>
</template>
