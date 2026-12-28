import { lang, t } from './i18n'

export type Row = Record<string, any>

export class ApiError extends Error {
  status: number
  data?: any
  constructor(status: number, msg: string, data?: any) {
    super(msg)
    this.status = status
    this.data = data
  }
}

/** The platform the pages talk to. */
export const origin = () => location.origin

let token = localStorage.getItem('token') || ''
export const getToken = () => token
export function setToken(s: string) {
  token = s
  if (s) localStorage.setItem('token', s)
  else localStorage.removeItem('token')
}

export const hooks = { expired: () => {} }

export function headers(): Record<string, string> {
  const h: Record<string, string> = { 'X-Lang': lang.value }
  if (token) h.Authorization = 'Bearer ' + token
  return h
}

async function fail(r: Response): Promise<never> {
  let msg = '', data: any
  try {
    const j = await r.json()
    msg = j.error
    data = j.data
  } catch { /* not JSON: a proxy or a crashed server answered */ }
  if (r.status === 401 && token) hooks.expired()
  throw new ApiError(r.status, msg || t('服务器没有正常回应（{0}）', r.status), data)
}

export async function send(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
  const h = headers()
  let b: BodyInit | undefined
  if (body instanceof FormData) b = body
  else if (body !== undefined) {
    h['Content-Type'] = 'application/json'
    b = JSON.stringify(body)
  }
  let r: Response
  try {
    r = await fetch('/api' + path, { method, headers: h, body: b, signal })
  } catch (e) {
    if ((e as Error).name === 'AbortError') throw e
    throw new ApiError(0, t('连不上服务器，请检查网络'))
  }
  if (!r.ok) await fail(r)
  return r
}

/** Builds a query string and leaves out empty values. */
export function qs(q?: Row): string {
  if (!q) return ''
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(q)) if (v !== undefined && v !== null && v !== '') p.set(k, String(v))
  const s = p.toString()
  return s ? '?' + s : ''
}

const json = async (r: Promise<Response>) => (await r).json()
export const get = <T = any>(path: string, q?: Row, signal?: AbortSignal): Promise<T> => json(send('GET', path + qs(q), undefined, signal))
export const post = <T = any>(path: string, body: unknown = {}, signal?: AbortSignal): Promise<T> => json(send('POST', path, body, signal))
export const put = <T = any>(path: string, body: unknown = {}): Promise<T> => json(send('PUT', path, body))
export const del = <T = any>(path: string): Promise<T> => json(send('DELETE', path))

export interface Uploaded { id: number; name: string; size: number; sha256: string; url: string }

export function upload(file: File, pub = false, progress?: (pct: number) => void): Promise<Uploaded> {
  return new Promise((ok, no) => {
    const x = new XMLHttpRequest()
    x.open('POST', '/api/files' + (pub ? '?public=true' : ''))
    for (const [k, v] of Object.entries(headers())) x.setRequestHeader(k, v)
    x.upload.onprogress = (e) => e.lengthComputable && progress?.(Math.round((e.loaded * 100) / e.total))
    x.onerror = () => no(new ApiError(0, t('上传中断了，请重试')))
    x.onload = () => {
      let j: any = {}
      try { j = JSON.parse(x.responseText) } catch { /* handled below */ }
      if (x.status === 200) ok(j)
      else no(new ApiError(x.status, j.error || t('上传失败（{0}）', x.status), j.data))
    }
    const f = new FormData()
    f.append('file', file)
    x.send(f)
  })
}

export function saveBlob(b: Blob, name: string) {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(b)
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 60000)
}

/** Downloads a file from an address that needs the session. */
export async function download(path: string, q?: Row, name = '') {
  const r = await send('GET', path + qs(q))
  const d = r.headers.get('Content-Disposition') || ''
  const m = /filename\*=UTF-8''([^;]+)/.exec(d) || /filename="?([^";]+)/.exec(d)
  saveBlob(await r.blob(), name || (m ? decodeURIComponent(m[1]) : 'download'))
}

/** Fetches an image that needs the session and returns an object URL. */
export async function blobURL(path: string, q?: Row): Promise<string> {
  return URL.createObjectURL(await (await send('GET', path + qs(q))).blob())
}

/** Posts and reads the answer as server-sent events. */
export async function stream(path: string, body: unknown, on: (event: string, data: any) => void, signal?: AbortSignal) {
  const r = await send('POST', path, body, signal)
  const rd = r.body!.pipeThrough(new TextDecoderStream()).getReader()
  let buf = ''
  for (;;) {
    const { done, value } = await rd.read()
    if (done) break
    buf += value
    for (let i = buf.indexOf('\n\n'); i >= 0; i = buf.indexOf('\n\n')) {
      const part = buf.slice(0, i)
      buf = buf.slice(i + 2)
      let ev = 'message', data = ''
      for (const l of part.split('\n')) {
        if (l.startsWith('event:')) ev = l.slice(6).trim()
        else if (l.startsWith('data:')) data += l.slice(5).trim()
      }
      if (data) on(ev, JSON.parse(data))
    }
  }
}
