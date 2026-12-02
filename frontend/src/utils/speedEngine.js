import { computeStats, computeJitter, trimmedMean, gradeBufferbloat } from './formatters.js'

const UPLOAD_RANDOM_POOL_SIZE = 4 * 1024 * 1024 // 4MB incompressible random buffer
let cachedUploadPool = null

function getUploadRandomPool() {
  if (cachedUploadPool) return cachedUploadPool
  const buf = new Uint8Array(UPLOAD_RANDOM_POOL_SIZE)
  const chunk = 65536
  for (let offset = 0; offset < buf.length; offset += chunk) {
    const view = buf.subarray(offset, Math.min(offset + chunk, buf.length))
    crypto.getRandomValues(view)
  }
  cachedUploadPool = buf
  return cachedUploadPool
}

function buildUploadBlob(targetBytes) {
  const pool = getUploadRandomPool()
  const parts = []
  let remaining = targetBytes
  while (remaining > 0) {
    const take = Math.min(remaining, pool.length)
    parts.push(take === pool.length ? pool : pool.subarray(0, take))
    remaining -= take
  }
  return new Blob(parts, { type: 'application/octet-stream' })
}

function clamp(val, min, max) {
  return Math.max(min, Math.min(max, val))
}

function sleep(ms, signal) {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new DOMException('Aborted', 'AbortError'))
      return
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    function onAbort() {
      clearTimeout(timer)
      reject(new DOMException('Aborted', 'AbortError'))
    }
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}

/**
 * Dedicated WebSocket ping probe that stays open across heavy download/upload
 * streams so browser HTTP connection limits never distort loaded latency (Bufferbloat).
 */
class WsPingProbe {
  constructor(token = '') {
    this.token = token
    this.ws = null
    this.useFallbackHttp = false
    this.seq = 0
    this.pending = new Map()
    this.intervalId = null
    this.closed = false
  }

  async connect() {
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const tokenQ = this.token ? `?token=${encodeURIComponent(this.token)}` : ''
    const url = `${proto}//${window.location.host}/api/ws-ping${tokenQ}`

    try {
      await new Promise((resolve, reject) => {
        const ws = new WebSocket(url)
        const timeout = setTimeout(() => {
          try { ws.close() } catch {}
          reject(new Error('WS timeout'))
        }, 2500)

        ws.onopen = () => {
          clearTimeout(timeout)
          this.ws = ws
          resolve()
        }
        ws.onerror = () => {
          clearTimeout(timeout)
          reject(new Error('WS error'))
        }
        ws.onmessage = (event) => {
          const recvTime = performance.now()
          try {
            const payload = JSON.parse(event.data)
            const entry = this.pending.get(payload.seq)
            if (entry) {
              this.pending.delete(payload.seq)
              clearTimeout(entry.timer)
              entry.resolve(Math.max(0.05, recvTime - entry.start))
            }
          } catch {}
        }
        ws.onclose = () => {
          this.ws = null
          for (const [, entry] of this.pending) {
            clearTimeout(entry.timer)
            entry.resolve(null)
          }
          this.pending.clear()
        }
      })
    } catch {
      this.useFallbackHttp = true
    }
  }

  async pingOnce(signal) {
    if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')

    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      const seq = ++this.seq
      const start = performance.now()
      return await new Promise((resolve) => {
        const timer = setTimeout(() => {
          if (this.pending.delete(seq)) {
            resolve(null)
          }
        }, 2000)

        this.pending.set(seq, { start, resolve, timer })

        try {
          this.ws.send(JSON.stringify({ seq, client_ts: Date.now() }))
        } catch {
          if (this.pending.delete(seq)) {
            clearTimeout(timer)
            resolve(null)
          }
        }
      })
    }

