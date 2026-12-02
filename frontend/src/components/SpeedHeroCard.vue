<template>
  <section class="glass-card flex flex-col gap-5 p-5 sm:p-6">
    <!-- Top Control Bar: Modes + CTA -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <!-- Mode Selector with Objective Info Tooltips & Cache Indicators -->
      <div class="glass-segment-track flex flex-wrap items-center gap-1 rounded-2xl p-1">
        <div
          v-for="(m, mIdx) in modeOptions"
          :key="m.id"
          class="relative flex items-center"
        >
          <div
            class="flex items-center rounded-xl transition"
            :class="
              mode === m.id
                ? 'glass-segment-active text-slate-900 dark:text-white'
                : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
            "
          >
            <button
              type="button"
              :disabled="isRunning"
              @click="onSelectMode(m.id)"
              class="flex cursor-pointer items-center gap-1.5 py-1.5 pl-2.5 pr-1 text-xs font-medium disabled:cursor-not-allowed sm:pl-3"
            >
              <span
                v-if="validModes && validModes[m.id]"
                class="h-1.5 w-1.5 rounded-full bg-emerald-500"
              ></span>
              <span>{{ tr(m.labelKey) }}</span>
            </button>
            <button
              type="button"
              @mouseenter="hoveredTooltip = m.id"
              @mouseleave="hoveredTooltip = null"
              @focus="hoveredTooltip = m.id"
              @blur="hoveredTooltip = null"
              @click.stop="toggleTooltip(m.id)"
              class="mr-1 inline-flex h-5 w-5 cursor-pointer items-center justify-center rounded-full text-slate-400 transition hover:bg-slate-900/10 hover:text-slate-700 dark:hover:bg-white/15 dark:hover:text-slate-200"
              :aria-label="tr(m.labelKey)"
            >
              <Info class="h-3 w-3" />
            </button>
          </div>

          <!-- Frosted Glass Tooltip (Triggered only by Info icon hover/focus/tap) -->
          <div
            class="pointer-events-none absolute top-full z-30 mt-2 w-72 rounded-2xl border border-slate-200/90 bg-white/95 p-3.5 text-left text-[11px] leading-relaxed text-slate-700 shadow-xl backdrop-blur-xl transition-all duration-150 dark:border-white/15 dark:bg-slate-900/95 dark:text-slate-200 sm:w-80"
            :class="[
              mIdx >= 2 ? 'right-0 sm:left-0 sm:right-auto' : 'left-0',
              hoveredTooltip === m.id || activeTooltip === m.id
                ? 'visible translate-y-0 opacity-100'
                : 'invisible -translate-y-1 opacity-0'
            ]"
          >
            <div class="mb-1.5 flex items-center gap-1.5 text-xs font-semibold text-slate-900 dark:text-white">
              <Info class="h-3.5 w-3.5 text-sky-500" />
              <span>{{ tr(m.labelKey) }}</span>
            </div>
            <div class="space-y-1.5">
              <div>
                <span class="font-semibold text-sky-600 dark:text-sky-400">{{ tr('modeTooltipTestLabel') }}：</span>
                <span>{{ tr(m.whatKey) }}</span>
              </div>
              <div>
                <span class="font-semibold text-amber-600 dark:text-amber-400">{{ tr('modeTooltipImpactLabel') }}：</span>
                <span>{{ tr(m.impactKey) }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Action & Optional Token -->
      <div class="flex flex-wrap items-center gap-2.5">
        <div
          v-if="showTokenInput"
          class="glass-pill flex items-center gap-1.5 rounded-xl px-2.5 py-1.5 text-xs"
        >
          <KeyRound class="h-3.5 w-3.5 text-amber-500" />
          <input
            :value="token"
            @input="$emit('update:token', $event.target.value)"
            type="text"
            :disabled="isRunning"
            :placeholder="tr('tokenPlaceholder')"
            class="w-36 bg-transparent text-xs outline-none placeholder:text-slate-400 dark:text-slate-100"
          />
        </div>

        <button
          v-if="!isRunning"
          :disabled="!speedtestEnabled || (turnstileRequired && !turnstileToken)"
          @click="onStartClick"
          class="sun-cta-btn flex cursor-pointer items-center gap-2 rounded-2xl px-5 py-2.5 text-sm font-semibold text-white disabled:cursor-not-allowed disabled:opacity-50"
        >
          <Play class="h-4 w-4 fill-current" />
          <span>{{ snapshot.status === 'completed' ? tr('retest') : tr('startTest') }}</span>
        </button>

        <button
          v-else
          @click="$emit('stop')"
          class="sun-stop-btn flex cursor-pointer items-center gap-2 rounded-2xl px-5 py-2.5 text-sm font-semibold text-white"
        >
          <Square class="h-3.5 w-3.5 fill-current" />
          <span>{{ tr('stopTest') }}</span>
        </button>
      </div>
    </div>

    <!-- Safe Looking Glass Mode Banner (when heavy speedtest disabled) -->
    <div
      v-if="!speedtestEnabled"
      class="flex items-start gap-2.5 rounded-2xl border border-emerald-500/25 bg-emerald-500/10 px-4 py-3 text-xs text-emerald-800 dark:text-emerald-200"
    >
      <ShieldCheck class="mt-0.5 h-4 w-4 shrink-0 text-emerald-500" />
      <div>
        <div class="font-semibold">{{ tr('speedtestDisabledTitle') }}</div>
        <p class="mt-0.5 opacity-90">{{ tr('speedtestDisabledDesc') }}</p>
      </div>
    </div>

    <!-- Cloudflare Turnstile Bot Verification Widget (when configured by admin) -->
    <div
      v-if="speedtestEnabled && turnstileRequired"
      class="glass-subcard flex flex-wrap items-center justify-between gap-3 px-4 py-3"
    >
      <div class="flex items-center gap-2 text-xs text-slate-600 dark:text-slate-300">
        <ShieldCheck class="h-4 w-4 shrink-0 text-sky-500" />
        <span>{{ tr('turnstileNotice') }}</span>
      </div>
      <div ref="turnstileMount" class="min-h-[65px]"></div>
    </div>

    <!-- Private Token Notice / Error Alert / Cache Validity Pill -->
    <div
      v-if="snapshot.error"
      class="flex items-start gap-2.5 rounded-2xl border border-rose-500/25 bg-rose-500/10 px-4 py-3 text-xs text-rose-600 dark:text-rose-300"
    >
      <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0" />
      <span>{{ snapshot.error }}</span>
    </div>
    <div
      v-else-if="needsTokenNotice"
      class="flex items-center gap-2.5 rounded-2xl border border-amber-500/25 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-700 dark:text-amber-300"
    >
      <KeyRound class="h-4 w-4 shrink-0" />
      <span>{{ tr('tokenRequired') }}</span>
    </div>
    <div
      v-else-if="cacheMeta?.expired && !isRunning"
      class="flex items-center gap-2 rounded-2xl border border-amber-500/25 bg-amber-500/10 px-4 py-2 text-xs text-amber-700 dark:text-amber-300"
    >
      <Clock class="h-3.5 w-3.5 shrink-0" />
      <span>{{ tr('cacheExpiredNotice') }}</span>
    </div>
    <div
      v-else-if="cacheRestoredText && snapshot.status === 'completed'"
      class="flex items-center gap-2 rounded-2xl border border-emerald-500/20 bg-emerald-500/10 px-4 py-2 text-xs text-emerald-700 dark:text-emerald-300 tabular-nums"
    >
      <Clock class="h-3.5 w-3.5 shrink-0" />
      <span>{{ cacheRestoredText }}</span>
    </div>

    <!-- Primary Hero Metrics: Download & Upload -->
    <div class="grid gap-4 sm:grid-cols-2">
      <!-- Download KPI Card -->
      <div class="glass-subcard relative overflow-hidden p-4 sm:p-5">
        <div class="flex items-center justify-between text-xs font-medium text-slate-500 dark:text-slate-400">
          <span class="flex items-center gap-1.5">
            <ArrowDownCircle class="h-4 w-4 text-sky-500" />
            {{ tr('downloadTitle') }}
          </span>
          <span
            v-if="isDownloadPhase"
            class="inline-flex items-center gap-1 rounded-full bg-sky-500/15 px-2 py-0.5 text-[10px] font-semibold text-sky-600 dark:text-sky-300"
          >
            <span class="h-1.5 w-1.5 animate-ping rounded-full bg-sky-500"></span>
            LIVE
          </span>
          <span
            v-else-if="results.downloadMulti?.scalingRatio"
            class="rounded-full bg-sky-500/10 px-2 py-0.5 text-[10px] font-semibold text-sky-600 dark:text-sky-300 tabular-nums"
          >
            {{ tr('scalingRatio') }} {{ results.downloadMulti.scalingRatio.toFixed(2) }}×
          </span>
        </div>

        <div class="mt-2.5 flex items-baseline gap-2 tabular-nums">
          <span class="glow-text-sky text-4xl font-bold tracking-tight text-sky-500 sm:text-5xl">
            {{ downloadDisplay.value }}
          </span>
          <span class="text-sm font-semibold text-slate-500 dark:text-slate-400">
            {{ downloadDisplay.unit }}
          </span>
        </div>

        <!-- Single vs Multi / Stability Sub-pills -->
        <div class="mt-3 flex flex-wrap items-center gap-2 text-[11px] tabular-nums">
          <span class="rounded-lg bg-slate-900/5 px-2 py-1 text-slate-600 dark:bg-white/10 dark:text-slate-300">
            {{ tr('singleThread') }}:
            <b>{{ results.downloadSingle ? fmtSpeed(results.downloadSingle.sustainedMbps) : '--' }}</b>
          </span>
          <span class="rounded-lg bg-slate-900/5 px-2 py-1 text-slate-600 dark:bg-white/10 dark:text-slate-300">
            {{ tr('multiThread') }}:
            <b>{{ results.downloadMulti ? fmtSpeed(results.downloadMulti.sustainedMbps) : '--' }}</b>
          </span>
          <span
            v-if="results.downloadMulti?.isEndurance && results.downloadMulti?.cvPercent != null"
            class="rounded-lg bg-emerald-500/10 px-2 py-1 text-emerald-700 dark:text-emerald-300"
          >
            {{ tr('stabilityCv') }}: <b>{{ results.downloadMulti.cvPercent.toFixed(1) }}%</b>
          </span>
          <span
            v-else-if="results.downloadMulti?.peakMbps"
            class="rounded-lg bg-sky-500/10 px-2 py-1 text-sky-700 dark:text-sky-300"
          >
            {{ tr('peak') }}: <b>{{ fmtSpeed(results.downloadMulti.peakMbps) }}</b>
          </span>
        </div>
      </div>

      <!-- Upload KPI Card -->
      <div class="glass-subcard relative overflow-hidden p-4 sm:p-5">
        <div class="flex items-center justify-between text-xs font-medium text-slate-500 dark:text-slate-400">
          <span class="flex items-center gap-1.5">
            <ArrowUpCircle class="h-4 w-4 text-orange-500" />
            {{ tr('uploadTitle') }}
          </span>
          <span
            v-if="snapshot.currentPhase === 'upload'"
            class="inline-flex items-center gap-1 rounded-full bg-orange-500/15 px-2 py-0.5 text-[10px] font-semibold text-orange-600 dark:text-orange-300"
          >
            <span class="h-1.5 w-1.5 animate-ping rounded-full bg-orange-500"></span>
            LIVE
          </span>
          <span
            v-else-if="results.upload?.threads"
            class="rounded-full bg-orange-500/10 px-2 py-0.5 text-[10px] font-semibold text-orange-600 dark:text-orange-300 tabular-nums"
          >
            {{ results.upload.threads }} Threads
          </span>
        </div>

        <div class="mt-2.5 flex items-baseline gap-2 tabular-nums">
          <span class="glow-text-sun text-4xl font-bold tracking-tight text-orange-500 sm:text-5xl">
            {{ uploadDisplay.value }}
          </span>
          <span class="text-sm font-semibold text-slate-500 dark:text-slate-400">
            {{ uploadDisplay.unit }}
          </span>
        </div>

        <div class="mt-3 flex flex-wrap items-center gap-2 text-[11px] tabular-nums">
          <span class="rounded-lg bg-slate-900/5 px-2 py-1 text-slate-600 dark:bg-white/10 dark:text-slate-300">
            {{ tr('sustained') }}:
            <b>{{ results.upload ? fmtSpeed(results.upload.sustainedMbps) : '--' }}</b>
          </span>
          <span class="rounded-lg bg-orange-500/10 px-2 py-1 text-orange-700 dark:text-orange-300">
            {{ tr('peak') }}:
            <b>{{ results.upload ? fmtSpeed(results.upload.peakMbps) : '--' }}</b>
          </span>
        </div>
      </div>
    </div>

    <!-- Luminous Real-Time Waveform -->
    <TelemetryChart
      :timeline="snapshot.timeline"
      :status="snapshot.status"
      :lang="lang"
      :ws-active="snapshot.wsActive"
    />

    <!-- Latency & Bufferbloat & TTFB 4-Column Telemetry Strip -->
    <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <!-- Idle Latency -->
      <div class="glass-subcard p-3.5 tabular-nums">
        <div class="flex items-center justify-between text-[11px] text-slate-500 dark:text-slate-400">
          <span>{{ tr('idleLatency') }}</span>
          <Radio class="h-3.5 w-3.5 text-emerald-500" />
        </div>
        <div class="mt-1.5 text-xl font-bold">
          {{ results.idlePing?.avg != null ? fmtMs(results.idlePing.avg) : (snapshot.currentPhase === 'idle_ping' && snapshot.liveRttMs != null ? fmtMs(snapshot.liveRttMs) : '--') }}
          <span class="text-xs font-normal text-slate-400">ms</span>
        </div>
        <div class="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
          {{ tr('jitter') }} {{ results.idlePing ? fmtMs(results.idlePing.jitter) + ' ms' : '--' }} ·
          {{ tr('loss') }} {{ results.idlePing ? results.idlePing.lossPercent.toFixed(0) + '%' : '--' }}
        </div>
      </div>

      <!-- Download Loaded Latency (Bufferbloat) -->
      <div class="glass-subcard p-3.5 tabular-nums">
        <div class="flex items-center justify-between text-[11px] text-slate-500 dark:text-slate-400">
          <span>{{ tr('dlLatency') }}</span>
          <span
            v-if="results.downloadLoadedPing"
            class="rounded-md px-1.5 py-0.5 text-[10px] font-bold"
            :class="gradeBadgeClass(results.downloadLoadedPing.tone)"
          >
            {{ results.downloadLoadedPing.grade }}
          </span>
        </div>
        <div class="mt-1.5 text-xl font-bold text-indigo-500 dark:text-indigo-300">
          {{ results.downloadLoadedPing ? fmtMs(results.downloadLoadedPing.avg) : '--' }}
          <span class="text-xs font-normal text-slate-400">ms</span>
        </div>
        <div class="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
          {{ tr('bufferbloat') }}:
          <b>{{ results.downloadLoadedPing?.deltaMs != null ? '+' + fmtMs(results.downloadLoadedPing.deltaMs) + ' ms' : '--' }}</b>
        </div>
      </div>

      <!-- Upload Loaded Latency (Bufferbloat) -->
      <div class="glass-subcard p-3.5 tabular-nums">
        <div class="flex items-center justify-between text-[11px] text-slate-500 dark:text-slate-400">
          <span>{{ tr('ulLatency') }}</span>
          <span
            v-if="results.uploadLoadedPing"
            class="rounded-md px-1.5 py-0.5 text-[10px] font-bold"
            :class="gradeBadgeClass(results.uploadLoadedPing.tone)"
          >
            {{ results.uploadLoadedPing.grade }}
          </span>
        </div>
        <div class="mt-1.5 text-xl font-bold text-indigo-500 dark:text-indigo-300">
          {{ results.uploadLoadedPing ? fmtMs(results.uploadLoadedPing.avg) : '--' }}
          <span class="text-xs font-normal text-slate-400">ms</span>
        </div>
        <div class="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
          {{ tr('bufferbloat') }}:
          <b>{{ results.uploadLoadedPing?.deltaMs != null ? '+' + fmtMs(results.uploadLoadedPing.deltaMs) + ' ms' : '--' }}</b>
        </div>
      </div>

      <!-- Concurrent TTFB Summary -->
      <div class="glass-subcard p-3.5 tabular-nums">
        <div class="flex items-center justify-between text-[11px] text-slate-500 dark:text-slate-400">
          <span>{{ tr('ttfbSummary') }}</span>
          <Zap class="h-3.5 w-3.5 text-amber-500" />
        </div>
        <div class="mt-1.5 text-xl font-bold">
          {{ results.ttfb ? fmtMs(results.ttfb.p50) : '--' }}
          <span class="text-xs font-normal text-slate-400">ms</span>
        </div>
        <div class="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
          P95: <b>{{ results.ttfb ? fmtMs(results.ttfb.p95) + ' ms' : '--' }}</b>
        </div>
      </div>
    </div>

    <!-- Concurrent TTFB Distribution Panel (shows when samples collected) -->
    <TtfbBreakdownPanel
      :samples="snapshot.ttfbSamples"
      :summary="results.ttfb"
      :lang="lang"
    />

    <!-- Segmented Glass Pipeline Progress Strip -->
    <div class="glass-subcard p-3.5">
      <div class="mb-2 flex items-center justify-between text-xs">
        <span class="font-medium text-slate-700 dark:text-slate-200">
          {{ statusLine }}
        </span>
        <span class="font-semibold text-slate-500 tabular-nums dark:text-slate-400">
          {{ Math.round(snapshot.overallProgress * 100) }}%
        </span>
      </div>

      <div class="grid gap-1.5" :style="{ gridTemplateColumns: `repeat(${activeSteps.length}, minmax(0, 1fr))` }">
        <div
          v-for="(step, idx) in activeSteps"
          :key="step"
          class="flex flex-col gap-1"
        >
          <div class="h-2 overflow-hidden rounded-full bg-slate-900/10 dark:bg-white/10">
            <div
              class="h-full rounded-full transition-all duration-200"
              :class="stepBarClass(step, idx)"
              :style="{ width: stepWidth(step, idx) }"
            ></div>
          </div>
          <span
            class="truncate text-[10px] font-medium"
            :class="
              snapshot.currentPhase === step
                ? 'text-sky-600 dark:text-sky-300'
                : 'text-slate-400 dark:text-slate-500'
            "
          >
            {{ phaseLabel(step) }}
          </span>
        </div>
      </div>
    </div>
  </section>
</template>

<script>
import {
  Play,
  Square,
  ArrowDownCircle,
  ArrowUpCircle,
  Radio,
  Zap,
  AlertTriangle,
  KeyRound,
  Info,
  Clock,
  ShieldCheck
} from 'lucide-vue-next'
import TelemetryChart from './TelemetryChart.vue'
import TtfbBreakdownPanel from './TtfbBreakdownPanel.vue'
import { TEST_MODES } from '../utils/speedEngine.js'
import { RESULT_TTL_MS } from '../utils/resultStorage.js'
import { formatSpeed, formatSpeedText, formatMs } from '../utils/formatters.js'
import { t } from '../utils/i18n.js'

const MODE_OPTIONS = [
  { id: 'standard', labelKey: 'modeStandard', whatKey: 'modeStandardWhat', impactKey: 'modeStandardImpact' },
  { id: 'compare', labelKey: 'modeCompare', whatKey: 'modeCompareWhat', impactKey: 'modeCompareImpact' },
  { id: 'endurance', labelKey: 'modeEndurance', whatKey: 'modeEnduranceWhat', impactKey: 'modeEnduranceImpact' },
  { id: 'ttfb', labelKey: 'modeTtfb', whatKey: 'modeTtfbWhat', impactKey: 'modeTtfbImpact' }
]

const PHASE_LABEL_KEYS = {
  idle_ping: 'phaseIdlePing',
  ttfb: 'phaseTtfb',
  download_single: 'phaseDownloadSingle',
  download_multi: 'phaseDownloadMulti',
  download_endurance: 'phaseDownloadEndurance',
  upload: 'phaseUpload'
}

export default {
  name: 'SpeedHeroCard',
  components: {
    Play,
    Square,
    ArrowDownCircle,
    ArrowUpCircle,
    Radio,
    Zap,
    AlertTriangle,
    KeyRound,
    Info,
    Clock,
    ShieldCheck,
    TelemetryChart,
    TtfbBreakdownPanel
  },
  props: {
    snapshot: { type: Object, required: true },
    mode: { type: String, default: 'standard' },
    lang: { type: String, default: 'zh' },
    security: { type: Object, default: null },
    token: { type: String, default: '' },
    cacheMeta: { type: Object, default: null },
    validModes: { type: Object, default: () => ({}) },
    nowTs: { type: Number, default: () => Date.now() }
  },
  emits: ['select-mode', 'start', 'stop', 'update:token'],
  data() {
    return {
      modeOptions: MODE_OPTIONS,
      activeTooltip: null,
      hoveredTooltip: null,
      turnstileToken: '',
      turnstileWidgetId: null
    }
  },
  watch: {
    'security.turnstile_site_key': {
      immediate: true,
      handler(siteKey) {
        if (siteKey && this.security?.turnstile_enabled) {
          this.$nextTick(() => this.initTurnstile())
        }
      }
    },
    'snapshot.status'(nextStatus, prevStatus) {
      if (prevStatus === 'running' && nextStatus !== 'running') {
        this.resetTurnstile()
      }
    }
  },
  mounted() {
    document.addEventListener('click', this.onDocClick)
  },
  beforeUnmount() {
    document.removeEventListener('click', this.onDocClick)
  },
  computed: {
    isRunning() {
      return this.snapshot.status === 'running'
    },
    speedtestEnabled() {
      return this.security?.enable_speedtest !== false
    },
    turnstileRequired() {
      return Boolean(this.security?.turnstile_enabled && this.security?.turnstile_site_key)
    },
    results() {
      return this.snapshot.results || {}
    },
    activeSteps() {
      return (TEST_MODES[this.mode] || TEST_MODES.standard).steps
    },
    isDownloadPhase() {
      return (
        this.snapshot.currentPhase === 'download_single' ||
        this.snapshot.currentPhase === 'download_multi' ||
        this.snapshot.currentPhase === 'download_endurance'
      )
    },
    downloadDisplay() {
      if (this.isDownloadPhase) {
        return formatSpeed(this.snapshot.liveMbps)
      }
      const val =
        this.results.downloadMulti?.sustainedMbps ??
        this.results.downloadSingle?.sustainedMbps ??
        0
      return formatSpeed(val)
    },
    uploadDisplay() {
      if (this.snapshot.currentPhase === 'upload') {
        return formatSpeed(this.snapshot.liveMbps)
      }
      return formatSpeed(this.results.upload?.sustainedMbps ?? 0)
    },
    showTokenInput() {
      return Boolean(this.security?.private_token_only || this.token)
    },
    needsTokenNotice() {
      return Boolean(this.security?.private_token_only && !this.security?.token_valid && !this.token)
    },
    statusLine() {
      if (this.snapshot.status === 'running' && this.snapshot.currentPhase) {
        return `${this.tr('testingHint')} · ${this.phaseLabel(this.snapshot.currentPhase)}`
      }
      if (this.snapshot.status === 'completed') return this.tr('completedHint')
      if (this.snapshot.status === 'aborted') return this.tr('abortedHint')
      return this.tr('readyHint')
    },
    cacheRestoredText() {
      if (!this.cacheMeta?.savedAt) return ''
      const elapsedMs = Math.max(0, this.nowTs - this.cacheMeta.savedAt)
      const remainMs = Math.max(0, RESULT_TTL_MS - elapsedMs)
      const elapsedMin = Math.floor(elapsedMs / 60000)
      const remainMin = Math.max(1, Math.ceil(remainMs / 60000))
      const agoPart = elapsedMin < 1
        ? this.tr('cacheJustNow')
        : `${elapsedMin} ${this.tr('cacheMinutesAgo')}`
      return `${this.tr('cacheRestoredPrefix')} ${agoPart} · ${this.tr('cacheValidRemain')} ${remainMin} ${this.tr('cacheMinutesUnit')}`
    }
  },
  methods: {
    tr(key) {
      return t(this.lang, key)
    },
    onSelectMode(id) {
      this.activeTooltip = null
      this.hoveredTooltip = null
      this.$emit('select-mode', id)
    },
    onStartClick() {
      this.$emit('start', this.turnstileToken)
    },
    initTurnstile() {
      if (!this.turnstileRequired || !this.$refs.turnstileMount) return
      const renderWidget = () => {
        if (!window.turnstile || !this.$refs.turnstileMount) return
        if (this.turnstileWidgetId !== null) return
        const isDark = document.documentElement.classList.contains('dark')
        this.turnstileWidgetId = window.turnstile.render(this.$refs.turnstileMount, {
          sitekey: this.security.turnstile_site_key,
          action: 'speedtest',
          theme: isDark ? 'dark' : 'light',
          callback: (tok) => {
            this.turnstileToken = tok || ''
          },
          'expired-callback': () => {
            this.turnstileToken = ''
          },
          'error-callback': () => {
            this.turnstileToken = ''
          }
        })
      }

      if (window.turnstile) {
        renderWidget()
        return
      }
      if (!document.querySelector('script[data-sun-turnstile="1"]')) {
        const s = document.createElement('script')
        s.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
        s.async = true
        s.defer = true
        s.dataset.sunTurnstile = '1'
        s.onload = () => renderWidget()
        document.head.appendChild(s)
      }
    },
    resetTurnstile() {
      this.turnstileToken = ''
      if (window.turnstile && this.turnstileWidgetId !== null) {
        try {
          window.turnstile.reset(this.turnstileWidgetId)
        } catch {}
      }
    },
    toggleTooltip(id) {
      this.activeTooltip = this.activeTooltip === id ? null : id
    },
    onDocClick() {
      this.activeTooltip = null
      this.hoveredTooltip = null
    },
    fmtSpeed(v) {
      return formatSpeedText(v)
    },
    fmtMs(v) {
      return formatMs(v, 1)
    },
    phaseLabel(step) {
      return this.tr(PHASE_LABEL_KEYS[step] || step)
    },
    stepWidth(step, idx) {
      if (this.snapshot.status === 'completed') return '100%'
      const curIdx = this.activeSteps.indexOf(this.snapshot.currentPhase)
      if (curIdx < 0) return '0%'
      if (idx < curIdx) return '100%'
      if (idx === curIdx) return `${Math.round(this.snapshot.phaseProgress * 100)}%`
      return '0%'
    },
    stepBarClass(step, idx) {
      const curIdx = this.activeSteps.indexOf(this.snapshot.currentPhase)
      if (this.snapshot.status === 'completed' || (curIdx >= 0 && idx < curIdx)) {
        return 'bg-gradient-to-r from-emerald-400 to-sky-400'
      }
      if (step === 'upload') {
        return 'bg-gradient-to-r from-orange-400 to-amber-400'
      }
      return 'bg-gradient-to-r from-sky-400 to-indigo-400'
    },
    gradeBadgeClass(tone) {
      if (tone === 'emerald') return 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-300'
      if (tone === 'sky') return 'bg-sky-500/15 text-sky-600 dark:text-sky-300'
      if (tone === 'amber') return 'bg-amber-500/15 text-amber-600 dark:text-amber-300'
      if (tone === 'rose') return 'bg-rose-500/15 text-rose-600 dark:text-rose-300'
      return 'bg-slate-500/15 text-slate-600 dark:text-slate-300'
    }
  }
}
</script>
