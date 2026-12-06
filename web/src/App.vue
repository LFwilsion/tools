<script setup>
import { nextTick, ref, watch } from 'vue'
import { NConfigProvider, zhCN } from 'naive-ui'
import { ArrowRight, Eye, EyeOff, Clock3, ArrowLeftRight, BookKey, Fingerprint, Globe, Grid2X2, KeyRound, LogOut } from 'lucide-vue-next'
import AccountList from './AccountList.vue'
import CronTool from './CronTool.vue'
import ConvertTool from './ConvertTool.vue'
import MnemonicTool from './MnemonicTool.vue'
import IpTool from './IpTool.vue'

import { useSession } from './session.js'

const menu = ref('accounts')

const { state, busy, message, valid, api, unlock, lock } = useSession()
const username = ref(''), usernameField = ref(null)
const password = ref(''), visible = ref(false), passwordField = ref(null)
const theme = { common: { primaryColor: '#285f48', primaryColorHover: '#347154', primaryColorPressed: '#194531', borderRadius: '8px', textColorBase: '#1e2924' } }
watch(state, async () => {
  password.value = ''
  visible.value = false
  if (state.value === 'locked') {
    menu.value = 'accounts'
    await nextTick()
    const field = username.value ? passwordField : usernameField
    field.value?.focus()
  }
})
async function submit() {
  const value = password.value
  password.value = ''
  visible.value = false
  await unlock(username.value, value)
  if (state.value === 'locked') passwordField.value?.focus()
}
</script>

<template>
  <NConfigProvider :theme-overrides="theme" :locale="zhCN">
    <div class="app-shell">
      <aside v-if="state === 'open'" class="rail" aria-label="工具导航">
        <div class="brand"><span class="brand-mark"><Grid2X2 :size="21" /></span>Tools</div>
        <nav class="rail-menu" aria-label="工具菜单">
          <button class="rail-link" :aria-current="menu === 'accounts' ? 'page' : undefined" @click="menu = 'accounts'"><Fingerprint :size="19" />谷歌验证码</button>
          <button class="rail-link" :aria-current="menu === 'cron' ? 'page' : undefined" @click="menu = 'cron'"><Clock3 :size="19" />Cron 表达式</button>
          <button class="rail-link" :aria-current="menu === 'mnemonics' ? 'page' : undefined" @click="menu = 'mnemonics'"><BookKey :size="19" />助记词</button>
          <button class="rail-link" :aria-current="menu === 'convert' ? 'page' : undefined" @click="menu = 'convert'"><ArrowLeftRight :size="19" />换算</button>
          <button class="rail-link" :aria-current="menu === 'ip' ? 'page' : undefined" @click="menu = 'ip'"><Globe :size="19" />IP</button>
        </nav>
        <div class="rail-bottom"><button class="lock-button" @click="lock"><LogOut :size="16" />退出</button></div>
      </aside>
      <main id="main" :class="['main', { 'main-locked': state !== 'open' }]">
        <template v-if="state === 'open'">
          <AccountList v-if="menu === 'accounts'" :api="api" :valid="valid" />
          <CronTool v-else-if="menu === 'cron'" />
          <ConvertTool v-else-if="menu === 'convert'" />
          <IpTool v-else-if="menu === 'ip'" :api="api" />
          <MnemonicTool v-else :api="api" :valid="valid" />
        </template>
        <div v-else-if="state === 'checking'" class="checking" role="status">正在检查会话…</div>
        <section v-else class="lock-card" aria-labelledby="lock-title">
          <div class="lock-icon"><KeyRound :size="26" :stroke-width="1.7" /></div>
          <h1 id="lock-title">登录 Tools</h1>
          <form @submit.prevent="submit">
            <div class="field login-username">
              <label for="username">管理员账号</label>
              <input id="username" ref="usernameField" v-model="username" name="username" autocomplete="username" autocapitalize="none" spellcheck="false" required :disabled="busy" />
            </div>
            <label for="password">访问密码</label>
            <div class="password-wrap">
              <input id="password" ref="passwordField" v-model="password" :type="visible ? 'text' : 'password'" autocomplete="current-password" required :disabled="busy" />
              <button class="icon-button" type="button" :aria-label="visible ? '隐藏密码' : '显示密码'" @click="visible = !visible"><component :is="visible ? EyeOff : Eye" :size="17" /></button>
            </div>
            <p v-if="message" class="error" role="alert">{{ message }}</p>
            <button class="button primary unlock" type="submit" :disabled="busy || !username || !password"><span>{{ busy ? '请稍候…' : '登录' }}</span><ArrowRight :size="17" /></button>
          </form>
        </section>
      </main>
    </div>
  </NConfigProvider>
</template>
