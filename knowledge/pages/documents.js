// Standalone Documents Management page built on LumiListPage + LumiFilterBar
// + reusable two-pane LumiImportDialog (File / Q&A XLSX / Web URL queues).
import { createChunksDrawer } from './chunks-drawer.js'
import { createDocumentReader, pageTotal } from './document-reader.js'
import {
  createChunkGranularityControl,
  detectChunkPreset,
  formatCompact,
} from './shared.js'

const DOCS_STYLE = `
.kb-docs__err-icon{display:inline-flex;align-items:center;justify-content:center;padding:2px;border-radius:var(--lumi-radius-item);color:var(--lumi-text-danger);cursor:help}
`

const statusTones = { ready: 'success', processing: 'info', pending: 'warning', failed: 'danger' }
const MAX_FILE_BYTES = 20 * 1024 * 1024
const DOC_ACCEPT = '.md,.markdown,.txt,.pdf,.docx,.pptx,.xlsx,.csv,.json,.yaml,.yml,.html,.log'

function parseTagsValue(raw) {
  if (Array.isArray(raw)) return raw.map(s => String(s).trim()).filter(Boolean)
  if (typeof raw === 'string' && raw.trim()) {
    try {
      const parsed = JSON.parse(raw)
      if (Array.isArray(parsed)) return parsed.map(s => String(s).trim()).filter(Boolean)
    }
    catch {
      return raw.split(',').map(s => s.trim()).filter(Boolean)
    }
  }
  return []
}

function parseTagInput(raw) {
  return String(raw || '').split(',').map(s => s.trim()).filter(Boolean)
}

