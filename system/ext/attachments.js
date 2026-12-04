import { libraryPicker } from './file-picker.js'
export { libraryPicker } from './file-picker.js'
import { fileTools, previewDialog } from './file-tools.js'

export { fileTools, previewDialog } from './file-tools.js'

// Record attachments: the files of one record, uploaded for it alone or
// linked from the file library. Every byte goes through the signed API client,
// so the token travels as a header: previews and downloads are fetched as
// blobs, never linked by address. Built from Lumi components and theme tokens.
const STYLE = `
.aula-attach{display:flex;flex-direction:column;min-width:0;border:1px solid var(--border);border-radius:var(--lumi-radius-control);background:var(--card)}
.aula-attach__head{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap;padding:var(--lumi-space-2) var(--lumi-space-3);border-bottom:1px solid var(--border)}
.aula-attach__title{flex:1;min-width:0;margin:0;color:var(--muted-foreground);font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-medium)}
.aula-attach__file{display:none}
.aula-attach__list{margin:0;padding:0;list-style:none}
.aula-attach__item{display:grid;grid-template-columns:minmax(0,1fr) auto;align-items:center;gap:var(--lumi-space-3);padding:var(--lumi-space-2) var(--lumi-space-3)}
.aula-attach__item+.aula-attach__item{border-top:1px solid var(--border)}
.aula-attach__name{display:flex;align-items:center;gap:var(--lumi-space-2);min-width:0}
.aula-attach__name>span:first-child{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-attach__meta{color:var(--muted-foreground);font-size:var(--lumi-fs-label);white-space:nowrap}
.aula-attach__actions{display:flex;align-items:center;gap:var(--lumi-space-1)}
.aula-attach__body{padding:var(--lumi-space-3)}
.aula-attach__progress{display:flex;align-items:center;gap:var(--lumi-space-3);padding:var(--lumi-space-2) var(--lumi-space-3);border-bottom:1px solid var(--border)}
.aula-attach__progress>div:first-child{flex:1;min-width:0}
@media (width < 640px){.aula-attach__item{grid-template-columns:minmax(0,1fr)}.aula-attach__actions{justify-content:flex-end}}
`

