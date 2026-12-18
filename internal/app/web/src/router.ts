import { createRouter, createWebHistory } from 'vue-router'

const NotFound = { template: '<main class="stub"><p>Not found. <a href="/projects">Projects</a></p></main>' }

export const router = createRouter({
  history: createWebHistory(),
  scrollBehavior: (to) => (to.hash && to.hash !== '#new' ? { el: to.hash, behavior: 'smooth' } : { top: 0 }),
  routes: [
    { path: '/', redirect: '/projects' },
    { path: '/operator', component: () => import('./pages/Operator.vue') },
    { path: '/agent', redirect: '/operator' },
    { path: '/projects/new', component: () => import('./pages/CreateProject.vue') },
    { path: '/ideas', component: () => import('./pages/Ideas.vue') },
    { path: '/projects', component: () => import('./pages/Projects.vue') },
    { path: '/p/:name', redirect: (to) => `/p/${to.params.name}/overview` },
    { path: '/p/:name/overview', component: () => import('./pages/Overview.vue') },
    { path: '/p/:name/proof', component: () => import('./pages/Proof.vue') },
    { path: '/p/:name/logs', component: () => import('./pages/Logs.vue') },
    { path: '/p/:name/plan', component: () => import('./pages/Plan.vue') },
    { path: '/p/:name/operator/legacy', component: () => import('./pages/LegacyOperator.vue') },
    { path: '/p/:name/operator', component: () => import('./pages/Operator.vue') },
    { path: '/p/:name/files', component: () => import('./pages/Files.vue') },
    { path: '/p/:name/wiki', component: () => import('./pages/Files.vue') }, // the same viewer, wiki articles only
    { path: '/p/:name/settings', component: () => import('./pages/Settings.vue') },
    { path: '/:rest(.*)*', component: NotFound },
  ],
})
