import { many } from './lib/i18n'
import { can } from './lib/store'

export interface Item { path: string; title: string; perm?: string }
export interface Group { key: string; title: string; icon: string; items: Item[] }

const read = (e: string) => e + ':read'

/** The whole menu. Titles are source texts and get translated when shown. */
const all: Group[] = [
  { key: 'home', title: '总览', icon: 'Odometer', items: [{ path: '/home', title: '总览' }] },
  { key: 'device', title: '设备', icon: 'Cpu', items: [
    { path: '/devices', title: '设备', perm: read('device') }, { path: '/groups', title: '设备分组', perm: read('device_group') },
    { path: '/events', title: '设备事件', perm: read('device_event') }, { path: '/commands', title: '指令记录', perm: read('command') }] },
  { key: 'product', title: '产品与接入', icon: 'Connection', items: [
    { path: '/products', title: '产品', perm: read('product') }, { path: '/categories', title: '产品分类', perm: read('category') },
    { path: '/channels', title: '接入通道', perm: read('channel') }] },
  { key: 'rule', title: '规则与告警', icon: 'Bell', items: [
    { path: '/alerts', title: '告警记录', perm: read('alert') }, { path: '/alert-rules', title: '告警规则', perm: read('alert_rule') },
    { path: '/scenes', title: '场景联动', perm: read('scene') }, { path: '/scene-logs', title: '场景记录', perm: read('scene_log') }] },
  { key: 'notify', title: '通知', icon: 'Promotion', items: [
    { path: '/notify-channels', title: '通知渠道', perm: read('notify_channel') }, { path: '/notify-templates', title: '通知模板', perm: read('notify_template') },
    { path: '/notify-logs', title: '通知记录', perm: read('notify_log') }] },
  { key: 'sys', title: '系统', icon: 'Setting', items: [
    { path: '/users', title: '用户', perm: read('user') }, { path: '/roles', title: '角色', perm: read('role') }, { path: '/depts', title: '部门', perm: read('dept') },
    { path: '/api-keys', title: '接口密钥', perm: read('api_key') },
    { path: '/dicts', title: '字典', perm: read('dict') }, { path: '/notices', title: '通知公告', perm: read('notice') }, { path: '/files', title: '文件', perm: read('file') },
    { path: '/jobs', title: '定时任务', perm: read('job') }, { path: '/logs', title: '操作日志', perm: read('op_log') }, { path: '/sessions', title: '在线用户', perm: 'session:manage' },
    { path: '/settings', title: '系统设置', perm: 'setting:update' }, { path: '/server', title: '服务器', perm: 'server:read' }] },
]

export function menu(): Group[] {
  return all.map((g) => ({ ...g, title: many(g.title), items: g.items.filter((i) => can(i.perm || '')).map((i) => ({ ...i, title: many(i.title) })) })).filter((g) => g.items.length)
}
