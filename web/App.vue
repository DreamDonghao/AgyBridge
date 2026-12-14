<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import {
  LayoutDashboard,
  UserRound,
  Boxes,
  KeyRound,
  SquareTerminal,
  ScrollText,
  Settings2,
  LogOut,
  Copy,
  RefreshCw,
  ArrowUpRight,
  Activity,
  Check,
  Plus,
  X,
  Send,
  Layers,
  LockKeyhole,
  Menu,
  CircleAlert,
} from 'lucide-vue-next'

type Config = {
  Proxy: { Mode: '' | 'direct' | 'custom'; URL: string }
  Model: string
  Effort: string
  Timeout: number
  Concurrency: number
  Aliases: Record<string, string>
}
type State = { settings: Config; external: boolean; started: string; active: number; version: string }
type Entry = { At: number; Model: string; Duration: number; Status: number; Tokens: number; Error: string }
type Day = { Date: string; Count: number; Success: number; Tokens: number }

const nav = ['服务概览', '账号管理', '模型与额度', 'API 密钥', '接口测试', '请求日志', '系统设置']
const icons = [LayoutDashboard, UserRound, Boxes, KeyRound, SquareTerminal, ScrollText, Settings2]
const page = ref(0),
  mobile = ref(false),
  auth = ref(false),
  setup = ref(false),
  ready = ref(false)
const pass = ref(''),
  init = ref(''),
  code = ref(''),
  notice = ref(''),
  error = ref('')
const state = ref<State>(),
  cfg = ref<Config>(),
  aliases = ref<string[][]>([])
const logs = ref<Entry[]>([]),
  days = ref<Day[]>([]),
  chart = ref<'Count' | 'Tokens'>('Count')
const account = ref<{ online: boolean; version: string }>(),
  flow = ref({ state: '', url: '' })
const quota = ref<string[][]>([]),
  models = ref<string[]>([]),
  refreshed = ref('')
const base = location.origin + '/v1',
  selected = ref(''),
  question = ref(''),
  answer = ref(''),
  search = ref('')
const busy = ref(new Set<string>()),
  today = computed(() => days.value.at(-1))
