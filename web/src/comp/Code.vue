<script setup lang="ts">
// Text editor for scripts and JSON. The model is text, or a value when json is set.
import { javascript } from '@codemirror/lang-javascript'
import { json as jsonLang } from '@codemirror/lang-json'
import { Compartment, EditorState } from '@codemirror/state'
import { oneDark } from '@codemirror/theme-one-dark'
import { EditorView, placeholder } from '@codemirror/view'
import { basicSetup } from 'codemirror'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { S } from '../lib/store'

const p = withDefaults(defineProps<{ lang?: 'js' | 'json' | 'text'; json?: boolean; height?: string; readonly?: boolean; hint?: string }>(), { lang: 'js', height: '260px' })
const model = defineModel<any>()
const el = ref<HTMLElement>(), wrong = ref('')
const theme = new Compartment()
let view: EditorView | undefined, mine = false

const text = (v: any) => (p.json ? (v === undefined || v === null || v === '' ? '' : JSON.stringify(v, null, 2)) : v || '')
onMounted(() => {
  view = new EditorView({
    parent: el.value!,
    state: EditorState.create({
      doc: text(model.value),
      extensions: [
        basicSetup, p.json || p.lang === 'json' ? jsonLang() : p.lang === 'js' ? javascript() : [], theme.of(S.dark ? oneDark : []), EditorView.lineWrapping,
        EditorState.readOnly.of(!!p.readonly), p.hint ? placeholder(p.hint) : [],
        EditorView.updateListener.of((u) => {
          if (!u.docChanged || mine) return
          const s = u.state.doc.toString()
          if (!p.json) {
            model.value = s
            return
          }
          try {
            model.value = s.trim() ? JSON.parse(s) : null
            wrong.value = ''
          } catch (e) {
            wrong.value = (e as Error).message
          }
        }),
      ],
    }),
  })
})
watch(model, (v) => {
  if (!view) return
  const now = view.state.doc.toString()
  if (p.json) {
    try {
      if (JSON.stringify(now.trim() ? JSON.parse(now) : null) === JSON.stringify(v ?? null)) return
    } catch { return }
  }
  const s = text(v)
  if (s === now) return
  mine = true
  view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: s } })
  mine = false
})
watch(() => S.dark, (d) => view?.dispatch({ effects: theme.reconfigure(d ? oneDark : []) }))
onBeforeUnmount(() => view?.destroy())
defineExpose({ insert(s: string) {
  if (!view) return
  view.dispatch(view.state.replaceSelection(s))
  view.focus()
} })
</script>

<template>
  <div class="code" :class="{ wrong }" :style="{ height }"><div ref="el" /></div>
  <div v-if="wrong" class="err">{{ $t('格式不对') }}：{{ wrong }}</div>
</template>

<style scoped>
.code { width: 100%; border: 1px solid var(--el-border-color); border-radius: 6px; overflow: hidden; line-height: 1.5; background: var(--panel); }
.code > div, .code :deep(.cm-editor) { height: 100%; }
.code :deep(.cm-scroller) { font-family: var(--mono); font-size: 12.5px; }
.code :deep(.cm-focused) { outline: none; }
.code:focus-within { border-color: var(--el-color-primary); }
.code :deep(.cm-gutters) { background: var(--panel-2); border-color: var(--line); color: var(--faint); }
.code.wrong { border-color: var(--bad); }
.err { color: var(--bad); font-size: 12.5px; }
</style>
