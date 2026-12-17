// Menus: the stored navigation tree on the left, the selected menu's form on
// the right. Pages and their permissions stay in code; a page menu only picks
// a registered page, so nothing here asks for a frontend path. Built from Lumi
// components; the layout rules below use Lumi's theme tokens.
const STYLE = `
.aula-menus{display:grid;grid-template-columns:minmax(17.5rem,21.25rem) minmax(0,1fr);grid-template-rows:minmax(0,1fr);gap:var(--lumi-space-4);align-items:stretch}
.aula-menus__panel{display:flex;flex-direction:column;min-width:0;min-height:0;overflow:hidden;border:1px solid var(--lumi-card-border,var(--border));border-radius:var(--lumi-radius-panel);background:var(--card)}
.aula-menus__search{flex:none;padding:var(--lumi-space-3);border-bottom:1px solid var(--border)}
/* A scroll box carries the padding; its scrolling element takes it over. */
.aula-menus__tree-box,.aula-menus__body-box{flex:1;min-height:0}
.aula-menus__tree-box{padding:var(--lumi-space-3)}
.aula-menus__body-box{padding:var(--lumi-space-5)}
.aula-menus__body{display:flex;flex-direction:column;gap:var(--lumi-space-5);padding:var(--lumi-space-5)}

.aula-menus__row{display:grid;grid-template-columns:repeat(auto-fit,minmax(13.75rem,1fr));gap:var(--lumi-space-4)}
.aula-menus__section{display:flex;flex-direction:column;gap:var(--lumi-space-3)}
.aula-menus__label{margin:0;color:var(--muted-foreground);font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-normal)}
.aula-menus__actions{margin:0;padding:0;list-style:none;border:0;border-radius:var(--lumi-radius-panel);background:var(--lumi-surface-subtle)}
.aula-menus__actions li{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);padding:var(--lumi-space-2) var(--lumi-space-3);font-size:var(--lumi-fs-label)}
.aula-menus__actions li+li{border-top:1px solid var(--border)}
.aula-menus__actions code{color:var(--muted-foreground);font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption);line-height:var(--lumi-leading-body)}
.aula-menus__hint{margin:0;color:var(--muted-foreground);font-size:var(--lumi-fs-label);line-height:var(--lumi-leading-body)}
.aula-menus__foot{flex:none;display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2);flex-wrap:wrap;padding:var(--lumi-space-3) var(--lumi-space-5);border-top:1px solid var(--border)}
.aula-menus__foot>div{display:flex;align-items:center;gap:var(--lumi-space-2)}
@media (width < 900px){.aula-menus{grid-template-columns:minmax(0,1fr);grid-template-rows:none}.aula-menus__tree{max-height:22rem}}
`

