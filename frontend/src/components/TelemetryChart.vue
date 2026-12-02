<template>
  <div class="glass-subcard relative overflow-hidden p-4">
    <!-- Chart Header -->
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2 text-xs font-semibold text-slate-700 dark:text-slate-200">
        <Activity class="h-3.5 w-3.5 text-sky-500" />
        <span>{{ tr('chartTitle') }}</span>
        <span
          v-if="wsActive"
          class="inline-flex items-center gap-1 rounded-full bg-indigo-500/10 px-2 py-0.5 text-[10px] font-medium text-indigo-600 dark:bg-indigo-400/15 dark:text-indigo-300"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-indigo-500"></span>
          {{ tr('wsProtected') }}
        </span>
      </div>

      <!-- Legend -->
      <div class="flex items-center gap-3 text-[11px] text-slate-500 dark:text-slate-400">
        <span class="flex items-center gap-1.5">
          <span class="h-2 w-2 rounded-full bg-sky-400 shadow-[0_0_8px_rgba(56,189,248,0.8)]"></span>
          {{ tr('downloadTitle').split(' ')[0] }}
        </span>
        <span class="flex items-center gap-1.5">
          <span class="h-2 w-2 rounded-full bg-orange-400 shadow-[0_0_8px_rgba(251,146,60,0.8)]"></span>
          {{ tr('uploadTitle').split(' ')[0] }}
        </span>
        <span class="flex items-center gap-1.5">
          <span class="h-0.5 w-3 border-t-2 border-dashed border-indigo-400"></span>
          {{ tr('chartLoadedRtt') }}
        </span>
      </div>
    </div>

    <!-- SVG Waveform Canvas -->
    <div
      ref="chartBox"
      class="relative h-48 w-full select-none sm:h-52"
      @mousemove="onMouseMove"
      @mouseleave="hoverIndex = null"
    >
      <svg
        v-if="timeline.length >= 2"
        :viewBox="`0 0 ${width} ${height}`"
        preserveAspectRatio="none"
        class="h-full w-full overflow-visible"
      >
        <defs>
          <linearGradient id="dlAreaGrad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="#38bdf8" stop-opacity="0.34" />
            <stop offset="100%" stop-color="#38bdf8" stop-opacity="0.01" />
          </linearGradient>
          <linearGradient id="ulAreaGrad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="#fb923c" stop-opacity="0.34" />
            <stop offset="100%" stop-color="#fb923c" stop-opacity="0.01" />
          </linearGradient>
          <filter id="glowSky" x="-20%" y="-20%" width="140%" height="140%">
            <feGaussianBlur stdDeviation="3" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
          <filter id="glowSun" x="-20%" y="-20%" width="140%" height="140%">
            <feGaussianBlur stdDeviation="3" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
        </defs>

        <!-- Horizontal Grid Lines -->
        <g v-for="(tick, idx) in yTicks" :key="'grid-' + idx">
          <line
            :x1="padLeft"
            :x2="width - padRight"
            :y1="tick.y"
            :y2="tick.y"
            stroke="currentColor"
            stroke-opacity="0.08"
            stroke-dasharray="4 4"
          />
          <text
            :x="padLeft - 6"
            :y="tick.y + 3"
            text-anchor="end"
            class="fill-slate-400 text-[10px] tabular-nums dark:fill-slate-500"
          >
            {{ tick.label }}
          </text>
        </g>

        <!-- Right Y-Axis Labels for RTT -->
        <g v-if="hasRttData">
          <text
            v-for="(tick, idx) in rttTicks"
            :key="'rtt-' + idx"
            :x="width - padRight + 6"
            :y="tick.y + 3"
            text-anchor="start"
            class="fill-indigo-400/80 text-[10px] tabular-nums"
          >
            {{ tick.label }}
          </text>
        </g>

        <!-- Download Area & Glowing Line -->
        <path
          v-if="dlAreaPath"
          :d="dlAreaPath"
          fill="url(#dlAreaGrad)"
        />
        <path
          v-if="dlLinePath"
          :d="dlLinePath"
          fill="none"
          stroke="#38bdf8"
          stroke-width="2.5"
          stroke-linecap="round"
          stroke-linejoin="round"
          filter="url(#glowSky)"
        />

        <!-- Upload Area & Glowing Line -->
        <path
          v-if="ulAreaPath"
          :d="ulAreaPath"
          fill="url(#ulAreaGrad)"
        />
        <path
          v-if="ulLinePath"
          :d="ulLinePath"
          fill="none"
          stroke="#fb923c"
          stroke-width="2.5"
          stroke-linecap="round"
          stroke-linejoin="round"
          filter="url(#glowSun)"
        />

        <!-- Loaded WS Latency Overlay Line -->
        <path
          v-if="rttLinePath"
          :d="rttLinePath"
          fill="none"
          stroke="#818cf8"
          stroke-width="1.75"
          stroke-dasharray="5 4"
          stroke-linecap="round"
          opacity="0.9"
        />

        <!-- Active Pulsing Head Dot -->
        <g v-if="status === 'running' && lastPoint">
          <circle
            :cx="lastPoint.x"
            :cy="lastPoint.y"
            r="7"
            :fill="lastPoint.isUpload ? '#fb923c' : '#38bdf8'"
            opacity="0.25"
          >
            <animate attributeName="r" values="4;10;4" dur="1.4s" repeatCount="indefinite" />
            <animate attributeName="opacity" values="0.45;0.05;0.45" dur="1.4s" repeatCount="indefinite" />
          </circle>
          <circle
            :cx="lastPoint.x"
            :cy="lastPoint.y"
            r="3.8"
            :fill="lastPoint.isUpload ? '#fb923c' : '#38bdf8'"
            stroke="#ffffff"
            stroke-width="1.5"
          />
        </g>

        <!-- Hover Crosshair -->
        <g v-if="hoveredPoint">
          <line
            :x1="hoveredPoint.x"
            :x2="hoveredPoint.x"
            :y1="padTop"
            :y2="height - padBottom"
            stroke="currentColor"
            stroke-opacity="0.22"
            stroke-dasharray="3 3"
          />
          <circle
            :cx="hoveredPoint.x"
            :cy="hoveredPoint.y"
            r="4.5"
            :fill="hoveredPoint.isUpload ? '#fb923c' : '#38bdf8'"
            stroke="#ffffff"
            stroke-width="1.5"
          />
        </g>
      </svg>

      <!-- Empty State Overlay -->
      <div
        v-else
        class="flex h-full flex-col items-center justify-center gap-2 text-center text-xs text-slate-400 dark:text-slate-500"
      >
        <div class="flex h-10 w-10 items-center justify-center rounded-2xl bg-sky-500/10 text-sky-500">
          <Waves class="h-5 w-5" />
        </div>
        <p class="max-w-sm px-4 leading-relaxed">{{ tr('chartEmpty') }}</p>
      </div>

      <!-- Hover Tooltip -->
      <div
        v-if="hoveredSample"
        class="glass-pill pointer-events-none absolute top-2 z-10 rounded-xl px-3 py-1.5 text-[11px] tabular-nums shadow-lg"
        :style="tooltipStyle"
      >
        <div class="font-semibold" :class="hoveredSample.phase === 'upload' ? 'text-orange-500' : 'text-sky-500'">
          {{ hoveredSample.mbps.toFixed(1) }} Mbps
          <span class="ml-1 text-[10px] font-normal text-slate-400">
            ({{ hoveredSample.phase === 'upload' ? 'UL' : 'DL' }})
          </span>
        </div>
        <div v-if="hoveredSample.rtt != null" class="text-indigo-500 dark:text-indigo-300">
          WS RTT: {{ hoveredSample.rtt.toFixed(1) }} ms
        </div>
      </div>
    </div>
  </div>
