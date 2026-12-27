<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { moneyShort, PLANS, type Month } from '../api'

const props = defineProps<{ months: Month[] }>()

const box = ref<HTMLElement>()
const width = ref(800)
let watcher: ResizeObserver | undefined
onMounted(() => {
  watcher = new ResizeObserver(([e]) => { width.value = Math.max(280, e.contentRect.width) })
  watcher.observe(box.value!)
})
onUnmounted(() => watcher?.disconnect())

const H = 240, TOP = 12, BOTTOM = 26, LEFT = 52
const asTable = ref(false)
const active = ref(-1)

const total = (m: Month) => PLANS.reduce((sum, p) => sum + (m.plans[p] ?? 0), 0)

// Round the axis up to a clean number with about four gridlines.
const step = computed(() => {
  const raw = Math.max(...props.months.map(total), 100) / 4
  const mag = 10 ** Math.floor(Math.log10(raw))
  return [1, 2, 2.5, 5, 10].map((n) => n * mag).find((n) => n >= raw)!
})
const top = computed(() => Math.ceil(Math.max(...props.months.map(total), 100) / step.value) * step.value)
const ticks = computed(() => Array.from({ length: Math.round(top.value / step.value) + 1 }, (_, i) => i * step.value))
const y = (v: number) => TOP + (H - TOP - BOTTOM) * (1 - v / top.value)

const compact = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', notation: 'compact', maximumFractionDigits: 1 })
const monthName = (m: string, year: 'numeric' | undefined) =>
  new Intl.DateTimeFormat('en-GB', { month: 'short', year, timeZone: 'UTC' }).format(new Date(m + '-01'))

const band = computed(() => (width.value - LEFT) / props.months.length)
const bar = computed(() => Math.min(24, Math.max(3, band.value * 0.62)))
const every = computed(() => Math.max(1, Math.ceil(44 / band.value)))

const columns = computed(() => props.months.map((m, i) => {
  const x = LEFT + band.value * i + (band.value - bar.value) / 2
  let base = 0
  const parts = PLANS.filter((p) => m.plans[p]).map((p) => {
    const bottom = y(base)
    base += m.plans[p]!
    return { plan: p, y: y(base), h: bottom - y(base) }
  })
  return {
    month: m, x, mid: LEFT + band.value * (i + 0.5),
    parts: parts.map((s, k) => {
      const last = k === parts.length - 1
      const h = Math.max(1, s.h - (k ? 2 : 0)) // 2px gap between stacked parts
      const r = last ? Math.min(4, h, bar.value / 2) : 0
      return { plan: s.plan, d: `M${x} ${s.y + h}V${s.y + r}Q${x} ${s.y} ${x + r} ${s.y}H${x + bar.value - r}Q${x + bar.value} ${s.y} ${x + bar.value} ${s.y + r}V${s.y + h}Z` }
    }),
  }
}))

const tip = computed(() => columns.value[active.value])
const tipLeft = computed(() => (tip.value ? Math.min(Math.max(tip.value.mid, 95), width.value - 95) : 0))

function move(by: number) {
  const n = props.months.length
  active.value = active.value < 0 ? n - 1 : Math.min(n - 1, Math.max(0, active.value + by))
}
</script>

<template>
  <figure class="chart">
    <figcaption>
      <h2>Invoiced per month, by plan</h2>
      <ul class="legend"><li v-for="p in PLANS" :key="p"><i :class="p.toLowerCase()" />{{ p }}</li></ul>
      <button type="button" class="quiet" :aria-pressed="asTable" @click="asTable = !asTable">{{ asTable ? 'Show chart' : 'Show as table' }}</button>
    </figcaption>
    <div v-show="!asTable" ref="box" class="plot" @pointerleave="active = -1">
      <svg :viewBox="`0 0 ${width} ${H}`" :width="width" :height="H" role="img" tabindex="0"
        aria-label="Stacked columns of invoiced amount per month. Use the arrow keys to read each month."
        @keydown.right.prevent="move(1)" @keydown.left.prevent="move(-1)" @blur="active = -1">
        <g class="axis">
          <template v-for="t in ticks" :key="t">
            <line :x1="LEFT" :x2="width" :y1="y(t)" :y2="y(t)" :class="{ base: t === 0 }" />
            <text :x="LEFT - 8" :y="y(t)" text-anchor="end" dominant-baseline="middle">{{ compact.format(t / 100) }}</text>
          </template>
        </g>
        <g v-for="(c, i) in columns" :key="c.month.month" @pointerenter="active = i" @click="active = i">
          <rect class="hit" :class="{ on: active === i }" :x="LEFT + band * i" :y="TOP" :width="band" :height="H - TOP - BOTTOM" />
          <path v-for="s in c.parts" :key="s.plan" :d="s.d" :class="s.plan.toLowerCase()" />
          <text v-if="(columns.length - 1 - i) % every === 0" class="month" :x="i === columns.length - 1 && band < 30 ? width : c.mid" :y="H - 8" :text-anchor="i === columns.length - 1 && band < 30 ? 'end' : 'middle'">{{ monthName(c.month.month, undefined) }}</text>
        </g>
      </svg>
      <div v-if="tip" class="tip" role="status" :style="{ left: tipLeft + 'px' }">
        <strong>{{ monthName(tip.month.month, 'numeric') }}</strong>
        <span v-for="p in PLANS" :key="p"><i :class="p.toLowerCase()" />{{ p }}<b>{{ moneyShort(tip.month.plans[p] ?? 0) }}</b></span>
        <span class="sum">Total<b>{{ moneyShort(total(tip.month)) }}</b></span>
      </div>
    </div>
    <div v-if="asTable" class="scroll" tabindex="0" role="region" aria-label="Invoiced per month">
      <table>
        <thead><tr><th scope="col">Month</th><th v-for="p in PLANS" :key="p" scope="col" class="num">{{ p }}</th><th scope="col" class="num">Total</th></tr></thead>
        <tbody>
          <tr v-for="m in months" :key="m.month">
            <td>{{ monthName(m.month, 'numeric') }}</td>
            <td v-for="p in PLANS" :key="p" class="num">{{ moneyShort(m.plans[p] ?? 0) }}</td>
            <td class="num">{{ moneyShort(total(m)) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </figure>
</template>
