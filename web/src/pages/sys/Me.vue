<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Uploads from '../../comp/Uploads.vue'
import { post, put } from '../../lib/api'
import { t } from '../../lib/i18n'
import { forget, loadMe, S } from '../../lib/store'
import { action, bad, ok } from '../../lib/ui'

const route = useRoute(), router = useRouter(), tab = ref((route.query.tab as string) || 'info')
const f = reactive({ name: S.me!.name, phone: S.me!.phone || '', email: S.me!.email || '', avatar: S.me!.avatar || '' }), pw = reactive({ old: '', next: '', again: '' })
const [save, busy] = action(async () => { if (!f.name.trim()) return bad(t('请填写姓名')); await put('/me', f); ok(); await loadMe() })
const [change, changing] = action(async () => {
  if (pw.next !== pw.again) return bad(t('两次输入的新密码不一样'))
  await post('/me/password', { old: pw.old, new: pw.next })
  ok(t('密码已修改，请重新登录'))
  forget()
  void router.replace('/login')
})
</script>

<template>
  <div class="page" style="max-width: 760px; margin: 0"><div class="panel pad"><header><el-avatar :size="54" :src="f.avatar || undefined">{{ (f.name || S.me!.username).slice(0, 1) }}</el-avatar><div><b>{{ S.me!.name }}</b><p class="dim">{{ S.me!.username }}</p></div></header>
    <el-tabs v-model="tab"><el-tab-pane name="info" :label="$t('个人资料')"><el-form label-position="top" class="f" @submit.prevent="save"><el-form-item :label="$t('头像')"><Uploads v-model="f.avatar" kind="image" pub /></el-form-item><el-form-item :label="$t('姓名')" required><el-input v-model="f.name" /></el-form-item><el-form-item :label="$t('手机号')"><el-input v-model="f.phone" /><div class="hint">{{ $t('方便同事联系') }}</div></el-form-item><el-form-item :label="$t('邮箱')"><el-input v-model="f.email" /><div class="hint">{{ $t('用来收告警邮件，也能用来找回密码') }}</div></el-form-item><el-button type="primary" native-type="submit" :loading="busy">{{ $t('保存') }}</el-button></el-form></el-tab-pane>
      <el-tab-pane name="password" :label="$t('修改密码')"><el-form label-position="top" class="f" @submit.prevent="change"><el-form-item :label="$t('原密码')" required><el-input v-model="pw.old" type="password" show-password autocomplete="current-password" /></el-form-item><el-form-item :label="$t('新密码')" required><el-input v-model="pw.next" type="password" show-password autocomplete="new-password" /><div class="hint">{{ $t('至少 8 位，字母和数字都要有。') }}</div></el-form-item><el-form-item :label="$t('再输一次新密码')" required><el-input v-model="pw.again" type="password" show-password autocomplete="new-password" /></el-form-item><el-button type="primary" native-type="submit" :loading="changing" :disabled="!pw.old || !pw.next">{{ $t('修改密码') }}</el-button></el-form></el-tab-pane></el-tabs></div></div>
</template>

<style scoped>header { display: flex; align-items: center; gap: 16px; margin-bottom: 14px; } header b { font-size: 18px; font-weight: 600; } .f { max-width: 400px; padding-top: 8px; } .li { padding: 10px 0; border-bottom: 1px solid var(--line); max-width: 460px; } .li b { font-weight: 500; } .li p { font-weight: 400; font-size: 13px; } .qr { display: flex; align-items: center; gap: 18px; padding: 14px 0; max-width: 460px; } .qr img { border: 1px solid var(--line); border-radius: 8px; }</style>