export default function attachments(runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const core = runtime.lumi
  const tools = fileTools(runtime)
  const FilePreview = previewDialog(runtime)

  const LibraryPicker = libraryPicker(runtime)

  /**
   * The attachments of one record. `resource` names the record's resource
   * (e.g. `example.work_order`) and `id` the record; without an id the record
   * has to be saved first. Writing needs `<resource>.edit`; linking from the
   * library also needs `system.file.show`.
   */
  function Attachments(props) {
    const { resource, id, readonly = false, allowLibraryUpload = true, accept, title } = props
    const lumi = core.useLumi()
    const { t, locale } = ui.useUiText()
    const can = core.useAccess()
    const toast = core.useToast()
    const input = useRef(null)
    const upload = useRef(null)
    const downloadRef = useRef(null)
    const [items, setItems] = useState([])
    const [loading, setLoading] = useState(true)
    const [error, setError] = useState('')
    const [reload, setReload] = useState(0)
    const [progress, setProgress] = useState(null)
    const [busy, setBusy] = useState('')
    const [picker, setPicker] = useState(null)
    const [preview, setPreview] = useState(null)

    const ready = Boolean(resource) && id !== undefined && id !== null && id !== ''
    const base = ready ? 'file-attachments/' + encodeURIComponent(resource) + '/' + encodeURIComponent(id) : ''
    const writable = ready && !readonly && can(resource + '.edit')
    const linkable = writable && can('system.file.show')
    const heading = title ?? t('system.attachment.title', 'Attachments')

    useEffect(() => {
      setPreview(null)
      setPicker(null)
      setBusy('')
      setProgress(null)
      return () => {
        upload.current?.abort()
        upload.current = null
        downloadRef.current?.abort()
        downloadRef.current = null
      }
    }, [base])

    const request = useCallback((url, method = 'GET', options = {}) => lumi.getDataProvider().custom({ ...options, url: base + url, method }), [lumi, base])

    useEffect(() => {
      if (!ready) {
        setLoading(false)
        return
      }
      const controller = new AbortController()
      setLoading(true)
      request('', 'GET', { signal: controller.signal })
        .then((result) => { if (!controller.signal.aborted) { setItems(result.data ?? []); setError('') } })
        .catch((failure) => { if (!controller.signal.aborted) setError(failure?.message || t('system.attachment.loadFailed', 'Could not load attachments')) })
        .finally(() => { if (!controller.signal.aborted) setLoading(false) })
      return () => controller.abort()
    }, [ready, request, reload, t])

    const refresh = () => setReload(value => value + 1)
    const fileUrl = item => base + '/' + encodeURIComponent(item.id) + '/download'

    async function send(files) {
      const list = Array.from(files ?? [])
      if (!list.length || upload.current) return
      const controller = new AbortController()
      upload.current = controller
      let done = 0
      try {
        for (const [index, file] of list.entries()) {
          setProgress({ name: file.name, index, count: list.length, value: 0 })
          await core.sendFile(lumi, file, { url: base, method: 'POST', fieldName: 'file', signal: controller.signal }, (loaded, total) => {
            setProgress(previous => previous && { ...previous, value: total ? Math.round(loaded / total * 100) : 0 })
          })
          controller.signal.throwIfAborted()
          done++
        }
        toast.open({ tone: 'success', message: list.length > 1 ? t('system.file.uploadedMany', '{count} files uploaded', { count: done }) : t('system.file.uploaded', 'File uploaded') })
      }
      catch (failure) {
        if (upload.current !== controller) return
        if (controller.signal.aborted) toast.open({ tone: 'neutral', message: t('system.file.uploadCanceled', 'Upload canceled') })
        else toast.open({ tone: 'danger', message: failure?.message || t('system.file.uploadFailed', 'Could not upload the file') })
      }
      finally {
        if (upload.current !== controller) return
        upload.current = null
        setProgress(null)
        if (input.current) input.current.value = ''
        if (done) refresh()
      }
    }

    async function link() {
      if (!picker || picker.saving) return
      const attached = new Set([...items.map(item => String(item.id)), ...picker.linked])
      const ids = picker.selected.filter(id => !attached.has(id))
      if (!ids.length) return
      setPicker(previous => ({ ...previous, saving: true }))
      const linked = []
      try {
        for (const fileId of ids) {
          await request('/' + encodeURIComponent(fileId), 'PUT')
          linked.push(fileId)
        }
        setPicker(null)
        toast.open({ tone: 'success', message: t('system.attachment.linkedCount', '{count} files attached', { count: linked.length }) })
      }
      catch (failure) {
        setPicker(previous => ({ selected: ids.slice(linked.length), linked: [...previous.linked, ...linked], saving: false }))
        toast.open({ tone: 'danger', message: failure?.message || t('system.attachment.linkFailed', 'Could not attach the file') })
      }
      finally {
        if (linked.length) refresh()
      }
    }

    async function detach(item) {
      if (busy) return
      setBusy('detach:' + item.id)
      try {
        await request('/' + encodeURIComponent(item.id), 'DELETE')
        toast.open({ tone: 'success', message: t('system.attachment.detached', 'Attachment removed') })
        setPreview(previous => previous && String(previous.file.id) === String(item.id) ? null : previous)
        refresh()
      }
      catch (failure) {
        toast.open({ tone: 'danger', message: failure?.message || t('system.attachment.detachFailed', 'Could not remove the attachment') })
      }
      finally {
        setBusy('')
      }
    }

    async function download(item) {
      if (busy || downloadRef.current) return
      const controller = new AbortController()
      downloadRef.current = controller
      setBusy('download:' + item.id)
      try {
        const blob = await tools.fetchBlob(lumi, fileUrl(item), { signal: controller.signal })
        controller.signal.throwIfAborted()
        tools.saveBlob(blob, item.name)
      }
      catch (failure) {
        if (!controller.signal.aborted) toast.open({ tone: 'danger', message: failure?.message || t('system.file.downloadFailed', 'Could not download the file') })
      }
      finally {
        if (downloadRef.current === controller) downloadRef.current = null
        if (!controller.signal.aborted) setBusy('')
      }
    }

    const kindLabel = { exclusive: t('system.attachment.exclusive', 'This record only'), library: t('system.attachment.library', 'From library') }

    function body() {
      if (!ready) return h('div', { className: 'aula-attach__body' }, h(admin.LumiEmptyState, { kind: 'empty', compact: true, title: t('system.attachment.saveFirst', 'Save the record first'), reason: t('system.attachment.saveFirstHint', 'Files can be attached once the record exists'), nextStep: '' }))
      if (loading) return h('div', { className: 'aula-attach__body', 'aria-busy': 'true' }, h(ui.LumiSpinner, { label: t('system.attachment.loading', 'Loading attachments') }))
      if (error) return h('div', { className: 'aula-attach__body' }, h(admin.LumiEmptyState, { kind: 'error', compact: true, title: t('system.attachment.loadFailed', 'Could not load attachments'), reason: error, nextStep: t('system.file.retryHint', 'Check the connection, then try again'), actionLabel: t('system.file.retry', 'Try again'), onAction: refresh }))
      if (!items.length) return h('div', { className: 'aula-attach__body' }, h(admin.LumiEmptyState, { kind: 'empty', compact: true, title: t('system.attachment.empty', 'No attachments'), reason: writable ? t('system.attachment.emptyHint', 'Upload a file or choose one from the library') : '', nextStep: '' }))
      return h('ul', { className: 'aula-attach__list', 'aria-label': heading },
        items.map(item => h('li', { key: item.id, className: 'aula-attach__item' },
          h('div', null,
            h('div', { className: 'aula-attach__name' },
              h('span', { title: item.name }, item.name),
              h(ui.LumiBadge, { label: kindLabel[item.kind] ?? item.kind, tone: item.kind === 'library' ? 'info' : 'neutral', appearance: 'soft' })),
            h('div', { className: 'aula-attach__meta' }, [item.type, tools.bytes(item.size, locale)].filter(Boolean).join(' · '))),
          h('div', { className: 'aula-attach__actions' },
            tools.previewKind(item)
              ? h(ui.LumiButton, { label: t('system.file.preview', 'Preview'), icon: 'view', appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setPreview({ file: item, base }) })
              : null,
            h(ui.LumiButton, { label: t('system.file.download', 'Download'), icon: 'download', appearance: 'ghost', size: 'sm', shape: 'square', loading: busy === 'download:' + item.id, disabled: Boolean(busy), onClick: () => download(item) }),
            writable
              ? h(ui.LumiPopconfirm, {
                  title: t('system.attachment.detachTitle', 'Remove this attachment?'),
                  description: item.kind === 'library' ? t('system.attachment.detachLibrary', 'The file stays in the library') : t('system.attachment.detachExclusive', 'The file is no longer shown on this record'),
                  confirmText: t('system.attachment.detach', 'Remove'),
                  cancelText: t('system.action.cancel', 'Cancel'),
                  onConfirm: () => detach(item),
                }, h(ui.LumiButton, { label: t('system.attachment.detach', 'Remove'), icon: 'delete-02', appearance: 'ghost', size: 'sm', shape: 'square', loading: busy === 'detach:' + item.id, disabled: Boolean(busy) }))
              : null))))
    }

    return h('section', { className: 'aula-attach', 'aria-label': heading },
      h('style', { href: 'aula-attachments', precedence: 'default' }, STYLE),
      h('div', { className: 'aula-attach__head' },
        h('p', { className: 'aula-attach__title' }, items.length ? heading + ' · ' + items.length : heading),
        writable
          ? h(Fragment, null,
              h('input', { ref: input, className: 'aula-attach__file', type: 'file', multiple: true, accept, tabIndex: -1, 'aria-hidden': true, onChange: event => send(event.target.files) }),
              linkable ? h(ui.LumiButton, { label: t('system.attachment.pick', 'From library'), icon: 'folder-01', appearance: 'outline', size: 'sm', disabled: Boolean(progress), onClick: () => setPicker({ selected: [], linked: [], saving: false }) }) : null,
              h(ui.LumiButton, { label: t('system.file.upload', 'Upload'), icon: 'upload', appearance: 'outline', size: 'sm', loading: Boolean(progress), disabled: Boolean(progress), onClick: () => input.current?.click() }))
          : null),
      progress
        ? h('div', { className: 'aula-attach__progress', role: 'status' },
            h('div', null, h(ui.LumiProgress, {
              value: progress.value,
              max: 100,
              label: progress.count > 1
                ? t('system.file.uploadingMany', 'Uploading {name} ({index}/{count})', { name: progress.name, index: progress.index + 1, count: progress.count })
                : t('system.file.uploading', 'Uploading {name}', { name: progress.name }),
            })),
            h(ui.LumiButton, { label: t('system.action.cancel', 'Cancel'), appearance: 'ghost', size: 'sm', onClick: () => upload.current?.abort() }))
        : null,
      body(),
      picker ? h(LibraryPicker, {
        allowUpload: allowLibraryUpload && can('system.file.create'),
        attachedIds: [...new Set([...items.map(item => String(item.id)), ...picker.linked])],
        selectedIds: picker.selected,
        onSelectionChange: selected => setPicker(previous => previous && !previous.saving ? { ...previous, selected } : previous),
        saving: picker.saving,
        onConfirm: link,
        onClose: () => setPicker(null),
      }) : null,
      preview && preview.base === base
        ? h(FilePreview, {
            file: preview.file,
            sourceKey: fileUrl(preview.file),
            load: options => tools.fetchMediaBlob(lumi, fileUrl(preview.file), options),
            description: [preview.file.type, tools.bytes(preview.file.size, locale)].filter(Boolean).join(' · '),
            onDownload: item => item.url ? tools.saveUrl(item.url, preview.file.name) : download(preview.file),
            onUnavailable: () => { setPreview(null); tools.notifyUnavailable(toast, t, preview.file) },
            onClose: () => setPreview(null),
          })
        : null)
  }

  return Attachments
}