    // Fallback HTTP ping when WebSocket is unavailable
    const t0 = performance.now()
    try {
      const headers = this.token ? { 'X-Sun-Token': this.token } : {}
      const res = await fetch(`/api/ping?t=${Date.now()}_${++this.seq}`, {
        cache: 'no-store',
        headers,
        signal
      })
      if (!res.ok) return null
      await res.json()
      return Math.max(0.1, performance.now() - t0)
    } catch (err) {
      if (err?.name === 'AbortError') throw err
      return null
    }
  }

  startContinuous(intervalMs, signal, onSample) {
    const rtts = []
    let sent = 0
    let active = true

    const tick = async () => {
      if (!active || signal?.aborted) return
      sent++
      try {
        const rtt = await this.pingOnce(signal)
        if (!active || signal?.aborted) return
        if (rtt !== null) {
          rtts.push(rtt)
          onSample(rtt, rtts.length, sent)
        }
      } catch {}
    }

    tick()
    this.intervalId = setInterval(tick, intervalMs)

    return () => {
      active = false
      if (this.intervalId) {
        clearInterval(this.intervalId)
        this.intervalId = null
      }
      return {
        rtts,
        sent,
        received: rtts.length,
        lossPercent: sent > 0 ? ((sent - rtts.length) / sent) * 100 : 0,
        stats: computeStats(rtts),
        jitter: computeJitter(rtts)
      }
    }
  }

  close() {
    this.closed = true
    if (this.intervalId) {
      clearInterval(this.intervalId)
      this.intervalId = null
    }
    for (const [, entry] of this.pending) {
      clearTimeout(entry.timer)
      entry.resolve(null)
    }
    this.pending.clear()
    if (this.ws) {
      try { this.ws.close() } catch {}
      this.ws = null
    }
  }
}

export const TEST_MODES = {
  standard: {
    id: 'standard',
    steps: ['idle_ping', 'ttfb', 'download_single', 'download_multi', 'upload']
  },
  compare: {
    id: 'compare',
    steps: ['idle_ping', 'download_single', 'download_multi', 'upload']
  },
  endurance: {
    id: 'endurance',
    steps: ['idle_ping', 'download_endurance', 'upload']
  },
  ttfb: {
    id: 'ttfb',
    steps: ['idle_ping', 'ttfb']
  }
}

export function createInitialSnapshot(mode = 'standard') {
  return {
    status: 'idle', // idle | running | completed | aborted | error
    mode,
    currentPhase: null,
    phaseProgress: 0,
    overallProgress: 0,
    liveMbps: 0,
    liveRttMs: null,
    wsActive: false,
    error: null,
    timeline: [], // [{ t, mbps, rawMbps, rtt, phase }]
    ttfbSamples: [], // [{ id, bytes, ttfbMs, totalMs, round }]
    results: {
      idlePing: null,      // { avg, min, max, p50, p95, jitter, lossPercent, viaWs }
      ttfb: null,          // { min, p50, p95, max, avg, count }
      downloadSingle: null,// { sustainedMbps, peakMbps, bytes, durationMs }
      downloadMulti: null, // { sustainedMbps, peakMbps, minMbps, cvPercent, bytes, durationMs, threads, scalingRatio }
      downloadLoadedPing: null, // { avg, p95, deltaMs, grade, tone }
      upload: null,        // { sustainedMbps, peakMbps, bytes, durationMs, threads }
      uploadLoadedPing: null    // { avg, p95, deltaMs, grade, tone }
    }
  }
}

export class SpeedTestEngine {
  constructor({ onUpdate, onQuotaSync } = {}) {
    this.onUpdate = onUpdate || (() => {})
    this.onQuotaSync = onQuotaSync || (() => {})
    this.abortController = null
    this.activeXhrs = new Set()
    this.wsProbe = null
    this.snapshot = createInitialSnapshot('standard')
  }

  emit() {
    // Shallow-clone top-level + arrays so Vue reactivity detects every frame cleanly
    this.onUpdate({
      ...this.snapshot,
      timeline: [...this.snapshot.timeline],
      ttfbSamples: [...this.snapshot.ttfbSamples],
      results: { ...this.snapshot.results }
    })
  }

  reset(mode) {
    this.stop(true)
    this.snapshot = createInitialSnapshot(mode || this.snapshot.mode)
    this.emit()
  }

  restoreSnapshot(mode, cachedSnapshot) {
    this.stop(true)
    const base = createInitialSnapshot(mode)
    if (cachedSnapshot && cachedSnapshot.status === 'completed') {
      this.snapshot = {
        ...base,
        ...cachedSnapshot,
        mode,
        results: { ...base.results, ...(cachedSnapshot.results || {}) }
      }
    } else {
      this.snapshot = base
    }
    this.emit()
  }

