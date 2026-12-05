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
const TEXT_PREVIEW_EXTS = ['.md', '.markdown', '.txt', '.csv', '.json', '.yaml', '.yml', '.html', '.htm', '.log']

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
    const [editingDoc, setEditingDoc] = useState(null)
    const [savingEdit, setSavingEdit] = useState(false)
    const [removingDoc, setRemovingDoc] = useState(null)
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

    const [previewing, setPreviewing] = useState(false)
    const [previewData, setPreviewData] = useState(null)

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

    async function previewFirstQueued(mode, items) {
      if (previewing) return
      const first = Array.isArray(items) && items.length > 0 ? items[0] : null
      if (!first) {
        toast.open({ tone: 'info', message: t('knowledge.previewEmpty', 'Add at least one item to the queue before previewing') })
        return
      }
      const opts = importOptsRef.current
      const payload = {}
      if (opts.overrideChunk) {
        payload.chunk_strategy = opts.chunkStrategy || 'heading'
        payload.chunk_size = Number(opts.chunkSize) || 800
        payload.chunk_overlap = Number(opts.chunkOverlap) || 0
        if (opts.chunkDelimiter) payload.chunk_delimiter = opts.chunkDelimiter
      }
      let title = first.label || first.file?.name || ''
      if (mode === 'file' || mode === 'qa') {
        const file = first.file
        if (!file) return
        const name = (file.name || '').toLowerCase()
        const isTextReadable = TEXT_PREVIEW_EXTS.some(ext => name.endsWith(ext))
        if (!isTextReadable) {
          toast.open({ tone: 'info', message: t('knowledge.previewUnsupported', 'Binary files are parsed on the server during import') })
          return
        }
        const rawText = (await file.text()).slice(0, 50000)
        payload.text = rawText
        if (mode === 'qa') payload.source_type = 'qa'
      }
      else {
        payload.text = first.payload?.url || first.label || ''
      }
      setPreviewing(true)
      try {
        const res = await lumi.getDataProvider().custom({
          url: 'knowledge/preview-chunks',
          method: 'POST',
          payload,
        })
        setPreviewData({ title, preview: res?.data || { chunks: [], toc: [], total_chunks: 0, total_chars: 0 } })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Preview failed' })
      }
      finally {
        setPreviewing(false)
      }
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

    const renderPreviewButton = (mode, items, disabled) => h(ui.LumiButton, {
      icon: 'view',
      appearance: 'outline',
      loading: previewing,
      disabled: disabled || !Array.isArray(items) || items.length === 0,
      label: t('knowledge.previewChunks', 'Preview chunks'),
      onClick: () => void previewFirstQueued(mode, items),
    })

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
        renderSidebar: ({ disabled, items }) => h(Fragment, null,
          renderBaseField(disabled),
          renderGovernanceFields(disabled, false),
          renderChunkFields(disabled),
          renderPreviewButton('file', items, disabled)),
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
        renderSidebar: ({ disabled, items }) => h(Fragment, null,
          renderBaseField(disabled),
          renderGovernanceFields(disabled, false),
          h(ui.LumiButton, {
            icon: 'download',
            appearance: 'outline',
            loading: downloadingTpl,
            label: t('knowledge.downloadQaTemplate', 'Download Q&A template (.xlsx)'),
            onClick: () => void downloadQATemplate(),
          }),
          renderPreviewButton('qa', items, disabled)),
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
        renderSidebar: ({ disabled, items, addItems }) => h(Fragment, null,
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
          renderChunkFields(disabled),
          renderPreviewButton('url', items, disabled)),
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
      previewing,
      strategyOptions,
      duplicatePolicyOptions,
      syncIntervalOptions,
      lumi,
      toast,
      syncBaseDefaults,
    ])

    const displayDocs = useMemo(() => docs.map(d => ({
      ...d,
      display_title: d.title || d.filename || ('#' + d.id),
      parsed_tags: parseTagsValue(d.tags),
      base_name: baseMap[d.knowledge_base_id]?.name || ('#' + d.knowledge_base_id),
      chars_fmt: formatCompact(d.char_count),
    })), [docs, baseMap])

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
          selectable: bulkActions.length > 0,
          selectedKeys,
          onSelectionChange: keys => setSelectedKeys(Array.isArray(keys) ? keys : []),
          bulkActions,
          onBulkAction: action => {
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
          page,
          pageSize,
          total,
          onPageChange: (p, ps) => { setPage(p); if (ps) setPageSize(ps) },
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
            h(ui.LumiButton, {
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
      }),
      h(ui.LumiDrawer, {
        id: 'knowledge-doc-edit-drawer',
        open: Boolean(editingDoc),
        size: 'md',
        title: t('knowledge.editDocTitle', 'Edit document'),
        onOpenChange: next => { if (!next) setEditingDoc(null) },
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
      }),
      h(ui.LumiDialog, {
        open: Boolean(previewData),
        size: 'lg',
        title: previewData ? `${t('knowledge.previewTitle', 'Chunk preview')}: ${previewData.title}` : '',
        cancelText: t('knowledge.cancel', 'Cancel'),
        onOpenChange: next => { if (!next) setPreviewData(null) },
      },
      previewData?.preview
        ? h('div', { className: 'flex flex-col gap-3 max-h-96 overflow-y-auto' },
            h('div', { className: 'flex items-center gap-4 flex-wrap text-caption text-muted-foreground tabular-nums' },
              h('span', null, `${previewData.preview.total_chunks ?? 0} ${t('knowledge.statChunks', 'Chunks')}`),
              h('span', null, `${previewData.preview.total_chars ?? 0} ${t('knowledge.statChars', 'Chars')}`)),
            Array.isArray(previewData.preview.toc) && previewData.preview.toc.length > 0
              ? h('div', { className: 'flex flex-wrap gap-1' },
                  previewData.preview.toc.map(node => h(ui.LumiBadge, { key: node.id, label: node.title, tone: 'neutral', appearance: 'soft' })))
              : null,
            (previewData.preview.chunks || []).map(ch => h('div', { key: ch.seq, className: 'flex flex-col gap-1 p-3 border border-border rounded-panel bg-card' },
              h('div', { className: 'flex items-center gap-2 text-caption text-muted-foreground' },
                h(ui.LumiBadge, { label: `#${ch.seq}`, tone: 'neutral', appearance: 'soft' }),
                ch.heading_path ? h('span', { className: 'truncate' }, ch.heading_path) : null,
                h('span', { className: 'tabular-nums' }, `${ch.char_count} ${t('knowledge.statChars', 'Chars')}`)),
              h('p', { className: 'm-0 text-sm text-foreground whitespace-pre-wrap break-words' }, ch.content))))
        : null))
  }
}
