// Single knowledge base 3-tab workspace: Documents, Bleve BM25 Hit Test (with
// safe React <mark> highlighting and context viewer), and Settings + Index Rebuild.
import { createChunksDrawer } from './chunks-drawer.js'
import { createImportDrawer } from './import-drawer.js'

const SWATCHES = ['#3b82f6', '#6366f1', '#8b5cf6', '#ec4899', '#f43f5e', '#f97316', '#eab308', '#10b981', '#14b8a6', '#06b6d4']

const WORKSPACE_STYLE = `
.kb-ws__hit-grid{display:grid;grid-template-columns:17.5rem minmax(0,1fr);gap:var(--lumi-space-4);align-items:start}
.kb-ws__mark{padding:0 2px;border-radius:var(--lumi-radius-sm);background:color-mix(in oklab,var(--lumi-ui-tone-warning) 26%,transparent);color:var(--foreground)}
.kb-ws__err-icon{display:inline-flex;align-items:center;justify-content:center;padding:2px;border-radius:var(--lumi-radius-item);color:var(--lumi-text-danger);cursor:help}
.kb-ws__search{flex:0 1 15rem;width:15rem;min-width:11rem;max-width:100%}
.kb-ws__search-grow{flex:1 1 auto;min-width:0}
@media (max-width:900px){.kb-ws__hit-grid{grid-template-columns:minmax(0,1fr)}}
`

function formatCompact(n) {
  const v = Number(n) || 0
  if (v >= 1000000) return (v / 1000000).toFixed(1).replace(/\.0$/, '') + 'M'
  if (v >= 1000) return (v / 1000).toFixed(1).replace(/\.0$/, '') + 'k'
  return String(v)
}

// Safely parse Bleve HTML <mark>...</mark> highlights into React nodes (no dangerouslySetInnerHTML).
function renderHighlight(h, text) {
  if (!text) return null
  const parts = String(text).split(/(<mark>[\s\S]*?<\/mark>)/g)
  return parts.map((part, idx) => {
    if (part.startsWith('<mark>') && part.endsWith('</mark>')) {
      return h('mark', { key: idx, className: 'kb-ws__mark' }, part.slice(6, -7))
    }
    return part
  })
}

function resolveScopeLabel(t, scopeMap, scope) {
  const key = scope || 'general'
  const spec = scopeMap[key]
  if (spec?.label_key) return t(spec.label_key, spec.label || key)
  if (spec?.label) return spec.label
  if (key === 'general') return t('knowledge.scopeGeneral', 'General')
  return key
}