  stop(silent = false) {
    if (this.abortController) {
      this.abortController.abort()
      this.abortController = null
    }
    for (const xhr of this.activeXhrs) {
      try { xhr.abort() } catch {}
    }
    this.activeXhrs.clear()
    if (this.wsProbe) {
      this.wsProbe.close()
      this.wsProbe = null
    }
    if (!silent && this.snapshot.status === 'running') {
      this.snapshot.status = 'aborted'
      this.snapshot.currentPhase = null
      this.emit()
    }
  }

  async run(mode = 'standard', token = '', options = {}) {
    this.stop(true)
    const config = TEST_MODES[mode] || TEST_MODES.standard
    this.snapshot = createInitialSnapshot(config.id)
    this.snapshot.status = 'running'
    this.sessionId = ''
    this.emit()

    const ctrl = new AbortController()
    this.abortController = ctrl
    const signal = ctrl.signal
    const cleanToken = (token || '').trim()
    const turnstileToken = (options?.turnstileToken || '').trim()
    const enduranceSec = Number(options?.enduranceSeconds) > 0 ? Number(options.enduranceSeconds) : 10

    try {
      // 1. Session admission, Turnstile check & IP-bound ticket issuance
      await this.startSession(cleanToken, turnstileToken, signal)

      // 2. Establish dedicated WebSocket Ping channel BEFORE heavy bandwidth streams
      this.wsProbe = new WsPingProbe(cleanToken)
      await this.wsProbe.connect()
      this.snapshot.wsActive = !this.wsProbe.useFallbackHttp
      this.emit()

      const steps = config.steps
      const totalSteps = steps.length
      const testStartTime = performance.now()

      const updateOverall = (stepIndex, phaseRatio) => {
        this.snapshot.phaseProgress = clamp(phaseRatio, 0, 1)
        this.snapshot.overallProgress = clamp((stepIndex + phaseRatio) / totalSteps, 0, 1)
      }

      for (let idx = 0; idx < steps.length; idx++) {
        if (signal.aborted) throw new DOMException('Aborted', 'AbortError')
        const step = steps[idx]
        this.snapshot.currentPhase = step
        updateOverall(idx, 0)
        this.emit()

        if (step === 'idle_ping') {
          await this.runIdlePing(signal, (ratio) => updateOverall(idx, ratio))
        } else if (step === 'ttfb') {
          const isDeep = config.id === 'ttfb'
          await this.runTtfbPhase(cleanToken, isDeep, signal, (ratio) => updateOverall(idx, ratio))
        } else if (step === 'download_single') {
          await this.runDownloadPhase({
            phase: 'download_single',
            threads: 1,
            durationMs: config.id === 'compare' ? 5000 : 4000,
            warmupMs: 450,
            token: cleanToken,
            testStartTime,
            signal,
            onProgress: (r) => updateOverall(idx, r)
          })
        } else if (step === 'download_multi') {
          await this.runDownloadPhase({
            phase: 'download_multi',
            threads: 6,
            durationMs: 6000,
            warmupMs: 450,
            token: cleanToken,
            testStartTime,
            signal,
            onProgress: (r) => updateOverall(idx, r)
          })
        } else if (step === 'download_endurance') {
          await this.runDownloadPhase({
            phase: 'download_endurance',
            threads: 6,
            durationMs: enduranceSec * 1000,
            warmupMs: 500,
            token: cleanToken,
            testStartTime,
            signal,
            onProgress: (r) => updateOverall(idx, r)
          })
        } else if (step === 'upload') {
          await this.runUploadPhase({
            threads: 4,
            durationMs: 6000,
            warmupMs: 500,
            token: cleanToken,
            testStartTime,
            signal,
            onProgress: (r) => updateOverall(idx, r)
          })
        }

        updateOverall(idx, 1)
        this.emit()
      }

      this.snapshot.status = 'completed'
      this.snapshot.currentPhase = null
      this.snapshot.overallProgress = 1
      this.snapshot.phaseProgress = 1
      this.snapshot.liveMbps = 0
      this.emit()
      this.onQuotaSync()
    } catch (err) {
      if (err?.name === 'AbortError') {
        if (this.snapshot.status === 'running') {
          this.snapshot.status = 'aborted'
          this.snapshot.currentPhase = null
          this.emit()
        }
      } else {
        this.snapshot.status = 'error'
        this.snapshot.currentPhase = null
        this.snapshot.error = err?.message || '测速过程发生未知错误'
        this.emit()
      }
      this.onQuotaSync()
    } finally {
      if (this.wsProbe) {
        this.wsProbe.close()
        this.wsProbe = null
      }
      this.abortController = null
    }
  }

