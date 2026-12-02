/**
 * Formatting and statistical helpers for Sun Looking Glass telemetry.
 */

export function formatBytes(bytes) {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / Math.pow(1024, idx)
  return `${val.toFixed(idx >= 2 ? 1 : 0)} ${units[idx]}`
}

export function formatSpeed(mbps) {
  if (mbps == null || Number.isNaN(mbps) || mbps < 0) {
    return { value: '0.00', unit: 'Mbps' }
  }
  if (mbps >= 1000) {
    return { value: (mbps / 1000).toFixed(2), unit: 'Gbps' }
  }
  if (mbps >= 100) {
    return { value: mbps.toFixed(1), unit: 'Mbps' }
  }
  return { value: mbps.toFixed(2), unit: 'Mbps' }
}

export function formatSpeedText(mbps) {
  const { value, unit } = formatSpeed(mbps)
  return `${value} ${unit}`
}

export function formatMs(ms, digits = 1) {
  if (ms == null || Number.isNaN(ms)) return '--'
  if (ms < 10) return ms.toFixed(Math.max(digits, 1))
  return ms.toFixed(digits)
}

export function percentile(values, p) {
  if (!values || values.length === 0) return null
  const sorted = [...values].sort((a, b) => a - b)
  if (sorted.length === 1) return sorted[0]
  const rank = (p / 100) * (sorted.length - 1)
  const low = Math.floor(rank)
  const high = Math.ceil(rank)
  if (low === high) return sorted[low]
  return sorted[low] + (sorted[high] - sorted[low]) * (rank - low)
}

export function computeStats(values) {
  if (!values || values.length === 0) {
    return { min: null, max: null, avg: null, p50: null, p95: null, stddev: null, cv: null }
  }
  const count = values.length
  let sum = 0
  let min = Infinity
  let max = -Infinity
  for (const v of values) {
    sum += v
    if (v < min) min = v
    if (v > max) max = v
  }
  const avg = sum / count
  let sqDiff = 0
  for (const v of values) {
    sqDiff += Math.pow(v - avg, 2)
  }
  const stddev = Math.sqrt(sqDiff / count)
  const cv = avg > 0 ? (stddev / avg) * 100 : 0
  return {
    min,
    max,
    avg,
    p50: percentile(values, 50),
    p95: percentile(values, 95),
    stddev,
    cv
  }
}

export function computeJitter(values) {
  if (!values || values.length < 2) return 0
  let sumDiff = 0
  for (let i = 1; i < values.length; i++) {
    sumDiff += Math.abs(values[i] - values[i - 1])
  }
  return sumDiff / (values.length - 1)
}

export function trimmedMean(values, trimRatio = 0.1) {
  if (!values || values.length === 0) return 0
  if (values.length < 6) {
    return values.reduce((a, b) => a + b, 0) / values.length
  }
  const sorted = [...values].sort((a, b) => a - b)
  const cut = Math.floor(sorted.length * trimRatio)
  const slice = sorted.slice(cut, sorted.length - cut)
  if (slice.length === 0) return sorted[Math.floor(sorted.length / 2)]
  return slice.reduce((a, b) => a + b, 0) / slice.length
}

/**
 * Grade Bufferbloat based on loaded latency inflation over idle baseline (ms).
 */
export function gradeBufferbloat(idleAvgMs, loadedAvgMs) {
  if (idleAvgMs == null || loadedAvgMs == null) {
    return { grade: '--', deltaMs: null, tone: 'neutral' }
  }
  const delta = Math.max(0, loadedAvgMs - idleAvgMs)
  if (delta <= 5) return { grade: 'A+', deltaMs: delta, tone: 'emerald' }
  if (delta <= 20) return { grade: 'A', deltaMs: delta, tone: 'emerald' }
  if (delta <= 50) return { grade: 'B', deltaMs: delta, tone: 'sky' }
  if (delta <= 120) return { grade: 'C', deltaMs: delta, tone: 'amber' }
  return { grade: 'D', deltaMs: delta, tone: 'rose' }
}

export function extractUrlToken() {
  try {
    const params = new URLSearchParams(window.location.search)
    return (params.get('token') || '').trim()
  } catch {
    return ''
  }
}
