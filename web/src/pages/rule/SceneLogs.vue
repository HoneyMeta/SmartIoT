<script setup lang="ts">
import { ref } from 'vue'
import EntityPage from '../../comp/EntityPage.vue'
import Steps from '../../comp/Steps.vue'
import Tone from '../../comp/Tone.vue'
import { get, type Row } from '../../lib/api'
import { time } from '../../lib/fmt'
import { action } from '../../lib/ui'

const cur = ref<Row>()
const [open] = action(async (r: Row) => (cur.value = (await get('/e/scene_log/' + r.id)).row))
</script>

<template>
  <EntityPage entity="scene_log" sort="-id" :cols="['createdAt', 'sceneId', 'deviceId', 'reason', 'ok']" @open="open"><template #c-ok="{ row }"><Tone :v="row.ok ? 'ok' : 'failed'" :text="row.ok ? $t('成功') : $t('失败')" /></template><template #actions="{ row }"><button class="link" @click="open(row)">{{ $t('过程') }}</button></template></EntityPage>
  <el-drawer :model-value="!!cur" :title="$t('执行过程')" size="min(460px, 100vw)" @update:model-value="cur = undefined"><template v-if="cur"><p class="dim" style="margin-bottom: 16px">{{ time(cur.createdAt) }}　{{ cur.reason }}</p><Steps :steps="cur.steps || []" /></template></el-drawer>
</template>
