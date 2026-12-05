export default function (runtime) {
  const { createElement: h, useEffect, useState } = runtime.React
  const { ui, admin } = runtime
  return function KnowledgeSearch() {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const [bases, setBases] = useState([])
    const [base, setBase] = useState(null)
    const [query, setQuery] = useState('')
    const [results, setResults] = useState(null)
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState('')
    useEffect(() => {
      const controller = new AbortController()
      lumi.getDataProvider().getList({ resource: 'knowledge-bases', pagination: { page: 1, pageSize: 100 }, signal: controller.signal })
        .then(result => setBases(result.data))
        .catch(error => { if (!controller.signal.aborted) setError(error.message) })
      return () => controller.abort()
    }, [lumi])
    async function submit(event) {
      event.preventDefault()
      if (!base || !query.trim() || busy) return
      setBusy(true)
      setError('')
      try {
        const response = await lumi.getDataProvider().custom({ url: 'knowledge/search', method: 'POST', payload: { knowledge_base_id: Number(base), query, limit: 10 } })
        setResults(response.data)
      } catch (error) {
        setError(error.message)
      } finally {
        setBusy(false)
      }
    }
    const title = t('knowledge.search', 'Search knowledge')
    const baseLabel = t('knowledge.base', 'Knowledge base')
    const queryLabel = t('knowledge.query', 'Search query')
    return h(admin.LumiPage, { stack: true },
      h(admin.LumiPageHeader, { title }),
      h(admin.LumiDashboardCard, null,
        h('form', { className: 'flex flex-col md:flex-row gap-3', onSubmit: submit },
          h('div', { className: 'min-w-0' },
            h(ui.LumiFormField, { label: baseLabel },
              h(ui.LumiSelect, { value: base, onChange: setBase, ariaLabel: baseLabel, placeholder: t('knowledge.chooseBase', 'Choose a knowledge base'),
                options: bases.filter(item => item.enabled).map(item => ({ value: String(item.id), label: item.name })) }))),
          h('div', { className: 'flex-1 min-w-0' },
            h(ui.LumiFormField, { label: queryLabel },
              h(ui.LumiInput, { value: query, onChange: setQuery, ariaLabel: queryLabel }))),
          h('div', { className: 'shrink-0 mt-auto' },
            h(ui.LumiButton, { type: 'submit', appearance: 'solid', icon: 'search-01', loading: busy, disabled: !base || !query.trim(), label: busy ? t('knowledge.searching', 'Searching…') : t('knowledge.searchSubmit', 'Search') })))),
      error ? h(ui.LumiAlert, { tone: 'danger', message: error }) : null,
      results && (results.length === 0
        ? h(admin.LumiEmptyState, { kind: 'empty', surface: 'dashed', title: t('knowledge.empty', 'No matching documents') })
        : h('ol', { className: 'grid gap-3 m-0 p-0 list-none', 'aria-label': t('knowledge.results', 'Search results') },
          results.map(item => h('li', { key: item.id, className: 'lumi-box grid gap-2' },
            h('div', { className: 'text-muted-foreground text-caption tabular-nums' }, item.metadata?.filename ?? item.id, ' · ', Number(item.score).toFixed(3)),
            h('p', { className: 'm-0 text-body leading-relaxed whitespace-pre-wrap' }, item.text))))))
  }
}
