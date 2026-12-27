<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  api, can, date, label, money, moneyShort, PLANS, STATUSES,
  type Invoice, type InvoicePage, type Status, type Summary,
} from '../api'
import MonthChart from '../components/MonthChart.vue'

const route = useRoute()
const router = useRouter()

// Filters live in the address, so a filtered view can be shared or reloaded.
const KEYS = ['q', 'status', 'plan', 'from', 'to', 'sort', 'dir', 'page'] as const
type Key = (typeof KEYS)[number]
const get = (k: Key) => (typeof route.query[k] === 'string' ? (route.query[k] as string) : '')

function set(patch: Partial<Record<Key, string>>) {
  const query: Record<string, string> = {}
  for (const k of KEYS) {
    const v = k in patch ? patch[k] : k === 'page' ? '' : get(k) // any new filter goes back to page 1
    if (v) query[k] = v
  }
  router.replace({ query })
}

const params = (keys: readonly Key[]) =>
  new URLSearchParams(keys.filter((k) => get(k)).map((k) => [k, get(k)])).toString()
const filterQuery = computed(() => params(['q', 'status', 'plan', 'from', 'to']))
const tableQuery = computed(() => params(KEYS))
const exportUrl = computed(() => '/api/invoices.csv?' + params(['q', 'status', 'plan', 'from', 'to', 'sort', 'dir']))

const search = ref(get('q'))
let typing = 0
watch(search, (v) => {
  clearTimeout(typing)
  typing = window.setTimeout(() => { if (v !== get('q')) set({ q: v }) }, 250)
})
watch(() => get('q'), (v) => { search.value = v })

const table = ref<InvoicePage>()
const summary = ref<Summary>()
const error = ref('')
const loading = ref(false)
const notice = ref('')

// Each loader drops its earlier request, so a slow answer can't replace a newer one.
function loader(run: (signal: AbortSignal) => Promise<void>) {
  let current: AbortController | undefined
  const load = async () => {
    current?.abort()
    const mine = (current = new AbortController())
    try {
      await run(mine.signal)
    } catch (e) {
      if (!mine.signal.aborted) error.value = (e as Error).message
    }
  }
  return { load, stop: () => current?.abort() }
}
const tableLoader = loader(async (signal) => {
  loading.value = true
  try {
    table.value = await api<InvoicePage>('/invoices?' + tableQuery.value, { signal })
    error.value = ''
  } finally {
    if (!signal.aborted) loading.value = false
  }
})
const summaryLoader = loader(async (signal) => {
  summary.value = await api<Summary>('/summary?' + filterQuery.value, { signal })
})
watch(tableQuery, tableLoader.load, { immediate: true })
watch(filterQuery, summaryLoader.load, { immediate: true })
onUnmounted(() => { clearTimeout(typing); tableLoader.stop(); summaryLoader.stop() })

const invoiced = computed(() => Object.values(summary.value?.totals ?? {}).reduce((a, b) => a + b, 0))
const pages = computed(() => Math.max(1, Math.ceil((table.value?.total ?? 0) / (table.value?.per_page ?? 1))))
const firstRow = computed(() => (table.value ? (table.value.page - 1) * table.value.per_page + 1 : 0))

const heads = [
  { key: 'number', name: 'Invoice' }, { key: 'customer', name: 'Customer' }, { key: 'plan', name: 'Plan' },
  { key: 'status', name: 'Status' }, { key: 'issued', name: 'Issued' }, { key: 'amount', name: 'Amount' },
]
const sort = computed(() => get('sort') || 'issued')
const dir = computed(() => (get('sort') ? get('dir') || 'asc' : 'desc'))
function sortBy(key: string) {
  const next = sort.value === key ? (dir.value === 'asc' ? 'desc' : 'asc') : key === 'amount' || key === 'issued' ? 'desc' : 'asc'
  set({ sort: key, dir: next })
}

async function changeStatus(row: Invoice, el: HTMLSelectElement) {
  notice.value = ''
  try {
    const saved = await api<Invoice>(`/invoices/${row.id}`, { method: 'PATCH', body: { status: el.value as Status } })
    notice.value = `${saved.number} is now ${saved.status}.`
    await Promise.all([tableLoader.load(), summaryLoader.load()])
  } catch (e) {
    el.value = row.status
    error.value = (e as Error).message
  }
}
</script>