const max = computed(() => Math.max(1, ...days.value.map((day) => day[chart.value])))
const filtered = computed(() =>
  logs.value.filter((row) =>
    [row.Model, row.Status, row.Error].join(' ').toLowerCase().includes(search.value.toLowerCase()),
  ),
)
const loginActive = computed(() => ['starting', 'waiting', 'verifying'].includes(flow.value.state))
const number = (value: number) => value.toLocaleString()
const date = (value: string | number) => new Date(value).toLocaleString('zh-CN', { hour12: false })
let timer: number, sync: number, toast: number
async function api(path: string, body?: unknown) {
  const response = await fetch('/admin/api/' + path, {
    method: body === undefined ? 'GET' : 'POST',
    headers: { 'Content-Type': 'application/json', 'X-AgyBridge': '1' },
    body: JSON.stringify(body),
  })
  const data = await response.json()
  if (response.status === 401 && path !== 'login') location.reload()
  if (!response.ok) throw new Error(data.error?.message || '请求失败')
  return data
}
async function task(name: string, action: () => Promise<void>) {
  if (busy.value.has(name)) return
  busy.value.add(name)
  error.value = ''
  try {
    await action()
  } catch (reason) {
    error.value = (reason as Error).message
  } finally {
    busy.value.delete(name)
  }
}
function success(text: string) {
  notice.value = text
  clearTimeout(toast)
  toast = window.setTimeout(() => (notice.value = ''), 2600)
}
function copy(value: string) {
  if (!navigator.clipboard) {
    window.prompt('复制以下内容', value)
    return
  }
  navigator.clipboard
    .writeText(value)
    .then(() => success('已复制'))
    .catch(() => window.prompt('复制以下内容', value))
}
function edit(settings: Config) {
  cfg.value = { ...settings, Proxy: { ...settings.Proxy } }
  aliases.value = Object.entries(settings.Aliases || {})
}
async function update() {
  const [info, metrics] = await Promise.all([api('status'), api('logs')])
  state.value = info
  if (!cfg.value) edit(info.settings)
  logs.value = metrics.logs
  days.value = metrics.days
}
async function loadModels(force = false) {
  await task('models', async () => {
    const result = await api('models', force ? {} : undefined)
    models.value = result.data
      .filter((model: { owned_by: string }) => model.owned_by !== 'agybridge')
      .map((model: { id: string }) => model.id)
    selected.value = state.value?.settings.Model || models.value[0] || ''
    refreshed.value = new Date().toLocaleTimeString()
  })
}
async function usage() {
  await task('usage', async () => {
    quota.value = await api('agy/usage')
  })
}
async function status() {
  await task('account', async () => {
    account.value = await api('agy/status')
    if (account.value?.online) {
      void usage()
      void loadModels()
    } else {
      quota.value = []
      models.value = []
      refreshed.value = ''
    }
  })
}
async function poll() {
  flow.value = await api('agy/login')
  if (loginActive.value) {
    timer = window.setTimeout(() => task('flow', poll), 1400)
  } else if (flow.value.state === 'done') {
    success('AGY 已授权')
    await status()
  } else if (flow.value.state === 'failed') {
    error.value = '授权失败或超时，请重新登录'
  }
}
async function start() {
  await update()
  void status()
  const existing = await api('agy/login')
  if (['starting', 'waiting', 'verifying'].includes(existing.state)) {
    page.value = 1
    await poll()
  }
  clearInterval(sync)
  sync = window.setInterval(() => {
    if (!document.hidden && [0, 5].includes(page.value) && !busy.value.size) void update().catch(() => {})
  }, 15000)
}
function login() {
  task('login', async () => {
    await api('login', { Password: pass.value, Code: init.value })
    pass.value = init.value = ''
    auth.value = true
    await start()
  })
}
function navigate(index: number) {
  page.value = index
  mobile.value = false
  error.value = ''
  if (index === 0 || index === 5) void task('update', update)
}
function authorize() {
  task('link', async () => {
    await api('agy/authorize', { Code: code.value })
    code.value = ''
    flow.value = { state: 'verifying', url: '' }
  })
}
function exit() {
  task('exit', async () => {
    await api('logout', {})
    location.reload()
  })
}
function cancelLogin() {
  task('cancel', async () => {
    clearTimeout(timer)
    await api('agy/cancel', {})
    code.value = ''
    await poll()
  })
}
function disconnect() {
  task('logout', async () => {
    if (!confirm('退出当前 AGY 账号？模型调用将暂停。')) return
    await api('agy/logout', {})
    flow.value = { state: '', url: '' }
    await status()
  })
}
function testProxy() {
  task('proxy', async () => {
    const result = await api('proxy/test', cfg.value!.Proxy)
    success('AGY 可用 · ' + result.count + ' 个模型 · ' + result.ms + ' ms')
  })
}
function save() {
  task('save', async () => {
    if (new Set(aliases.value.map((row) => row[0])).size !== aliases.value.length)
      throw new Error('别名不能重复')
    const changed = JSON.stringify(cfg.value?.Proxy) !== JSON.stringify(state.value?.settings.Proxy)
    await api('settings', { ...cfg.value, Aliases: Object.fromEntries(aliases.value) })
    await update()
    edit(state.value!.settings)
    success('设置已生效')
    if (changed) {
      models.value = []
      quota.value = []
      refreshed.value = ''
      void status()
    }
  })
}
function test() {
  task('test', async () => {
    answer.value = ''
    const result = await api('test', {
      model: selected.value,
      messages: [{ role: 'user', content: question.value }],
    })
    answer.value = result.choices[0].message.content
    await update()
  })
}
function reset() {
  task('reset', async () => {
    if (confirm('旧密钥将立即失效，确定重置？')) {
      await api('keys/reset', {})
      success('已生成新密钥，请重新复制')
    }
  })
}
onMounted(() =>
  task('init', async () => {
    const session = await api('session')
    setup.value = session.setup
    auth.value = session.auth
    ready.value = true
    if (auth.value) await start()
  }),
)
onUnmounted(() => {
  clearTimeout(timer)
  clearInterval(sync)
  clearTimeout(toast)
})
</script>

