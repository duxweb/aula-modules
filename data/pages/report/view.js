import { components, download, request } from './shared.js'
import { runtimeFilterList, runtimeFilterSchema } from './filters.js'

const exportFormats = [
  { value: 'xlsx', label: 'XLSX' },
  { value: 'csv', label: 'CSV' },
  { value: 'json', label: 'JSON' },
]

export default function (runtime) {
  const c = components(runtime)
  const { h, admin, useState, useMemo, usePage, useLoad, button, style, empty, useReportDisplay } = c

  function Viewer({ page: p, definition, fields }) {
    const { text } = p
    const [current, setCurrent] = useState(1)
    const [size, setSize] = useState(20)
    const [sort, setSort] = useState([])
    const [view, setView] = useState('')
    const [form, setForm] = useState({})
    const [filters, setFilters] = useState([])
    const [exportOpen, setExportOpen] = useState(false)

    const result = useLoad(p, signal => request(p.lumi, 'query', 'POST', {
      report_id: definition.id,
      page: current,
      page_size: size,
      sort,
      view,
      filters,
    }, signal), [definition.id, current, size, sort, view, filters], { inline: true })

    const filterSchema = useMemo(() => runtimeFilterSchema(fields, definition.runtime_filters, p.t), [fields, definition.runtime_filters, p.locale])
    const changeFilters = next => {
      setForm(next)
      setFilters(runtimeFilterList(fields, definition.runtime_filters, next))
      setCurrent(1)
    }
    const handleSort = next => {
      setSort(next)
      setCurrent(1)
    }

    const { total, chart, displayRows, gridColumns, links, hasChart, chartLabel, chartNode, totalsNode } = useReportDisplay(
      p,
      definition,
      fields,
      result.data?.data,
      handleSort,
    )
    const navigable = path => { try { return new URL(path, location.origin).origin === location.origin } catch { return false } }
    const showTable = !hasChart || chart.show_table !== false
    const chartCard = chartNode && h(admin.LumiDashboardCard, { title: chartLabel }, chartNode)

    const exportAction = p.can('data.export.create')
      ? button(text('export'), 'download', () => setExportOpen(true), { appearance: 'solid' })
      : undefined

    const pageState = result.error && !result.data
      ? {
          kind: 'error',
          title: text('requestFailed'),
          reason: result.error,
          nextStep: text('retry'),
          actionLabel: text('retry'),
          onAction: result.reload,
        }
      : undefined

    return h(runtime.React.Fragment, null,
      style(),
      h(admin.LumiListPage, {
        title: definition.name,
        actions: exportAction,
        state: pageState,
        views: definition.views?.length > 0
          ? {
              options: [{ name: '', label: text('all') }, ...definition.views.map(v => ({ name: v.key, label: v.label || v.key }))],
              value: view,
              onChange: value => { setView(value); setCurrent(1) },
            }
          : undefined,
        panel: filterSchema.fields.length > 0
          ? {
              layout: filterSchema.fields.length > 4 ? 'panel' : 'inline',
              active: filters.length,
              onReset: () => changeFilters({}),
              bar: {
                schema: filterSchema,
                applyMode: 'immediate',
                value: form,
                onChange: changeFilters,
              },
            }
          : undefined,
        toolbar: showTable ? chartCard : undefined,
        results: !showTable ? chartCard : undefined,
        grid: showTable
          ? {
              rows: displayRows,
              columns: gridColumns,
              rowKey: '__key',
              loading: result.loading,
              page: current,
              pageSize: size,
              total,
              pageSizeOptions: [20, 50, 100, 200],
              onPageChange: setCurrent,
              onPageSizeChange: n => { setSize(n); setCurrent(1) },
              sorters: sort.map(key => ({ field: key.replace(/^-/, ''), order: key.startsWith('-') ? 'desc' : 'asc' })),
              onSort: sorters => handleSort(sorters.map(s => (s.order === 'desc' ? '-' : '') + s.field)),
              onRowClick: links.length ? row => {
                const path = links[0].drill_link.replace(/\{(\w+)\}/g, (_, key) => encodeURIComponent(row.__row[key] ?? ''))
                if (navigable(path)) p.go(path)
              } : undefined,
              footerStart: totalsNode,
            }
          : undefined,
        exportDialog: p.can('data.export.create')
          ? {
              open: exportOpen,
              onOpenChange: setExportOpen,
              title: text('export'),
              formats: exportFormats,
              confirmLabel: text('export'),
              cancelLabel: text('cancel'),
              onExport: async ({ format, filters: modalFilters }) => {
                const exportFilters = runtimeFilterList(fields, definition.runtime_filters, modalFilters)
                const queued = await download(
                  p.lumi,
                  'exports',
                  {
                    report_id: definition.id,
                    sort,
                    view,
                    filters: exportFilters,
                    snapshot_id: result.data?.meta?.snapshot_id || 0,
                    format,
                  },
                  definition.slug + '.' + format,
                )
                if (queued) p.toast.open({ tone: 'success', message: text('queued') })
              },
            }
          : undefined,
      }))
  }

  return function ReportView({ params = {} }) {
    const p = usePage()
    const location = runtime.lumi.useParsedLocation()
    const match = (location.pathname || window.location.pathname).match(/\/data\/reports\/v\/([^/]+)/)
    const slug = params.slug || (match ? decodeURIComponent(match[1]) : '')
    const load = useLoad(p, async signal => {
      const [definition, meta] = await Promise.all([
        request(p.lumi, 'by-slug/' + encodeURIComponent(slug), 'GET', undefined, signal),
        request(p.lumi, 'datasets', 'GET', undefined, signal),
      ])
      const dataset = meta.items.find(ds => ds.key === definition.dataset_key)
      const joined = (dataset?.relations || []).filter(r => (definition.joins || []).includes(r.key)).flatMap(r => r.columns || [])
      return { definition, fields: [...(dataset?.fields || []), ...joined] }
    }, [slug, p.lumi], { enabled: Boolean(slug), inline: true })
    if (!load.data) return h(admin.LumiPage, { stack: true }, load.loading ? h(admin.LumiLoadingState) : empty(p, load.error, button(p.text('retry'), 'refresh', load.reload)))
    return h(Viewer, { key: slug, page: p, ...load.data })
  }
}
