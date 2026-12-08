// Languages: the languages on the left, the selected language's texts on the
// right. Module locale files stay the base; a text entered here is stored and
// layered over them, and a language added here exists only as such texts.
// Built from Lumi components; the layout rules below use Lumi's theme tokens.
const STYLE = `
.aula-languages{display:grid;grid-template-columns:minmax(16.25rem,20rem) minmax(0,1fr);grid-template-rows:minmax(0,1fr);gap:var(--lumi-space-4);align-items:stretch}
.aula-languages__panel{display:flex;flex-direction:column;min-width:0;min-height:0;overflow:hidden;border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card)}
.aula-languages__list{align-self:start;max-height:100%}
.aula-languages__list-box,.aula-languages__rows-box{flex:1;min-height:0}
.aula-languages__list-box{padding:var(--lumi-space-3)}
.aula-languages__list-body{display:flex;flex-direction:column;gap:var(--lumi-space-1)}
.aula-languages__item{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:var(--lumi-space-2) var(--lumi-space-3);align-items:center;padding:var(--lumi-space-2) var(--lumi-control-px-md);border:1px solid transparent;border-radius:var(--lumi-radius-control);cursor:pointer;outline:none}
.aula-languages__item:hover{background:color-mix(in oklab,var(--lumi-hover-bg) 65%,transparent)}
.aula-languages__item:focus-visible{border-color:var(--ring)}
.aula-languages__item[aria-current="true"]{background:var(--lumi-selected-bg);color:var(--lumi-selected-fg)}
.aula-languages__item[aria-current="true"] :is(.aula-languages__code,.aula-languages__progress){color:color-mix(in oklab,var(--lumi-selected-fg) 70%,transparent)}
.aula-languages__item[aria-current="true"] .aula-languages__bar>span{background:var(--lumi-selected-fg)}
.aula-languages__item[data-disabled] .aula-languages__name{color:var(--muted-foreground)}
.aula-languages__name{display:flex;align-items:center;gap:var(--lumi-space-2);min-width:0;font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-normal)}
.aula-languages__name>span:first-child{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-languages__code{color:var(--muted-foreground);font-size:var(--lumi-fs-caption);font-weight:var(--lumi-font-weight-normal)}
.aula-languages__progress{grid-column:1 / -1;display:flex;align-items:center;gap:var(--lumi-space-2);color:var(--muted-foreground);font-size:var(--lumi-fs-caption);font-variant-numeric:tabular-nums}
.aula-languages__bar{flex:1;height:3px;overflow:hidden;border-radius:var(--lumi-radius-full);background:var(--border)}
.aula-languages__bar>span{display:block;height:100%;border-radius:inherit;background:var(--foreground)}
.aula-languages__toolbar{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap;padding:var(--lumi-space-3) var(--lumi-space-5);border-bottom:1px solid var(--border)}
.aula-languages__search{flex:1 1 12.5rem;min-width:10rem;max-width:20rem}
.aula-languages__module{flex:0 1 11.25rem;min-width:8.75rem}
.aula-languages__spacer{flex:1}
.aula-languages__file{display:none}
.aula-languages__messages{display:flex;flex-direction:column;gap:var(--lumi-space-2);padding:var(--lumi-space-3) var(--lumi-space-5) 0}
.aula-languages__rows{margin:0;padding:0;list-style:none}
.aula-languages__panel>:not(.aula-languages__rows-box,.aula-languages__list-box){flex:none}
.aula-languages__rows[aria-busy="true"]{opacity:.6}
.aula-languages__row{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);gap:var(--lumi-space-4);align-items:start;padding:var(--lumi-space-3) var(--lumi-space-5)}
.aula-languages__row+.aula-languages__row{border-top:1px solid var(--border)}
.aula-languages__source{min-width:0}
.aula-languages__source p{margin:0;font-size:var(--lumi-fs-label);line-height:var(--lumi-leading-body);overflow-wrap:anywhere;white-space:pre-wrap}
.aula-languages__source code{display:block;margin-top:2px;color:var(--muted-foreground);font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption);line-height:var(--lumi-leading-body);overflow-wrap:anywhere}
.aula-languages__edit{display:flex;flex-direction:column;gap:var(--lumi-space-1);min-width:0}
.aula-languages__field{display:flex;align-items:flex-start;gap:var(--lumi-space-2)}
.aula-languages__field>div:first-child{flex:1;min-width:0}
.aula-languages__field textarea{min-height:var(--lumi-control-md);padding-block:calc((var(--lumi-control-md) - 1lh - 2px) / 2);font-size:var(--lumi-fs-control)}
.aula-languages__state{display:flex;align-items:center;gap:var(--lumi-space-2);min-height:1.25rem;color:var(--muted-foreground);font-size:var(--lumi-fs-caption)}
.aula-languages__state[data-tone="danger"]{color:var(--lumi-text-danger)}
.aula-languages__foot{display:flex;justify-content:flex-end;padding:var(--lumi-space-3) var(--lumi-space-5);border-top:1px solid var(--border)}
.aula-languages__dialog{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
@media (width < 900px){.aula-languages{grid-template-columns:minmax(0,1fr);grid-template-rows:none}.aula-languages__list{max-height:20rem}.aula-languages__row{grid-template-columns:minmax(0,1fr);gap:var(--lumi-space-2)}}
`

