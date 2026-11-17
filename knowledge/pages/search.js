export default function (runtime) {
  const { createElement: h, useEffect, useState } = runtime.React
  return function KnowledgeSearch() {
    const lumi = runtime.lumi.useLumi()
    const { t } = runtime.ui.useUiText()
    const [bases, setBases] = useState([])
    const [base, setBase] = useState('')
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
    const inputClass = 'w-full rounded-md border border-border bg-background px-3 py-2'
    return h('section', { style: { display: 'grid', gap: 20, padding: 8, maxWidth: 1024, margin: '0 auto' }, className: 'mx-auto max-w-4xl space-y-5 p-6' },
      h('h1', { style: { fontSize: 24, fontWeight: 600, lineHeight: 1.3 }, className: 'text-2xl font-semibold' }, t('knowledge.search', 'Search knowledge')),
      h('form', { onSubmit: submit, className: 'space-y-4' },
        h('label', { className: 'block space-y-2' },
          h('span', null, t('knowledge.base', 'Knowledge base')),
          h('select', { required: true, value: base, onChange: event => setBase(event.target.value), className: inputClass },
            h('option', { value: '' }, t('knowledge.chooseBase', 'Choose a knowledge base')),
            ...bases.filter(item => item.enabled).map(item => h('option', { key: item.id, value: item.id }, item.name)))),
        h('label', { className: 'block space-y-2' },
          h('span', null, t('knowledge.query', 'Search query')),
          h('input', { required: true, value: query, onChange: event => setQuery(event.target.value), className: inputClass })),
        h('button', { type: 'submit', disabled: busy || !base || !query.trim(), className: 'rounded-md bg-primary px-4 py-2 text-primary-foreground disabled:opacity-50' }, busy ? t('knowledge.searching', 'Searching…') : t('knowledge.search', 'Search knowledge'))),
      error ? h('p', { role: 'alert', className: 'text-destructive' }, error) : null,
      results ? h('ol', { className: 'space-y-3', 'aria-label': t('knowledge.results', 'Search results') },
        ...results.map(item => h('li', { key: item.id, className: 'space-y-2 rounded-lg border border-border p-4' },
          h('div', { className: 'text-sm text-muted-foreground' }, item.metadata?.filename ?? item.id, ' · ', Number(item.score).toFixed(3)),
          h('p', { className: 'whitespace-pre-wrap text-sm' }, item.text))),
        results.length === 0 ? h('li', null, t('knowledge.empty', 'No matching documents.')) : null) : null)
  }
}
