import { components, download, formatBytes, formatDuration, request, withQuery } from './shared.js'

export default function (runtime) {
  const { h, admin, useState, useMemo, usePage, useLoad, button, dialog, style } = components(runtime)
  return function ReportExports({ query = {} }) {
    const p = usePage()
    const { text } = p
    const [page, setPage] = useState(1)
    const [size, setSize] = useState(20)
    const [deleting, setDeleting] = useState(null)
    const id = Number(query.id) || undefined
    const list = useLoad(p, signal => request(p.lumi, withQuery('exports', { page, page_size: size, id }), 'GET', undefined, signal), [id, page, size])
    const rows = useMemo(() => (list.data?.items || []).map(row => ({
      ...row, bytes: formatBytes(row.file_size), duration: formatDuration(row.duration_ms), detail: row.error || row.dataset_key,
    })), [list.data])
    const states = ['pending', 'running', 'failed', 'succeeded']
    const columns = [
      { field: 'report_name', label: text('name'), kind: 'entity', descriptionField: 'detail' },
      { field: 'format', label: text('format'), kind: 'code' },
      { field: 'status', label: text('status'), kind: 'badge', valueMap: Object.fromEntries(states.map(k => [k, text(k)])),
        toneMap: { pending: 'neutral', running: 'info', failed: 'danger', succeeded: 'success' } },
      { field: 'row_count', label: text('rowCount'), align: 'right' },
      { field: 'bytes', label: text('size') },
      { field: 'duration', label: text('duration') },
      { field: 'expires_at', label: text('expires'), kind: 'datetime' },
      { field: 'actions', label: text('actions'), kind: 'actions' },
    ]
    return h(runtime.React.Fragment, null,
      style(),
      h(admin.LumiListPage, {
        title: text('exports'),
        actions: h('div', { className: 'rpt-tools' },
          id && button(text('all'), 'list-view', () => p.go('/data/exports')),
          button(text('refresh'), 'refresh', list.reload)),
        grid: {
          rows,
          columns,
          rowKey: 'id',
          loading: list.loading,
          page,
          pageSize: size,
          total: list.data?.total ?? 0,
          pageSizeOptions: [20, 50, 100],
          onPageChange: setPage,
          onPageSizeChange: n => { setSize(n); setPage(1) },
          renderRowActions: row => [
            row.status === 'succeeded' && new Date(row.expires_at).getTime() > Date.now() && button(text('download'), 'download', () => p.act(() =>
              download(p.lumi, 'exports/' + row.id + '/download', null, (row.report_name || 'report') + '.' + row.format)), { size: 'sm', disabled: p.busy }),
            p.can('data.export.delete') && button(text('delete'), 'delete-02', () => setDeleting(row), { size: 'sm', appearance: 'ghost' }),
          ].filter(Boolean),
        },
      }),
      dialog(p, deleting, () => setDeleting(null), async () => {
        await request(p.lumi, 'exports/' + deleting.id, 'DELETE')
        if (rows.length === 1 && page > 1) setPage(page - 1); else list.reload()
      }))
  }
}
