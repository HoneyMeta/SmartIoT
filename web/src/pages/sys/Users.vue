<script setup lang="ts">
import { reactive } from 'vue'
import EntityPage from '../../comp/EntityPage.vue'
import { post, type Row } from '../../lib/api'
import { ago, time } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { can, S } from '../../lib/store'
import { action, ok } from '../../lib/ui'

const f = reactive({ show: false, id: 0, name: '', password: '' })
const open = (r: Row) => Object.assign(f, { show: true, id: r.id, name: r.name || r.username, password: '' })
const [save, busy] = action(async () => { await post(`/user/${f.id}/password`, { password: f.password }); f.show = false; ok(t('密码已重置，对方需要重新登录')) })
</script>

<template>
  <EntityPage entity="user" :cols="['username', 'name', 'roles', ...(S.depts ? ['deptId'] : []), 'phone', 'enabled', 'lastLogin']" :more="['password']" :action-width="190">
    <template #c-username="{ row }"><div class="row" style="gap: 8px"><el-avatar :size="26" :src="row.avatar || undefined">{{ (row.name || row.username || '').slice(0, 1) }}</el-avatar><b style="font-weight: 500">{{ row.username }}</b></div></template>
    <template #c-lastLogin="{ row }"><span v-if="row.lastLogin" :title="time(row.lastLogin) + '　' + row.lastIp">{{ ago(row.lastLogin) }}</span><span v-else class="dim">{{ $t('没登录过') }}</span></template>
    <template #actions="{ row }"><button v-if="can('user:password') && row.id !== S.me!.userId" class="link" @click="open(row)">{{ $t('重置密码') }}</button></template>
    <template #f-phone="{ model: m, field, id }"><el-form-item v-if="!id" :label="$t('初始密码')"><el-input v-model="m.password" type="password" show-password autocomplete="new-password" /><div class="hint">{{ $t('至少 8 位，字母和数字都要有。不填的话要先重置密码才能登录。') }}</div></el-form-item><el-form-item :label="field.label"><el-input v-model="m.phone" /></el-form-item></template>
  </EntityPage>
  <el-dialog v-model="f.show" :title="$t('重置“{0}”的密码', f.name)" width="420"><el-input v-model="f.password" type="password" show-password autocomplete="new-password" :placeholder="$t('新密码')" @keyup.enter="save" /><div class="hint">{{ $t('至少 8 位，字母和数字都要有。') }}</div><template #footer><el-button @click="f.show = false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="busy" :disabled="!f.password" @click="save">{{ $t('确定') }}</el-button></template></el-dialog>
</template>
