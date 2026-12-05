// Shared UI helpers for knowledge pages: domain scope resolution, safe Bleve
// <mark> highlighting, formatting, and human-friendly chunk granularity presets.

export const SWATCHES = [
  '#3b82f6', '#6366f1', '#8b5cf6', '#ec4899', '#f43f5e',
  '#f97316', '#eab308', '#10b981', '#14b8a6', '#06b6d4',
]

export const DEFAULT_SCOPES = [{
  key: 'general',
  label: 'General',
  label_key: 'knowledge.scopeGeneral',
  tone: 'neutral',
  allow_manual_create: true,
  builtin: true,
}]

export const CHUNK_PRESETS = {
  compact: { size: 400, overlap: 50 },
  balanced: { size: 800, overlap: 100 },
  long: { size: 1600, overlap: 200 },
}

export function detectChunkPreset(size, overlap) {
  const s = Number(size) || 800
  const o = overlap === undefined || overlap === null ? 100 : Number(overlap)
  if (s === 400 && o === 50) return 'compact'
  if (s === 800 && o === 100) return 'balanced'
  if (s === 1600 && o === 200) return 'long'
  return 'custom'
}

export function formatCompact(n) {
  const v = Number(n) || 0
  if (v >= 1000000) return (v / 1000000).toFixed(1).replace(/\.0$/, '') + 'M'
  if (v >= 1000) return (v / 1000).toFixed(1).replace(/\.0$/, '') + 'k'
  return String(v)
}

export function formatBytes(n) {
  const v = Number(n) || 0
  if (v >= 1024 * 1024) return (v / (1024 * 1024)).toFixed(1) + ' MB'
  if (v >= 1024) return (v / 1024).toFixed(1) + ' KB'
  return v + ' B'
}

export function resolveScope(t, scopeMap, scope) {
  const key = scope || 'general'
  const spec = scopeMap?.[key]
  const label = spec?.label_key
    ? t(spec.label_key, spec.label || key)
    : (spec?.label || (key === 'general' ? t('knowledge.scopeGeneral', 'General') : key))
  const tone = spec?.tone || (key === 'general' ? 'neutral' : 'brand')
  return { key, label, tone }
}

// Safely parse Bleve HTML <mark>...</mark> highlights into React nodes (no dangerouslySetInnerHTML).
export function renderHighlight(h, text) {
  if (!text) return null
  const parts = String(text).split(/(<mark>[\s\S]*?<\/mark>)/g)
  return parts.map((part, idx) => {
    if (part.startsWith('<mark>') && part.endsWith('</mark>')) {
      return h('mark', { key: idx, className: 'kb-ws__mark' }, part.slice(6, -7))
    }
    return part
  })
}

export function createChunkGranularityControl(runtime) {
  const { createElement: h, Fragment } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function ChunkGranularityControl({
    strategy,
    preset,
    chunkSize,
    chunkOverlap,
    delimiter,
    disabled,
    onPresetChange,
    onSizeChange,
    onOverlapChange,
    onDelimiterChange,
  }) {
    const { t } = ui.useUiText()

    if (strategy === 'qa') {
      return h('p', { className: 'm-0 text-label text-muted-foreground' },
        t('knowledge.chunkQaAutoHint', 'Each Q&A pair is indexed as an independent chunk automatically'))
    }

    const helpMap = {
      compact: t('knowledge.presetCompactHelp', 'About 400 chars/chunk (50 overlap) — best for FAQs, clauses, and pinpoint matches'),
      balanced: t('knowledge.presetBalancedHelp', 'About 800 chars/chunk (100 overlap) — recommended default balancing accuracy and context'),
      long: t('knowledge.presetLongHelp', 'About 1,600 chars/chunk (200 overlap) — best for guides, policies, and long-form docs'),
      custom: t('knowledge.presetCustomHelp', 'Customize max characters per chunk and overlap between adjacent chunks'),
    }
    const activePreset = helpMap[preset] ? preset : 'balanced'

    return h(Fragment, null,
      h(ui.LumiFormField, {
        label: t('knowledge.chunkGranularity', 'Chunk granularity'),
        help: helpMap[activePreset],
      },
      h(admin.LumiSegmented, {
        fullWidth: true,
        value: activePreset,
        options: [
          { value: 'compact', label: t('knowledge.presetCompact', 'Compact') },
          { value: 'balanced', label: t('knowledge.presetBalanced', 'Balanced') },
          { value: 'long', label: t('knowledge.presetLong', 'Long') },
          { value: 'custom', label: t('knowledge.presetCustom', 'Custom') },
        ],
        onChange: next => {
          if (disabled || !next) return
          if (CHUNK_PRESETS[next]) onPresetChange(next, CHUNK_PRESETS[next])
          else onPresetChange('custom', null)
        },
      })),
      activePreset === 'custom'
        ? h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
            h(ui.LumiFormField, {
              label: t('knowledge.chunkSize', 'Chunk size'),
              help: t('knowledge.chunkSizeHelp', 'Max characters per chunk (100–10,000)'),
              widget: 'NumberInput',
              fieldType: 'number',
              min: 100,
              max: 10000,
              step: 100,
              disabled,
              value: chunkSize,
              onChange: v => onSizeChange(v ?? 800),
            }),
            h(ui.LumiFormField, {
              label: t('knowledge.chunkOverlap', 'Chunk overlap'),
              help: t('knowledge.chunkOverlapHelp', 'Shared characters kept between adjacent chunks to preserve context'),
              widget: 'NumberInput',
              fieldType: 'number',
              min: 0,
              max: 5000,
              step: 50,
              disabled,
              value: chunkOverlap,
              onChange: v => onOverlapChange(v ?? 100),
            }))
        : null,
      strategy === 'delimiter'
        ? h(ui.LumiFormField, {
            label: t('knowledge.chunkDelimiter', 'Delimiter'),
            help: t('knowledge.chunkDelimiterHelp', 'Supports escaped newlines such as \\n\\n or ---'),
            disabled,
            value: delimiter,
            onChange: onDelimiterChange,
          })
        : null)
  }
}
