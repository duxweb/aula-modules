const STYLE = `
.aula-folder-dialog__list{display:flex;flex-direction:column;gap:2px;max-height:min(18rem,40dvh);overflow:auto;margin:0;padding:var(--lumi-space-1);list-style:none;border:1px solid var(--border);border-radius:var(--lumi-radius-control)}
.aula-folder-dialog__item{all:unset;box-sizing:border-box;display:flex;align-items:center;gap:var(--lumi-space-2);width:100%;min-height:2.25rem;padding:0 var(--lumi-space-2);border-radius:var(--lumi-radius-item);color:var(--foreground);font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-normal);cursor:pointer;transition:background-color .15s}
.aula-folder-dialog__item:hover:not(:disabled){background:var(--lumi-hover-bg)}
.aula-folder-dialog__item:focus-visible{outline:2px solid var(--ring);outline-offset:-2px}
.aula-folder-dialog__item[data-selected]{background:var(--lumi-selected-bg)}
.aula-folder-dialog__item:disabled{opacity:.5;cursor:not-allowed}
.aula-folder-dialog__icon{flex:none;color:var(--muted-foreground)}
.aula-folder-dialog__item[data-selected] .aula-folder-dialog__icon{color:var(--foreground)}
.aula-folder-dialog__name{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-folder-dialog__badge{flex:none;padding:0 var(--lumi-space-1);border-radius:var(--lumi-radius-item);background:var(--muted);color:var(--muted-foreground);font-size:var(--lumi-fs-caption)}
.aula-folder-dialog__check{flex:none;color:var(--primary)}
`

const folderID = value => value === 'root' || value === 'all' ? 0 : Number(value || 0)

