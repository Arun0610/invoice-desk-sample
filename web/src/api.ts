import { ref } from 'vue'

export type Role = 'viewer' | 'manager' | 'admin'
export interface User { id: number; name: string; email: string; role: Role }

export const STATUSES = ['paid', 'open', 'overdue', 'refunded'] as const
export const PLANS = ['Starter', 'Team', 'Business'] as const
export type Status = (typeof STATUSES)[number]
export type Plan = (typeof PLANS)[number]

export interface Invoice {
  id: number; number: string; customer: string; plan: Plan
  status: Status; amount_cents: number; issued_on: string
}
export interface InvoicePage { rows: Invoice[]; total: number; page: number; per_page: number }
export interface Month { month: string; plans: Partial<Record<Plan, number>> }
export interface Summary { totals: Record<Status, number>; months: Month[] }

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message) }
}

/** The signed-in person. undefined means we haven't asked the server yet. */
export const me = ref<User | null | undefined>(undefined)

export async function api<T>(path: string, init: { method?: string; body?: unknown; signal?: AbortSignal } = {}): Promise<T> {
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method: init.method,
      signal: init.signal,
      headers: init.body ? { 'Content-Type': 'application/json' } : undefined,
      body: init.body ? JSON.stringify(init.body) : undefined,
    })
  } catch (e) {
    if (init.signal?.aborted) throw e
    throw new ApiError(0, "Can't reach the server. Check your connection and try again.")
  }
  if (res.status === 204) return undefined as T
  const body = await res.json().catch(() => null)
  if (!res.ok) {
    if (res.status === 401 && path !== '/login') me.value = null
    throw new ApiError(res.status, body?.error ?? 'The server sent an unexpected answer. Try again.')
  }
  return body as T
}

export async function loadMe() {
  try {
    me.value = await api<User>('/me')
  } catch (e) {
    if (!(e instanceof ApiError) || e.status !== 401) throw e
    me.value = null
  }
}

const rank: Record<Role, number> = { viewer: 1, manager: 2, admin: 3 }
/** Hides what a role can't use. The server enforces the same rule itself. */
export const can = (role: Role) => !!me.value && rank[me.value.role] >= rank[role]

const usd = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' })
const usdShort = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 0 })
export const money = (cents: number) => usd.format(cents / 100)
export const moneyShort = (cents: number) => usdShort.format(cents / 100)

const dateFmt = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
export const date = (iso: string) => dateFmt.format(new Date(iso))
export const label = (s: string) => s[0].toUpperCase() + s.slice(1)
