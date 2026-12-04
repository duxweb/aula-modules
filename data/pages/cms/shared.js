export const fieldTypes = [
  'text',
  'textarea',
  'richtext',
  'number',
  'money',
  'boolean',
  'select',
  'multiselect',
  'date',
  'datetime',
  'file',
  'image',
  'relation',
  'repeater',
]
// A saved field may only switch among types whose stored values read the same way.
const typeFamilies = [['text', 'textarea', 'richtext'], ['number', 'money'], ['file', 'image']]
export const compatibleTypes = (type) => typeFamilies.find((family) => family.includes(type)) || [type]
export const kinds = ['collection', 'singleton', 'form']
export const choices = (values, label) => values.map((value) => ({ value, label: label(value) }))
export const css = `
.cms-stack{display:grid;gap:var(--lumi-space-4);min-width:0}
.cms-stack-sm{display:grid;gap:var(--lumi-space-3);min-width:0}
.cms-stack-xs{display:grid;gap:var(--lumi-space-1);min-width:0}
.cms-grid{display:grid;gap:var(--lumi-space-3);grid-template-columns:repeat(auto-fit,minmax(min(100%,9rem),1fr));align-items:start}
.cms-tools{display:flex;align-items:center;flex-wrap:wrap;gap:var(--lumi-space-2)}
.cms-muted{color:var(--muted-foreground);font-size:var(--lumi-fs-caption)}
.cms-rule{height:1px;background:var(--border)}
.cms-split{display:grid;grid-template-columns:minmax(0,1fr) var(--lumi-layout-aside);gap:var(--lumi-space-4);align-items:start}
.cms-studio{display:grid;grid-template-columns:15rem minmax(0,1fr) var(--lumi-layout-aside);gap:var(--lumi-space-4);align-items:start}
.cms-studio>*{min-width:0}
.cms-studio>:first-child,.cms-studio>:last-child{position:sticky;top:var(--lumi-space-4)}
.cms-scroll{flex:1;min-height:0;width:100%}
.cms-scroll-inner{min-width:0;min-height:100%;display:flex;flex-direction:column;box-sizing:border-box}
.cms-empty-center{flex:1;display:grid;place-items:center;min-height:100%}
.cms-panel-head{flex:none}
@media(min-width:1025px){
  .cms-studio{height:100%;min-height:0;align-items:stretch}
  .cms-studio>*{position:static!important;display:flex;flex-direction:column;height:100%;min-height:0}
  .cms-studio>.lumi-dashboard-card>[data-slot="card"],.cms-studio>[data-slot="card"]{display:flex;flex:1;flex-direction:column;min-height:0;overflow:hidden}
  .cms-studio [data-slot="card-header"]{flex:none;border-bottom:1px solid var(--border)}
  .cms-studio [data-slot="card-content"]{display:flex;flex:1;flex-direction:column;gap:0;min-height:0;padding:0;overflow:hidden}
  .cms-studio .cms-panel-head{display:flex;align-items:center;min-height:3rem;padding:var(--lumi-surface-band) var(--lumi-surface-padding);border-bottom:1px solid var(--border)}
  .cms-studio .cms-panel-head>*{width:100%}
  .cms-studio .cms-scroll-inner{padding:var(--lumi-space-4) var(--lumi-surface-padding) var(--lumi-surface-padding)}
}
.cms-grip{color:var(--muted-foreground);cursor:grab;display:grid}
.cms-field-wrap{position:relative;min-width:0}
.cms-field-key{position:absolute;top:0;right:0;z-index:1;font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption);line-height:1.25rem;color:var(--muted-foreground);pointer-events:none;max-width:50%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.cms-field-live{pointer-events:none;user-select:none}
.cms-width-btn{height:var(--lumi-control-sm);padding:0 var(--lumi-space-2);border:0;border-radius:var(--lumi-radius-control);background:transparent;color:var(--foreground);font-size:var(--lumi-fs-caption);font-variant-numeric:tabular-nums;cursor:pointer;white-space:nowrap}
.cms-width-btn:hover{background:var(--lumi-hover-bg)}
.cms-col-list{display:grid;gap:2px;margin-inline:calc(var(--lumi-space-2) * -1)}
.cms-view-conds{display:grid;gap:var(--lumi-space-1)}
.cms-view-cond{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr) auto;gap:var(--lumi-space-1);align-items:center}
.cms-col-row{display:flex;align-items:center;gap:var(--lumi-space-2);padding:var(--lumi-space-2);border:1px solid transparent;border-radius:var(--lumi-radius-control);cursor:pointer;font-size:var(--lumi-fs-label);min-width:0}
.cms-col-row:hover{background:var(--lumi-hover-bg)}
.cms-col-row.is-active{border-color:var(--lumi-brand-border);background:var(--lumi-brand-tint);color:var(--foreground)}
.cms-col-row strong{font-weight:var(--lumi-font-weight-normal);flex:1;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.cms-col-row.is-off strong{color:var(--muted-foreground)}
.cms-col-row code{font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption);color:var(--muted-foreground)}
.cms-col-filter{color:var(--brand);display:grid}
.cms-list-stage{min-width:0}
.cms-list-stage .lumi-admin-page{padding:0}
.cms-list-stage .lumi-page-header__title{font-size:var(--lumi-fs-title)}
.cms-matrix-table [data-slot="table-cell"]{white-space:nowrap}
.cms-matrix-table [data-slot="table-cell"]:has([role="checkbox"]){width:auto;padding-inline:var(--lumi-space-3)}
.cms-matrix-scope{min-width:8rem}
@media(max-width:1024px){.cms-studio{grid-template-columns:14rem minmax(0,1fr)}.cms-studio>:last-child{grid-column:1 / -1;position:static}}
@media(max-width:900px){.cms-studio,.cms-split{grid-template-columns:minmax(0,1fr)}.cms-studio>*{position:static!important}}
`
export function kit(runtime) {
  const { createElement: h, useState, useMemo, useEffect, useRef } = runtime.React
  const { ui, admin } = runtime
  const div = (cls, ...kids) => h('div', { className: cls }, ...kids)
  const stack = (...kids) => div('cms-stack', ...kids),
    tools = (...kids) => div('cms-tools', ...kids),
    grid = (...kids) => div('cms-grid', ...kids)
  const button = (label, onClick, props = {}) =>
    h(ui.LumiButton, { key: label, label, onClick, appearance: 'outline', ...props })
  const field = (label, child) => h(ui.LumiFormField, { label, key: label }, child)
  const input = (label, value, onChange, props = {}) =>
    field(label, h(ui.LumiInput, { value: value ?? '', onChange, ariaLabel: label, ...props }))
  const number = (label, value, onChange, props = {}) =>
    field(label, h(ui.LumiNumberInput, { value: value ?? null, onChange, ariaLabel: label, ...props }))
  const select = (label, value, options, onChange, extra = false) => {
    const multiple = typeof extra === 'boolean' ? extra : !!extra?.multiple
    const rest = typeof extra === 'object' && extra ? { ...extra, multiple: undefined } : {}
    return field(
      label,
      h(multiple ? ui.LumiMultiSelect : ui.LumiSelect, { value, options, onChange, ariaLabel: label, ...rest }),
    )
  }
  const toggle = (label, value, onChange, props = {}) =>
    h(ui.LumiSwitch, { key: label, variant: 'card', label, value: !!value, ariaLabel: label, onChange, ...props })
  const empty = (title, reason, actions) =>
    h(ui.LumiEmpty, { size: 'sm', surface: 'plain', title, description: reason }, actions)
  const style = () => h('style', { href: 'cms-builder-styles', precedence: 'default' }, css)
  function usePage() {
    const lumi = runtime.lumi.useLumi(),
      toast = runtime.lumi.useToast(),
      can = runtime.lumi.useAccess(),
      { go } = runtime.lumi.useNavigation(),
      { t } = ui.useUiText()
    const [busy, setBusy] = useState(false),
      lock = useRef(false)
    async function act(fn) {
      if (lock.current) return
      lock.current = true
      setBusy(true)
      try {
        await fn()
      } catch (e) {
        toast.open({ tone: 'danger', message: e.message })
      } finally {
        lock.current = false
        setBusy(false)
      }
    }
    let shell
    try { shell = admin.useShell?.() } catch {}
    const close = (fallback) => {
      if (shell?.tabs?.enabled && shell.tabs.activeKey) {
        shell.tabs.close(shell.tabs.activeKey)
        return
      }
      if (fallback) go({ to: fallback })
    }
    return { lumi, toast, can, close, go: (path) => go({ to: path }), t: (key) => t('cms.' + key), busy, act }
  }
  function useLoad(fn, deps, delay = 0) {
    const [result, set] = useState({ loading: true }),
      [version, bump] = useState(0)
    useEffect(() => {
      const c = new AbortController()
      const timer = setTimeout(async () => {
        let next
        try {
          next = { data: await fn(c.signal) }
        } catch (error) {
          next = { error: error.message }
        } finally {
          if (!c.signal.aborted) set({ ...next, loading: false })
        }
      }, delay)
      return () => {
        clearTimeout(timer)
        c.abort()
      }
    }, [...deps, version])
    return { ...result, reload: () => bump((n) => n + 1) }
  }
  function repeater(label, rows, newRow, onChange, render, opts = {}) {
    rows = rows || []
    return field(label, h(
      ui.LumiRepeater,
      {
        value: rows,
        layout: 'card',
        columns: [{ key: 'config', label }],
        ariaLabel: label,
        newRow,
        onChange,
        sortable: true,
        duplicable: false,
        ...opts,
      },
      rows.map((r, i) =>
        h(
          ui.LumiRepeaterRow,
          { key: r._key || String(i), index: i },
          render(r, (patch) => onChange(rows.map((x, j) => (j === i ? { ...x, ...patch } : x))), i),
        ),
      ),
    ))
  }
  return {
    h,
    ui,
    admin,
    useState,
    useEffect,
    useRef,
    useMemo,
    usePage,
    useLoad,
    style,
    button,
    field,
    input,
    number,
    select,
    toggle,
    repeater,
    empty,
    stack,
    tools,
    grid,
  }
}
export async function api(lumi, url, method = 'GET', payload, signal) {
  const r = await lumi.getDataProvider().custom({ url, method, payload, signal })
  return r.raw ?? r.data
}
export function rowsOf(body) {
  return Array.isArray(body) ? body : body?.data || body?.items || []
}
export function native(runtime, context, spec, props = {}) {
  return runtime.React.createElement(runtime.lumi.LumiSpecPage, {
    spec,
    context,
    catalog: runtime.admin.adminCatalog,
    registry: runtime.admin.adminRegistry,
    ...props,
  })
}
export function clean(obj) {
  return JSON.parse(JSON.stringify(obj, (k, v) => (k === '_key' || k === '_saved' ? undefined : v)))
}
