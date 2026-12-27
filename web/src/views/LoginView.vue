<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, me, type User } from '../api'

const router = useRouter()
const route = useRoute()
const email = ref('')
const password = ref('')
const error = ref('')
const busy = ref(false)

const samples = [
  { role: 'Viewer', email: 'viewer@example.com', does: 'Browse and filter invoices.' },
  { role: 'Manager', email: 'manager@example.com', does: 'Also change invoice status and export CSV.' },
  { role: 'Admin', email: 'admin@example.com', does: "Also change people's roles." },
]

async function signIn() {
  error.value = ''
  busy.value = true
  try {
    me.value = await api<User>('/login', { method: 'POST', body: { email: email.value, password: password.value } })
    const next = route.query.next
    // Only follow paths inside this app.
    await router.replace(typeof next === 'string' && /^\/(?![/\\])/.test(next) ? next : '/')
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

function useSample(address: string) {
  email.value = address
  password.value = 'sample-only'
  signIn()
}
</script>

<template>
  <main class="login">
    <section>
      <h1>Invoice Desk</h1>
      <form @submit.prevent="signIn">
        <label>Email <input v-model="email" type="email" autocomplete="username" required /></label>
        <label>Password <input v-model="password" type="password" autocomplete="current-password" required /></label>
        <p v-if="error" class="error" role="alert">{{ error }}</p>
        <button type="submit" class="primary" :disabled="busy">{{ busy ? 'Signing in…' : 'Sign in' }}</button>
      </form>
    </section>
    <section aria-labelledby="try">
      <h2 id="try">Try a sample account</h2>
      <ul class="samples">
        <li v-for="s in samples" :key="s.role">
          <button type="button" :disabled="busy" @click="useSample(s.email)">
            <strong>Sign in as {{ s.role.toLowerCase() }}</strong>
            <span>{{ s.does }}</span>
          </button>
        </li>
      </ul>
      <p class="muted">Every sample account uses the password <code>sample-only</code>. Changes are undone every hour.</p>
    </section>
  </main>
</template>