<template>
  <div v-if="!auth" class="gate">
    <form class="access" @submit.prevent="login">
      <div class="brand">
        <i><Layers /></i>AgyBridge
      </div>
      <h1>{{ !ready ? '连接管理服务…' : setup ? '初始化控制台' : '管理员登录' }}</h1>
      <p>{{ setup ? '在服务启动日志中查看一次性初始化码。' : '使用管理员密码进入本机控制台。' }}</p>
      <label v-if="setup"
        >初始化码<input
          required
          v-model.trim="init"
          autocomplete="off"
          placeholder="docker compose logs agybridge"
      /></label>
      <label
        >{{ setup ? '设置管理员密码' : '管理员密码'
        }}<input
          required
          type="password"
          minlength="10"
          maxlength="256"
          v-model="pass"
          :autocomplete="setup ? 'new-password' : 'current-password'"
          placeholder="至少 10 位"
      /></label>
      <p v-if="error" class="warn">{{ error }}</p>
      <button class="primary w-full" :disabled="!ready || busy.has('login')">
        <LockKeyhole />{{ setup ? '创建管理员' : '登录控制台' }}
      </button>
    </form>
  </div>
  <div v-else class="shell">
    <aside :class="{ open: mobile }">
      <div class="brand">
        <i><Layers /></i>AgyBridge<button class="mobile ml-auto" @click="mobile = false"><X /></button>
      </div>
      <small>工作空间</small>
      <button
        v-for="(name, index) in nav"
        :key="name"
        :class="{ chosen: page === index }"
        @click="navigate(index)"
      >
        <component :is="icons[index]" />{{ name }}
      </button>
      <footer>
        <span>v{{ state?.version }} · 本机服务</span><button @click="exit"><LogOut />退出管理</button>
      </footer>
    </aside>
    <main>
      <header>
        <button class="mobile" @click="mobile = true"><Menu /></button>AgyBridge <span>/</span>
        {{ nav[page] }}
        <div class="pill ml-auto" :class="{ offline: !account?.online }">
          {{ account?.online ? 'AGY 已登录' : account ? 'AGY 未登录' : '检查账号中' }}
        </div>
      </header>
      <div class="workspace">
        <div class="row">
          <h1>{{ nav[page] }}</h1>
          <button v-if="[0, 5].includes(page)" @click="task('update', update)">
            <RefreshCw :class="{ spin: busy.has('update') }" />刷新
          </button>
        </div>
        <div class="warn row" v-if="error">
          <CircleAlert />{{ error }}<button class="ml-auto" @click="error = ''"><X /></button>
        </div>
        <template v-if="page === 0">
          <div class="metrics">
            <article
              v-for="(value, label) in {
                今日请求: number(today?.Count || 0),
                成功率: today?.Count ? ((today.Success / today.Count) * 100).toFixed(1) + '%' : '—',
                '今日 Tokens': number(today?.Tokens || 0),
                当前并发: (state?.active || 0) + ' / ' + (state?.settings.Concurrency || 0),
              }"
              :key="label"
            >
              <p>{{ label }}</p>
              <strong>{{ value }}</strong>
            </article>
          </div>
          <div class="grid gap-5 lg:grid-cols-[1.55fr_1fr]">
            <article>
              <div class="row">
                <h2>近 7 天用量</h2>
                <div class="switch">
                  <button :class="{ chosen: chart === 'Count' }" @click="chart = 'Count'">请求</button
                  ><button :class="{ chosen: chart === 'Tokens' }" @click="chart = 'Tokens'">Tokens</button>
                </div>
              </div>
              <div class="chart">
                <div v-for="day in days" :key="day.Date">
                  <span>{{ number(day[chart]) }}</span
                  ><b :style="{ height: (day[chart] / max) * 135 + 3 + 'px' }"></b>{{ day.Date }}
                </div>
              </div>
            </article>
            <article>
              <h2>快速接入</h2>
              <label>Base URL</label>
              <div class="copy">
                <code>{{ base }}</code
                ><button aria-label="复制地址" @click="copy(base)"><Copy /></button>
              </div>
              <label>API Key</label>
              <div class="copy">
                <code>••••••••••••••••</code
                ><button aria-label="复制密钥" @click="task('copy', async () => copy(await api('keys')))">
                  <Copy />
                </button>
              </div>
              <button class="link mt-4" @click="navigate(account?.online ? 4 : 1)">
                {{ account?.online ? '测试接口' : '连接 AGY 账号' }} <ArrowUpRight />
              </button>
            </article>
          </div>
        </template>
        <article v-if="page === 1">
          <div class="row">
            <h2>Google Antigravity</h2>
            <button @click="status"><RefreshCw :class="{ spin: busy.has('account') }" />检查状态</button>
          </div>
          <p>CLI {{ account?.version || '—' }} · 凭据由官方 CLI 保管，管理页面不会展示 Google Token。</p>
          <button class="mt-5" v-if="account?.online" @click="disconnect" :disabled="busy.has('logout')">
            退出 AGY 账号
          </button>
          <button
            class="primary mt-5"
            v-else-if="!loginActive"
            :disabled="busy.has('link')"
            @click="
              task('link', async () => {
                await api('agy/login', {})
                await poll()
              })
            "
          >
            登录 Google <ArrowUpRight />
          </button>
          <div v-else class="mt-5">
            <form v-if="flow.url" @submit.prevent="authorize">
              <a :href="flow.url" target="_blank" rel="noreferrer" class="link">打开 Google 授权页 ↗</a>
              <label>粘贴授权码<input type="password" autocomplete="off" required v-model="code" /></label>
              <button class="primary mt-3" :disabled="busy.has('link')">完成授权</button>
            </form>
            <p v-else>{{ flow.state === 'verifying' ? '验证授权码中…' : '正在获取授权链接…' }}</p>
            <button class="mt-4" @click="cancelLogin">取消授权</button>
          </div>
        </article>
        <template v-if="page === 2 || page === 0">
          <article>
            <div class="row">
              <h2>共享额度 · 剩余</h2>
              <button @click="usage" :disabled="busy.has('usage')">
                <RefreshCw :class="{ spin: busy.has('usage') }" />更新额度
              </button>
            </div>
            <div class="grid gap-5 md:grid-cols-2 mt-4" v-if="quota.length">
              <div v-for="item in quota" :key="item[0] + item[1]">
                <div class="row">
                  {{ item[0] }} ·
                  {{ item[1].includes('Weekly') ? '每周' : item[1].includes('Five Hour') ? '5 小时' : item[1]
                  }}<b>{{ item[2] }}</b>
                </div>
                <progress max="100" :value="parseFloat(item[2])"></progress>
                <p>{{ item[3] ? date(item[3]) + ' 重置' : '暂无重置时间' }}</p>
              </div>
            </div>
            <p v-else>
              {{ busy.has('usage') ? '查询额度中…' : account?.online ? '暂未获取额度' : '请先连接 AGY 账号' }}
            </p>
          </article>
          <article v-if="page === 2">
            <div class="row">
              <h2>可用模型 · {{ models.length }}</h2>
              <button @click="loadModels(true)" :disabled="busy.has('models')">
                <RefreshCw :class="{ spin: busy.has('models') }" />刷新列表
              </button>
            </div>
            <p>{{ refreshed ? '获取于 ' + refreshed : '暂无列表' }}</p>
            <div v-for="model in models" :key="model" class="row line">
              <code>{{ model }}</code
              ><button @click="copy(model)"><Copy />复制</button>
            </div>
          </article>
        </template>
        <article v-if="page === 3">
          <h2>客户端访问密钥</h2>
          <p>使用 Authorization: Bearer 发送密钥。请勿与 Google 凭据或管理员密码混用。</p>
          <label>Base URL</label>
          <div class="copy">
            <code>{{ base }}</code
            ><button @click="copy(base)"><Copy />复制</button>
          </div>
          <label>API Key · {{ state?.external ? '来自环境变量' : '自动生成' }}</label>
          <div class="copy">
            <code>••••••••••••••••••••••••</code
            ><button @click="task('copy', async () => copy(await api('keys')))"><Copy />复制</button>
          </div>
          <button v-if="!state?.external" class="mt-6" @click="reset">重置密钥</button>
        </article>
        <form v-if="page === 4" @submit.prevent="test">
          <article>
            <h2>发送非流式对话</h2>
            <label>模型<input required v-model="selected" list="models" /></label>
            <label
              >用户消息<textarea
                rows="4"
                required
                v-model="question"
                placeholder="输入一条测试消息"
              ></textarea>
            </label>
            <div class="row mt-4">
              <p>会消耗真实模型额度</p>
              <button class="primary" :disabled="busy.has('test')">
                <Send />{{ busy.has('test') ? '等待回复…' : '发送请求' }}
              </button>
            </div>
            <pre v-if="answer">{{ answer }}</pre>
          </article>
        </form>
        <article v-if="page === 5 || page === 0">
          <div class="row">
            <h2>{{ page === 0 ? '最近请求' : '最近 200 条记录' }}</h2>
            <button class="link" v-if="page === 0" @click="navigate(5)">全部记录<ArrowUpRight /></button
            ><input v-else class="max-w-52" placeholder="筛选模型或状态" v-model="search" />
          </div>
          <div class="overflow-auto">
            <table>
              <thead>
                <tr>
                  <th>时间</th>
                  <th>模型</th>
                  <th>状态</th>
                  <th>耗时</th>
                  <th>Tokens</th>
                  <th>错误</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(item, index) in page === 0 ? logs.slice(0, 5) : filtered" :key="index">
                  <td>{{ date(item.At * 1000) }}</td>
                  <td>{{ item.Model || '—' }}</td>
                  <td :class="item.Status === 200 ? 'ok' : 'bad'">{{ item.Status }}</td>
                  <td>{{ item.Duration }} ms</td>
                  <td>{{ item.Tokens }}</td>
                  <td>{{ item.Error || '—' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p class="empty" v-if="!(page === 0 ? logs : filtered).length"><Activity />暂无匹配的请求</p>
        </article>
        <form class="grid gap-5" v-if="page === 6 && cfg" @submit.prevent="save">
          <article>
            <div class="row">
              <h2>AGY 网络代理</h2>
              <button type="button" :disabled="busy.has('proxy')" @click="testProxy">
                <RefreshCw :class="{ spin: busy.has('proxy') }" />{{ busy.has('proxy') ? '测试中…' : '测试连接' }}
              </button>
            </div>
            <p>测试会用当前选项查询 AGY 模型列表，需要已登录。保存后对新请求生效。</p>
            <label>连接方式
              <select v-model="cfg.Proxy.Mode" :disabled="busy.has('proxy')" @change="cfg.Proxy.URL = ''">
                <option value="">继承服务环境变量</option>
                <option value="direct">直连（清除代理环境变量）</option>
                <option value="custom">自定义代理</option>
              </select>
            </label>
            <template v-if="cfg.Proxy.Mode === 'custom'">
              <label>代理地址
                <input required type="url" autocomplete="off" v-model.trim="cfg.Proxy.URL"
                  :disabled="busy.has('proxy')" placeholder="http://127.0.0.1:10808" />
              </label>
              <p>支持 HTTP、HTTPS、SOCKS5，须指定端口，不含账号密码。Docker Desktop 访问宿主机请用 host.docker.internal。</p>
            </template>
            <p v-else-if="!cfg.Proxy.Mode">使用启动 AgyBridge 时的代理环境变量，不读取 macOS 系统代理。</p>
          </article>
          <article>
            <h2>请求默认值</h2>
            <p>仅在请求未传对应参数时使用。服务启动于 {{ date(state!.started) }}。</p>
            <div class="grid md:grid-cols-2 gap-x-6">
              <label
                >默认模型<input list="models" v-model.trim="cfg.Model" placeholder="留空则要求客户端指定"
              /></label>
              <label
                >思考强度<select v-model="cfg.Effort">
                  <option value="">AGY 默认</option>
                  <option v-for="level in ['none', 'low', 'medium', 'high', 'xhigh', 'max']" :key="level">
                    {{ level }}
                  </option>
                </select></label
              >
              <label
                >超时（秒）<input required type="number" min="5" max="3600" v-model.number="cfg.Timeout"
              /></label>
              <label
                >最大并发<input required type="number" min="1" max="64" v-model.number="cfg.Concurrency"
              /></label>
            </div>
          </article>
          <article>
            <div class="row">
              <h2>模型别名</h2>
              <button type="button" @click="aliases.push(['', ''])"><Plus />新增映射</button>
            </div>
            <p>将客户端使用的名称映射到实际 AGY 模型。</p>
            <div class="row mt-3" v-for="(pair, index) in aliases" :key="index">
              <input required placeholder="客户端别名" v-model.trim="pair[0]" /> →
              <input required placeholder="实际模型" list="models" v-model.trim="pair[1]" /><button
                type="button"
                @click="aliases.splice(index, 1)"
              >
                <X />
              </button>
            </div>
          </article>
          <button class="primary justify-self-end" :disabled="busy.has('save')"><Check />保存设置</button>
        </form>
        <datalist id="models"><option v-for="model in models" :key="model" :value="model" /></datalist>
      </div>
    </main>
  </div>
  <div v-if="notice" class="toast"><Check />{{ notice }}</div>
</template>
