export const styles = `
.rpt-stack{display:grid;gap:var(--lumi-space-4);min-width:0}
.rpt-stack-sm{display:grid;gap:var(--lumi-space-3);min-width:0}
.rpt-stack-xs{display:grid;gap:var(--lumi-space-1);min-width:0}
.rpt-tools{display:flex;align-items:center;flex-wrap:wrap;gap:var(--lumi-space-2)}
.rpt-tools>[data-slot=select-trigger]{min-width:8rem}
.rpt-tools.rpt-nowrap{flex-wrap:nowrap}
.rpt-between{display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:var(--lumi-space-2)}
.rpt-grid{display:grid;gap:var(--lumi-space-3);grid-template-columns:repeat(auto-fit,minmax(min(100%,9rem),1fr));align-items:start}
.rpt-totals{display:flex;flex-wrap:wrap;gap:var(--lumi-space-4);font-variant-numeric:tabular-nums}
.rpt-hint{color:var(--muted-foreground);font-size:var(--lumi-fs-caption)}
.rpt-rule{height:1px;background:var(--border)}
.rpt-mono,.rpt-mono input,.rpt-mono textarea{font-family:var(--lumi-font-mono)}
.rpt-studio{display:grid;grid-template-columns:15.5rem minmax(0,1fr) var(--lumi-layout-aside);gap:var(--lumi-space-4);align-items:start}
.rpt-studio>*{min-width:0}
.rpt-studio>:first-child,.rpt-studio>:last-child{position:sticky;top:var(--lumi-space-4)}
.rpt-split{display:grid;grid-template-columns:minmax(0,1fr) var(--lumi-layout-aside);gap:var(--lumi-space-4);align-items:start}
.rpt-publish{width:100%;display:grid;grid-template-columns:minmax(0,1fr) 23rem;gap:var(--lumi-space-4);align-items:start}
.rpt-publish>*{min-width:0}
.rpt-publish-aside{position:sticky;top:var(--lumi-space-4);display:grid;gap:var(--lumi-space-4)}
.rpt-subhead{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2)}
.rpt-subhead>span{font-size:var(--lumi-fs-label);color:var(--foreground);font-weight:var(--lumi-font-weight-medium)}
.rpt-grid-2{display:grid;gap:var(--lumi-space-3);grid-template-columns:repeat(2,minmax(0,1fr));align-items:start}
.rpt-preview-bar{display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:var(--lumi-space-3)}
.rpt-series-pick{display:flex;align-items:center;gap:var(--lumi-space-2);min-width:0}
.rpt-series-pick>span{color:var(--muted-foreground);font-size:var(--lumi-fs-label);white-space:nowrap}
.rpt-series-pick>[data-slot=select-trigger],.rpt-series-pick .lumi-multi-select{min-width:10rem;max-width:18rem}
.rpt-chart-box{padding:var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--lumi-surface-subtle)}
.rpt-popover-list{display:grid;gap:2px;max-height:16rem;overflow-y:auto}
.rpt-fgroup{display:grid;gap:2px}
.rpt-fgroup-title{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);padding:var(--lumi-space-2) var(--lumi-space-2) var(--lumi-space-1)}
.rpt-fi{display:flex;align-items:center;gap:var(--lumi-space-2);width:100%;padding:var(--lumi-space-1) var(--lumi-space-2);border:0;border-radius:var(--lumi-radius-control);background:none;color:var(--foreground);font-size:var(--lumi-fs-label);text-align:start;cursor:pointer;min-width:0}
.rpt-fi:hover,.rpt-fi:focus-visible{background:var(--lumi-hover-bg)}
.rpt-fi b{font-weight:var(--lumi-font-weight-medium);flex:1;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.rpt-fi code{font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption);color:var(--muted-foreground)}
.rpt-fi.is-join b{color:var(--muted-foreground);font-weight:var(--lumi-font-weight-normal)}
.rpt-ck{color:var(--primary);display:grid}
.rpt-tk{--rpt-tone:var(--muted-foreground);width:var(--lumi-control-xs);height:var(--lumi-control-xs);border-radius:var(--lumi-radius-md);display:grid;place-items:center;flex:none;font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption);font-weight:var(--lumi-font-weight-semibold);color:var(--rpt-tone)}
.rpt-tk.is-d,.rpt-tk.is-m,.rpt-tk.is-x{background:color-mix(in oklab,var(--rpt-tone) 14%,transparent)}
.rpt-tk.is-d{--rpt-tone:var(--primary)}
.rpt-tk.is-m{--rpt-tone:var(--lumi-text-success)}
.rpt-tk.is-x{--rpt-tone:var(--lumi-text-warning)}
.rpt-tk.is-add{border:1px dashed var(--border)}
.rpt-shelves{display:grid}
.rpt-shelf{display:grid;grid-template-columns:4rem minmax(0,1fr);gap:var(--lumi-space-3);align-items:center;padding:var(--lumi-space-2) 0;border-bottom:1px solid var(--border)}
.rpt-shelf:last-child{border-bottom:0}
.rpt-shelf>span{color:var(--muted-foreground);font-size:var(--lumi-fs-label);white-space:nowrap}
.rpt-chips{display:flex;flex-wrap:wrap;gap:var(--lumi-space-2);align-items:center;min-width:0}
.rpt-tag-err{border-color:var(--lumi-text-danger)!important}
.rpt-tag-off{opacity:.55}
.rpt-picks{display:grid;gap:2px}
.rpt-valid{font-size:var(--lumi-fs-caption);min-height:1lh}
.rpt-valid.is-ok{color:var(--lumi-text-success)}
.rpt-valid.is-bad{color:var(--lumi-text-danger)}
.rpt-insert{display:flex;flex-wrap:wrap;gap:var(--lumi-space-1)}
.rpt-insert button{height:var(--lumi-control-xs);padding:0 var(--lumi-space-2);border:1px solid var(--border);border-radius:var(--lumi-radius-md);background:none;color:var(--foreground);font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption);cursor:pointer}
.rpt-insert.is-fn button{color:var(--lumi-text-warning)}
.rpt-insert button:hover{border-color:var(--primary)}
.rpt-subcard{position:relative;display:grid;gap:var(--lumi-space-2);padding:var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-panel);justify-items:start}
.rpt-subcard-remove{position:absolute;top:var(--lumi-space-1);right:var(--lumi-space-1)}
.rpt-subcard>:first-child{width:100%}
@media(max-width:1280px){.rpt-studio{grid-template-columns:14rem minmax(0,1fr)}.rpt-studio>:last-child{grid-column:1 / -1;position:static}}
@media(max-width:1024px){.rpt-publish{grid-template-columns:minmax(0,1fr)}.rpt-publish-aside{position:static}}
@media(max-width:900px){.rpt-studio,.rpt-split{grid-template-columns:minmax(0,1fr)}.rpt-studio>*{position:static!important}}
@media(max-width:640px){.rpt-grid-2{grid-template-columns:minmax(0,1fr)}}
`

