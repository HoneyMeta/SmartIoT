import { ElMessage, ElMessageBox } from 'element-plus'
import { ref } from 'vue'
import { ApiError } from './api'
import { t } from './i18n'

export const ok = (s?: string) => ElMessage.success({ message: s || t('已保存'), duration: 1800 })
export const bad = (s: string) => ElMessage.error({ message: s, duration: 4500, showClose: true, grouping: true })

/** Shows an error the way the user can understand it. Aborted requests stay silent. */
export function show(e: unknown) {
  if (e === 'cancel' || e === 'close' || (e as Error)?.name === 'AbortError') return
  if (e instanceof ApiError) {
    if (e.status !== 401) bad(e.message)
    return
  }
  console.error(e)
  bad((e as Error)?.message || String(e))
}

/** Asks before something that cannot be undone. Resolves to false when the user says no. */
export async function sure(text: string, yes = t('确定'), danger = true): Promise<boolean> {
  try {
    await ElMessageBox.confirm(text, { confirmButtonText: yes, cancelButtonText: t('取消'), type: danger ? 'warning' : undefined,
      confirmButtonClass: danger ? 'el-button--danger' : '', autofocus: false })
    return true
  } catch {
    return false
  }
}

export async function ask(text: string, value = '', o: { multi?: boolean; required?: boolean; type?: string } = {}): Promise<string | null> {
  try {
    const r = await ElMessageBox.prompt(text, { inputValue: value, confirmButtonText: t('确定'), cancelButtonText: t('取消'), inputType: o.multi ? 'textarea' : o.type || 'text',
      inputValidator: (v: string) => !o.required || !!v?.trim() || t('请填写') })
    return (r as any).value ?? ''
  } catch {
    return null
  }
}

/** Wraps an action so that its button can show that it is busy: const [save, busy] = action(async () => …) */
export function action<A extends any[]>(f: (...a: A) => Promise<unknown>) {
  const busy = ref(false)
  const run = async (...a: A) => {
    if (busy.value) return
    busy.value = true
    try {
      await f(...a)
    } catch (e) {
      show(e)
    } finally {
      busy.value = false
    }
  }
  return [run, busy] as const
}

export async function copy(s: string) {
  try {
    await navigator.clipboard.writeText(s)
  } catch { // the clipboard API needs https
    const a = document.createElement('textarea')
    a.value = s
    a.style.cssText = 'position:fixed;opacity:0'
    document.body.append(a)
    a.select()
    document.execCommand('copy')
    a.remove()
  }
  ok(t('已复制'))
}
