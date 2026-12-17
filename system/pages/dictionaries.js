// Dictionaries: the dictionaries on the left, the selected one's entries on
// the right. Modules declare the dictionaries their code relies on; an
// administrator adds others, adds entries to any of them, and renames,
// recolours, reorders or disables an entry. Pages read a dictionary by code.
// Built from Lumi components; the layout rules below use Lumi's theme tokens.
const STYLE = `
.aula-dicts{display:grid;grid-template-columns:minmax(16.25rem,20rem) minmax(0,1fr);grid-template-rows:minmax(0,1fr);gap:var(--lumi-space-4);align-items:stretch}
.aula-dicts__panel{display:flex;flex-direction:column;min-width:0;min-height:0;overflow:hidden;border:1px solid var(--lumi-card-border,var(--border));border-radius:var(--lumi-radius-panel);background:var(--card)}
.aula-dicts__search{flex:none;padding:var(--lumi-space-3);border-bottom:1px solid var(--border)}
.aula-dicts__list-box,.aula-dicts__body-box{flex:1;min-height:0}
.aula-dicts__list-box{padding:var(--lumi-space-3)}
.aula-dicts__list{display:flex;flex-direction:column;gap:var(--lumi-space-1)}
.aula-dicts__item{display:grid;grid-template-columns:minmax(0,1fr);gap:2px;align-items:center;padding:var(--lumi-space-2) var(--lumi-control-px-md);border:1px solid transparent;border-radius:var(--lumi-radius-control);cursor:pointer;outline:none}
.aula-dicts__item:hover{background:color-mix(in oklab,var(--lumi-hover-bg) 65%,transparent)}
.aula-dicts__item:focus-visible{border-color:var(--ring)}
.aula-dicts__item[aria-current="true"]{background:var(--lumi-selected-bg);color:var(--lumi-selected-fg)}
.aula-dicts__item[aria-current="true"] .aula-dicts__code{color:color-mix(in oklab,var(--lumi-selected-fg) 70%,transparent)}
.aula-dicts__name{overflow:hidden;font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-normal);text-overflow:ellipsis;white-space:nowrap}
.aula-dicts__code{overflow:hidden;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);text-overflow:ellipsis;white-space:nowrap}
.aula-dicts__rows{margin:0;padding:0;list-style:none}
.aula-dicts__rows[aria-busy="true"]{opacity:.6}
.aula-dicts__row{display:grid;grid-template-columns:20px minmax(0,1fr) auto auto;gap:var(--lumi-space-3);align-items:center;padding:var(--lumi-space-2) var(--lumi-space-5);border-bottom:1px solid var(--border)}
.aula-dicts__row[data-disabled] .aula-dicts__label{opacity:.55}
.aula-dicts__row[data-dragging]{opacity:.4}
.aula-dicts__row[data-drop="before"]{box-shadow:inset 0 2px 0 var(--foreground)}
.aula-dicts__row[data-drop="after"]{box-shadow:inset 0 -2px 0 var(--foreground)}
.aula-dicts__handle{display:grid;place-items:center;width:20px;height:var(--lumi-control-sm);color:var(--muted-foreground);cursor:grab}
.aula-dicts__handle[aria-disabled="true"]{visibility:hidden}
.aula-dicts__main{display:flex;flex-direction:column;align-items:flex-start;gap:2px;min-width:0}
.aula-dicts__label{display:flex;align-items:center;gap:var(--lumi-space-2);max-width:100%;min-width:0}
.aula-dicts__label>span:first-child{min-width:0;max-width:100%}
.aula-dicts__main>.aula-dicts__code{max-width:100%}
.aula-dicts__state{color:var(--muted-foreground);font-size:var(--lumi-fs-caption)}
.aula-dicts__row-actions{display:flex;align-items:center;justify-content:flex-end;gap:2px;min-width:6rem}
.aula-dicts__form{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
.aula-dicts__pair{display:grid;grid-template-columns:repeat(auto-fit,minmax(10rem,1fr));gap:var(--lumi-space-4)}
.aula-dicts__tones{display:flex;align-items:center;gap:var(--lumi-space-3);min-height:var(--lumi-control-md)}
.aula-dicts__swatches{display:flex;flex-wrap:wrap;gap:var(--lumi-space-2)}
.aula-dicts__tone{display:inline-flex;align-items:center;justify-content:center;width:1.5rem;height:1.5rem;padding:0;border:0;border-radius:var(--lumi-radius-full);background:var(--aula-tone);color:var(--background);cursor:pointer}
.aula-dicts__tone:focus-visible{outline:2px solid var(--ring);outline-offset:4px}
.aula-dicts__entry-name{display:inline-flex;align-items:center;gap:var(--lumi-space-2);color:var(--foreground);font-size:var(--lumi-fs-body);font-weight:var(--lumi-font-weight-medium)}
.aula-dicts__dot{flex:none;width:.5rem;height:.5rem;border-radius:var(--lumi-radius-full);background:var(--aula-tone)}
.aula-dicts__tone:disabled{cursor:default}
@media (width < 900px){.aula-dicts{grid-template-columns:minmax(0,1fr);grid-template-rows:none}.aula-dicts__list{max-height:20rem}.aula-dicts__row{padding-inline:var(--lumi-space-4)}}
`

