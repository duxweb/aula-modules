// Standalone Documents Management page: browse, filter, import, inspect chunks,
// re-chunk, and delete documents across all knowledge bases.
import { createChunksDrawer } from './chunks-drawer.js'
import { createImportDrawer } from './import-drawer.js'
import { formatCompact } from './shared.js'

const DOCS_STYLE = `
.kb-docs__err-icon{display:inline-flex;align-items:center;justify-content:center;padding:2px;border-radius:var(--lumi-radius-item);color:var(--lumi-text-danger);cursor:help}
.kb-docs__search{flex:0 1 15rem;width:15rem;min-width:11rem;max-width:100%}
`

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const ImportDrawer = createImportDrawer(runtime)
  const ChunksDrawer = createChunksDrawer(runtime)

  return function KnowledgeDocumentsPage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const go = runtime.lumi.useGo ? runtime.lumi.useGo() : null
    const { t } = ui.useUiText()
    const can = useAccess()

    const allow = {
      upload: can('knowledge.document.upload'),
      edit: can('knowledge.document.edit'),
      delete: can('knowledge.document.delete'),
    }

    const [bases, setBases] = useState([])
    const [baseFilter, setBaseFilter] = useState('')
    const [status, setStatus] = useState('')
    const [sourceType, setSourceType] = useState('')
    const [keyword, setKeyword] = useState('')
    const [page, setPage] = useState(1)
    const [pageSize, setPageSize] = useState(20)

    const [docs, setDocs] = useState([])
    const [total, setTotal] = useState(0)
    const [loading, setLoading] = useState(true)

    const [importing, setImporting] = useState(false)
    const [chunksDoc, setChunksDoc] = useState(null)
    const [removingDoc, setRemovingDoc] = useState(null)
    const [busyDocId, setBusyDocId] = useState(0)

    const loadBases = useCallback(async () => {
      try {
        const res = await lumi.getDataProvider().custom({ url: 'knowledge-bases', method: 'GET' })
        setBases(Array.isArray(res?.data) ? res.data : [])
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Failed to load knowledge bases' })
      }
    }, [lumi, toast])

    const loadDocs = useCallback(async () => {
      setLoading(true)
      try {
        const qs = new URLSearchParams({
          page: String(page),
          pageSize: String(pageSize),
        })
        if (baseFilter) qs.set('knowledge_base_id', String(baseFilter))
        if (status) qs.set('status', status)
        if (sourceType) qs.set('source_type', sourceType)
        if (keyword.trim()) qs.set('keyword', keyword.trim())
        const res = await lumi.getDataProvider().custom({ url: 'knowledge/documents?' + qs.toString(), method: 'GET' })
        const list = Array.isArray(res?.data) ? res.data : []
        setDocs(list)
        setTotal(Number(res?.meta?.total ?? list.length))
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Failed to load documents' })
      }
      finally {
        setLoading(false)
      }
    }, [baseFilter, status, sourceType, keyword, page, pageSize, lumi, toast])

    useEffect(() => { void loadBases() }, [loadBases])
    useEffect(() => { void loadDocs() }, [loadDocs])

    const enabledBases = useMemo(() => bases.filter(b => b.enabled !== false), [bases])
    const baseMap = useMemo(() => {
      const m = {}
      for (const b of bases) m[b.id] = b
      return m
    }, [bases])
    const selectedBase = useMemo(
      () => enabledBases.find(b => String(b.id) === String(baseFilter)) || enabledBases[0] || null,
      [enabledBases, baseFilter],
    )

    const goBases = () => {
      if (go) go({ to: '/knowledge/bases' })
      else window.location.href = '/admin/knowledge/bases'
    }

    async function toggleDocEnabled(row, next) {
      try {
        await lumi.getDataProvider().custom({
          url: 'knowledge/documents/' + row.id,
          method: 'PUT',
          payload: { enabled: Boolean(next) },
        })
        await loadDocs()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Update failed' })
      }
    }

    async function rechunkDoc(row) {
      if (busyDocId) return
      setBusyDocId(row.id)
      try {
        await lumi.getDataProvider().custom({
          url: 'knowledge/documents/' + row.id + '/rechunk',
          method: 'POST',
        })
        toast.open({ tone: 'success', message: t('knowledge.rechunked', 'Document re-chunked and indexed') })
        await loadDocs()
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
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Delete failed' })
      }
    }

    const sourceLabel = type => {
      if (type === 'text') return t('knowledge.sourceText', 'Text')
      if (type === 'url') return t('knowledge.sourceUrl', 'Web')
      if (type === 'qa') return t('knowledge.sourceQa', 'Q&A')
      return t('knowledge.sourceFile', 'File')
    }

    const displayDocs = useMemo(() => docs.map(d => ({
      ...d,
      display_title: d.title || d.filename || ('#' + d.id),
      base_name: baseMap[d.knowledge_base_id]?.name || ('#' + d.knowledge_base_id),
      source_label: sourceLabel(d.source_type),
      char_count_text: formatCompact(d.char_count),
    })), [docs, baseMap, t])

    const columns = useMemo(() => [
      { field: 'display_title', label: t('knowledge.docTitle', 'Title'), width: 240 },
      { field: 'base_name', label: t('knowledge.baseColumn', 'Knowledge base'), width: 150 },
      { field: 'source_label', label: t('knowledge.source', 'Source'), width: 90 },
      { field: 'chunk_count', label: t('knowledge.docChunks', 'Chunks'), width: 85, align: 'right' },
      { field: 'char_count_text', label: t('knowledge.statChars', 'Chars'), width: 85, align: 'right' },
      {
        field: 'status',
        label: t('knowledge.docStatus', 'Status'),
        width: 110,
        render: 'badge',
        map: {
          ready: { label: t('knowledge.status.ready', 'Ready'), tone: 'success' },
          processing: { label: t('knowledge.status.processing', 'Processing'), tone: 'info' },
          pending: { label: t('knowledge.status.pending', 'Pending'), tone: 'warning' },
          failed: { label: t('knowledge.status.failed', 'Failed'), tone: 'danger' },
        },
      },
      { field: 'enabled', label: t('knowledge.enabled', 'Enabled'), width: 85, render: 'switch', editable: allow.edit },
      { field: 'updated_at', label: t('knowledge.updatedAt', 'Updated'), width: 165 },
    ], [allow.edit, t])

    return h(admin.LumiPage, { stack: true, ariaLabel: t('knowledge.documents', 'Documents') },
      h('style', { href: 'knowledge-documents', precedence: 'default' }, DOCS_STYLE),
      h(admin.LumiPageHeader, {
        title: t('knowledge.documents', 'Documents'),
        description: t('knowledge.docsPageDesc', 'Manage files, web pages, and Q&A documents across knowledge bases with batch import, chunk inspection, and re-chunking'),
        actions: allow.upload
          ? (enabledBases.length > 0
              ? h(ui.LumiButton, {
                  icon: 'upload',
                  appearance: 'solid',
                  label: t('knowledge.import', 'Import'),
                  onClick: () => setImporting(true),
                })
              : h(ui.LumiButton, {
                  icon: 'plus',
                  appearance: 'outline',
                  label: t('knowledge.goCreateBase', 'Create a knowledge base'),
                  onClick: goBases,
                }))
          : undefined,
      }),
      h('div', { className: 'flex items-center justify-between gap-3 flex-wrap' },
        h(admin.LumiSegmented, {
          value: status,
          onChange: next => { setStatus(next ?? ''); setPage(1) },
          options: [
            { value: '', label: t('knowledge.all', 'All') },
            { value: 'ready', label: t('knowledge.status.ready', 'Ready') },
            { value: 'processing', label: t('knowledge.status.processing', 'Processing') },
            { value: 'failed', label: t('knowledge.status.failed', 'Failed') },
          ],
        }),
        h('div', { className: 'flex items-center gap-2 flex-wrap' },
          h(ui.LumiSelect, {
            value: baseFilter || null,
            clearable: true,
            placeholder: t('knowledge.allBases', 'All knowledge bases'),
            options: bases.map(b => ({ value: String(b.id), label: b.name })),
            onChange: next => { setBaseFilter(next || ''); setPage(1) },
          }),
          h(ui.LumiSelect, {
            value: sourceType || null,
            clearable: true,
            placeholder: t('knowledge.sourceAll', 'All sources'),
            options: [
              { value: 'file', label: t('knowledge.sourceFile', 'File') },
              { value: 'text', label: t('knowledge.sourceText', 'Text') },
              { value: 'url', label: t('knowledge.sourceUrl', 'Web') },
              { value: 'qa', label: t('knowledge.sourceQa', 'Q&A') },
            ],
            onChange: next => { setSourceType(next || ''); setPage(1) },
          }),
          h('div', { className: 'lumi-list-page__search kb-docs__search' },
            h(ui.LumiIcon, { name: 'search', 'aria-hidden': true }),
            h(ui.LumiInput, {
              value: keyword,
              clearable: true,
              placeholder: t('knowledge.docSearchPlaceholder', 'Search documents'),
              ariaLabel: t('knowledge.docSearchPlaceholder', 'Search documents'),
              onChange: val => { setKeyword(val); setPage(1) },
            })))),
      !loading && displayDocs.length === 0
        ? h(admin.LumiEmptyState, {
            kind: 'empty',
            surface: 'dashed',
            title: t('knowledge.emptyDocs', 'No documents yet'),
            reason: t('knowledge.emptyDocsHint', 'Import files, Markdown text, web URLs, or Q&A pairs from the top right'),
          })
        : h(admin.LumiDataGrid, {
            loading,
            rows: displayDocs,
            columns,
            rowKey: 'id',
            page,
            pageSize,
            total,
            onPageChange: (p, ps) => { setPage(p); if (ps) setPageSize(ps) },
            onCellEdit: ({ row, field, value }) => { if (field === 'enabled') void toggleDocEnabled(row, value) },
            renderCell: (row, col) => {
              if (col.field === 'status' && row.status === 'failed' && row.error) {
                return h('div', { className: 'inline-flex items-center gap-1' },
                  h(ui.LumiBadge, { label: t('knowledge.status.failed', 'Failed'), tone: 'danger', appearance: 'soft' }),
                  h(ui.LumiTooltip, { content: row.error, side: 'left' },
                    h('span', { className: 'kb-docs__err-icon', tabIndex: 0, role: 'img', 'aria-label': row.error },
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
          }),
      importing && enabledBases.length > 0
        ? h(ImportDrawer, {
            bases: enabledBases,
            base: selectedBase,
            onClose: () => setImporting(false),
            onImported: () => { void loadDocs() },
          })
        : null,
      chunksDoc
        ? h(ChunksDrawer, {
            doc: chunksDoc,
            editable: allow.edit,
            onClose: () => setChunksDoc(null),
            onChanged: () => { void loadDocs() },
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
      }))
  }
}
