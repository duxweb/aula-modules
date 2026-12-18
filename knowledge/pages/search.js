const PAGE_SIZE = 10

export default function (runtime) {
  const { createElement: h, Fragment, useEffect, useRef, useState } = runtime.React
  const { admin, ui } = runtime

  return function KnowledgeSearchPage() {
    const { t } = ui.useUiText()
    const lumi = runtime.lumi.useLumi()
    const canList = runtime.lumi.useAccess()('knowledge.base.list')
    const { go } = runtime.lumi.useNavigation()
    const [retry, setRetry] = useState(0)
    const [meta, setMeta] = useState(null)
    const [query, setQuery] = useState('')
    const [baseId, setBaseId] = useState('')
    const [minScore, setMinScore] = useState(0)
    const [response, setResponse] = useState(null)
    const request = useRef(0)
    const resultsTop = useRef(null)

    useEffect(() => {
      let active = true
      setMeta(null)
      setResponse(null)
      setBaseId('')
      request.current++
      if (canList) void load()
      async function load() {
        try {
          const res = await lumi.getDataProvider().custom({ url: 'knowledge-bases', method: 'GET' })
          if (active) setMeta({ bases: res.data.filter(base => base.enabled) })
        }
        catch {
          if (active) setMeta({ failed: true })
        }
      }
      return () => {
        active = false
        request.current++
      }
    }, [lumi, canList, retry])

    const bases = meta?.bases ?? []
    const noBases = canList && Boolean(meta?.bases) && !bases.length
    const pending = canList && !meta
    const loading = response?.loading === true
    const blocked = noBases || pending || Boolean(meta?.failed)
    const home = !response && !blocked
    const hasFilters = Boolean(baseId || minScore)
    const page = response?.page ?? 1
    const current = response?.pages[page - 1]
    const dirty = response && (response.params.query !== query.trim() || response.params.min_score !== (minScore ?? 0)
      || (response.params.knowledge_base_id ?? 0) !== Number(baseId))

    useEffect(() => {
      if (current && response.pages.length > 1) resultsTop.current?.scrollIntoView({ block: 'start' })
    }, [current])

    async function loadPage(params, pages) {
      const id = ++request.current
      const cursor = pages.at(-1)?.next_cursor
      const state = { id, params, pages, page: pages.length + 1 }
      setResponse({ ...state, loading: true })
      try {
        const result = await lumi.getDataProvider().custom({
          url: 'knowledge/search', method: 'POST', payload: cursor ? { ...params, cursor } : params,
        })
        if (request.current !== id) return
        const data = result.data
        const items = data.items ?? []
        // A collection can shrink between pages. Keep the previous page usable.
        if (cursor && !items.length) {
          const previous = [...pages]
          previous[previous.length - 1] = { ...previous.at(-1), next_cursor: undefined }
          setResponse({ ...state, pages: previous, page: previous.length })
          return
        }
        setResponse({ ...state, pages: [...pages, { ...data, items }] })
      }
      catch {
        if (request.current === id) setResponse({ ...state, failed: true })
      }
    }

    function runSearch(text, reset = false) {
      if (!text.trim() || blocked) return
      const score = reset ? 0 : Math.min(100, Math.max(0, Math.round((minScore ?? 0) * 10) / 10))
      setMinScore(score)
      if (reset) setBaseId('')
      const params = { query: text.trim(), pageSize: PAGE_SIZE, min_score: score }
      if (!reset && canList && baseId) params.knowledge_base_id = Number(baseId)
      void loadPage(params, [])
    }

    function changeQuery(value) {
      setQuery(value)
      if (!value.trim()) {
        request.current++
        setResponse(null)
      }
    }

    function changePage(next) {
      if (dirty || loading || next < 1) return
      if (response.pages[next - 1]) setResponse({ ...response, page: next })
      else if (next === page + 1 && current.next_cursor) void loadPage(response.params, response.pages)
    }

    function results() {
      if (pending || loading) return h(admin.LumiLoadingState)
      if (meta?.failed || response?.failed) {
        return h(admin.LumiEmptyState, {
          kind: 'error', surface: 'dashed',
          title: meta?.failed ? t('knowledge.reader.basesFailed', 'Could not load knowledge bases') : t('knowledge.search.failed', 'Search failed'),
          reason: t('knowledge.reader.retryHint', 'Check your connection and try again'),
          nextStep: '',
          actionLabel: t('knowledge.retry', 'Retry'),
          onAction: () => {
            if (meta?.failed) setRetry(n => n + 1)
            else if (dirty) runSearch(query)
            else void loadPage(response.params, response.pages)
          },
        })
      }
      if (noBases) {
        return h(admin.LumiEmptyState, {
          kind: 'empty', surface: 'dashed', icon: 'book-open-01',
          title: t('knowledge.search.noBases', 'No available knowledge bases'),
          reason: t('knowledge.search.noBasesHint', 'Create and enable a knowledge base, then import documents to search'),
          actionLabel: t('knowledge.search.openBases', 'Go to knowledge bases'),
          onAction: () => go({ to: '/knowledge/bases' }),
        })
      }
      if (!current) return null
      if (!current.items.length) {
        return h(admin.LumiEmptyState, {
          kind: 'empty', surface: 'dashed', illustration: 'search',
          title: t('knowledge.hitEmpty', 'No matching chunks'),
          reason: t('knowledge.search.emptyHint', 'Try fewer keywords or less restrictive filters'),
          actionLabel: hasFilters ? t('knowledge.resetFilters', 'Reset filters') : t('knowledge.search.again', 'Search again'),
          onAction: hasFilters ? () => runSearch(query, true) : () => changeQuery(''),
        })
      }
      const byId = new Map(bases.map(base => [base.id, base]))
      const paged = page > 1 || Boolean(current.next_cursor)
      return h(Fragment, null,
        h('div', { ref: resultsTop }, h(admin.LumiSearchResults, {
          key: `${response.id}:${page}`,
          firstRank: paged ? (page - 1) * PAGE_SIZE + 1 : undefined,
          topScore: response.pages[0].items[0]?.score,
          durationMs: current.duration_ms,
          documentCount: paged ? undefined : new Set(current.items.map(hit => hit.document_id)).size,
          items: current.items.map(hit => {
            const base = byId.get(hit.knowledge_base_id)
            return {
              id: hit.chunk_id,
              title: hit.document_title || hit.filename || t('knowledge.search.untitled', 'Untitled document'),
              source: base?.name, sourceColor: base?.color,
              position: t('knowledge.search.chunk', 'Chunk {seq}', { seq: hit.seq }),
              content: hit.content, highlight: hit.highlight, answer: hit.answer,
              heading: hit.heading_path, score: hit.score,
            }
          }),
        })),
        paged && h(ui.LumiPagination, {
          page, pageSize: PAGE_SIZE, total: 0, hasNextPage: Boolean(current.next_cursor),
          disabled: dirty, onPageChange: changePage,
        }))
    }

    return h(admin.LumiPage, { stack: true, stretch: home },
      !home && h(admin.LumiPageHeader, { title: t('knowledge.searchMenu', 'Search') }),
      h(admin.LumiSearchBar, {
        value: query, onChange: changeQuery, onSearch: runSearch,
        loading, disabled: blocked,
        landing: home ? {
          title: t('knowledge.search.idle', 'Knowledge base search'),
          suggestionLabel: t('knowledge.search.try', 'Try'),
          suggestions: [
            t('knowledge.search.example1', 'Return policy'),
            t('knowledge.search.example2', 'Delivery time'),
            t('knowledge.search.example3', 'After-sales support'),
          ],
        } : undefined,
        placeholder: t('knowledge.searchQueryPlaceholder', 'Enter keywords or a question'),
        submitLabel: t('knowledge.searchSubmit', 'Search'),
        scope: canList ? {
          icon: 'book-open-01',
          label: t('knowledge.targetBase', 'Target knowledge base'),
          placeholder: t('knowledge.allBases', 'All knowledge bases'),
          value: baseId,
          options: bases.map(base => ({ value: String(base.id), label: base.name })),
          onChange: setBaseId,
        } : undefined,
        minimumScore: { label: t('knowledge.search.minScore', 'Minimum score'), value: minScore, onChange: setMinScore },
      }),
      results())
  }
}