</template>

<script>
import { Activity, Waves } from 'lucide-vue-next'
import { t } from '../utils/i18n.js'

function buildSmoothPath(points) {
  if (!points || points.length === 0) return ''
  if (points.length === 1) return `M ${points[0].x.toFixed(1)} ${points[0].y.toFixed(1)}`
  if (points.length === 2) {
    return `M ${points[0].x.toFixed(1)} ${points[0].y.toFixed(1)} L ${points[1].x.toFixed(1)} ${points[1].y.toFixed(1)}`
  }
  let d = `M ${points[0].x.toFixed(1)} ${points[0].y.toFixed(1)}`
  for (let i = 0; i < points.length - 1; i++) {
    const p0 = points[i === 0 ? i : i - 1]
    const p1 = points[i]
    const p2 = points[i + 1]
    const p3 = points[i + 2 < points.length ? i + 2 : i + 1]

    const cp1x = p1.x + (p2.x - p0.x) / 6
    const cp1y = p1.y + (p2.y - p0.y) / 6
    const cp2x = p2.x - (p3.x - p1.x) / 6
    const cp2y = p2.y - (p3.y - p1.y) / 6
    d += ` C ${cp1x.toFixed(1)} ${cp1y.toFixed(1)}, ${cp2x.toFixed(1)} ${cp2y.toFixed(1)}, ${p2.x.toFixed(1)} ${p2.y.toFixed(1)}`
  }
  return d
}

