/**
 * Route diagnostics client (with real-time SSE hop streaming) & visual helpers.
 */

export function countryCodeToFlag(code) {
  if (!code || typeof code !== 'string' || code.length !== 2) return '🌐'
  const upper = code.toUpperCase()
  const codePoints = [...upper].map((ch) => 127397 + ch.charCodeAt(0))
  return String.fromCodePoint(...codePoints)
}

export function formatHopLocation(geo) {
  if (!geo) return ''
  const parts = []
  if (geo.country) parts.push(geo.country)
  if (geo.city && geo.city !== geo.country) {
    parts.push(geo.city)
  } else if (geo.region && geo.region !== geo.country) {
    parts.push(geo.region)
  }
  return parts.join(' · ')
}

export function carrierBadgeClass(tag) {
  if (!tag) return 'bg-slate-500/10 text-slate-600 dark:text-slate-300'
  if (tag.includes('CN2')) {
    return 'bg-amber-500/15 text-amber-700 dark:text-amber-300 border border-amber-500/30'
  }
  if (tag.includes('9929')) {
    return 'bg-violet-500/15 text-violet-700 dark:text-violet-300 border border-violet-500/30'
  }
  if (tag.includes('CMIN2')) {
    return 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border border-emerald-500/30'
  }
  if (tag.includes('CMI')) {
    return 'bg-sky-500/15 text-sky-700 dark:text-sky-300 border border-sky-500/25'
  }
  if (tag.includes('4837') || tag.includes('163') || tag.includes('CMNET')) {
    return 'bg-cyan-500/10 text-cyan-700 dark:text-cyan-300'
  }
  return 'bg-indigo-500/10 text-indigo-700 dark:text-indigo-300'
}

export function routeLineBadgeClass(line) {
  if (!line) return 'bg-slate-500/10 text-slate-600 dark:text-slate-300'
  if (line.code === 'CN2_GIA') {
    return 'bg-gradient-to-r from-amber-500/20 to-orange-500/20 text-amber-700 dark:text-amber-200 border border-amber-400/40 shadow-[0_0_14px_rgba(245,158,11,0.22)]'
  }
  if (line.code === 'CU_9929') {
    return 'bg-gradient-to-r from-violet-500/20 to-fuchsia-500/20 text-violet-700 dark:text-violet-200 border border-violet-400/40 shadow-[0_0_14px_rgba(139,92,246,0.22)]'
  }
  if (line.code === 'CM_CMIN2') {
    return 'bg-gradient-to-r from-emerald-500/20 to-teal-500/20 text-emerald-700 dark:text-emerald-200 border border-emerald-400/40 shadow-[0_0_14px_rgba(16,185,129,0.22)]'
  }
  if (line.code === 'CN2_GT') {
    return 'bg-amber-500/10 text-amber-700 dark:text-amber-300 border border-amber-500/25'
  }
  if (line.tier === 'intl') {
    return 'bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 border border-indigo-400/30'
  }
  return 'bg-sky-500/10 text-sky-700 dark:text-sky-300 border border-sky-500/20'
}

export function lossToneClass(loss) {
  if (loss == null || loss === 0) return 'text-emerald-600 dark:text-emerald-400'
  if (loss < 20) return 'text-amber-600 dark:text-amber-400'
  return 'text-rose-600 dark:text-rose-400'
}

/**
 * Streams real-time hop-by-hop updates from GET /api/trace/stream via fetch ReadableStream SSE.
 */
export async function streamRouteTrace({
  target = '',
  tool = 'mtr',
  proto = 'icmp',
  port = 443,
  cycles = 5,
  lang = 'zh',
  token = '',
  signal,
  onStart = () => {},
  onUpdate = () => {},
  onDone = () => {},
  onError = () => {}
}) {
  const params = new URLSearchParams()
  if (target && target.trim()) params.set('target', target.trim())
  params.set('tool', tool)
  params.set('proto', proto)
  if (proto === 'tcp' && port) params.set('port', String(port))
  if (tool === 'mtr') params.set('cycles', String(cycles))
  params.set('lang', lang)

  const headers = token ? { 'X-Sun-Token': token } : {}
  const res = await fetch(`/api/trace/stream?${params.toString()}`, {
    cache: 'no-store',
    headers,
    signal
  })

  const contentType = res.headers.get('content-type') || ''
  if (!res.ok || contentType.includes('application/json')) {
    const errData = await res.json().catch(() => null)
    throw new Error(errData?.message || `请求失败 (HTTP ${res.status})`)
  }

  const reader = res.body.getReader()
  const decoder = new TextDecoder('utf-8')
  let buffer = ''
  let currentEvent = 'message'
  let dataLines = []
  let receivedDone = false

  const dispatchEvent = () => {
    if (dataLines.length === 0) return
    const rawData = dataLines.join('\n')
    dataLines = []
    const evt = currentEvent
    currentEvent = 'message'

    let payload = null
    try {
      payload = JSON.parse(rawData)
    } catch {
      return
    }

    if (evt === 'start') {
      onStart(payload)
    } else if (evt === 'hop_update') {
      onUpdate(payload)
    } else if (evt === 'done') {
      receivedDone = true
      onDone(payload)
    } else if (evt === 'trace_error') {
      onError(payload?.message || '追踪失败')
    }
  }

  while (true) {
    const { done, value } = await reader.read()
    if (done) break

    buffer += decoder.decode(value, { stream: true })
    const lines = buffer.split(/\r?\n/)
    buffer = lines.pop() ?? ''

    for (const line of lines) {
      if (line === '') {
        dispatchEvent()
      } else if (line.startsWith('event:')) {
        currentEvent = line.slice(6).trim()
      } else if (line.startsWith('data:')) {
        dataLines.push(line.slice(5).trimStart())
      }
    }
  }

  if (buffer.startsWith('data:')) {
    dataLines.push(buffer.slice(5).trimStart())
  }
  dispatchEvent()

  if (!receivedDone && !signal?.aborted) {
    // Stream closed cleanly without explicit done event (only if error already sent)
  }
}
