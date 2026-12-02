<template>
  <div class="relative min-h-screen px-4 py-5 sm:px-6 lg:px-8">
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
        @toggle-theme="toggleTheme"
        @toggle-lang="toggleLang"
      />

      <!-- Hero Grid: Luminous Speed Dashboard (8 cols) + Node Topology & Vitals (4 cols) -->
      <main class="grid items-start gap-5 lg:grid-cols-12">
        <div class="lg:col-span-8">
          <SpeedHeroCard
            :snapshot="snapshot"
            :mode="mode"
            :lang="lang"
            :security="info?.security || null"
            v-model:token="token"
            @select-mode="selectMode"
            @start="startTest"
            @stop="stopTest"
          />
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

      <!-- Route Diagnostics: MTR / TCP MTR / Traceroute + Hop GeoIP & Country Path -->
      <RouteTraceCard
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
      snapshot: createInitialSnapshot('standard')
    }
  },
  mounted() {
    this.engine = new SpeedTestEngine({
      onUpdate: (snap) => {
        this.snapshot = snap
      },
      onQuotaSync: () => {
        this.fetchInfo()
      }
    })
    this.fetchInfo()
    this.connectVitalsSSE()
  },
  beforeUnmount() {
    if (this.sse) {
      this.sse.close()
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
    selectMode(nextMode) {
      if (this.snapshot.status === 'running') return
      this.mode = nextMode
      if (this.engine) {
        this.engine.reset(nextMode)
      }
    },
    startTest() {
      if (!this.engine) return
      this.engine.run(this.mode, this.token)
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
