<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { del, get, post } from '@/utils/request'

type App = { id: string; name: string; environment: 'test' | 'production' }
type Credential = { id: string; revoked_at: string | null; created_at: string }
const root = '/api/v1/system/admin/integration-apps'
const apps = ref<App[]>([])
const selected = ref('')
const credentials = ref<Credential[]>([])
const name = ref('')
const environment = ref('test')
const token = ref('')
const error = ref('')
const busy = ref(false)

async function action(work: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try { await work() } catch { error.value = '操作失败，请检查管理员权限后重试。' }
  finally { busy.value = false }
}

async function loadCredentials() {
  credentials.value = selected.value ? (await get<{data: Credential[]}>(root + '/' + selected.value + '/credentials')).data : []
}

onMounted(() => action(async () => {
  apps.value = (await get<{data: App[]}>(root)).data
  selected.value = apps.value[0]?.id || ''
  await loadCredentials()
}))

function changeApp() {
  token.value = ''
  credentials.value = []
  return action(loadCredentials)
}

function createApp() {
  return action(async () => {
    const app = (await post<{data: App}>(root, {name: name.value.trim(), environment: environment.value})).data
    apps.value = [...apps.value, app]
    selected.value = app.id
    credentials.value = []
    token.value = ''
    name.value = ''
  })
}

function issue() {
  return action(async () => {
    token.value = (await post<{data: {token: string}}>(root + '/' + selected.value + '/credentials')).data.token
    await loadCredentials()
  })
}

function revoke(id: string) {
  if (!window.confirm('吊销后，使用此凭证的服务无法开通空间。确认吊销？')) return
  return action(async () => {
    await del(root + '/' + selected.value + '/credentials/' + id)
    token.value = ''
    await loadCredentials()
  })
}
</script>

<template>
  <section class="integration-apps">
    <h2>接入应用</h2>
    <form @submit.prevent="createApp">
      <label>应用名称 <input v-model="name" required maxlength="128" placeholder="例如 Candy"></label>
      <label>环境 <select v-model="environment"><option value="test">测试</option><option value="production">正式</option></select></label>
      <button :disabled="busy || !name.trim()">添加应用</button>
    </form>
    <p v-if="error" role="alert">{{ error }}</p>
    <div v-if="apps.length">
      <label>当前应用
        <select v-model="selected" :disabled="busy" @change="changeApp">
          <option v-for="app in apps" :key="app.id" :value="app.id">{{ app.name }} · {{ app.environment === 'test' ? '测试' : '正式' }}</option>
        </select>
      </label>
      <button type="button" :disabled="busy" @click="issue">签发应用凭证</button>
      <div v-if="token" class="one-time"><label>令牌仅在此处显示一次<input :value="token" readonly @focus="($event.target as HTMLInputElement).select()"></label><button type="button" @click="token = ''">关闭</button></div>
      <ul>
        <li v-for="key in credentials" :key="key.id">
          <code>{{ key.id }}</code> · {{ key.revoked_at ? '已吊销' : '有效' }}
          <button v-if="!key.revoked_at" :disabled="busy" type="button" @click="revoke(key.id)">吊销</button>
        </li>
      </ul>
    </div>
  </section>
</template>

<style scoped>
.integration-apps{margin-top:28px;padding:20px;border:1px solid var(--td-component-border,#dce3df);border-radius:12px}
form,li,.one-time{display:flex;flex-wrap:wrap;gap:12px;align-items:center;margin:12px 0}
input,select,button{margin:4px;padding:7px 10px;border:1px solid var(--td-component-border,#cbd8d0);border-radius:6px;font:inherit}
button{cursor:pointer;color:#245a47;background:#edf5ef}
.one-time input{display:block;width:min(580px,70vw);font-family:monospace}
</style>