export function createWorkspace(runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const ImportDrawer = createImportDrawer(runtime)
  const ChunksDrawer = createChunksDrawer(runtime)

  return function KnowledgeWorkspace({ base, scopes = [], allow, onBack, onBaseUpdated }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()

    const scopeMap = useMemo(() => {
      const m = {}
      for (const s of scopes) m[s.key] = s
      return m
    }, [scopes])
    const selectableScopes = useMemo(() => {
      const list = scopes.filter(s => s.allow_manual_create !== false)
      const curKey = base.scope || 'general'
      if (curKey && !list.some(s => s.key === curKey)) {
        list.push(scopeMap[curKey] || { key: curKey, label: curKey, allow_manual_create: false })
      }
      return list
    }, [scopes, scopeMap, base.scope])
    const scopeLocked = Boolean(base.scope && scopeMap[base.scope] && scopeMap[base.scope].allow_manual_create === false)
    const showScopeField = selectableScopes.length > 1 || scopeLocked
    const showScopeIdField = scopes.length > 1 || Boolean(base.scope_id)

    const [tab, setTab] = useState('documents')
    const [docs, setDocs] = useState([])
    const [docsTotal, setDocsTotal] = useState(0)
    const [docsLoading, setDocsLoading] = useState(true)
    const [docPage, setDocPage] = useState(1)
    const [docPageSize, setDocPageSize] = useState(20)
    const [docStatus, setDocStatus] = useState('')
    const [docSource, setDocSource] = useState('')
    const [docKeyword, setDocKeyword] = useState('')

    const [importing, setImporting] = useState(false)
    const [chunksDoc, setChunksDoc] = useState(null)
    const [removingDoc, setRemovingDoc] = useState(null)
    const [busyDocId, setBusyDocId] = useState(0)

    // Hit test state
    const [query, setQuery] = useState('')
    const [topK, setTopK] = useState(5)
    const [minScore, setMinScore] = useState(0)
    const [titleBoost, setTitleBoost] = useState(true)
    const [filterDocId, setFilterDocId] = useState(null)
    const [searching, setSearching] = useState(false)
    const [hitResult, setHitResult] = useState(null)
    const [contextModal, setContextModal] = useState(null)

    // Settings state
    const [form, setForm] = useState(() => ({
      name: base.name || '',
      description: base.description || '',
      scope: base.scope || 'general',
      scope_id: base.scope_id || '',
      icon: base.icon || 'book-open-01',
      color: base.color || '#3b82f6',
      chunk_strategy: base.chunk_strategy || 'heading',
      chunk_size: base.chunk_size || 800,
      chunk_overlap: base.chunk_overlap || 100,
      chunk_delimiter: base.chunk_delimiter || '',
      enabled: Boolean(base.enabled),
    }))
    const [savingSettings, setSavingSettings] = useState(false)
    const [rebuilding, setRebuilding] = useState(false)

    useEffect(() => {
      setForm({
        name: base.name || '',
        description: base.description || '',
        scope: base.scope || 'general',
        scope_id: base.scope_id || '',
        icon: base.icon || 'book-open-01',
        color: base.color || '#3b82f6',
        chunk_strategy: base.chunk_strategy || 'heading',
        chunk_size: base.chunk_size || 800,
        chunk_overlap: base.chunk_overlap || 100,
        chunk_delimiter: base.chunk_delimiter || '',
        enabled: Boolean(base.enabled),
      })
    }, [base])

    const loadDocs = useCallback(async () => {
      setDocsLoading(true)
      try {
        const qs = new URLSearchParams({
          knowledge_base_id: String(base.id),
          page: String(docPage),
          pageSize: String(docPageSize),
        })
        if (docStatus) qs.set('status', docStatus)
        if (docSource) qs.set('source_type', docSource)
        if (docKeyword.trim()) qs.set('keyword', docKeyword.trim())
        const res = await lumi.getDataProvider().custom({ url: 'knowledge/documents?' + qs.toString(), method: 'GET' })
        const list = Array.isArray(res?.data) ? res.data : []
        setDocs(list)
        setDocsTotal(Number(res?.meta?.total ?? list.length))
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Failed to load documents' })
      }
      finally {
        setDocsLoading(false)
      }
    }, [base.id, docPage, docPageSize, docStatus, docSource, docKeyword, lumi, toast])

    useEffect(() => { void loadDocs() }, [loadDocs])

    async function toggleDocEnabled(row, next) {
      try {
        await lumi.getDataProvider().custom({
          url: 'knowledge/documents/' + row.id,
          method: 'PUT',
          payload: { enabled: Boolean(next) },
        })
        await loadDocs()
        onBaseUpdated()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Update failed' })
      }
    }

    async function rechunkDoc(row) {
      if (busyDocId) return
      setBusyDocId(row.id)
      try {
        await lumi.getDataProvider().custom({ url: `knowledge/documents/${row.id}/rechunk`, method: 'POST', payload: {} })
        toast.open({ tone: 'success', message: t('knowledge.docRechunked', 'Document re-chunked and re-indexed') })
        await loadDocs()
        onBaseUpdated()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Re-chunk failed' })
      }
      finally {
        setBusyDocId(0)
      }
    }

    async function removeDoc(row) {
      try {
        await lumi.getDataProvider().custom({ url: 'knowledge/documents/' + row.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('knowledge.docDeleted', 'Document deleted') })
        await loadDocs()
        onBaseUpdated()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Delete failed' })
      }
    }

    async function runHitTest(event) {
      if (event) event.preventDefault()
      if (!query.trim() || searching) return
      setSearching(true)
      try {
        const res = await lumi.getDataProvider().custom({
          url: 'knowledge/search',
          method: 'POST',
          payload: {
            knowledge_base_id: base.id,
            document_id: filterDocId ? Number(filterDocId) : 0,
            query: query.trim(),
            limit: Number(topK) || 5,
            min_score: Number(minScore) || 0,
            title_boost: Boolean(titleBoost),
          },
        })
        setHitResult(res?.data || { items: [], total: 0, duration_ms: 0 })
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
        toast.open({ tone: 'danger', message: err?.message || 'Failed to read context' })
      }
    }

    async function saveSettings() {
      if (savingSettings) return
      setSavingSettings(true)
      try {
        await lumi.getDataProvider().custom({
          url: 'knowledge-bases/' + base.id,
          method: 'PUT',
          payload: {
            name: form.name,
            description: form.description,
            scope: form.scope,
            scope_id: form.scope_id,
            icon: form.icon,
            color: form.color,
            chunk_strategy: form.chunk_strategy,
            chunk_size: Number(form.chunk_size) || 800,
            chunk_overlap: Number(form.chunk_overlap) || 100,
            chunk_delimiter: form.chunk_delimiter,
            enabled: Boolean(form.enabled),
          },
        })
        toast.open({ tone: 'success', message: t('knowledge.saved', 'Knowledge base saved') })
        onBaseUpdated()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Save failed' })
      }
      finally {
        setSavingSettings(false)
      }
    }

    async function rebuildIndex() {
      if (rebuilding) return
      setRebuilding(true)
      try {
        const res = await lumi.getDataProvider().custom({ url: `knowledge-bases/${base.id}/rebuild`, method: 'POST', payload: {} })
        toast.open({ tone: 'success', message: t('knowledge.rebuilt', 'Index rebuilt with {count} chunks', { count: res?.data?.indexed_chunks ?? 0 }) })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Rebuild failed' })
      }
      finally {
        setRebuilding(false)
      }
    }

    const displayDocs = useMemo(() => docs.map(d => ({
      ...d,
      display_sub: d.source_url || d.filename || '',
      chars_fmt: formatCompact(d.char_count),
    })), [docs])

    const docColumns = [
      { field: 'title', label: t('knowledge.docTitle', 'Title'), kind: 'entity', descriptionField: 'display_sub' },
      {
        field: 'source_type',
        label: t('knowledge.source', 'Source'),
        kind: 'badge',
        valueMap: {
          file: t('knowledge.sourceFile', 'File'),
          text: t('knowledge.sourceText', 'Text'),
          url: t('knowledge.sourceUrl', 'Web'),
          qa: t('knowledge.sourceQa', 'Q&A'),
        },
        toneMap: { file: 'neutral', text: 'info', url: 'brand', qa: 'success' },
      },
      { field: 'chunk_count', label: t('knowledge.docChunks', 'Chunks') },
      { field: 'chars_fmt', label: t('knowledge.docChars', 'Chars') },
      {
        field: 'status',
        label: t('knowledge.docStatus', 'Status'),
        kind: 'badge',
        valueMap: {
          ready: t('knowledge.status.ready', 'Ready'),
          processing: t('knowledge.status.processing', 'Processing'),
          pending: t('knowledge.status.pending', 'Pending'),
          failed: t('knowledge.status.failed', 'Failed'),
        },
        toneMap: { ready: 'success', processing: 'info', pending: 'warning', failed: 'danger' },
      },
      { field: 'enabled', label: t('knowledge.enabled', 'Enabled'), kind: 'switch', editable: allow.edit },
      { field: 'actions', kind: 'actions', label: t('knowledge.docActions', 'Actions') },
    ]

    const docOptions = useMemo(() => docs.map(d => ({ value: String(d.id), label: d.title || d.filename })), [docs])

    const documentsTab = h('div', { className: 'flex flex-col gap-4 pt-4' },
      h('div', { className: 'flex items-center justify-between gap-3 flex-wrap' },
        h(admin.LumiSegmented, {
          value: docStatus,
          onChange: next => { setDocStatus(next ?? ''); setDocPage(1) },
          options: [
            { value: '', label: t('knowledge.all', 'All') },
            { value: 'ready', label: t('knowledge.status.ready', 'Ready') },
            { value: 'processing', label: t('knowledge.status.processing', 'Processing') },
            { value: 'failed', label: t('knowledge.status.failed', 'Failed') },
          ],
        }),
        h('div', { className: 'flex items-center gap-2 flex-wrap' },
          h(ui.LumiSelect, {
            value: docSource || null,
            clearable: true,
            placeholder: t('knowledge.sourceAll', 'All sources'),
            options: [
              { value: 'file', label: t('knowledge.sourceFile', 'File') },
              { value: 'text', label: t('knowledge.sourceText', 'Text') },
              { value: 'url', label: t('knowledge.sourceUrl', 'Web') },
              { value: 'qa', label: t('knowledge.sourceQa', 'Q&A') },
            ],
            onChange: next => { setDocSource(next || ''); setDocPage(1) },
          }),
          h('div', { className: 'lumi-list-page__search kb-ws__search' },
            h(ui.LumiIcon, { name: 'search', 'aria-hidden': true }),
            h(ui.LumiInput, {
              value: docKeyword,
              clearable: true,
              placeholder: t('knowledge.docSearchPlaceholder', 'Search documents'),
              ariaLabel: t('knowledge.docSearchPlaceholder', 'Search documents'),
              onChange: val => { setDocKeyword(val); setDocPage(1) },
            })))),
      !docsLoading && displayDocs.length === 0
        ? h(admin.LumiEmptyState, {
            kind: 'empty',
            surface: 'dashed',
            title: t('knowledge.emptyDocs', 'No documents yet'),
            reason: t('knowledge.emptyDocsHint', 'Import files, Markdown text, web URLs, or Q&A pairs from the top right'),
          })
        : h(admin.LumiDataGrid, {
            loading: docsLoading,
            rows: displayDocs,
            columns: docColumns,
            rowKey: 'id',
            page: docPage,
            pageSize: docPageSize,
            total: docsTotal,
            onPageChange: (p, ps) => { setDocPage(p); if (ps) setDocPageSize(ps) },
            onCellEdit: ({ row, field, value }) => { if (field === 'enabled') void toggleDocEnabled(row, value) },
            renderCell: (row, col) => {
              if (col.field === 'status' && row.status === 'failed' && row.error) {
                return h('div', { className: 'inline-flex items-center gap-1' },
                  h(ui.LumiBadge, { label: t('knowledge.status.failed', 'Failed'), tone: 'danger', appearance: 'soft' }),
                  h(ui.LumiTooltip, { content: row.error, side: 'left' },
                    h('span', { className: 'kb-ws__err-icon', tabIndex: 0, role: 'img', 'aria-label': row.error },
                      h(ui.LumiIcon, { name: 'alert-circle', size: 15 }))))
              }
              return undefined
            },
            renderRowActions: row => [
              h(ui.LumiButton, {
                key: 'chunks',
                icon: 'view',
                label: t('knowledge.viewChunks', 'Chunks'),
                appearance: 'ghost',
                size: 'sm',
                shape: 'square',
                onClick: () => setChunksDoc(row),
              }),
              allow.upload
                ? h(ui.LumiButton, {
                    key: 'rechunk',
                    icon: 'refresh',
                    label: row.status === 'failed' ? t('knowledge.retry', 'Retry') : t('knowledge.rechunk', 'Re-chunk'),
                    appearance: 'ghost',
                    size: 'sm',
                    shape: 'square',
                    loading: busyDocId === row.id,
                    disabled: Boolean(busyDocId),
                    onClick: () => void rechunkDoc(row),
                  })
                : null,
              allow.delete
                ? h(ui.LumiButton, {
                    key: 'del',
                    icon: 'delete-02',
                    label: t('knowledge.delete', 'Delete'),
                    appearance: 'ghost',
                    size: 'sm',
                    shape: 'square',
                    onClick: () => setRemovingDoc(row),
                  })
                : null,
            ],
          }))

    const hitTestTab = h('div', { className: 'kb-ws__hit-grid pt-4' },
      h('div', { className: 'lumi-box flex flex-col gap-4' },
        h(ui.LumiFormField, { label: t('knowledge.hitTopK', 'Top K'), widget: 'NumberInput', fieldType: 'number', min: 1, max: 20, value: topK, onChange: v => setTopK(v ?? 5) }),
        h(ui.LumiFormField, { label: t('knowledge.hitMinScore', 'Min score'), widget: 'NumberInput', fieldType: 'number', min: 0, max: 100, step: 0.1, value: minScore, onChange: v => setMinScore(v ?? 0) }),
        h(ui.LumiFormField, { label: t('knowledge.hitDocFilter', 'Filter document') },
          h(ui.LumiSelect, {
            value: filterDocId,
            clearable: true,
            placeholder: t('knowledge.hitAllDocs', 'All documents'),
            options: docOptions,
            onChange: setFilterDocId,
          })),
        h(ui.LumiSwitch, {
          variant: 'card',
          label: t('knowledge.hitTitleBoost', 'Boost titles & headings'),
          value: Boolean(titleBoost),
          onChange: v => setTitleBoost(Boolean(v)),
        })),
      h('div', { className: 'flex flex-col gap-4 min-w-0' },
        h('form', { className: 'flex items-center gap-2', onSubmit: runHitTest },
          h('div', { className: 'lumi-list-page__search kb-ws__search-grow' },
            h(ui.LumiIcon, { name: 'search', 'aria-hidden': true }),
            h(ui.LumiInput, {
              value: query,
              clearable: true,
              placeholder: t('knowledge.hitQuery', 'Enter a test query or keywords'),
              ariaLabel: t('knowledge.hitQuery', 'Enter a test query or keywords'),
              onChange: setQuery,
            })),
          h(ui.LumiButton, {
            type: 'submit',
            icon: 'search-01',
            appearance: 'solid',
            loading: searching,
            disabled: !query.trim(),
            label: t('knowledge.hitSubmit', 'Test'),
          })),
        !hitResult
          ? h(admin.LumiEmptyState, {
              kind: 'empty',
              surface: 'dashed',
              title: t('knowledge.searchTest', 'Hit test'),
              reason: t('knowledge.hitHint', 'Enter keywords or a question to test full-text ranking and highlights'),
            })
          : hitResult.items.length === 0
            ? h(admin.LumiEmptyState, {
                kind: 'empty',
                surface: 'dashed',
                title: t('knowledge.hitEmpty', 'No matching chunks'),
              })
            : h('div', { className: 'flex flex-col gap-3' },
                h('span', { className: 'text-caption text-muted-foreground tabular-nums' },
                  t('knowledge.hitSummary', '{count} hits · {ms} ms · Bleve BM25', {
                    count: hitResult.total,
                    ms: hitResult.duration_ms ?? 0,
                  })),
                ...hitResult.items.map((hit, idx) => h('article', { key: hit.chunk_id, className: 'lumi-box flex flex-col gap-2' },
                  h('div', { className: 'flex items-center justify-between gap-2 flex-wrap' },
                    h('div', { className: 'flex items-center gap-2 min-w-0 flex-wrap' },
                      h(ui.LumiBadge, { label: `#${idx + 1}`, tone: 'brand', appearance: 'soft' }),
                      h(ui.LumiBadge, { label: Number(hit.score).toFixed(3), tone: 'neutral', appearance: 'soft' }),
                      h('span', { className: 'text-body text-foreground truncate' }, hit.document_title),
                      hit.heading_path ? h('span', { className: 'text-caption text-muted-foreground truncate' }, `· ${hit.heading_path}`) : null),
                    h(ui.LumiButton, {
                      icon: 'view',
                      size: 'sm',
                      appearance: 'ghost',
                      label: t('knowledge.viewContext', 'View context'),
                      onClick: () => void openContext(hit),
                    })),
                  h('p', { className: 'm-0 text-body leading-relaxed whitespace-pre-wrap break-words' },
                    hit.highlight ? renderHighlight(h, hit.highlight) : hit.content),
                  hit.answer
                    ? h('div', { className: 'lumi-box-subtle whitespace-pre-wrap break-words' }, hit.answer)
                    : null)))))

    const settingsTab = h('div', { className: 'flex flex-col gap-4 pt-4' },
      h('div', { className: 'lumi-box flex flex-col gap-4' },
        showScopeField
          ? h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
              h(ui.LumiFormField, { label: t('knowledge.name', 'Name'), required: true, disabled: !allow.edit, value: form.name, onChange: v => setForm(c => ({ ...c, name: v })) }),
              h(ui.LumiFormField, { label: t('knowledge.scope', 'Scope'), disabled: !allow.edit || scopeLocked },
                h(ui.LumiSelect, {
                  value: form.scope || 'general',
                  disabled: !allow.edit || scopeLocked,
                  options: selectableScopes.map(s => ({
                    value: s.key,
                    label: s.label_key ? t(s.label_key, s.label || s.key) : (s.label || s.key),
                  })),
                  onChange: v => v && setForm(c => ({ ...c, scope: v })),
                })))
          : h(ui.LumiFormField, { label: t('knowledge.name', 'Name'), required: true, disabled: !allow.edit, value: form.name, onChange: v => setForm(c => ({ ...c, name: v })) }),
        showScopeIdField || form.scope_id
          ? h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
              h(ui.LumiFormField, {
                label: t('knowledge.scopeId', 'Scope ID'),
                help: t('knowledge.scopeIdHelp', 'Optional identifier for extensions to isolate bases by site, project, or tenant'),
                disabled: !allow.edit,
                value: form.scope_id,
                onChange: v => setForm(c => ({ ...c, scope_id: v })),
              }),
              h(ui.LumiFormField, { label: t('knowledge.description', 'Description'), disabled: !allow.edit, value: form.description, onChange: v => setForm(c => ({ ...c, description: v })) }))
          : h(ui.LumiFormField, { label: t('knowledge.description', 'Description'), disabled: !allow.edit, value: form.description, onChange: v => setForm(c => ({ ...c, description: v })) }),
        h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
          h(ui.LumiFormField, { label: t('knowledge.icon', 'Icon') },
            h(ui.LumiIconPicker, { value: form.icon, color: form.color, disabled: !allow.edit, onChange: v => setForm(c => ({ ...c, icon: v || 'book-open-01' })) })),
          h(ui.LumiFormField, { label: t('knowledge.color', 'Color') },
            h(ui.LumiColorSwatches, { value: form.color, swatches: SWATCHES, allowCustom: true, disabled: !allow.edit, onChange: v => setForm(c => ({ ...c, color: v })) }))),
        h(ui.LumiFormField, { label: t('knowledge.chunkStrategy', 'Chunk strategy') },
          h(admin.LumiSegmented, {
            fullWidth: true,
            value: form.chunk_strategy,
            options: [
              { value: 'heading', label: t('knowledge.strategyHeading', 'Heading / paragraph') },
              { value: 'fixed', label: t('knowledge.strategyFixed', 'Fixed length') },
              { value: 'qa', label: t('knowledge.strategyQA', 'Q&A pairs') },
              { value: 'delimiter', label: t('knowledge.strategyDelimiter', 'Custom delimiter') },
            ],
            onChange: next => { if (allow.edit && next) setForm(c => ({ ...c, chunk_strategy: next })) },
          })),
        h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
          h(ui.LumiFormField, { label: t('knowledge.chunkSize', 'Chunk size'), widget: 'NumberInput', fieldType: 'number', min: 100, max: 10000, step: 100, disabled: !allow.edit, value: form.chunk_size, onChange: v => setForm(c => ({ ...c, chunk_size: v ?? 800 })) }),
          h(ui.LumiFormField, { label: t('knowledge.chunkOverlap', 'Chunk overlap'), widget: 'NumberInput', fieldType: 'number', min: 0, max: 5000, step: 50, disabled: !allow.edit, value: form.chunk_overlap, onChange: v => setForm(c => ({ ...c, chunk_overlap: v ?? 100 })) })),
        form.chunk_strategy === 'delimiter'
          ? h(ui.LumiFormField, {
              label: t('knowledge.chunkDelimiter', 'Delimiter'),
              help: t('knowledge.chunkDelimiterHelp', 'Supports escaped newlines such as \\n\\n or ---'),
              disabled: !allow.edit,
              value: form.chunk_delimiter,
              onChange: v => setForm(c => ({ ...c, chunk_delimiter: v })),
            })
          : null,
        h(ui.LumiSwitch, {
          variant: 'card',
          label: t('knowledge.enabled', 'Enabled'),
          disabled: !allow.edit,
          value: Boolean(form.enabled),
          onChange: v => setForm(c => ({ ...c, enabled: Boolean(v) })),
        }),
        allow.edit
          ? h('div', { className: 'flex justify-end' },
              h(ui.LumiButton, {
                appearance: 'solid',
                label: t('knowledge.save', 'Save'),
                loading: savingSettings,
                onClick: saveSettings,
              }))
          : null),
      allow.edit
        ? h('div', { className: 'lumi-box flex items-center justify-between gap-4 flex-wrap' },
            h('div', { className: 'flex flex-col gap-1 min-w-0' },
              h('span', { className: 'text-body text-foreground' }, t('knowledge.rebuild', 'Rebuild index')),
              h('span', { className: 'text-label text-muted-foreground' }, t('knowledge.rebuildHint', 'Rebuild the Bleve full-text index from stored SQL chunks'))),
            h(ui.LumiButton, {
              icon: 'refresh',
              appearance: 'outline',
              loading: rebuilding,
              label: rebuilding ? t('knowledge.rebuilding', 'Rebuilding…') : t('knowledge.rebuild', 'Rebuild index'),
              onClick: rebuildIndex,
            }))
        : null)

    return h(Fragment, null,
      h('style', { href: 'knowledge-workspace', precedence: 'default' }, WORKSPACE_STYLE),
      h(admin.LumiPageHeader, {
        title: base.name,
        description: [
          (scopes.length > 1 || (base.scope && base.scope !== 'general') || base.scope_id) ? resolveScopeLabel(t, scopeMap, base.scope) : '',
          base.scope_id ? `#${base.scope_id}` : '',
          base.description || '',
        ].filter(Boolean).join(' · ') || undefined,
        actions: h('div', { className: 'flex items-center gap-2' },
          h(ui.LumiButton, {
            icon: 'arrow-left-01',
            appearance: 'outline',
            label: t('knowledge.back', 'Back to bases'),
            onClick: onBack,
          }),
          allow.upload
            ? h(ui.LumiButton, {
                icon: 'upload',
                appearance: 'solid',
                label: t('knowledge.import', 'Import'),
                onClick: () => setImporting(true),
              })
            : null),
      }),
      h(ui.LumiTabs, {
        value: tab,
        variant: 'line',
        onChange: next => { if (next) setTab(next) },
        items: [
          { value: 'documents', label: t('knowledge.documents', 'Documents'), content: documentsTab },
          { value: 'search', label: t('knowledge.searchTest', 'Hit test'), content: hitTestTab },
          { value: 'settings', label: t('knowledge.settings', 'Settings'), content: settingsTab },
        ],
      }),
      importing
        ? h(ImportDrawer, {
            base,
            onClose: () => setImporting(false),
            onImported: () => { void loadDocs(); onBaseUpdated() },
          })
        : null,
      chunksDoc
        ? h(ChunksDrawer, {
            doc: chunksDoc,
            editable: allow.edit,
            onClose: () => setChunksDoc(null),
            onChanged: () => { void loadDocs(); onBaseUpdated() },
          })
        : null,
      h(ui.LumiDialog, {
        open: Boolean(removingDoc),
        tone: 'danger',
        title: removingDoc ? t('knowledge.deleteDocTitle', 'Delete this document?') : '',
        description: removingDoc ? (removingDoc.title || removingDoc.filename) : '',
        confirmText: t('knowledge.delete', 'Delete'),
        cancelText: t('knowledge.cancel', 'Cancel'),
        onOpenChange: next => { if (!next) setRemovingDoc(null) },
        onConfirm: () => { const target = removingDoc; setRemovingDoc(null); if (target) void removeDoc(target) },
      }),
      h(ui.LumiDialog, {
        open: Boolean(contextModal),
        size: 'lg',
        title: contextModal ? `${t('knowledge.contextTitle', 'Document context')} · ${contextModal.data?.title || contextModal.hit.document_title}` : '',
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
            h('p', { className: 'm-0 text-body whitespace-pre-wrap break-words' }, ch.content),
            ch.answer ? h('div', { className: 'lumi-box-subtle whitespace-pre-wrap break-words' }, ch.answer) : null)))
        : null))
  }
}