export function formatDuration(value) {
  const n = Number(value)
  return n < 1000 ? n + ' ms' : n < 60000 ? +(n / 1000).toFixed(2) + ' s' : +(n / 60000).toFixed(1) + ' m'
}

export function formatBytes(value) {
  const n = Number(value)
  return n < 1024 ? n + ' B' : n < 1048576 ? +(n / 1024).toFixed(1) + ' KB' : +(n / 1048576).toFixed(1) + ' MB'
}

function compact(n) {
  for (const [limit, unit] of [[1e9, 'B'], [1e6, 'M'], [1e3, 'k']]) {
    if (Math.abs(n) >= limit) return +(n / limit).toFixed(1) + unit
  }
  return String(n)
}

export function formatCell(value, column, locale) {
  if (value == null || value === '') return '—'
  switch (column.format || column.type) {
    case 'datetime': return new Date(value).toLocaleString(locale)
    case 'date': return String(value).slice(0, 10)
    case 'duration':
    case 'duration_ms': return formatDuration(value)
    case 'percent': return value + '%'
    case 'money':
    case 'currency': return Number(value).toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 })
    case 'compact': return compact(Number(value))
    default: return String(value)
  }
}

export function withQuery(url, params) {
  const search = new URLSearchParams(Object.entries(params).filter(([, v]) => v != null && v !== ''))
  return search.size ? url + '?' + search : url
}

function apiPath(path) {
  return path === 'exports' || path.startsWith('exports/') || path.startsWith('exports?')
    ? 'data/' + path
    : 'data/reports/' + path
}