const PAGE_SIZES = [20, 50, 100]
// The server refuses a larger language pack.
const MAX_PACK = 2 * 1024 * 1024

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  // Refreshing the shell's language switcher after a write reloads this page,
  // module included. What to select and say afterwards waits in session storage.
  const RESUME = 'aula.system.languages.resume'
  const resume = {
    set(value) {
      try { sessionStorage.setItem(RESUME, JSON.stringify({ ...value, at: Date.now() })) }
      catch {}
    },
    // Only a note left moments ago belongs to the reload in progress.
    take() {
      try {
        const value = JSON.parse(sessionStorage.getItem(RESUME) ?? 'null')
        sessionStorage.removeItem(RESUME)
        return value && Date.now() - value.at < 15000 ? value : null
      }
      catch {
        return null
      }
    },
  }

  function fieldErrorsOf(failure) {
    const fields = {}
    for (const item of failure?.errors ?? []) {
      if (item?.path) fields[item.path] = item.message
    }
    return fields
  }

  // What the field holds: the entered text, or nothing while the module's
  // text is in effect.
  const entered = row => row.overridden ? row.value : ''

  // One key: the English text, and the selected language's text edited in
  // place. Leaving the field or pressing Enter saves it.
  function Row({ row, english, editable, saving, error, labels, onSave }) {
    const [text, setText] = useState(entered(row))
    useEffect(() => { setText(entered(row)) }, [row.value, row.overridden])

    function commit() {
      if (!saving && text !== entered(row)) onSave(row, text)
    }

    function keyDown(event) {
      // Enter confirms a candidate while an input method is composing.
      if (event.nativeEvent?.isComposing || event.keyCode === 229) return
      if (event.key === 'Enter' && !event.shiftKey) {
        event.preventDefault()
        event.target.blur?.()
      }
      else if (event.key === 'Escape' && text !== entered(row)) {
        event.stopPropagation()
        setText(entered(row))
      }
    }

    return h('li', { className: 'aula-languages__row' },
      h('div', { className: 'aula-languages__source' },
        h('p', null, row.source),
        h('code', null, row.key)),
      h('div', { className: 'aula-languages__edit' },
        h('div', { className: 'aula-languages__field' },
          h('div', { onBlur: commit, onKeyDown: keyDown },
            h(ui.LumiTextarea, {
              value: text,
              rows: 1,
              autoResize: true,
              disabled: !editable,
              invalid: Boolean(error),
              placeholder: row.default || (english ? '' : labels.untranslated),
              ariaLabel: labels.field + ' ' + row.key,
              onChange: setText,
            })),
          row.overridden && editable
            ? h(ui.LumiButton, { label: labels.restore, icon: 'undo', appearance: 'ghost', shape: 'square', loading: saving, disabled: saving, onClick: () => onSave(row, '') })
            : null),
        error || saving || row.overridden
          ? h('div', { className: 'aula-languages__state', 'data-tone': error ? 'danger' : undefined, role: error ? 'alert' : undefined },
              error
                ? h('span', null, error)
                : saving
                  ? h('span', null, labels.saving)
                  : h(ui.LumiBadge, { label: labels.changed, tone: 'info', appearance: 'soft' }))
          : null))
  }

  return function Languages() {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const can = runtime.lumi.useAccess()
    const toast = runtime.lumi.useToast()
    const [languages, setLanguages] = useState([])
    const [selected, setSelected] = useState(null)
    const [loading, setLoading] = useState(true)
    const [busy, setBusy] = useState('')
    // Only data that failed to load stays on the page; write results are toasts.
    const [error, setError] = useState('')
    const [dialog, setDialog] = useState(null)
    const [fieldErrors, setFieldErrors] = useState({})
    const [filters, setFilters] = useState({ q: '', module: '', status: 'all' })
    const [search, setSearch] = useState('')
    const [paging, setPaging] = useState({ page: 1, pageSize: 50 })
    const [table, setTable] = useState({ rows: [], total: 0, modules: [] })
    const [fetching, setFetching] = useState(false)
    const [saving, setSaving] = useState({})
    const [rowErrors, setRowErrors] = useState({})
    const latest = useRef(0)
    const file = useRef(null)

    const request = useCallback((url, method = 'GET', payload, query) => lumi.getDataProvider().custom({ url: 'system/' + url, method, payload, query }), [lumi])

    const loadLanguages = useCallback(async () => {
      const result = await request('languages')
      setLanguages(result.data ?? [])
      return result.data ?? []
    }, [request])

    useEffect(() => {
      let active = true
      loadLanguages()
        .then((items) => {
          if (!active) return
          const pending = resume.take()
          const code = items.some(item => item.code === pending?.code) ? pending.code : items[0]?.code ?? null
          if (pending?.filters) {
            setFilters(pending.filters)
            setSearch(pending.filters.q ?? '')
          }
          if (pending?.paging) setPaging(pending.paging)
          setSelected(code)
        })
        .catch(failure => { if (active) setError(failure.message) })
        .finally(() => { if (active) setLoading(false) })
      return () => { active = false }
    }, [loadLanguages])

    const current = languages.find(item => item.code === selected)
    const readable = can('system.translation.list')

    // Only the answer to the latest question is shown.
    const loadRows = useCallback(async () => {
      if (!selected || !readable) return
      const ticket = ++latest.current
      setFetching(true)
      try {
        const query = { locale: selected, status: filters.status, page: paging.page, pageSize: paging.pageSize }
        if (filters.q) query.q = filters.q
        if (filters.module) query.module = filters.module
        const result = await request('translations', 'GET', undefined, query)
        if (ticket !== latest.current) return
        const meta = result.raw?.meta ?? {}
        setTable({ rows: result.data ?? [], total: meta.total ?? 0, modules: meta.modules ?? [] })
        setRowErrors({})
      }
      catch (failure) {
        if (ticket === latest.current) setError(failure.message)
      }
      finally {
        if (ticket === latest.current) setFetching(false)
      }
    }, [request, selected, readable, filters, paging])

    useEffect(() => { loadRows() }, [loadRows])
    useEffect(() => {
      const onMutated = () => { void loadRows() }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [loadRows])

    // Typing searches after a pause rather than on every key.
    useEffect(() => {
      if (search === filters.q) return undefined
      const timer = setTimeout(() => {
        setFilters(previous => ({ ...previous, q: search }))
        setPaging(previous => ({ ...previous, page: 1 }))
      }, 300)
      return () => clearTimeout(timer)
    }, [search, filters.q])

    function filter(name, value) {
      setFilters(previous => ({ ...previous, [name]: value }))
      setPaging(previous => ({ ...previous, page: 1 }))
    }

    function select(code) {
      if (code === selected) return
      setSelected(code)
      setPaging(previous => ({ ...previous, page: 1 }))
      setTable(previous => ({ ...previous, rows: [], total: 0 }))
      setError('')
    }

    // Runs one write to the languages at a time, then reloads them and the
    // shell's language switcher. `after` returns what to select and say.
    async function run(key, action, after) {
      if (busy) return
      setBusy(key)
      setError('')
      setFieldErrors({})
      try {
        const result = await action()
        const items = await loadLanguages()
        const next = after?.(result) ?? {}
        const code = items.some(item => item.code === next.code) ? next.code : items[0]?.code ?? null
        setSelected(code)
        if (next.notice) toast.open({ tone: 'success', message: next.notice })
        setDialog(null)
        // A language just added opens on all of its texts.
        const view = next.unfiltered ? { filters: { q: '', module: '', status: 'all' }, paging: { ...paging, page: 1 } } : { filters, paging }
        if (next.unfiltered) {
          setFilters(view.filters)
          setSearch('')
          setPaging(view.paging)
        }
        // The toast outlives a remount, so only the view is carried over.
        resume.set({ code, ...view })
        await window.LumiAdmin?.current?.refresh?.()
      }
      catch (failure) {
        const fields = fieldErrorsOf(failure)
        // A field error with no form open to show it is said in a toast.
        if (dialog && Object.keys(fields).length) setFieldErrors(fields)
        else toast.open({ tone: 'danger', message: failure.message })
      }
      finally {
        setBusy('')
      }
    }

    function submitDialog() {
      const name = dialog.name.trim()
      if (dialog.mode === 'create') {
        run('dialog', () => request('languages', 'POST', { code: dialog.code.trim(), name }),
          result => ({ code: result.data?.code, unfiltered: true, notice: t('system.language.added', 'Language added') }))
        return
      }
      run('dialog', () => request('languages/' + encodeURIComponent(dialog.code), 'PUT', { name }),
        () => ({ code: dialog.code, notice: t('system.language.renamed', 'Language renamed') }))
    }

    function toggle(item, enabled) {
      run('toggle:' + item.code, () => request('languages/' + encodeURIComponent(item.code), 'PUT', { enabled }),
        () => ({ code: selected, notice: enabled ? t('system.language.enabledDone', '{name} enabled', { name: item.name }) : t('system.language.disabledDone', '{name} disabled', { name: item.name }) }))
    }

    function remove() {
      run('delete', () => request('languages/' + encodeURIComponent(current.code), 'DELETE'),
        () => ({ code: null, notice: t('system.language.deleted', 'Language deleted') }))
    }

    // Saves one text. Rows save independently, each showing its own state.
    async function saveRow(row, value) {
      const locale = selected
      setSaving(previous => ({ ...previous, [row.key]: true }))
      setRowErrors(previous => ({ ...previous, [row.key]: undefined }))
      try {
        const result = await request('translations', 'PUT', { locale, key: row.key, value })
        if (result.data) setTable(previous => ({ ...previous, rows: previous.rows.map(item => item.key === row.key ? result.data : item) }))
        await loadLanguages()
      }
      catch (failure) {
        setRowErrors(previous => ({ ...previous, [row.key]: failure.errors?.[0]?.message ?? failure.message }))
      }
      finally {
        setSaving(previous => ({ ...previous, [row.key]: false }))
      }
    }

    // One import or export at a time; neither changes the language list's shape.
    async function transfer(key, action) {
      if (busy) return
      setBusy(key)
      setError('')
      try {
        await action()
      }
      catch (failure) {
        toast.open({ tone: 'danger', message: failure.errors?.[0]?.message ?? failure.message })
      }
      finally {
        setBusy('')
      }
    }

    function download(missing) {
      transfer(missing ? 'exportMissing' : 'export', async () => {
        const result = await request('languages/' + encodeURIComponent(selected) + '/export', 'GET', undefined, missing ? { missing: 1 } : undefined)
        const pack = result.raw ?? {}
        if (missing && !Object.keys(pack).length) {
          toast.open({ tone: 'info', message: t('system.language.exportNone', 'Every text is translated; there is nothing to export') })
          return
        }
        const link = document.createElement('a')
        link.href = URL.createObjectURL(new Blob([JSON.stringify(pack, null, 2) + '\n'], { type: 'application/json' }))
        link.download = selected + (missing ? '.missing' : '') + '.json'
        link.click()
        URL.revokeObjectURL(link.href)
      })
    }

    function upload(event) {
      const picked = event.target.files?.[0]
      // The same file can be chosen again after a correction.
      event.target.value = ''
      if (!picked) return
      transfer('import', async () => {
        if (picked.size > MAX_PACK) throw new Error(t('system.language.error.packLarge', 'The language pack is larger than 2 MiB'))
        let pack
        try { pack = JSON.parse(await picked.text()) }
        catch { pack = null }
        if (!pack || typeof pack !== 'object' || Array.isArray(pack) || Object.values(pack).some(value => typeof value !== 'string'))
          throw new Error(t('system.language.error.pack', 'A language pack is a JSON object of keys and texts'))
        const result = await request('languages/' + encodeURIComponent(selected) + '/import', 'POST', pack)
        const counts = result.data ?? {}
        toast.open({ tone: 'success', message: t('system.language.imported', '{imported} texts imported, {unchanged} unchanged, {unknown} unknown keys skipped', { imported: counts.imported ?? 0, unchanged: counts.unchanged ?? 0, unknown: counts.unknown ?? 0 }) })
        await Promise.all([loadLanguages(), loadRows()])
      })
    }

    const header = h(admin.LumiPageHeader, {
      title: t('system.languages', 'Languages'),
      description: t('system.language.description', 'Add languages and change any text'),
      actions: can('system.language.create')
        ? h(ui.LumiButton, { label: t('system.language.add', 'Add language'), icon: 'plus', disabled: Boolean(busy), onClick: () => { setFieldErrors({}); setDialog({ mode: 'create', code: '', name: '' }) } })
        : null,
    })

    function item(language) {
      const percent = language.total ? Math.round(language.translated / language.total * 100) : 0
      const open = () => select(language.code)
      return h('div', {
        key: language.code,
        className: 'aula-languages__item',
        role: 'button',
        tabIndex: 0,
        'aria-current': language.code === selected ? 'true' : undefined,
        'data-disabled': language.enabled ? undefined : '',
        onClick: open,
        onKeyDown: (event) => {
          if (event.target !== event.currentTarget || (event.key !== 'Enter' && event.key !== ' ')) return
          event.preventDefault()
          open()
        },
      },
      h('div', { className: 'aula-languages__name' },
        h('span', null, language.name),
        h('span', { className: 'aula-languages__code' }, language.code)),
      // The switch acts on its own; a click on it does not select the language.
      h('span', { onClick: event => event.stopPropagation(), onKeyDown: event => event.stopPropagation() },
        h(ui.LumiSwitch, {
          value: language.enabled,
          disabled: language.fallback || Boolean(busy) || !can('system.language.edit'),
          ariaLabel: t('system.language.enable', 'Offer {name}', { name: language.name }),
          onChange: value => toggle(language, Boolean(value)),
        })),
      h('div', { className: 'aula-languages__progress' },
        h('span', { className: 'aula-languages__bar', role: 'progressbar', 'aria-valuemin': 0, 'aria-valuemax': 100, 'aria-valuenow': percent, 'aria-label': t('system.language.progress', 'Translated') },
          h('span', { style: { width: percent + '%' } })),
        h('span', null, language.translated + ' / ' + language.total)))
    }

    function detail() {
      const editable = can('system.translation.edit')
      const labels = {
        field: t('system.language.text', 'Text'),
        untranslated: t('system.language.untranslated', 'Not translated; English is shown'),
        restore: t('system.language.restore', 'Restore default'),
        saving: t('system.language.saving', 'Saving…'),
        changed: t('system.language.changed', 'Changed'),
      }
      const filtered = Boolean(filters.q || filters.module || filters.status !== 'all')
      return h('section', { className: 'aula-languages__panel', 'aria-label': current.name },
        h(admin.LumiPanelHeader, {
          title: current.name,
          description: t('system.language.summary', '{translated} of {total} translated · {overridden} changed', { translated: current.translated, total: current.total, overridden: current.overridden }),
          actions: h(Fragment, null,
            can('system.language.edit')
              ? h(ui.LumiButton, { label: t('system.language.rename', 'Rename'), icon: 'edit', appearance: 'ghost', disabled: Boolean(busy), onClick: () => { setFieldErrors({}); setDialog({ mode: 'rename', code: current.code, name: current.name === current.default_name ? '' : current.name, defaultName: current.default_name }) } })
              : null,
            current.deletable && can('system.language.delete')
              ? h(ui.LumiPopconfirm, {
                  title: t('system.language.deleteTitle', 'Delete this language?'),
                  description: t('system.language.deleteNotice', 'Its texts are deleted too'),
                  confirmText: t('system.action.delete', 'Delete'),
                  cancelText: t('system.action.cancel', 'Cancel'),
                  onConfirm: remove,
                }, h(ui.LumiButton, { label: t('system.action.delete', 'Delete'), icon: 'delete-02', appearance: 'ghost', loading: busy === 'delete', disabled: Boolean(busy) }))
              : null),
        }),
        readable
          ? h('div', { className: 'aula-languages__toolbar' },
              h('div', { className: 'aula-languages__search' },
                h(ui.LumiInput, { value: search, clearable: true, placeholder: t('system.language.search', 'Search keys and texts'), ariaLabel: t('system.language.search', 'Search keys and texts'), onChange: setSearch })),
              h('div', { className: 'aula-languages__module' },
                h(ui.LumiSelect, { value: filters.module || null, options: table.modules, clearable: true, placeholder: t('system.language.allModules', 'All modules'), ariaLabel: t('system.language.module', 'Module'), onChange: value => filter('module', value ?? '') })),
              h(admin.LumiSegmented, {
                ariaLabel: t('system.language.status', 'Status'),
                value: filters.status,
                options: [
                  { value: 'all', label: t('system.language.statusAll', 'All') },
                  { value: 'missing', label: t('system.language.statusMissing', 'Missing') },
                  { value: 'overridden', label: t('system.language.statusChanged', 'Changed') },
                ],
                onChange: value => filter('status', value),
              }),
              h('span', { className: 'aula-languages__spacer' }),
              can('system.language.import')
                ? h(Fragment, null,
                    h('input', { ref: file, className: 'aula-languages__file', type: 'file', accept: '.json,application/json', tabIndex: -1, 'aria-hidden': true, onChange: upload }),
                    h(ui.LumiButton, { label: t('system.language.import', 'Import'), icon: 'upload', appearance: 'outline', loading: busy === 'import', disabled: Boolean(busy), onClick: () => file.current?.click() }))
                : null,
              can('system.language.export')
                ? h(Fragment, null,
                    h(ui.LumiButton, { label: t('system.language.export', 'Export'), icon: 'download', appearance: 'outline', loading: busy === 'export', disabled: Boolean(busy), onClick: () => download(false) }),
                    current.fallback
                      ? null
                      : h(ui.LumiButton, { label: t('system.language.exportMissing', 'Export missing'), appearance: 'ghost', loading: busy === 'exportMissing', disabled: Boolean(busy), onClick: () => download(true) }))
                : null)
          : null,
        error
          ? h('div', { className: 'aula-languages__messages' }, h(ui.LumiAlert, { tone: 'danger', message: error }))
          : null,
        !readable
          ? h(admin.LumiEmptyState, {
              kind: 'empty',
              title: t('system.language.noAccess', 'Texts are not available'),
              reason: t('system.language.noAccessHint', 'Viewing translations needs its own permission'),
            })
          : table.rows.length
            ? h(ui.LumiScrollArea, { className: 'aula-languages__rows-box', viewportAs: 'ul', contentClassName: 'aula-languages__rows', viewportProps: { 'aria-busy': fetching ? 'true' : undefined } },
                table.rows.map(row => h(Row, {
                  key: current.code + ':' + row.key,
                  row,
                  english: current.fallback,
                  editable,
                  saving: Boolean(saving[row.key]),
                  error: rowErrors[row.key],
                  labels,
                  onSave: saveRow,
                })))
            : fetching
              ? h(admin.LumiEmptyState, { kind: 'empty', compact: true, title: t('system.language.loadingRows', 'Loading texts'), reason: t('system.language.loadingRowsHint', 'Please wait') })
              : h(admin.LumiEmptyState, filtered
                  ? { kind: 'empty', title: t('system.language.noMatch', 'No texts match'), reason: t('system.language.noMatchHint', 'Change the search or filters') }
                  : { kind: 'empty', title: t('system.language.noRows', 'No texts yet'), reason: t('system.language.noRowsHint', 'Texts appear once modules define them') }),
        readable && table.total > 0
          ? h('footer', { className: 'aula-languages__foot' },
              h(ui.LumiPagination, {
                page: paging.page,
                pageSize: paging.pageSize,
                total: table.total,
                pageSizeOptions: PAGE_SIZES,
                showTotal: true,
                ariaLabel: t('system.language.pages', 'Pages of texts'),
                onPageChange: page => setPaging(previous => ({ ...previous, page })),
                onPageSizeChange: pageSize => setPaging({ page: 1, pageSize }),
              }))
          : null)
    }

    function form() {
      const creating = dialog.mode === 'create'
      // Typing in a field takes back what the server said about it.
      const set = (field, value) => {
        setDialog(previous => ({ ...previous, [field]: value }))
        setFieldErrors(previous => ({ ...previous, [field]: undefined }))
      }
      return h(ui.LumiDialog, {
        open: true,
        size: 'sm',
        title: creating ? t('system.language.addTitle', 'Add language') : t('system.language.renameTitle', 'Rename language'),
        confirmText: creating ? t('system.language.add', 'Add language') : t('system.action.save', 'Save'),
        cancelText: t('system.action.cancel', 'Cancel'),
        loading: busy === 'dialog',
        onConfirm: submitDialog,
        onCancel: () => setDialog(null),
      },
      h('div', { className: 'aula-languages__dialog' },
        h(ui.LumiFormField, { label: t('system.language.code', 'Code'), required: creating, error: fieldErrors.code, help: creating ? t('system.language.codeHelp', 'e.g. fr, fr-FR or zh-Hant') : undefined },
          h(ui.LumiInput, { value: dialog.code, disabled: !creating, placeholder: 'fr-FR', ariaLabel: t('system.language.code', 'Code'), onChange: value => set('code', value) })),
        h(ui.LumiFormField, { label: t('system.language.name', 'Name'), required: creating || !dialog.defaultName, error: fieldErrors.name, help: t('system.language.nameHelp', 'Shown in the language switcher, usually in the language itself') },
          h(ui.LumiInput, { value: dialog.name, clearable: true, placeholder: dialog.defaultName || 'Français', ariaLabel: t('system.language.name', 'Name'), onChange: value => set('name', value) }))))
    }

    return h(admin.LumiPage, { stack: true, fill: true, state: loading ? { kind: 'loading', label: t('system.language.loading', 'Loading languages') } : undefined, ariaLabel: t('system.languages', 'Languages') },
      h('style', { href: 'aula-languages', precedence: 'default' }, STYLE),
      header,
      // The dialog comes before the panels: a filled page stretches its last child.
      dialog ? form() : null,
      h('div', { className: 'aula-languages' },
        h('section', { className: 'aula-languages__panel aula-languages__list', 'aria-label': t('system.languages', 'Languages') },
          h(ui.LumiScrollArea, { className: 'aula-languages__list-box', contentClassName: 'aula-languages__list-body' }, languages.map(item))),
        current
          ? detail()
          : h('section', { className: 'aula-languages__panel' },
              error ? h('div', { className: 'aula-languages__messages' }, h(ui.LumiAlert, { tone: 'danger', message: error })) : null,
              h(admin.LumiEmptyState, {
                kind: 'empty',
                title: t('system.language.pick', 'Select a language'),
                reason: t('system.language.pickHint', 'Choose a language on the left'),
              }))))
  }
}
