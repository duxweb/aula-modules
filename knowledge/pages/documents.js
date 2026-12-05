// Standalone Documents Management page built on LumiListPage + LumiFilterBar
// + reusable two-pane LumiImportDialog (File / Q&A XLSX / Web URL queues).
import { createChunksDrawer } from './chunks-drawer.js'
import {
  createChunkGranularityControl,
  detectChunkPreset,
  formatCompact,
} from './shared.js'

const DOCS_STYLE = `
.kb-docs__err-icon{display:inline-flex;align-items:center;justify-content:center;padding:2px;border-radius:var(--lumi-radius-item);color:var(--lumi-text-danger);cursor:help}
`

const MAX_FILE_BYTES = 20 * 1024 * 1024
const DOC_ACCEPT = '.md,.markdown,.txt,.pdf,.docx,.pptx,.xlsx,.csv,.json,.yaml,.yml,.html,.log'

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const ChunksDrawer = createChunksDrawer(runtime)
  const ChunkGranularityControl = createChunkGranularityControl(runtime)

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

    // Import modal sidebar parameter state (inherits KB default unless overrideChunk is toggled on).
    const [targetBaseId, setTargetBaseId] = useState(0)
    const [overrideChunk, setOverrideChunk] = useState(false)
    const [chunkStrategy, setChunkStrategy] = useState('heading')
    const [chunkSize, setChunkSize] = useState(800)
    const [chunkOverlap, setChunkOverlap] = useState(100)
    const [chunkPreset, setChunkPreset] = useState('balanced')
    const [chunkDelimiter, setChunkDelimiter] = useState('')
    const [urlsInput, setUrlsInput] = useState('')
    const [downloadingTpl, setDownloadingTpl] = useState(false)

    // Keep latest sidebar options in a ref so concurrent queue workers always read fresh values.
    const importOptsRef = useRef({})
    importOptsRef.current = {
      targetBaseId,
      overrideChunk,
      chunkStrategy,
      chunkSize,
      chunkOverlap,
      chunkDelimiter,
    }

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

    const loadDocs = useCallback(async (opts = {}) => {
      if (!opts.silent) setLoading(true)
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
        if (!opts.silent) {
          toast.open({ tone: 'danger', message: err?.message || 'Failed to load documents' })
        }
      }
      finally {
        if (!opts.silent) setLoading(false)
      }
    }, [filterModel.knowledge_base_id, filterModel.source_type, view, keyword, page, pageSize, lumi, toast])

    useEffect(() => { void loadBases() }, [loadBases])
    useEffect(() => { void loadDocs() }, [loadDocs])

    const hasProcessing = useMemo(() => docs.some(d => d.status === 'processing'), [docs])
    useEffect(() => {
      if (!hasProcessing) return undefined
      const timer = setInterval(() => { void loadDocs({ silent: true }) }, 2500)
      return () => clearInterval(timer)
    }, [hasProcessing, loadDocs])

    const enabledBases = useMemo(() => bases.filter(b => b.enabled !== false), [bases])
    const baseMap = useMemo(() => {
      const m = {}
      for (const b of bases) m[b.id] = b
      return m
    }, [bases])
    const baseOptions = useMemo(() => bases.map(b => ({ value: String(b.id), label: b.name })), [bases])
    const enabledBaseOptions = useMemo(() => enabledBases.map(b => ({ value: String(b.id), label: b.name })), [enabledBases])

    const sourceOptions = useMemo(() => [
      { value: 'file', label: t('knowledge.sourceFile', 'File') },
      { value: 'url', label: t('knowledge.sourceUrl', 'Web') },
      { value: 'qa', label: t('knowledge.sourceQa', 'Q&A') },
    ], [t])
    const sourceValueMap = useMemo(() => ({
      file: t('knowledge.sourceFile', 'File'),
      text: t('knowledge.sourceFile', 'File'),
      url: t('knowledge.sourceUrl', 'Web'),
      qa: t('knowledge.sourceQa', 'Q&A'),
    }), [t])

    const syncBaseDefaults = useCallback((base) => {
      if (!base) return
      const nextStrategy = base.chunk_strategy === 'qa' ? 'heading' : (base.chunk_strategy || 'heading')
      const nextSize = base.chunk_size || 800
      const nextOverlap = base.chunk_overlap ?? 100
      setTargetBaseId(base.id)
      setChunkStrategy(nextStrategy)
      setChunkSize(nextSize)
      setChunkOverlap(nextOverlap)
      setChunkPreset(detectChunkPreset(nextSize, nextOverlap))
      setChunkDelimiter(base.chunk_delimiter || '')
    }, [])

    const openImport = () => {
      const initial = enabledBases.find(b => String(b.id) === String(filterModel.knowledge_base_id || '')) || enabledBases[0]
      syncBaseDefaults(initial)
      setOverrideChunk(false)
      setUrlsInput('')
      setImporting(true)
    }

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
          payload: { async: true },
        })
        toast.open({ tone: 'info', message: t('knowledge.rechunkQueued', 'Background re-chunking started') })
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

    async function downloadQATemplate() {
      if (downloadingTpl) return
      setDownloadingTpl(true)
      try {
        const provider = lumi.getDataProvider()
        const http = provider.http ?? lumi.http
        const url = (provider.http ? '' : (provider.getApiUrl() || '/api/admin') + '/') + 'knowledge/documents/qa/template'
        const res = await http.download(url, { method: 'GET' })
        const blob = await res.blob()
        const target = URL.createObjectURL(blob)
        const a = document.createElement('a')
        a.href = target
        a.download = 'knowledge-qa-template.xlsx'
        document.body.appendChild(a)
        a.click()
        a.remove()
        setTimeout(() => URL.revokeObjectURL(target), 1000)
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Download failed' })
      }
      finally {
        setDownloadingTpl(false)
      }
    }

    const strategyOptions = useMemo(() => [
      { value: 'heading', label: t('knowledge.strategyHeading', 'Heading / paragraph') },
      { value: 'fixed', label: t('knowledge.strategyFixed', 'Fixed length') },
      { value: 'delimiter', label: t('knowledge.strategyDelimiter', 'Custom delimiter') },
    ], [t])

    const renderBaseField = (disabled) => h(ui.LumiFormField, {
      label: t('knowledge.targetBase', 'Target knowledge base'),
      required: true,
      disabled,
    },
    h(ui.LumiSelect, {
      value: targetBaseId ? String(targetBaseId) : null,
      disabled,
      options: enabledBaseOptions,
      onChange: next => {
        if (!next) return
        const found = enabledBases.find(b => String(b.id) === String(next))
        syncBaseDefaults(found)
      },
    }))

    const renderChunkFields = (disabled) => h(Fragment, null,
      h(ui.LumiSwitch, {
        variant: 'card',
        label: t('knowledge.overrideChunk', 'Override default chunking'),
        disabled,
        value: Boolean(overrideChunk),
        onChange: v => setOverrideChunk(Boolean(v)),
      }),
      overrideChunk
        ? h(Fragment, null,
            h(ui.LumiFormField, { label: t('knowledge.chunkStrategy', 'Chunk strategy'), disabled },
              h(ui.LumiSelect, {
                value: chunkStrategy,
                disabled,
                options: strategyOptions,
                onChange: next => { if (next) setChunkStrategy(next) },
              })),
            h(ChunkGranularityControl, {
              strategy: chunkStrategy,
              preset: chunkPreset,
              chunkSize,
              chunkOverlap,
              delimiter: chunkDelimiter,
              disabled,
              onPresetChange: (next, vals) => {
                setChunkPreset(next)
                if (vals) {
                  setChunkSize(vals.size)
                  setChunkOverlap(vals.overlap)
                }
              },
              onSizeChange: setChunkSize,
              onOverlapChange: setChunkOverlap,
              onDelimiterChange: setChunkDelimiter,
            }))
        : null)

    const importModes = useMemo(() => [
      {
        key: 'file',
        label: t('knowledge.sourceFile', 'File'),
        kind: 'file',
        accept: DOC_ACCEPT,
        acceptHint: t('knowledge.fileAcceptHint', 'MD / TXT / PDF / DOCX / XLSX / CSV / HTML, max 20 MB'),
        maxFileSize: MAX_FILE_BYTES,
        renderSidebar: ({ disabled }) => h(Fragment, null,
          renderBaseField(disabled),
          renderChunkFields(disabled)),
        onProcessItem: async ({ file }) => {
          const opts = importOptsRef.current
          if (!opts.targetBaseId) throw new Error(t('knowledge.targetBase', 'Target knowledge base'))
          const form = new FormData()
          form.append('knowledge_base_id', String(opts.targetBaseId))
          if (opts.overrideChunk) {
            form.append('chunk_strategy', opts.chunkStrategy || 'heading')
            form.append('chunk_size', String(Number(opts.chunkSize) || 800))
            form.append('chunk_overlap', String(Number(opts.chunkOverlap) || 0))
            if (opts.chunkDelimiter) form.append('chunk_delimiter', opts.chunkDelimiter)
          }
          form.append('files', file)
          return lumi.getDataProvider().custom({ url: 'knowledge/documents', method: 'POST', payload: form })
        },
      },
      {
        key: 'qa',
        label: t('knowledge.tabQa', 'Q&A'),
        kind: 'file',
        accept: '.xlsx,.csv',
        acceptHint: t('knowledge.qaAcceptHint', 'Upload XLSX or CSV with Question and Answer columns'),
        maxFileSize: MAX_FILE_BYTES,
        renderSidebar: ({ disabled }) => h(Fragment, null,
          renderBaseField(disabled),
          h(ui.LumiButton, {
            icon: 'download',
            appearance: 'outline',
            loading: downloadingTpl,
            label: t('knowledge.downloadQaTemplate', 'Download Q&A template (.xlsx)'),
            onClick: () => void downloadQATemplate(),
          })),
        onProcessItem: async ({ file }) => {
          const opts = importOptsRef.current
          if (!opts.targetBaseId) throw new Error(t('knowledge.targetBase', 'Target knowledge base'))
          const form = new FormData()
          form.append('knowledge_base_id', String(opts.targetBaseId))
          form.append('file', file)
          return lumi.getDataProvider().custom({ url: 'knowledge/documents/qa/upload', method: 'POST', payload: form })
        },
      },
      {
        key: 'url',
        label: t('knowledge.sourceUrl', 'Web'),
        kind: 'items',
        emptyTitle: t('knowledge.urlEmptyTitle', 'No URLs queued'),
        emptyDescription: t('knowledge.urlEmptyDesc', 'Enter one or more web URLs on the left and add them to the queue'),
        renderSidebar: ({ disabled, addItems }) => h(Fragment, null,
          renderBaseField(disabled),
          h(ui.LumiFormField, {
            label: t('knowledge.urlsLabel', 'Web URLs (one per line)'),
            widget: 'Textarea',
            rows: 5,
            disabled,
            placeholder: 'https://example.com/docs',
            value: urlsInput,
            onChange: setUrlsInput,
          }),
          h(ui.LumiButton, {
            icon: 'plus',
            appearance: 'outline',
            disabled: disabled || !urlsInput.trim(),
            label: t('knowledge.addToQueue', 'Add to queue'),
            onClick: () => {
              const lines = urlsInput.split(/\r?\n/).map(s => s.trim()).filter(Boolean)
              const valid = []
              let invalid = 0
              for (const line of lines) {
                if (/^https?:\/\/\S+$/i.test(line)) {
                  valid.push({ id: line, label: line, icon: 'globe-02', payload: { url: line } })
                }
                else {
                  invalid += 1
                }
              }
              if (valid.length > 0) {
                addItems(valid)
                setUrlsInput('')
              }
              if (invalid > 0) {
                toast.open({ tone: 'warning', message: t('knowledge.urlInvalidToast', 'Skipped {count} invalid URL(s)', { count: invalid }) })
              }
            },
          }),
          renderChunkFields(disabled)),
        onProcessItem: async ({ payload }) => {
          const opts = importOptsRef.current
          if (!opts.targetBaseId) throw new Error(t('knowledge.targetBase', 'Target knowledge base'))
          const body = {
            knowledge_base_id: opts.targetBaseId,
            urls: [payload.url],
          }
          if (opts.overrideChunk) {
            body.chunk_strategy = opts.chunkStrategy || 'heading'
            body.chunk_size = Number(opts.chunkSize) || 800
            body.chunk_overlap = Number(opts.chunkOverlap) || 0
            body.chunk_delimiter = opts.chunkDelimiter || ''
          }
          return lumi.getDataProvider().custom({
            url: 'knowledge/documents/url',
            method: 'POST',
            payload: body,
          })
        },
      },
    ], [
      t,
      enabledBaseOptions,
      enabledBases,
      targetBaseId,
      overrideChunk,
      chunkStrategy,
      chunkPreset,
      chunkSize,
      chunkOverlap,
      chunkDelimiter,
      urlsInput,
      downloadingTpl,
      strategyOptions,
      lumi,
      toast,
      syncBaseDefaults,
    ])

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
                  onClick: openImport,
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
      h(admin.LumiImportDialog, {
        open: importing && enabledBases.length > 0,
        onOpenChange: setImporting,
        title: t('knowledge.importTitle', 'Batch import'),
        modes: importModes,
        defaultMode: 'file',
        concurrency: 2,
        onComplete: () => { void loadDocs() },
      }),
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
