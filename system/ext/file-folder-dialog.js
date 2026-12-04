const STYLE = `
.aula-folder-dialog__body{display:flex;flex-direction:column;gap:var(--lumi-space-4);min-width:0}
.aula-folder-dialog__list{display:flex;flex-direction:column;gap:var(--lumi-space-1);max-height:min(18rem,40dvh);overflow:auto;margin:0;padding:var(--lumi-space-1);list-style:none;border:1px solid var(--border);border-radius:var(--lumi-radius-control)}
.aula-folder-dialog__folder{justify-content:flex-start;width:100%;min-width:0}
.aula-folder-dialog__name{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-folder-dialog__state{margin:0;padding:var(--lumi-space-3);color:var(--muted-foreground);font-size:var(--lumi-fs-label)}
`

const folderID = value => value === 'root' ? 0 : Number(value || 0)

export function fileFolderDialog(runtime) {
  const { createElement: h, Fragment, useEffect, useRef, useState } = runtime.React
  const ui = runtime.ui
  const core = runtime.lumi

  function FolderDialogContent({ action, folderId, sourceId, onClose, onComplete }) {
    const lumi = core.useLumi()
    const toast = core.useToast()
    const { t } = ui.useUiText()
    const moving = action.kind === 'move'
    const text = useRef(t)
    text.current = t
    const callbacks = useRef({ onClose, onComplete })
    callbacks.current = { onClose, onComplete }
    const closed = useRef(false)
    const completed = useRef(false)
    const listRequest = useRef(null)
    const mutation = useRef(null)
    const [name, setName] = useState('')
    const [nameError, setNameError] = useState('')
    const [error, setError] = useState('')
    const [saving, setSaving] = useState(false)
    const [done, setDone] = useState(false)
    const [location, setLocation] = useState(() => ({
      id: folderId,
      path: folderId === 0 ? [] : [{ id: folderId, name: t('system.folderDialog.currentFolder', 'Current folder') }],
    }))
    const [listing, setListing] = useState(null)
    const [reload, setReload] = useState(0)

    useEffect(() => {
      closed.current = false
      return () => {
        closed.current = true
        listRequest.current?.abort()
        mutation.current?.abort()
      }
    }, [])

    useEffect(() => {
      if (!moving) return undefined
      const controller = new AbortController()
      listRequest.current = controller
      setListing(null)
      Promise.resolve()
        .then(() => {
          controller.signal.throwIfAborted()
          return lumi.getDataProvider().getList({
            resource: 'file-folders',
            pagination: false,
            filters: [{ field: 'parent_id', operator: 'eq', value: String(location.id) }],
            signal: controller.signal,
          })
        })
        .then(result => {
          if (closed.current || controller.signal.aborted || listRequest.current !== controller) return
          if (!Array.isArray(result?.data)) throw new Error(text.current('system.folderDialog.loadFailed', 'Could not load folders'))
          const extra = result.raw?.extra
          setListing({
            id: location.id,
            request: controller,
            rows: result.data,
            path: Array.isArray(extra?.breadcrumbs) ? extra.breadcrumbs : location.path,
            canMoveIn: extra?.can_move_in === true,
          })
        })
        .catch(failure => {
          if (closed.current || controller.signal.aborted || listRequest.current !== controller) return
          setListing({ id: location.id, error: failure?.message || text.current('system.folderDialog.loadFailed', 'Could not load folders') })
        })
      return () => {
        controller.abort()
        if (listRequest.current === controller) listRequest.current = null
      }
    }, [lumi, moving, location, reload])

    const current = listing?.id === location.id ? listing : null
    const loaded = Boolean(current && !current.error)
    const path = current?.path ?? location.path
    const sameFolder = location.id === sourceId
    const canMove = loaded && !sameFolder && current.canMoveIn

    function close() {
      if (mutation.current || closed.current) return
      closed.current = true
      listRequest.current?.abort()
      callbacks.current.onClose?.()
    }

    function navigate(id, nextPath) {
      const next = folderID(id)
      if (mutation.current || closed.current || completed.current || next === location.id) return
      listRequest.current?.abort()
      listRequest.current = null
      setListing(null)
      setError('')
      setLocation({ id: next, path: nextPath })
    }

    function retry() {
      if (mutation.current || closed.current || completed.current) return
      listRequest.current?.abort()
      listRequest.current = null
      setListing(null)
      setError('')
      setReload(value => value + 1)
    }

    async function submit() {
      if (mutation.current || closed.current || completed.current) return
      const trimmed = name.trim()
      if (!moving && !trimmed) {
        setNameError(t('system.folderDialog.nameRequired', 'Enter a folder name'))
        return
      }
      if (moving && (!canMove || current.request !== listRequest.current || current.request.signal.aborted)) return
      const controller = new AbortController()
      mutation.current = controller
      setSaving(true)
      setError('')
      setNameError('')
      let result
      try {
        result = await lumi.getDataProvider().custom(moving ? {
          url: 'files/' + encodeURIComponent(action.file.id),
          method: 'PATCH',
          payload: { folder_id: location.id },
          signal: controller.signal,
        } : {
          url: 'file-folders',
          method: 'POST',
          payload: { name: trimmed, parent_id: folderId },
          signal: controller.signal,
        })
      }
      catch (failure) {
        if (closed.current || controller.signal.aborted || mutation.current !== controller) return
        const field = !moving && (failure?.errors ?? []).find(item => item?.path === 'name')
        if (field?.message) setNameError(field.message)
        else setError(failure?.message || (moving
          ? t('system.folderDialog.moveFailed', 'Could not move the file')
          : t('system.folderDialog.createFailed', 'Could not create the folder')))
        return
      }
      finally {
        if (mutation.current === controller) {
          mutation.current = null
          if (!closed.current && !controller.signal.aborted) setSaving(false)
        }
      }
      if (closed.current || controller.signal.aborted) return
      completed.current = true
      setDone(true)
      toast.open({ tone: 'success', message: moving
        ? t('system.folderDialog.moved', 'File moved')
        : t('system.folderDialog.created', 'Folder created') })
      callbacks.current.onComplete?.(result.data)
    }

    const root = { key: 'root', label: t('system.folderDialog.root', 'Root'), icon: 'folder-01' }
    const crumbs = [root, ...path.map(folder => ({ key: String(folder.id), label: folder.name }))]
    const footer = h(Fragment, null,
      h(ui.LumiButton, { appearance: 'outline', label: t('system.folderDialog.cancel', 'Cancel'), disabled: saving, onClick: close }),
      h(ui.LumiButton, {
        label: moving ? t('system.folderDialog.moveHere', 'Move here') : t('system.folderDialog.create', 'Create folder'),
        loading: saving,
        disabled: done || (moving && !canMove),
        onClick: submit,
      }))

    return h(ui.LumiDialog, {
      open: true,
      size: moving ? 'md' : 'sm',
      title: moving ? t('system.folderDialog.moveTitle', 'Move file') : t('system.folderDialog.createTitle', 'New folder'),
      loading: saving,
      onCancel: close,
      footerEnd: footer,
    },
    h('style', { href: 'aula-folder-dialog', precedence: 'default' }, STYLE),
    h('div', { className: 'aula-folder-dialog__body' },
      error ? h(ui.LumiAlert, { tone: 'danger', message: error }) : null,
      moving ? h(Fragment, null,
        h(ui.LumiBreadcrumb, {
          items: crumbs,
          'aria-label': t('system.folderDialog.location', 'Destination folder'),
          onSelect: key => {
            if (key === 'root') navigate(0, [])
            else {
              const index = path.findIndex(folder => String(folder.id) === key)
              if (index >= 0) navigate(path[index].id, path.slice(0, index + 1))
            }
          },
        }),
        current?.error ? h(Fragment, null,
          h(ui.LumiAlert, { tone: 'danger', title: t('system.folderDialog.loadFailed', 'Could not load folders'), message: current.error }),
          h(ui.LumiButton, { appearance: 'outline', icon: 'refresh', label: t('system.folderDialog.retry', 'Try again'), onClick: retry }))
          : !loaded ? h('p', { className: 'aula-folder-dialog__state', role: 'status', 'aria-live': 'polite' }, t('system.folderDialog.loading', 'Loading folders'))
          : h(Fragment, null,
            sameFolder ? h(ui.LumiAlert, { tone: 'info', message: t('system.folderDialog.sameFolder', 'Choose a different folder. The file is already here.') })
              : !current.canMoveIn ? h(ui.LumiAlert, { tone: 'info', message: t('system.folderDialog.moveDenied', 'You cannot move files into this folder. You can still browse its subfolders.') }) : null,
            current.rows.length ? h('ul', { className: 'aula-folder-dialog__list', 'aria-label': t('system.folderDialog.subfolders', 'Subfolders') },
              current.rows.map(folder => h('li', { key: folder.id },
                h(ui.LumiButton, {
                  appearance: 'ghost', icon: 'folder-01', className: 'aula-folder-dialog__folder', disabled: saving || done,
                  'aria-label': t('system.folderDialog.openFolder', 'Open folder {name}', { name: folder.name }),
                  onClick: () => navigate(folder.id, [...path, folder]),
                }, h('span', { className: 'aula-folder-dialog__name' }, folder.name)))))
              : h('p', { className: 'aula-folder-dialog__state', role: 'status' }, t('system.folderDialog.empty', 'No subfolders'))))
        : h('form', { noValidate: true, onSubmit: event => { event.preventDefault(); event.stopPropagation(); submit() } },
          h(ui.LumiFormField, { name: 'name', label: t('system.folderDialog.name', 'Folder name'), required: true, error: nameError || undefined },
            h(ui.LumiInput, {
              value: name,
              name: 'name',
              autoFocus: true,
              autoComplete: 'off',
              disabled: saving || done,
              invalid: Boolean(nameError),
              ariaLabel: t('system.folderDialog.name', 'Folder name'),
              onChange: value => { setName(value); setNameError(''); setError('') },
            })))))
  }

  return function FolderDialog({ action, folderId = 0, onClose, onComplete }) {
    if (!action || !['create-folder', 'move'].includes(action.kind)) return null
    const start = folderID(folderId)
    const source = folderID(action.file?.folder_id ?? start)
    return h(FolderDialogContent, {
      key: JSON.stringify([action.kind, action.file?.id, start, source]),
      action, folderId: start, sourceId: source, onClose, onComplete,
    })
  }
}