function baseFilter(value) {
  if (Array.isArray(value)) value = value[0]
  const id = String(value ?? '').replace(/^0+/, '')
  return /^[1-9]\d*$/.test(id) && Number.isSafeInteger(Number(id)) ? id : ''
}

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const ChunksDrawer = createChunksDrawer(runtime)
  const DocumentReader = createDocumentReader(runtime)
  const ChunkGranularityControl = createChunkGranularityControl(runtime)

  return function KnowledgeDocumentsPage({ params, query } = {}) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { go } = runtime.lumi.useNavigation()
    const route = runtime.lumi.useParsedLocation()
    // AdminModulePage passes the tab's own route params. The location hook
    // follows the foreground tab, so only use its path as a mount-time fallback.
    const readPath = /\/knowledge\/bases\/([^/]*)\/read\/?$/.exec(route.pathname)
    // Per-base manifest entries use literal paths and can have empty params.
    const [boundId] = useState(() => params?.id ?? readPath?.[1])
    const fixed = boundId !== undefined
    const fixedId = baseFilter(boundId)
    const routeBase = fixed ? fixedId : baseFilter((query ?? route.query)?.knowledge_base_id)
    const onDocuments = fixed
      ? Boolean(fixedId && fixedId === baseFilter(readPath?.[1]))
      : /\/knowledge\/documents\/?$/.test(route.pathname)
    const { t } = ui.useUiText()
    const can = useAccess()

    const allow = {
      chunks: can('knowledge.chunk.list'),
      upload: can('knowledge.document.upload'),
      rechunk: can('knowledge.document.rechunk'),
      edit: can('knowledge.document.edit'),
      delete: can('knowledge.document.delete'),
    }

    const [view, setView] = useState('')
    const [searchText, setSearchText] = useState('')
    const [keyword, setKeyword] = useState('')
    const [filterModel, setFilterModel] = useState(() => routeBase ? { knowledge_base_id: routeBase } : {})
    const [page, setPage] = useState(1)
    const [pageSize, setPageSize] = useState(20)

    const [importing, setImporting] = useState(false)
    const [chunksDoc, setChunksDoc] = useState(null)
    const [editingDoc, setEditingDoc] = useState(null)
    const [savingEdit, setSavingEdit] = useState(false)
    const [deletingDocId, setDeletingDocId] = useState(0)
    const [deleteTarget, setDeleteTarget] = useState(null)
    const [busyDocId, setBusyDocId] = useState(0)

    const [selectedKeys, setSelectedKeys] = useState([])
    const [batchBusy, setBatchBusy] = useState(false)
    const [batchDeleteOpen, setBatchDeleteOpen] = useState(false)
    const [moveDialogOpen, setMoveDialogOpen] = useState(false)
    const [moveTargetBaseId, setMoveTargetBaseId] = useState('')

    // Import modal sidebar parameter state (inherits KB default unless overrideChunk is toggled on).
    const [targetBaseId, setTargetBaseId] = useState(0)
    const [overrideChunk, setOverrideChunk] = useState(false)
    const [chunkStrategy, setChunkStrategy] = useState('heading')
    const [chunkSize, setChunkSize] = useState(800)
    const [chunkOverlap, setChunkOverlap] = useState(100)
    const [chunkPreset, setChunkPreset] = useState('balanced')
    const [chunkDelimiter, setChunkDelimiter] = useState('')
    const [importTagsInput, setImportTagsInput] = useState('')
    const [duplicatePolicy, setDuplicatePolicy] = useState('allow')
    const [syncInterval, setSyncInterval] = useState('')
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
      importTagsInput,
      duplicatePolicy,
      syncInterval,
    }

    // A cached tab may be reopened with another query. Ignore other routes.
    useEffect(() => {
      if (fixed || !onDocuments || routeBase === baseFilter(filterModel.knowledge_base_id)) return
      setFilterModel(routeBase ? { knowledge_base_id: routeBase } : {})
      setSearchText('')
      setKeyword('')
      setView('')
      setPage(1)
      setChunksDoc(null)
      setDeleteTarget(null)
      setEditingDoc(null)
      setBatchDeleteOpen(false)
      setMoveDialogOpen(false)
    }, [fixed, onDocuments, routeBase])

    useEffect(() => {
      setSelectedKeys([])
    }, [filterModel.knowledge_base_id, filterModel.source_type, keyword, view])

    useEffect(() => {
      if (searchText.trim() === keyword) return
      const timer = setTimeout(() => {
        setKeyword(searchText.trim())
        setPage(1)
      }, 250)
      return () => clearTimeout(timer)
    }, [searchText, keyword])

    const basesQuery = runtime.lumi.useCustom({ url: 'knowledge-bases', method: 'GET' })
    const bases = useMemo(() => Array.isArray(basesQuery.data?.data) ? basesQuery.data.data : [], [basesQuery.data])
    useEffect(() => {
      if (basesQuery.error) toast.open({ tone: 'danger', message: basesQuery.error.message || t('knowledge.reader.basesFailed', 'Could not load knowledge bases') })
    }, [basesQuery.error, toast, t])

    // Never broaden a fixed reader to the management list, even if its base
    // disappears or the route contains an invalid identifier.
    const baseId = fixed ? fixedId : filterModel.knowledge_base_id
    const validScope = !fixed || Boolean(fixedId)
    const docsQuery = runtime.lumi.useCustom({
      url: 'knowledge/documents', method: 'GET', enabled: validScope,
      query: {
        page, pageSize,
        ...(baseId && { knowledge_base_id: baseId }),
        ...(filterModel.source_type && { source_type: filterModel.source_type }),
        ...(view && { status: view }),
        ...(keyword && { keyword }),
      },
    })
    const docs = useMemo(() => {
      const rows = docsQuery.data?.data
      if (!validScope || !Array.isArray(rows)) return []
      return fixed ? rows.filter(row => String(row.knowledge_base_id) === fixedId) : rows
    }, [docsQuery.data, validScope, fixed, fixedId])
    const scopeMismatch = fixed && docs.length !== (docsQuery.data?.data?.length ?? 0)
    const total = validScope && !scopeMismatch && docsQuery.data ? pageTotal(docsQuery.data) : 0
    const loading = docsQuery.isLoading
    const loadDocs = docsQuery.refetch
    const loadBases = basesQuery.refetch
    const listState = docsQuery.error ? {
      kind: 'error', title: t('knowledge.reader.listFailed', 'Could not load documents'),
      reason: docsQuery.error.message || t('knowledge.status.failed', 'Failed'),
      nextStep: t('knowledge.reader.retryHint', 'Check your connection and try again'),
      actionLabel: t('knowledge.retry', 'Retry'), onAction: () => void loadDocs(),
    } : undefined

    useEffect(() => {
      const lastPage = Math.max(1, Math.ceil(total / pageSize))
      if (docsQuery.isSuccess && page > lastPage) setPage(lastPage)
    }, [docsQuery.isSuccess, total, page, pageSize])
    useEffect(() => {
      const onMutated = () => {
        void loadBases()
        if (validScope) void loadDocs()
      }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [loadBases, loadDocs, validScope])

    const hasProcessing = docs.some(d => d.status === 'processing' || d.status === 'pending')
    useEffect(() => {
      if (!onDocuments || !hasProcessing) return
      const timer = setInterval(() => {
        if (!document.hidden) void loadDocs({ cancelRefetch: false })
      }, 2500)
      return () => clearInterval(timer)
    }, [onDocuments, hasProcessing, loadDocs])

    const enabledBases = useMemo(() => bases.filter(b => b.enabled !== false), [bases])
    const baseMap = useMemo(() => {
      const m = {}
      for (const b of bases) m[b.id] = b
      return m
    }, [bases])
    const baseOptions = useMemo(() => {
      const options = bases.map(b => ({ value: String(b.id), label: b.name }))
      const id = filterModel.knowledge_base_id
      if (id && !baseMap[id]) {
        // Document access need not imply access to the base directory.
        options.push({ value: id, label: docs[0]?.knowledge_base_name || '#' + id })
      }
      return options
    }, [bases, baseMap, docs, filterModel.knowledge_base_id])
    const enabledBaseOptions = useMemo(() => enabledBases.map(b => ({ value: String(b.id), label: b.name })), [enabledBases])
    const importBase = enabledBases.find(b => String(b.id) === baseId) ?? (fixed ? undefined : enabledBases[0])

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
      if (!importBase) return
      syncBaseDefaults(importBase)
      setOverrideChunk(false)
      setImportTagsInput('')
      setDuplicatePolicy('allow')
      setSyncInterval('')
      setUrlsInput('')
      setImporting(true)
    }

    const openEditDoc = (row) => {
      setEditingDoc({
        id: row.id,
        source_type: row.source_type,
        title: row.title || row.filename || '',
        tagsText: parseTagsValue(row.tags).join(', '),
        sync_interval: row.sync_interval || '',
      })
    }

    async function saveDocEdit() {
      if (!editingDoc || savingEdit) return
      setSavingEdit(true)
      try {
        const payload = {
          title: (editingDoc.title || '').trim(),
          tags: parseTagInput(editingDoc.tagsText),
        }
        if (editingDoc.source_type === 'url') {
          payload.sync_interval = editingDoc.sync_interval || ''
        }
        await lumi.getDataProvider().custom({
          url: 'knowledge/documents/' + editingDoc.id,
          method: 'PATCH',
          payload,
        })
        toast.open({ tone: 'success', message: t('knowledge.docSaved', 'Document saved') })
        setEditingDoc(null)
        await loadDocs()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Save failed' })
      }
      finally {
        setSavingEdit(false)
      }
    }

    async function runBatchAction(action, extra = {}) {
      const ids = selectedKeys.map(k => Number(k)).filter(n => Number.isFinite(n) && n > 0)
      if (ids.length === 0 || batchBusy) return
      setBatchBusy(true)
      try {
        const res = await lumi.getDataProvider().custom({
          url: 'knowledge/documents/batch',
          method: 'POST',
          payload: { action, ids, ...extra },
        })
        const affected = Number(res?.data?.affected ?? ids.length)
        toast.open({ tone: 'success', message: t('knowledge.batchDone', 'Updated {count} document(s)', { count: affected }) })
        setSelectedKeys([])
        await loadDocs()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Batch action failed' })
      }
      finally {
        setBatchBusy(false)
      }
    }

    const goBases = () => go({ to: '/knowledge/bases' })

    function changeFilters(next = {}) {
      const base = fixed ? fixedId : baseFilter(next?.knowledge_base_id)
      if (!fixed && base !== routeBase) {
        go({ query: { ...(query ?? route.query), knowledge_base_id: base || undefined }, replace: true })
      }
      setFilterModel({ ...next, knowledge_base_id: base || undefined })
      setPage(1)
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
      if (deletingDocId) return
      setDeletingDocId(row.id)
      try {
        await lumi.getDataProvider().custom({ url: 'knowledge/documents/' + row.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('knowledge.docDeleted', 'Document deleted') })
        await loadDocs()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Delete failed' })
      }
      finally {
        setDeletingDocId(0)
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

    const duplicatePolicyOptions = useMemo(() => [
      { value: 'allow', label: t('knowledge.duplicateAllow', 'Allow duplicates') },
      { value: 'skip', label: t('knowledge.duplicateSkip', 'Skip duplicates') },
      { value: 'overwrite', label: t('knowledge.duplicateOverwrite', 'Overwrite existing') },
    ], [t])

    const syncIntervalOptions = useMemo(() => [
      { value: '', label: t('knowledge.syncNone', 'Disabled') },
      { value: 'daily', label: t('knowledge.syncDaily', 'Daily') },
      { value: 'weekly', label: t('knowledge.syncWeekly', 'Weekly') },
    ], [t])

    const renderGovernanceFields = (disabled, showSync) => h(Fragment, null,
      h(ui.LumiFormField, {
        label: t('knowledge.tags', 'Tags'),
        placeholder: t('knowledge.tagsPlaceholder', 'Enter tags separated by commas'),
        disabled,
        value: importTagsInput,
        onChange: setImportTagsInput,
      }),
      h(ui.LumiFormField, { label: t('knowledge.duplicatePolicy', 'Duplicate policy'), disabled },
        h(ui.LumiSelect, {
          value: duplicatePolicy,
          disabled,
          options: duplicatePolicyOptions,
          onChange: next => { if (next) setDuplicatePolicy(next) },
        })),
      showSync
        ? h(ui.LumiFormField, { label: t('knowledge.syncInterval', 'Auto sync'), disabled },
            h(ui.LumiSelect, {
              value: syncInterval,
              disabled,
              options: syncIntervalOptions,
              onChange: next => setSyncInterval(next || ''),
            }))
        : null)

    const renderBaseField = (disabled) => fixed ? null : h(ui.LumiFormField, {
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
          renderGovernanceFields(disabled, false),
          renderChunkFields(disabled)),
        onProcessItem: async ({ file }) => {
          const opts = importOptsRef.current
          if (!opts.targetBaseId) throw new Error(t('knowledge.targetBase', 'Target knowledge base'))
          const form = new FormData()
          form.append('knowledge_base_id', String(opts.targetBaseId))
          if (opts.duplicatePolicy && opts.duplicatePolicy !== 'allow') {
            form.append('duplicate_policy', opts.duplicatePolicy)
          }
          const tags = parseTagInput(opts.importTagsInput)
          if (tags.length > 0) {
            form.append('tags', JSON.stringify(tags))
          }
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
          renderGovernanceFields(disabled, false),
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
          if (opts.duplicatePolicy && opts.duplicatePolicy !== 'allow') {
            form.append('duplicate_policy', opts.duplicatePolicy)
          }
          const tags = parseTagInput(opts.importTagsInput)
          if (tags.length > 0) {
            form.append('tags', JSON.stringify(tags))
          }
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
          renderGovernanceFields(disabled, true),
          renderChunkFields(disabled)),
        onProcessItem: async ({ payload }) => {
          const opts = importOptsRef.current
          if (!opts.targetBaseId) throw new Error(t('knowledge.targetBase', 'Target knowledge base'))
          const body = {
            knowledge_base_id: opts.targetBaseId,
            urls: [payload.url],
          }
          if (opts.duplicatePolicy && opts.duplicatePolicy !== 'allow') {
            body.duplicate_policy = opts.duplicatePolicy
          }
          const tags = parseTagInput(opts.importTagsInput)
          if (tags.length > 0) {
            body.tags = tags
          }
          if (opts.syncInterval) {
            body.sync_interval = opts.syncInterval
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
      importTagsInput,
      duplicatePolicy,
      syncInterval,
      urlsInput,
      downloadingTpl,
      strategyOptions,
      duplicatePolicyOptions,
      syncIntervalOptions,
      lumi,
      toast,
      syncBaseDefaults,
    ])

    const statusLabels = useMemo(() => ({
      ready: t('knowledge.status.ready', 'Ready'),
      processing: t('knowledge.status.processing', 'Processing'),
      pending: t('knowledge.status.pending', 'Pending'),
      failed: t('knowledge.status.failed', 'Failed'),
    }), [t])
    const locale = runtime.lumi.useLocale()
    const displayDocs = useMemo(() => docs.map(d => ({
      ...d,
      display_title: d.title || d.filename || ('#' + d.id),
      parsed_tags: parseTagsValue(d.tags),
      base_name: d.knowledge_base_name || baseMap[d.knowledge_base_id]?.name || ('#' + d.knowledge_base_id),
      chars_fmt: formatCompact(d.char_count),
      source_label: sourceValueMap[d.source_type] || d.source_type,
      size_label: t('knowledge.reader.size', '{count} chars', { count: Number(d.char_count || 0).toLocaleString(locale) }),
    })), [docs, baseMap, sourceValueMap, locale, t])

    const bulkActions = useMemo(() => {
      const list = []
      if (allow.edit) {
        list.push(
          { value: 'enable', label: t('knowledge.batchEnable', 'Batch enable') },
          { value: 'disable', label: t('knowledge.batchDisable', 'Batch disable') },
          { value: 'move', label: t('knowledge.batchMove', 'Batch move') },
        )
      }
      if (allow.delete) {
        list.push({ value: 'delete', label: t('knowledge.batchDelete', 'Batch delete'), tone: 'danger' })
      }
      return list
    }, [allow.edit, allow.delete, t])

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
        valueMap: statusLabels,
        toneMap: statusTones,
      },
      { field: 'enabled', label: t('knowledge.enabled', 'Enabled'), kind: 'switch', editable: allow.edit, width: 85 },
      { field: 'updated_at', label: t('knowledge.updatedAt', 'Updated'), kind: 'datetime', width: 165 },
      { field: 'actions', kind: 'actions', label: t('knowledge.docActions', 'Actions') },
    ], [allow.edit, sourceValueMap, statusLabels, t])

    const pager = {
      loading, page, pageSize, total,
      pageSizeOptions: [10, 20, 50, 100],
      onPageChange: setPage,
      onPageSizeChange: size => { setPageSize(size); setPage(1) },
    }
    const grid = {
      ...pager,
      state: listState,
      rows: displayDocs,
      columns: filterModel.knowledge_base_id ? columns.filter(col => col.field !== 'base_name') : columns,
      rowKey: 'id',
      selectable: bulkActions.length > 0,
      selectedKeys,
      onSelectionChange: keys => setSelectedKeys(Array.isArray(keys) ? keys : []),
      bulkActions,
      onBulkAction: ({ action }) => {
        if (action === 'enable' || action === 'disable') {
          void runBatchAction(action)
        }
        else if (action === 'move') {
          setMoveTargetBaseId(enabledBaseOptions[0]?.value || '')
          setMoveDialogOpen(true)
        }
        else if (action === 'delete') {
          setBatchDeleteOpen(true)
        }
      },
      disabled: batchBusy,
      onCellEdit: ({ row, field, value }) => { if (field === 'enabled') void toggleDocEnabled(row, value) },
      renderCell: (row, col) => {
        if (col.field === 'display_title') {
          const hasTags = Array.isArray(row.parsed_tags) && row.parsed_tags.length > 0
          const syncLabel = row.sync_interval === 'daily'
            ? t('knowledge.syncDaily', 'Daily')
            : row.sync_interval === 'weekly'
              ? t('knowledge.syncWeekly', 'Weekly')
              : ''
          if (!hasTags && !syncLabel) return undefined
          return h('div', { className: 'flex flex-col gap-1 min-w-0' },
            h('span', { className: 'text-sm text-foreground truncate' }, row.display_title),
            h('div', { className: 'flex items-center gap-1 flex-wrap' },
              row.parsed_tags.map(tag => h(ui.LumiBadge, { key: tag, label: tag, tone: 'neutral', appearance: 'soft' })),
              syncLabel ? h(ui.LumiBadge, { label: syncLabel, tone: 'info', appearance: 'outline' }) : null))
        }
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
        allow.chunks && h(ui.LumiButton, {
          key: 'chunks',
          icon: 'view',
          label: t('knowledge.viewChunks', 'Chunks'),
          appearance: 'ghost',
          size: 'sm',
          shape: 'square',
          onClick: () => setChunksDoc(row),
        }),
        allow.edit
          ? h(ui.LumiButton, {
              key: 'edit',
              icon: 'edit',
              label: t('knowledge.edit', 'Edit'),
              appearance: 'ghost',
              size: 'sm',
              shape: 'square',
              onClick: () => openEditDoc(row),
            })
          : null,
        allow.rechunk
          ? h(ui.LumiButton, {
              key: 'rechunk',
              icon: 'refresh',
              label: rechunkLabel(row),
              appearance: 'ghost',
              size: 'sm',
              shape: 'square',
              loading: busyDocId === row.id,
              disabled: Boolean(busyDocId),
              onClick: () => void rechunkDoc(row),
            })
          : null,
        allow.delete
          ? h(ui.LumiPopconfirm, {
              key: 'del',
              title: t('knowledge.deleteDocTitle', 'Delete this document?'),
              description: row.title || row.filename || '',
              confirmText: t('knowledge.delete', 'Delete'),
              cancelText: t('knowledge.cancel', 'Cancel'),
              onConfirm: () => removeDoc(row),
            }, h(ui.LumiButton, {
              icon: 'delete-02',
              label: t('knowledge.delete', 'Delete'),
              appearance: 'ghost',
              size: 'sm',
              shape: 'square',
              loading: deletingDocId === row.id,
              disabled: Boolean(deletingDocId),
            }))
          : null,
      ],
    }

    function rechunkLabel(row) {
      return row.status === 'failed' ? t('knowledge.retry', 'Retry') : t('knowledge.rechunk', 'Re-chunk')
    }

    function getActions(row) {
      const actions = []
      if (allow.edit) {
        actions.push({
          key: row.enabled ? 'disable' : 'enable',
          icon: row.enabled ? 'pause' : 'play',
          label: row.enabled ? t('knowledge.shelf.disable', 'Disable') : t('knowledge.shelf.enable', 'Enable'),
          onSelect: () => void toggleDocEnabled(row, !row.enabled),
        }, {
          key: 'edit', label: t('knowledge.edit', 'Edit'), icon: 'edit',
          onSelect: () => openEditDoc(row),
        })
      }
      if (allow.rechunk) actions.push({
        key: 'rechunk', label: rechunkLabel(row), icon: 'refresh', disabled: Boolean(busyDocId),
        onSelect: () => void rechunkDoc(row),
      })
      if (allow.delete) actions.push({
        key: 'delete', label: t('knowledge.delete', 'Delete'), icon: 'delete-02', danger: true,
        disabled: Boolean(deletingDocId), onSelect: () => setDeleteTarget(row),
      })
      return actions
    }

    function renderBody(row) {
      return h(Fragment, null,
        row.status === 'failed' && row.error ? h(ui.LumiAlert, { tone: 'danger', message: row.error }) : null,
        allow.chunks
          ? h(DocumentReader, { key: [row.id, row.updated_at, row.status, row.chunk_count].join(':'), id: row.id })
          : h(ui.LumiEmpty, { surface: 'plain', title: t('knowledge.reader.permission', 'You don’t have permission to read document chunks') }))
    }

    const search = {
      value: searchText,
      placeholder: t('knowledge.docSearchPlaceholder', 'Search documents'),
      onChange: setSearchText,
    }
    const sourceField = { field: 'source_type', label: t('knowledge.source', 'Source'), widget: 'chips', options: sourceOptions }
    const baseField = { field: 'knowledge_base_id', label: t('knowledge.baseColumn', 'Knowledge base'), widget: 'select', options: baseOptions }

    if (!validScope) {
      return h(admin.LumiEmptyState, {
        title: t('knowledge.reader.listFailed', 'Could not load documents'),
        actionLabel: t('knowledge.bookshelf', 'Bookshelf'), onAction: goBases,
      })
    }

    return h(Fragment, null,
      h('style', { href: 'knowledge-documents', precedence: 'default' }, DOCS_STYLE),
      h(admin.LumiListPage, {
        title: t('knowledge.documents', 'Documents'),
        actions: allow.upload && (!fixed || importBase) && (importBase
            ? h(ui.LumiButton, {
                icon: 'upload', appearance: 'solid',
                label: t('knowledge.import', 'Import'), onClick: openImport,
              })
            : h(ui.LumiButton, {
                icon: 'plus', appearance: 'outline',
                label: t('knowledge.goCreateBase', 'Create a knowledge base'), onClick: goBases,
              })),
        views: {
          value: view,
          onChange: next => { setView(next || ''); setPage(1) },
          options: [
            { name: '', label: t('knowledge.all', 'All') },
            { name: 'ready', label: statusLabels.ready },
            { name: 'processing', label: statusLabels.processing },
            { name: 'failed', label: statusLabels.failed },
          ],
        },
        search: baseId ? undefined : search,
        panel: {
          layout: 'inline',
          active: [!fixed && baseId, filterModel.source_type].filter(Boolean).length,
          onReset: () => changeFilters(),
          bar: {
            applyMode: 'immediate',
            value: fixed ? { source_type: filterModel.source_type } : filterModel,
            onChange: changeFilters,
            schema: { fields: fixed ? [sourceField] : [baseField, sourceField] },
          },
        },
        grid: baseId ? undefined : grid,
        results: baseId ? h(admin.LumiContentList, {
          rows: displayDocs, rowKey: 'id', titleField: 'display_title', metaField: 'source_label', timeField: 'size_label',
          sourceField: 'source_label', sizeField: 'size_label',
          pager, state: listState, search, renderBody, getActions,
          getStatus: row => ({ label: statusLabels[row.status] || row.status, tone: statusTones[row.status] || 'neutral' }),
          getAvailability: row => ({
            label: row.enabled ? t('knowledge.shelf.active', 'Enabled') : t('knowledge.shelf.inactive', 'Disabled'),
            active: Boolean(row.enabled),
          }),
        }) : undefined,
      }),
      h(admin.LumiImportDialog, {
        open: importing && Boolean(importBase),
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
            onClose: () => setChunksDoc(null),
          })
        : null,
      h(ui.LumiDrawer, {
        id: 'knowledge-doc-edit-drawer',
        open: Boolean(editingDoc),
        size: 'md',
        title: t('knowledge.editDocTitle', 'Edit document'),
        onOpenChange: next => { if (!next && !savingEdit) setEditingDoc(null) },
        footerEnd: [
          h(ui.LumiButton, { key: 'cancel', label: t('knowledge.cancel', 'Cancel'), appearance: 'outline', disabled: savingEdit, onClick: () => setEditingDoc(null) }),
          h(ui.LumiButton, { key: 'save', label: t('knowledge.save', 'Save'), appearance: 'solid', loading: savingEdit, onClick: () => void saveDocEdit() }),
        ],
      },
      editingDoc
        ? h('div', { className: 'flex flex-col gap-4' },
            h(ui.LumiFormField, {
              label: t('knowledge.docTitle', 'Title'),
              required: true,
              value: editingDoc.title,
              onChange: v => setEditingDoc(cur => ({ ...cur, title: v })),
            }),
            h(ui.LumiFormField, {
              label: t('knowledge.tags', 'Tags'),
              placeholder: t('knowledge.tagsPlaceholder', 'Enter tags separated by commas'),
              value: editingDoc.tagsText,
              onChange: v => setEditingDoc(cur => ({ ...cur, tagsText: v })),
            }),
            editingDoc.source_type === 'url'
              ? h(ui.LumiFormField, { label: t('knowledge.syncInterval', 'Auto sync') },
                  h(ui.LumiSelect, {
                    value: editingDoc.sync_interval || '',
                    options: syncIntervalOptions,
                    onChange: next => setEditingDoc(cur => ({ ...cur, sync_interval: next || '' })),
                  }))
              : null)
        : null),
      h(ui.LumiDialog, {
        open: moveDialogOpen,
        title: t('knowledge.batchMoveTitle', 'Move selected documents'),
        confirmText: t('knowledge.save', 'Save'),
        cancelText: t('knowledge.cancel', 'Cancel'),
        onOpenChange: setMoveDialogOpen,
        onConfirm: () => {
          const target = Number(moveTargetBaseId)
          setMoveDialogOpen(false)
          if (target > 0) void runBatchAction('move', { target_base_id: target })
        },
      },
      h(ui.LumiFormField, { label: t('knowledge.targetBase', 'Target knowledge base'), required: true },
        h(ui.LumiSelect, {
          value: moveTargetBaseId || null,
          options: enabledBaseOptions,
          onChange: next => { if (next) setMoveTargetBaseId(next) },
        }))),
      h(ui.LumiDialog, {
        open: Boolean(deleteTarget),
        tone: 'danger',
        title: t('knowledge.deleteDocTitle', 'Delete this document?'),
        description: deleteTarget?.display_title,
        confirmText: t('knowledge.delete', 'Delete'),
        cancelText: t('knowledge.cancel', 'Cancel'),
        onOpenChange: open => { if (!open) setDeleteTarget(null) },
        onConfirm: () => {
          if (allow.delete && deleteTarget) void removeDoc(deleteTarget)
          setDeleteTarget(null)
        },
      }),
      h(ui.LumiDialog, {
        open: batchDeleteOpen,
        tone: 'danger',
        title: t('knowledge.batchDeleteTitle', 'Delete selected documents?'),
        description: t('knowledge.batchDeleteDesc', '{count} selected document(s) and their chunks will be permanently removed', { count: selectedKeys.length }),
        confirmText: t('knowledge.delete', 'Delete'),
        cancelText: t('knowledge.cancel', 'Cancel'),
        onOpenChange: setBatchDeleteOpen,
        onConfirm: () => {
          setBatchDeleteOpen(false)
          void runBatchAction('delete')
        },
      }))
  }
}
