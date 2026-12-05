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
  const normalized = String(text).replace(/<\/mark><mark>/g, '')
  const parts = normalized.split(/(<mark>[\s\S]*?<\/mark>)/g)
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

    const activePreset = (preset === 'compact' || preset === 'balanced' || preset === 'long' || preset === 'custom') ? preset : 'balanced'

    return h(Fragment, null,
      h(ui.LumiFormField, {
        label: t('knowledge.chunkGranularity', 'Chunk granularity'),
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

export const SHELF_LIST_STYLE = `
.kb-shelf{margin:calc(var(--lumi-space-4) * -1)}
.kb-shelf__row{display:flex;align-items:center;gap:var(--lumi-space-8);padding:var(--lumi-space-4) var(--lumi-space-5);transition:background-color .15s}
.kb-shelf__row+.kb-shelf__row{border-top:1px solid var(--border)}
.kb-shelf__row:hover{background:color-mix(in oklab,var(--muted) 42%,var(--card))}
.kb-shelf__spine{width:3px;height:2.25rem;flex:none;border-radius:999px}
.kb-shelf__tile{display:inline-flex;align-items:center;justify-content:center;width:2.25rem;height:2.25rem;flex:none;border-radius:var(--lumi-radius-control)}
.kb-shelf__main{display:flex;align-items:center;gap:var(--lumi-space-3);flex:1 1 auto;min-width:0}
.kb-shelf__main[data-clickable="true"]{cursor:pointer}
.kb-shelf__metrics{display:flex;align-items:center;gap:var(--lumi-space-4);flex:none;font-size:var(--lumi-fs-caption);color:var(--muted-foreground);font-variant-numeric:tabular-nums;white-space:nowrap}
.kb-shelf__metrics[data-clickable="true"]{cursor:pointer}
.kb-shelf__metric{display:inline-flex;align-items:baseline;gap:4px}
.kb-shelf__metric strong{font-weight:var(--lumi-font-weight-normal);color:var(--foreground);font-size:var(--lumi-fs-body)}
.kb-shelf__status{display:flex;align-items:center;flex:none}
.kb-shelf__actions{display:flex;align-items:center;gap:var(--lumi-space-1);flex:none}
@media (max-width:768px){
  .kb-shelf__row{flex-wrap:wrap;row-gap:var(--lumi-space-3);column-gap:var(--lumi-space-5)}
  .kb-shelf__metrics{order:3;flex-wrap:wrap;width:100%;padding-inline-start:calc(3px + var(--lumi-space-5) + 2.25rem + var(--lumi-space-3))}
}
`

function shelfSpineStyle(color) {
  if (color && /^#[0-9a-f]{6}$/i.test(color)) {
    return { backgroundColor: color }
  }
  return { backgroundColor: 'var(--border)' }
}

// Reusable flush Book-Spine Shelf List meant to sit directly inside
// LumiListPage's `results` surface without nested card borders.
export function createShelfList(runtime) {
  const { createElement: h } = runtime.React

  return function ShelfList({
    items,
    getKey = item => item.id,
    getAccent,
    onItemClick,
    renderIcon,
    renderTitle,
    renderSubtitle,
    renderMetrics,
    renderStatus,
    renderActions,
  }) {
    const clickable = typeof onItemClick === 'function'
    return h('div', { className: 'kb-shelf', role: 'list' },
      (items || []).map(item => h('div', {
        key: getKey(item),
        role: 'listitem',
        className: 'kb-shelf__row',
      },
      h('span', { className: 'kb-shelf__spine', style: shelfSpineStyle(getAccent ? getAccent(item) : item.color), 'aria-hidden': true }),
      h('div', {
        className: 'kb-shelf__main',
        'data-clickable': clickable ? 'true' : undefined,
        onClick: clickable ? () => onItemClick(item) : undefined,
      },
      renderIcon ? renderIcon(item) : null,
      h('div', { className: 'min-w-0 flex-1' },
        renderTitle ? renderTitle(item) : null,
        renderSubtitle ? renderSubtitle(item) : null)),
      renderMetrics
        ? h('div', {
            className: 'kb-shelf__metrics',
            'data-clickable': clickable ? 'true' : undefined,
            onClick: clickable ? () => onItemClick(item) : undefined,
          }, renderMetrics(item))
        : null,
      renderStatus
        ? h('div', { className: 'kb-shelf__status', onClick: e => e.stopPropagation() }, renderStatus(item))
        : null,
      renderActions
        ? h('div', { className: 'kb-shelf__actions', onClick: e => e.stopPropagation() }, renderActions(item))
        : null)))
  }
}
