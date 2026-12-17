// Standalone Retrieval & Hit Test page: Mode B (left sidebar filter form via
// LumiListPage `aside` + right standalone two-band hit cards), with safe React
// <mark> highlights and 4-line collapsible snippets.
import { DEFAULT_SCOPES, renderHighlight, resolveScope } from './shared.js'

const SEARCH_STYLE = `
.lumi-list-page__layout:has(.kb-search__aside){grid-template-columns:18rem minmax(0,1fr)}
.lumi-list-page__aside:has(.kb-search__aside){padding:var(--lumi-space-4);border-radius:var(--lumi-radius-panel);background:var(--card)}
.lumi-list-page__surface:has(.kb-search__list){border:0;border-radius:0;background:transparent;overflow:visible}
.lumi-list-page__surface:has(.kb-search__list) > .lumi-list-page__results{padding:0}
.kb-search__aside{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
.kb-search__pair{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--lumi-space-3)}
.kb-search__switch{padding-top:var(--lumi-space-3);border-top:1px solid var(--border)}
.kb-search__list{display:flex;flex-direction:column;gap:var(--lumi-space-3)}
.kb-search__results{display:flex;flex-direction:column;gap:var(--lumi-space-3);transition:opacity 0.18s ease}
.kb-search__results--loading{opacity:0.55;pointer-events:none}
.kb-search__summary{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap;padding:0 var(--lumi-space-1)}
.kb-search__actions{display:flex;align-items:center;gap:var(--lumi-space-2)}
.kb-search__actions > :first-child{flex:1}
.kb-search__card{display:flex;flex-direction:column;border:1px solid var(--lumi-card-border,var(--border));border-radius:var(--lumi-radius-panel);background:var(--card);overflow:hidden;transition:border-color 150ms}
.kb-search__card:hover{border-color:color-mix(in oklab,var(--foreground) 20%,var(--border))}
.kb-search__card-head{display:flex;align-items:flex-start;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap;padding:var(--lumi-space-3) var(--lumi-space-4);border-bottom:1px solid var(--border);background:color-mix(in oklab,var(--muted) 32%,var(--card))}
.kb-search__card-title{display:flex;flex-direction:column;gap:var(--lumi-space-1);min-width:0;flex:1 1 auto}
.kb-search__card-body{display:flex;flex-direction:column;gap:var(--lumi-space-3);padding:var(--lumi-space-3) var(--lumi-space-4)}
.kb-search__snippet{margin:0;font-size:var(--lumi-fs-body);line-height:1.65;color:var(--foreground);white-space:pre-wrap;overflow-wrap:anywhere;user-select:text}
.kb-search__clamp{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:4;overflow:hidden}
.kb-search__answer{padding:var(--lumi-space-3);border-radius:var(--lumi-radius-control);background:var(--lumi-surface-subtle);font-size:var(--lumi-fs-body);line-height:1.6;color:var(--foreground);white-space:pre-wrap;overflow-wrap:anywhere;user-select:text}
.kb-search__toggle{display:flex;align-items:center;justify-content:flex-start;gap:var(--lumi-space-2);width:100%;padding:var(--lumi-space-2) var(--lumi-space-4);border:0;border-top:1px solid var(--border);background:transparent;font-size:var(--lumi-fs-caption);color:var(--muted-foreground);cursor:pointer;transition:background-color 150ms,color 150ms}
.kb-search__toggle:hover{background:color-mix(in oklab,var(--muted) 45%,var(--card));color:var(--foreground)}
.kb-ws__mark{padding:0;background:transparent;color:var(--lumi-text-warning);font-weight:var(--lumi-font-weight-medium)}
@media (max-width:900px){.lumi-list-page__layout:has(.kb-search__aside){grid-template-columns:minmax(0,1fr)}.lumi-list-page__aside:has(.kb-search__aside){position:static;max-height:none}}
`

function isCollapsible(text) {
  if (!text) return false
  const plain = text.replace(/<\/?mark>/g, '')
  return plain.split('\n').length > 4 || plain.length > 220
}