  buildAuthHeaders(token) {
    const headers = {}
    if (token) headers['X-Sun-Token'] = token
    if (this.sessionId) headers['X-Sun-Session'] = this.sessionId
    return headers
  }

  async startSession(token, turnstileToken, signal) {
    const headers = { 'Content-Type': 'application/json' }
    if (token) headers['X-Sun-Token'] = token
    const res = await fetch('/api/session/start', {
      method: 'POST',
      headers,
      body: JSON.stringify({
        cf_turnstile_response: turnstileToken || ''
      }),
      signal
    })
    let data = null
    try {
      data = await res.json()
    } catch {}
    if (!res.ok || !data?.ok) {
      throw new Error(data?.message || `会话启动失败 (HTTP ${res.status})`)
    }
    this.sessionId = data.session_id || ''
  }

  async parseApiError(res) {
    try {
      const data = await res.json()
      return data?.message || `请求受限 (HTTP ${res.status})`
    } catch {
      return `请求受限 (HTTP ${res.status})`
    }
  }

  async runIdlePing(signal, onProgress) {
    const count = 14
    const rtts = []
    for (let i = 0; i < count; i++) {
      if (signal.aborted) throw new DOMException('Aborted', 'AbortError')
      const rtt = await this.wsProbe.pingOnce(signal)
      if (rtt !== null) {
        rtts.push(rtt)
        this.snapshot.liveRttMs = rtt
      }
      onProgress((i + 1) / count)
      this.emit()
      if (i < count - 1) await sleep(65, signal)
    }

    const stats = computeStats(rtts)
    const jitter = computeJitter(rtts)
    const lossPercent = ((count - rtts.length) / count) * 100
    this.snapshot.results.idlePing = {
      avg: stats.avg,
      min: stats.min,
      max: stats.max,
      p50: stats.p50,
      p95: stats.p95,
      jitter,
      lossPercent,
      viaWs: !this.wsProbe.useFallbackHttp
    }
    this.emit()
  }

  async runTtfbPhase(token, isDeep, signal, onProgress) {
    // Clear resource timing entries if supported so lookup is fast and exact
    try {
      if (performance.clearResourceTimings) performance.clearResourceTimings()
    } catch {}

    const rounds = isDeep
      ? [
          { bytes: 16 * 1024, concurrency: 8, label: '16KB' },
          { bytes: 64 * 1024, concurrency: 8, label: '64KB' },
          { bytes: 256 * 1024, concurrency: 8, label: '256KB' }
        ]
      : [
          { bytes: 64 * 1024, concurrency: 6, label: '64KB' },
          { bytes: 64 * 1024, concurrency: 6, label: '64KB' }
        ]

    const totalProbes = rounds.reduce((acc, r) => acc + r.concurrency, 0)
    let completed = 0
    const headers = this.buildAuthHeaders(token)
    let sampleId = 0

    for (let rIdx = 0; rIdx < rounds.length; rIdx++) {
      const round = rounds[rIdx]
      const tasks = Array.from({ length: round.concurrency }, async () => {
        const id = ++sampleId
        const url = `/api/chunk?bytes=${round.bytes}&r=${rIdx}_${id}_${Date.now()}`
        const absUrl = new URL(url, window.location.origin).href
        const t0 = performance.now()
        const res = await fetch(url, { cache: 'no-store', headers, signal })
        const tHeaders = performance.now()
        if (!res.ok) {
          throw new Error(await this.parseApiError(res))
        }
        await res.arrayBuffer()
        const tEnd = performance.now()

        let ttfbMs = Math.max(0.1, tHeaders - t0)
        try {
          const entries = performance.getEntriesByName(absUrl, 'resource')
          const entry = entries[entries.length - 1]
          if (entry && entry.responseStart > 0 && entry.requestStart > 0) {
            const measured = entry.responseStart - entry.requestStart
            if (measured > 0) ttfbMs = measured
          }
        } catch {}

        this.snapshot.ttfbSamples.push({
          id,
          bytes: round.bytes,
          label: round.label,
          round: rIdx + 1,
          ttfbMs,
          totalMs: Math.max(ttfbMs, tEnd - t0)
        })
        completed++
        onProgress(completed / totalProbes)
        this.emit()
      })

      await Promise.all(tasks)
      if (rIdx < rounds.length - 1) await sleep(120, signal)
    }

    const ttfbs = this.snapshot.ttfbSamples.map((s) => s.ttfbMs)
    const stats = computeStats(ttfbs)
    this.snapshot.results.ttfb = {
      ...stats,
      count: ttfbs.length
    }
    this.emit()
  }

