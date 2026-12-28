<script setup lang="ts">
import { Key, Lock, Message, User } from '@element-plus/icons-vue'
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import HiveArt from '../comp/HiveArt.vue'
import { ApiError, get, post, setToken } from '../lib/api'
import { lang, t, useLang } from '../lib/i18n'
import { loadMe, S } from '../lib/store'
import { action, bad, ok } from '../lib/ui'
import Logo from '../layout/Logo.vue'

type Mode = 'password' | 'forget'
const route = useRoute(), router = useRouter()
const mode = ref<Mode>('password')
const f = reactive({ username: '', password: '', email: '', code: '', captcha: '', captchaId: '', again: '' })
const image = ref(''), needCaptcha = ref(false), left = ref(0)
const title = computed(() => (mode.value === 'password' ? t('登录') : t('找回密码')))

async function captcha() {
  const r = await get('/captcha')
  f.captchaId = r.id
  image.value = r.image
  f.captcha = ''
}
function to(m: Mode) {
  mode.value = m
  f.code = ''
  if (m !== 'password') void captcha()
}
async function enter(r: { token: string; passwordExpired?: boolean }) {
  setToken(r.token)
  await loadMe()
  if (r.passwordExpired) {
    bad(t('密码已经过期，请修改密码'))
    return router.replace('/me?tab=password')
  }
  const back = route.query.to as string
  await router.replace(back && back.startsWith('/') && !back.startsWith('/login') ? back : '/home')
}

const [submit, busy] = action(async () => {
  if (mode.value === 'password') {
    if (!f.username || !f.password) return bad(t('请输入账号和密码'))
    try {
      await enter(await post('/login', { username: f.username, password: f.password, captchaId: f.captchaId, captcha: f.captcha, client: 'web' }))
    } catch (e) {
      if (e instanceof ApiError && e.data?.captcha) needCaptcha.value = true
      if (needCaptcha.value) void captcha()
      throw e
    }
    return
  }
  if (f.password !== f.again) return bad(t('两次输入的密码不一样'))
  await post('/password/forget', { kind: 'email', to: f.email, code: f.code, password: f.password })
  ok(t('密码已修改，请用新密码登录'))
  to('password')
})
const [sendCode, sending] = action(async () => {
  if (!f.email || !f.captcha) return bad(t('请先填写邮箱和图片里的数字'))
  try {
    await post('/login/code', { kind: 'email', to: f.email, captchaId: f.captchaId, captcha: f.captcha })
  } catch (e) {
    void captcha()
    throw e
  }
  ok(t('验证码已发送'))
  left.value = 60
  const id = setInterval(() => --left.value <= 0 && clearInterval(id), 1000)
})
</script>

<template>
  <div class="login">
    <section class="art">
      <HiveArt />
      <div class="brand"><Logo :src="S.pub.logo" :size="40" /><b>{{ S.pub.title }}</b></div>
      <p>{{ $t('每台设备，都在它该在的格子里。') }}</p>
    </section>
    <section class="side">
      <button class="lang" @click="useLang(lang === 'zh-CN' ? 'en-US' : 'zh-CN')">{{ lang === 'zh-CN' ? 'English' : '中文' }}</button>
      <form @submit.prevent="submit">
        <h1>{{ title }}</h1>
        <template v-if="mode === 'password'">
          <el-input v-model="f.username" size="large" :prefix-icon="User" :placeholder="$t('账号')" autocomplete="username" autofocus />
          <el-input v-model="f.password" size="large" :prefix-icon="Lock" type="password" show-password :placeholder="$t('密码')" autocomplete="current-password" />
        </template>
        <el-input v-else v-model="f.email" size="large" :prefix-icon="Message" :placeholder="$t('邮箱')" />
        <div v-if="mode !== 'password' || needCaptcha" class="two">
          <el-input v-model="f.captcha" size="large" :placeholder="$t('图片里的数字')" maxlength="4" />
          <img :src="image" :title="$t('换一张')" alt="" @click="captcha" />
        </div>
        <template v-if="mode !== 'password'">
          <div class="two">
            <el-input v-model="f.code" size="large" :prefix-icon="Key" :placeholder="$t('验证码')" maxlength="6" autocomplete="one-time-code" />
            <el-button size="large" :loading="sending" :disabled="left > 0" @click="sendCode">{{ left > 0 ? left + ' s' : $t('发送验证码') }}</el-button>
          </div>
          <el-input v-model="f.password" size="large" :prefix-icon="Lock" type="password" show-password :placeholder="$t('新密码，至少 8 位，含字母和数字')" autocomplete="new-password" />
          <el-input v-model="f.again" size="large" :prefix-icon="Lock" type="password" show-password :placeholder="$t('再输入一次')" autocomplete="new-password" />
        </template>
        <el-button type="primary" size="large" native-type="submit" :loading="busy" class="go">{{ mode === 'forget' ? $t('修改密码') : $t('登录') }}</el-button>
        <div class="more"><button v-if="mode !== 'password'" type="button" class="link" @click="to('password')">{{ $t('账号密码登录') }}</button><button v-else type="button" class="link" @click="to('forget')">{{ $t('忘记密码') }}</button></div>
      </form>
      <footer>{{ S.pub.copyright }} <span v-if="S.pub.version">v{{ S.pub.version }}</span></footer>
    </section>
  </div>
</template>

<style scoped>
.login { display: grid; grid-template-columns: minmax(0, 1.25fr) minmax(400px, 1fr); height: 100%; background: var(--panel); }
.art { position: relative; background: #10212b; color: #fff; overflow: hidden; }
.art canvas { position: absolute; inset: 0; }
.brand { position: absolute; left: 6%; top: 44px; display: flex; align-items: center; gap: 14px; font-size: 21px; letter-spacing: .03em; }
.art p { position: absolute; left: 6%; right: 30%; bottom: 9%; font-size: clamp(24px, 2.7vw, 40px); font-weight: 600; line-height: 1.35; text-wrap: balance; text-shadow: 0 0 24px #10212b, 0 0 8px #10212b; }
.side { position: relative; display: grid; place-items: center; padding: 24px; }
form { width: 100%; max-width: 340px; display: flex; flex-direction: column; gap: 14px; }
h1 { font-size: 26px; font-weight: 600; margin-bottom: 10px; }
.go { width: 100%; margin-top: 4px; }
.two { display: flex; gap: 10px; }
.two img { height: 40px; border-radius: 6px; cursor: pointer; border: 1px solid var(--line); }
.more { display: flex; gap: 18px; font-size: 13px; }
.lang { position: absolute; top: 24px; right: 28px; border: 0; background: none; color: var(--dim); font: inherit; cursor: pointer; }
footer { position: absolute; bottom: 18px; color: var(--faint); font-size: 12.5px; }
@media (max-width: 860px) { .login { grid-template-columns: 1fr; grid-template-rows: 210px 1fr; } .art p { font-size: 20px; bottom: 20px; } .brand { top: 24px; } .side { place-items: start center; } }
</style>
