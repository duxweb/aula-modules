import { components, fieldLabel, formatDuration, options, refreshModes, request } from './shared.js'
import { filterControls, operators, runtimeFilterSchema } from './filters.js'

const formats = ['compact', 'currency', 'percent', 'duration', 'datetime', 'code']
const buckets = ['hour', 'day', 'week', 'month']
const chartTypes = [['bar', 'chart-column'], ['line', 'chart-line-data-01'], ['area', 'chart-bar-line'], ['pie', 'pie-chart'], ['funnel', 'filter'], ['table', 'table-01']]
const crons = [['hourly', '0 * * * *'], ['daily', '0 3 * * *'], ['weekly', '0 3 * * 1']]
const snapshotStates = ['pending', 'running', 'succeeded', 'failed']
const isDate = f => ['date', 'datetime'].includes(f?.type)
const isDim = f => ['dimension', 'both', ''].includes(f?.role ?? '')
const isMeasure = f => (f?.aggregations || []).some(op => !['count', 'count_distinct'].includes(op))

function findTreePath(nodes, target) {
  for (const node of nodes || []) {
    if (node.value === target) return [node.value]
    if (node.children?.length) {
      const sub = findTreePath(node.children, target)
      if (sub) return [node.value, ...sub]
    }
  }
  return null
}
const treePath = (nodes, target) => (!target ? [] : findTreePath(nodes, target) || [target])

function detailColumns(dataset) {
  const fields = dataset?.fields || []
  const defaults = fields.some(f => f.default_visible)
  return fields.filter(f => !defaults || f.default_visible).map(f => ({ kind: 'field', key: f.name, field: f.name, visible: true, sortable: !!f.sortable }))
}

function summaryDefaults(dataset) {
  const date = (dataset?.fields || []).find(f => isDate(f) && isDim(f))
  return { group_by: date ? [date.name] : [], time_bucket: date ? 'day' : '', metrics: [{ alias: 'count', field: '*', op: 'count', label: '' }], summary_formulas: [] }
}

function newReport(dataset) {
  return {
    name: '', slug: '', dataset_key: dataset?.key || '', joins: [], mode: 'detail', enabled: true, category: '', description: '', icon: 'chart-column',
    visibility: 'all', role_ids: [], columns: detailColumns(dataset), filters: [], filter_mode: 'and', runtime_filters: [], views: [],
    summary: summaryDefaults(dataset), chart: { enabled: false, type: 'bar', y_fields: [], show_table: true },
    refresh: { mode: 'realtime', cache_ttl_sec: 120, cron_expr: '0 3 * * *', timezone: '', retain_snapshots: 7 },
    publish: { enabled: false, menu_parent: 'data.reports', menu_sort: 50 },
  }
}

// Summary reports list their groups and metrics as field columns, followed by
// formula columns. Keeping them in sync preserves per-column display settings.
function syncSummary(d) {
  if (d.mode !== 'summary') return d
  const keys = [...(d.summary?.group_by || []), ...(d.summary?.metrics || []).map(m => m.alias)]
  const cols = d.columns || []
  const field = keys.map(key => cols.find(c => c.kind !== 'formula' && c.field === key) || { kind: 'field', key, field: key, visible: true, sortable: true })
  const formulas = cols.filter(c => c.kind === 'formula')
  const metrics = (d.summary?.metrics || []).map(m => m.alias)
  const chart = { ...d.chart }
  if (chart.enabled) {
    chart.x_field = d.summary?.group_by?.[0] || ''
    chart.y_fields = (chart.y_fields || []).filter(y => metrics.includes(y) || formulas.some(f => f.key === y))
    if (!chart.y_fields.length && metrics[0]) chart.y_fields = [metrics[0]]
    if (!chart.x_field || !chart.y_fields.length) chart.enabled = false
  }
  return { ...d, columns: [...field, ...formulas], chart }
}

const unfinished = f => f.operator !== 'is_null' && (f.value == null || f.value === '' || (Array.isArray(f.value) && (!f.value.length || f.value.some(v => v === '' || v == null))))
function cleanDraft(draft) {
  const out = JSON.parse(JSON.stringify(draft, (key, value) => key === '_row' ? undefined : value))
  // A condition still missing its value is left out until it is filled in.
  out.filters = (out.filters || []).filter(f => !unfinished(f))
  out.views = (out.views || []).map(v => ({ ...v, filters: (v.filters || []).filter(f => !unfinished(f)) }))
  return out
}

function hashSeed(text) {
  let h = 2166136261
  for (let i = 0; i < text.length; i++) h = Math.imul(h ^ text.charCodeAt(i), 16777619)
  return Math.abs(h)
}

function formatBucketDate(base, idx, bucket) {
  const d = new Date(base)
  if (bucket === 'hour') {
    d.setHours(d.getHours() - (9 - idx), 0, 0, 0)
    return d.toISOString().slice(0, 13).replace('T', ' ') + ':00'
  }
  if (bucket === 'week') {
    d.setDate(d.getDate() - (9 - idx) * 7)
    return d.toISOString().slice(0, 10)
  }
  if (bucket === 'month') {
    d.setMonth(d.getMonth() - (9 - idx), 1)
    return d.toISOString().slice(0, 7)
  }
  d.setDate(d.getDate() - (9 - idx))
  return d.toISOString().slice(0, 10)
}

function mockValue(col, fieldSpec, rowIdx, isSummary, timeBucket, t) {
  const name = col.field || col.key || ''
  const seed = hashSeed(name)
  const n = ((seed % 17) + rowIdx * 7 + 3)
  if (fieldSpec?.options?.length) {
    return fieldSpec.options[(rowIdx + seed) % fieldSpec.options.length].value
  }
  if (col.kind === 'formula') {
    if (col.format === 'percent') return +((65 + ((seed + rowIdx * 11) % 33)) + ((rowIdx * 3) % 10) / 10).toFixed(1)
    return Math.round(120 + ((seed + rowIdx * 43) % 880))
  }
  const kind = col.format || fieldSpec?.type || 'string'
  if (isSummary && timeBucket && isDate(fieldSpec)) {
    return formatBucketDate(new Date(2026, 10, 30, 15, 0, 0), rowIdx, timeBucket)
  }
  switch (kind) {
    case 'datetime': {
      const d = new Date(2026, 10, 30, 14, 50 - rowIdx * 4, (rowIdx * 17) % 60)
      return d.toISOString()
    }
    case 'date': {
      const d = new Date(2026, 10, 30 - rowIdx)
      return d.toISOString().slice(0, 10)
    }
    case 'bool':
      return rowIdx % 3 !== 0
    case 'percent':
      return +(40 + ((seed + rowIdx * 13) % 58) + (rowIdx % 5) * 0.2).toFixed(1)
    case 'duration':
    case 'duration_ms':
      return 180 + ((seed + rowIdx * 137) % 2400)
    case 'money':
    case 'currency':
      return +(((seed % 50) + rowIdx * 19.5 + 12.4) * 10).toFixed(2)
    case 'compact':
      return 1200 + ((seed + rowIdx * 2317) % 24000)
    case 'number':
      if (/(^|_)id$/i.test(name)) return (rowIdx % 4) + 1
      return 10 + ((seed + rowIdx * 29) % 420)
    case 'code':
      return name.toUpperCase().slice(0, 4) + '-' + String(1001 + rowIdx)
    default: {
      if (/status/i.test(name)) return rowIdx % 4 === 3 ? 'error' : 'success'
      if (/model/i.test(name)) return ['gpt-6.2-sol', 'claude-4.5', 'gemini-3-pro', 'gpt-6.1-terra'][rowIdx % 4]
      if (/source|channel/i.test(name)) return ['admin_chat', 'workflow', 'api', 'schedule'][rowIdx % 4]
      const base = fieldSpec ? fieldLabel(fieldSpec, t) : (col.label || name || 'Item')
      return base + ' ' + (rowIdx + 1)
    }
  }
}

