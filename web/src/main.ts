import '@fontsource/barlow/400.css'
import '@fontsource/barlow/500.css'
import '@fontsource/barlow/600.css'
import '@fontsource/barlow-semi-condensed/500.css'
import '@fontsource/barlow-semi-condensed/600.css'
import ElementPlus from 'element-plus'
import 'element-plus/dist/index.css'
import 'element-plus/theme-chalk/dark/css-vars.css'
import { createApp } from 'vue'
import App from './App.vue'
import { hooks } from './lib/api'
import { lang, t, useLang } from './lib/i18n'
import { hangUp } from './lib/live'
import { forget, loadPublic, S } from './lib/store'
import { show } from './lib/ui'
import router from './router'
import './theme.css'

hooks.expired = () => {
  forget()
  hangUp()
  const r = router.currentRoute.value
  if (r.path !== '/login') void router.replace({ path: '/login', query: { to: r.fullPath } })
}

async function start() {
  await useLang(lang.value)
  await loadPublic().catch(() => {})
  S.bare = /[?&]bare=1/.test(location.hash)
  const app = createApp(App)
  app.config.globalProperties.$t = t
  app.config.errorHandler = (e) => show(e)
  window.addEventListener('unhandledrejection', (e) => {
    e.preventDefault()
    show(e.reason)
  })
  app.use(ElementPlus).use(router).mount('#app')
}
void start()