export default function (runtime) {
  const { Fragment, createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function KnowledgeSearchPage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()

    const [bases, setBases] = useState([])
    const [scopes, setScopes] = useState(DEFAULT_SCOPES)
    const [docs, setDocs] = useState([])

    const [query, setQuery] = useState('')
    const [baseId, setBaseId] = useState('')
    const [scopeFilter, setScopeFilter] = useState('')
    const [docId, setDocId] = useState('')
    const [tagsInput, setTagsInput] = useState('')
    const [topK, setTopK] = useState(8)
    const [minScore, setMinScore] = useState(0)
    const [titleBoost, setTitleBoost] = useState(true)

    const [searching, setSearching] = useState(false)
    const [result, setResult] = useState(null)
    const [expandedHits, setExpandedHits] = useState({})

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
        const parsedTags = tagsInput.split(',').map(s => s.trim()).filter(Boolean)
        if (parsedTags.length > 0) {
          payload.tags = parsedTags
        }
        const res = await lumi.getDataProvider().custom({ url: 'knowledge/search', method: 'POST', payload })
        setExpandedHits({})
        setResult(res?.data || { items: [], total: 0, duration_ms: 0 })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Search failed' })
      }
      finally {
        setSearching(false)
      }
    }

    const hasFilterOverrides = Boolean(
      baseId || scopeFilter || docId || tagsInput.trim()
      || Number(topK) !== 8 || Number(minScore) !== 0 || !titleBoost,
    )

    function resetFilters() {
      setBaseId('')
      setScopeFilter('')
      setDocId('')
      setTagsInput('')
      setTopK(8)
      setMinScore(0)
      setTitleBoost(true)
    }

    const asideNode = h('form', { className: 'kb-search__aside', onSubmit: runSearch },
      h(ui.LumiFormField, { label: t('knowledge.searchSubmit', 'Search') },
        h(ui.LumiTextarea, {
          rows: 3,
          value: query,
          placeholder: t('knowledge.searchQueryPlaceholder', 'Enter keywords or a question to search'),
          ariaLabel: t('knowledge.searchQueryPlaceholder', 'Enter keywords or a question to search'),
          onChange: setQuery,
          onKeyDown: e => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent?.isComposing) {
              e.preventDefault()
              void runSearch()
            }
          },
        })),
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
      h(ui.LumiFormField, { label: t('knowledge.tags', 'Tags') },
        h(ui.LumiInput, {
          value: tagsInput,
          clearable: true,
          placeholder: t('knowledge.tagsFilterPlaceholder', 'Filter by tags separated by commas'),
          ariaLabel: t('knowledge.tags', 'Tags'),
          onChange: setTagsInput,
        })),
      h('div', { className: 'kb-search__pair' },
        h(ui.LumiFormField, {
          label: t('knowledge.hitTopK', 'Top K'),
          widget: 'NumberInput',
          fieldType: 'number',
          min: 1,
          max: 20,
          value: topK,
          onChange: v => setTopK(v ?? 8),
        }),
        h(ui.LumiFormField, {
          label: t('knowledge.hitMinScore', 'Min score'),
          widget: 'NumberInput',
          fieldType: 'number',
          min: 0,
          max: 100,
          step: 0.1,
          value: minScore,
          onChange: v => setMinScore(v ?? 0),
        })),
      h('div', { className: 'kb-search__switch' },
        h(ui.LumiSwitch, {
          label: t('knowledge.hitTitleBoost', 'Boost titles & headings'),
          value: Boolean(titleBoost),
          onChange: v => setTitleBoost(Boolean(v)),
        })),
      h('div', { className: 'kb-search__actions' },
        h(ui.LumiButton, {
          type: 'submit',
          icon: 'search-01',
          appearance: 'solid',
          loading: searching,
          disabled: !query.trim(),
          label: t('knowledge.searchSubmit', 'Search'),
        }),
        hasFilterOverrides
          ? h(ui.LumiButton, {
              type: 'button',
              appearance: 'outline',
              disabled: searching,
              label: t('knowledge.resetFilters', 'Reset filters'),
              onClick: resetFilters,
            })
          : null))

    const resultsNode = searching && !result
      ? h(ui.LumiSkeleton, { variant: 'list-row', lines: 4 })
      : !result
        ? h(admin.LumiEmptyState, {
            kind: 'empty',
            surface: 'plain',
            title: t('knowledge.searchMenu', 'Search'),
            reason: t('knowledge.hitHint', 'Enter keywords or a question to test full-text ranking and highlights'),
          })
        : h('div', { className: searching ? 'kb-search__results kb-search__results--loading' : 'kb-search__results', 'aria-busy': searching ? 'true' : undefined },
            h('div', { className: 'kb-search__summary' },
              h('span', { className: 'text-caption text-muted-foreground' },
                t('knowledge.hitCount', '{count} hits', { count: result.total ?? result.items.length })),
              h('span', { className: 'text-caption text-muted-foreground' },
                `${result.duration_ms ?? 0} ms`)),
            result.items.length === 0
              ? h(admin.LumiEmptyState, {
                  kind: 'empty',
                  surface: 'plain',
                  title: t('knowledge.hitEmpty', 'No matching chunks'),
                })
              : h('div', { className: 'kb-search__list' },
                  result.items.map(hit => {
                    const kb = baseMap[hit.knowledge_base_id]
                    const rawText = hit.highlight || hit.content || ''
                    const collapsible = isCollapsible(rawText)
                    const expanded = Boolean(expandedHits[hit.chunk_id])
                    return h('article', { key: hit.chunk_id, className: 'kb-search__card' },
                      h('div', { className: 'kb-search__card-head' },
                        h('div', { className: 'kb-search__card-title' },
                          h('div', { className: 'flex items-center gap-2 min-w-0 flex-wrap' },
                            kb ? h(ui.LumiBadge, { label: kb.name, tone: 'brand', appearance: 'soft' }) : null,
                            h(ui.LumiBadge, { label: `#${hit.seq}`, tone: 'neutral', appearance: 'soft' }),
                            h('span', { className: 'text-sm font-medium text-foreground truncate' }, hit.document_title),
                            Array.isArray(hit.tags) && hit.tags.length > 0
                              ? hit.tags.map(tag => h(ui.LumiBadge, { key: tag, label: tag, tone: 'neutral', appearance: 'outline' }))
                              : null),
                          hit.heading_path
                            ? h('span', { className: 'text-sm text-muted-foreground truncate' }, hit.heading_path)
                            : null),
                        h('div', { className: 'flex items-center gap-2 shrink-0' },
                          h(ui.LumiBadge, { label: `${Number(hit.score || 0).toFixed(2)}`, tone: 'info', appearance: 'soft' }))),
                      h('div', { className: 'kb-search__card-body' },
                        h('p', {
                          className: 'kb-search__snippet' + (collapsible && !expanded ? ' kb-search__clamp' : ''),
                        }, hit.highlight ? renderHighlight(h, hit.highlight) : hit.content),
                        hit.answer
                          ? h('div', { className: 'kb-search__answer' }, hit.answer)
                          : null),
                      collapsible
                        ? h('button', {
                            type: 'button',
                            className: 'kb-search__toggle',
                            onClick: () => setExpandedHits(cur => ({ ...cur, [hit.chunk_id]: !cur[hit.chunk_id] })),
                          },
                          h(ui.LumiIcon, { name: expanded ? 'chevron-up' : 'chevron-down', size: 14 }),
                          expanded ? t('knowledge.collapse', 'Collapse') : t('knowledge.expandAll', 'Expand'))
                        : null)
                  })))

    return h(Fragment, null,
      h('style', { href: 'knowledge-search', precedence: 'default' }, SEARCH_STYLE),
      h(admin.LumiListPage, {
        title: t('knowledge.searchMenu', 'Search'),
        description: t('knowledge.searchPageDesc', 'Search across knowledge bases with highlighted snippets and document context'),
        columnsMenu: false,
        aside: asideNode,
        results: resultsNode,
      }))
  }
}
