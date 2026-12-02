/**
 * Route diagnostics client & visual helpers for MTR / TCP MTR / Traceroute + Hop GeoIP.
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
    return 'bg-amber-500/15 text-amber-700 dark:text-amber-300 border border-amber-500/25'
  }
  if (tag.includes('9929')) {
    return 'bg-violet-500/15 text-violet-700 dark:text-violet-300 border border-violet-500/25'
  }
  if (tag.includes('CMI')) {
    return 'bg-sky-500/15 text-sky-700 dark:text-sky-300 border border-sky-500/25'
  }
  if (tag.includes('4837') || tag.includes('163') || tag.includes('CMNET')) {
    return 'bg-cyan-500/10 text-cyan-700 dark:text-cyan-300'
  }
  return 'bg-indigo-500/10 text-indigo-700 dark:text-indigo-300'
}

export function lossToneClass(loss) {
  if (loss == null || loss === 0) return 'text-emerald-600 dark:text-emerald-400'
  if (loss < 20) return 'text-amber-600 dark:text-amber-400'
  return 'text-rose-600 dark:text-rose-400'
}

export async function runRouteTrace({
  target = '',
  tool = 'mtr',
  proto = 'icmp',
  port = 443,
  cycles = 5,
  lang = 'zh',
  token = '',
  signal
}) {
  const params = new URLSearchParams()
  if (target && target.trim()) params.set('target', target.trim())
  params.set('tool', tool)
  params.set('proto', proto)
  if (proto === 'tcp' && port) params.set('port', String(port))
  if (tool === 'mtr') params.set('cycles', String(cycles))
  params.set('lang', lang)

  const headers = token ? { 'X-Sun-Token': token } : {}
  const res = await fetch(`/api/trace?${params.toString()}`, {
    cache: 'no-store',
    headers,
    signal
  })
  const data = await res.json()
  if (!res.ok && !data?.message) {
    throw new Error(`HTTP ${res.status}`)
  }
  return data
}
