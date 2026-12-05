// Standalone Retrieval & Hit Test page: full-text Bleve BM25 search powered by
// native LumiListPage + LumiFilterBar, with a clean divided results list,
// safe React <mark> highlights, 4-line collapsible snippets, and context viewer.
import { DEFAULT_SCOPES, renderHighlight, resolveScope } from './shared.js'

const SEARCH_STYLE = `
.lumi-list-page:has(.kb-search__list) > .lumi-list-page__surface{border:0;border-radius:0;background:transparent;overflow:visible}
.lumi-list-page:has(.kb-search__list) .lumi-list-page__results{padding:0}
.kb-search__filters [data-slot="filters-field"][data-widget="search"]{width:22rem}
.kb-search__list{display:flex;flex-direction:column;gap:var(--lumi-space-3)}
.kb-search__meta{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap;padding:0 2px}
.kb-search__card{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card);overflow:hidden;transition:border-color 150ms}
.kb-search__card:hover{border-color:color-mix(in oklab,var(--foreground) 20%,var(--border))}
.kb-search__card-head{display:flex;align-items:flex-start;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap;padding:12px 16px;border-bottom:1px solid var(--border);background:color-mix(in oklab,var(--muted) 32%,var(--card))}
.kb-search__card-title{display:flex;flex-direction:column;gap:4px;min-width:0;flex:1 1 auto}
.kb-search__card-body{display:flex;flex-direction:column;gap:10px;padding:14px 16px}
.kb-search__snippet{margin:0;font-size:var(--lumi-fs-body);line-height:1.65;color:var(--foreground);white-space:pre-wrap;overflow-wrap:anywhere;user-select:text}
.kb-search__clamp{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:4;overflow:hidden}
.kb-search__answer{padding:10px 12px;border-radius:var(--lumi-radius-control);background:var(--lumi-surface-subtle);font-size:var(--lumi-fs-body);line-height:1.6;color:var(--foreground);white-space:pre-wrap;overflow-wrap:anywhere;user-select:text}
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
  const { Fragment, createElement: h, useCallback, useEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function KnowledgeSearchPage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()

    const [bases, setBases] = useState([])
    const [scopes, setScopes] = useState(DEFAULT_SCOPES)
    const [docs, setDocs] = useState([])

    const [filterModel, setFilterModel] = useState({})
    const baseId = filterModel.knowledge_base_id ? String(filterModel.knowledge_base_id) : ''
    const queryText = String(filterModel.query || '').trim()

    const [searching, setSearching] = useState(false)
    const [result, setResult] = useState(null)
    const [expandedHits, setExpandedHits] = useState({})
    const [contextModal, setContextModal] = useState(null)

    const [logsOpen, setLogsOpen] = useState(false)
    const [logsLoading, setLogsLoading] = useState(false)
    const [logs, setLogs] = useState([])
    const [logsTotal, setLogsTotal] = useState(0)
    const [zeroHitOnly, setZeroHitOnly] = useState(false)

    const reqSeqRef = useRef(0)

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

    const runSearch = useCallback(async (model) => {
      const q = String(model?.query || '').trim()
      if (!q) {
        reqSeqRef.current += 1
        setResult(null)
        setSearching(false)
        return
      }
      const seq = ++reqSeqRef.current
      setSearching(true)
      try {
        const payload = {
          query: q,
          limit: Number(model.limit) || 8,
          min_score: Number(model.min_score) || 0,
          title_boost: model.title_boost !== 'off',
        }
        if (model.knowledge_base_id) {
          payload.knowledge_base_id = Number(model.knowledge_base_id)
        }
        else if (model.scope) {
          payload.scope = String(model.scope)
        }
        if (model.document_id) {
          payload.document_id = Number(model.document_id)
        }
        const parsedTags = String(model.tags || '').split(',').map(s => s.trim()).filter(Boolean)
        if (parsedTags.length > 0) {
          payload.tags = parsedTags
        }
        const res = await lumi.getDataProvider().custom({ url: 'knowledge/search', method: 'POST', payload })
        if (seq !== reqSeqRef.current) return
        setExpandedHits({})
        setResult(res?.data || { items: [], total: 0, duration_ms: 0 })
      }
      catch (err) {
        if (seq !== reqSeqRef.current) return
        toast.open({ tone: 'danger', message: err?.message || 'Search failed' })
      }
      finally {
        if (seq === reqSeqRef.current) setSearching(false)
      }
    }, [lumi, toast])

    useEffect(() => {
      void runSearch(filterModel)
    }, [filterModel, runSearch])

    function handleFilterChange(next) {
      const cleaned = { ...(next || {}) }
      const nextBase = cleaned.knowledge_base_id ? String(cleaned.knowledge_base_id) : ''
      if (nextBase !== baseId) {
        delete cleaned.document_id
        if (nextBase) delete cleaned.scope
      }
      setFilterModel(cleaned)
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

    const filterSchema = useMemo(() => {
      const fields = [
        {
          field: 'query',
          label: t('knowledge.searchSubmit', 'Search'),
          widget: 'search',
          primary: true,
          placeholder: t('knowledge.searchQueryPlaceholder', 'Enter keywords or a question to search'),
        },
        {
          field: 'knowledge_base_id',
          label: t('knowledge.baseColumn', 'Knowledge base'),
          widget: 'select',
          primary: true,
          options: enabledBases.map(b => ({ value: String(b.id), label: b.name })),
        },
      ]
      if (!baseId && scopes.length > 1) {
        fields.push({
          field: 'scope',
          label: t('knowledge.scope', 'Scope'),
          widget: 'select',
          primary: true,
          options: scopes.map(s => ({ value: s.key, label: resolveScope(t, scopeMap, s.key).label })),
        })
      }
      else if (baseId) {
        fields.push({
          field: 'document_id',
          label: t('knowledge.hitDocFilter', 'Filter document'),
          widget: 'select',
          primary: true,
          options: docs.map(d => ({ value: String(d.id), label: d.title || d.filename || ('#' + d.id) })),
        })
      }
      fields.push(
        {
          field: 'tags',
          label: t('knowledge.tags', 'Tags'),
          widget: 'text',
          placeholder: t('knowledge.tagsFilterPlaceholder', 'Filter by tags separated by commas'),
        },
        {
          field: 'limit',
          label: t('knowledge.hitTopK', 'Top K'),
          widget: 'chips',
          options: [5, 8, 12, 20].map(n => ({ label: String(n), value: String(n) })),
        },
        {
          field: 'min_score',
          label: t('knowledge.hitMinScore', 'Min score'),
          widget: 'chips',
          options: [
            { label: '≥ 0.1', value: '0.1' },
            { label: '≥ 0.3', value: '0.3' },
            { label: '≥ 0.5', value: '0.5' },
            { label: '≥ 1.0', value: '1' },
          ],
        },
        {
          field: 'title_boost',
          label: t('knowledge.hitTitleBoost', 'Boost titles & headings'),
          widget: 'chips',
          options: [
            { label: t('knowledge.status.enabled', 'Enabled'), value: 'on' },
            { label: t('knowledge.status.disabled', 'Disabled'), value: 'off' },
          ],
        },
      )
      return { fields }
    }, [baseId, docs, enabledBases, scopeMap, scopes, t])

    const collapsibleIds = useMemo(() => {
      if (!result?.items?.length) return []
      return result.items
        .filter(hit => isCollapsible(hit.highlight || hit.content || ''))
        .map(hit => hit.chunk_id)
    }, [result])

    const allExpanded = collapsibleIds.length > 0 && collapsibleIds.every(id => Boolean(expandedHits[id]))

    function toggleExpandAll() {
      if (allExpanded) {
        setExpandedHits({})
        return
      }
      const next = {}
      for (const id of collapsibleIds) next[id] = true
      setExpandedHits(next)
    }

    const resultsNode = searching && !result
      ? h(ui.LumiSkeleton, { variant: 'list-row', lines: 4 })
      : !result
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
          : h('div', { className: 'kb-search__list' },
              h('div', { className: 'kb-search__meta' },
                h('div', { className: 'flex items-center gap-3 flex-wrap text-caption text-muted-foreground tabular-nums' },
                  h('span', null, t('knowledge.hitCount', '{count} hits', { count: result.total })),
                  h('span', null, `${result.duration_ms ?? 0} ms`),
                  h('span', null, 'Bleve BM25')),
                collapsibleIds.length > 1
                  ? h('button', {
                      type: 'button',
                      className: 'kb-expand-btn',
                      onClick: toggleExpandAll,
                    }, allExpanded ? t('knowledge.collapse', 'Collapse') : t('knowledge.expandAll', 'Expand'))
                  : null),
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
                  h('div', { className: 'kb-search__card-body' },
                    h('p', {
                      className: 'kb-search__snippet' + (collapsible && !expanded ? ' kb-search__clamp' : ''),
                    }, hit.highlight ? renderHighlight(h, hit.highlight) : hit.content),
                    collapsible
                      ? h('button', {
                          type: 'button',
                          className: 'kb-expand-btn',
                          onClick: () => setExpandedHits(cur => ({ ...cur, [hit.chunk_id]: !cur[hit.chunk_id] })),
                        }, expanded ? t('knowledge.collapse', 'Collapse') : t('knowledge.expandAll', 'Expand'))
                      : null,
                    hit.answer
                      ? h('div', { className: 'kb-search__answer' }, hit.answer)
                      : null))
              }))

    return h(Fragment, null,
      h('style', { href: 'knowledge-search', precedence: 'default' }, SEARCH_STYLE),
      h(admin.LumiListPage, {
        title: t('knowledge.searchMenu', 'Search'),
        description: t('knowledge.searchPageDesc', 'Run Bleve BM25 full-text search across knowledge bases with highlighted snippets and document context'),
        columnsMenu: false,
        actions: h(ui.LumiButton, {
          icon: 'clock-01',
          appearance: 'outline',
          label: t('knowledge.searchLogs', 'Search logs'),
          onClick: () => setLogsOpen(true),
        }),
        filters: {
          className: 'kb-search__filters',
          applyMode: 'immediate',
          loading: searching,
          value: filterModel,
          onChange: handleFilterChange,
          schema: filterSchema,
          toolbarEnd: h(ui.LumiButton, {
            icon: 'search-01',
            appearance: 'solid',
            loading: searching,
            disabled: !queryText,
            label: t('knowledge.searchSubmit', 'Search'),
            onClick: () => void runSearch(filterModel),
          }),
        },
        results: resultsNode,
      }),
      h(ui.LumiDialog, {
        open: Boolean(contextModal),
        size: 'lg',
        title: contextModal ? (contextModal.data?.title || contextModal.hit.document_title || t('knowledge.contextTitle', 'Document context')) : '',
        cancelText: t('knowledge.cancel', 'Cancel'),
        onOpenChange: next => { if (!next) setContextModal(null) },
      },
      contextModal?.data?.chunks
        ? h('div', { className: 'flex flex-col gap-3', style: { maxHeight: '60vh', overflowY: 'auto' } },
            contextModal.data.chunks.map(ch => h('div', {
              key: ch.id,
              className: ch.seq === contextModal.hit.seq
                ? 'rounded-panel kb-search__hit-active px-4 py-3 flex flex-col gap-2'
                : 'rounded-panel bg-subtle px-4 py-3 flex flex-col gap-2',
            },
            h('div', { className: 'flex items-center gap-2 text-caption text-muted-foreground' },
              h(ui.LumiBadge, { label: `#${ch.seq}`, tone: ch.seq === contextModal.hit.seq ? 'brand' : 'neutral', appearance: 'soft' }),
              ch.heading_path ? h('span', { className: 'truncate' }, ch.heading_path) : null),
            h('p', { className: 'kb-search__snippet' }, ch.content),
            ch.answer ? h('div', { className: 'rounded-control bg-card px-3 py-2 whitespace-pre-wrap break-words text-sm text-foreground' }, ch.answer) : null)))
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
            : h('div', { className: 'flex flex-col gap-3' },
                logs.map(item => h('div', { key: item.id, className: 'rounded-panel bg-subtle px-4 py-3 flex flex-col gap-2' },
                  h('div', { className: 'flex items-center justify-between gap-2 flex-wrap' },
                    h('span', { className: 'text-sm font-medium text-foreground break-words' }, item.query),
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
                          setFilterModel(cur => ({ ...cur, query: item.query || '' }))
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
