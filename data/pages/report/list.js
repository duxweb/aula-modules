import { components, download, fieldLabel, modes, refreshModes, request, withQuery } from './shared.js'

export default function (runtime) {
  const { h, admin, useState, useMemo, usePage, useLoad, button, dialog, style } = components(runtime)
  return function ReportList() {
    const p = usePage()
    const { text } = p
    const [filters, setFilters] = useState({ keyword: '', category: '', dataset_key: '', mode: '' })
    const [page, setPage] = useState(1)
    const [size, setSize] = useState(20)
    const [deleting, setDeleting] = useState(null)
    const meta = useLoad(p, signal => request(p.lumi, 'datasets', 'GET', undefined, signal), [p.lumi])
    const list = useLoad(p, signal => request(p.lumi, withQuery('definitions', { ...filters, page, page_size: size }), 'GET', undefined, signal), [filters, page, size], { delay: 180 })
    const change = (key, value) => { setFilters(cur => ({ ...cur, [key]: value || '' })); setPage(1) }
    const datasetOptions = (meta.data?.items || []).map(ds => ({ value: ds.key, label: fieldLabel(ds, p.t) }))
    const rows = useMemo(() => (list.data?.items || []).map(row => ({
      ...row, refreshMode: row.refresh?.mode || 'realtime', publishState: row.publish?.enabled ? 'published' : 'unpublished',
    })), [list.data])
    const columns = [
      { field: 'name', label: text('name'), kind: 'entity', descriptionField: 'slug' },
      { field: 'dataset_key', label: text('dataset'), kind: 'code' },
      { field: 'category', label: text('category') },
      { field: 'mode', label: text('mode'), kind: 'badge', valueMap: Object.fromEntries(modes.map(k => [k, text(k)])), toneMap: { detail: 'neutral', summary: 'brand' } },
      { field: 'refreshMode', label: text('refreshMode'), kind: 'badge', valueMap: Object.fromEntries(refreshModes.map(k => [k, text(k)])), toneMap: { realtime: 'success', cached: 'info', scheduled: 'warning' } },
      { field: 'publishState', label: text('publish'), kind: 'badge', valueMap: { published: text('published'), unpublished: text('unpublished') }, toneMap: { published: 'success', unpublished: 'neutral' } },
      { field: 'enabled', label: text('enabled'), kind: 'switch', editable: p.can('data.report.edit') },
      { field: 'actions', label: text('actions'), kind: 'actions' },
    ]
    const create = p.can('data.report.create') && button(text('new'), 'plus', () => p.go('/data/reports/builder'), { appearance: 'solid' })
    const icon = (key, glyph, fn) => button(text(key), glyph, fn, { size: 'sm', appearance: 'ghost', shape: 'square', disabled: p.busy })
    const saveEnabled = ({ row, value }) => p.act(async () => {
      const report = await request(p.lumi, 'definitions/' + row.id)
      await request(p.lumi, 'definitions/' + row.id, 'PUT', { ...report, enabled: value })
      list.reload()
    })
    const activeFilters = [filters.dataset_key, filters.category].filter(Boolean).length
    return h(runtime.React.Fragment, null,
      style(),
      h(admin.LumiListPage, {
        title: text('definitions'),
        actions: create,
        views: {
          options: [{ name: '', label: text('allModes') }, ...modes.map(k => ({ name: k, label: text(k) }))],
          value: filters.mode,
          onChange: v => change('mode', v),
        },
        search: {
          value: filters.keyword,
          placeholder: text('search'),
          onChange: v => change('keyword', v),
        },
        panel: {
          layout: 'inline',
          active: activeFilters,
          onReset: () => { setFilters(cur => ({ ...cur, dataset_key: '', category: '' })); setPage(1) },
          bar: {
            applyMode: 'immediate',
            value: { dataset_key: filters.dataset_key || undefined, category: filters.category || undefined },
            onChange: next => { setFilters(cur => ({ ...cur, dataset_key: next?.dataset_key || '', category: next?.category || '' })); setPage(1) },
            schema: {
              fields: [
                { field: 'dataset_key', label: text('dataset'), widget: 'select', options: datasetOptions },
                { field: 'category', label: text('category'), widget: 'search' },
              ],
            },
          },
        },
        grid: {
          rows,
          columns,
          rowKey: 'id',
          loading: list.loading,
          total: list.data?.total ?? 0,
          page,
          pageSize: size,
          pageSizeOptions: [20, 50, 100],
          onPageChange: setPage,
          onPageSizeChange: n => { setSize(n); setPage(1) },
          onCellEdit: saveEnabled,
          renderRowActions: row => [
            row.enabled && icon('open', 'view', () => p.go('/data/reports/v/' + encodeURIComponent(row.slug))),
            p.can('data.report.edit') && icon('edit', 'edit', () => p.go('/data/reports/builder/' + row.id)),
            p.can('data.report.duplicate') && icon('action.duplicate', 'copy', () => p.act(async () => { await request(p.lumi, 'definitions/' + row.id + '/duplicate', 'POST', {}); list.reload() })),
            row.enabled && p.can('data.export.create') && icon('export', 'download', () => p.act(async () => {
              const queued = await download(p.lumi, 'exports', { report_id: row.id, format: 'xlsx' }, row.slug + '.xlsx')
              if (queued) p.toast.open({ tone: 'success', message: text('queued') })
            })),
            p.can('data.report.delete') && icon('delete', 'delete-02', () => setDeleting(row)),
          ].filter(Boolean),
        },
      }),
      dialog(p, deleting, () => setDeleting(null), async () => {
        await request(p.lumi, 'definitions/' + deleting.id, 'DELETE')
        if (rows.length === 1 && page > 1) setPage(page - 1); else list.reload()
      }))
  }
}
