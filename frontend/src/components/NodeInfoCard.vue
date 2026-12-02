<template>
  <aside class="glass-card flex flex-col gap-4 p-5 sm:p-6">
    <!-- Title -->
    <div class="flex items-center justify-between">
      <div class="flex items-center gap-2 text-sm font-semibold">
        <Server class="h-4 w-4 text-orange-500" />
        <span>{{ tr('nodeCardTitle') }}</span>
      </div>
      <span
        v-if="info?.visitor"
        class="rounded-full bg-sky-500/10 px-2.5 py-0.5 text-[11px] font-semibold text-sky-600 dark:text-sky-300"
      >
        {{ info.visitor.ip_version }} · {{ info.visitor.protocol }}
      </span>
    </div>

    <!-- Lightweight Luminous Connection Arc Map -->
    <div class="glass-subcard relative overflow-hidden p-4">
      <svg viewBox="0 0 320 108" class="h-24 w-full">
        <defs>
          <linearGradient id="arcGrad" x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" stop-color="#38bdf8" />
            <stop offset="50%" stop-color="#818cf8" />
            <stop offset="100%" stop-color="#fb923c" />
          </linearGradient>
        </defs>

        <!-- Decorative Dot Matrix Grid -->
        <g fill="currentColor" opacity="0.12">
          <circle v-for="dot in bgDots" :key="dot.k" :cx="dot.x" :cy="dot.y" r="1.2" />
        </g>

        <!-- Luminous Bezier Link -->
        <path
          d="M 46 66 Q 160 12 274 66"
          fill="none"
          stroke="url(#arcGrad)"
          stroke-width="2"
          stroke-dasharray="5 4"
          opacity="0.75"
        />

        <!-- Animated Light Pulse Travelling Along Arc -->
        <circle v-if="isRunning" r="3.5" fill="#fb923c">
          <animateMotion dur="1.6s" repeatCount="indefinite" path="M 46 66 Q 160 12 274 66" />
        </circle>

        <!-- Visitor Endpoint -->
        <circle cx="46" cy="66" r="10" fill="#38bdf8" opacity="0.18" />
        <circle cx="46" cy="66" r="4.5" fill="#38bdf8" stroke="#ffffff" stroke-width="1.5" />

        <!-- VPS Node Endpoint -->
        <circle cx="274" cy="66" r="10" fill="#fb923c" opacity="0.18" />
        <circle cx="274" cy="66" r="4.5" fill="#fb923c" stroke="#ffffff" stroke-width="1.5" />

        <!-- Labels -->
        <text x="46" y="92" text-anchor="middle" class="fill-slate-500 text-[10px] font-medium dark:fill-slate-400">
          {{ tr('visitorLabel') }}
        </text>
        <text x="274" y="92" text-anchor="middle" class="fill-slate-500 text-[10px] font-medium dark:fill-slate-400">
          {{ tr('serverLabel') }}
        </text>
      </svg>
    </div>

    <!-- Node & Visitor Metadata -->
    <div v-if="info" class="grid grid-cols-1 gap-2.5 text-xs">
      <div class="glass-subcard flex items-center justify-between px-3.5 py-2.5">
        <span class="text-slate-500 dark:text-slate-400">{{ tr('visitorIp') }}</span>
        <span class="font-semibold tabular-nums">{{ info.visitor.ip }}</span>
      </div>

      <div
        v-if="info.node.public_ip"
        class="glass-subcard flex items-center justify-between gap-2 px-3.5 py-2.5"
      >
        <span class="text-slate-500 dark:text-slate-400">{{ tr('nodePublicIp') }}</span>
        <span class="font-semibold tabular-nums">
          {{ info.node.public_ip }}
          <span
            v-if="info.node.asn"
            class="ml-1 rounded bg-slate-900/5 px-1.5 py-0.5 text-[10px] font-medium text-slate-500 dark:bg-white/10 dark:text-slate-400"
          >
            {{ info.node.asn }}
          </span>
        </span>
      </div>

      <div class="glass-subcard relative flex items-center justify-between gap-2 px-3.5 py-2.5">
        <div class="relative flex shrink-0 items-center gap-1 text-slate-500 dark:text-slate-400">
          <span>{{ tr('nodeLocation') }}</span>
          <button
            type="button"
            @mouseenter="hoveredInferred = true"
            @mouseleave="hoveredInferred = false"
            @focus="hoveredInferred = true"
            @blur="hoveredInferred = false"
            @click.stop="showInferredTip = !showInferredTip"
            class="inline-flex h-4 w-4 cursor-pointer items-center justify-center rounded-full text-slate-400 transition hover:bg-slate-900/10 hover:text-slate-700 dark:hover:bg-white/15 dark:hover:text-slate-200"
            :aria-label="tr('nodeInferredTitle')"
          >
            <Info class="h-3.5 w-3.5" />
          </button>

          <!-- Inferred Disclaimer Tooltip -->
          <div
            class="pointer-events-none absolute bottom-full left-0 z-30 mb-2 w-72 rounded-2xl border border-slate-200/90 bg-white/95 p-3.5 text-left text-[11px] leading-relaxed text-slate-700 shadow-xl backdrop-blur-xl transition-all duration-150 dark:border-white/15 dark:bg-slate-900/95 dark:text-slate-200"
            :class="
              hoveredInferred || showInferredTip
                ? 'visible translate-y-0 opacity-100'
                : 'invisible translate-y-1 opacity-0'
            "
          >
            <div class="mb-1 flex items-center justify-between gap-2 text-xs font-semibold text-slate-900 dark:text-white">
              <span class="flex items-center gap-1.5">
                <Info class="h-3.5 w-3.5 text-amber-500" />
                {{ tr('nodeInferredTitle') }}
              </span>
              <span
                v-if="info.node.inferred"
                class="rounded-full bg-amber-500/15 px-2 py-0.5 text-[10px] font-medium text-amber-700 dark:text-amber-300"
              >
                {{ tr('nodeInferredBadge') }}
              </span>
            </div>
            <p>{{ tr('nodeInferredTooltip') }}</p>
            <div
              v-if="info.node.sources?.length"
              class="mt-2 border-t border-slate-900/5 pt-1.5 text-[10px] text-slate-500 dark:border-white/10 dark:text-slate-400"
            >
              {{ tr('nodeInferredSources') }}: {{ info.node.sources.join(' · ') }}
            </div>
          </div>
        </div>

        <div class="flex min-w-0 items-center gap-1.5 text-right font-semibold">
          <span v-if="info.node.country_code" class="shrink-0">{{ flag(info.node.country_code) }}</span>
          <span class="truncate" :title="locationFullText">{{ locationFullText }}</span>
        </div>
      </div>
      <div v-if="info.security?.enable_speedtest !== false" class="glass-subcard px-3.5 py-2.5">
        <div class="flex items-center justify-between">
          <span class="text-slate-500 dark:text-slate-400">{{ tr('dailyQuota') }}</span>
          <span class="font-semibold tabular-nums">
            {{ fmtBytes(info.quota.daily_used_bytes) }} /
            {{ info.quota.daily_limit_bytes > 0 ? fmtBytes(info.quota.daily_limit_bytes) : '∞' }}
          </span>
        </div>
        <div
          v-if="info.quota.daily_limit_bytes > 0"
          class="mt-2 h-1.5 overflow-hidden rounded-full bg-slate-900/10 dark:bg-white/10"
        >
          <div
            class="h-full rounded-full bg-gradient-to-r from-sky-400 to-orange-400 transition-all duration-300"
            :style="{ width: quotaPct + '%' }"
          ></div>
        </div>
        <div
          v-if="info.quota.monthly_limit_bytes > 0"
          class="mt-2.5 flex items-center justify-between border-t border-slate-900/5 pt-2 text-[11px] dark:border-white/10"
        >
          <span class="text-slate-500 dark:text-slate-400">{{ tr('monthlyQuota') }}</span>
          <span class="font-semibold tabular-nums">
            {{ fmtBytes(info.quota.monthly_used_bytes) }} / {{ fmtBytes(info.quota.monthly_limit_bytes) }}
          </span>
        </div>
      </div>
    </div>

    <div v-else class="glass-subcard p-4 text-xs text-rose-500">
      {{ errorMsg || tr('backendConnecting') }}
    </div>

    <!-- Live VPS Vitals Grid -->
    <div v-if="vitals" class="space-y-2.5">
      <div class="flex items-center gap-2 text-xs font-semibold text-slate-700 dark:text-slate-200">
        <Activity class="h-3.5 w-3.5 text-sky-500" />
        <span>{{ tr('vitalsTitle') }}</span>
      </div>

      <div class="grid grid-cols-2 gap-2.5 text-xs tabular-nums">
        <div class="glass-subcard p-3">
          <div class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('cpuSteal') }}</div>
          <div class="mt-1 text-base font-bold">
            {{ vitals.cpu_percent }}%
            <span class="text-[11px] font-normal text-slate-400">({{ vitals.cpu_steal }}%)</span>
          </div>
        </div>
        <div class="glass-subcard p-3">
          <div class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('load1') }}</div>
          <div class="mt-1 text-base font-bold">{{ vitals.load1 }}</div>
        </div>
        <div class="glass-subcard p-3">
          <div class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('netRx') }}</div>
          <div class="mt-1 text-base font-bold text-sky-500">
            {{ vitals.net_rx_mbps }} <span class="text-[11px] font-normal">Mbps</span>
          </div>
        </div>
        <div class="glass-subcard p-3">
          <div class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('netTx') }}</div>
          <div class="mt-1 text-base font-bold text-orange-500">
            {{ vitals.net_tx_mbps }} <span class="text-[11px] font-normal">Mbps</span>
          </div>
        </div>
      </div>
    </div>
  </aside>