function buildMockResult(draft, fields, page) {
  const isSummary = draft.mode === 'summary'
  const specOf = name => fields.find(f => f.name === name)
  const visibleCols = (draft.columns || []).filter(col => col.visible !== false)
  const metrics = draft.summary?.metrics || []
  const timeBucket = draft.summary?.time_bucket || ''
  const columns = visibleCols.map(col => {
    const f = col.kind === 'formula' ? null : specOf(col.field)
    const m = isSummary ? metrics.find(x => x.alias === col.field) : null
    const mf = m && m.field !== '*' ? specOf(m.field) : null
    return {
      name: col.key,
      label: col.label || m?.label || (f ? fieldLabel(f, page.t) : col.key),
      label_key: col.label || m?.label ? '' : f?.label_key,
      type: col.kind === 'formula' ? 'number' : m ? 'number' : (f?.type || 'string'),
      format: col.format || (m && m.op !== 'count' && m.op !== 'count_distinct' ? mf?.format : f?.format) || '',
      options: f?.options,
      dictionary: f?.dictionary,
      sortable: false,
    }
  })
  const count = 10
  const rows = Array.from({ length: count }, (_, rowIdx) => {
    const row = {}
    for (const col of visibleCols) {
      const f = col.kind === 'formula' ? null : specOf(col.field)
      const m = isSummary ? metrics.find(x => x.alias === col.field) : null
      if (m) {
        const mf = m.field !== '*' ? specOf(m.field) : null
        const sampleCol = { ...col, format: col.format || (m.op !== 'count' && m.op !== 'count_distinct' ? mf?.format : '') }
        const fakeSpec = m.op === 'count' || m.op === 'count_distinct' ? { name: m.alias, type: 'number' } : (mf || { name: m.alias, type: 'number' })
        row[col.key] = mockValue(sampleCol, fakeSpec, rowIdx, isSummary, '', page.t)
      } else {
        row[col.key] = mockValue(col, f, rowIdx, isSummary, timeBucket, page.t)
      }
    }
    return row
  })
  const totals = {}
  for (const col of visibleCols) {
    if (!col.summary_op || col.summary_op === 'none') continue
    const nums = rows.map(r => Number(r[col.key])).filter(Number.isFinite)
    if (col.summary_op === 'count') totals[col.key] = rows.length
    else if (col.summary_op === 'sum' && nums.length) totals[col.key] = +nums.reduce((a, b) => a + b, 0).toFixed(2)
    else if (col.summary_op === 'avg' && nums.length) totals[col.key] = +(nums.reduce((a, b) => a + b, 0) / nums.length).toFixed(2)
    else if (col.summary_op === 'min' && nums.length) totals[col.key] = Math.min(...nums)
    else if (col.summary_op === 'max' && nums.length) totals[col.key] = Math.max(...nums)
    else if (col.summary_op === 'formula' && nums.length) totals[col.key] = +(nums.reduce((a, b) => a + b, 0) / nums.length).toFixed(1)
  }
  return { columns, rows, totals, total: rows.length }
}