export function fileFolderDialog(runtime) {
  const { createElement: h, Fragment, useEffect, useRef, useState } = runtime.React
  const ui = runtime.ui
  const core = runtime.lumi

  function FolderDialogContent({ action, files, sourceId, onClose, onComplete }) {
    const lumi = core.useLumi()
    const toast = core.useToast()
    const { t } = ui.useUiText()
    const moving = action.kind === 'move'
    const batch = moving && files.length > 1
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
    const [selected, setSelected] = useState(sourceId)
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
            filters: [{ field: 'parent_id', operator: 'eq', value: '0' }],
            signal: controller.signal,
          })
        })
        .then(result => {
          if (closed.current || controller.signal.aborted || listRequest.current !== controller) return
          if (!Array.isArray(result?.data)) throw new Error(text.current('system.folderDialog.loadFailed', 'Could not load categories'))
          const extra = result.raw?.extra
          setListing({
            request: controller,
            rows: result.data,
            canMoveRoot: extra?.can_move_in === true,
          })
        })
        .catch(failure => {
          if (closed.current || controller.signal.aborted || listRequest.current !== controller) return
          setListing({ error: failure?.message || text.current('system.folderDialog.loadFailed', 'Could not load categories') })
        })
      return () => {
        controller.abort()
        if (listRequest.current === controller) listRequest.current = null
      }
    }, [lumi, moving, reload])

    const loaded = Boolean(listing && !listing.error)
    const options = loaded ? [
      { id: 0, name: t('system.fileBrowser.uncategorized', 'Uncategorized'), icon: 'inbox', canMoveIn: listing.canMoveRoot },
      ...listing.rows.map(row => ({
        id: Number(row.id),
        name: row.name,
        icon: 'folder-01',
        canMoveIn: row.can_move_in === true,
      })),
    ] : []
    const target = options.find(item => item.id === selected)
    const sameCategory = sourceId !== null && selected === sourceId
    const canMove = loaded && Boolean(target) && !sameCategory && target.canMoveIn

    function close() {
      if (mutation.current || closed.current) return
      closed.current = true
      listRequest.current?.abort()
      callbacks.current.onClose?.()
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
        setNameError(t('system.folderDialog.nameRequired', 'Enter a category name'))
        return
      }
      if (moving && (!canMove || listing.request !== listRequest.current || listing.request.signal.aborted)) return
      const controller = new AbortController()
      mutation.current = controller
      setSaving(true)
      setError('')
      setNameError('')
      let result
      let moved = 0
      let failed = 0
      let lastError = null
      try {
        if (moving) {
          const targets = batch ? files.filter(file => folderID(file.folder_id) !== selected) : files
          for (const file of targets) {
            try {
              result = await lumi.getDataProvider().custom({
                url: 'files/' + encodeURIComponent(file.id),
                method: 'PATCH',
                payload: { folder_id: selected },
                signal: controller.signal,
              })
              moved++
            }
            catch (failure) {
              if (closed.current || controller.signal.aborted || mutation.current !== controller) return
              failed++
              lastError = failure
            }
          }
          if (moved === 0 && failed > 0) throw lastError
        }
        else {
          result = await lumi.getDataProvider().custom({
            url: 'file-folders',
            method: 'POST',
            payload: { name: trimmed, parent_id: 0 },
            signal: controller.signal,
          })
        }
      }
      catch (failure) {
        if (closed.current || controller.signal.aborted || mutation.current !== controller) return
        const field = !moving && (failure?.errors ?? []).find(item => item?.path === 'name')
        if (field?.message) setNameError(field.message)
        else setError(failure?.message || (moving
          ? t('system.folderDialog.moveFailed', 'Could not move the file')
          : t('system.folderDialog.createFailed', 'Could not create the category')))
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
      if (moving && batch) {
        toast.open({
          tone: failed > 0 ? 'warning' : 'success',
          message: failed > 0
            ? t('system.folderDialog.movePartial', '{moved} files moved, {failed} could not be moved', { moved, failed })
            : t('system.folderDialog.movedMany', '{count} files moved', { count: moved }),
        })
      }
      else {
        toast.open({ tone: 'success', message: moving
          ? t('system.folderDialog.moved', 'File moved')
          : t('system.folderDialog.created', 'Category created') })
      }
      callbacks.current.onComplete?.(result?.data)
    }

    const footer = h(Fragment, null,
      h(ui.LumiButton, { appearance: 'outline', label: t('system.folderDialog.cancel', 'Cancel'), disabled: saving, onClick: close }),
      h(ui.LumiButton, {
        appearance: 'brand',
        label: moving ? t('system.folderDialog.moveAction', 'Move') : t('system.folderDialog.create', 'Create'),
        loading: saving,
        disabled: done || (moving && !canMove),
        onClick: submit,
      }))

    return h(ui.LumiDialog, {
      open: true,
      size: 'sm',
      title: moving ? t('system.folderDialog.moveTitle', 'Move to category') : t('system.folderDialog.createTitle', 'New category'),
      loading: saving,
      onCancel: close,
      footerEnd: footer,
    },
    h('style', { href: 'aula-folder-dialog', precedence: 'default' }, STYLE),
    h('div', { className: 'flex flex-col gap-4 min-w-0' },
      error ? h(ui.LumiAlert, { tone: 'danger', message: error }) : null,
      moving ? h(Fragment, null,
        listing?.error ? h(Fragment, null,
          h(ui.LumiAlert, { tone: 'danger', title: t('system.folderDialog.loadFailed', 'Could not load categories'), message: listing.error }),
          h(ui.LumiButton, { appearance: 'outline', icon: 'refresh', label: t('system.folderDialog.retry', 'Try again'), onClick: retry }))
          : !loaded ? h('p', { className: 'm-0 p-3 text-muted-foreground text-sm', role: 'status', 'aria-live': 'polite' }, t('system.folderDialog.loading', 'Loading categories'))
          : h('ul', { className: 'aula-folder-dialog__list', role: 'listbox', 'aria-label': t('system.folderDialog.location', 'Target category') },
            options.map(option => {
              const isSelected = selected !== null && option.id === selected
              const isCurrent = sourceId !== null && option.id === sourceId
              const disabled = saving || done || !option.canMoveIn
              return h('li', { key: option.id },
                h('button', {
                  type: 'button',
                  role: 'option',
                  'aria-selected': isSelected,
                  className: 'aula-folder-dialog__item',
                  'data-selected': isSelected || undefined,
                  disabled,
                  onClick: () => { setSelected(option.id); setError('') },
                },
                h('span', { className: 'aula-folder-dialog__icon', 'aria-hidden': true }, h(ui.LumiIcon, { name: option.icon })),
                h('span', { className: 'aula-folder-dialog__name' }, option.name),
                isCurrent ? h('span', { className: 'aula-folder-dialog__badge' }, t('system.folderDialog.current', 'Current')) : null,
                isSelected && !isCurrent ? h('span', { className: 'aula-folder-dialog__check', 'aria-hidden': true }, h(ui.LumiIcon, { name: 'check' })) : null))
            })))
        : h('form', { noValidate: true, onSubmit: event => { event.preventDefault(); event.stopPropagation(); submit() } },
          h(ui.LumiFormField, { name: 'name', label: t('system.folderDialog.name', 'Category name'), required: true, error: nameError || undefined },
            h(ui.LumiInput, {
              value: name,
              name: 'name',
              autoFocus: true,
              autoComplete: 'off',
              disabled: saving || done,
              invalid: Boolean(nameError),
              ariaLabel: t('system.folderDialog.name', 'Category name'),
              onChange: value => { setName(value); setNameError(''); setError('') },
            })))))
  }

  return function FolderDialog({ action, folderId = 0, onClose, onComplete }) {
    if (!action || !['create-folder', 'move'].includes(action.kind)) return null
    const files = action.kind === 'move'
      ? (Array.isArray(action.files) ? action.files : action.file ? [action.file] : [])
      : []
    let source = null
    if (action.kind === 'move' && files.length > 0) {
      const first = folderID(files[0]?.folder_id ?? folderId)
      source = files.every(file => folderID(file?.folder_id ?? folderId) === first) ? first : null
    }
    return h(FolderDialogContent, {
      key: JSON.stringify([action.kind, files.map(file => file.id), source]),
      action, files, sourceId: source, onClose, onComplete,
    })
  }
}
