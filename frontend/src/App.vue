<template>
  <div class="relative min-h-screen px-4 py-2 sm:px-6 lg:px-8">
    <!-- Apple Glassmorphism Ambient Orbs -->
    <div class="sun-ambient-canvas">
      <div class="ambient-orb orb-sun"></div>
      <div class="ambient-orb orb-sky"></div>
      <div class="ambient-orb orb-indigo"></div>
    </div>

    <div class="mx-auto max-w-7xl space-y-5">
      <!-- Floating Glass Header -->
      <GlassHeader
        :vitals="vitals"
        :quota="info?.quota || null"
        :node="info?.node || null"
        :is-dark="isDark"
        :lang="lang"
        :is-running="snapshot.status === 'running'"
        :speedtest-enabled="speedtestEnabled !== false"
        @toggle-theme="toggleTheme"
        @toggle-lang="toggleLang"
      />

      <!-- Standard Mode: SpeedHeroCard (8 cols) + NodeInfoCard (4 cols), then RouteTraceCard below -->
      <!-- Safe Mode (enable_speedtest=false): RouteTraceCard (8 cols) + NodeInfoCard (4 cols), no speedtest card -->
      <main class="grid items-start gap-5 lg:grid-cols-12">
        <div class="lg:col-span-8">
          <SpeedHeroCard
            v-if="speedtestEnabled === true"
            :snapshot="snapshot"
            :mode="mode"
            :lang="lang"
            :security="info?.security || null"
            :cache-meta="cacheMeta"
            :valid-modes="validModes"
            :now-ts="nowTs"
            v-model:token="token"
            @select-mode="selectMode"
            @start="startTest"
            @stop="stopTest"
          />

          <RouteTraceCard
            v-else-if="speedtestEnabled === false"
            :visitor-ip="info?.visitor?.ip || ''"
            :lang="lang"
            :token="token"
            :security="info?.security || null"
          />

          <div v-else class="glass-card space-y-3 p-6">
            <div class="h-6 w-48 animate-pulse rounded-xl bg-slate-900/5 dark:bg-white/10"></div>
            <div class="h-44 animate-pulse rounded-2xl bg-slate-900/5 dark:bg-white/5"></div>
          </div>
        </div>

        <div class="lg:col-span-4">
          <NodeInfoCard
            :info="info"
            :vitals="vitals"
            :error-msg="errorMsg"
            :lang="lang"
            :is-running="snapshot.status === 'running'"
          />
        </div>
      </main>

      <!-- Route Diagnostics shown below Hero Grid when Speedtest is enabled -->
      <RouteTraceCard
        v-if="speedtestEnabled === true"
        :visitor-ip="info?.visitor?.ip || ''"
        :lang="lang"
        :token="token"
        :security="info?.security || null"
      />
    </div>
  </div>
</template>

<script>
import GlassHeader from './components/GlassHeader.vue'
import SpeedHeroCard from './components/SpeedHeroCard.vue'
import NodeInfoCard from './components/NodeInfoCard.vue'
import RouteTraceCard from './components/RouteTraceCard.vue'
import { SpeedTestEngine, createInitialSnapshot } from './utils/speedEngine.js'
import { saveModeResult, loadModeResult, getValidModes, RESULT_TTL_MS } from './utils/resultStorage.js'
import { extractUrlToken } from './utils/formatters.js'

export default {
  name: 'App',
  components: {
    GlassHeader,
    SpeedHeroCard,
    NodeInfoCard,
    RouteTraceCard
  },
  data() {
    return {
      isDark: document.documentElement.classList.contains('dark'),
      lang: localStorage.getItem('sun_lg_lang') || 'zh',
      mode: 'standard',
      token: extractUrlToken(),
      info: null,
      vitals: null,
      errorMsg: '',
      sse: null,
      engine: null,
      snapshot: createInitialSnapshot('standard'),
      cacheMeta: null,
      validModes: {},
      nowTs: Date.now(),
      cacheCheckTimer: null
    }
  },
  computed: {
    speedtestEnabled() {
      if (!this.info) return null
      return this.info.security?.enable_speedtest !== false
    }
  },
  mounted() {
    this.engine = new SpeedTestEngine({
      onUpdate: (snap) => {
        this.snapshot = snap
        if (snap.status === 'completed') {
          const now = Date.now()
          saveModeResult(snap.mode, snap, now)
          this.nowTs = now
          this.cacheMeta = { savedAt: now, remainingMs: RESULT_TTL_MS, expired: false }
          this.validModes = getValidModes(now)
        }
      },
      onQuotaSync: () => {
        this.fetchInfo()
      }
    })
    this.restoreModeFromCache(this.mode)
    this.cacheCheckTimer = setInterval(() => {
      this.checkCacheExpiry()
    }, 30000)
    this.fetchInfo()
    this.connectVitalsSSE()
  },
  beforeUnmount() {
    if (this.sse) {
      this.sse.close()
    }
    if (this.cacheCheckTimer) {
      clearInterval(this.cacheCheckTimer)
    }
    if (this.engine) {
      this.engine.stop(true)
    }
  },
  methods: {
    toggleTheme() {
      this.isDark = !this.isDark
      document.documentElement.classList.toggle('dark', this.isDark)
      localStorage.setItem('sun_lg_theme', this.isDark ? 'dark' : 'light')
    },
    toggleLang() {
      this.lang = this.lang === 'zh' ? 'en' : 'zh'
      localStorage.setItem('sun_lg_lang', this.lang)
    },
    restoreModeFromCache(targetMode) {
      const now = Date.now()
      this.nowTs = now
      const loaded = loadModeResult(targetMode, now)
      this.validModes = getValidModes(now)
      if (!this.engine) return

      if (loaded.snapshot) {
        this.engine.restoreSnapshot(targetMode, loaded.snapshot)
        this.cacheMeta = {
          savedAt: loaded.savedAt,
          remainingMs: loaded.remainingMs,
          expired: false
        }
      } else {
        this.engine.reset(targetMode)
        this.cacheMeta = loaded.expired
          ? { savedAt: null, remainingMs: 0, expired: true }
          : null
      }
    },
    checkCacheExpiry() {
      const now = Date.now()
      this.nowTs = now
      this.validModes = getValidModes(now)
      if (
        this.snapshot.status === 'completed' &&
        this.cacheMeta?.savedAt &&
        now - this.cacheMeta.savedAt > RESULT_TTL_MS
      ) {
        this.restoreModeFromCache(this.mode)
      }
    },
    selectMode(nextMode) {
      if (this.snapshot.status === 'running') return
      this.mode = nextMode
      this.restoreModeFromCache(nextMode)
    },
    startTest(turnstileToken = '') {
      if (!this.engine) return
      this.cacheMeta = null
      this.engine.run(this.mode, this.token, {
        turnstileToken,
        enduranceSeconds: this.info?.security?.endurance_seconds || 10
      })
    },
    stopTest() {
      if (!this.engine) return
      this.engine.stop(false)
    },
    async fetchInfo() {
      try {
        const headers = this.token ? { 'X-Sun-Token': this.token } : {}
        const res = await fetch('/api/info', { headers })
        const data = await res.json()
        if (data.ok) {
          this.info = data
          if (!this.vitals) {
            this.vitals = data.vitals
          }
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
        } catch {}
      }
    }
  }
}
</script>
