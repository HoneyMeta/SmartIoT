<script setup lang="ts">
import { ArrowDown, Bell, Expand, Fold, Menu as MenuIcon, Message, Moon, Search, Sunny } from '@element-plus/icons-vue'
import * as icons from '@element-plus/icons-vue'
import { ElNotification } from 'element-plus'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, put, type Row } from '../lib/api'
import { ago } from '../lib/fmt'
import { lang, many, useLang } from '../lib/i18n'
import { hangUp, live } from '../lib/live'
import { can, forget, loadMeta, S, setDark } from '../lib/store'
import { menu } from '../nav'
import Logo from './Logo.vue'
import Palette from './Palette.vue'

const route = useRoute(), router = useRouter()
const groups = computed(menu)
const icon = (n: string) => (icons as any)[n]
const narrow = ref(matchMedia('(max-width: 900px)').matches)
matchMedia('(max-width: 900px)').addEventListener('change', (e) => (narrow.value = e.matches))
const drawer = ref(false)
watch(() => route.path, () => (drawer.value = false))

function toggle() {
  if (narrow.value) drawer.value = !drawer.value
  else {
    S.slim = !S.slim
    localStorage.setItem('slim', S.slim ? '1' : '0')
  }
}

// A detail page keeps its list marked in the menu.
const parents: Record<string, string> = { '/device': '/devices', '/product': '/products', '/scene': '/scenes' }
const active = computed(() => {
  const first = '/' + route.path.split('/')[1]
  return parents[first] || first
})
const group = computed(() => groups.value.find((g) => g.items.some((i) => i.path === active.value)))
const up = computed(() => (route.path !== active.value ? group.value?.items.find((i) => i.path === active.value) : undefined))
const title = computed(() => (S.title || many((route.meta.title as string) || '')))
watch(() => route.path, () => (S.title = ''), { immediate: true })

const palette = ref(false)
const onKey = (e: KeyboardEvent) => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    palette.value = true
  }
}
onMounted(() => window.addEventListener('keydown', onKey))

const msgs = ref<Row[]>([])
async function messages() {
  const r = await get('/messages', { size: 8 })
  msgs.value = r.rows
  S.unread = r.unread
}
if (S.me!.userId) {
  void messages()
  live({
    kinds: ['user.' + S.me!.userId],
    on: (m) => {
      if (!m.kind.startsWith('user.')) return
      void messages()
      ElNotification({ title: m.data.title, message: m.data.content, position: 'bottom-left', duration: 6000, onClick: () => m.data.link && go(m.data.link) })
    },
    back: messages,
  })
}
function go(link: string) {
  if (/^https?:/.test(link)) window.open(link, '_blank', 'noopener')
  else void router.push(link)
}
async function read(m: Row) {
  if (!m.readAt) {
    await post('/messages/read', { ids: [m.id] })
    void messages()
  }
  if (m.link) go(m.link)
}
async function readAll() {
  await post('/messages/read', {})
  await messages()
}

async function language() {
  const l = lang.value === 'zh-CN' ? 'en-US' : 'zh-CN'
  await useLang(l)
  await loadMeta()
  if (S.me!.userId) {
    S.me!.lang = l
    await put('/me', { lang: l })
  }
}
async function logout() {
  await post('/logout').catch(() => {})
  hangUp()
  forget()
  void router.replace('/login')
}
</script>

