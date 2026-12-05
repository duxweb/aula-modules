// Multi-source import wizard drawer: batch file upload, manual Markdown text,
// web URL scraping, and Q&A pairs with live chunk & PageIndex TOC preview.
import {
  createChunkGranularityControl,
  detectChunkPreset,
  formatBytes,
} from './shared.js'

export function createImportDrawer(runtime) {
  const { createElement: h, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const ChunkGranularityControl = createChunkGranularityControl(runtime)

  return function ImportDrawer({ base, bases, onClose, onImported }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const fileInput = useRef(null)

    const baseList = Array.isArray(bases) && bases.length > 0 ? bases : (base ? [base] : [])
    const [selectedBaseId, setSelectedBaseId] = useState(() => base?.id || baseList[0]?.id || 0)
    const targetBase = useMemo(
      () => baseList.find(b => b.id === Number(selectedBaseId)) || base || baseList[0] || {},
      [baseList, selectedBaseId, base],
    )

    const [source, setSource] = useState('file')
    const [files, setFiles] = useState([])
    const [title, setTitle] = useState('')
    const [content, setContent] = useState('')
    const [urlsText, setUrlsText] = useState('')
    const [qaPairs, setQaPairs] = useState([{ _id: 'qa-1', question: '', answer: '' }])

    const [strategy, setStrategy] = useState(targetBase.chunk_strategy === 'qa' ? 'heading' : (targetBase.chunk_strategy || 'heading'))
    const [chunkSize, setChunkSize] = useState(targetBase.chunk_size || 800)
    const [chunkOverlap, setChunkOverlap] = useState(targetBase.chunk_overlap ?? 100)
    const [chunkPreset, setChunkPreset] = useState(() => detectChunkPreset(targetBase.chunk_size || 800, targetBase.chunk_overlap ?? 100))
    const [delimiter, setDelimiter] = useState(targetBase.chunk_delimiter || '')

    function handleSelectBase(nextId) {
      const id = Number(nextId) || 0
      setSelectedBaseId(id)
      const found = baseList.find(b => b.id === id)
      if (found) {
        const nextStrategy = found.chunk_strategy === 'qa' ? 'heading' : (found.chunk_strategy || 'heading')
        const nextSize = found.chunk_size || 800
        const nextOverlap = found.chunk_overlap ?? 100
        setStrategy(nextStrategy)
        setChunkSize(nextSize)
        setChunkOverlap(nextOverlap)
        setChunkPreset(detectChunkPreset(nextSize, nextOverlap))
        setDelimiter(found.chunk_delimiter || '')
      }
    }

    const [preview, setPreview] = useState(null)
    const [previewing, setPreviewing] = useState(false)
    const [saving, setSaving] = useState(false)

    const strategyOptions = [
      { value: 'heading', label: t('knowledge.strategyHeading', 'Heading / paragraph') },
      { value: 'fixed', label: t('knowledge.strategyFixed', 'Fixed length') },
      { value: 'delimiter', label: t('knowledge.strategyDelimiter', 'Custom delimiter') },
    ]

    const qaColumns = [
      { key: 'question', label: t('knowledge.qaQuestion', 'Question') },
      { key: 'answer', label: t('knowledge.qaAnswer', 'Answer') },
    ]

    function patchQA(idx, field, val) {
      setQaPairs(cur => cur.map((row, i) => i === idx ? { ...row, [field]: val } : row))
    }

    function pickFiles(list) {
      const incoming = Array.from(list || [])
      if (!incoming.length) return
      setFiles(cur => {
        const seen = new Set(cur.map(f => f.name + ':' + f.size))
        const next = [...cur]
        for (const f of incoming) {
          const key = f.name + ':' + f.size
          if (!seen.has(key)) {
            seen.add(key)
            next.push(f)
          }
        }
        return next
      })
    }

    async function runPreview() {
      setPreviewing(true)
      try {
        const payload = source === 'qa'
          ? {
              source_type: 'qa',
              chunk_strategy: 'qa',
              pairs: qaPairs.filter(p => p.question.trim() || p.answer.trim()).map(p => ({ question: p.question, answer: p.answer })),
            }
          : {
              source_type: 'text',
              text: content,
              chunk_strategy: strategy,
              chunk_size: Number(chunkSize) || 800,
              chunk_overlap: Number(chunkOverlap) || 0,
              chunk_delimiter: delimiter,
            }
        const res = await lumi.getDataProvider().custom({ url: 'knowledge/preview-chunks', method: 'POST', payload })
        setPreview(res?.data || null)
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Preview failed' })
      }
      finally {
        setPreviewing(false)
      }
    }

    async function submit() {
      if (saving) return
      if (!targetBase?.id) {
        toast.open({ tone: 'warning', message: t('knowledge.targetBase', 'Target knowledge base') })
        return
      }
      setSaving(true)
      try {
        const data = lumi.getDataProvider()
        if (source === 'file') {
          if (!files.length) {
            toast.open({ tone: 'warning', message: t('knowledge.selectFiles', 'Choose files') })
            setSaving(false)
            return
          }
          const form = new FormData()
          form.append('knowledge_base_id', String(targetBase.id))
          form.append('chunk_strategy', strategy)
          form.append('chunk_size', String(Number(chunkSize) || 800))
          form.append('chunk_overlap', String(Number(chunkOverlap) || 0))
          if (delimiter) form.append('chunk_delimiter', delimiter)
          for (const f of files) form.append('files', f)
          await data.custom({ url: 'knowledge/documents', method: 'POST', payload: form })
        }
        else if (source === 'text') {
          await data.custom({
            url: 'knowledge/documents/text',
            method: 'POST',
            payload: {
              knowledge_base_id: targetBase.id,
              title,
              content,
              chunk_strategy: strategy,
              chunk_size: Number(chunkSize) || 800,
              chunk_overlap: Number(chunkOverlap) || 0,
              chunk_delimiter: delimiter,
            },
          })
        }
        else if (source === 'url') {
          const urls = urlsText.split(/\r?\n/).map(s => s.trim()).filter(Boolean)
          await data.custom({
            url: 'knowledge/documents/url',
            method: 'POST',
            payload: {
              knowledge_base_id: targetBase.id,
              urls,
              chunk_strategy: strategy,
              chunk_size: Number(chunkSize) || 800,
              chunk_overlap: Number(chunkOverlap) || 0,
              chunk_delimiter: delimiter,
            },
          })
        }
        else if (source === 'qa') {
          const pairs = qaPairs
            .map(p => ({ question: (p.question || '').trim(), answer: (p.answer || '').trim() }))
            .filter(p => p.question || p.answer)
          await data.custom({
            url: 'knowledge/documents/qa',
            method: 'POST',
            payload: {
              knowledge_base_id: targetBase.id,
              title,
              pairs,
            },
          })
        }
        toast.open({ tone: 'success', message: t('knowledge.imported', 'Import completed') })
        onImported()
        onClose()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Import failed' })
      }
      finally {
        setSaving(false)
      }
    }

    const canPreview = (source === 'text' && content.trim().length > 0)
      || (source === 'qa' && qaPairs.some(p => (p.question || '').trim() || (p.answer || '').trim()))

    return h(ui.LumiDrawer, {
      open: true,
      size: 'xl',
      title: t('knowledge.importTitle', 'Import data'),
      onOpenChange: next => { if (!next && !saving) onClose() },
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('knowledge.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        h(ui.LumiButton, {
          key: 'submit',
          icon: 'upload',
          label: saving ? t('knowledge.importing', 'Importing…') : t('knowledge.startImport', 'Import'),
          appearance: 'solid',
          loading: saving,
          onClick: submit,
        }),
      ],
    },
    h('div', { className: 'flex flex-col gap-5' },
      Array.isArray(bases) && bases.length > 0
        ? h(ui.LumiFormField, { label: t('knowledge.targetBase', 'Target knowledge base'), required: true },
            h(ui.LumiSelect, {
              value: targetBase?.id ? String(targetBase.id) : null,
              options: baseList.map(b => ({ value: String(b.id), label: b.name })),
              onChange: next => { if (next) handleSelectBase(next) },
            }))
        : null,
      h('input', {
        ref: fileInput,
        type: 'file',
        multiple: true,
        accept: '.md,.markdown,.txt,.pdf,.docx,.pptx,.xlsx,.csv,.json,.yaml,.yml,.html,.log',
        hidden: true,
        onChange: e => { pickFiles(e.target.files); e.target.value = '' },
      }),
      h(admin.LumiSegmented, {
        fullWidth: true,
        value: source,
        onChange: next => { if (next) { setSource(next); setPreview(null) } },
        options: [
          { value: 'file', label: t('knowledge.sourceFile', 'File') },
          { value: 'text', label: t('knowledge.sourceText', 'Text') },
          { value: 'url', label: t('knowledge.sourceUrl', 'Web') },
          { value: 'qa', label: t('knowledge.sourceQa', 'Q&A') },
        ],
      }),
      source === 'file'
        ? h('div', { className: 'flex flex-col gap-3' },
            h('div', {
              className: 'lumi-box-dashed flex flex-col items-center gap-3 text-center',
              onDragOver: e => { e.preventDefault() },
              onDrop: e => { e.preventDefault(); pickFiles(e.dataTransfer?.files) },
            },
            h('p', { className: 'm-0 text-muted-foreground text-sm' }, t('knowledge.uploadHint', 'Select or drop .md / .txt / .pdf / .docx / .pptx / .xlsx / .csv / .json / .html files (up to 20 MB each)')),
            h(ui.LumiButton, {
              icon: 'upload',
              label: t('knowledge.selectFiles', 'Choose files'),
              appearance: 'outline',
              onClick: () => fileInput.current?.click(),
            })),
            files.length > 0
              ? h('div', { className: 'flex flex-col gap-2' },
                  h('span', { className: 'text-caption text-muted-foreground' }, t('knowledge.selectedFiles', '{count} files selected', { count: files.length })),
                  ...files.map((f, idx) => h('div', { key: f.name + idx, className: 'flex items-center justify-between gap-2 py-2 px-3 border border-border rounded-control bg-subtle' },
                    h('div', { className: 'flex items-center gap-2 min-w-0' },
                      h('span', { className: 'truncate text-sm text-foreground' }, f.name),
                      h('span', { className: 'text-caption text-muted-foreground shrink-0 tabular-nums' }, formatBytes(f.size))),
                    h(ui.LumiButton, {
                      icon: 'delete-02',
                      label: t('knowledge.delete', 'Delete'),
                      appearance: 'ghost',
                      size: 'sm',
                      shape: 'square',
                      onClick: () => setFiles(cur => cur.filter((_, i) => i !== idx)),
                    }))))
              : null)
        : null,
      source === 'text'
        ? h('div', { className: 'flex flex-col gap-4' },
            h(ui.LumiFormField, { label: t('knowledge.docTitle', 'Title'), required: true, value: title, onChange: setTitle }),
            h(ui.LumiFormField, { label: t('knowledge.textContent', 'Content (Markdown supported)'), widget: 'Textarea', required: true, rows: 10, value: content, onChange: setContent }))
        : null,
      source === 'url'
        ? h('div', { className: 'flex flex-col gap-4' },
            h(ui.LumiFormField, {
              label: t('knowledge.urlsLabel', 'Web URLs (one per line)'),
              help: t('knowledge.urlsHelp', 'Fetches public web pages as clean Markdown preserving heading structure'),
              widget: 'Textarea',
              required: true,
              rows: 6,
              placeholder: 'https://example.com/docs/getting-started',
              value: urlsText,
              onChange: setUrlsText,
            }))
        : null,
      source === 'qa'
        ? h('div', { className: 'flex flex-col gap-4' },
            h(ui.LumiFormField, { label: t('knowledge.docTitle', 'Title'), required: true, value: title, onChange: setTitle }),
            h(ui.LumiFormField, { label: t('knowledge.qaPairs', 'Q&A pairs') },
              h(ui.LumiRepeater, {
                value: qaPairs,
                columns: qaColumns,
                rowKey: '_id',
                newRow: { question: '', answer: '' },
                sortable: false,
                duplicable: false,
                addLabel: t('knowledge.qaAdd', 'Add pair'),
                emptyText: t('knowledge.qaEmpty', 'Add a question and answer pair below'),
                onChange: next => setQaPairs(Array.isArray(next) ? next : []),
              },
              qaPairs.map((row, idx) => h(ui.LumiRepeaterRow, { key: row._id || String(idx), index: idx },
                h(ui.LumiInput, { value: row.question || '', placeholder: t('knowledge.qaQuestion', 'Question'), onChange: v => patchQA(idx, 'question', v) }),
                h(ui.LumiInput, { value: row.answer || '', placeholder: t('knowledge.qaAnswer', 'Answer'), onChange: v => patchQA(idx, 'answer', v) }))))))
        : null,
      source !== 'qa'
        ? h('div', { className: 'lumi-box flex flex-col gap-4' },
            h('div', { className: 'flex items-center justify-between gap-2 flex-wrap' },
              h('span', { className: 'text-label text-muted-foreground' }, t('knowledge.chunkStrategy', 'Chunk strategy')),
              canPreview
                ? h(ui.LumiButton, {
                    icon: 'view',
                    label: t('knowledge.preview', 'Preview'),
                    appearance: 'outline',
                    size: 'sm',
                    loading: previewing,
                    onClick: runPreview,
                  })
                : null),
            h(admin.LumiSegmented, { fullWidth: true, value: strategy, options: strategyOptions, onChange: next => { if (next) setStrategy(next) } }),
            h(ChunkGranularityControl, {
              strategy,
              preset: chunkPreset,
              chunkSize,
              chunkOverlap,
              delimiter,
              disabled: saving,
              onPresetChange: (next, vals) => {
                setChunkPreset(next)
                if (vals) {
                  setChunkSize(vals.size)
                  setChunkOverlap(vals.overlap)
                }
              },
              onSizeChange: setChunkSize,
              onOverlapChange: setChunkOverlap,
              onDelimiterChange: setDelimiter,
            }))
        : canPreview
          ? h('div', { className: 'flex justify-end' },
              h(ui.LumiButton, { icon: 'view', label: t('knowledge.preview', 'Preview'), appearance: 'outline', size: 'sm', loading: previewing, onClick: runPreview }))
          : null,
      preview
        ? h('div', { className: 'lumi-box flex flex-col gap-3' },
            h('div', { className: 'flex items-center gap-4 flex-wrap text-caption text-muted-foreground tabular-nums' },
              h('span', null, t('knowledge.previewChunks', '{count} chunks', { count: preview.total_chunks || 0 })),
              h('span', null, t('knowledge.previewChars', '{count} chars', { count: preview.total_chars || 0 })),
              h('span', null, t('knowledge.previewToc', '{count} TOC nodes', { count: preview.toc?.length || 0 }))),
            h('div', { className: 'flex flex-col gap-2 max-h-72 overflow-y-auto' },
              (preview.chunks || []).map(ch => h('div', { key: ch.seq, className: 'flex flex-col gap-1 p-3 border border-border rounded-control bg-subtle' },
                h('div', { className: 'flex items-center justify-between gap-2 text-caption text-muted-foreground' },
                  h('div', { className: 'flex items-center gap-2 min-w-0' },
                    h('span', { className: 'shrink-0' }, `#${ch.seq}`),
                    ch.heading_path ? h('span', { className: 'truncate' }, ch.heading_path) : null),
                  h('span', { className: 'shrink-0 tabular-nums' }, `${ch.char_count} ${t('knowledge.statChars', 'Chars')}`)),
                h('p', { className: 'm-0 text-sm text-foreground whitespace-pre-wrap break-words' }, ch.content),
                ch.answer ? h('p', { className: 'm-0 text-sm text-muted-foreground whitespace-pre-wrap break-words' }, ch.answer) : null))))
        : null))
  }
}
