const STYLE = `
.ai-logs__err-icon{display:inline-flex;align-items:center;justify-content:center;padding:2px;border-radius:var(--lumi-radius-item);color:var(--lumi-text-danger);cursor:help}
.ai-logs__err-icon:focus-visible{outline:2px solid var(--ring);outline-offset:1px}
`

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function UsageLogsPage() {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const [view, setView] = useState('')
    const [searchText, setSearchText] = useState('')
    const [keyword, setKeyword] = useState('')
    const [filterModel, setFilterModel] = useState({})
    const [page, setPage] = useState(1)
    const [pageSize, setPageSize] = useState(20)
    const [rows, setRows] = useState([])
    const [total, setTotal] = useState(0)
    const [loading, setLoading] = useState(true)
    const [assistantOptions, setAssistantOptions] = useState([])
    const [modelOptions, setModelOptions] = useState([])

    useEffect(() => {
      const timer = setTimeout(() => {
        setKeyword(searchText.trim())
        setPage(1)
      }, 250)
      return () => clearTimeout(timer)
    }, [searchText])

    useEffect(() => {
      let live = true
      lumi.getDataProvider().custom({ url: 'ai/usage/filters', method: 'GET' })
        .then(res => {
          if (!live) return
          setAssistantOptions(Array.isArray(res?.data?.assistants) ? res.data.assistants : [])
          setModelOptions(Array.isArray(res?.data?.models) ? res.data.models : [])
        })
        .catch(() => {})
      return () => { live = false }
    }, [lumi])

    const filters = useMemo(() => {
      const list = []
      if (view) list.push({ field: 'status', operator: 'eq', value: view })
      if (keyword) list.push({ field: 'keyword', operator: 'eq', value: keyword })
      if (filterModel.assistant_id) list.push({ field: 'assistant_id', operator: 'eq', value: filterModel.assistant_id })
      if (filterModel.model_id) list.push({ field: 'model_id', operator: 'eq', value: filterModel.model_id })
      if (filterModel.source) list.push({ field: 'source', operator: 'eq', value: filterModel.source })
      if (Array.isArray(filterModel.created_at) && filterModel.created_at.length === 2 && filterModel.created_at[0] && filterModel.created_at[1]) {
        list.push({ field: 'created_at', operator: 'between', value: filterModel.created_at })
      }
      return list
    }, [view, keyword, filterModel])

    const load = useCallback(async () => {
      setLoading(true)
      try {
        const res = await lumi.getDataProvider().getList({
          resource: 'ai/usage',
          pagination: { page, pageSize },
          filters,
        })
        setRows(Array.isArray(res?.data) ? res.data : [])
        setTotal(Number(res?.total ?? res?.raw?.meta?.total ?? 0))
      }
      catch {
        setRows([])
        setTotal(0)
      }
      finally {
        setLoading(false)
      }
    }, [lumi, page, pageSize, filters])

    useEffect(() => { void load() }, [load])
    useEffect(() => {
      const onMutated = () => { void load() }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    const sourceOptions = useMemo(() => [
      { value: 'admin_chat', label: t('ai.usage.sourceAdmin', 'Admin chat') },
      { value: 'user_chat', label: t('ai.usage.sourceUser', 'User chat') },
      { value: 'external_api', label: t('ai.usage.sourceExternal', 'External API') },
      { value: 'embedding', label: t('ai.usage.sourceEmbedding', 'Embedding') },
    ], [t])

    const sourceValueMap = useMemo(() => Object.fromEntries(sourceOptions.map(item => [item.value, item.label])), [sourceOptions])

    const columns = useMemo(() => [
      { field: 'id', label: t('ai.label.id', 'ID'), hidden: true },
      { field: 'created_at', label: t('ai.usage.time', 'Time'), kind: 'datetime' },
      { field: 'owner_id', label: t('ai.label.user', 'User'), labelField: 'owner_name' },
      { field: 'assistant_id', label: t('ai.sessions.agent', 'Agent'), labelField: 'assistant_name' },
      { field: 'model', label: t('ai.label.model', 'Model'), kind: 'code' },
      { field: 'source', label: t('ai.usage.source', 'Source'), kind: 'badge', valueMap: sourceValueMap },
      {
        field: 'status',
        label: t('ai.approval.status', 'Status'),
        kind: 'badge',
        valueMap: {
          success: t('ai.usage.statusOk', 'Success'),
          error: t('ai.usage.statusError', 'Failed'),
        },
        toneMap: { success: 'success', error: 'danger' },
      },
      { field: 'prompt_tokens_display', label: t('ai.label.promptTokens', 'Input tokens') },
      { field: 'cached_tokens_display', label: t('ai.usage.cacheHit', 'Cache hit') },
      { field: 'completion_tokens_display', label: t('ai.label.completionTokens', 'Output tokens') },
      { field: 'total_tokens_display', label: t('ai.usage.totalTokens', 'Total tokens') },
      { field: 'ttft_display', label: t('ai.usage.ttft', 'TTFT') },
      { field: 'duration_display', label: t('ai.label.duration', 'Duration') },
      { field: 'error', label: t('ai.usage.error', 'Error'), width: 72, align: 'center' },
    ], [t, sourceValueMap])

    const activeFilters = [filterModel.assistant_id, filterModel.model_id, filterModel.source, Array.isArray(filterModel.created_at) && filterModel.created_at.length === 2 ? 'date' : ''].filter(Boolean).length

    const renderCell = useCallback((row, column) => {
      if (column.field !== 'error') return undefined
      const errText = typeof row.error === 'string' ? row.error.trim() : ''
      if (!errText) return h('span', { className: 'text-muted-foreground' }, '—')
      return h(ui.LumiTooltip, { content: errText, side: 'left' },
        h('span', { className: 'ai-logs__err-icon', tabIndex: 0, role: 'img', 'aria-label': errText },
          h(ui.LumiIcon, { name: 'alert-circle', size: 16 })))
    }, [h, ui])

    return h(Fragment, null,
      h('style', { href: 'ai-usage-logs', precedence: 'default' }, STYLE),
      h(admin.LumiListPage, {
        title: t('ai.usageLogs', 'Call logs'),
        description: t('ai.usageLogs.pageDesc', 'Inspect call logs and first-token latency by agent, model, source, status and date range'),
        views: {
          options: [
            { name: '', label: t('ai.common.all', 'All') },
            { name: 'success', label: t('ai.usage.statusOk', 'Success') },
            { name: 'error', label: t('ai.usage.statusError', 'Failed') },
          ],
          value: view,
          onChange: next => { setView(next || ''); setPage(1) },
        },
        search: {
          value: searchText,
          placeholder: t('ai.usage.searchLogs', 'Search model, caller or error'),
          onChange: setSearchText,
        },
        panel: {
          layout: 'inline',
          active: activeFilters,
          onReset: () => { setFilterModel({}); setPage(1) },
          bar: {
            applyMode: 'immediate',
            value: filterModel,
            onChange: next => { setFilterModel(next || {}); setPage(1) },
            schema: {
              fields: [
                { field: 'assistant_id', label: t('ai.sessions.agent', 'Agent'), widget: 'select', options: assistantOptions },
                { field: 'model_id', label: t('ai.label.model', 'Model'), widget: 'select', options: modelOptions },
                { field: 'source', label: t('ai.usage.source', 'Source'), widget: 'select', options: sourceOptions },
                { field: 'created_at', label: t('ai.usage.time', 'Time'), widget: 'dateRange' },
              ],
            },
          },
        },
        grid: {
          rows,
          columns,
          rowKey: 'id',
          loading,
          page,
          pageSize,
          total,
          pageSizeOptions: [20, 50, 100],
          onPageChange: setPage,
          onPageSizeChange: next => { setPageSize(next); setPage(1) },
          renderCell,
        },
      }))
  }
}
