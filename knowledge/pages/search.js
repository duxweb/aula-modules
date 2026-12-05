// Standalone Retrieval & Hit Test page: full-text Bleve BM25 search across all
// enabled knowledge bases or scoped by base, domain, and document, with safe
// React <mark> highlights and surrounding context viewer.
import { DEFAULT_SCOPES, renderHighlight, resolveScope } from './shared.js'

const SEARCH_STYLE = `
.kb-search__grid{display:grid;grid-template-columns:18rem minmax(0,1fr);gap:var(--lumi-space-4);align-items:start}
.kb-search__grow{flex:1 1 auto;min-width:0}
.kb-ws__mark{padding:0 2px;border-radius:var(--lumi-radius-sm);background:color-mix(in oklab,var(--lumi-ui-tone-warning) 26%,transparent);color:var(--foreground)}
@media (max-width:900px){.kb-search__grid{grid-template-columns:minmax(0,1fr)}}
`

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function KnowledgeSearchPage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const go = runtime.lumi.useGo ? runtime.lumi.useGo() : null
    const { t } = ui.useUiText()

    const [bases, setBases] = useState([])
    const [scopes, setScopes] = useState(DEFAULT_SCOPES)
    const [docs, setDocs] = useState([])

    const [baseId, setBaseId] = useState('')
    const [scopeFilter, setScopeFilter] = useState('')
    const [docId, setDocId] = useState('')
    const [query, setQuery] = useState('')
    const [topK, setTopK] = useState(8)
    const [minScore, setMinScore] = useState(0)
    const [titleBoost, setTitleBoost] = useState(true)

    const [searching, setSearching] = useState(false)
    const [result, setResult] = useState(null)
    const [contextModal, setContextModal] = useState(null)

    const loadMeta = useCallback(async () => {
      try {
        const res = await lumi.getDataProvider().custom({ url: 'knowledge-bases', method: 'GET' })
        setBases(Array.isArray(res?.data) ? res.data : [])
        if (Array.isArray(res?.scopes) && res.scopes.length > 0) {
          setScopes(res.scopes)
        }
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Failed to load knowledge bases' })
      }
    }, [lumi, toast])

    useEffect(() => { void loadMeta() }, [loadMeta])

    useEffect(() => {
      setDocId('')
      if (!baseId) {
        setDocs([])
        return
      }
      let active = true
      ;(async () => {
        try {
          const res = await lumi.getDataProvider().custom({
            url: 'knowledge/documents?knowledge_base_id=' + encodeURIComponent(baseId) + '&page=1&pageSize=200',
            method: 'GET',
          })
          if (active) setDocs(Array.isArray(res?.data) ? res.data : [])
        }
        catch {
          if (active) setDocs([])
        }
      })()
      return () => { active = false }
    }, [baseId, lumi])

    const enabledBases = useMemo(() => bases.filter(b => b.enabled !== false), [bases])
    const baseMap = useMemo(() => {
      const m = {}
      for (const b of bases) m[b.id] = b
      return m
    }, [bases])
    const scopeMap = useMemo(() => {
      const m = {}
      for (const s of scopes) m[s.key] = s
      return m
    }, [scopes])

    const openBase = id => {
      if (go) go({ to: '/knowledge/bases?id=' + id })
      else window.location.href = '/admin/knowledge/bases?id=' + id
    }

    async function runSearch(e) {
      if (e) e.preventDefault()
      if (!query.trim() || searching) return
      setSearching(true)
      try {
        const payload = {
          query: query.trim(),
          limit: Number(topK) || 8,
          min_score: Number(minScore) || 0,
          title_boost: Boolean(titleBoost),
        }
        if (baseId) {
          payload.knowledge_base_id = Number(baseId)
        }
        else if (scopeFilter) {
          payload.scope = scopeFilter
        }
        if (docId) {
          payload.document_id = Number(docId)
        }
        const res = await lumi.getDataProvider().custom({ url: 'knowledge/search', method: 'POST', payload })
        setResult(res?.data || { items: [], total: 0, duration_ms: 0 })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Search failed' })
      }
      finally {
        setSearching(false)
      }
    }

    async function openContext(hit) {
      try {
        const res = await lumi.getDataProvider().custom({
          url: `knowledge/documents/${hit.document_id}/read?around=${hit.seq}`,
          method: 'GET',
        })
        setContextModal({ hit, data: res?.data || null })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Failed to read document context' })
      }
    }

    return h(admin.LumiPage, { stack: true, ariaLabel: t('knowledge.searchMenu', 'Search') },
      h('style', { href: 'knowledge-search', precedence: 'default' }, SEARCH_STYLE),
      h(admin.LumiPageHeader, {
        title: t('knowledge.searchMenu', 'Search'),
        description: t('knowledge.searchPageDesc', 'Run Bleve BM25 full-text search across knowledge bases with highlighted snippets and document context'),
      }),
      h('div', { className: 'kb-search__grid' },
        h('div', { className: 'lumi-box flex flex-col gap-4' },
          h(ui.LumiFormField, { label: t('knowledge.targetBase', 'Target knowledge base') },
            h(ui.LumiSelect, {
              value: baseId || null,
              clearable: true,
              placeholder: t('knowledge.allEnabledBases', 'All enabled knowledge bases'),
              options: enabledBases.map(b => ({ value: String(b.id), label: b.name })),
              onChange: next => {
                setBaseId(next || '')
                if (next) setScopeFilter('')
              },
            })),
          !baseId && scopes.length > 1
            ? h(ui.LumiFormField, { label: t('knowledge.scope', 'Scope') },
                h(ui.LumiSelect, {
                  value: scopeFilter || null,
                  clearable: true,
                  placeholder: t('knowledge.scopeAll', 'All scopes'),
                  options: scopes.map(s => ({
                    value: s.key,
                    label: resolveScope(t, scopeMap, s.key).label,
                  })),
                  onChange: next => setScopeFilter(next || ''),
                }))
            : null,
          baseId
            ? h(ui.LumiFormField, { label: t('knowledge.hitDocFilter', 'Filter document') },
                h(ui.LumiSelect, {
                  value: docId || null,
                  clearable: true,
                  placeholder: t('knowledge.hitAllDocs', 'All documents'),
                  options: docs.map(d => ({ value: String(d.id), label: d.title || d.filename || ('#' + d.id) })),
                  onChange: next => setDocId(next || ''),
                }))
            : null,
          h(ui.LumiFormField, { label: t('knowledge.hitTopK', 'Top K'), widget: 'NumberInput', fieldType: 'number', min: 1, max: 20, value: topK, onChange: v => setTopK(v ?? 8) }),
          h(ui.LumiFormField, { label: t('knowledge.hitMinScore', 'Min score'), widget: 'NumberInput', fieldType: 'number', min: 0, max: 100, step: 0.1, value: minScore, onChange: v => setMinScore(v ?? 0) }),
          h(ui.LumiSwitch, {
            variant: 'card',
            label: t('knowledge.hitTitleBoost', 'Boost titles & headings'),
            value: Boolean(titleBoost),
            onChange: v => setTitleBoost(Boolean(v)),
          })),
        h('div', { className: 'flex flex-col gap-4 min-w-0' },
          h('form', { className: 'flex items-center gap-2', onSubmit: runSearch },
            h('div', { className: 'lumi-list-page__search kb-search__grow' },
              h(ui.LumiIcon, { name: 'search', 'aria-hidden': true }),
              h(ui.LumiInput, {
                value: query,
                clearable: true,
                placeholder: t('knowledge.searchQueryPlaceholder', 'Enter keywords or a question to search'),
                ariaLabel: t('knowledge.searchQueryPlaceholder', 'Enter keywords or a question to search'),
                onChange: setQuery,
              })),
            h(ui.LumiButton, {
              type: 'submit',
              icon: 'search-01',
              appearance: 'solid',
              loading: searching,
              disabled: !query.trim(),
              label: t('knowledge.searchSubmit', 'Search'),
            })),
          !result
            ? h(admin.LumiEmptyState, {
                kind: 'empty',
                surface: 'dashed',
                title: t('knowledge.searchMenu', 'Search'),
                reason: t('knowledge.hitHint', 'Enter keywords or a question to test full-text ranking and highlights'),
              })
            : result.items.length === 0
              ? h(admin.LumiEmptyState, {
                  kind: 'empty',
                  surface: 'dashed',
                  title: t('knowledge.hitEmpty', 'No matching chunks'),
                })
              : h('div', { className: 'flex flex-col gap-3' },
                  h('div', { className: 'flex items-center gap-4 flex-wrap text-caption text-muted-foreground tabular-nums' },
                    h('span', null, t('knowledge.hitCount', '{count} hits', { count: result.total })),
                    h('span', null, `${result.duration_ms ?? 0} ms`),
                    h('span', null, 'Bleve BM25')),
                  result.items.map(hit => {
                    const kb = baseMap[hit.knowledge_base_id]
                    return h('article', { key: hit.chunk_id, className: 'lumi-box flex flex-col gap-2' },
                      h('div', { className: 'flex items-center justify-between gap-2 flex-wrap' },
                        h('div', { className: 'flex items-center gap-2 min-w-0 flex-wrap' },
                          kb ? h(ui.LumiBadge, { label: kb.name, tone: 'brand', appearance: 'soft' }) : null,
                          h(ui.LumiBadge, { label: `#${hit.seq}`, tone: 'neutral', appearance: 'soft' }),
                          h('span', { className: 'text-sm text-foreground truncate' }, hit.document_title),
                          hit.heading_path ? h('span', { className: 'text-caption text-muted-foreground truncate' }, hit.heading_path) : null),
                        h('div', { className: 'flex items-center gap-2 shrink-0' },
                          h(ui.LumiBadge, { label: `${Number(hit.score || 0).toFixed(2)}`, tone: 'info', appearance: 'soft' }),
                          h(ui.LumiButton, {
                            label: t('knowledge.viewContext', 'View context'),
                            appearance: 'ghost',
                            size: 'xs',
                            onClick: () => void openContext(hit),
                          }),
                          kb
                            ? h(ui.LumiButton, {
                                label: t('knowledge.openBase', 'Open base'),
                                appearance: 'ghost',
                                size: 'xs',
                                onClick: () => openBase(kb.id),
                              })
                            : null)),
                      h('p', { className: 'm-0 text-sm text-foreground leading-relaxed whitespace-pre-wrap break-words' },
                        hit.highlight ? renderHighlight(h, hit.highlight) : hit.content),
                      hit.answer
                        ? h('div', { className: 'lumi-box-subtle whitespace-pre-wrap break-words text-sm text-foreground' }, hit.answer)
                        : null)
                  })))),
      h(ui.LumiDialog, {
        open: Boolean(contextModal),
        size: 'lg',
        title: contextModal ? (contextModal.data?.title || contextModal.hit.document_title || t('knowledge.contextTitle', 'Document context')) : '',
        cancelText: t('knowledge.cancel', 'Cancel'),
        onOpenChange: next => { if (!next) setContextModal(null) },
      },
      contextModal?.data?.chunks
        ? h('div', { className: 'flex flex-col gap-3 max-h-72 overflow-y-auto' },
            contextModal.data.chunks.map(ch => h('div', {
              key: ch.id,
              className: ch.seq === contextModal.hit.seq
                ? 'flex flex-col gap-1 p-3 border border-brand rounded-control bg-subtle'
                : 'flex flex-col gap-1 p-3 border border-border rounded-control bg-card',
            },
            h('div', { className: 'flex items-center gap-2 text-caption text-muted-foreground' },
              h(ui.LumiBadge, { label: `#${ch.seq}`, tone: ch.seq === contextModal.hit.seq ? 'brand' : 'neutral', appearance: 'soft' }),
              ch.heading_path ? h('span', { className: 'truncate' }, ch.heading_path) : null),
            h('p', { className: 'm-0 text-sm text-foreground whitespace-pre-wrap break-words' }, ch.content),
            ch.answer ? h('div', { className: 'lumi-box-subtle whitespace-pre-wrap break-words text-sm text-foreground' }, ch.answer) : null)))
        : null))
  }
}