  async runDownloadPhase({ phase, threads, durationMs, warmupMs, token, testStartTime, signal, onProgress }) {
    const phaseAbort = new AbortController()
    const onParentAbort = () => phaseAbort.abort()
    signal.addEventListener('abort', onParentAbort, { once: true })

    const headers = this.buildAuthHeaders(token)
    // Estimate sensible per-request payload size safely under backend max_download_mb_per_req (default 64MB)
    const refMbps = this.snapshot.results.downloadSingle?.sustainedMbps || 80
    const targetChunkBytes = clamp(
      Math.round(((refMbps / threads) * 1024 * 1024 * 3) / 8),
      8 * 1024 * 1024,
      48 * 1024 * 1024
    )

    let totalBytes = 0
    let fatalError = null
    let phaseEnded = false

    // Start WS Loaded Ping during multi-thread & endurance download
    let stopLoadedPing = null
    let latestLoadedRtt = null
    if (phase !== 'download_single' && this.wsProbe) {
      stopLoadedPing = this.wsProbe.startContinuous(200, phaseAbort.signal, (rtt) => {
        latestLoadedRtt = rtt
        this.snapshot.liveRttMs = rtt
      })
    }

    const worker = async (workerId) => {
      let seq = 0
      while (!phaseEnded && !phaseAbort.signal.aborted) {
        seq++
        const url = `/api/download?bytes=${targetChunkBytes}&w=${workerId}_${seq}_${Date.now()}`
        try {
          const res = await fetch(url, {
            cache: 'no-store',
            headers,
            signal: phaseAbort.signal
          })
          if (!res.ok) {
            fatalError = new Error(await this.parseApiError(res))
            phaseEnded = true
            phaseAbort.abort()
            return
          }
          const reader = res.body.getReader()
          while (!phaseEnded && !phaseAbort.signal.aborted) {
            const { done, value } = await reader.read()
            if (done) break
            if (value && value.byteLength > 0) {
              totalBytes += value.byteLength
            }
          }
        } catch (err) {
          if (err?.name === 'AbortError' || phaseAbort.signal.aborted) return
          fatalError = err
          phaseEnded = true
          phaseAbort.abort()
          return
        }
      }
    }

    const phaseStart = performance.now()
    let lastSampleTime = phaseStart
    let lastSampleBytes = 0
    let emaMbps = 0
    const phaseSamples = []

    const workersPromise = Promise.all(
      Array.from({ length: threads }, (_, i) => worker(i + 1))
    )

    const sampleIntervalMs = phase === 'download_endurance' ? 250 : 150

    try {
      while (!phaseEnded) {
        await sleep(sampleIntervalMs, signal)
        const now = performance.now()
        const elapsed = now - phaseStart
        const dt = Math.max(1, now - lastSampleTime)
        const dBytes = totalBytes - lastSampleBytes

        const rawMbps = (dBytes * 8) / (dt * 1000)
        emaMbps = emaMbps === 0 ? rawMbps : emaMbps * 0.45 + rawMbps * 0.55

        lastSampleTime = now
        lastSampleBytes = totalBytes

        const sample = {
          t: Math.round(now - testStartTime),
          elapsedMs: Math.round(elapsed),
          mbps: emaMbps,
          rawMbps,
          rtt: latestLoadedRtt,
          phase
        }
        phaseSamples.push(sample)
        this.snapshot.timeline.push(sample)
        this.snapshot.liveMbps = emaMbps
        onProgress(elapsed / durationMs)
        this.emit()

        if (elapsed >= durationMs) {
          phaseEnded = true
          phaseAbort.abort()
          break
        }
      }
    } finally {
      phaseEnded = true
      phaseAbort.abort()
      signal.removeEventListener('abort', onParentAbort)
      await workersPromise.catch(() => {})
    }

    const pingSummary = stopLoadedPing ? stopLoadedPing() : null
    if (fatalError && phaseSamples.length < 4) {
      throw fatalError
    }
    if (signal.aborted) throw new DOMException('Aborted', 'AbortError')

    const steadySamples = phaseSamples.filter((s) => s.elapsedMs >= warmupMs)
    const evalList = steadySamples.length >= 4 ? steadySamples : phaseSamples
    const rawValues = evalList.map((s) => s.rawMbps)
    const smoothValues = evalList.map((s) => s.mbps)
    const stats = computeStats(rawValues)
    const sustainedMbps = trimmedMean(rawValues, 0.1)
    const peakMbps = Math.max(...smoothValues, ...(rawValues.length ? [Math.max(...rawValues)] : [0]))

    if (phase === 'download_single') {
      this.snapshot.results.downloadSingle = {
        sustainedMbps,
        peakMbps,
        bytes: totalBytes,
        durationMs: Math.round(performance.now() - phaseStart),
        threads
      }
    } else {
      const singleMbps = this.snapshot.results.downloadSingle?.sustainedMbps
      const scalingRatio = singleMbps && singleMbps > 0 ? sustainedMbps / singleMbps : null
      this.snapshot.results.downloadMulti = {
        sustainedMbps,
        peakMbps,
        minMbps: stats.min,
        cvPercent: stats.cv,
        bytes: totalBytes,
        durationMs: Math.round(performance.now() - phaseStart),
        threads,
        scalingRatio,
        isEndurance: phase === 'download_endurance'
      }
      if (pingSummary && pingSummary.stats.avg != null) {
        const idleAvg = this.snapshot.results.idlePing?.avg
        const bloat = gradeBufferbloat(idleAvg, pingSummary.stats.avg)
        this.snapshot.results.downloadLoadedPing = {
          avg: pingSummary.stats.avg,
          p95: pingSummary.stats.p95,
          jitter: pingSummary.jitter,
          deltaMs: bloat.deltaMs,
          grade: bloat.grade,
          tone: bloat.tone
        }
      }
    }
    this.emit()
  }

