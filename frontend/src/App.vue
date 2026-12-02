<template>
  <div class="relative min-h-screen px-4 py-6 sm:px-6 lg:px-8">
    <!-- 苹果玻璃风底层流光光球 -->
    <div class="sun-ambient-canvas">
      <div class="ambient-orb orb-sun"></div>
      <div class="ambient-orb orb-sky"></div>
      <div class="ambient-orb orb-indigo"></div>
    </div>

    <div class="mx-auto max-w-6xl space-y-5">
      <!-- 顶部导航条 -->
      <header class="glass-card flex flex-wrap items-center justify-between gap-4 px-5 py-3.5">
        <div class="flex items-center gap-3">
          <div class="flex h-10 w-10 items-center justify-center rounded-2xl bg-gradient-to-br from-orange-400 to-amber-500 text-white shadow-lg shadow-orange-500/25">
            <Sun class="h-5 w-5" />
          </div>
          <div>
            <h1 class="text-lg font-semibold tracking-tight">Sun Looking Glass</h1>
            <p class="text-xs text-slate-500 dark:text-slate-400">Apple Glassmorphism Network Telemetry · MVP 联调验证</p>
          </div>
        </div>

        <div class="flex items-center gap-2.5">
          <div v-if="vitals" class="glass-pill hidden items-center gap-3 rounded-full px-3.5 py-1.5 text-xs font-medium sm:flex tabular-nums">
            <span class="flex items-center gap-1.5">
              <span class="h-2 w-2 animate-pulse rounded-full bg-emerald-500"></span>
              CPU {{ vitals.cpu_percent }}%
            </span>
            <span class="text-slate-300 dark:text-slate-600">|</span>
            <span>内存 {{ vitals.mem_percent }}%</span>
            <span class="text-slate-300 dark:text-slate-600">|</span>
            <span>出站 {{ vitals.net_tx_mbps }} Mbps</span>
          </div>

          <button
            @click="toggleTheme"
            class="glass-pill flex h-9 w-9 cursor-pointer items-center justify-center rounded-full transition hover:scale-105"
            title="切换明暗主题"
          >
            <Moon v-if="!isDark" class="h-4 w-4 text-slate-700" />
            <Sun v-else class="h-4 w-4 text-amber-300" />
          </button>
        </div>
      </header>

      <!-- 联调状态验证卡片 -->
      <main class="grid gap-5 md:grid-cols-2">
        <section class="glass-card p-6">
          <div class="mb-4 flex items-center gap-2 text-sm font-semibold">
            <Server class="h-4 w-4 text-orange-500" />
            <span>后端连接与节点信息 (/api/info)</span>
          </div>
          <div v-if="info" class="grid grid-cols-2 gap-3 text-sm">
            <div class="glass-subcard p-3.5">
              <div class="text-xs text-slate-500 dark:text-slate-400">节点名称</div>
              <div class="mt-1 font-medium">{{ info.node.name }}</div>
            </div>
            <div class="glass-subcard p-3.5">
              <div class="text-xs text-slate-500 dark:text-slate-400">节点位置</div>
              <div class="mt-1 font-medium">{{ info.node.location }}</div>
            </div>
            <div class="glass-subcard p-3.5">
              <div class="text-xs text-slate-500 dark:text-slate-400">访客 IP / 协议</div>
              <div class="mt-1 font-medium tabular-nums">{{ info.visitor.ip }} · {{ info.visitor.ip_version }}</div>
            </div>
            <div class="glass-subcard p-3.5">
              <div class="text-xs text-slate-500 dark:text-slate-400">每日流量配额</div>
              <div class="mt-1 font-medium tabular-nums">
                {{ formatBytes(info.quota.daily_used_bytes) }} / {{ formatBytes(info.quota.daily_limit_bytes) }}
              </div>
            </div>
          </div>
          <div v-else class="text-sm text-rose-500">{{ errorMsg || '正在连接 Go 后端...' }}</div>
        </section>

        <section class="glass-card p-6">
          <div class="mb-4 flex items-center gap-2 text-sm font-semibold">
            <Activity class="h-4 w-4 text-sky-500" />
            <span>VPS 实时体检推送 (/api/vitals SSE)</span>
          </div>
          <div v-if="vitals" class="grid grid-cols-2 gap-3 text-sm tabular-nums">
            <div class="glass-subcard p-3.5">
              <div class="text-xs text-slate-500 dark:text-slate-400">CPU 占用 / Steal</div>
              <div class="mt-1 text-xl font-semibold">{{ vitals.cpu_percent }}% <span class="text-xs font-normal text-slate-400">({{ vitals.cpu_steal }}%)</span></div>
            </div>
            <div class="glass-subcard p-3.5">
              <div class="text-xs text-slate-500 dark:text-slate-400">系统负载 Load1</div>
              <div class="mt-1 text-xl font-semibold">{{ vitals.load1 }}</div>
            </div>
            <div class="glass-subcard p-3.5">
              <div class="text-xs text-slate-500 dark:text-slate-400">网卡入站 (RX)</div>
              <div class="mt-1 text-xl font-semibold text-sky-500">{{ vitals.net_rx_mbps }} <span class="text-xs font-normal">Mbps</span></div>
            </div>
            <div class="glass-subcard p-3.5">
              <div class="text-xs text-slate-500 dark:text-slate-400">网卡出站 (TX)</div>
              <div class="mt-1 text-xl font-semibold text-orange-500">{{ vitals.net_tx_mbps }} <span class="text-xs font-normal">Mbps</span></div>
            </div>
          </div>
        </section>
      </main>
    </div>
  </div>
</template>

<script>
import { Sun, Moon, Server, Activity } from 'lucide-vue-next'

export default {
  name: 'App',
  components: {
    Sun,
    Moon,
    Server,
    Activity
  },
  data() {
    return {
      isDark: document.documentElement.classList.contains('dark'),
      info: null,
      vitals: null,
      errorMsg: '',
      sse: null
    }
  },
  mounted() {
    this.fetchInfo()
    this.connectVitalsSSE()
  },
  beforeUnmount() {
    if (this.sse) {
      this.sse.close()
    }
  },
  methods: {
    toggleTheme() {
      this.isDark = !this.isDark
      document.documentElement.classList.toggle('dark', this.isDark)
      localStorage.setItem('sun_lg_theme', this.isDark ? 'dark' : 'light')
    },
    async fetchInfo() {
      try {
        const res = await fetch('/api/info')
        const data = await res.json()
        if (data.ok) {
          this.info = data
          this.vitals = data.vitals
        }
      } catch (err) {
        this.errorMsg = '无法连接 Go 后端，请确认 8080 端口正在运行: ' + err.message
      }
    },
    connectVitalsSSE() {
      this.sse = new EventSource('/api/vitals')
      this.sse.onmessage = (event) => {
        try {
          this.vitals = JSON.parse(event.data)
        } catch (_) {}
      }
    },
    formatBytes(bytes) {
      if (!bytes) return '0 B'
      const units = ['B', 'KB', 'MB', 'GB', 'TB']
      const i = Math.floor(Math.log(bytes) / Math.log(1024))
      return (bytes / Math.pow(1024, i)).toFixed(i >= 2 ? 1 : 0) + ' ' + units[i]
    }
  }
}
</script>
