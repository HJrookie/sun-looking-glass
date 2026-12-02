<template>
  <section class="glass-card flex flex-col gap-5 p-5 sm:p-6">
    <!-- Header & Tool Mode Switcher -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <div class="flex items-center gap-2 text-base font-semibold">
          <Route class="h-4.5 w-4.5 text-sky-500" />
          <span>{{ tr('traceTitle') }}</span>
        </div>
        <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">{{ tr('traceSubtitle') }}</p>
      </div>

      <!-- Mode Selector -->
      <div class="flex flex-wrap items-center gap-2">
        <div class="glass-segment-track flex items-center gap-1 rounded-2xl p-1">
          <button
            v-for="item in modePresets"
            :key="item.id"
            :disabled="loading"
            @click="selectPreset(item)"
            class="cursor-pointer rounded-xl px-3 py-1.5 text-xs font-medium transition disabled:cursor-not-allowed"
            :class="
              activePreset === item.id
                ? 'glass-segment-active text-slate-900 dark:text-white'
                : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
            "
          >
            {{ tr(item.labelKey) }}
          </button>
        </div>

        <!-- Protocol sub-toggle when Traceroute is active -->
        <div
          v-if="tool === 'traceroute'"
          class="glass-segment-track flex items-center gap-1 rounded-xl p-1 text-[11px]"
        >
          <button
            :disabled="loading"
            @click="proto = 'icmp'"
            class="cursor-pointer rounded-lg px-2.5 py-1 font-medium transition"
            :class="proto === 'icmp' ? 'glass-segment-active text-slate-900 dark:text-white' : 'text-slate-500'"
          >
            {{ tr('traceProtoIcmp') }}
          </button>
          <button
            :disabled="loading"
            @click="proto = 'tcp'"
            class="cursor-pointer rounded-lg px-2.5 py-1 font-medium transition"
            :class="proto === 'tcp' ? 'glass-segment-active text-slate-900 dark:text-white' : 'text-slate-500'"
          >
            {{ tr('traceProtoTcp') }}
          </button>
        </div>
      </div>
    </div>

    <!-- Target Input & Quick Presets & Run CTA -->
    <div class="flex flex-col gap-2.5">
      <div class="flex flex-wrap items-center gap-2.5">
        <div class="glass-subcard flex min-w-[240px] flex-1 items-center gap-2 px-3.5 py-2">
          <Globe class="h-4 w-4 shrink-0 text-slate-400" />
          <input
            v-model="targetInput"
            type="text"
            :disabled="loading || !allowCustomTarget"
            :placeholder="tr('traceTargetPlaceholder')"
            @keyup.enter="executeTrace"
            class="w-full bg-transparent text-sm outline-none placeholder:text-slate-400 disabled:opacity-60 dark:text-slate-100 tabular-nums"
          />
          <button
            v-if="targetInput && allowCustomTarget && !loading"
            @click="targetInput = ''"
            class="cursor-pointer text-slate-400 transition hover:text-slate-600 dark:hover:text-slate-200"
            title="Clear"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>

        <!-- TCP Port Selector (visible when TCP mode active) -->
        <div
          v-if="proto === 'tcp'"
          class="glass-subcard flex items-center gap-1.5 px-3 py-2 text-xs tabular-nums"
        >
          <span class="text-slate-500 dark:text-slate-400">{{ tr('tracePortLabel') }}:</span>
          <button
            v-for="p in [443, 80, 22]"
            :key="p"
            :disabled="loading"
            @click="port = p"
            class="cursor-pointer rounded-lg px-2 py-0.5 font-semibold transition"
            :class="
              Number(port) === p
                ? 'bg-sky-500/15 text-sky-600 dark:text-sky-300'
                : 'text-slate-500 hover:text-slate-800 dark:text-slate-400'
            "
          >
            {{ p }}
          </button>
          <input
            v-model.number="port"
            type="number"
            min="1"
            max="65535"
            :disabled="loading"
            class="w-16 rounded-lg bg-slate-900/5 px-2 py-0.5 text-center font-semibold outline-none dark:bg-white/10"
          />
        </div>

        <!-- Run / Cancel Button -->
        <button
          v-if="!loading"
          @click="executeTrace"
          class="sun-cta-btn flex cursor-pointer items-center gap-2 rounded-2xl px-5 py-2.5 text-xs font-semibold text-white sm:text-sm"
        >
          <Search class="h-4 w-4" />
          <span>{{ tr('traceRunBtn') }}</span>
        </button>

        <button
          v-else
          @click="cancelTrace"
          class="sun-stop-btn flex cursor-pointer items-center gap-2 rounded-2xl px-5 py-2.5 text-xs font-semibold text-white sm:text-sm"
        >
          <Loader2 class="h-4 w-4 animate-spin" />
          <span>{{ tr('traceRunningBtn') }}</span>
        </button>
      </div>

      <!-- Quick Target Chips -->
      <div class="flex flex-wrap items-center gap-2 text-[11px]">
        <button
          :disabled="loading"
          @click="traceSelf"
          class="glass-pill flex cursor-pointer items-center gap-1.5 rounded-full px-3 py-1 font-medium text-sky-600 transition hover:scale-[1.02] dark:text-sky-300"
        >
          <LocateFixed class="h-3 w-3" />
          <span>{{ tr('traceMyIpBtn') }}</span>
          <span v-if="visitorIp" class="opacity-70 tabular-nums">({{ visitorIp }})</span>
        </button>

        <template v-if="allowCustomTarget">
          <button
            v-for="preset in quickTargets"
            :key="preset.ip"
            :disabled="loading"
            @click="runPresetTarget(preset.ip)"
            class="glass-pill cursor-pointer rounded-full px-2.5 py-1 text-slate-600 transition hover:scale-[1.02] hover:text-slate-900 dark:text-slate-300 dark:hover:text-white tabular-nums"
          >
            {{ preset.ip }} · {{ preset.label }}
          </button>
        </template>
      </div>
    </div>

    <!-- Error / Diagnostic Message -->
    <div
      v-if="errorMsg"
      class="flex items-start gap-2.5 rounded-2xl border border-rose-500/25 bg-rose-500/10 px-4 py-3 text-xs text-rose-600 dark:text-rose-300"
    >
      <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0" />
      <span>{{ errorMsg }}</span>
    </div>

    <!-- Initial Loading Banner (until first hop streams in) -->
    <div v-if="loading && (!traceResult || !traceResult.hops?.length)" class="glass-subcard space-y-3 p-5">
      <div class="flex items-center gap-2.5 text-xs font-medium text-sky-600 dark:text-sky-300">
        <Loader2 class="h-4 w-4 animate-spin" />
        <span>{{ tr('traceProbingHint') }}</span>
      </div>
      <div class="space-y-2">
        <div v-for="n in 3" :key="n" class="h-8 animate-pulse rounded-xl bg-slate-900/5 dark:bg-white/5"></div>
      </div>
    </div>

    <!-- Live & Completed Trace Result Panel -->
    <template v-if="traceResult && traceResult.hops?.length">
      <!-- Fallback Notice -->
      <div
        v-if="traceResult.engine_used === 'mtr_fallback'"
        class="rounded-xl border border-sky-500/20 bg-sky-500/10 px-3.5 py-2 text-[11px] text-sky-700 dark:text-sky-300"
      >
        {{ tr('traceFallbackNote') }}
      </div>

      <!-- Summary Strip + Route Line Grade + Country Path -->
      <div class="glass-subcard flex flex-col gap-3 p-4">
        <div class="grid grid-cols-2 gap-3 text-xs sm:grid-cols-4 tabular-nums">
          <div>
            <div class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('traceSummaryTarget') }}</div>
            <div class="mt-0.5 font-semibold">
              {{ traceResult.target_ip }}
              <span v-if="traceResult.resolved_from" class="text-[11px] font-normal text-slate-400">
                ({{ traceResult.resolved_from }})
              </span>
            </div>
          </div>
          <div>
            <div class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('traceSummaryHops') }}</div>
            <div class="mt-0.5 font-semibold">
              {{ traceResult.summary.total_hops }}
              <span class="ml-1 rounded-md bg-slate-900/5 px-1.5 py-0.5 text-[10px] uppercase dark:bg-white/10">
                {{ traceResult.tool }} · {{ traceResult.proto }}{{ traceResult.proto === 'tcp' ? ':' + traceResult.port : '' }}
              </span>
            </div>
          </div>
          <div>
            <div class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('traceSummaryReach') }}</div>
            <div class="mt-0.5 flex items-center gap-2">
              <span
                v-if="loading"
                class="inline-flex items-center gap-1.5 rounded-full bg-sky-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-sky-600 dark:text-sky-300"
              >
                <span class="h-1.5 w-1.5 animate-ping rounded-full bg-sky-500"></span>
                {{ tr('traceLiveStreaming') }}
              </span>
              <span
                v-else
                class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold"
                :class="
                  traceResult.summary.reached
                    ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-300'
                    : 'bg-amber-500/15 text-amber-600 dark:text-amber-300'
                "
              >
                {{ traceResult.summary.reached ? tr('traceReached') : tr('traceUnreached') }}
              </span>
            </div>
          </div>
          <div>
            <div class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('traceSummaryEndRtt') }}</div>
            <div class="mt-0.5 font-semibold text-sky-600 dark:text-sky-300">
              {{ traceResult.summary.end_avg_ms > 0 ? traceResult.summary.end_avg_ms.toFixed(1) + ' ms' : '--' }}
            </div>
          </div>
        </div>

        <!-- Route Line Classification Highlight (CN2 GIA / CN2 GT / 163 / 9929 / 4837 / CMIN2 / CMI) -->
        <div
          v-if="traceResult.summary.route_line"
          class="flex flex-wrap items-center justify-between gap-2 border-t border-slate-900/5 pt-2.5 text-xs dark:border-white/10"
        >
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('traceRouteLine') }}:</span>
            <span
              class="inline-flex items-center gap-1.5 rounded-full px-3 py-0.5 text-xs font-bold"
              :class="lineBadgeClass(traceResult.summary.route_line)"
            >
              <Sparkles v-if="traceResult.summary.route_line.tier === 'premium'" class="h-3.5 w-3.5" />
              <span>{{ traceResult.summary.route_line.label }}</span>
            </span>
            <span class="text-[11px] text-slate-600 dark:text-slate-300">
              {{ traceResult.summary.route_line.description }}
            </span>
          </div>

          <div
            v-if="traceResult.summary.detected_lines && traceResult.summary.detected_lines.length > 1"
            class="flex flex-wrap items-center gap-1.5"
          >
            <span
              v-for="extraLine in traceResult.summary.detected_lines.slice(1)"
              :key="extraLine.code"
              class="rounded-full px-2 py-0.5 text-[10px] font-semibold"
              :class="lineBadgeClass(extraLine)"
            >
              {{ extraLine.label }}
            </span>
          </div>
        </div>

        <!-- Country Path & Backbone Carriers -->
        <div
          v-if="traceResult.summary.country_path?.length || traceResult.summary.carriers?.length"
          class="flex flex-wrap items-center justify-between gap-2 border-t border-slate-900/5 pt-2.5 text-xs dark:border-white/10"
        >
          <div v-if="traceResult.summary.country_path?.length" class="flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('traceCountryPath') }}:</span>
            <template v-for="(step, idx) in traceResult.summary.country_path" :key="idx">
              <span class="rounded-lg bg-slate-900/5 px-2 py-0.5 text-[11px] font-medium dark:bg-white/10">
                {{ flag(step.country_code) }} {{ step.country }}
              </span>
              <ChevronRight
                v-if="idx < traceResult.summary.country_path.length - 1"
                class="h-3.5 w-3.5 text-slate-400"
              />
            </template>
          </div>

          <div v-if="traceResult.summary.carriers?.length" class="flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] text-slate-500 dark:text-slate-400">{{ tr('traceCarriers') }}:</span>
            <span
              v-for="tag in traceResult.summary.carriers"
              :key="tag"
              class="rounded-full px-2.5 py-0.5 text-[11px] font-semibold"
              :class="badgeClass(tag)"
            >
              {{ tag }}
            </span>
          </div>
        </div>
      </div>

      <!-- Hop-by-Hop Luminous Live Table -->
      <div class="glass-subcard overflow-hidden">
        <div class="overflow-x-auto">
          <table class="w-full min-w-[780px] text-left text-xs">
            <thead>
              <tr class="border-b border-slate-900/5 text-[11px] text-slate-500 dark:border-white/10 dark:text-slate-400">
                <th class="px-3.5 py-2.5 font-medium">{{ tr('traceColHop') }}</th>
                <th class="px-3.5 py-2.5 font-medium">{{ tr('traceColHost') }}</th>
                <th class="px-3.5 py-2.5 font-medium">{{ tr('traceColIsp') }}</th>
                <th class="px-2.5 py-2.5 font-medium text-right">{{ tr('traceColSent') }}</th>
                <th class="px-3 py-2.5 font-medium text-right">{{ tr('traceColLoss') }}</th>
                <th class="px-3 py-2.5 font-medium text-right">{{ tr('traceColLast') }}</th>
                <th class="px-3 py-2.5 font-medium text-right">{{ tr('traceColAvg') }}</th>
                <th class="px-3 py-2.5 font-medium text-right">{{ tr('traceColBest') }}</th>
                <th class="px-3 py-2.5 font-medium text-right">{{ tr('traceColWorst') }}</th>
                <th class="px-3.5 py-2.5 font-medium text-right">{{ tr('traceColStdev') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-900/5 tabular-nums dark:divide-white/5">
              <tr
                v-for="hop in traceResult.hops"
                :key="hop.hop"
                class="transition hover:bg-white/40 dark:hover:bg-white/5"
              >
                <!-- Hop # -->
                <td class="px-3.5 py-2.5 font-semibold text-slate-500 dark:text-slate-400">
                  {{ hop.hop }}
                </td>

                <!-- IP + Country / City -->
                <td class="px-3.5 py-2.5">
                  <div v-if="hop.timeout" class="italic text-slate-400 dark:text-slate-500">
                    {{ tr('traceTimeoutHop') }}
                  </div>
                  <div v-else class="space-y-1">
                    <div class="flex flex-wrap items-center gap-2">
                      <button
                        @click="copyIp(hop.host)"
                        class="group inline-flex cursor-pointer items-center gap-1.5 font-mono font-semibold text-slate-800 hover:text-sky-600 dark:text-slate-100 dark:hover:text-sky-300"
                      >
                        <span>{{ hop.host }}</span>
                        <Check v-if="copiedIp === hop.host" class="h-3 w-3 text-emerald-500" />
                        <Copy v-else class="h-3 w-3 opacity-0 transition group-hover:opacity-60" />
                      </button>

                      <span
                        v-if="hop.geo"
                        class="inline-flex items-center gap-1 rounded-md bg-slate-900/5 px-2 py-0.5 text-[11px] text-slate-600 dark:bg-white/10 dark:text-slate-300"
                      >
                        <span>{{ flag(hop.geo.country_code) }}</span>
                        <span>{{ fmtLocation(hop.geo) || hop.geo.country }}</span>
                      </span>
                    </div>

                    <!-- ECMP Secondary IPs if any -->
                    <div v-if="hop.ips && hop.ips.length > 1" class="flex flex-wrap gap-1.5">
                      <span
                        v-for="extra in hop.ips.slice(1)"
                        :key="extra"
                        class="inline-flex items-center gap-1 rounded bg-indigo-500/10 px-1.5 py-0.5 font-mono text-[10px] text-indigo-600 dark:text-indigo-300"
                      >
                        ECMP: {{ extra }}
                        <template v-if="hop.extra_geo?.[extra]">
                          · {{ flag(hop.extra_geo[extra].country_code) }} {{ hop.extra_geo[extra].country }}
                        </template>
                      </span>
                    </div>
                  </div>
                </td>

                <!-- ISP / ASN / Carrier Tag -->
                <td class="px-3.5 py-2.5">
                  <div v-if="!hop.timeout && hop.geo" class="flex flex-wrap items-center gap-1.5">
                    <span
                      v-if="hop.geo.carrier_tag"
                      class="rounded-full px-2 py-0.5 text-[10px] font-semibold"
                      :class="badgeClass(hop.geo.carrier_tag)"
                    >
                      {{ hop.geo.carrier_tag }}
                    </span>
                    <span
                      v-if="hop.geo.asn"
                      class="rounded bg-slate-900/5 px-1.5 py-0.5 text-[10px] font-medium text-slate-500 dark:bg-white/10 dark:text-slate-400"
                    >
                      {{ hop.geo.asn }}
                    </span>
                    <span class="max-w-[200px] truncate text-[11px] text-slate-600 dark:text-slate-300" :title="hop.geo.isp || hop.geo.org">
                      {{ hop.geo.isp || hop.geo.org || '--' }}
                    </span>
                  </div>
                  <span v-else class="text-slate-400">--</span>
                </td>

                <!-- Sent -->
                <td class="px-2.5 py-2.5 text-right text-slate-500 dark:text-slate-400">
                  {{ hop.sent || 0 }}
                </td>

                <!-- Loss -->
                <td class="px-3 py-2.5 text-right font-semibold" :class="lossClass(hop.loss)">
                  {{ hop.loss.toFixed(1) }}%
                </td>

                <!-- Last -->
                <td class="px-3 py-2.5 text-right text-slate-600 dark:text-slate-300">
                  {{ hop.timeout ? '--' : hop.last.toFixed(1) }}
                </td>

                <!-- Avg + Visual Latency Bar -->
                <td class="px-3 py-2.5 text-right">
                  <template v-if="!hop.timeout && hop.avg > 0">
                    <div class="font-semibold text-slate-800 dark:text-slate-100">
                      {{ hop.avg.toFixed(1) }} <span class="text-[10px] font-normal text-slate-400">ms</span>
                    </div>
                    <div class="mt-1 ml-auto h-1 w-16 overflow-hidden rounded-full bg-slate-900/10 dark:bg-white/10">
                      <div
                        class="h-full rounded-full bg-gradient-to-r from-sky-400 to-orange-400 transition-all duration-200"
                        :style="{ width: rttBarWidth(hop.avg) }"
                      ></div>
                    </div>
                  </template>
                  <span v-else class="text-slate-400">--</span>
                </td>

                <!-- Best -->
                <td class="px-3 py-2.5 text-right text-emerald-600 dark:text-emerald-400">
                  {{ hop.timeout || hop.best <= 0 ? '--' : hop.best.toFixed(1) }}
                </td>

                <!-- Worst -->
                <td class="px-3 py-2.5 text-right text-orange-600 dark:text-orange-400">
                  {{ hop.timeout || hop.worst <= 0 ? '--' : hop.worst.toFixed(1) }}
                </td>

                <!-- StDev -->
                <td class="px-3.5 py-2.5 text-right text-slate-500 dark:text-slate-400">
                  {{ hop.timeout ? '--' : hop.stdev.toFixed(1) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- Empty State -->
    <div
      v-else-if="!loading"
      class="glass-subcard flex items-center gap-3 px-4 py-4 text-xs text-slate-500 dark:text-slate-400"
    >
      <Compass class="h-5 w-5 shrink-0 text-sky-500" />
      <span>{{ tr('traceEmptyHint') }}</span>
    </div>
  </section>
</template>

<script>
import {
  Route,
  Globe,
  Search,
  Loader2,
  LocateFixed,
  AlertTriangle,
  ChevronRight,
  Copy,
  Check,
  Compass,
  Sparkles,
  X
} from 'lucide-vue-next'
import {
  countryCodeToFlag,
  formatHopLocation,
  carrierBadgeClass,
  routeLineBadgeClass,
  lossToneClass,
  streamRouteTrace
} from '../utils/traceClient.js'
import { t } from '../utils/i18n.js'

const MODE_PRESETS = [
  { id: 'mtr_icmp', tool: 'mtr', proto: 'icmp', labelKey: 'traceToolMtrIcmp' },
  { id: 'mtr_tcp', tool: 'mtr', proto: 'tcp', labelKey: 'traceToolMtrTcp' },
  { id: 'traceroute', tool: 'traceroute', proto: 'icmp', labelKey: 'traceToolTraceroute' }
]

const QUICK_TARGETS = [
  { ip: '1.1.1.1', label: 'Cloudflare' },
  { ip: '8.8.8.8', label: 'Google' },
  { ip: '223.5.5.5', label: 'AliDNS' }
]

export default {
  name: 'RouteTraceCard',
  components: {
    Route,
    Globe,
    Search,
    Loader2,
    LocateFixed,
    AlertTriangle,
    ChevronRight,
    Copy,
    Check,
    Compass,
    Sparkles,
    X
  },
  props: {
    visitorIp: { type: String, default: '' },
    lang: { type: String, default: 'zh' },
    token: { type: String, default: '' },
    security: { type: Object, default: null }
  },
  data() {
    return {
      modePresets: MODE_PRESETS,
      quickTargets: QUICK_TARGETS,
      tool: 'mtr',
      proto: 'icmp',
      port: 443,
      targetInput: '',
      loading: false,
      errorMsg: '',
      traceResult: null,
      abortController: null,
      copiedIp: ''
    }
  },
  computed: {
    activePreset() {
      if (this.tool === 'traceroute') return 'traceroute'
      return this.proto === 'tcp' ? 'mtr_tcp' : 'mtr_icmp'
    },
    allowCustomTarget() {
      return this.security?.allow_custom_target !== false
    },
    maxHopAvg() {
      if (!this.traceResult?.hops?.length) return 100
      const vals = this.traceResult.hops.filter((h) => !h.timeout && h.avg > 0).map((h) => h.avg)
      return Math.max(...vals, 10)
    }
  },
  beforeUnmount() {
    this.cancelTrace()
  },
  methods: {
    tr(key) {
      return t(this.lang, key)
    },
    flag(code) {
      return countryCodeToFlag(code)
    },
    fmtLocation(geo) {
      return formatHopLocation(geo)
    },
    badgeClass(tag) {
      return carrierBadgeClass(tag)
    },
    lineBadgeClass(line) {
      return routeLineBadgeClass(line)
    },
    lossClass(loss) {
      return lossToneClass(loss)
    },
    rttBarWidth(avg) {
      const pct = Math.max(8, Math.min(100, (avg / this.maxHopAvg) * 100))
      return `${pct.toFixed(0)}%`
    },
    selectPreset(item) {
      this.tool = item.tool
      if (item.id !== 'traceroute') {
        this.proto = item.proto
      }
    },
    traceSelf() {
      this.targetInput = ''
      this.executeTrace()
    },
    runPresetTarget(ip) {
      this.targetInput = ip
      this.executeTrace()
    },
    cancelTrace() {
      if (this.abortController) {
        this.abortController.abort()
        this.abortController = null
      }
      this.loading = false
    },
    async executeTrace() {
      this.cancelTrace()
      this.errorMsg = ''
      this.traceResult = null
      this.loading = true
      const ctrl = new AbortController()
      this.abortController = ctrl

      const meta = {
        target_ip: '',
        resolved_from: '',
        tool: this.tool,
        proto: this.proto,
        port: this.port || 443,
        engine_used: this.tool
      }

      try {
        await streamRouteTrace({
          target: this.allowCustomTarget ? this.targetInput : '',
          tool: this.tool,
          proto: this.proto,
          port: this.port || 443,
          cycles: 5,
          lang: this.lang,
          token: this.token,
          signal: ctrl.signal,
          onStart: (info) => {
            meta.target_ip = info.target_ip || ''
            meta.resolved_from = info.resolved_from || ''
            meta.tool = info.tool || meta.tool
            meta.proto = info.proto || meta.proto
            meta.port = info.port || meta.port
            this.traceResult = {
              ...meta,
              hops: [],
              summary: { total_hops: 0, reached: false, end_avg_ms: 0 }
            }
          },
          onUpdate: (patch) => {
            this.traceResult = {
              ...meta,
              engine_used: patch.engine_used || meta.engine_used,
              hops: patch.hops || [],
              summary: patch.summary || { total_hops: 0, reached: false, end_avg_ms: 0 }
            }
          },
          onDone: (finalRes) => {
            this.traceResult = finalRes
          },
          onError: (msg) => {
            this.errorMsg = msg
          }
        })
      } catch (err) {
        if (err?.name !== 'AbortError') {
          this.errorMsg = err?.message || '路由追踪请求失败'
        }
      } finally {
        if (this.abortController === ctrl) {
          this.loading = false
          this.abortController = null
        }
      }
    },
    async copyIp(ip) {
      try {
        await navigator.clipboard.writeText(ip)
        this.copiedIp = ip
        setTimeout(() => {
          if (this.copiedIp === ip) this.copiedIp = ''
        }, 1400)
      } catch {}
    }
  }
}
</script>
