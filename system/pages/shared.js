// Shared UI helpers for system admin pages: access hook resolution,
// date/duration formatting, and JSON key/value parameter serialization.

export function getUseAccess(runtime) {
  return runtime.lumi.useAccess ?? (() => () => true)
}

export function formatDuration(ms, zeroLabel = '0 ms') {
  const n = Number(ms) || 0
  if (n <= 0) return zeroLabel
  if (n < 1000) return `${n} ms`
  if (n < 60000) return `${(n / 1000).toFixed(n < 10000 ? 2 : 1)} s`
  return `${(n / 60000).toFixed(1)} m`
}

export function formatDateTime(value) {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return String(value)
  return date.toLocaleString()
}

export function parseParams(raw) {
  if (!raw || typeof raw !== 'string') return []
  try {
    const parsed = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return []
    return Object.entries(parsed).map(([name, value], idx) => ({
      _id: 'p-' + idx,
      name,
      value: value == null ? '' : typeof value === 'string' ? value : JSON.stringify(value),
    }))
  }
  catch {
    return []
  }
}

export function serializeParams(rows) {
  if (!Array.isArray(rows) || !rows.length) return ''
  const out = {}
  for (const row of rows) {
    const k = String(row?.name ?? '').trim()
    if (!k) continue
    out[k] = String(row?.value ?? '').trim()
  }
  return Object.keys(out).length ? JSON.stringify(out) : ''
}
