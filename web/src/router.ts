import { createRouter, createWebHashHistory, type RouteRecordRaw } from 'vue-router'
import { getToken } from './lib/api'
import { many, t } from './lib/i18n'
import { can, loadMe, S } from './lib/store'
import { bad, show } from './lib/ui'

type Load = () => Promise<any>
const p = (path: string, title: string, perm: string, component: Load, extra: object = {}): RouteRecordRaw => ({ path, component, meta: { title, perm }, ...extra })
const table = () => import('./pages/Tables.vue')
/** Pages that are a plain table: the entity and its options are in pages/Tables.vue. */
const e = (path: string, entity: string, title: string) => p(path, title, entity + ':read', table, { props: { entity } })

const pages: RouteRecordRaw[] = [
  p('/home', '总览', '', () => import('./pages/Home.vue')),
  p('/devices', '设备', 'device:read', () => import('./pages/device/Devices.vue')),
  p('/device/:id', '设备详情', '', () => import('./pages/device/Device.vue'), { props: true }),
  e('/groups', 'device_group', '设备分组'), e('/events', 'device_event', '设备事件'), e('/commands', 'command', '指令记录'),
  p('/products', '产品', 'product:read', () => import('./pages/product/Products.vue')),
  p('/product/:id', '产品详情', 'product:read', () => import('./pages/product/Product.vue'), { props: true }),
  e('/categories', 'category', '产品分类'),
  p('/channels', '接入通道', 'channel:read', () => import('./pages/product/Channels.vue')),
  p('/alerts', '告警记录', 'alert:read', () => import('./pages/rule/Alerts.vue')),
  p('/alert-rules', '告警规则', 'alert_rule:read', () => import('./pages/rule/AlertRules.vue')),
  p('/scenes', '场景联动', 'scene:read', () => import('./pages/rule/Scenes.vue')),
  p('/scene/:id', '场景编辑', 'scene:read', () => import('./pages/rule/Scene.vue'), { props: true }),
  p('/scene-logs', '场景记录', 'scene_log:read', () => import('./pages/rule/SceneLogs.vue')),
  p('/notify-channels', '通知渠道', 'notify_channel:read', () => import('./pages/notify/Channels.vue')),
  p('/notify-templates', '通知模板', 'notify_template:read', () => import('./pages/notify/Templates.vue')),
  e('/notify-logs', 'notify_log', '通知记录'),
  p('/users', '用户', 'user:read', () => import('./pages/sys/Users.vue')),
  e('/roles', 'role', '角色'), e('/depts', 'dept', '部门'),
  p('/api-keys', '接口密钥', 'api_key:read', () => import('./pages/sys/ApiKeys.vue')),
  e('/dicts', 'dict', '字典'), e('/notices', 'notice', '通知公告'), e('/files', 'file', '文件'),
  p('/jobs', '定时任务', 'job:read', () => import('./pages/sys/Jobs.vue')),
  e('/logs', 'op_log', '操作日志'),
  p('/sessions', '在线用户', 'session:manage', () => import('./pages/sys/Sessions.vue')),
  p('/settings', '系统设置', 'setting:update', () => import('./pages/sys/Settings.vue')),
  p('/server', '服务器', 'server:read', () => import('./pages/sys/Server.vue')),
  p('/me', '个人中心', '', () => import('./pages/sys/Me.vue')),
  p('/messages', '消息', '', () => import('./pages/sys/Messages.vue')),
]

const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/login', component: () => import('./pages/Login.vue'), meta: { open: true } },
    { path: '/', component: () => import('./layout/Shell.vue'), redirect: '/home', children: pages },
    { path: '/:rest(.*)*', redirect: '/home' },
  ],
})

router.beforeEach(async (to) => {
  if (to.meta.open) return true
  const login = { path: '/login', query: { to: to.fullPath } }
  if (!getToken()) return login
  if (!S.me) {
    try {
      await loadMe()
    } catch (e) {
      if (getToken()) show(e)
      return login
    }
  }
  if (!can((to.meta.perm as string) || '')) {
    bad(t('没有权限打开这个页面'))
    return to.path === '/home' ? false : '/home'
  }
  return true
})
router.afterEach((to) => {
  if (S.me && to.meta.title) document.title = many(to.meta.title as string) + ' - ' + (S.me.title || S.pub.title)
})
// After an update of the server the old page files are gone; loading the page again fetches the new ones.
router.onError((e, to) => {
  if (/dynamically imported module|Importing a module script failed/.test(String(e)) && sessionStorage.getItem('again') !== to.fullPath) {
    sessionStorage.setItem('again', to.fullPath)
    location.hash = '#' + to.fullPath
    location.reload()
  } else show(e)
})

export default router