export async function request(lumi, path, method = 'GET', payload, signal) {
  const response = await lumi.getDataProvider().custom({ url: apiPath(path), method, payload, signal })
  return response.raw ?? response.data
}

export async function download(lumi, path, body, filename) {
  const provider = lumi.getDataProvider()
  const http = provider.http ?? lumi.http
  const url = (provider.http ? '' : (provider.getApiUrl() || '/api/admin') + '/') + apiPath(path)
  const response = await http.download(url, { method: body ? 'POST' : 'GET', ...(body ? { body } : {}) })
  if (response.status === 202) return response.json()
  const blob = await response.blob()
  const target = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = target
  link.download = filename.replace(/[\\/]/g, '-')
  link.click()
  setTimeout(() => URL.revokeObjectURL(target), 1000)
  return null
}

export function options(values, text) {
  return values.map(value => ({ value, label: text(value) }))
}

export function fieldLabel(field, t) {
  return field.label_key ? t(field.label_key, field.label || field.name) : field.label || field.name
}

export const dateMacros = ['today', 'yesterday', 'last_7d', 'last_30d', 'this_month', 'last_month', 'this_quarter']
export const modes = ['detail', 'summary']
export const refreshModes = ['realtime', 'cached', 'scheduled']

// A metric reads as its own label, or as its field and aggregation rather
// than its alias. Columns that are not metrics return undefined.
function unnamedMetric(page, definition, fields, name) {
  const m = definition?.summary?.metrics?.find(x => x.alias === name)
  if (!m) return undefined
  if (m.label) return m.label
  if (m.field === '*') return page.text('countAll')
  const f = fields.find(x => x.name === m.field)
  return (f ? fieldLabel(f, page.t) : m.field) + ' · ' + page.text(m.op)
}