export default {
  name: 'TelemetryChart',
  components: {
    Activity,
    Waves
  },
  props: {
    timeline: { type: Array, default: () => [] },
    status: { type: String, default: 'idle' },
    lang: { type: String, default: 'zh' },
    wsActive: { type: Boolean, default: false }
  },
  data() {
    return {
      width: 680,
      height: 200,
      padLeft: 44,
      padRight: 38,
      padTop: 14,
      padBottom: 14,
      hoverIndex: null
    }
  },
  computed: {
    plotWidth() {
      return this.width - this.padLeft - this.padRight
    },
    plotHeight() {
      return this.height - this.padTop - this.padBottom
    },
    maxMbps() {
      if (!this.timeline.length) return 100
      const peak = Math.max(...this.timeline.map((s) => s.mbps || 0), 10)
      return Math.ceil((peak * 1.18) / 10) * 10
    },
    hasRttData() {
      return this.timeline.some((s) => s.rtt != null)
    },
    maxRtt() {
      const rtts = this.timeline.map((s) => s.rtt).filter((v) => v != null)
      if (!rtts.length) return 100
      const peak = Math.max(...rtts, 20)
      return Math.ceil((peak * 1.25) / 10) * 10
    },
    yTicks() {
      const steps = 4
      const ticks = []
      for (let i = 0; i <= steps; i++) {
        const ratio = i / steps
        const val = Math.round(this.maxMbps * (1 - ratio))
        ticks.push({
          y: this.padTop + this.plotHeight * ratio,
          label: val >= 1000 ? `${(val / 1000).toFixed(1)}G` : `${val}`
        })
      }
      return ticks
    },
    rttTicks() {
      const steps = 2
      const ticks = []
      for (let i = 0; i <= steps; i++) {
        const ratio = i / steps
        const val = Math.round(this.maxRtt * (1 - ratio))
        ticks.push({
          y: this.padTop + this.plotHeight * ratio,
          label: `${val}ms`
        })
      }
      return ticks
    },
    mappedPoints() {
      const n = this.timeline.length
      if (n === 0) return []
      return this.timeline.map((s, idx) => {
        const x = n === 1
          ? this.padLeft
          : this.padLeft + (idx / (n - 1)) * this.plotWidth
        const yRatio = Math.min(1, Math.max(0, (s.mbps || 0) / this.maxMbps))
        const y = this.padTop + this.plotHeight * (1 - yRatio)
        const rttY = s.rtt != null
          ? this.padTop + this.plotHeight * (1 - Math.min(1, Math.max(0, s.rtt / this.maxRtt)))
          : null
        return {
          x,
          y,
          rttY,
          isUpload: s.phase === 'upload',
          phase: s.phase,
          sample: s
        }
      })
    },
    dlPoints() {
      return this.mappedPoints.filter((p) => !p.isUpload)
    },
    ulPoints() {
      return this.mappedPoints.filter((p) => p.isUpload)
    },
    dlLinePath() {
      return buildSmoothPath(this.dlPoints)
    },
    dlAreaPath() {
      const pts = this.dlPoints
      if (pts.length < 2) return ''
      const base = this.padTop + this.plotHeight
      return `${this.dlLinePath} L ${pts[pts.length - 1].x.toFixed(1)} ${base} L ${pts[0].x.toFixed(1)} ${base} Z`
    },
    ulLinePath() {
      return buildSmoothPath(this.ulPoints)
    },
    ulAreaPath() {
      const pts = this.ulPoints
      if (pts.length < 2) return ''
      const base = this.padTop + this.plotHeight
      return `${this.ulLinePath} L ${pts[pts.length - 1].x.toFixed(1)} ${base} L ${pts[0].x.toFixed(1)} ${base} Z`
    },
    rttLinePath() {
      const pts = this.mappedPoints
        .filter((p) => p.rttY != null)
        .map((p) => ({ x: p.x, y: p.rttY }))
      return buildSmoothPath(pts)
    },
    lastPoint() {
      if (!this.mappedPoints.length) return null
      return this.mappedPoints[this.mappedPoints.length - 1]
    },
    hoveredPoint() {
      if (this.hoverIndex == null || !this.mappedPoints[this.hoverIndex]) return null
      return this.mappedPoints[this.hoverIndex]
    },
    hoveredSample() {
      return this.hoveredPoint ? this.hoveredPoint.sample : null
    },
    tooltipStyle() {
      if (!this.hoveredPoint) return {}
      const pct = (this.hoveredPoint.x / this.width) * 100
      return pct > 65
        ? { right: `${Math.max(4, 100 - pct + 2)}%` }
        : { left: `${Math.min(72, pct + 2)}%` }
    }
  },
  methods: {
    tr(key) {
      return t(this.lang, key)
    },
    onMouseMove(e) {
      if (this.timeline.length < 2 || !this.$refs.chartBox) return
      const rect = this.$refs.chartBox.getBoundingClientRect()
      const relX = ((e.clientX - rect.left) / rect.width) * this.width
      const ratio = Math.min(1, Math.max(0, (relX - this.padLeft) / this.plotWidth))
      this.hoverIndex = Math.round(ratio * (this.timeline.length - 1))
    }
  }
}
</script>
