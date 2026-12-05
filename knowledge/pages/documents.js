// Standalone Documents Management page built on LumiListPage + LumiFilterBar:
// browse, filter, import, inspect chunks, re-chunk, and delete documents across bases.
import { createChunksDrawer } from './chunks-drawer.js'
import { createImportDrawer } from './import-drawer.js'
import { formatCompact } from './shared.js'

const DOCS_STYLE = `
.kb-docs__err-icon{display:inline-flex;align-items:center;justify-content:center;padding:2px;border-radius:var(--lumi-radius-item);color:var(--lumi-text-danger);cursor:help}
`

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useState } = runtime.React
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
    const [view, setView] = useState('')
    const [searchText, setSearchText] = useState('')
    const [keyword, setKeyword] = useState('')
    const [filterModel, setFilterModel] = useState({})
    const [page, setPage] = useState(1)
    const [pageSize, setPageSize] = useState(20)

    const [docs, setDocs] = useState([])
    const [total, setTotal] = useState(0)
    const [loading, setLoading] = useState(true)

    const [importing, setImporting] = useState(false)
    const [chunksDoc, setChunksDoc] = useState(null)
    const [removingDoc, setRemovingDoc] = useState(null)
    const [busyDocId, setBusyDocId] = useState(0)

    useEffect(() => {
      const timer = setTimeout(() => {
        setKeyword(searchText.trim())
        setPage(1)
      }, 250)
      return () => clearTimeout(timer)
    }, [searchText])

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
        if (filterModel.knowledge_base_id) qs.set('knowledge_base_id', String(filterModel.knowledge_base_id))
        if (view) qs.set('status', view)
        if (filterModel.source_type) qs.set('source_type', String(filterModel.source_type))
        if (keyword) qs.set('keyword', keyword)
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
    }, [filterModel.knowledge_base_id, filterModel.source_type, view, keyword, page, pageSize, lumi, toast])

    useEffect(() => { void loadBases() }, [loadBases])
    useEffect(() => { void loadDocs() }, [loadDocs])

    const enabledBases = useMemo(() => bases.filter(b => b.enabled !== false), [bases])
    const baseMap = useMemo(() => {
      const m = {}
      for (const b of bases) m[b.id] = b
      return m
    }, [bases])
    const baseOptions = useMemo(() => bases.map(b => ({ value: String(b.id), label: b.name })), [bases])
    const sourceOptions = useMemo(() => [
      { value: 'file', label: t('knowledge.sourceFile', 'File') },
      { value: 'text', label: t('knowledge.sourceText', 'Text') },
      { value: 'url', label: t('knowledge.sourceUrl', 'Web') },
      { value: 'qa', label: t('knowledge.sourceQa', 'Q&A') },
    ], [t])
    const sourceValueMap = useMemo(() => Object.fromEntries(sourceOptions.map(o => [o.value, o.label])), [sourceOptions])

    const selectedBase = useMemo(
      () => enabledBases.find(b => String(b.id) === String(filterModel.knowledge_base_id || '')) || enabledBases[0] || null,
      [enabledBases, filterModel.knowledge_base_id],
    )

    const activeFilters = [filterModel.knowledge_base_id, filterModel.source_type].filter(Boolean).length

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

    const displayDocs = useMemo(() => docs.map(d => ({
      ...d,
      display_title: d.title || d.filename || ('#' + d.id),
      base_name: baseMap[d.knowledge_base_id]?.name || ('#' + d.knowledge_base_id),
      chars_fmt: formatCompact(d.char_count),
    })), [docs, baseMap])

    const columns = useMemo(() => [
      { field: 'display_title', label: t('knowledge.docTitle', 'Title'), width: 240 },
      { field: 'base_name', label: t('knowledge.baseColumn', 'Knowledge base'), width: 150 },
      { field: 'source_type', label: t('knowledge.source', 'Source'), kind: 'badge', valueMap: sourceValueMap, width: 95 },
      { field: 'chunk_count', label: t('knowledge.docChunks', 'Chunks'), width: 85, align: 'right' },
      { field: 'chars_fmt', label: t('knowledge.statChars', 'Chars'), width: 85, align: 'right' },
      {
        field: 'status',
        label: t('knowledge.docStatus', 'Status'),
        kind: 'badge',
        width: 110,
        valueMap: {
          ready: t('knowledge.status.ready', 'Ready'),
          processing: t('knowledge.status.processing', 'Processing'),
          pending: t('knowledge.status.pending', 'Pending'),
          failed: t('knowledge.status.failed', 'Failed'),
        },
        toneMap: { ready: 'success', processing: 'info', pending: 'warning', failed: 'danger' },
      },
      { field: 'enabled', label: t('knowledge.enabled', 'Enabled'), kind: 'switch', editable: allow.edit, width: 85 },
      { field: 'updated_at', label: t('knowledge.updatedAt', 'Updated'), kind: 'datetime', width: 165 },
      { field: 'actions', kind: 'actions', label: t('knowledge.docActions', 'Actions') },
    ], [allow.edit, sourceValueMap, t])

    return h(Fragment, null,
      h('style', { href: 'knowledge-documents', precedence: 'default' }, DOCS_STYLE),
      h(admin.LumiListPage, {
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
        views: {
          value: view,
          onChange: next => { setView(next || ''); setPage(1) },
          options: [
            { name: '', label: t('knowledge.all', 'All') },
            { name: 'ready', label: t('knowledge.status.ready', 'Ready') },
            { name: 'processing', label: t('knowledge.status.processing', 'Processing') },
            { name: 'failed', label: t('knowledge.status.failed', 'Failed') },
          ],
        },
        search: {
          value: searchText,
          placeholder: t('knowledge.docSearchPlaceholder', 'Search documents'),
          onChange: setSearchText,
        },
        panel: {
          layout: 'inline',
          active: activeFilters,
          onReset: () => { setFilterModel({}); setPage(1) },
          bar: {
            applyMode: 'immediate',
            value: filterModel,
            onChange: next => { setFilterModel(next || {}); setPage(1) },
            schema: {
              fields: [
                { field: 'knowledge_base_id', label: t('knowledge.baseColumn', 'Knowledge base'), widget: 'select', options: baseOptions },
                { field: 'source_type', label: t('knowledge.source', 'Source'), widget: 'select', options: sourceOptions },
              ],
            },
          },
        },
        grid: {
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
        },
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
