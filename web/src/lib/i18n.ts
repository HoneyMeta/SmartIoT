// Texts are written in Chinese in the source; en.json holds the English version. A missing entry shows the Chinese text.
import { ref } from 'vue'

export const lang = ref(localStorage.getItem('lang') || (navigator.language.toLowerCase().startsWith('zh') ? 'zh-CN' : 'en-US'))
let en: Record<string, string> = {}

export async function useLang(l: string) {
  if (l === 'en-US') en = (await import('../en.json')).default
  localStorage.setItem('lang', l)
  document.documentElement.lang = l
  lang.value = l
}

/** The title of a list. English needs the plural there; it is kept under the text with |n. */
export const many = (s: string) => (lang.value === 'en-US' ? en[s + '|n'] || t(s) : s)

/** A name inside an English sentence starts with a small letter, unless it is an abbreviation (IP addresses). */
export const low = (s: string) => (/^[A-Z][a-z]/.test(s) ? s[0].toLowerCase() + s.slice(1) : s)

/** Translates a text; {0}, {1} … are replaced by the arguments. */
export function t(s: string, ...args: unknown[]): string {
  const x = lang.value === 'en-US' ? en[s] || s : s
  return args.length ? x.replace(/\{(\d)\}/g, (_, i) => String(args[+i] ?? '')) : x
}
