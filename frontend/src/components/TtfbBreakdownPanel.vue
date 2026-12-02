<template>
  <div v-if="samples && samples.length > 0" class="glass-subcard p-4">
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
      <div>
        <div class="flex items-center gap-2 text-xs font-semibold text-slate-700 dark:text-slate-200">
          <Zap class="h-3.5 w-3.5 text-amber-500" />
          <span>{{ tr('ttfbPanelTitle') }}</span>
        </div>
        <p class="mt-0.5 text-[11px] text-slate-500 dark:text-slate-400">{{ tr('ttfbPanelDesc') }}</p>
      </div>

      <div v-if="summary" class="flex flex-wrap items-center gap-3 text-[11px] tabular-nums">
        <span class="rounded-full bg-slate-900/5 px-2.5 py-0.5 dark:bg-white/10">
          {{ tr('ttfbSamples') }}: <b>{{ summary.count }}</b>
        </span>
        <span class="text-emerald-600 dark:text-emerald-400">
          {{ tr('ttfbMin') }}: <b>{{ fmtMs(summary.min) }} ms</b>
        </span>
        <span class="text-sky-600 dark:text-sky-400">
          {{ tr('ttfbP50') }}: <b>{{ fmtMs(summary.p50) }} ms</b>
        </span>
        <span class="text-orange-600 dark:text-orange-400">
          {{ tr('ttfbP95') }}: <b>{{ fmtMs(summary.p95) }} ms</b>
        </span>
      </div>
    </div>

    <!-- Concurrent TTFB Bar Micro-Chart -->
    <div class="flex h-16 items-end gap-1.5 pt-2">
      <div
        v-for="sample in samples"
        :key="sample.id"
        class="group relative flex h-full flex-1 flex-col justify-end"
      >
        <div
          class="w-full rounded-t-md transition-all duration-300"
          :class="barClass(sample.ttfbMs)"
          :style="{ height: barHeight(sample.ttfbMs) }"
        ></div>

        <!-- Hover micro-tooltip -->
        <div
          class="glass-pill pointer-events-none absolute -top-9 left-1/2 z-20 hidden -translate-x-1/2 whitespace-nowrap rounded-lg px-2 py-1 text-[10px] font-medium tabular-nums shadow-md group-hover:block"
        >
          #{{ sample.id }} ({{ sample.label }}) · {{ fmtMs(sample.ttfbMs) }} ms
        </div>
      </div>
    </div>
  </div>
</template>

<script>
import { Zap } from 'lucide-vue-next'
import { formatMs } from '../utils/formatters.js'
import { t } from '../utils/i18n.js'

export default {
  name: 'TtfbBreakdownPanel',
  components: { Zap },
  props: {
    samples: { type: Array, default: () => [] },
    summary: { type: Object, default: null },
    lang: { type: String, default: 'zh' }
  },
  computed: {
    maxTtfb() {
      if (!this.samples.length) return 50
      return Math.max(...this.samples.map((s) => s.ttfbMs), 10)
    }
  },
  methods: {
    tr(key) {
      return t(this.lang, key)
    },
    fmtMs(v) {
      return formatMs(v, 1)
    },
    barHeight(val) {
      const pct = Math.max(12, Math.min(100, (val / this.maxTtfb) * 100))
      return `${pct.toFixed(0)}%`
    },
    barClass(val) {
      const p95 = this.summary?.p95
      if (p95 != null && val >= p95) {
        return 'bg-gradient-to-t from-orange-500/80 to-amber-400/90'
      }
      return 'bg-gradient-to-t from-sky-500/75 to-cyan-300/90'
    }
  }
}
</script>
