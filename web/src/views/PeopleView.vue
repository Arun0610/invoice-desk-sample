<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, can, label, me, type Role, type User } from '../api'

const router = useRouter()
const people = ref<User[]>()
const error = ref('')
const notice = ref('')
const roles: Role[] = ['viewer', 'manager', 'admin']

async function load() {
  error.value = ''
  try { people.value = await api<User[]>('/users') } catch (e) { error.value = (e as Error).message }
}
onMounted(load)

async function changeRole(person: User, el: HTMLSelectElement) {
  error.value = notice.value = ''
  try {
    const saved = await api<User>(`/users/${person.id}`, { method: 'PATCH', body: { role: el.value } })
    Object.assign(person, saved)
    notice.value = `${saved.name} is now ${saved.role === 'admin' ? 'an' : 'a'} ${saved.role}.`
    if (me.value?.id === saved.id) {
      me.value = saved
      if (!can('admin')) router.push('/')
    }
  } catch (e) {
    el.value = person.role
    error.value = (e as Error).message
  }
}
</script>

<template>
  <main>
    <h1>People</h1>
    <p class="muted">Viewers can browse. Managers can also change invoice status and export. Admins can also change roles.</p>
    <p v-if="error" class="error" role="alert">{{ error }} <button v-if="!people" type="button" class="quiet" @click="load">Try again</button></p>
    <p class="notice" role="status">{{ notice }}</p>
    <div v-if="people" class="scroll" tabindex="0" role="region" aria-label="People table">
      <table>
        <thead><tr><th scope="col">Name</th><th scope="col">Email</th><th scope="col">Role</th></tr></thead>
        <tbody>
          <tr v-for="p in people" :key="p.id">
            <td>{{ p.name }}<span v-if="p.id === me?.id" class="muted"> (you)</span></td>
            <td>{{ p.email }}</td>
            <td>
              <select :value="p.role" :aria-label="`Role of ${p.name}`" @change="changeRole(p, $event.target as HTMLSelectElement)">
                <option v-for="r in roles" :key="r" :value="r">{{ label(r) }}</option>
              </select>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </main>
</template>
