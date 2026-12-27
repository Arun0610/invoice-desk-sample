import { watch } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import { can, loadMe, me } from './api'
import InvoicesView from './views/InvoicesView.vue'
import LoginView from './views/LoginView.vue'
import PeopleView from './views/PeopleView.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', component: LoginView },
    { path: '/', component: InvoicesView },
    { path: '/people', component: PeopleView },
    { path: '/:rest(.*)*', redirect: '/' },
  ],
})

router.beforeEach(async (to) => {
  if (me.value === undefined) await loadMe().catch(() => { me.value = null })
  if (!me.value) return to.path === '/login' ? true : { path: '/login', query: to.path === '/' && !to.fullPath.includes('?') ? {} : { next: to.fullPath } }
  if (to.path === '/login' || (to.path === '/people' && !can('admin'))) return '/'
})

// A session that ends while someone is working sends them to sign in again.
watch(me, (now, before) => {
  const at = router.currentRoute.value
  if (now === null && before && at.path !== '/login') router.push({ path: '/login', query: { next: at.fullPath } })
})
