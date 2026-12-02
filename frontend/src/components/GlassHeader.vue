<template>
  <header class="glass-card flex flex-wrap items-center justify-between gap-4 px-5 py-2">
    <!-- Brand -->
    <div class="flex items-center gap-3.5">
      <div class="relative flex h-10 w-10 items-center justify-center rounded-2xl bg-gradient-to-br from-orange-400 via-amber-500 to-orange-600 text-white shadow-lg shadow-orange-500/30">
        <Sun class="h-5 w-5" />
        <span
          v-if="isRunning"
          class="animate-pulse-ring absolute inset-0 rounded-2xl border-2 border-orange-400/70"
        ></span>
      </div>
      <div>
        <div class="flex items-center gap-2">
          <h1 class="text-lg font-semibold tracking-tight">Sun Looking Glass</h1>
          <span
            v-if="node?.name"
            class="hidden rounded-full bg-slate-900/5 px-2 py-0.5 text-[11px] font-medium text-slate-600 dark:bg-white/10 dark:text-slate-300 sm:inline-block"
          >
            {{ node.name }}
          </span>
        </div>
        <p class="text-xs text-slate-500 dark:text-slate-400">{{ tr('subtitle') }}</p>
      </div>
    </div>

    <!-- Right Telemetry Pills & Controls -->
    <div class="flex flex-wrap items-center gap-2.5">
      <!-- Live VPS Vitals Pill -->
      <div
        v-if="vitals"
        class="glass-pill hidden items-center gap-2.5 rounded-full px-3.5 py-1.5 text-xs font-medium lg:flex tabular-nums"
      >
        <span class="flex items-center gap-1.5">
          <span class="h-2 w-2 animate-pulse rounded-full bg-emerald-500"></span>
          <span class="text-slate-500 dark:text-slate-400">{{ tr('cpu') }}</span>
          <span class="font-semibold">{{ vitals.cpu_percent }}%</span>
          <span v-if="vitals.cpu_steal > 0" class="text-[11px] text-amber-500">
            (Steal {{ vitals.cpu_steal }}%)
          </span>
        </span>
        <span class="text-slate-300 dark:text-slate-600">|</span>
        <span>
          <span class="text-slate-500 dark:text-slate-400">{{ tr('mem') }}</span>
          <span class="ml-1 font-semibold">{{ vitals.mem_percent }}%</span>
        </span>
        <span class="text-slate-300 dark:text-slate-600">|</span>
        <span>
          <span class="text-slate-500 dark:text-slate-400">{{ tr('tx') }}</span>
          <span class="ml-1 font-semibold text-orange-500">{{ vitals.net_tx_mbps }} Mbps</span>
        </span>
      </div>

      <!-- Daily Quota Remaining Pill (or Safe Routing Mode Pill when speedtest disabled) -->
      <div
        v-if="!speedtestEnabled"
        class="glass-pill hidden items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-semibold text-emerald-600 sm:flex dark:text-emerald-300"
      >
        <ShieldCheck class="h-3.5 w-3.5" />
        <span>{{ tr('safeModePill') }}</span>
      </div>
      <div
        v-else-if="quota"
        class="glass-pill hidden items-center gap-2 rounded-full px-3 py-1.5 text-xs font-medium sm:flex tabular-nums"
      >
        <Gauge class="h-3.5 w-3.5" :class="quotaToneClass" />
        <span class="text-slate-500 dark:text-slate-400">{{ tr('quotaRemaining') }}:</span>
        <span class="font-semibold" :class="quotaToneClass">{{ remainingQuotaText }}</span>
      </div>

      <!-- Language Toggle -->
      <button
        @click="$emit('toggle-lang')"
        class="glass-pill flex h-9 cursor-pointer items-center gap-1.5 rounded-full px-3 text-xs font-semibold text-slate-700 transition hover:scale-105 dark:text-slate-200"
        :title="tr('toggleLang')"
      >
        <Languages class="h-3.5 w-3.5 text-sky-500" />
        <span>{{ lang === 'zh' ? 'EN' : '中文' }}</span>
      </button>

      <!-- Theme Toggle -->
      <button
        @click="$emit('toggle-theme')"
        class="glass-pill flex h-9 w-9 cursor-pointer items-center justify-center rounded-full transition hover:scale-105"
        :title="tr('toggleTheme')"
      >
        <Moon v-if="!isDark" class="h-4 w-4 text-slate-700" />
        <Sun v-else class="h-4 w-4 text-amber-300" />
      </button>
    </div>
  </header>
</template>

<script>
import { Sun, Moon, Gauge, Languages, ShieldCheck } from 'lucide-vue-next'
import { formatBytes } from '../utils/formatters.js'
import { t } from '../utils/i18n.js'

export default {
  name: 'GlassHeader',
  components: {
    Sun,
    Moon,
    Gauge,
    Languages,
    ShieldCheck
  },
  props: {
    vitals: { type: Object, default: null },
    quota: { type: Object, default: null },
    node: { type: Object, default: null },
    isDark: { type: Boolean, default: false },
    lang: { type: String, default: 'zh' },
    isRunning: { type: Boolean, default: false },
    speedtestEnabled: { type: Boolean, default: true }
  },
  emits: ['toggle-theme', 'toggle-lang'],
  computed: {
    remainingQuotaText() {
      if (!this.quota) return '--'
      if (!this.quota.daily_limit_bytes || this.quota.daily_limit_bytes <= 0) {
        return this.tr('quotaUnlimited')
      }
      const left = Math.max(0, this.quota.daily_limit_bytes - this.quota.daily_used_bytes)
      return formatBytes(left)
    },
    quotaToneClass() {
      if (!this.quota || !this.quota.daily_limit_bytes) return 'text-emerald-600 dark:text-emerald-400'
      const ratio = this.quota.daily_used_bytes / this.quota.daily_limit_bytes
      if (ratio >= 0.9) return 'text-rose-500'
      if (ratio >= 0.75) return 'text-amber-500'
      return 'text-emerald-600 dark:text-emerald-400'
    }
  },
  methods: {
    tr(key) {
      return t(this.lang, key)
    }
  }
}
</script>