<template>
  <div class="shell" :class="{ slim: S.slim && !narrow, narrow: narrow || S.bare }">
    <div v-if="narrow && drawer" class="veil" @click="drawer = false" />
    <aside v-if="!S.bare" :class="{ out: narrow && !drawer }">
      <router-link to="/home" class="brand">
        <Logo :src="S.me?.logo" :size="30" />
        <span class="cut">{{ S.me?.title }}</span>
      </router-link>
      <el-scrollbar class="grow">
        <el-menu router :default-active="active" :collapse="S.slim && !narrow" :collapse-transition="false" unique-opened>
          <template v-for="g in groups" :key="g.key">
            <el-menu-item v-if="g.items.length === 1 && g.key === 'home'" :index="g.items[0].path">
              <el-icon><component :is="icon(g.icon)" /></el-icon><template #title>{{ g.title }}</template>
            </el-menu-item>
            <el-sub-menu v-else :index="g.key" popper-class="ink-pop">
              <template #title><el-icon><component :is="icon(g.icon)" /></el-icon><span>{{ g.title }}</span></template>
              <el-menu-item v-for="i in g.items" :key="i.path" :index="i.path">{{ i.title }}</el-menu-item>
            </el-sub-menu>
          </template>
        </el-menu>
      </el-scrollbar>
    </aside>
    <div class="main">
      <header v-if="!S.bare">
        <button class="ic" :title="$t('收起或展开菜单')" @click="toggle"><el-icon :size="18"><MenuIcon v-if="narrow" /><Expand v-else-if="S.slim" /><Fold v-else /></el-icon></button>
        <div class="crumb cut">
          <span v-if="group && group.key !== 'home'" class="dim lead">{{ group.title }}<i>/</i></span>
          <template v-if="up"><router-link :to="up.path">{{ up.title }}</router-link><i>/</i></template>
          <b>{{ title }}</b>
        </div>
        <span class="grow" />
        <button class="find" @click="palette = true"><el-icon><Search /></el-icon><span>{{ $t('搜页面、设备') }}</span><kbd>Ctrl K</kbd></button>
        <button v-if="can('alert:read')" class="ic" :title="$t('告警记录')" @click="router.push('/alerts')"><el-icon :size="18"><Bell /></el-icon></button>
        <el-popover v-if="S.me?.userId" placement="bottom-end" :width="340" trigger="click" :show-arrow="false">
          <template #reference>
            <button class="ic" :title="$t('消息')"><el-badge :value="S.unread" :max="99" :hidden="!S.unread"><el-icon :size="18"><Message /></el-icon></el-badge></button>
          </template>
          <div class="head" style="margin-bottom: 4px"><h3 class="grow">{{ $t('消息') }}</h3><button v-if="S.unread" class="link small" @click="readAll">{{ $t('全部已读') }}</button></div>
          <div v-if="!msgs.length" class="empty small">{{ $t('没有消息') }}</div>
          <button v-for="m in msgs" :key="m.id" class="msg" :class="{ old: m.readAt }" @click="read(m)">
            <span class="cut">{{ m.title }}</span><small>{{ ago(m.createdAt) }}</small><p class="cut">{{ m.content }}</p>
          </button>
          <router-link to="/messages" class="small">{{ $t('查看全部') }}</router-link>
        </el-popover>
        <button class="ic" :title="S.dark ? $t('浅色') : $t('深色')" @click="setDark(!S.dark)"><el-icon :size="18"><Sunny v-if="S.dark" /><Moon v-else /></el-icon></button>
        <button class="ic lang" title="中文 / English" @click="language">{{ lang === 'zh-CN' ? 'EN' : '中' }}</button>
        <el-dropdown trigger="click">
          <button class="who">
            <el-avatar :size="26" :src="S.me?.avatar">{{ (S.me?.name || '?').slice(0, 1) }}</el-avatar><span class="cut">{{ S.me?.name }}</span><el-icon><ArrowDown /></el-icon>
          </button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item v-if="S.me?.userId" @click="router.push('/me')">{{ $t('个人中心') }}</el-dropdown-item>
              <el-dropdown-item divided @click="logout">{{ $t('退出登录') }}</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </header>
      <main><router-view v-slot="{ Component }"><component :is="Component" :key="route.path" /></router-view></main>
    </div>
    <Palette v-model="palette" />
  </div>
</template>

