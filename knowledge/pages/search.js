const STYLE = `
.kb-search__form{display:grid;grid-template-columns:minmax(0,14rem) minmax(0,1fr) auto;gap:var(--lumi-space-3);align-items:end}
@media(max-width:720px){.kb-search__form{grid-template-columns:minmax(0,1fr)}}
.kb-search__hits{display:grid;gap:var(--lumi-space-3);margin:0;padding:0;list-style:none}
.kb-search__hit{display:grid;gap:var(--lumi-space-2);padding:var(--lumi-space-4);border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card)}
.kb-search__meta{color:var(--muted-foreground);font-size:var(--lumi-fs-caption);font-variant-numeric:tabular-nums}
.kb-search__text{margin:0;font-size:var(--lumi-fs-body);line-height:var(--lumi-leading-copy);white-space:pre-wrap}
`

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
      h('style', { href: 'knowledge-search', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, { title }),
      h(admin.LumiDashboardCard, null,
        h('form', { className: 'kb-search__form', onSubmit: submit },
          h(ui.LumiFormField, { label: baseLabel },
            h(ui.LumiSelect, { value: base, onChange: setBase, ariaLabel: baseLabel, placeholder: t('knowledge.chooseBase', 'Choose a knowledge base'),
              options: bases.filter(item => item.enabled).map(item => ({ value: String(item.id), label: item.name })) })),
          h(ui.LumiFormField, { label: queryLabel },
            h(ui.LumiInput, { value: query, onChange: setQuery, ariaLabel: queryLabel })),
          h(ui.LumiButton, { type: 'submit', appearance: 'solid', icon: 'search-01', loading: busy, disabled: !base || !query.trim(), label: busy ? t('knowledge.searching', 'Searching…') : t('knowledge.searchSubmit', 'Search') }))),
      error ? h(ui.LumiAlert, { tone: 'danger', message: error }) : null,
      results && (results.length === 0
        ? h(admin.LumiEmptyState, { kind: 'empty', surface: 'dashed', title: t('knowledge.empty', 'No matching documents') })
        : h('ol', { className: 'kb-search__hits', 'aria-label': t('knowledge.results', 'Search results') },
          results.map(item => h('li', { key: item.id, className: 'kb-search__hit' },
            h('div', { className: 'kb-search__meta' }, item.metadata?.filename ?? item.id, ' · ', Number(item.score).toFixed(3)),
            h('p', { className: 'kb-search__text' }, item.text))))))
  }
}