const TONES = ['neutral', 'primary', 'success', 'warning', 'danger', 'info']

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  // Typing in a field takes back what the server said about it.
  function fieldErrorsOf(failure) {
    const fields = {}
    for (const item of failure?.errors ?? []) {
      if (item?.path) fields[item.path] = item.message
    }
    return fields
  }

  return function Dictionaries() {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const can = runtime.lumi.useAccess()
    const toast = runtime.lumi.useToast()
    const refreshDictionary = runtime.lumi.useRefreshDictionary()
    const [dicts, setDicts] = useState([])
    const [meta, setMeta] = useState({ locales: [], tones: TONES })
    const [selected, setSelected] = useState(null)
    const [query, setQuery] = useState('')
    const [items, setItems] = useState([])
    const [detail, setDetail] = useState(null)
    const [loading, setLoading] = useState(true)
    const [fetching, setFetching] = useState(false)
    // Only data that failed to load stays on the page; write results are toasts.
    const [error, setError] = useState('')
    const [busy, setBusy] = useState('')
    const [dialog, setDialog] = useState(null)
    const [fieldErrors, setFieldErrors] = useState({})
    const [drag, setDrag] = useState(null)

    const request = useCallback((url, method = 'GET', payload) => lumi.getDataProvider().custom({ url: 'system/dictionaries' + url, method, payload }), [lumi])
    const path = code => '/' + encodeURIComponent(code)

    const loadList = useCallback(async () => {
      const result = await request('')
      setDicts(result.data ?? [])
      setMeta({ locales: result.raw?.meta?.locales ?? [], tones: result.raw?.meta?.tones ?? TONES })
      return result.data ?? []
    }, [request])

    const loadItems = useCallback(async (code) => {
      if (!code) return
      setFetching(true)
      try {
        const result = await request(path(code) + '/items')
        setItems(result.data ?? [])
        setDetail(result.raw?.meta?.dictionary ?? null)
        setError('')
      }
      catch (failure) {
        setError(failure.message)
      }
      finally {
        setFetching(false)
      }
    }, [request])

    useEffect(() => {
      let active = true
      loadList()
        .then((list) => { if (active) setSelected(current => current ?? list[0]?.code ?? null) })
        .catch((failure) => { if (active) setError(failure.message) })
        .finally(() => { if (active) setLoading(false) })
      return () => { active = false }
    }, [loadList])

    useEffect(() => {
      if (!selected) {
        setItems([])
        setDetail(null)
        return
      }
      loadItems(selected)
    }, [selected, loadItems])

    useEffect(() => {
      const onMutated = () => {
        void loadList().catch(() => {})
        if (selected) void loadItems(selected)
      }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [loadList, loadItems, selected])

    const current = dicts.find(item => item.code === selected)
    const info = detail?.code === selected ? detail : current
    const editable = can('system.dictionary.edit')

    const shown = useMemo(() => {
      const needle = query.trim().toLowerCase()
      return needle ? dicts.filter(item => item.name.toLowerCase().includes(needle) || item.code.includes(needle)) : dicts
    }, [dicts, query])

    // Runs one write at a time, then reloads what it touched and the
    // dictionary's options wherever a page shows them.
    async function run(key, action, success, after) {
      if (busy) return false
      setBusy(key)
      try {
        const result = await action()
        if (success) toast.open({ tone: 'success', message: success })
        setDialog(null)
        await after?.(result)
        return true
      }
      catch (failure) {
        const fields = fieldErrorsOf(failure)
        // A field error with no form open to show it is said in a toast.
        if (dialog && Object.keys(fields).length) setFieldErrors(fields)
        else toast.open({ tone: 'danger', message: failure.message })
        return false
      }
      finally {
        setBusy('')
      }
    }

    const reloadItems = async (code = selected) => {
      await Promise.all([loadList(), loadItems(code)])
      await refreshDictionary(code)
    }

    function submitDictionary() {
      const payload = { code: dialog.code.trim(), translations: dialog.translations, remark: dialog.remark }
      if (dialog.mode === 'create') {
        run('dialog', () => request('', 'POST', payload), t('system.dictionary.created', 'Dictionary added'), async (result) => {
          await loadList()
          setSelected(result.data?.code ?? payload.code)
        })
        return
      }
      run('dialog', () => request(path(dialog.code), 'PUT', payload), t('system.dictionary.saved', 'Dictionary saved'), () => reloadItems(dialog.code))
    }

    function removeDictionary() {
      const code = selected
      run('delete', () => request(path(code), 'DELETE'), t('system.dictionary.deleted', 'Dictionary deleted'), async () => {
        const list = await loadList()
        setSelected(list[0]?.code ?? null)
        await refreshDictionary(code)
      })
    }

    function submitItem() {
      const payload = { value: dialog.value.trim(), translations: dialog.translations, tone: dialog.tone, sort: Number(dialog.sort) || 0, enabled: dialog.enabled }
      const creating = dialog.mode === 'create'
      run('dialog',
        () => creating ? request(path(selected) + '/items', 'POST', payload) : request(path(selected) + '/items/' + encodeURIComponent(dialog.value), 'PUT', payload),
        creating ? t('system.dictionary.itemCreated', 'Entry added') : t('system.dictionary.itemSaved', 'Entry saved'),
        () => reloadItems())
    }

    // The switch saves the entry as it is, with only its availability changed.
    function toggle(item, enabled) {
      const payload = { translations: item.translations, tone: item.tone, sort: item.sort, enabled }
      setItems(previous => previous.map(row => row.value === item.value ? { ...row, enabled } : row))
      run('toggle:' + item.value, () => request(path(selected) + '/items/' + encodeURIComponent(item.value), 'PUT', payload),
        enabled ? t('system.dictionary.enabledDone', '{label} enabled', { label: item.label }) : t('system.dictionary.disabledDone', '{label} disabled', { label: item.label }),
        () => reloadItems()).then((ok) => { if (!ok) loadItems(selected) })
    }

    function resetItem(item) {
      run('reset:' + item.value, () => request(path(selected) + '/items/' + encodeURIComponent(item.value) + '/reset', 'POST', {}), t('system.dictionary.resetDone', 'Default restored'), () => reloadItems())
    }

    function removeItem(item) {
      run('remove:' + item.value, () => request(path(selected) + '/items/' + encodeURIComponent(item.value), 'DELETE'), t('system.dictionary.itemDeleted', 'Entry deleted'), () => reloadItems())
    }

    // Dropping a row stores the whole new order; the list shows it at once.
    function drop(target, position) {
      const from = drag
      setDrag(null)
      if (!from || from === target) return
      const order = items.map(item => item.value).filter(value => value !== from)
      const index = order.indexOf(target) + (position === 'after' ? 1 : 0)
      order.splice(index, 0, from)
      setItems(previous => order.map(value => previous.find(item => item.value === value)))
      run('order', () => request(path(selected) + '/items/order', 'POST', { order }), null, () => reloadItems()).then((ok) => { if (!ok) loadItems(selected) })
    }

    const toneLabel = {
      neutral: t('system.dictionary.tone.neutral', 'Grey'),
      primary: t('system.dictionary.tone.primary', 'Primary'),
      success: t('system.dictionary.tone.success', 'Green'),
      warning: t('system.dictionary.tone.warning', 'Amber'),
      danger: t('system.dictionary.tone.danger', 'Red'),
      info: t('system.dictionary.tone.info', 'Blue'),
    }

    function openDictionary(mode) {
      setFieldErrors({})
      setDialog(mode === 'create'
        ? { kind: 'dictionary', mode, code: '', translations: {}, remark: '' }
        : { kind: 'dictionary', mode, code: info.code, translations: info.translations ?? {}, remark: info.remark ?? '' })
    }

    function openItem(item) {
      setFieldErrors({})
      const next = (items.reduce((most, row) => Math.max(most, row.sort), 0) || 0) + 10
      setDialog(item
        ? { kind: 'item', mode: 'edit', builtin: item.builtin, value: item.value, translations: item.translations ?? {}, defaults: item.default_labels ?? {}, tone: item.tone, sort: item.sort, enabled: item.enabled }
        : { kind: 'item', mode: 'create', builtin: false, value: '', translations: {}, defaults: {}, tone: 'neutral', sort: next, enabled: true })
    }

    const header = h(admin.LumiPageHeader, {
      title: t('system.dictionaries', 'Dictionaries'),
      description: t('system.dictionary.description', 'Options records store by value, such as a source or type'),
      actions: can('system.dictionary.create')
        ? h(ui.LumiButton, { label: t('system.action.create', 'New'), icon: 'plus', disabled: Boolean(busy), onClick: () => openDictionary('create') })
        : null,
    })

    function listItem(item) {
      const open = () => setSelected(item.code)
      return h('div', {
        key: item.code,
        className: 'aula-dicts__item',
        role: 'button',
        tabIndex: 0,
        'aria-current': item.code === selected ? 'true' : undefined,
        onClick: open,
        onKeyDown: (event) => {
          if (event.key !== 'Enter' && event.key !== ' ') return
          event.preventDefault()
          open()
        },
      },
      h('span', { className: 'aula-dicts__name' }, item.name),
      h('span', { className: 'aula-dicts__code' }, item.code))
    }

    function row(item) {
      const draggable = editable && items.length > 1 && !busy
      const actions = []
      if (editable)
        actions.push(h(ui.LumiButton, { key: 'edit', label: t('system.action.edit', 'Edit'), icon: 'edit', appearance: 'ghost', size: 'sm', shape: 'square', disabled: Boolean(busy), onClick: () => openItem(item) }))
      if (editable && item.builtin && item.changed)
        actions.push(h(ui.LumiButton, { key: 'reset', label: t('system.dictionary.reset', 'Restore default'), icon: 'undo', appearance: 'ghost', size: 'sm', shape: 'square', loading: busy === 'reset:' + item.value, disabled: Boolean(busy), onClick: () => resetItem(item) }))
      if (editable && !item.builtin)
        actions.push(h(ui.LumiPopconfirm, {
          key: 'delete',
          title: t('system.dictionary.itemDeleteTitle', 'Delete this entry?'),
          description: t('system.dictionary.itemDeleteNotice', 'Records then show the raw value; disable it to keep the label'),
          confirmText: t('system.action.delete', 'Delete'),
          cancelText: t('system.action.cancel', 'Cancel'),
          onConfirm: () => removeItem(item),
        }, h(ui.LumiButton, { label: t('system.action.delete', 'Delete'), icon: 'delete-02', appearance: 'ghost', size: 'sm', shape: 'square', loading: busy === 'remove:' + item.value, disabled: Boolean(busy) })))
      return h('li', {
        key: item.value,
        className: 'aula-dicts__row',
        'data-disabled': item.enabled ? undefined : '',
        'data-dragging': drag === item.value ? '' : undefined,
        'data-drop': drag && drag !== item.value && item._drop ? item._drop : undefined,
        draggable,
        onDragStart: (event) => {
          if (!draggable) return
          event.dataTransfer.effectAllowed = 'move'
          event.dataTransfer.setData('text/plain', item.value)
          setDrag(item.value)
        },
        onDragEnd: () => { setDrag(null); setItems(previous => previous.map(entry => entry._drop ? { ...entry, _drop: undefined } : entry)) },
        onDragOver: (event) => {
          if (!drag || drag === item.value) return
          event.preventDefault()
          const box = event.currentTarget.getBoundingClientRect()
          const position = event.clientY < box.top + box.height / 2 ? 'before' : 'after'
          if (item._drop !== position) setItems(previous => previous.map(entry => ({ ...entry, _drop: entry.value === item.value ? position : undefined })))
        },
        onDrop: (event) => {
          event.preventDefault()
          drop(item.value, item._drop ?? 'before')
        },
      },
      h('span', { className: 'aula-dicts__handle', 'aria-hidden': true, 'aria-disabled': draggable ? undefined : 'true', title: t('system.dictionary.dragHint', 'Drag to reorder') }, h(ui.LumiIcon, { name: 'drag-drop-vertical', size: 16 })),
      // The label as lists show it, with the stored value beneath.
      h('span', { className: 'aula-dicts__main' },
        h('span', { className: 'aula-dicts__label' },
          // Dot in the item's colour, the name in body text.
          h('span', { className: 'aula-dicts__entry-name' },
            h('span', { className: 'aula-dicts__dot', style: { '--aula-tone': 'var(--lumi-ui-tone-' + item.tone + ')' }, 'aria-hidden': true }),
            item.label),
          item.builtin
            ? h('span', { className: 'aula-dicts__state' }, item.changed ? t('system.dictionary.changed', 'Changed') : t('system.dictionary.builtinItem', 'Built-in'))
            : null),
        h('span', { className: 'aula-dicts__code', title: item.value }, item.value)),
      h(ui.LumiSwitch, {
        value: item.enabled,
        disabled: !editable || Boolean(busy),
        ariaLabel: t('system.dictionary.enable', 'Offer {label}', { label: item.label }),
        onChange: value => toggle(item, Boolean(value)),
      }),
      h('span', { className: 'aula-dicts__row-actions' }, actions))
    }

    function panel() {
      if (!info)
        return h('section', { className: 'aula-dicts__panel' },
          h(admin.LumiEmptyState, dicts.length
            ? { kind: 'empty', title: t('system.dictionary.pick', 'Select a dictionary'), reason: t('system.dictionary.pickHint', 'Choose a dictionary on the left') }
            : { kind: 'empty', title: t('system.dictionary.none', 'No dictionaries yet'), reason: t('system.dictionary.noneHint', 'Add one or install a module that provides one') }))
      return h('section', { className: 'aula-dicts__panel', 'aria-label': info.name },
        h(admin.LumiPanelHeader, {
          title: info.name,
          description: info.remark || undefined,
          actions: h(Fragment, null,
            !info.builtin && editable
              ? h(ui.LumiButton, { label: t('system.action.edit', 'Edit'), icon: 'edit', appearance: 'ghost', disabled: Boolean(busy), onClick: () => openDictionary('edit') })
              : null,
            !info.builtin && can('system.dictionary.delete')
              ? h(ui.LumiPopconfirm, {
                  title: t('system.dictionary.deleteTitle', 'Delete this dictionary?'),
                  description: t('system.dictionary.deleteNotice', 'Its entries are deleted too; records keep their values without labels'),
                  confirmText: t('system.action.delete', 'Delete'),
                  cancelText: t('system.action.cancel', 'Cancel'),
                  onConfirm: removeDictionary,
                }, h(ui.LumiButton, { label: t('system.action.delete', 'Delete'), icon: 'delete-02', appearance: 'ghost', loading: busy === 'delete', disabled: Boolean(busy) }))
              : null,
            editable
              ? h(ui.LumiButton, { label: t('system.dictionary.itemAdd', 'Add'), icon: 'plus', appearance: 'outline', disabled: Boolean(busy), onClick: () => openItem(null) })
              : null),
        }),
        h(ui.LumiScrollArea, { className: 'aula-dicts__body-box', contentClassName: 'aula-dicts__body' },
          error ? h('div', { className: 'pt-4 px-5' }, h(ui.LumiAlert, { tone: 'danger', message: error })) : null,
          items.length
            ? h('ul', { className: 'aula-dicts__rows', 'aria-busy': fetching || busy === 'order' ? 'true' : undefined, 'aria-label': t('system.dictionary.items', 'Entries') }, items.map(row))
            : fetching
              ? h(admin.LumiLoadingState, { label: t('system.dictionary.loadingItems', 'Loading entries') })
              : h(admin.LumiEmptyState, { kind: 'empty', compact: true, title: t('system.dictionary.noItems', 'No entries yet'), reason: t('system.dictionary.noItemsHint', 'Add the options this dictionary offers') })))
    }

    function form() {
      const set = (field, value) => {
        setDialog(previous => ({ ...previous, [field]: value }))
        setFieldErrors(previous => ({ ...previous, [field === 'translations' ? (dialog.kind === 'item' ? 'label' : 'name') : field]: undefined }))
      }
      const creating = dialog.mode === 'create'
      if (dialog.kind === 'dictionary')
        return h(ui.LumiDrawer, {
          id: 'system-dict-drawer',
          open: true,
          size: 'md',
          title: creating ? t('system.dictionary.create', 'New dictionary') : t('system.dictionary.editTitle', 'Edit dictionary'),
          onOpenChange: next => { if (!next && busy !== 'dialog') setDialog(null) },
          footerEnd: [
            h(ui.LumiButton, { key: 'cancel', label: t('system.action.cancel', 'Cancel'), appearance: 'outline', disabled: busy === 'dialog', onClick: () => setDialog(null) }),
            h(ui.LumiButton, { key: 'save', label: t('system.action.save', 'Save'), appearance: 'solid', loading: busy === 'dialog', onClick: submitDictionary }),
          ],
        },
        h('div', { className: 'aula-dicts__form' },
          h(ui.LumiFormField, { label: t('system.dictionary.name', 'Name'), required: true, error: fieldErrors.name },
            h(admin.LumiLocalizedInput, { value: dialog.translations, field: 'name', locales: meta.locales, invalid: Boolean(fieldErrors.name), placeholder: t('system.dictionary.namePlaceholder', 'Customer source'), ariaLabel: t('system.dictionary.name', 'Name'), onChange: value => set('translations', value) })),
          h(ui.LumiFormField, { label: t('system.dictionary.code', 'Code'), required: creating, error: fieldErrors.code, help: creating ? t('system.dictionary.codeHelp', 'Cannot be changed later') : undefined },
            h(ui.LumiInput, { value: dialog.code, disabled: !creating, placeholder: 'crm.customer_source', ariaLabel: t('system.dictionary.code', 'Code'), onChange: value => set('code', value) })),
          h(ui.LumiFormField, { label: t('system.dictionary.remark', 'Note'), error: fieldErrors.remark },
            h(ui.LumiTextarea, { value: dialog.remark, rows: 3, placeholder: t('system.dictionary.remarkPlaceholder', 'Where it is used'), ariaLabel: t('system.dictionary.remark', 'Note'), onChange: value => set('remark', value) }))))

      return h(ui.LumiDialog, {
        open: true,
        size: 'md',
        title: creating ? t('system.dictionary.itemCreate', 'New entry') : t('system.dictionary.itemEditTitle', 'Edit entry'),
        confirmText: t('system.action.save', 'Save'),
        cancelText: t('system.action.cancel', 'Cancel'),
        loading: busy === 'dialog',
        onConfirm: submitItem,
        onCancel: () => setDialog(null),
      },
      h('div', { className: 'aula-dicts__form' },
        // One field for every language: the interface language in place,
        // the others behind the translation button.
        h(ui.LumiFormField, {
          label: t('system.dictionary.label', 'Label'),
          required: !dialog.builtin,
          error: fieldErrors.label,
        }, h(admin.LumiLocalizedInput, { value: dialog.translations, field: 'label', locales: meta.locales, placeholders: dialog.defaults, invalid: Boolean(fieldErrors.label), ariaLabel: t('system.dictionary.label', 'Label'), onChange: value => set('translations', value) })),
        h(ui.LumiFormField, { label: t('system.dictionary.value', 'Value'), required: creating, error: fieldErrors.value, help: creating ? t('system.dictionary.valueHelp', 'Cannot be changed later') : undefined },
          h(ui.LumiInput, { value: dialog.value, disabled: !creating, placeholder: 'online', ariaLabel: t('system.dictionary.value', 'Value'), onChange: value => set('value', value) })),
        h(ui.LumiFormField, { label: t('system.dictionary.tone', 'Colour'), error: fieldErrors.tone },
          // Swatches like ColorSwatches: one dot per tone, the chosen one checked
          // by its tick alone; each names itself in its tooltip.
          h('div', { className: 'aula-dicts__tones' },
            h('div', { className: 'aula-dicts__swatches', role: 'radiogroup', 'aria-label': t('system.dictionary.tone', 'Colour') },
              meta.tones.map(tone => h('button', {
                key: tone,
                type: 'button',
                role: 'radio',
                className: 'aula-dicts__tone',
                style: { '--aula-tone': 'var(--lumi-ui-tone-' + tone + ')' },
                'aria-checked': dialog.tone === tone ? 'true' : 'false',
                'aria-label': toneLabel[tone] ?? tone,
                title: toneLabel[tone] ?? tone,
                onClick: () => set('tone', tone),
              }, dialog.tone === tone ? h(ui.LumiIcon, { name: 'check', size: 14 }) : null))))),
        h('div', { className: 'aula-dicts__pair' },
          h(ui.LumiFormField, { label: t('system.field.sort', 'Sort') },
            h(ui.LumiNumberInput, { value: dialog.sort, step: 10, ariaLabel: t('system.field.sort', 'Sort'), onChange: value => set('sort', value ?? 0) })),
          h(ui.LumiFormField, { widget: 'Switch', label: t('system.dictionary.enabled', 'Offered'), value: dialog.enabled, onChange: value => set('enabled', Boolean(value)) }))))
    }

    return h(admin.LumiPage, { stack: true, fill: true, state: loading ? { kind: 'loading', label: t('system.dictionary.loading', 'Loading dictionaries') } : undefined, ariaLabel: t('system.dictionaries', 'Dictionaries') },
      h('style', { href: 'aula-dictionaries', precedence: 'default' }, STYLE),
      header,
      h('div', { className: 'aula-dicts' },
        h('section', { className: 'aula-dicts__panel', 'aria-label': t('system.dictionaries', 'Dictionaries') },
          h('div', { className: 'aula-dicts__search' },
            h(ui.LumiInput, { type: 'search', value: query, clearable: true, placeholder: t('system.dictionary.search', 'Search name or code'), ariaLabel: t('system.dictionary.search', 'Search name or code'), onChange: setQuery })),
          h(ui.LumiScrollArea, { className: 'aula-dicts__list-box', contentClassName: 'aula-dicts__list' },
            shown.length
              ? shown.map(listItem)
              : h(admin.LumiEmptyState, { kind: 'empty', compact: true, title: query ? t('system.dictionary.noMatch', 'No dictionaries match') : t('system.dictionary.none', 'No dictionaries yet'), reason: query ? t('system.dictionary.noMatchHint', 'Try another name or code') : t('system.dictionary.noneHint', 'Add one or install a module that provides one'), nextStep: '' }))),
        panel()),
      dialog ? form() : null)
  }
}
