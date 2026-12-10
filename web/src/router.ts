import { createRouter, createWebHistory } from 'vue-router'

const Stub = { template: '<main class="stub">OpenLoop</main>' }

// Pages are added to this table by the tasks that build them.
export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/p/:name', redirect: (to) => `/p/${to.params.name}/overview` },
    { path: '/p/:name/overview', component: () => import('./pages/Overview.vue') },
    { path: '/p/:name/proof', component: () => import('./pages/Proof.vue') },
    { path: '/p/:name/logs', component: () => import('./pages/Logs.vue') },
    { path: '/:rest(.*)*', component: Stub },
  ],
})
