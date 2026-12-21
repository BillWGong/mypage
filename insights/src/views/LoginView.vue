<script setup>
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, login } from '../api'
import { locale, setLocale, t } from '../i18n'

const route = useRoute()
const router = useRouter()
const username = ref('admin')
const password = ref('')
const error = ref('')
const loading = ref(false)

function messageFor(err) {
  if (err instanceof ApiError) {
    if (err.code === 'invalid_credentials') return t('auth.invalid')
    if (err.code === 'too_many_attempts') return t('auth.tooMany')
    if (err.code === 'network_error' || err.code === 'timeout') return t('common.error')
  }
  return t('auth.invalid')
}

async function submit() {
  if (loading.value) return
  error.value = ''
  if (!username.value.trim() || !password.value) {
    error.value = t('auth.invalid')
    return
  }
  loading.value = true
  try {
    await login(username.value.trim(), password.value)
    const redirect = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/') ? route.query.redirect : '/'
    router.replace(redirect)
  } catch (err) {
    error.value = messageFor(err)
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login-page">
    <div class="login-card">
      <div class="login-head">
        <span class="brand-mark">bw</span>
        <button class="btn btn-ghost btn-small" type="button" @click="setLocale(locale === 'zh' ? 'en' : 'zh')">{{ locale === 'zh' ? 'EN' : '中文' }}</button>
      </div>
      <h1>{{ t('auth.loginTitle') }}</h1>
      <p class="muted">{{ t('auth.loginSubtitle') }}</p>
      <form class="login-form" @submit.prevent="submit">
        <label class="field">
          <span>{{ t('auth.username') }}</span>
          <input v-model="username" class="input" name="username" autocomplete="username" required />
        </label>
        <label class="field">
          <span>{{ t('auth.password') }}</span>
          <input v-model="password" class="input" name="password" type="password" autocomplete="current-password" required />
        </label>
        <p v-if="error" class="form-error" role="alert">{{ error }}</p>
        <button class="btn btn-primary" type="submit" :disabled="loading">{{ loading ? t('auth.loggingIn') : t('auth.login') }}</button>
      </form>
    </div>
  </div>
</template>