<style scoped>
.shell { display: flex; height: 100%; }
aside { width: 208px; flex: none; display: flex; flex-direction: column; background: var(--ink); color: var(--ink-text); z-index: 30; transition: transform .18s; }
.slim aside { width: 60px; }
.narrow aside { position: fixed; inset: 0 auto 0 0; }
.narrow aside.out { transform: translateX(-100%); }
.veil { position: fixed; inset: 0; background: rgb(0 0 0 / 45%); z-index: 29; }
.brand { display: flex; align-items: center; gap: 10px; height: 56px; padding: 0 15px; color: #fff; font-weight: 600; font-size: 15.5px; letter-spacing: .02em; }
.brand:hover { text-decoration: none; }
.slim .brand span { display: none; }
.main { flex: 1; min-width: 0; display: flex; flex-direction: column; }
header { height: 56px; flex: none; display: flex; align-items: center; gap: 4px; padding: 0 16px 0 10px; background: var(--panel); border-bottom: 1px solid var(--line); }
main { flex: 1; overflow: auto; }
.crumb { padding-left: 6px; }
.crumb i { margin: 0 8px; color: var(--faint); font-style: normal; }
.crumb b { font-size: 16px; font-weight: 600; }
.ic { display: grid; place-items: center; width: 34px; height: 34px; border: 0; border-radius: 6px; background: none; color: var(--dim); cursor: pointer; }
.ic:hover, .who:hover { background: var(--panel-2); color: var(--text); }
.lang { font-weight: 600; font-size: 13px; }
.find { display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 8px 0 10px; margin-right: 6px; border: 1px solid var(--line); border-radius: 6px; background: var(--panel-2); color: var(--faint);
  font: inherit; font-size: 13px; cursor: pointer; }
.find:hover { border-color: var(--faint); }
kbd { font: 500 11px var(--mono); border: 1px solid var(--line); border-radius: 4px; padding: 0 5px; background: var(--panel); }
.who { display: flex; align-items: center; gap: 8px; height: 36px; max-width: 190px; padding: 0 8px; border: 0; border-radius: 6px; background: none; color: var(--text); font: inherit; cursor: pointer; }
.msg { display: grid; grid-template-columns: 1fr auto; gap: 0 10px; width: 100%; padding: 8px 6px; border: 0; border-bottom: 1px solid var(--line); background: none; color: var(--text); font: inherit; text-align: left; cursor: pointer; }
.msg:hover { background: var(--panel-2); }
.msg p { grid-column: 1 / -1; color: var(--dim); font-size: 12.5px; }
.msg small { color: var(--faint); }
.msg.old > span { color: var(--dim); }
.msg:not(.old) > span::before { content: ''; display: inline-block; width: 7px; height: 7px; margin-right: 7px; border-radius: 50%; background: var(--honey); vertical-align: 1px; }
@media (max-width: 720px) { .find span, .find kbd, .who span, .lead { display: none; } }

.el-menu { --el-menu-bg-color: transparent; --el-menu-text-color: var(--ink-text); --el-menu-active-color: #fff; --el-menu-hover-text-color: #fff; --el-menu-hover-bg-color: var(--ink-2);
  --el-menu-item-height: 42px; --el-menu-sub-item-height: 36px; --el-menu-item-font-size: 14px; border: 0; padding-bottom: 20px; }
.el-menu--collapse { width: 60px; }
.el-menu :deep(.el-menu-item), .el-menu :deep(.el-sub-menu__title) { margin: 1px 8px; border-radius: 6px; padding-left: 12px !important; height: var(--el-menu-item-height); }
.el-menu :deep(.el-sub-menu .el-menu-item) { padding-left: 42px !important; min-width: 0; height: 36px; line-height: 36px; font-size: 13.5px; }
.el-menu :deep(.el-menu-item.is-active) { background: var(--ink-2); font-weight: 600; box-shadow: inset 3px 0 var(--honey); }
.el-menu :deep(.el-sub-menu.is-active > .el-sub-menu__title) { color: #fff; }
.el-menu :deep(.el-sub-menu.is-active > .el-sub-menu__title .el-icon:first-child) { color: var(--honey); }
</style>

<style>
.ink-pop.el-popper { border: 0; }
.ink-pop .el-menu { --el-menu-bg-color: var(--ink); --el-menu-text-color: #c8d5db; --el-menu-hover-bg-color: var(--ink-2); --el-menu-active-color: var(--honey); --el-menu-hover-text-color: #fff; min-width: 150px; border-radius: 8px; }
</style>