  async runUploadPhase({ threads, durationMs, warmupMs, token, testStartTime, signal, onProgress }) {
    const phaseAbort = new AbortController()
    const onParentAbort = () => phaseAbort.abort()
    signal.addEventListener('abort', onParentAbort, { once: true })

    // Size each upload chunk sensibly based on observed download throughput (2MB..24MB)
    const refMbps =
      this.snapshot.results.downloadMulti?.sustainedMbps ||
      this.snapshot.results.downloadSingle?.sustainedMbps ||
      60
    const chunkBytes = clamp(
      Math.round(((refMbps / threads) * 1024 * 1024 * 2.5) / 8),
      2 * 1024 * 1024,
      16 * 1024 * 1024
    )
    const payloadBlob = buildUploadBlob(chunkBytes)

    let totalBytes = 0
    let fatalError = null
    let phaseEnded = false

    let stopLoadedPing = null
    let latestLoadedRtt = null
    if (this.wsProbe) {
      stopLoadedPing = this.wsProbe.startContinuous(200, phaseAbort.signal, (rtt) => {
        latestLoadedRtt = rtt
        this.snapshot.liveRttMs = rtt
      })
    }

    const uploadOnce = () =>
      new Promise((resolve, reject) => {
        if (phaseEnded || phaseAbort.signal.aborted) {
          resolve()
          return
        }
        const xhr = new XMLHttpRequest()
        this.activeXhrs.add(xhr)
        let lastLoaded = 0

        xhr.open('POST', `/api/upload?t=${Date.now()}_${Math.random().toString(36).slice(2, 7)}`, true)
        if (token) xhr.setRequestHeader('X-Sun-Token', token)
        if (this.sessionId) xhr.setRequestHeader('X-Sun-Session', this.sessionId)

        xhr.upload.onprogress = (e) => {
          if (phaseEnded) return
          const delta = e.loaded - lastLoaded
          if (delta > 0) {
            totalBytes += delta
            lastLoaded = e.loaded
          }
        }

        xhr.onload = () => {
          this.activeXhrs.delete(xhr)
          if (xhr.status >= 200 && xhr.status < 300) {
            resolve()
          } else {
            let msg = `上传受限 (HTTP ${xhr.status})`
            try {
              const parsed = JSON.parse(xhr.responseText)
              if (parsed?.message) msg = parsed.message
            } catch {}
            reject(new Error(msg))
          }
        }

        xhr.onerror = () => {
          this.activeXhrs.delete(xhr)
          if (phaseEnded || phaseAbort.signal.aborted) resolve()
          else reject(new Error('上传连接中断'))
        }

        xhr.onabort = () => {
          this.activeXhrs.delete(xhr)
          resolve()
        }

        const abortHandler = () => {
          try { xhr.abort() } catch {}
        }
        phaseAbort.signal.addEventListener('abort', abortHandler, { once: true })

        xhr.send(payloadBlob)
      })

    const worker = async () => {
      while (!phaseEnded && !phaseAbort.signal.aborted) {
        try {
          await uploadOnce()
        } catch (err) {
          fatalError = err
          phaseEnded = true
          phaseAbort.abort()
          return
        }
      }
    }

    const phaseStart = performance.now()
    let lastSampleTime = phaseStart
    let lastSampleBytes = 0
    let emaMbps = 0
    const phaseSamples = []

    const workersPromise = Promise.all(Array.from({ length: threads }, () => worker()))

    try {
      while (!phaseEnded) {
        await sleep(150, signal)
        const now = performance.now()
        const elapsed = now - phaseStart
        const dt = Math.max(1, now - lastSampleTime)
        const dBytes = totalBytes - lastSampleBytes

        const rawMbps = (dBytes * 8) / (dt * 1000)
        emaMbps = emaMbps === 0 ? rawMbps : emaMbps * 0.45 + rawMbps * 0.55

        lastSampleTime = now
        lastSampleBytes = totalBytes

        const sample = {
          t: Math.round(now - testStartTime),
          elapsedMs: Math.round(elapsed),
          mbps: emaMbps,
          rawMbps,
          rtt: latestLoadedRtt,
          phase: 'upload'
        }
        phaseSamples.push(sample)
        this.snapshot.timeline.push(sample)
        this.snapshot.liveMbps = emaMbps
        onProgress(elapsed / durationMs)
        this.emit()

        if (elapsed >= durationMs) {
          phaseEnded = true
          phaseAbort.abort()
          break
        }
      }
    } finally {
      phaseEnded = true
      phaseAbort.abort()
      signal.removeEventListener('abort', onParentAbort)
      await workersPromise.catch(() => {})
    }

    const pingSummary = stopLoadedPing ? stopLoadedPing() : null
    if (fatalError && phaseSamples.length < 4) {
      throw fatalError
    }
    if (signal.aborted) throw new DOMException('Aborted', 'AbortError')

    const steadySamples = phaseSamples.filter((s) => s.elapsedMs >= warmupMs)
    const evalList = steadySamples.length >= 4 ? steadySamples : phaseSamples
    const rawValues = evalList.map((s) => s.rawMbps)
    const smoothValues = evalList.map((s) => s.mbps)
    const sustainedMbps = trimmedMean(rawValues, 0.1)
    const peakMbps = Math.max(...smoothValues, ...(rawValues.length ? [Math.max(...rawValues)] : [0]))

    this.snapshot.results.upload = {
      sustainedMbps,
      peakMbps,
      bytes: totalBytes,
      durationMs: Math.round(performance.now() - phaseStart),
      threads
    }

    if (pingSummary && pingSummary.stats.avg != null) {
      const idleAvg = this.snapshot.results.idlePing?.avg
      const bloat = gradeBufferbloat(idleAvg, pingSummary.stats.avg)
      this.snapshot.results.uploadLoadedPing = {
        avg: pingSummary.stats.avg,
        p95: pingSummary.stats.p95,
        jitter: pingSummary.jitter,
        deltaMs: bloat.deltaMs,
        grade: bloat.grade,
        tone: bloat.tone
      }
    }
    this.emit()
  }
}