const KIND_ICONS = { group: 'folder-01', route: 'file-02', link: 'link-square-02', iframe: 'browser' }
const ROOT = 'root'

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  // Refreshing the shell's navigation after a write reloads this page, module
  // included. What to select and say afterwards waits in session storage.
  const RESUME = 'aula.system.menus.resume'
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

  // Every menu at any depth, with the groups above it.
  function flatten(nodes, trail = [], result = []) {
    for (const node of nodes) {
      result.push({ node, trail })
      flatten(node.children ?? [], [...trail, node], result)
    }
    return result
  }

  function collectGroupIds(nodes, result = []) {
    for (const node of nodes) {
      if (node.children?.length) {
        result.push(String(node.id))
        collectGroupIds(node.children, result)
      }
    }
    return result
  }

  function moveTreeNode(nodes, id, parentId, beforeId) {
    let detached = null
    const detach = (list) => {
      const out = []
      for (const node of list) {
        if (node.id === id) {
          detached = { ...node, parent_id: parentId }
          continue
        }
        const children = node.children?.length ? detach(node.children) : node.children
        out.push(children === node.children ? node : { ...node, children })
      }
      return out
    }
    const pruned = detach(nodes)
    if (!detached) return nodes
    if (parentId && flatten([detached]).some(entry => entry.node.id === parentId)) return nodes
    const insertInto = (list) => {
      const next = [...list]
      const index = beforeId ? next.findIndex(item => item.id === beforeId) : -1
      if (index >= 0) next.splice(index, 0, detached)
      else next.push(detached)
      return next
    }
    if (!parentId) return insertInto(pruned)
    let inserted = false
    const attach = (list) => list.map((node) => {
      if (node.id === parentId) {
        inserted = true
        return { ...node, children: insertInto(node.children ?? []) }
      }
      if (!node.children?.length) return node
      const children = attach(node.children)
      return children === node.children ? node : { ...node, children }
    })
    const result = attach(pruned)
    return inserted ? result : nodes
  }

  function blank(kind, parent) {
    return { id: null, kind, parent_id: parent ?? 0, route: '', translations: {}, icon: '', url: '', hidden: false }
  }

  function draftOf(node) {
    return { id: node.id, kind: node.kind, parent_id: node.parent_id, route: node.route ?? '', translations: { ...node.translations }, icon: node.icon_custom ?? '', url: node.url ?? '', hidden: Boolean(node.hidden) }
  }

  return function Menus() {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const can = runtime.lumi.useAccess()
    const toast = runtime.lumi.useToast()
    const [tree, setTree] = useState([])
    const [query, setQuery] = useState('')
    const [expanded, setExpanded] = useState(null)
    const expandedRef = useRef(null)
    const queryRef = useRef('')
    const treeBoxRef = useRef(null)
    const [locales, setLocales] = useState([])
    const [routes, setRoutes] = useState([])
    const [actions, setActions] = useState([])
    const [selected, setSelected] = useState(null)
    const [draft, setDraft] = useState(null)
    const [loading, setLoading] = useState(true)
    const [busy, setBusy] = useState('')
    // Only a tree that failed to load stays on the page; write results are toasts.
    const [error, setError] = useState('')
    const [fieldErrors, setFieldErrors] = useState({})

    const request = useCallback((url, method = 'GET', payload) => lumi.getDataProvider().custom({ url: 'system/menus' + url, method, payload }), [lumi])

    const load = useCallback(async () => {
      const [menus, pages] = await Promise.all([request('/tree'), request('/routes')])
      setTree(menus.data ?? [])
      setLocales(menus.raw?.meta?.locales ?? [])
      setRoutes(pages.data ?? [])
      return menus.data ?? []
    }, [request])

    useEffect(() => {
      let active = true
      load()
        .then((menus) => {
          const pending = resume.take()
          if (!active) return
          const validIds = new Set(flatten(menus).map(entry => String(entry.node.id)))
          const nextExpanded = pending && Array.isArray(pending.expanded)
            ? pending.expanded.map(String).filter(id => validIds.has(id))
            : collectGroupIds(menus)
          expandedRef.current = nextExpanded
          setExpanded(nextExpanded)
          if (pending?.query) {
            queryRef.current = pending.query
            setQuery(pending.query)
          }
          if (!pending) return
          const saved = flatten(menus).find(entry => entry.node.id === pending.id)?.node
          setSelected(saved?.id ?? null)
          setDraft(saved ? draftOf(saved) : null)
          if (typeof pending.scrollTop === 'number' && pending.scrollTop > 0) {
            requestAnimationFrame(() => {
              const viewport = treeBoxRef.current?.querySelector('.lumi-scroll-area__viewport')
              if (viewport) viewport.scrollTop = pending.scrollTop
            })
          }
        })
        .catch(failure => { if (active) setError(failure.message) })
        .finally(() => { if (active) setLoading(false) })
      return () => { active = false }
    }, [load])

    useEffect(() => {
      const onMutated = () => { void load().catch(() => {}) }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    const all = useMemo(() => flatten(tree), [tree])
    const current = draft?.id ? all.find(entry => entry.node.id === draft.id)?.node : undefined
    const kind = draft?.kind
    const route = routes.find(item => item.name === draft?.route)

    // The permissions behind the chosen page, shown for information only.
    useEffect(() => {
      if (kind !== 'route' || !draft?.route) {
        setActions([])
        return
      }
      let active = true
      request('/routes/' + encodeURIComponent(draft.route) + '/actions')
        .then(result => { if (active) setActions(result.data ?? []) })
        .catch(() => { if (active) setActions([]) })
      return () => { active = false }
    }, [kind, draft?.route, request])

    function edit(next) {
      setDraft(next)
      setFieldErrors({})
      setError('')
    }

    function select(id) {
      const entry = all.find(item => String(item.node.id) === String(id))
      setSelected(entry ? entry.node.id : null)
      edit(entry ? draftOf(entry.node) : null)
    }

    function create(nextKind = 'group') {
      // A new menu starts inside the selected group, or beside the selected menu.
      const base = all.find(item => item.node.id === selected)?.node
      const parent = base ? (base.kind === 'group' ? base.id : base.parent_id) : 0
      setSelected(null)
      edit(blank(nextKind, parent))
    }

    const set = (field, value) => setDraft(previous => ({ ...previous, [field]: value }))

    // Runs one write at a time, then reloads the tree and the shell's
    // navigation. `after` returns what to select and say once that is done.
    async function run(key, action, after) {
      if (busy) return
      setBusy(key)
      setError('')
      setFieldErrors({})
      try {
        const result = await action()
        const menus = await load()
        const next = after?.(result, menus) ?? { id: draft?.id ?? null }
        const saved = flatten(menus).find(entry => entry.node.id === next.id)?.node
        setSelected(saved?.id ?? null)
        setDraft(saved ? draftOf(saved) : null)
        if (next.notice) toast.open({ tone: 'success', message: next.notice })
        // The toast outlives a remount, so selection, expansion, query and scroll carry over.
        const scrollTop = treeBoxRef.current?.querySelector('.lumi-scroll-area__viewport')?.scrollTop ?? 0
        resume.set({ id: next.id, expanded: expandedRef.current, query: queryRef.current, scrollTop })
        await window.LumiAdmin?.current?.refresh?.()
      }
      catch (failure) {
        if (key === 'move') void load().catch(() => {})
        const fields = {}
        for (const item of failure.errors ?? []) {
          if (item?.path) fields[item.path] = item.message
        }
        setFieldErrors(fields)
        if (!Object.keys(fields).length) toast.open({ tone: 'danger', message: failure.message })
      }
      finally {
        setBusy('')
      }
    }

    function save() {
      const payload = { kind: draft.kind, parent_id: draft.parent_id, route: draft.route, translations: draft.translations, icon: draft.icon, url: draft.url, hidden: draft.hidden }
      run('save', () => draft.id ? request('/' + draft.id, 'PUT', payload) : request('', 'POST', payload),
        result => ({ id: result.data?.id ?? null, notice: t('system.menu.saved', 'Menu saved') }))
    }

    function remove() {
      run('delete', () => request('/' + draft.id, 'DELETE'), () => ({ id: null, notice: t('system.menu.deleted', 'Menu deleted') }))
    }

    function reset() {
      run('reset', () => request('/' + draft.id + '/reset', 'POST', {}), () => ({ id: draft.id, notice: t('system.menu.resetDone', 'Default title and icon restored') }))
    }

    function sync() {
      run('sync', () => request('/sync', 'POST', {}), (result) => {
        const added = result.data?.added ?? 0
        return { id: draft?.id ?? null, notice: added ? t('system.menu.synced', '{count} preset menus restored', { count: added }) : t('system.menu.syncedNone', 'No preset menus were missing') }
      })
    }

    function move(event) {
      const id = Number(event.id)
      const parentId = event.parentId == null ? 0 : Number(event.parentId)
      const beforeId = event.beforeId == null ? 0 : Number(event.beforeId)
      setTree(previous => moveTreeNode(previous, id, parentId, beforeId))
      run('move', () => request('/move', 'POST', { id, parent_id: parentId, before_id: beforeId }),
        () => ({ id: draft?.id ?? null }))
    }

    const updateQuery = (next) => {
      queryRef.current = next
      setQuery(next)
    }

    const updateExpanded = (next) => {
      expandedRef.current = next
      setExpanded(next)
    }

    const kindLabel = {
      group: t('system.menu.kind.group', 'Group'),
      route: t('system.menu.kind.route', 'Page'),
      link: t('system.menu.kind.link', 'External link'),
      iframe: t('system.menu.kind.iframe', 'Embedded page'),
    }

    function tag(node) {
      if (!node.available) return t('system.menu.unavailable', 'Module stopped')
      if (node.hidden) return t('system.menu.hidden', 'Hidden')
      if (node.custom) return t('system.menu.custom', 'Custom')
      return undefined
    }

    const items = useMemo(() => {
      const build = nodes => nodes.map(node => ({
        value: String(node.id),
        label: node.title,
        icon: node.icon || KIND_ICONS[node.kind],
        tag: tag(node),
        droppable: node.kind === 'group',
        children: node.children?.length ? build(node.children) : undefined,
      }))
      return build(tree)
    }, [tree, t])

    // A menu can move into any group except itself and the groups inside it.
    const parents = useMemo(() => {
      const build = (nodes) => {
        const list = []
        for (const node of nodes) {
          if (node.kind !== 'group') continue
          if (draft?.id && node.id === draft.id) continue
          const children = node.children?.length ? build(node.children) : []
          list.push({
            value: String(node.id),
            label: node.title,
            ...(children.length ? { children } : {}),
          })
        }
        return list
      }
      return [{ value: ROOT, label: t('system.menu.topLevel', 'Top level') }, ...build(tree)]
    }, [tree, draft?.id, t])

    const parentPath = useMemo(() => {
      if (!draft?.parent_id) return [ROOT]
      const entry = all.find(item => item.node.id === draft.parent_id)
      if (!entry) return [ROOT]
      return [...entry.trail, entry.node].map(item => String(item.id))
    }, [all, draft?.parent_id])

    const pages = useMemo(() => routes.map(item => {
      const used = item.menu_id && item.menu_id !== draft?.id
      return {
        value: item.name,
        label: item.title,
        description: used
          ? t('system.menu.routeUsed', '{path} (already in {location})', { path: item.path, location: item.location })
          : `${item.path} (${item.module_title})`,
        disabled: Boolean(used),
      }
    }), [routes, draft?.id, t])

    const header = h(admin.LumiPageHeader, {
      title: t('system.menus', 'Menus'),
      description: t('system.menu.description', 'Arrange the navigation; modules define pages and permissions'),
      actions: h(Fragment, null,
        can('system.menu.sync')
          ? h(ui.LumiPopconfirm, {
              title: t('system.menu.syncTitle', 'Sync preset menus?'),
              description: t('system.menu.syncNotice', 'Deleted preset menus are restored; existing menus stay unchanged'),
              confirmText: t('system.menu.sync', 'Sync menus'),
              cancelText: t('system.action.cancel', 'Cancel'),
              tone: 'neutral',
              onConfirm: sync,
            }, h(ui.LumiButton, { label: t('system.menu.sync', 'Sync menus'), icon: 'refresh', appearance: 'outline', loading: busy === 'sync', disabled: Boolean(busy) }))
          : null,
        can('system.menu.create')
          ? h(ui.LumiButton, { label: t('system.menu.create', 'New menu'), icon: 'plus', disabled: Boolean(busy), onClick: () => create() })
          : null),
    })

    const field = (name, props, control) => h(ui.LumiFormField, { ...props, error: fieldErrors[name] }, control)

    function form() {
      const preset = current && (current.kind === 'route' || current.preset_key)
      // What the menu shows while a title or the icon is left empty.
      const defaults = draft.kind === 'route'
        ? { titles: route?.titles ?? current?.default_titles ?? {}, icon: route?.icon ?? current?.default_icon ?? '' }
        : { titles: current?.default_titles ?? {}, icon: current?.default_icon ?? '' }
      const heading = draft.id ? current?.title ?? '' : t('system.menu.newTitle', 'New menu')
      // A page menu and a preset group have a default title to fall back on.
      const inherits = draft.kind === 'route' || Boolean(preset)
      const editable = draft.id ? can('system.menu.edit') : can('system.menu.create')
      return h('section', { className: 'aula-menus__panel', 'aria-label': heading },
        // The type and state go in the description line, not as tags beside the title.
        h(admin.LumiPanelHeader, {
          title: heading,
          icon: h(ui.LumiIcon, { name: draft.icon || defaults.icon || KIND_ICONS[draft.kind], size: 18 }),
          description: draft.kind === 'route' ? route?.path ?? current?.path ?? draft.route : draft.kind === 'group' ? t('system.menu.groupHint', 'Holds other menus') : draft.url || t('system.menu.urlHint', 'Opens an address outside the admin'),
        }),
        h(ui.LumiScrollArea, { className: 'aula-menus__body-box', contentClassName: 'aula-menus__body' },
          error ? h(ui.LumiAlert, { tone: 'danger', message: error }) : null,
          !draft.id
            ? h('div', { className: 'aula-menus__section' },
                h('p', { className: 'aula-menus__label' }, t('system.menu.kind', 'Type')),
                h(admin.LumiSegmented, {
                  ariaLabel: t('system.menu.kind', 'Type'),
                  value: draft.kind,
                  options: ['group', 'route', 'link', 'iframe'].map(value => ({ value, label: kindLabel[value] })),
                  onChange: value => edit({ ...blank(value, draft.parent_id), hidden: draft.hidden }),
                }))
            : null,
          draft.kind === 'route'
            ? field('route', { label: t('system.menu.route', 'Page'), required: true, help: t('system.menu.routeHelp', 'One menu per page') },
                h(ui.LumiSelect, { value: draft.route || null, options: pages, filterable: true, disabled: !editable, placeholder: t('system.menu.routePlaceholder', 'Choose a page'), onChange: value => set('route', value ?? '') }))
            : null,
          draft.kind === 'link' || draft.kind === 'iframe'
            ? field('url', { label: t('system.menu.url', 'Address'), required: true },
                h(ui.LumiInput, { value: draft.url, disabled: !editable, placeholder: 'https://', onChange: value => set('url', value) }))
            : null,
          // One field for every language: the interface language in place,
          // the others behind the translation button.
          field('title', {
            label: t('system.menu.title', 'Title'),
            required: !inherits,
            help: inherits ? t('system.menu.inheritHint', 'Leave the title or icon empty to follow the page') : undefined,
          }, h(admin.LumiLocalizedInput, {
            value: draft.translations,
            field: 'title',
            locales,
            placeholders: defaults.titles,
            disabled: !editable,
            invalid: Boolean(fieldErrors.title),
            ariaLabel: t('system.menu.title', 'Title'),
            onChange: value => set('translations', value),
          })),
          h('div', { className: 'aula-menus__row' },
            field('icon', { label: t('system.menu.icon', 'Icon') },
              h(ui.LumiIconPicker, { value: draft.icon, disabled: !editable, clearable: true, placeholder: defaults.icon || t('system.menu.iconPlaceholder', 'Choose an icon'), onChange: value => set('icon', value ?? '') })),
            field('parent_id', { label: t('system.menu.parent', 'Parent') },
              h(ui.LumiCascader, {
                value: parentPath,
                options: parents,
                changeOnSelect: true,
                searchable: true,
                disabled: !editable,
                ariaLabel: t('system.menu.parent', 'Parent'),
                onChange: path => {
                  const last = Array.isArray(path) && path.length ? path[path.length - 1] : ROOT
                  set('parent_id', !last || last === ROOT ? 0 : Number(last))
                },
              }))),
          h(ui.LumiFormField, { widget: 'Switch', label: t('system.menu.hide', 'Hide from navigation'), help: t('system.menu.hideHelp', 'The page stays reachable by its address'), value: draft.hidden, disabled: !editable, onChange: value => set('hidden', Boolean(value)) }),
          draft.kind === 'route' && actions.length
            ? h('div', { className: 'aula-menus__section' },
                h('p', { className: 'aula-menus__label' }, t('system.menu.actions', 'Permissions of this page')),
                h('ul', { className: 'aula-menus__actions rounded-panel bg-subtle' }, actions.map(action => h('li', { key: action.name }, h('span', null, action.label), h('code', null, action.name)))),
                h('p', { className: 'aula-menus__hint' }, t('system.menu.actionsHint', 'Grant these in Roles; the menu shows only to those who can open the page')))
            : null),
        h('footer', { className: 'aula-menus__foot' },
          h('div', null,
            draft.id && can('system.menu.delete')
              ? h(ui.LumiPopconfirm, {
                  title: t('system.menu.deleteTitle', 'Delete this menu?'),
                  description: current?.children?.length
                    ? t('system.menu.deleteGroupNotice', 'Its menus are deleted too; withdraw the permission in Roles to block access')
                    : t('system.menu.deleteNotice', 'Only the navigation entry is removed; withdraw the permission in Roles to block access'),
                  confirmText: t('system.action.delete', 'Delete'),
                  cancelText: t('system.action.cancel', 'Cancel'),
                  onConfirm: remove,
                }, h(ui.LumiButton, { label: t('system.action.delete', 'Delete'), icon: 'delete-02', appearance: 'ghost', loading: busy === 'delete', disabled: Boolean(busy) }))
              : null,
            draft.id && preset && editable
              ? h(ui.LumiButton, { label: t('system.menu.reset', 'Restore default'), icon: 'undo', appearance: 'ghost', loading: busy === 'reset', disabled: Boolean(busy), onClick: reset })
              : null),
          h('div', null,
            !draft.id ? h(ui.LumiButton, { label: t('system.action.cancel', 'Cancel'), appearance: 'outline', disabled: Boolean(busy), onClick: () => edit(null) }) : null,
            editable ? h(ui.LumiButton, { label: t('system.action.save', 'Save'), loading: busy === 'save', disabled: Boolean(busy), onClick: save }) : null)))
    }

    return h(admin.LumiPage, { stack: true, fill: true, state: loading ? { kind: 'loading', label: t('system.menu.loading', 'Loading menus') } : undefined, ariaLabel: t('system.menus', 'Menus') },
      h('style', { href: 'aula-menus', precedence: 'default' }, STYLE),
      header,
      h('div', { className: 'aula-menus' },
        h('section', { ref: treeBoxRef, className: 'aula-menus__panel aula-menus__tree', 'aria-label': t('system.menu.tree', 'Navigation tree') },
          // The search band stays put; only the tree below it scrolls.
          h('div', { className: 'aula-menus__search' },
            h(ui.LumiInput, { type: 'search', value: query, clearable: true, placeholder: t('system.menu.search', 'Search menus'), ariaLabel: t('system.menu.search', 'Search menus'), onChange: updateQuery })),
          h(ui.LumiScrollArea, { className: 'aula-menus__tree-box', contentClassName: 'aula-menus__tree-body' },
            h(ui.LumiTree, {
              items,
              value: selected == null ? null : String(selected),
              expandedValue: expanded ?? [],
              onExpandedChange: updateExpanded,
              query,
              draggable: can('system.menu.edit'),
              disabled: busy === 'move',
              empty: t('system.menu.empty', 'No menus yet'),
              ariaLabel: t('system.menu.tree', 'Navigation tree'),
              onChange: select,
              onMove: move,
            }))),
        draft
          ? form()
          : h('section', { className: 'aula-menus__panel' },
              error ? h('div', { className: 'aula-menus__body' }, h(ui.LumiAlert, { tone: 'danger', message: error })) : null,
              h(admin.LumiEmptyState, {
                kind: 'empty',
                title: t('system.menu.pick', 'Select a menu'),
                reason: t('system.menu.pickHint', 'Choose a menu on the left or create one'),
              }))))
  }
}