export default function (runtime) {
  const c = components(runtime)
  const { h, ui, admin, useState, useMemo, useEffect, usePage, useLoad, field, select, input, toggle, button, empty, style, Result } = c
  const FilterRow = filterControls(c, runtime)
  const icon = (name, size = 14) => h(ui.LumiIcon, { name, size })
  // LumiSegmented renders option labels as is, so an icon-only option names itself.
  const iconLabel = (name, label) => h('span', { role: 'img', 'aria-label': label, title: label }, icon(name, 15))
  const seg = (label, value, choices, onChange, extra = {}) => field(label, h(admin.LumiSegmented, { ariaLabel: label, value, options: choices, onChange, ...extra }))
  // An identifier may pass through invalid text while it is typed; only a valid, unused one is saved.
  function KeyInput({ value, taken, onCommit, ariaLabel }) {
    const [typed, setTyped] = useState(value)
    useEffect(() => setTyped(value), [value])
    const usable = v => v === value || (/^[A-Za-z_][A-Za-z0-9_]*$/.test(v) && !taken.includes(v))
    return h(ui.LumiInput, { value: typed, invalid: !usable(typed), className: 'rpt-mono', ariaLabel, onChange: v => {
      setTyped(v)
      if (v !== value && usable(v)) onCommit(v)
    } })
  }

  function Editor({ page: p, initial, datasets, functions, parents, roles }) {
    const { text } = p
    const [draft, setDraftRaw] = useState(() => syncSummary(initial ? { joins: [], ...initial } : newReport(datasets[0])))
    const setDraft = fn => setDraftRaw(cur => syncSummary(typeof fn === 'function' ? fn(cur) : fn))
    const [tab, setTab] = useState('query')
    const [sel, setSel] = useState(null)
    const [search, setSearch] = useState('')
    const [view, setView] = useState('')
    const [openMenu, setOpenMenu] = useState('')
    const [customCron, setCustomCron] = useState(false)
    const [formulaError, setFormulaError] = useState({})
    const payload = useMemo(() => cleanDraft(draft), [draft])
    const dataset = datasets.find(ds => ds.key === draft.dataset_key)
    const joins = draft.joins || []
    const relations = (dataset?.relations || []).filter(r => r.columns?.length)
    const fields = [...(dataset?.fields || []), ...relations.filter(r => joins.includes(r.key)).flatMap(r => r.columns)]
    const spec = name => fields.find(f => f.name === name)
    const label = name => { const f = spec(name); return f ? fieldLabel(f, p.t) : name }
    const summary = draft.summary || {}
    const metrics = summary.metrics || []
    const groups = summary.group_by || []
    const columns = draft.columns || []
    const isSummary = draft.mode === 'summary'
    const set = (name, value) => setDraft(cur => ({ ...cur, [name]: value }))
    const patch = (name, value) => setDraft(cur => ({ ...cur, [name]: { ...cur[name], ...value } }))
    const patchSummary = value => patch('summary', value)
    const filterable = fields.filter(f => f.filterable)

    /* 公式校验：每个计算列单独显示结果 */
    useEffect(() => {
      const checks = [
        ...(payload.columns || []).filter(col => col.kind === 'formula').map(col => [col.key, col.formula || '', 'row']),
        ...(payload.columns || []).filter(col => col.summary_op === 'formula').map(col => [col.key + ':total', col.summary_formula || '', 'summary']),
      ]
      if (!checks.length || !payload.dataset_key) { setFormulaError({}); return }
      const controller = new AbortController()
      const timer = setTimeout(async () => {
        const next = {}
        for (const [key, expression, layer] of checks) {
          if (!expression.trim()) { next[key] = text('formulaEmpty'); continue }
          try {
            const res = await request(p.lumi, 'formula/validate', 'POST', { draft: payload, expression, layer, key: key.replace(/:total$/, '') }, controller.signal)
            if (!res.valid) next[key] = res.error || text('invalidFormula')
          } catch (err) { if (!controller.signal.aborted) next[key] = err.message || text('invalidFormula') }
        }
        if (!controller.signal.aborted) setFormulaError(next)
      }, 350)
      return () => { clearTimeout(timer); controller.abort() }
    }, [payload, p.lumi])
    const hasFormulaError = Object.keys(formulaError).length > 0

    const previewReady = !!dataset && columns.length > 0 && (!isSummary || metrics.length > 0) && !hasFormulaError
    const [trial, setTrial] = useState({})
    const mockData = useMemo(() => previewReady ? buildMockResult(draft, fields, p) : null, [previewReady, draft, fields, p.locale])

    /* 变更 */
    const takenKeys = [...columns.map(c => c.key), ...metrics.map(m => m.alias), ...groups]
    const uniqueKey = base => {
      let key = base.replace(/[^A-Za-z0-9_]/g, '_') || 'col'
      for (let i = 2; takenKeys.includes(key); i++) key = base + '_' + i
      return key
    }
    const select_ = item => setSel(item)
    function addField(name) {
      const f = spec(name)
      if (!f) return
      if (!isSummary) {
        if (columns.some(col => col.field === name)) return
        const key = uniqueKey(name)
        set('columns', [...columns, { kind: 'field', key, field: name, visible: true, sortable: !!f.sortable }])
        return select_({ kind: 'column', key })
      }
      if (isMeasure(f)) {
        const op = (f.aggregations || []).find(a => !['count', 'count_distinct'].includes(a)) || 'count'
        const alias = uniqueKey(name)
        patchSummary({ metrics: [...metrics, { alias, field: name, op, label: '' }] })
        return select_({ kind: 'metric', key: alias })
      }
      if (groups.includes(name) || groups.length >= 2 || !isDim(f)) return
      patchSummary({ group_by: [...groups, name], time_bucket: summary.time_bucket || (isDate(f) ? 'day' : '') })
      select_({ kind: 'group', key: name })
    }
    // A used field is removed again; measures used several times lose every use.
    function removeField(name) {
      setSel(null)
      if (!isSummary) return set('columns', columns.filter(col => col.field !== name))
      patchSummary({ group_by: groups.filter(g => g !== name), metrics: metrics.filter(m => m.field !== name) })
    }
    function addFormula() {
      const key = uniqueKey('formula')
      set('columns', [...columns, { kind: 'formula', key, field: '', label: '', formula: '', visible: true, sortable: false }])
      select_({ kind: 'column', key })
    }
    const removeJoin = key => setDraft(cur => {
      const gone = name => typeof name === 'string' && name.startsWith(key + '__')
      const keepFilters = list => (list || []).filter(f => !gone(f.field))
      return {
        ...cur,
        joins: (cur.joins || []).filter(j => j !== key),
        columns: (cur.columns || []).filter(col => !gone(col.field)),
        filters: keepFilters(cur.filters),
        runtime_filters: (cur.runtime_filters || []).filter(n => !gone(n)),
        views: (cur.views || []).map(v => ({ ...v, filters: keepFilters(v.filters) })),
        summary: { ...cur.summary, group_by: (cur.summary?.group_by || []).filter(n => !gone(n)), metrics: (cur.summary?.metrics || []).filter(m => !gone(m.field)) },
      }
    })
    function changeDataset(key) {
      const next = newReport(datasets.find(ds => ds.key === key))
      setSel(null)
      setView('')
      setDraft(cur => ({ ...cur, dataset_key: key, joins: [], columns: cur.mode === 'detail' ? next.columns : [], summary: next.summary, chart: next.chart, views: [], filters: [], runtime_filters: [] }))
    }
    function changeMode(mode) {
      if (mode === draft.mode) return
      setSel(null)
      setDraft(cur => ({
        ...cur, mode,
        columns: mode === 'detail' ? detailColumns({ fields: (dataset?.fields || []) }) : [],
        summary: mode === 'summary' && !(cur.summary?.metrics || []).length ? summaryDefaults(dataset) : cur.summary,
        chart: { ...cur.chart, enabled: mode === 'summary' && cur.chart?.enabled },
      }))
    }

    /* 左栏：数据（合并为单一字段列表，不区分维度/指标标题） */
    const used = name => isSummary ? groups.includes(name) || metrics.some(m => m.field === name) : columns.some(col => col.field === name)
    const q = search.trim().toLowerCase()
    const match = f => !q || f.name.toLowerCase().includes(q) || fieldLabel(f, p.t).toLowerCase().includes(q)
    const token = f => h('span', { className: 'rpt-tk ' + (isMeasure(f) && !isDim(f) ? 'is-m' : 'is-d') }, isDate(f) ? icon('calendar-01', 13) : isMeasure(f) && !isDim(f) ? '#' : 'Aa')
    const fieldRow = f => h('button', { key: f.name, type: 'button', className: 'rpt-fi' + (used(f.name) ? ' is-used' : ''), 'aria-pressed': used(f.name), onClick: () => used(f.name) ? removeField(f.name) : addField(f.name) },
      token(f), h('b', null, fieldLabel(f, p.t)), used(f.name) ? h('span', { className: 'rpt-ck' }, icon('tick-02')) : h('code', null, f.name))
    const own = dataset?.fields || []
    const visibleOwn = own.filter(match)
    const fieldsPanel = h(admin.LumiDashboardCard, { title: text('data') },
      h('div', { className: 'rpt-stack-sm' },
        select(draft.dataset_key, datasets.map(ds => ({ value: ds.key, label: fieldLabel(ds, p.t) })), changeDataset, { ariaLabel: text('dataset') }),
        h(ui.LumiInput, { value: search, onChange: setSearch, placeholder: text('searchFields'), ariaLabel: text('searchFields') }),
        visibleOwn.length > 0 && h('div', { className: 'rpt-fgroup' }, visibleOwn.map(fieldRow)),
        relations.map(r => joins.includes(r.key)
          ? h('div', { key: r.key, className: 'rpt-fgroup' },
            h('div', { className: 'rpt-fgroup-title rpt-between' }, fieldLabel(r, p.t),
              button('', 'delete-02', () => removeJoin(r.key), { size: 'sm', appearance: 'ghost', shape: 'square', ariaLabel: text('removeRelation') })),
            r.columns.filter(match).map(fieldRow))
          : h('button', { key: r.key, type: 'button', className: 'rpt-fi is-join', onClick: () => set('joins', [...joins, r.key]) },
            h('span', { className: 'rpt-tk is-add' }, icon('plus-sign', 13)), h('b', null, text('relate') + ' ' + fieldLabel(r, p.t)), h('code', null, r.field)))))

    /* 中间：查询栏（使用通用 LumiTag + LumiButton） */
    const fieldIcon = f => isDate(f) ? 'calendar-01' : isMeasure(f) && !isDim(f) ? 'hashtag' : 'text'
    const tag = (item, tagLabel, tagIcon, onRemove, extra = '') => {
      const active = sel?.kind === item.kind && sel?.key === item.key
      return h(ui.LumiTag, {
        key: item.kind + ':' + item.key,
        label: tagLabel,
        icon: tagIcon,
        size: 'sm',
        checkable: true,
        checked: active,
        closable: Boolean(onRemove),
        className: extra.trim() || undefined,
        onCheckedChange: () => select_(item),
        onClose: onRemove
          ? () => {
              onRemove()
              if (active) setSel(null)
            }
          : undefined,
      })
    }
    const plus = (onClick, disabled) => h(ui.LumiButton, {
      key: 'add',
      size: 'sm',
      appearance: 'dashed',
      shape: 'square',
      icon: 'plus-sign',
      ariaLabel: text('add'),
      disabled: Boolean(disabled),
      onClick,
    })
    const filterText = f => {
      const v = Array.isArray(f.value) ? f.value.join(' ~ ') : f.operator === 'relative_date' ? text(f.value) : f.value
      return [label(f.field), text(f.operator), f.operator === 'is_null' ? '' : String(v ?? '')].filter(Boolean).join(' ')
    }
    const toggleRuntimeFilter = name => {
      const cur = draft.runtime_filters || []
      if (cur.includes(name)) {
        set('runtime_filters', cur.filter(n => n !== name))
        if (sel?.kind === 'runtime' && sel?.key === name) setSel(null)
      } else {
        set('runtime_filters', [...cur, name])
      }
    }
    const menuItems = (choices, onPick, isActive) => choices.length
      ? choices.map(f => {
        const active = Boolean(isActive?.(f))
        return h('button', {
          key: f.name,
          type: 'button',
          className: 'rpt-fi' + (active ? ' is-used' : ''),
          'aria-pressed': isActive ? active : undefined,
          onClick: () => onPick(f),
        }, token(f), h('b', null, fieldLabel(f, p.t)), active ? h('span', { className: 'rpt-ck' }, icon('tick-02')) : h('code', null, f.name))
      })
      : [h(ui.LumiEmpty, { key: 'empty', size: 'sm', surface: 'plain', title: text('noFields') })]
    const plusMenu = (menuKey, menuLabel, disabled, items) => disabled
      ? plus(undefined, true)
      : h(ui.LumiPopover, {
        key: 'pick-' + menuKey,
        open: openMenu === menuKey,
        onOpenChange: open => setOpenMenu(open ? menuKey : ''),
        align: 'start',
        side: 'bottom',
        width: 'sm',
        ariaLabel: menuLabel,
        trigger: plus(undefined, false),
      }, h('div', { className: 'rpt-popover-list' }, items))

    const groupDropdown = plusMenu('group', text('groups'), groups.length >= 2,
      menuItems(fields.filter(f => isDim(f) && !groups.includes(f.name)), f => { addField(f.name); setOpenMenu('') }))
    const metricDropdown = plusMenu('metric', text('metricsShort'), false, [
      h('button', {
        key: '__count',
        type: 'button',
        className: 'rpt-fi',
        onClick: () => {
          const alias = uniqueKey('count')
          patchSummary({ metrics: [...metrics, { alias, field: '*', op: 'count', label: '' }] })
          select_({ kind: 'metric', key: alias })
          setOpenMenu('')
        },
      }, h('span', { className: 'rpt-tk is-m' }, 'Σ'), h('b', null, text('countAll'))),
      h('button', { key: '__formula', type: 'button', className: 'rpt-fi', onClick: () => { addFormula(); setOpenMenu('') } },
        h('span', { className: 'rpt-tk is-x' }, 'ƒ'), h('b', null, text('formulaCol'))),
      ...menuItems(fields.filter(isMeasure), f => { addField(f.name); setOpenMenu('') }),
    ])
    const columnDropdown = plusMenu('column', text('columnsShort'), false, [
      h('button', { key: '__formula', type: 'button', className: 'rpt-fi', onClick: () => { addFormula(); setOpenMenu('') } },
        h('span', { className: 'rpt-tk is-x' }, 'ƒ'), h('b', null, text('formulaCol'))),
      ...menuItems(fields.filter(f => !used(f.name)), f => { addField(f.name); setOpenMenu('') }),
    ])
    const fixedFilterDropdown = plusMenu('filter', text('fixedFilters'), !filterable.length,
      menuItems(filterable, f => {
        const nextIndex = (draft.filters || []).length
        set('filters', [...(draft.filters || []), { field: f.name, operator: operators(f)[0], value: '' }])
        select_({ kind: 'filter', key: String(nextIndex) })
        setOpenMenu('')
      }))
    const runtimeDropdown = plusMenu('runtime', text('viewerFilters'), !filterable.length,
      menuItems(filterable, f => toggleRuntimeFilter(f.name), f => (draft.runtime_filters || []).includes(f.name)))

    const formulaCols = columns.filter(col => col.kind === 'formula')
    const shelves = [
      isSummary && [text('groups'), [
        ...groups.map(g => {
          const suffix = isDate(spec(g)) && summary.time_bucket ? ' / ' + text(summary.time_bucket) : ''
          return tag({ kind: 'group', key: g }, label(g) + suffix, fieldIcon(spec(g)), () => patchSummary({ group_by: groups.filter(x => x !== g) }))
        }),
        groupDropdown,
      ]],
      isSummary && [text('metricsShort'), [
        ...metrics.map(m => tag(
          { kind: 'metric', key: m.alias },
          (m.label || (m.field === '*' ? text('countAll') : label(m.field))) + ' / ' + text(m.op),
          'chart-column',
          metrics.length > 1 ? () => patchSummary({ metrics: metrics.filter(x => x.alias !== m.alias) }) : undefined,
        )),
        ...formulaCols.map(col => tag(
          { kind: 'column', key: col.key },
          col.label || col.key,
          'function',
          () => set('columns', columns.filter(x => x.key !== col.key)),
          formulaError[col.key] ? 'rpt-tag-err' : '',
        )),
        metricDropdown,
      ]],
      !isSummary && [text('columnsShort'), [
        ...columns.map(col => tag(
          { kind: 'column', key: col.key },
          col.kind === 'formula' ? (col.label || col.key) : (col.label || label(col.field)),
          col.kind === 'formula' ? 'function' : fieldIcon(spec(col.field)),
          () => set('columns', columns.filter(x => x.key !== col.key)),
          (formulaError[col.key] ? 'rpt-tag-err ' : '') + (col.visible === false ? 'rpt-tag-off' : ''),
        )),
        columnDropdown,
      ]],
      [text('fixedFilters'), [
        ...(draft.filters || []).map((f, i) => tag(
          { kind: 'filter', key: String(i) },
          filterText(f),
          'filter',
          () => set('filters', draft.filters.filter((_, j) => j !== i)),
        )),
        fixedFilterDropdown,
      ]],
      [text('viewerFilters'), [
        ...(draft.runtime_filters || []).map(n => tag(
          { kind: 'runtime', key: n },
          label(n),
          'filter',
          () => set('runtime_filters', draft.runtime_filters.filter(x => x !== n)),
        )),
        runtimeDropdown,
      ]],
      [text('views'), [
        ...(draft.views || []).map((v, i) => tag(
          { kind: 'view', key: String(i) },
          v.label || v.key,
          'layers-01',
          () => {
            set('views', draft.views.filter((_, j) => j !== i))
            if (view === v.key) setView('')
          },
        )),
        plus(() => {
          const n = (draft.views || []).length + 1
          const f = filterable[0]
          let id = n
          while ((draft.views || []).some(v => v.key === 'view_' + id)) id++
          set('views', [...(draft.views || []), { key: 'view_' + id, label: text('viewsShort') + ' ' + n, filters: f ? [{ field: f.name, operator: operators(f)[0], value: '' }] : [] }])
          select_({ kind: 'view', key: String(n - 1) })
        }, !filterable.length),
      ]],
    ].filter(Boolean)
    const queryCard = h(admin.LumiDashboardCard, {
      title: text('query'),
      action: h(admin.LumiSegmented, { ariaLabel: text('mode'), value: draft.mode, options: options(['detail', 'summary'], text), onChange: changeMode }),
    }, h('div', { className: 'rpt-shelves' }, shelves.map(([name, items]) => h('div', { key: name, className: 'rpt-shelf' }, h('span', null, name), h('div', { className: 'rpt-chips' }, items)))))

    /* 中间：数据演示（模拟 10 行 + 干净单行汇总工具栏） */
    const chart = draft.chart || {}
    const chartType = chart.enabled ? chart.type || 'bar' : 'table'
    const chartable = isSummary && groups.length > 0 && metrics.length > 0
    const setChart = type => patch('chart', type === 'table' ? { enabled: false } : { enabled: true, type, x_field: groups[0], y_fields: chart.y_fields?.length ? chart.y_fields : [metrics[0]?.alias] })
    const yChoices = [...metrics.map(m => ({ value: m.alias, label: m.label || (m.field === '*' ? text('countAll') : label(m.field)) })), ...formulaCols.map(col => ({ value: col.key, label: col.label || col.key }))]
    const trialControls = (draft.runtime_filters || []).filter(n => spec(n))
    const trialSchema = useMemo(() => runtimeFilterSchema(fields, draft.runtime_filters, p.t), [fields, draft.runtime_filters, p.locale])
    const hasSubBar = (draft.views || []).length > 0 || (chartable && chart.enabled && yChoices.length > 0)
    const previewCard = h(admin.LumiDashboardCard, {
      title: text('preview'),
      action: chartable
        ? h('div', { className: 'rpt-tools rpt-nowrap' },
          h(admin.LumiSegmented, {
            ariaLabel: text('chartType'),
            value: chartType,
            onChange: setChart,
            options: chartTypes.map(([type, name]) => ({ value: type, label: iconLabel(name, text(type === 'table' ? 'tableOnly' : type)) })),
          }))
        : undefined,
    }, h('div', { className: 'rpt-stack-sm' },
      hasSubBar && h('div', { className: 'rpt-preview-bar' },
        (draft.views || []).length > 0
          ? h(admin.LumiSegmented, { ariaLabel: text('viewsShort'), value: view, options: [{ value: '', label: text('all') }, ...draft.views.map(v => ({ value: v.key, label: v.label || v.key }))], onChange: setView })
          : h('span'),
        chartable && chart.enabled && yChoices.length > 0 && h('div', { className: 'rpt-series-pick' },
          h('span', null, text('yFields')),
          h(ui.LumiMultiSelect, { value: chart.y_fields || [], options: yChoices, onChange: v => patch('chart', { y_fields: v }), ariaLabel: text('yFields') }))),
      previewReady && trialControls.length > 0 && h(admin.LumiFilterBar, { schema: trialSchema, applyMode: 'immediate', inline: true, className: 'lumi-list-page__inline-filters', value: trial, onChange: setTrial }),
      !previewReady
        ? empty(p, text(hasFormulaError ? 'invalidFormula' : 'previewHint'))
        : h(Result, { page: p, definition: draft, fields, result: mockData, size: 10, drill: false, embedded: true })))

    /* 右栏：属性 */
    const editColumn = (key, change) => set('columns', columns.map(col => col.key === key ? { ...col, ...change } : col))
    const formatSelect = (value, onChange) => field(text('format'), select(value || '', [{ value: '', label: text('auto') }, ...options(formats, text)], onChange, { ariaLabel: text('format') }))
    const alignSeg = (value, onChange) => seg(text('align'), value || 'left', options(['left', 'center', 'right'], text), onChange)
    const columnFor = key => columns.find(col => col.kind !== 'formula' && col.field === key)
    const variables = isSummary ? [...groups, ...metrics.map(m => m.alias)] : fields.map(f => f.name)
    const formulaEditor = (value, onChange, errorKey) => h('div', { className: 'rpt-stack-sm' },
      field(text('formula'), h(ui.LumiTextarea, { className: 'rpt-mono', value: value || '', rows: 3, autoResize: true, invalid: !!formulaError[errorKey], spellCheck: false, onChange, ariaLabel: text('formula') })),
      h('div', { className: 'rpt-valid ' + (formulaError[errorKey] ? 'is-bad' : 'is-ok') }, formulaError[errorKey] || (value ? text('valid') : '')),
      h('div', { className: 'rpt-insert' }, variables.map(v => h('button', { key: v, type: 'button', onClick: () => onChange((value || '') + v) }, v))),
      h('div', { className: 'rpt-insert is-fn' }, functions.map(fn => h('button', { key: fn, type: 'button', onClick: () => onChange((value || '') + fn + '(') }, fn))))
    const removeBtn = onClick => button('', 'delete-02', () => { onClick(); setSel(null) }, { size: 'sm', appearance: 'ghost', shape: 'square', ariaLabel: text('delete') })

    let inspectorTitle = text('properties')
    let inspectorAction = null
    let inspectorBody = h(ui.LumiEmpty, { size: 'sm', surface: 'plain', title: text('pickItem') })
    const kind = sel?.kind
    if (kind === 'group' && groups.includes(sel.key)) {
      inspectorTitle = text('groups')
      inspectorAction = removeBtn(() => patchSummary({ group_by: groups.filter(g => g !== sel.key) }))
      const col = columnFor(sel.key) || {}
      inspectorBody = h('div', { className: 'rpt-stack-sm' },
        field(text('field'), select(sel.key, fields.filter(f => isDim(f) && (f.name === sel.key || !groups.includes(f.name))).map(f => ({ value: f.name, label: fieldLabel(f, p.t) })), name => {
          patchSummary({ group_by: groups.map(g => g === sel.key ? name : g) })
          select_({ kind: 'group', key: name })
        }, { ariaLabel: text('field') })),
        isDate(spec(sel.key)) && seg(text('timeBucket'), summary.time_bucket || '', [{ value: '', label: text('none') }, ...options(buckets, text)], v => patchSummary({ time_bucket: v })),
        field(text('label'), input(col.label, v => editColumn(col.key, { label: v }), { placeholder: label(sel.key) })),
        alignSeg(col.align, v => editColumn(col.key, { align: v })))
    } else if (kind === 'metric' && metrics.some(m => m.alias === sel.key)) {
      const m = metrics.find(x => x.alias === sel.key)
      const col = columnFor(m.alias) || {}
      // A rename moves the column settings and chart series in the same update,
      // so syncSummary never sees the metric and its column disagree.
      const editMetric = change => {
        const next = { ...m, ...change }
        const renamed = change.alias !== undefined && change.alias !== m.alias
        setDraft(cur => ({
          ...cur,
          summary: { ...cur.summary, metrics: (cur.summary?.metrics || []).map(x => x.alias === m.alias ? next : x) },
          ...(renamed && {
            columns: (cur.columns || []).map(c2 => c2.kind !== 'formula' && c2.field === m.alias ? { ...c2, key: change.alias, field: change.alias } : c2),
            chart: { ...cur.chart, y_fields: (cur.chart?.y_fields || []).map(y => y === m.alias ? change.alias : y) },
          }),
        }))
        if (renamed) select_({ kind: 'metric', key: change.alias })
      }
      const aggs = m.field === '*' ? ['count'] : spec(m.field)?.aggregations || []
      inspectorTitle = text('metricsShort')
      inspectorAction = removeBtn(() => patchSummary({ metrics: metrics.filter(x => x.alias !== m.alias) }))
      inspectorBody = h('div', { className: 'rpt-stack-sm' },
        field(text('label'), input(m.label, v => editMetric({ label: v }), { placeholder: m.field === '*' ? text('countAll') : label(m.field) })),
        field(text('field'), select(m.field, [{ value: '*', label: text('countAll') }, ...fields.filter(f => f.aggregations?.length).map(f => ({ value: f.name, label: fieldLabel(f, p.t) }))], name => {
          const op = name === '*' ? 'count' : (spec(name)?.aggregations || []).find(a => !['count', 'count_distinct'].includes(a)) || 'count'
          editMetric({ field: name, op })
        }, { ariaLabel: text('field') })),
        aggs.length > 1 && seg(text('aggregation'), m.op, options(aggs, text), v => editMetric({ op: v })),
        field(text('alias'), h(KeyInput, { value: m.alias, taken: takenKeys, onCommit: alias => editMetric({ alias }), ariaLabel: text('alias') })),
        formatSelect(col.format, v => editColumn(col.key, { format: v })),
        alignSeg(col.align, v => editColumn(col.key, { align: v })))
    } else if (kind === 'column' && columns.some(col => col.key === sel.key)) {
      const col = columns.find(x => x.key === sel.key)
      const totals = isSummary ? ['none', 'formula'] : ['none', ...(col.kind === 'formula' ? [] : (spec(col.field)?.aggregations || []).filter(v => v !== 'count_distinct')), 'formula']
      inspectorTitle = col.kind === 'formula' ? text('formulaCol') : text('columnsShort')
      inspectorAction = removeBtn(() => set('columns', columns.filter(x => x.key !== col.key)))
      inspectorBody = h('div', { className: 'rpt-stack-sm' },
        col.kind !== 'formula' && field(text('field'), select(col.field, fields.map(f => ({ value: f.name, label: fieldLabel(f, p.t) })), name => editColumn(col.key, { field: name, sortable: !!spec(name)?.sortable }), { ariaLabel: text('field') })),
        field(text('label'), input(col.label, v => editColumn(col.key, { label: v }), { placeholder: col.kind === 'formula' ? col.key : label(col.field) })),
        col.kind === 'formula' && field(text('key'), h(KeyInput, { value: col.key, taken: takenKeys, ariaLabel: text('key'), onCommit: key => {
          editColumn(col.key, { key })
          select_({ kind: 'column', key })
        } })),
        col.kind === 'formula' && formulaEditor(col.formula, v => editColumn(col.key, { formula: v }), col.key),
        formatSelect(col.format, v => editColumn(col.key, { format: v })),
        alignSeg(col.align, v => editColumn(col.key, { align: v })),
        field(text('totals'), select(col.summary_op || 'none', options(totals, text), v => editColumn(col.key, { summary_op: v }), { ariaLabel: text('totals') })),
        col.summary_op === 'formula' && formulaEditor(col.summary_formula, v => editColumn(col.key, { summary_formula: v }), col.key + ':total'),
        !isSummary && toggle(text('visible'), col.visible !== false, v => editColumn(col.key, { visible: v })),
        col.kind !== 'formula' && spec(col.field)?.sortable && toggle(text('sortable'), col.sortable, v => editColumn(col.key, { sortable: v })))
    } else if (kind === 'filter' && draft.filters?.[Number(sel.key)]) {
      const i = Number(sel.key)
      inspectorTitle = text('fixedFilters')
      inspectorAction = removeBtn(() => set('filters', draft.filters.filter((_, j) => j !== i)))
      inspectorBody = h('div', { className: 'rpt-stack-sm' },
        h(FilterRow, { page: p, fields: filterable, filter: draft.filters[i], onChange: change => set('filters', draft.filters.map((f, j) => j === i ? { ...f, ...change } : f)) }),
        draft.filters.length > 1 && seg(text('filterMode'), draft.filter_mode || 'and', options(['and', 'or'], text), v => set('filter_mode', v)))
    } else if (kind === 'runtime' && (draft.runtime_filters || []).includes(sel.key)) {
      inspectorTitle = text('viewerFilters')
      inspectorAction = removeBtn(() => set('runtime_filters', draft.runtime_filters.filter(n => n !== sel.key)))
      inspectorBody = field(text('field'), select(sel.key, filterable.filter(f => f.name === sel.key || !draft.runtime_filters.includes(f.name)).map(f => ({ value: f.name, label: fieldLabel(f, p.t) })), name => {
        set('runtime_filters', draft.runtime_filters.map(n => n === sel.key ? name : n))
        select_({ kind: 'runtime', key: name })
      }, { ariaLabel: text('field') }))
    } else if (kind === 'view' && draft.views?.[Number(sel.key)]) {
      const i = Number(sel.key)
      const v = draft.views[i]
      const editView = change => set('views', draft.views.map((x, j) => j === i ? { ...x, ...change } : x))
      inspectorTitle = text('views')
      inspectorAction = removeBtn(() => { set('views', draft.views.filter((_, j) => j !== i)); if (view === v.key) setView('') })
      inspectorBody = h('div', { className: 'rpt-stack-sm' },
        field(text('label'), input(v.label, x => editView({ label: x }))),
        (v.filters || []).map((f, j) => h('div', { key: j, className: 'rpt-subcard' },
          h(FilterRow, { page: p, fields: filterable, filter: f, onChange: change => editView({ filters: v.filters.map((x, k) => k === j ? { ...x, ...change } : x) }) }),
          h('span', { className: 'rpt-subcard-remove' }, button('', 'delete-02', () => editView({ filters: v.filters.filter((_, k) => k !== j) }), { size: 'sm', appearance: 'ghost', shape: 'square', ariaLabel: text('remove') })))),
        filterable.length > 0 && button(text('addCondition'), 'plus-sign', () => editView({ filters: [...(v.filters || []), { field: filterable[0].name, operator: operators(filterable[0])[0], value: '' }] }), { size: 'sm' }))
    }
    const inspector = h(admin.LumiDashboardCard, { title: inspectorTitle, action: inspectorAction }, inspectorBody)

    const querySection = h('div', { className: 'rpt-studio' }, fieldsPanel, h('div', { className: 'rpt-stack' }, queryCard, previewCard), inspector)

    /* 信息（主次两栏：左侧基本信息与刷新策略，右侧发布与权限） */
    const refresh = draft.refresh || {}
    const publish = draft.publish || {}
    const matchedPreset = crons.find(([, expr]) => expr === refresh.cron_expr)?.[0]
    const cronPreset = customCron || !matchedPreset ? 'custom' : matchedPreset
    const snapshots = useLoad(p, signal => request(p.lumi, 'definitions/' + initial.id + '/snapshots', 'GET', undefined, signal), [initial?.id, tab], { enabled: !!initial?.id && tab === 'delivery' && refresh.mode === 'scheduled', inline: true })
    const modeIcons = { realtime: 'flash', cached: 'timer-01', scheduled: 'layers-01' }

    const reportInfoCard = h(admin.LumiDashboardCard, { title: text('basicInfo') },
      h('div', { className: 'rpt-stack' },
        h('div', { className: 'rpt-grid-2' },
          field(text('name'), input(draft.name, v => set('name', v))),
          h('div', { className: 'rpt-stack-xs' },
            field(text('slug'), input(draft.slug, v => set('slug', v.toLowerCase().replace(/[^a-z0-9-]/g, '')), { className: 'rpt-mono', placeholder: 'daily-usage' })),
            draft.slug && h('span', { className: 'rpt-hint' }, '/data/reports/v/' + draft.slug))),
        h('div', { className: 'rpt-grid-2' },
          field(text('category'), input(draft.category, v => set('category', v))),
          field(text('icon'), input(draft.icon, v => set('icon', v)))),
        field(text('description'), h(ui.LumiTextarea, { value: draft.description || '', rows: 2, placeholder: text('description'), onChange: v => set('description', v), ariaLabel: text('description') }))))

    const snapshotHistory = refresh.mode === 'scheduled' && h('div', { className: 'rpt-stack-sm' },
      h('div', { className: 'rpt-rule' }),
      h('div', { className: 'rpt-subhead' },
        h('span', null, text('history')),
        initial?.id && button(text('action.snapshot'), 'refresh', () => p.act(async () => {
          await request(p.lumi, 'definitions/' + initial.id + '/snapshot', 'POST', {})
          p.toast.open({ tone: 'success', message: text('snapshotRequested') })
          snapshots.reload()
        }), { size: 'sm', disabled: p.busy })),
      !initial?.id
        ? h(ui.LumiEmpty, { size: 'sm', surface: 'plain', title: text('saveFirst') })
        : snapshots.loading && !snapshots.data ? h(ui.LumiSkeleton, { lines: 3 })
          : snapshots.error ? empty(p, snapshots.error)
          : h(ui.LumiTable, {
            rowKey: 'id',
            empty: text('noData'),
            rows: (snapshots.data?.items || []).map(s => ({ ...s, trigger: text('trigger.' + s.trigger), duration: formatDuration(s.duration_ms) })),
            columns: [
              { field: 'generated_at', label: text('generatedAt'), kind: 'datetime' },
              { field: 'trigger', label: text('trigger') },
              { field: 'status', label: text('status'), kind: 'badge', valueMap: Object.fromEntries(snapshotStates.map(k => [k, text(k)])), toneMap: { succeeded: 'success', failed: 'danger', running: 'warning', pending: 'warning' } },
              { field: 'row_count', label: text('rowCount'), align: 'right' },
              { field: 'duration', label: text('duration'), align: 'right' },
            ],
          }))

    const refreshCard = h(admin.LumiDashboardCard, { title: text('refreshMode') },
      h('div', { className: 'rpt-stack' },
        h(ui.LumiRadioCards, { ariaLabel: text('refreshMode'), value: refresh.mode, columns: 3, onChange: mode => patch('refresh', { mode }),
          options: refreshModes.map(mode => ({ value: mode, label: text(mode), description: text(mode + 'Desc'), icon: modeIcons[mode] })) }),
        refresh.mode === 'cached' && seg(text('cacheTtl'), String(refresh.cache_ttl_sec || 120), [['30', '30s'], ['120', '2m'], ['600', '10m'], ['3600', '1h']].map(([value, l]) => ({ value, label: l })), v => patch('refresh', { cache_ttl_sec: Number(v) }), { fullWidth: true }),
        refresh.mode === 'scheduled' && h('div', { className: 'rpt-stack-sm' },
          seg(text('cronPreset'), cronPreset, [...crons.map(([k]) => ({ value: k, label: text(k) })), { value: 'custom', label: text('custom') }], v => {
            if (v === 'custom') { setCustomCron(true); return }
            setCustomCron(false)
            patch('refresh', { cron_expr: crons.find(([k]) => k === v)[1] })
          }, { fullWidth: true }),
          cronPreset === 'custom' && field(text('cron'), input(refresh.cron_expr, cron_expr => patch('refresh', { cron_expr }), { className: 'rpt-mono' })),
          h('div', { className: 'rpt-grid-2' },
            field(text('timezone'), input(refresh.timezone, timezone => patch('refresh', { timezone }), { placeholder: 'Asia/Shanghai' })),
            field(text('retain'), h(ui.LumiNumberInput, { value: refresh.retain_snapshots ?? 7, min: 1, max: 500, onChange: v => patch('refresh', { retain_snapshots: v }), ariaLabel: text('retain') })))),
        snapshotHistory))

    const publishAccessCard = h(admin.LumiDashboardCard, {
      title: text('delivery'),
      action: h(ui.LumiBadge, { tone: publish.enabled ? 'success' : 'neutral', label: text(publish.enabled ? 'published' : 'unpublished') }),
    }, h('div', { className: 'rpt-stack' },
      h('div', { className: 'rpt-stack-sm' },
        h(ui.LumiSwitch, { variant: 'card', icon: 'checkmark-circle-02', label: text('enabled'), value: draft.enabled !== false, onChange: v => set('enabled', v) }),
        h(ui.LumiSwitch, { variant: 'card', icon: 'menu-01', label: text('publish'), value: !!publish.enabled, onChange: enabled => patch('publish', { enabled }) }),
        publish.enabled && h('div', { className: 'rpt-grid-2' },
          field(text('menuParent'), h(ui.LumiCascader, {
            options: parents,
            value: treePath(parents, publish.menu_parent || 'data.reports'),
            changeOnSelect: true,
            onChange: path => patch('publish', { menu_parent: path.at(-1) || '' }),
            ariaLabel: text('menuParent'),
          })),
          field(text('menuSort'), h(ui.LumiNumberInput, { value: publish.menu_sort ?? 50, onChange: menu_sort => patch('publish', { menu_sort }), ariaLabel: text('menuSort') })))),
      h('div', { className: 'rpt-rule' }),
      h('div', { className: 'rpt-stack-sm' },
        field(text('visibility'), h(ui.LumiRadioGroup, { direction: 'row', value: draft.visibility || 'all', options: options(['private', 'roles', 'all'], text), onChange: v => set('visibility', v), ariaLabel: text('visibility') })),
        draft.visibility === 'roles' && field(text('roles'), select(draft.role_ids || [], roles, v => set('role_ids', v), { multiple: true, ariaLabel: text('roles') })))))

    const deliverySection = h('div', { className: 'rpt-publish' },
      h('div', { className: 'rpt-stack' }, reportInfoCard, refreshCard),
      h('div', { className: 'rpt-publish-aside' }, publishAccessCard))

    function save() {
      if (!draft.name.trim() || !draft.slug.trim()) {
        setTab('delivery')
        p.toast.open({ tone: 'warning', message: text('needBasics') })
        return
      }
      return p.act(async () => {
        const isCreate = !initial?.id
        await request(p.lumi, isCreate ? 'definitions' : 'definitions/' + initial.id, isCreate ? 'POST' : 'PUT', payload)
        p.toast.open({ tone: 'success', message: text('saved') })
        if (isCreate) p.close('/data/reports')
      })
    }

    return h(admin.LumiPage, { stack: true }, style(),
      h(admin.LumiPageHeader, {
        title: draft.name || text('builder'),
        center: h(admin.LumiSegmented, { ariaLabel: text('builder'), value: tab, options: [{ value: 'query', label: text('queryDesign') }, { value: 'delivery', label: text('info') }], onChange: setTab }),
        actions: button(text('save'), 'floppy-disk', save, { appearance: 'solid', loading: p.busy, disabled: !dataset || hasFormulaError }),
      }),
      tab === 'query' ? querySection : deliverySection)
  }

  return function Builder({ params = {}, query = {} }) {
    const p = usePage()
    const id = params.id || query.id || 0
    const load = useLoad(p, async signal => {
      const [meta, menu, initial, roleList] = await Promise.all([
        request(p.lumi, 'datasets', 'GET', undefined, signal),
        request(p.lumi, 'menu-parents', 'GET', undefined, signal),
        id ? request(p.lumi, 'definitions/' + id, 'GET', undefined, signal) : null,
        p.can('system.role.list') ? p.lumi.getDataProvider().custom({ url: 'roles?pageSize=200', method: 'GET', signal }).catch(() => null) : null,
      ])
      return { initial, datasets: meta.items || [], functions: meta.functions || [], parents: menu.items || [], roles: (roleList?.data || []).map(r => ({ value: r.id, label: r.name })) }
    }, [id, p.lumi], { inline: true })
    if (load.loading) return h(admin.LumiLoadingState)
    if (!load.data?.datasets.length) return h(admin.LumiPage, { stack: true }, empty(p, load.error || p.text('noDatasets'), button(p.text('retry'), 'refresh', load.reload)))
    return h(Editor, { key: String(id), page: p, ...load.data })
  }
}
