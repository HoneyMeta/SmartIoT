<script setup lang="ts">
import { reactive, ref } from 'vue'
import EntityPage from '../../comp/EntityPage.vue'
import Perms from '../../comp/Perms.vue'
import { post } from '../../lib/api'
import { ago } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { can, S } from '../../lib/store'
import { action, bad, copy } from '../../lib/ui'

const page = ref<InstanceType<typeof EntityPage>>()
const f = reactive({ show: false, name: '', perms: [] as string[], ips: '', rate: 0, expireAt: null as any }), made = reactive({ show: false, appId: '', secret: '' })
const open = () => Object.assign(f, { show: true, name: '', perms: ['device:read'], ips: '', rate: 600, expireAt: null })
const [save, busy] = action(async () => {
  if (!f.name.trim()) return bad(t('请填写名称'))
  const { show: _, ...b } = f
  Object.assign(made, await post('/apikeys', b), { show: true })
  f.show = false
  await page.value!.reload()
})
const base = () => S.me?.baseUrl || location.origin
const curl = () => `curl "${base()}/api/e/device?size=10" -H "X-App-Id: ${made.appId}" -H "X-App-Secret: ${made.secret}"`
</script>

<template>
  <EntityPage ref="page" entity="api_key" no-add :form-width="720">
    <template #before><p class="lead">{{ $t('给别的系统调用接口用。每把密钥只给需要的权限，不用时停掉。') }}</p></template>
    <template #tools><el-button v-if="can('api_key:create')" type="primary" @click="open">{{ $t('新建密钥') }}</el-button></template>
    <template #c-appId="{ row }"><button class="link mono" @click="copy(row.appId)">{{ row.appId }}</button></template><template #c-lastUsed="{ row }">{{ ago(row.lastUsed) || $t('没用过') }}</template><template #c-expireAt="{ row }">{{ row.expireAt ? ago(row.expireAt) : $t('长期') }}</template>
  </EntityPage>
  <el-drawer v-model="f.show" :title="$t('新建密钥')" size="min(720px, 100vw)"><el-form label-position="top" class="grid"><el-form-item :label="$t('名称')" required class="wide"><el-input v-model="f.name" :placeholder="$t('例如 ERP 系统')" /></el-form-item><el-form-item :label="$t('每分钟调用上限')"><el-input-number v-model="f.rate" :min="0" controls-position="right" /><div class="hint">{{ $t('0 表示不限') }}</div></el-form-item><el-form-item :label="$t('到期时间')"><el-date-picker v-model="f.expireAt" type="date" :placeholder="$t('长期有效')" /></el-form-item>
      <el-form-item :label="$t('来源地址白名单')" class="wide"><el-input v-model="f.ips" placeholder="203.0.113.10, 10.0.0.0/8" /><div class="hint">{{ $t('多个用逗号隔开，留空表示不限') }}</div></el-form-item><el-form-item :label="$t('功能权限')" class="wide"><Perms v-model="f.perms" /></el-form-item></el-form>
    <template #footer><el-button @click="f.show = false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="busy" @click="save">{{ $t('生成密钥') }}</el-button></template></el-drawer>
  <el-dialog v-model="made.show" :title="$t('密钥已生成')" width="620" :close-on-click-modal="false"><el-alert type="warning" :closable="false" :title="$t('密钥只显示这一次，请马上保存。')" style="margin-bottom: 14px" /><div class="kv"><span>AppID</span><button class="link mono" @click="copy(made.appId)">{{ made.appId }}</button><span>{{ $t('密钥') }}</span><button class="link mono" style="word-break: break-all" @click="copy(made.secret)">{{ made.secret }}</button></div>
    <h4>{{ $t('调用示例') }}</h4><pre class="res">{{ curl() }}</pre><template #footer><el-button @click="copy(curl())">{{ $t('复制示例') }}</el-button><el-button type="primary" @click="made.show = false">{{ $t('已保存') }}</el-button></template></el-dialog>
</template>

<style scoped>.grid { display: grid; grid-template-columns: 1fr 1fr; gap: 0 18px; align-items: start; } .wide { grid-column: 1 / -1; } h4 { font-size: 13.5px; margin: 18px 0 6px; } .res { background: var(--panel-2); border-radius: 7px; padding: 10px 12px; }</style>
