<script setup lang="ts">
// Uploads one file or several pictures. The model is a URL (image, file) or a list of URLs (images).
import { Delete, Document, Plus } from '@element-plus/icons-vue'
import { ref } from 'vue'
import { upload, type Uploaded } from '../lib/api'
import { size as fmtSize } from '../lib/fmt'
import { t } from '../lib/i18n'
import { bad, show } from '../lib/ui'

const p = defineProps<{ kind: 'image' | 'images' | 'file'; accept?: string; pub?: boolean; disabled?: boolean }>()
const model = defineModel<any>()
const emit = defineEmits<{ done: [f: Uploaded] }>()
const input = ref<HTMLInputElement>(), pct = ref(-1), last = ref<Uploaded>()

async function pick(e: Event) {
  const el = e.target as HTMLInputElement, l = [...(el.files || [])]
  el.value = ''
  for (const f of l) {
    if (p.kind !== 'file' && !f.type.startsWith('image/')) return bad(t('请选择图片'))
    pct.value = 0
    try {
      const r = await upload(f, p.pub, (x) => (pct.value = x))
      last.value = r
      model.value = p.kind === 'images' ? [...(model.value || []), r.url] : r.url
      emit('done', r)
    } catch (x) {
      show(x)
    } finally {
      pct.value = -1
    }
  }
}
const list = () => (p.kind === 'images' ? model.value || [] : model.value ? [model.value] : []) as string[]
const drop = (i: number) => (model.value = p.kind === 'images' ? list().filter((_, x) => x !== i) : '')
const name = () => last.value?.name || decodeURIComponent(String(model.value || '').split('/').pop() || '')
</script>

<template>
  <div class="up">
    <input ref="input" type="file" hidden :accept="accept || (kind === 'file' ? undefined : 'image/*')" :multiple="kind === 'images'" @change="pick" />
    <template v-if="kind === 'file'">
      <el-button :icon="Plus" :loading="pct >= 0" :disabled="disabled" @click="input!.click()">{{ pct >= 0 ? pct + '%' : model ? $t('换一个文件') : $t('选择文件') }}</el-button>
      <span v-if="model" class="row small"><el-icon><Document /></el-icon><span class="cut">{{ name() }}</span><span v-if="last" class="dim">{{ fmtSize(last.size) }}</span></span>
    </template>
    <template v-else>
      <div v-for="(u, i) in list()" :key="u" class="pic">
        <el-image :src="u" fit="cover" :preview-src-list="list()" :initial-index="i" preview-teleported /><button v-if="!disabled" type="button" :title="$t('删除')" @click="drop(i)"><el-icon><Delete /></el-icon></button>
      </div>
      <button v-if="!disabled && (kind === 'images' || !model)" type="button" class="pic add" @click="input!.click()"><span v-if="pct >= 0">{{ pct }}%</span><el-icon v-else :size="20"><Plus /></el-icon></button>
    </template>
  </div>
</template>

<style scoped>
.up { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
.pic { position: relative; width: 78px; height: 78px; border-radius: 8px; border: 1px solid var(--line); overflow: hidden; }
.pic .el-image { width: 100%; height: 100%; }
.pic > button { position: absolute; right: 3px; top: 3px; display: grid; place-items: center; width: 22px; height: 22px; border: 0; border-radius: 5px; background: rgb(0 0 0 / 55%); color: #fff; cursor: pointer; opacity: 0; }
.pic:hover > button, .pic > button:focus-visible { opacity: 1; }
.add { display: grid; place-items: center; border-style: dashed; background: var(--panel-2); color: var(--dim); cursor: pointer; }
.add:hover { border-color: var(--el-color-primary); color: var(--el-color-primary); }
</style>