</template>

<script>
import { Server, Activity, Info } from 'lucide-vue-next'
import { formatBytes } from '../utils/formatters.js'
import { countryCodeToFlag } from '../utils/traceClient.js'
import { t } from '../utils/i18n.js'

const BG_DOTS = (() => {
  const dots = []
  for (let x = 20; x <= 300; x += 28) {
    for (let y = 16; y <= 84; y += 22) {
      dots.push({ x, y, k: `${x}_${y}` })
    }
  }
  return dots
})()

export default {
  name: 'NodeInfoCard',
  components: {
    Server,
    Activity,
    Info
  },
  props: {
    info: { type: Object, default: null },
    vitals: { type: Object, default: null },
    errorMsg: { type: String, default: '' },
    lang: { type: String, default: 'zh' },
    isRunning: { type: Boolean, default: false }
  },
  data() {
    return {
      bgDots: BG_DOTS,
      showInferredTip: false,
      hoveredInferred: false
    }
  },
  mounted() {
    document.addEventListener('click', this.onDocClick)
  },
  beforeUnmount() {
    document.removeEventListener('click', this.onDocClick)
  },
  computed: {
    locationFullText() {
      const node = this.info?.node
      if (!node) return '--'
      const loc = this.lang === 'en'
        ? (node.location_en || node.location)
        : (node.location_zh || node.location)
      const parts = []
      if (loc) parts.push(loc)
      if (node.provider) parts.push(node.provider)
      return parts.join(' · ') || '--'
    },
    quotaPct() {
      if (!this.info?.quota?.daily_limit_bytes) return 0
      return Math.min(
        100,
        Math.round((this.info.quota.daily_used_bytes / this.info.quota.daily_limit_bytes) * 100)
      )
    }
  },
  methods: {
    tr(key) {
      return t(this.lang, key)
    },
    flag(code) {
      return countryCodeToFlag(code)
    },
    fmtBytes(b) {
      return formatBytes(b)
    },
    onDocClick() {
      this.showInferredTip = false
      this.hoveredInferred = false
    }
  }
}
</script>
