// Standalone Retrieval & Hit Test page: full-text Bleve BM25 search across all
// enabled knowledge bases or scoped by base, domain, and document, with safe
// React <mark> highlights and surrounding context viewer.
import { DEFAULT_SCOPES, renderHighlight, resolveScope } from './shared.js'

const SEARCH_STYLE = `
.kb-search__clamp{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:4;overflow:hidden}
.kb-expand-btn{display:inline-flex;align-items:center;align-self:flex-start;padding:0;border:0;background:transparent;font-size:var(--lumi-fs-caption);font-weight:var(--lumi-font-weight-medium);color:var(--muted-foreground);cursor:pointer;transition:color 150ms}
.kb-expand-btn:hover{color:var(--foreground)}
.kb-search__hit-active{background:color-mix(in oklab,var(--brand) 10%,var(--lumi-surface-subtle));box-shadow:inset 0 0 0 1px color-mix(in oklab,var(--brand) 38%,transparent)}
.kb-ws__mark{padding:0 2px;border-radius:var(--lumi-radius-sm);background:color-mix(in oklab,var(--lumi-ui-tone-warning) 26%,transparent);color:var(--foreground)}
`

function isCollapsible(text) {
  if (!text) return false
  const plain = text.replace(/<\/?mark>/g, '')
  return plain.split('\n').length > 4 || plain.length > 220
}

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function KnowledgeSearchPage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()

    const [bases, setBases] = useState([])
    const [scopes, setScopes] = useState(DEFAULT_SCOPES)
    const [docs, setDocs] = useState([])

    const [baseId, setBaseId] = useState('')
    const [scopeFilter, setScopeFilter] = useState('')
    const [docId, setDocId] = useState('')
    const [tagsInput, setTagsInput] = useState('')
    const [query, setQuery] = useState('')
    const [topK, setTopK] = useState(8)
    const [minScore, setMinScore] = useState(0)
    const [titleBoost, setTitleBoost] = useState(true)
    const [paramsOpen, setParamsOpen] = useState(false)

    const [searching, setSearching] = useState(false)
    const [result, setResult] = useState(null)
    const [expandedHits, setExpandedHits] = useState({})
    const [contextModal, setContextModal] = useState(null)

    const [logsOpen, setLogsOpen] = useState(false)
    const [logsLoading, setLogsLoading] = useState(false)
    const [logs, setLogs] = useState([])
    const [logsTotal, setLogsTotal] = useState(0)
    const [zeroHitOnly, setZeroHitOnly] = useState(false)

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

    const hasCustomParams = Number(topK) !== 8 || Number(minScore) !== 0 || !titleBoost
    const hasCustomFilters = Boolean(baseId || scopeFilter || docId || tagsInput.trim() || hasCustomParams)

    function resetFilters() {
      setBaseId('')
      setScopeFilter('')
      setDocId('')
      setTagsInput('')
      setTopK(8)
      setMinScore(0)
      setTitleBoost(true)
    }

    const loadLogs = useCallback(async () => {
      setLogsLoading(true)
      try {
        const qs = new URLSearchParams({ page: '1', pageSize: '30' })
        if (baseId) qs.set('knowledge_base_id', String(baseId))
        if (zeroHitOnly) qs.set('zero_hit', 'true')
        const res = await lumi.getDataProvider().custom({ url: 'knowledge/search-logs?' + qs.toString(), method: 'GET' })
        const list = Array.isArray(res?.data) ? res.data : []
        setLogs(list)
        setLogsTotal(Number(res?.meta?.total ?? list.length))
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Failed to load search logs' })
      }
      finally {
        setLogsLoading(false)
      }
    }, [baseId, zeroHitOnly, lumi, toast])

    useEffect(() => {
      if (logsOpen) void loadLogs()
    }, [logsOpen, loadLogs])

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
        actions: h(ui.LumiButton, {
          icon: 'clock-01',
          appearance: 'outline',
          label: t('knowledge.searchLogs', 'Search logs'),
          onClick: () => setLogsOpen(true),
        }),
      }),
      h('div', { className: 'flex flex-col gap-3' },
        h('form', { className: 'flex items-center gap-2', onSubmit: runSearch },
          h('div', { className: 'lumi-list-page__search', style: { flex: '1 1 auto', minWidth: 0 } },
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
        h('div', { className: 'flex items-center gap-2 flex-wrap' },
          h('div', { className: 'w-48' },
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
            ? h('div', { className: 'w-40' },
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
            ? h('div', { className: 'w-52' },
                h(ui.LumiSelect, {
                  value: docId || null,
                  clearable: true,
                  placeholder: t('knowledge.hitAllDocs', 'All documents'),
                  options: docs.map(d => ({ value: String(d.id), label: d.title || d.filename || ('#' + d.id) })),
                  onChange: next => setDocId(next || ''),
                }))
            : null,
          h('div', { className: 'w-48' },
            h(ui.LumiInput, {
              value: tagsInput,
              clearable: true,
              placeholder: t('knowledge.tagsFilterPlaceholder', 'Filter by tags separated by commas'),
              ariaLabel: t('knowledge.tags', 'Tags'),
              onChange: setTagsInput,
            })),
          h('div', { className: 'ml-auto flex items-center gap-2' },
            hasCustomFilters
              ? h(ui.LumiButton, {
                  appearance: 'ghost',
                  size: 'sm',
                  label: t('knowledge.resetFilters', 'Reset filters'),
                  onClick: resetFilters,
                })
              : null,
            h(ui.LumiButton, {
              icon: 'sliders',
              appearance: paramsOpen || hasCustomParams ? 'soft' : 'outline',
              label: t('knowledge.searchParams', 'Parameters'),
              onClick: () => setParamsOpen(cur => !cur),
            }))),
        paramsOpen
          ? h('div', { className: 'rounded-panel bg-subtle px-4 py-2.5 flex items-center gap-6 flex-wrap' },
              h('div', { className: 'flex items-center gap-2' },
                h('span', { className: 'text-caption text-muted-foreground whitespace-nowrap' }, t('knowledge.hitTopK', 'Top K')),
                h(ui.LumiNumberInput, {
                  className: 'w-20',
                  size: 'sm',
                  min: 1,
                  max: 20,
                  value: topK,
                  ariaLabel: t('knowledge.hitTopK', 'Top K'),
                  onChange: v => setTopK(v ?? 8),
                })),
              h('div', { className: 'flex items-center gap-2' },
                h('span', { className: 'text-caption text-muted-foreground whitespace-nowrap' }, t('knowledge.hitMinScore', 'Min score')),
                h(ui.LumiNumberInput, {
                  className: 'w-20',
                  size: 'sm',
                  min: 0,
                  max: 100,
                  step: 0.1,
                  value: minScore,
                  ariaLabel: t('knowledge.hitMinScore', 'Min score'),
                  onChange: v => setMinScore(v ?? 0),
                })),
              h('label', { className: 'inline-flex items-center gap-2 cursor-pointer select-none' },
                h(ui.LumiSwitch, {
                  value: Boolean(titleBoost),
                  ariaLabel: t('knowledge.hitTitleBoost', 'Boost titles & headings'),
                  onChange: v => setTitleBoost(Boolean(v)),
                }),
                h('span', { className: 'text-sm text-foreground whitespace-nowrap' }, t('knowledge.hitTitleBoost', 'Boost titles & headings'))))
          : null),
      !result
        ? h(admin.LumiEmptyState, {
            kind: 'empty',
            surface: 'plain',
            title: t('knowledge.searchMenu', 'Search'),
            reason: t('knowledge.hitHint', 'Enter keywords or a question to test full-text ranking and highlights'),
          })
        : result.items.length === 0
          ? h(admin.LumiEmptyState, {
              kind: 'empty',
              surface: 'plain',
              title: t('knowledge.hitEmpty', 'No matching chunks'),
            })
          : h('div', { className: 'flex flex-col gap-3' },
              h('div', { className: 'flex items-center gap-3 flex-wrap text-caption text-muted-foreground tabular-nums' },
                h('span', null, t('knowledge.hitCount', '{count} hits', { count: result.total })),
                h('span', null, `${result.duration_ms ?? 0} ms`),
                h('span', null, 'Bleve BM25')),
              result.items.map(hit => {
                const kb = baseMap[hit.knowledge_base_id]
                const rawText = hit.highlight || hit.content || ''
                const collapsible = isCollapsible(rawText)
                const expanded = Boolean(expandedHits[hit.chunk_id])
                return h('article', { key: hit.chunk_id, className: 'rounded-panel bg-subtle px-4 py-3.5 flex flex-col gap-2' },
                  h('div', { className: 'flex items-start justify-between gap-3 flex-wrap' },
                    h('div', { className: 'flex flex-col gap-1 min-w-0 flex-1' },
                      h('div', { className: 'flex items-center gap-2 min-w-0 flex-wrap' },
                        kb ? h(ui.LumiBadge, { label: kb.name, tone: 'brand', appearance: 'soft' }) : null,
                        h(ui.LumiBadge, { label: `#${hit.seq}`, tone: 'neutral', appearance: 'soft' }),
                        h('span', { className: 'text-sm font-medium text-foreground truncate' }, hit.document_title),
                        Array.isArray(hit.tags) && hit.tags.length > 0
                          ? hit.tags.map(tag => h(ui.LumiBadge, { key: tag, label: tag, tone: 'neutral', appearance: 'outline' }))
                          : null),
                      hit.heading_path
                        ? h('span', { className: 'text-caption text-muted-foreground truncate' }, hit.heading_path)
                        : null),
                    h('div', { className: 'flex items-center gap-2 shrink-0' },
                      h(ui.LumiBadge, { label: `${Number(hit.score || 0).toFixed(2)}`, tone: 'info', appearance: 'soft' }),
                      h(ui.LumiButton, {
                        label: t('knowledge.viewContext', 'View context'),
                        appearance: 'ghost',
                        size: 'sm',
                        onClick: () => void openContext(hit),
                      }))),
                  h('p', {
                    className: 'm-0 text-sm text-foreground leading-relaxed whitespace-pre-wrap break-words select-text' + (collapsible && !expanded ? ' kb-search__clamp' : ''),
                  }, hit.highlight ? renderHighlight(h, hit.highlight) : hit.content),
                  collapsible
                    ? h('button', {
                        type: 'button',
                        className: 'kb-expand-btn',
                        onClick: () => setExpandedHits(cur => ({ ...cur, [hit.chunk_id]: !cur[hit.chunk_id] })),
                      }, expanded ? t('knowledge.collapse', 'Collapse') : t('knowledge.expandAll', 'Expand'))
                    : null,
                  hit.answer
                    ? h('div', { className: 'rounded-control bg-card px-3 py-2 whitespace-pre-wrap break-words text-sm text-foreground select-text' }, hit.answer)
                    : null)
              })),
      h(ui.LumiDialog, {
        open: Boolean(contextModal),
        size: 'lg',
        title: contextModal ? (contextModal.data?.title || contextModal.hit.document_title || t('knowledge.contextTitle', 'Document context')) : '',
        cancelText: t('knowledge.cancel', 'Cancel'),
        onOpenChange: next => { if (!next) setContextModal(null) },
      },
      contextModal?.data?.chunks
        ? h('div', { className: 'flex flex-col gap-3 max-h-[60vh] overflow-y-auto' },
            contextModal.data.chunks.map(ch => h('div', {
              key: ch.id,
              className: ch.seq === contextModal.hit.seq
                ? 'rounded-panel kb-search__hit-active px-4 py-3 flex flex-col gap-1.5'
                : 'rounded-panel bg-subtle px-4 py-3 flex flex-col gap-1.5',
            },
            h('div', { className: 'flex items-center gap-2 text-caption text-muted-foreground' },
              h(ui.LumiBadge, { label: `#${ch.seq}`, tone: ch.seq === contextModal.hit.seq ? 'brand' : 'neutral', appearance: 'soft' }),
              ch.heading_path ? h('span', { className: 'truncate' }, ch.heading_path) : null),
            h('p', { className: 'm-0 text-sm text-foreground leading-relaxed whitespace-pre-wrap break-words select-text' }, ch.content),
            ch.answer ? h('div', { className: 'rounded-control bg-card px-3 py-2 whitespace-pre-wrap break-words text-sm text-foreground select-text' }, ch.answer) : null)))
        : null),
      h(ui.LumiDrawer, {
        id: 'knowledge-search-logs-drawer',
        open: logsOpen,
        size: 'lg',
        title: t('knowledge.searchLogs', 'Search logs'),
        onOpenChange: setLogsOpen,
        footerStart: h('span', { className: 'text-caption text-muted-foreground tabular-nums' }, String(logsTotal)),
        footerEnd: [
          h(ui.LumiButton, { key: 'refresh', icon: 'refresh', label: t('knowledge.searchLogsRefresh', 'Refresh'), appearance: 'outline', loading: logsLoading, onClick: () => void loadLogs() }),
          h(ui.LumiButton, { key: 'close', label: t('knowledge.cancel', 'Cancel'), appearance: 'outline', onClick: () => setLogsOpen(false) }),
        ],
      },
      h('div', { className: 'flex flex-col gap-4' },
        h(ui.LumiSwitch, {
          label: t('knowledge.searchLogsZeroHit', 'Zero-hit queries only'),
          value: Boolean(zeroHitOnly),
          onChange: v => setZeroHitOnly(Boolean(v)),
        }),
        logsLoading
          ? h(ui.LumiSkeleton, { variant: 'list-row', lines: 5 })
          : logs.length === 0
            ? h(ui.LumiEmpty, { size: 'sm', surface: 'plain', title: t('knowledge.searchLogsEmpty', 'No search logs yet') })
            : h('div', { className: 'flex flex-col gap-2.5' },
                logs.map(item => h('div', { key: item.id, className: 'rounded-panel bg-subtle px-4 py-3 flex flex-col gap-1.5' },
                  h('div', { className: 'flex items-center justify-between gap-2 flex-wrap' },
                    h('span', { className: 'text-sm font-medium text-foreground break-words select-text' }, item.query),
                    h('div', { className: 'flex items-center gap-2 shrink-0' },
                      h(ui.LumiBadge, {
                        label: t('knowledge.hitCount', '{count} hits', { count: item.hit_count ?? 0 }),
                        tone: Number(item.hit_count) === 0 ? 'warning' : 'success',
                        appearance: 'soft',
                      }),
                      h(ui.LumiBadge, { label: item.source || 'api', tone: 'neutral', appearance: 'soft' }),
                      h(ui.LumiButton, {
                        appearance: 'ghost',
                        size: 'sm',
                        label: t('knowledge.reuseQuery', 'Use query'),
                        onClick: () => {
                          setQuery(item.query || '')
                          setLogsOpen(false)
                        },
                      }))),
                  h('div', { className: 'flex items-center gap-4 flex-wrap text-caption text-muted-foreground tabular-nums' },
                    item.knowledge_base_name ? h('span', null, item.knowledge_base_name) : null,
                    h('span', null, `${t('knowledge.searchLogsScore', 'Top score')}: ${Number(item.top_score || 0).toFixed(2)}`),
                    h('span', null, `${item.duration_ms ?? 0} ms`),
                    item.created_at ? h('span', null, String(item.created_at).slice(0, 19).replace('T', ' ')) : null)))))))
  }
}
