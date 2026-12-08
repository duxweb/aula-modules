// Shared UI helpers for AI admin pages: access hook resolution, API error
// mapping, key/value option serialization, and usage/date/duration formatting.

export const SWATCHES = ['#3b82f6', '#6366f1', '#8b5cf6', '#ec4899', '#f43f5e', '#f97316', '#eab308', '#10b981', '#14b8a6', '#06b6d4']

export function getUseAccess(runtime) {
  return runtime.lumi.useAccess ?? (() => () => true)
}

export function failureText(t, failure) {
  return t(
    'ai.error.' + (failure?.raw?.error ?? failure?.code ?? 'unknown'),
    failure?.message || 'Request failed',
  )
}

export function fieldErrors(failure) {
  return Object.fromEntries(
    (Array.isArray(failure?.errors) ? failure.errors : []).map(item => [item.path, item.message]),
  )
}

export function parseOptions(raw) {
  if (!raw || typeof raw !== 'string') return []
  try {
    const parsed = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return []
    return Object.entries(parsed).map(([name, value], idx) => ({
      _id: 'opt-' + idx,
      name,
      value: value == null ? '' : typeof value === 'string' ? value : JSON.stringify(value),
    }))
  }
  catch {
    return []
  }
}

export function serializeOptions(rows) {
  if (!Array.isArray(rows) || rows.length === 0) return ''
  const obj = {}
  for (const row of rows) {
    const key = String(row?.name ?? '').trim()
    if (!key) continue
    obj[key] = String(row?.value ?? '').trim()
  }
  return Object.keys(obj).length ? JSON.stringify(obj) : ''
}

export function formatISO(date) {
  const y = date.getFullYear()
  const m = String(date.getMonth() + 1).padStart(2, '0')
  const d = String(date.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

export function rangeForPreset(preset) {
  const now = new Date()
  const end = formatISO(now)
  const start = new Date(now)
  if (preset === 'today') return { start: end, end }
  if (preset === '7d') { start.setDate(start.getDate() - 6); return { start: formatISO(start), end } }
  if (preset === '30d') { start.setDate(start.getDate() - 29); return { start: formatISO(start), end } }
  if (preset === 'month') { start.setDate(1); return { start: formatISO(start), end } }
  start.setDate(start.getDate() - 6)
  return { start: formatISO(start), end }
}

export function trimDecimal(str) {
  return str.includes('.') ? str.replace(/\.?0+$/, '') : str
}

export function formatCompact(n) {
  const v = Number(n) || 0
  const abs = Math.abs(v)
  const sign = v < 0 ? '-' : ''
  if (abs >= 1_000_000_000) return sign + trimDecimal((abs / 1_000_000_000).toFixed(1)) + 'B'
  if (abs >= 1_000_000) return sign + trimDecimal((abs / 1_000_000).toFixed(1)) + 'M'
  if (abs >= 1_000) return sign + trimDecimal((abs / 1_000).toFixed(1)) + 'k'
  return String(v)
}

export function formatDuration(ms) {
  const v = Number(ms) || 0
  if (v <= 0) return '0 ms'
  if (v < 1_000) return `${Math.round(v)} ms`
  if (v < 10_000) return `${trimDecimal((v / 1_000).toFixed(2))} s`
  if (v < 60_000) return `${trimDecimal((v / 1_000).toFixed(1))} s`
  if (v < 3_600_000) {
    const totalSec = Math.round(v / 1_000)
    const min = Math.floor(totalSec / 60)
    const sec = totalSec % 60
    return sec === 0 ? `${min}m` : `${min}m ${sec}s`
  }
  const totalMin = Math.round(v / 60_000)
  const hr = Math.floor(totalMin / 60)
  const min = totalMin % 60
  return min === 0 ? `${hr}h` : `${hr}h ${min}m`
}

export function formatThroughput(tps) {
  const v = Number(tps) || 0
  if (v <= 0) return '0 tok/s'
  if (v >= 1_000) return `${formatCompact(v)} tok/s`
  return `${trimDecimal(v.toFixed(1))} tok/s`
}

export function usageSourceOptions(t) {
  return [
    { value: 'admin_chat', label: t('ai.usage.sourceAdmin', 'Admin chat') },
    { value: 'user_chat', label: t('ai.usage.sourceUser', 'User chat') },
    { value: 'external_api', label: t('ai.usage.sourceExternal', 'External API') },
    { value: 'embedding', label: t('ai.usage.sourceEmbedding', 'Embedding') },
  ]
}
