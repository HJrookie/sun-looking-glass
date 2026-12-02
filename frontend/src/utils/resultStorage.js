/**
 * Mode-scoped speedtest result persistence in localStorage with a strict 30-minute TTL.
 */

export const RESULT_TTL_MS = 30 * 60 * 1000 // 30 minutes
export const STORAGE_KEY = 'sun_lg_speed_results_v1'

function getDefaultStorage() {
  try {
    return typeof window !== 'undefined' ? window.localStorage : null
  } catch {
    return null
  }
}

function readAll(storage) {
  if (!storage) return {}
  try {
    const raw = storage.getItem(STORAGE_KEY)
    if (!raw) return {}
    const parsed = JSON.parse(raw)
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}

function writeAll(storage, map) {
  if (!storage) return false
  try {
    storage.setItem(STORAGE_KEY, JSON.stringify(map))
    return true
  } catch {
    return false
  }
}

function sanitizeSnapshot(snapshot) {
  return {
    status: 'completed',
    mode: snapshot.mode,
    currentPhase: null,
    phaseProgress: 1,
    overallProgress: 1,
    liveMbps: 0,
    liveRttMs: snapshot.liveRttMs ?? null,
    wsActive: Boolean(snapshot.wsActive),
    error: null,
    timeline: Array.isArray(snapshot.timeline) ? snapshot.timeline : [],
    ttfbSamples: Array.isArray(snapshot.ttfbSamples) ? snapshot.ttfbSamples : [],
    results: snapshot.results ? { ...snapshot.results } : {}
  }
}

export function saveModeResult(mode, snapshot, now = Date.now(), storage = getDefaultStorage()) {
  if (!mode || !snapshot || snapshot.status !== 'completed') return false
  const map = readAll(storage)

  // Prune expired entries across all modes on write
  for (const key of Object.keys(map)) {
    const entry = map[key]
    if (!entry || typeof entry.savedAt !== 'number' || now - entry.savedAt > RESULT_TTL_MS) {
      delete map[key]
    }
  }

  map[mode] = {
    savedAt: now,
    snapshot: sanitizeSnapshot(snapshot)
  }
  return writeAll(storage, map)
}

export function loadModeResult(mode, now = Date.now(), storage = getDefaultStorage()) {
  if (!mode) return { snapshot: null, savedAt: null, remainingMs: 0, expired: false }
  const map = readAll(storage)
  const entry = map[mode]
  if (!entry || !entry.snapshot || typeof entry.savedAt !== 'number') {
    return { snapshot: null, savedAt: null, remainingMs: 0, expired: false }
  }

  const age = now - entry.savedAt
  if (age < 0 || age > RESULT_TTL_MS) {
    delete map[mode]
    writeAll(storage, map)
    return { snapshot: null, savedAt: null, remainingMs: 0, expired: true }
  }

  return {
    snapshot: entry.snapshot,
    savedAt: entry.savedAt,
    remainingMs: RESULT_TTL_MS - age,
    expired: false
  }
}

export function clearModeResult(mode, storage = getDefaultStorage()) {
  if (!mode) return
  const map = readAll(storage)
  if (mode in map) {
    delete map[mode]
    writeAll(storage, map)
  }
}

export function getValidModes(now = Date.now(), storage = getDefaultStorage()) {
  const map = readAll(storage)
  const valid = {}
  let changed = false

  for (const key of Object.keys(map)) {
    const entry = map[key]
    if (!entry || typeof entry.savedAt !== 'number' || now - entry.savedAt > RESULT_TTL_MS || now - entry.savedAt < 0) {
      delete map[key]
      changed = true
    } else {
      valid[key] = entry.savedAt
    }
  }

  if (changed) {
    writeAll(storage, map)
  }
  return valid
}