// Each run owns its AbortController. A previous request cannot replace a newer result.
export function components(runtime) {
  const { createElement: h, useEffect, useRef, useState, useMemo } = runtime.React
  const { ui, admin } = runtime
  function usePage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t, locale } = ui.useUiText()
    const { go } = runtime.lumi.useNavigation()
    let shell
    try { shell = admin.useShell?.() } catch {}
    const can = runtime.lumi.useAccess()
    const [busy, setBusy] = useState(false)
    const busyRef = useRef(false)
    const text = key => t('report.' + key)
    const close = (fallback) => {
      if (shell?.tabs?.enabled && shell.tabs.activeKey) {
        shell.tabs.close(shell.tabs.activeKey)
        return
      }
      if (fallback) go({ to: fallback })
    }
    async function act(fn) {
      if (busyRef.current) return
      busyRef.current = true
      setBusy(true)
      try { await fn() }
      catch (err) { toast.open({ tone: 'danger', message: err.message || text('requestFailed') }) }
      finally { busyRef.current = false; setBusy(false) }
    }
    return { lumi, toast, t, locale, text, can, busy, act, close, go: (to, query) => go({ to, query }) }
  }
  // A reload keeps the previous data until the next result arrives. An inline
  // load shows its error on the page, so it does not also raise a toast.
  function useLoad(page, load, dependencies, { delay = 0, enabled = true, inline = false } = {}) {
    const [state, setState] = useState({ loading: enabled })
    const [version, setVersion] = useState(0)
    useEffect(() => {
      if (!enabled) { setState({ loading: false }); return }
      const controller = new AbortController()
      const { signal } = controller
      setState(current => ({ data: current.data, loading: true }))
      async function run() {
        let next
        try { next = { data: await load(signal) } }
        catch (err) {
          if (signal.aborted) return
          const error = err.message || page.text('requestFailed')
          if (!inline) page.toast.open({ tone: 'danger', message: error })
          next = { error }
        }
        finally { if (!signal.aborted) setState({ ...next, loading: false }) }
      }
      const timer = setTimeout(run, delay)
      return () => { clearTimeout(timer); controller.abort() }
    }, [...dependencies, version, enabled])
    return { ...state, reload: () => setVersion(v => v + 1) }
  }
  function button(label, icon, onClick, props = {}) {
    return h(ui.LumiButton, { key: label, label, icon, onClick, appearance: 'outline', ...props })
  }
  function empty(page, reason, action) {
    return h(admin.LumiEmptyState, { kind: 'empty', surface: 'dashed', title: page.text('noData'), reason, actions: action })
  }
  function style() { return h('style', { href: 'report-pages', precedence: 'default' }, styles) }
  function dialog(page, target, clear, confirm) {
    return h(ui.LumiDialog, { open: Boolean(target), tone: 'danger', title: page.text('confirmDelete'),
      description: target?.name || target?.report_name, cancelText: page.text('cancel'), confirmText: page.text('delete'),
      onOpenChange: open => { if (!open) clear() }, onConfirm: () => page.act(async () => { await confirm(); clear() }) })
  }
  function select(value, choices, onChange, props) {
    return h(props?.multiple ? ui.LumiMultiSelect : ui.LumiSelect, { value, options: choices, onChange, ...props })
  }
  // A control without its own name would otherwise be read out by its placeholder.
  function field(label, child) {
    const named = runtime.React.isValidElement(child) && typeof child.type !== 'string' && child.props.ariaLabel === undefined && typeof label === 'string'
      ? runtime.React.cloneElement(child, { ariaLabel: label }) : child
    return h(ui.LumiFormField, { key: label, label }, named)
  }
  function input(value, onChange, props) { return h(ui.LumiInput, { value: value ?? '', onChange, ...props }) }
  function toggle(label, value, onChange) {
    return h(ui.LumiFormField, { key: label, label, widget: 'Switch', fieldType: 'boolean', value: Boolean(value), onChange })
  }
  // A loading result keeps the shape of the table it will become.
  function TableSkeleton({ page, definition, fields = [] }) {
    const columns = (definition?.columns || []).filter(col => col.visible !== false).map(col => {
      const f = fields.find(x => x.name === (col.field || col.key))
      return { field: col.key, label: col.label || unnamedMetric(page, definition, fields, col.key) || (f ? fieldLabel(f, page.t) : col.key), align: col.align }
    })
    return h(admin.LumiDataGrid, { loading: true, rows: [], columns: columns.length ? columns : [{ field: '__', label: '' }],
      rowKey: '__key', page: 1, pageSize: 20, total: 0, onPageChange: () => {} })
  }
  function useReportDisplay(page, definition, fields, result, setSort) {
    const { rows = [], columns: rawColumns = [], totals = {}, total = 0 } = result || {}
    const metricLabel = col => unnamedMetric(page, definition, fields, col.name) ?? fieldLabel(col, page.t)
    // Time buckets arrive as text in the bucket's own format, not as instants.
    const bucket = definition?.mode === 'summary' ? definition.summary?.time_bucket : ''
    const bucketed = name => Boolean(bucket) && (definition.summary?.group_by || []).includes(name)
    const bucketText = value => value == null ? '—' : bucket === 'month' ? String(value).slice(0, 7) : String(value)
    const dictionaries = [...new Set(rawColumns.map(col => col.dictionary).filter(Boolean))].sort()
    const labels = useLoad(page, async signal => Object.fromEntries(await Promise.all(dictionaries.map(async code => {
      const response = await page.lumi.getDataProvider().custom({ url: 'dictionaries/' + encodeURIComponent(code), method: 'GET', signal })
      return [code, response.data || []]
    }))), [page.lumi, page.locale, dictionaries.join(',')], { enabled: dictionaries.length > 0 })
    const columns = useMemo(() => rawColumns.map(col => labels.data?.[col.dictionary]
      ? { ...col, options: labels.data[col.dictionary] } : col), [rawColumns, labels.data])
    const chart = definition?.chart || {}
    const displayRows = useMemo(() => rows.map((row, index) => {
      const display = { ...row, __row: row, __key: index }
      for (const col of columns) {
        const option = col.options?.find(o => String(o.value) === String(row[col.name]))
        display[col.name] = option ? fieldLabel(option, page.t) : bucketed(col.name) ? bucketText(row[col.name]) : formatCell(row[col.name], col, page.locale)
      }
      return display
    }), [rows, columns, page.locale, page.t])
    const links = columns.filter(col => col.drill_link?.startsWith('/') && !col.drill_link.startsWith('//'))
    const fallbackCols = useMemo(() => (definition?.columns || []).filter(col => col.visible !== false).map(col => {
      const f = fields.find(x => x.name === (col.field || col.key))
      return { field: col.key, label: col.label || unnamedMetric(page, definition, fields, col.key) || (f ? fieldLabel(f, page.t) : col.key), align: col.align }
    }), [definition, fields, page.locale])
    const gridColumns = columns.length ? columns.map(col => ({
      field: col.name, label: metricLabel(col), kind: col.options?.length ? 'badge' : col.format === 'code' ? 'code' : 'text',
      sortable: Boolean(col.sortable && setSort),
      align: definition?.columns?.find(c => c.key === col.name)?.align,
      toneMap: Object.fromEntries((col.options || []).map(opt => [fieldLabel(opt, page.t), opt.tone || 'neutral'])),
    })) : fallbackCols
    const seriesLabel = key => metricLabel(columns.find(c => c.name === key) || { name: key })
    const groupKey = g => definition?.columns?.find(c => c.kind !== 'formula' && c.field === g)?.key || g
    const points = rows.flatMap(row => (chart.y_fields || []).map(y => {
      const second = definition.summary?.group_by?.map(groupKey).filter(k => k !== chart.x_field).map(k => row[k]).join(' · ')
      const series = [second, chart.y_fields.length > 1 ? seriesLabel(y) : ''].filter(Boolean).join(' · ')
      return { label: bucketed(chart.x_field) ? bucketText(row[chart.x_field]) : String(row[chart.x_field] ?? ''), series, value: Number(row[y]) || 0 }
    }))
    const hasChart = definition?.mode === 'summary' && chart.enabled && points.length > 0
    const chartLabel = page.text('chart')
    const chartNode = hasChart && (chart.type === 'funnel'
      ? h(admin.LumiFunnelChart, { ariaLabel: chartLabel, stages: points.map((p, i) => ({ ...p, key: String(i), label: [p.label, p.series].filter(Boolean).join(' · ') })) })
      : h(ui.LumiChart, { type: chart.type === 'pie' ? 'donut' : chart.type || 'bar', points: ['pie', 'bar'].includes(chart.type) ? points.map(p => ({ ...p, label: [p.label, p.series].filter(Boolean).join(' · ') })) : points, ariaLabel: chartLabel, height: 220 }))
    const totalsNode = totals && Object.keys(totals).length ? h('div', { className: 'rpt-totals' },
      h('strong', null, page.text('totals')), Object.entries(totals).map(([key, value]) => {
        const formula = definition.summary?.summary_formulas?.find(col => col.key === key)
        const col = columns.find(item => item.name === key) || { ...formula, name: key }
        return h('span', { key }, metricLabel(col), ' ', formatCell(value, col, page.locale))
      })) : null
    return { rows, total, chart, displayRows, gridColumns, links, hasChart, chartLabel, chartNode, totalsNode }
  }
  function Result({ page, definition, fields = [], result, current = 1, size = 20, setPage, setSize, sort = [], setSort, drill = true, embedded = false }) {
    const { rows, total, chart, displayRows, gridColumns, links, hasChart, chartLabel, chartNode, totalsNode } = useReportDisplay(page, definition, fields, result, setSort)
    if (!rows.length) return empty(page, page.text('noRows'))
    const navigable = path => { try { return new URL(path, location.origin).origin === location.origin } catch { return false } }
    return h('div', { className: 'rpt-stack' },
      chartNode && (embedded ? h('div', { className: 'rpt-chart-box' }, chartNode) : h(admin.LumiDashboardCard, { title: chartLabel }, chartNode)),
      (!hasChart || chart.show_table !== false) && h(admin.LumiDataGrid, { rows: displayRows, columns: gridColumns, rowKey: '__key',
        page: current, pageSize: size, total, pageSizeOptions: setSize ? [20, 50, 100, 200] : undefined,
        onPageChange: setPage, onPageSizeChange: setSize, sorters: sort.map(key => ({ field: key.replace(/^-/, ''), order: key.startsWith('-') ? 'desc' : 'asc' })),
        onSort: setSort && (sorters => setSort(sorters.map(s => (s.order === 'desc' ? '-' : '') + s.field))),
        // A drill link opens its record from the row itself rather than an action column.
        onRowClick: drill && links.length ? row => {
          const path = links[0].drill_link.replace(/\{(\w+)\}/g, (_, key) => encodeURIComponent(row.__row[key] ?? ''))
          if (navigable(path)) page.go(path)
        } : undefined,
        footerStart: totalsNode,
      }))
  }
  return { h, ui, admin, useState, useRef, useEffect, useMemo, usePage, useLoad, button, input, field, toggle, select, dialog, empty, style, Result, TableSkeleton, useReportDisplay }
}