<template>
  <main>
    <h1>Invoices</h1>

    <form class="filters" role="search" @submit.prevent>
      <label class="grow">Search <input v-model="search" type="search" placeholder="Customer or invoice number" /></label>
      <label>Status
        <select :value="get('status')" @change="set({ status: ($event.target as HTMLSelectElement).value })">
          <option value="">Any</option>
          <option v-for="s in STATUSES" :key="s" :value="s">{{ label(s) }}</option>
        </select>
      </label>
      <label>Plan
        <select :value="get('plan')" @change="set({ plan: ($event.target as HTMLSelectElement).value })">
          <option value="">Any</option>
          <option v-for="p in PLANS" :key="p" :value="p">{{ p }}</option>
        </select>
      </label>
      <label>Issued from <input type="date" :value="get('from')" @change="set({ from: ($event.target as HTMLInputElement).value })" /></label>
      <label>Issued to <input type="date" :value="get('to')" @change="set({ to: ($event.target as HTMLInputElement).value })" /></label>
      <button type="button" class="quiet" :disabled="!filterQuery" @click="set({ q: '', status: '', plan: '', from: '', to: '' })">Clear filters</button>
    </form>

    <p v-if="error" class="error" role="alert">{{ error }}
      <button type="button" class="quiet" @click="tableLoader.load(); summaryLoader.load()">Try again</button>
    </p>

    <template v-if="summary">
      <dl class="totals">
        <div class="lead"><dt>Invoiced</dt><dd>{{ moneyShort(invoiced) }}</dd></div>
        <div v-for="s in STATUSES" :key="s"><dt>{{ label(s) }}</dt><dd>{{ moneyShort(summary.totals[s]) }}</dd></div>
      </dl>
      <MonthChart v-if="summary.months.length" :months="summary.months" />
    </template>

    <section v-if="table" class="ledger" :aria-busy="loading">
      <div class="ledger-head">
        <h2>{{ table.total.toLocaleString('en-US') }} {{ table.total === 1 ? 'invoice' : 'invoices' }}</h2>
        <p class="notice" role="status">{{ notice }}</p>
        <a v-if="can('manager') && table.total" class="button" :href="exportUrl" download>Export CSV</a>
      </div>
      <p v-if="!table.total" class="empty">No invoices match these filters. Clear a filter to see more.</p>
      <div v-else class="scroll" tabindex="0" role="region" aria-label="Invoices table">
        <table>
          <thead>
            <tr>
              <th v-for="h in heads" :key="h.key" scope="col" :class="{ num: h.key === 'amount' }"
                :aria-sort="sort === h.key ? (dir === 'asc' ? 'ascending' : 'descending') : undefined">
                <button type="button" @click="sortBy(h.key)">{{ h.name }}<span aria-hidden="true" class="arrow">{{ sort === h.key ? (dir === 'asc' ? '▲' : '▼') : '' }}</span></button>
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in table.rows" :key="r.id">
              <td>{{ r.number }}</td>
              <td>{{ r.customer }}</td>
              <td>{{ r.plan }}</td>
              <td>
                <span class="status" :class="r.status">
                  <select v-if="can('manager')" :value="r.status" :aria-label="`Status of ${r.number}`" @change="changeStatus(r, $event.target as HTMLSelectElement)">
                    <option v-for="s in STATUSES" :key="s" :value="s">{{ label(s) }}</option>
                  </select>
                  <template v-else>{{ label(r.status) }}</template>
                </span>
              </td>
              <td>{{ date(r.issued_on) }}</td>
              <td class="num">{{ money(r.amount_cents) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <nav v-if="table.total" class="pager" aria-label="Table pages">
        <span v-if="table.rows.length">{{ firstRow }} to {{ firstRow + table.rows.length - 1 }} of {{ table.total.toLocaleString('en-US') }}</span>
        <span v-else>This page is past the end of the list.</span>
        <button type="button" :disabled="table.page <= 1" @click="set({ page: String(Math.min(table.page - 1, pages)) })">Previous</button>
        <button type="button" :disabled="table.page >= pages" @click="set({ page: String(table.page + 1) })">Next</button>
      </nav>
    </section>
    <p v-else-if="!error" class="muted" role="status">Loading invoices…</p>
  </main>
</template>
