import { kit, native } from './shared.js'

function matches(row, { field, operator, value }) {
  const v = row[field]
  if (field === 'keyword')
    return Object.values(row).some((x) => String(x).toLowerCase().includes(String(value).toLowerCase()))
  if (operator === 'like' || operator === 'contains') return String(v ?? '').includes(String(value))
  if (operator === 'in')
    return (Array.isArray(value) ? value : [value]).some((x) =>
      (Array.isArray(v) ? v : [v]).map(String).includes(String(x)),
    )
  if (operator === 'between') return Array.isArray(value) && v >= value[0] && v <= value[1]
  if (operator === 'gte') return v >= value
  if (operator === 'lte') return v <= value
  return String(v) === String(value)
}
const escapeAttr = (value) => String(value).replace(/\\/g, '\\\\').replace(/"/g, '\\"')

export function preview(runtime) {
  const { useMemo, useState, h, ui } = kit(runtime)
  return function Preview({ p, compiled, formSpec, title, selectedCol, selectableCols, onSelectCol }) {
    const [drawer, setDrawer] = useState(null)
    const [active, setActive] = useState(0)
    const spec = useMemo(() => {
      if (!title) return compiled.spec
      const rootProps = compiled.spec.elements?.[compiled.spec.root]?.props
      if (!rootProps || rootProps.title) return compiled.spec
      const copy = structuredClone(compiled.spec)
      copy.elements[copy.root].props.title = title
      return copy
    }, [compiled, title])
    const selectableSet = useMemo(() => new Set(selectableCols || []), [selectableCols])
    const stageCss = useMemo(() => {
      if (!onSelectCol) return ''
      const rules = []
      for (const col of selectableSet) {
        const key = escapeAttr(col)
        rules.push(`.cms-list-stage :is(th,td)[data-field="${key}"]{cursor:pointer}`)
        rules.push(`.cms-list-stage th[data-field="${key}"]:hover{background:color-mix(in oklab,var(--brand) 6%,var(--lumi-table-head-bg,var(--lumi-surface-subtle)))}`)
      }
      if (selectedCol && selectableSet.has(selectedCol)) {
        const key = escapeAttr(selectedCol)
        rules.push(
          `.cms-list-stage :is(th,td)[data-field="${key}"]:not([data-fixed]){position:relative}`,
          `.cms-list-stage th[data-field="${key}"]{background:var(--lumi-brand-tint)!important;color:var(--foreground)!important}`,
          `.cms-list-stage tbody td[data-field="${key}"]{background:var(--lumi-brand-tint)!important}`,
          `.cms-list-stage :is(th,td)[data-field="${key}"]::after{content:"";position:absolute;inset:0;pointer-events:none;border-inline:1px dashed var(--brand);z-index:1}`,
          `.cms-list-stage th[data-field="${key}"]::after{border-top:1px dashed var(--brand)}`,
          `.cms-list-stage tbody tr:last-child td[data-field="${key}"]::after{border-bottom:1px dashed var(--brand)}`,
        )
      }
      return rules.join('\n')
    }, [onSelectCol, selectableSet, selectedCol])
    const memory = useMemo(() => {
      const rows = structuredClone(compiled.mockRows || [])
      const resource = compiled.spec.elements[compiled.spec.root].props.resource
      const base = p.lumi.getDataProvider()
      const provider = {
        async getList(params) {
          if (params.resource !== resource) return base.getList(params)
          const found = rows.filter((r) => (params.filters || []).every((f) => matches(r, f)))
          const s = params.sorters?.[0]
          if (s)
            found.sort(
              (a, b) =>
                String(a[s.field] ?? '').localeCompare(String(b[s.field] ?? ''), undefined, {
                  numeric: true,
                }) * (s.order === 'desc' ? -1 : 1),
            )
          const size = params.pagination?.pageSize || 10,
            start = ((params.pagination?.page || 1) - 1) * size
          return { data: found.slice(start, start + size), total: found.length }
        },
        async getOne(params) {
          if (params.resource !== resource) return base.getOne(params)
          return { data: rows.find((row) => String(row.id) === String(params.id)) || {} }
        },
        async getMany(params) {
          if (params.resource !== resource && base.getMany) return base.getMany(params)
          const result = await Promise.all(params.ids.map((id) => provider.getOne({ ...params, id })))
          return { data: result.map((item) => item.data).filter((row) => row?.id != null) }
        },
        async custom(params) {
          // The spec can read dictionary resources. All writes in a preview belong to its memory provider.
          if ((params.method ?? 'GET').toUpperCase() !== 'GET') throw Error(p.t('previewReadOnly'))
          return base.custom(params)
        },
        async create({ variables }) {
          const row = { ...variables, id: Math.max(0, ...rows.map((x) => x.id)) + 1 }
          rows.push(row)
          return { data: row }
        },
        async update({ id, variables }) {
          const r = rows.find((x) => String(x.id) === String(id))
          if (r) Object.assign(r, variables)
          return { data: r }
        },
        async updateMany(params) {
          const result = await Promise.all(params.ids.map((id) => provider.update({ ...params, id })))
          return { data: result.map((item) => item.data) }
        },
        async deleteMany(params) {
          const result = await Promise.all(params.ids.map((id) => provider.deleteOne({ ...params, id })))
          return { data: result.map((item) => item.data) }
        },
        async deleteOne({ id }) {
          const i = rows.findIndex((r) => String(r.id) === String(id))
          return { data: i < 0 ? {} : rows.splice(i, 1)[0] }
        },
      }
      return provider
    }, [compiled, p.lumi])
    const context = useMemo(() => ({ ...p.lumi, getDataProvider: () => memory }), [p.lumi, memory])
    // UI's native upload controls use local previews. Opening a picker here never writes a library file.
    const registry = useMemo(
      () => ({
        ...runtime.admin.adminRegistry,
        Upload: runtime.ui.uiRegistry.Upload,
        ImageGrid: runtime.ui.uiRegistry.ImageGrid,
      }),
      [],
    )
    const handlers = useMemo(
      () => ({
        openDrawer: (params) => setDrawer(params),
        closeDrawer: () => {
          setDrawer(null)
          setActive((a) => a + 1)
        },
      }),
      [],
    )
    const modal = useMemo(() => {
      if (!drawer || !formSpec) return null
      const copy = structuredClone(formSpec),
        root = copy.elements[copy.root]
      root.props.resource = compiled.spec.elements[compiled.spec.root].props.resource
      if (drawer.id) {
        root.props.id = drawer.id
        delete root.props.initialValues
      }
      root.on = { saved: { action: 'closeDrawer', params: {} } }
      return copy
    }, [drawer, formSpec, compiled])
    const rendered = native(runtime, context, spec, { registry, handlers, agent: false, key: active })
    const body = onSelectCol
      ? h(
          'div',
          {
            className: 'cms-list-stage',
            onClickCapture: (e) => {
              const cell = e.target?.closest?.('th[data-field],td[data-field]')
              const field = cell?.getAttribute('data-field')
              if (!field || !selectableSet.has(field)) return
              onSelectCol(field)
            },
          },
          stageCss && h('style', null, stageCss),
          rendered,
        )
      : rendered
    return h(
      runtime.React.Fragment,
      null,
      body,
      drawer &&
        modal &&
        h(
          ui.LumiDrawer,
          {
            id: 'cms-preview-drawer',
            open: true,
            title: p.t('formPreview'),
            size: 'lg',
            onOpenChange: (v) => {
              if (!v) setDrawer(null)
            },
          },
          native(runtime, context, modal, { registry, handlers, agent: false }),
        ),
    )
  }
}
