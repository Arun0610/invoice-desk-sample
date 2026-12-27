<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, can, label, me } from './api'

const router = useRouter()
const error = ref('')

async function signOut() {
  error.value = ''
  try {
    await api('/logout', { method: 'POST' })
    me.value = undefined // the router asks the server again, then shows the sign-in page
    await router.push('/login')
  } catch (e) {
    error.value = (e as Error).message
  }
}
</script>

<template>
  <p class="sample-note">Sample project, not client work. All companies, people and amounts are invented.</p>
  <header v-if="me" class="top">
    <RouterLink to="/" class="brand">Invoice Desk</RouterLink>
    <nav aria-label="Main">
      <RouterLink to="/">Invoices</RouterLink>
      <RouterLink v-if="can('admin')" to="/people">People</RouterLink>
    </nav>
    <div class="who">
      <span>{{ me.name }} <span class="muted">{{ label(me.role) }}</span></span>
      <button type="button" class="quiet" @click="signOut">Sign out</button>
    </div>
  </header>
  <p v-if="error" class="error" role="alert">{{ error }}</p>
  <RouterView />
</template>
