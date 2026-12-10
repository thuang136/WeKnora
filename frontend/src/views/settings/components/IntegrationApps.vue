<script setup lang="ts">
import { onMounted, ref } from 'vue'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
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
const copied = ref(false)
const error = ref('')
const busy = ref(false)
const creating = ref(false)
const viewing = ref(false)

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

function changeApp(id: string) {
  selected.value = id
  viewing.value = true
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
    creating.value = false
  })
}

async function copyToken() {
  try {
    await navigator.clipboard.writeText(token.value)
    copied.value = true
  } catch {
    error.value = '复制失败，请手动选中并复制令牌。'
  }
}

function issue() {
  copied.value = false
  return action(async () => {
    token.value = (await post<{data: {token: string}}>(root + '/' + selected.value + '/credentials')).data.token
    await loadCredentials()
  })
}

function revoke(id: string) {
  return action(async () => {
    await del(root + '/' + selected.value + '/credentials/' + id)
    token.value = ''
    await loadCredentials()
  })
}
</script>


<template>
  <section class="integration-apps">
    <header class="header">
      <div><h2>接入应用</h2><p>为 Candy 等应用签发独立的空间开通凭证。</p></div>
      <t-button size="small" variant="outline" @click="creating = true"><template #icon><t-icon name="add" /></template>添加应用</t-button>
    </header>
    <t-alert v-if="error && !creating && !viewing" theme="error" :message="error" />
    <div v-if="!apps.length" class="empty"><t-loading v-if="busy" size="small" /><span v-else>暂无接入应用</span></div>
    <div v-else class="table-wrap">
      <table>
        <thead><tr><th>应用名称</th><th>环境</th><th>应用 ID</th><th>操作</th></tr></thead>
        <tbody><tr v-for="app in apps" :key="app.id">
          <td><strong>{{ app.name }}</strong></td>
          <td><t-tag size="small" variant="light" :theme="app.environment === 'test' ? 'warning' : 'success'">{{ app.environment === 'test' ? '测试' : '正式' }}</t-tag></td>
          <td><code>{{ app.id }}</code></td>
          <td><t-button size="small" variant="text" theme="primary" :disabled="busy" @click="changeApp(app.id)">管理凭证</t-button></td>
        </tr></tbody>
      </table>
    </div>
    <SettingDrawer :visible="creating" title="添加应用" confirm-text="创建应用" :confirm-loading="busy" :close-on-overlay-click="false" @update:visible="creating = $event" @confirm="name.trim() && createApp()">
      <div class="fields">
        <t-alert v-if="error" theme="error" :message="error" />
        <label>应用名称<t-input v-model="name" maxlength="128" placeholder="例如 Candy" /></label>
        <label>环境<t-select v-model="environment" :options="[{label:'测试',value:'test'},{label:'正式',value:'production'}]" /></label>
      </div>
    </SettingDrawer>
    <t-dialog :visible="viewing" :header="(apps.find(app => app.id === selected)?.name || '') + ' · 应用凭证'" :footer="false" :close-on-overlay-click="false" @update:visible="viewing = $event; if (!$event) token = ''">
      <div class="fields">
        <t-alert v-if="error" theme="error" :message="error" />
        <t-button size="small" variant="outline" :loading="busy" @click="issue">签发应用凭证</t-button>
        <div v-if="token" class="secret">
          <t-alert theme="warning" message="令牌仅显示一次，请先复制保存。" />
          <t-input :model-value="token" readonly />
          <div><t-button size="small" variant="outline" @click="copyToken">{{ copied ? '已复制' : '复制令牌' }}</t-button> <t-button size="small" variant="text" @click="token = ''">隐藏令牌</t-button></div>
        </div>
        <p v-if="!credentials.length && !busy">暂无已签发凭证</p>
        <ul v-else class="credentials">
          <li v-for="credential in credentials" :key="credential.id">
            <code>{{ credential.id }}</code><t-tag size="small" variant="light" :theme="credential.revoked_at ? 'default' : 'success'">{{ credential.revoked_at ? '已吊销' : '有效' }}</t-tag>
            <t-popconfirm v-if="!credential.revoked_at" content="吊销后，使用此凭证的服务将无法开通空间。" :confirm-btn="{content:'吊销',theme:'danger'}" @confirm="revoke(credential.id)">
              <t-button size="small" theme="danger" variant="text" :disabled="busy">吊销</t-button>
            </t-popconfirm>
          </li>
        </ul>
      </div>
    </t-dialog>
  </section>
</template>

<style scoped>
.integration-apps{margin-bottom:32px}
.header{display:flex;justify-content:space-between;align-items:start;gap:16px;margin-bottom:16px}
h2{margin:0;font-size:20px;font-weight:600}
p{margin:8px 0;color:var(--td-text-color-secondary)}
.empty,.table-wrap{border:1px solid var(--td-component-border);border-radius:8px}
.empty{display:flex;justify-content:center;padding:22px;color:var(--td-text-color-secondary)}
.table-wrap{overflow:auto}
table{width:100%;border-collapse:collapse;text-align:left;white-space:nowrap}
th,td{padding:10px 14px;border-bottom:1px solid var(--td-component-border)}
th{background:var(--td-bg-color-secondarycontainer);font-weight:500}
tbody tr:last-child td{border-bottom:0}
code{color:var(--td-text-color-secondary);font-size:12px}
.fields,.secret{display:grid;gap:12px;justify-items:start}
.fields label,.secret,.secret :deep(.t-input__wrap){width:100%}
.fields label{display:grid;gap:8px}
.credentials{list-style:none;padding:0;width:100%}
.credentials li{display:flex;gap:8px;align-items:center;flex-wrap:wrap;padding:8px 0;border-bottom:1px solid var(--td-component-border)}
</style>
