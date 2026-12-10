import { createRouter, createWebHistory } from 'vue-router'

const Stub = { template: '<main class="stub">OpenLoop</main>' }

// Pages are added to this table by the tasks that build them.
export const router = createRouter({
  history: createWebHistory(),
  routes: [{ path: '/:rest(.*)*', component: Stub }],
})
