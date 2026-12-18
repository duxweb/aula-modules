import {
  DEFAULT_SCOPES,
  SWATCHES,
  createChunkGranularityControl,
  detectChunkPreset,
  resolveScope,
} from './shared.js'

function hasMenuPath(items, path) {
  return items.some(item => item.path === path || (item.children && hasMenuPath(item.children, path)))
}

function coverNames(name) {
  const separator = ' · '
  const split = name.indexOf(separator)
  if (split > 0) {
    const series = name.slice(0, split).trim()
    const title = name.slice(split + separator.length).trim()
    if (series && title) return { series, title }
  }
  return { title: name }
}

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const ChunkGranularityControl = createChunkGranularityControl(runtime)

  function BaseDrawer({ initial, scopes, editable, onClose, onSaved }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const [saving, setSaving] = useState(false)
    const [values, setValues] = useState(() => ({
      name: initial?.name || '',
      description: initial?.description || '',
      scope: initial?.scope || 'general',
      scope_id: initial?.scope_id || '',
      icon: initial?.icon || 'book-open-01',
      color: initial?.color || '#3b82f6',
      chunk_strategy: initial?.chunk_strategy || 'heading',
      chunk_size: initial?.chunk_size || 800,
      chunk_overlap: initial?.chunk_overlap ?? 100,
      chunk_delimiter: initial?.chunk_delimiter || '',
      enabled: initial?.enabled ?? true,
    }))
    const [chunkPreset, setChunkPreset] = useState(() => detectChunkPreset(initial?.chunk_size || 800, initial?.chunk_overlap ?? 100))
    const set = (k, v) => setValues(cur => ({ ...cur, [k]: v }))

    const scopeList = Array.isArray(scopes) && scopes.length > 0 ? scopes : DEFAULT_SCOPES
    const scopeMap = useMemo(() => {
      const m = {}
      for (const s of scopeList) m[s.key] = s
      return m
    }, [scopeList])
    const selectableScopes = useMemo(() => {
      const list = scopeList.filter(s => s.allow_manual_create !== false)
      const curKey = initial?.scope || ''
      if (curKey && !list.some(s => s.key === curKey)) {
        list.push(scopeMap[curKey] || { key: curKey, label: curKey, allow_manual_create: false })
      }
      return list
    }, [scopeList, scopeMap, initial?.scope])
    const scopeLocked = Boolean(initial?.id && initial?.scope && scopeMap[initial.scope] && scopeMap[initial.scope].allow_manual_create === false)
    const showScopeIdField = scopeList.length > 1 || Boolean(values.scope_id)
    const scopeOptions = selectableScopes.map(s => ({
      value: s.key,
      label: s.label_key ? t(s.label_key, s.label || s.key) : (s.label || s.key),
    }))

    async function save() {
      if (saving) return
      setSaving(true)
      try {
        const payload = {
          name: values.name,
          description: values.description,
          scope: values.scope || 'general',
          scope_id: values.scope_id || '',
          icon: values.icon || 'book-open-01',
          color: values.color || '#3b82f6',
          chunk_strategy: values.chunk_strategy || 'heading',
          chunk_size: Number(values.chunk_size) || 800,
          chunk_overlap: Number(values.chunk_overlap) || 0,
          chunk_delimiter: values.chunk_delimiter || '',
          enabled: Boolean(values.enabled),
        }
        await lumi.getDataProvider().custom(initial?.id
          ? { url: 'knowledge-bases/' + initial.id, method: 'PUT', payload }
          : { url: 'knowledge-bases', method: 'POST', payload })
        toast.open({ tone: 'success', message: t('knowledge.saved', 'Knowledge base saved') })
        const menuChanged = Boolean(initial?.enabled) !== payload.enabled
          || (payload.enabled && (initial?.name !== payload.name || initial?.icon !== payload.icon))
        onSaved(menuChanged)
        onClose()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Save failed' })
      }
      finally {
        setSaving(false)
      }
    }

    return h(ui.LumiDrawer, {
      id: 'knowledge-base-drawer',
      open: true,
      size: 'md',
      title: initial?.id ? t('knowledge.editTitle', 'Edit knowledge base') : t('knowledge.createTitle', 'New knowledge base'),
      onOpenChange: next => { if (!next && !saving) onClose() },
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('knowledge.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        editable ? h(ui.LumiButton, { key: 'save', label: t('knowledge.save', 'Save'), appearance: 'solid', loading: saving, onClick: save }) : null,
      ],
    },
    h('div', { className: 'flex flex-col gap-4' },
      h(ui.LumiFormField, { label: t('knowledge.name', 'Name'), required: true, disabled: !editable, value: values.name, onChange: v => set('name', v) }),
      h(ui.LumiFormField, { label: t('knowledge.description', 'Description'), disabled: !editable, value: values.description, onChange: v => set('description', v) }),
      h(ui.LumiFormField, { label: t('knowledge.scope', 'Scope'), disabled: !editable || scopeLocked },
        h(ui.LumiSelect, {
          value: values.scope || 'general',
          disabled: !editable || scopeLocked,
          options: scopeOptions,
          onChange: next => { if (next) set('scope', next) },
        })),
      showScopeIdField
        ? h(ui.LumiFormField, {
            label: t('knowledge.scopeId', 'Scope ID'),
            help: t('knowledge.scopeIdHelp', 'Optional identifier for extensions to isolate bases by site, project, or tenant'),
            disabled: !editable,
            value: values.scope_id,
            onChange: v => set('scope_id', v),
          })
        : null,
      h(ui.LumiFormField, { label: t('knowledge.icon', 'Icon') },
        h(ui.LumiIconPicker, { value: values.icon, color: values.color, disabled: !editable, onChange: v => set('icon', v || 'book-open-01') })),
      h(ui.LumiFormField, { label: t('knowledge.color', 'Color') },
        h(ui.LumiColorSwatches, { value: values.color, swatches: SWATCHES, allowCustom: true, disabled: !editable, onChange: v => set('color', v) })),
      h(ui.LumiFormField, { label: t('knowledge.chunkStrategy', 'Chunk strategy') },
        h(admin.LumiSegmented, {
          fullWidth: true,
          value: values.chunk_strategy,
          options: [
            { value: 'heading', label: t('knowledge.strategyHeading', 'Heading / paragraph') },
            { value: 'fixed', label: t('knowledge.strategyFixed', 'Fixed length') },
            { value: 'qa', label: t('knowledge.strategyQA', 'Q&A pairs') },
            { value: 'delimiter', label: t('knowledge.strategyDelimiter', 'Custom delimiter') },
          ],
          onChange: next => { if (editable && next) set('chunk_strategy', next) },
        })),
      h(ChunkGranularityControl, {
        strategy: values.chunk_strategy,
        preset: chunkPreset,
        chunkSize: values.chunk_size,
        chunkOverlap: values.chunk_overlap,
        delimiter: values.chunk_delimiter,
        disabled: !editable,
        onPresetChange: (next, vals) => {
          setChunkPreset(next)
          if (vals) {
            setValues(cur => ({ ...cur, chunk_size: vals.size, chunk_overlap: vals.overlap }))
          }
        },
        onSizeChange: v => set('chunk_size', v),
        onOverlapChange: v => set('chunk_overlap', v),
        onDelimiterChange: v => set('chunk_delimiter', v),
      }),
      h(ui.LumiSwitch, { variant: 'card', label: t('knowledge.enabled', 'Enabled'), disabled: !editable, value: Boolean(values.enabled), onChange: v => set('enabled', Boolean(v)) })))
  }

  return function KnowledgeBasesPage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const { go } = runtime.lumi.useNavigation()
    const can = useAccess()

    const [bases, setBases] = useState([])
    const [scopes, setScopes] = useState(DEFAULT_SCOPES)
    const [loading, setLoading] = useState(true)
    const [search, setSearch] = useState('')
    const [drawer, setDrawer] = useState(null)
    const [removing, setRemoving] = useState(null)
    const [rebuildingId, setRebuildingId] = useState(0)
    const [toggling, setToggling] = useState({})

    const allow = {
      create: can('knowledge.base.create'),
      edit: can('knowledge.base.edit'),
      delete: can('knowledge.base.delete'),
      rebuild: can('knowledge.base.rebuild'),
      documents: can('knowledge.document.list'),
      reader: can('knowledge.base.list') && can('knowledge.document.list') && can('knowledge.chunk.list'),
    }

    const load = useCallback(async () => {
      try {
        const res = await lumi.getDataProvider().custom({ url: 'knowledge-bases', method: 'GET' })
        setBases(Array.isArray(res?.data) ? res.data : [])
        const scopes = res.raw?.scopes ?? res.scopes
        if (Array.isArray(scopes) && scopes.length > 0) setScopes(scopes)
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('knowledge.reader.basesFailed', 'Could not load knowledge bases') })
      }
      finally {
        setLoading(false)
      }
    }, [lumi, toast, t])

    useEffect(() => { void load() }, [load])
    useEffect(() => {
      const onMutated = () => { void load() }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    // Rebuild the shell only after a successful change to a published entry.
    // A manifest failure is not a failed write: never invite a duplicate save.
    async function syncBases(menuChanged) {
      await load()
      if (!menuChanged || !allow.reader) return
      try {
        await window.LumiAdmin?.current?.refresh?.()
      }
      catch {
        toast.open({ tone: 'warning', message: t('knowledge.shelf.menuFailed', 'Changes saved, reload the page to update the menu') })
      }
    }

    async function toggleEnabled(base, enabled) {
      if (toggling[base.id]) return
      setToggling(cur => ({ ...cur, [base.id]: true }))
      try {
        await lumi.getDataProvider().custom({
          url: 'knowledge-bases/' + base.id,
          method: 'PUT',
          payload: { enabled: Boolean(enabled) },
        })
        await syncBases(true)
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Update failed' })
      }
      finally {
        setToggling(cur => {
          const next = { ...cur }
          delete next[base.id]
          return next
        })
      }
    }

    async function rebuildIndex(base) {
      if (rebuildingId) return
      setRebuildingId(base.id)
      try {
        const res = await lumi.getDataProvider().custom({
          url: 'knowledge-bases/' + base.id + '/rebuild',
          method: 'POST',
        })
        const count = Number(res?.data?.indexed_chunks ?? 0)
        toast.open({ tone: 'success', message: t('knowledge.rebuilt', 'Index rebuilt with {count} chunks', { count }) })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Rebuild failed' })
      }
      finally {
        setRebuildingId(0)
      }
    }

    async function remove(base) {
      try {
        await lumi.getDataProvider().custom({ url: 'knowledge-bases/' + base.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('knowledge.deleted', 'Knowledge base deleted') })
        await syncBases(base.enabled)
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Delete failed' })
      }
    }

    const scopeMap = useMemo(() => {
      const m = {}
      for (const s of scopes) m[s.key] = s
      return m
    }, [scopes])

    const visibleBases = useMemo(() => {
      const q = search.trim().toLowerCase()
      if (!q) return bases
      return bases.filter(b => {
        const sc = b.scope || 'general'
        return (b.name || '').toLowerCase().includes(q)
          || (b.description || '').toLowerCase().includes(q)
          || sc.toLowerCase().includes(q)
          || (b.scope_id || '').toLowerCase().includes(q)
      })
    }, [bases, search])

    function openDocuments(base) {
      const id = Number(base.id)
      if (!allow.documents || !Number.isSafeInteger(id) || id < 1) return
      // A stale or custom manifest may not yet have the newly published path.
      const path = `/knowledge/bases/${id}/read`
      if (base.enabled && allow.reader && hasMenuPath(window.LumiAdmin?.current?.getMenu?.() ?? [], path)) {
        go({ to: path })
        return
      }
      go({ to: '/knowledge/documents', query: { knowledge_base_id: id } })
    }

    function getActions(base) {
      return [
        allow.edit && {
          key: 'toggle',
          icon: base.enabled ? 'pause' : 'play',
          label: base.enabled ? t('knowledge.shelf.disable', 'Disable') : t('knowledge.shelf.enable', 'Enable'),
          disabled: Boolean(toggling[base.id]),
          onSelect: () => void toggleEnabled(base, !base.enabled),
        },
        allow.edit && {
          key: 'edit',
          icon: 'edit',
          label: t('knowledge.edit', 'Edit'),
          onSelect: () => setDrawer({ mode: 'edit', item: base }),
        },
        allow.rebuild && {
          key: 'rebuild',
          icon: 'refresh',
          label: t('knowledge.rebuild', 'Rebuild index'),
          disabled: Boolean(rebuildingId),
          onSelect: () => void rebuildIndex(base),
        },
        allow.delete && {
          key: 'delete',
          icon: 'delete-02',
          label: t('knowledge.delete', 'Delete'),
          danger: true,
          onSelect: () => setRemoving(base),
        },
      ].filter(Boolean)
    }

    const searchLabel = t('knowledge.searchPlaceholder', 'Search knowledge bases')
    const resultsBody = loading
      ? h(admin.LumiLoadingState, null)
      : visibleBases.length === 0
        ? (bases.length > 0
            ? h(admin.LumiEmptyState, {
                kind: 'empty',
                surface: 'plain',
                title: t('knowledge.emptyFiltered', 'No matching knowledge bases'),
                reason: t('knowledge.emptyFilteredHint', 'Try adjusting or resetting your filters'),
                actions: h(ui.LumiButton, {
                  label: t('knowledge.resetFilters', 'Reset filters'),
                  appearance: 'outline',
                  onClick: () => setSearch(''),
                }),
              })
            : h(admin.LumiEmptyState, {
                kind: 'empty',
                surface: 'plain',
                title: t('knowledge.emptyBases', 'No knowledge bases yet'),
                reason: t('knowledge.emptyBasesHint', 'Create a knowledge base to import documents for full-text search and AI agents'),
              }))
        : h(admin.LumiBookshelf, {
            items: visibleBases,
            getKey: base => base.id,
            getAccent: base => base.color,
            ariaLabel: t('knowledge.bases', 'Knowledge bases'),
            getTitle: base => base.name,
            getCoverTitle: base => coverNames(base.name).title,
            getImprint: base => coverNames(base.name).series || resolveScope(t, scopeMap, base.scope).label,
            getIcon: base => base.icon || 'book-open-01',
            getCountLabel: base => t('knowledge.shelf.count', '{count} docs', { count: base.doc_count ?? '—' }),
            getStatus: base => ({
              active: Boolean(base.enabled),
              label: base.enabled ? t('knowledge.shelf.active', 'Enabled') : t('knowledge.shelf.inactive', 'Disabled'),
            }),
            getActions,
            onOpen: allow.documents ? openDocuments : undefined,
          })

    return h(Fragment, null,
      h(admin.LumiListPage, {
        title: t('knowledge.bases', 'Knowledge bases'),
        columnsMenu: false,
        actions: h(Fragment, null,
          h('div', { className: 'lumi-list-page__search' },
            h(ui.LumiIcon, { name: 'search', 'aria-hidden': true }),
            h(ui.LumiInput, {
              type: 'search', clearable: true, value: search,
              placeholder: searchLabel, ariaLabel: searchLabel, onChange: setSearch,
            })),
          allow.create && h(ui.LumiButton, {
            icon: 'plus',
            appearance: 'solid',
            label: t('knowledge.create', 'New'),
            onClick: () => setDrawer({ mode: 'create', item: null }),
          })),
        results: resultsBody,
      }),
      h(ui.LumiDialog, {
        open: Boolean(removing),
        tone: 'danger',
        title: removing ? t('knowledge.deleteBaseTitle', 'Delete this knowledge base?') : '',
        description: removing ? t('knowledge.deleteBaseDesc', 'All documents, chunks, and index entries in this base will be removed') : '',
        confirmText: t('knowledge.delete', 'Delete'),
        cancelText: t('knowledge.cancel', 'Cancel'),
        onOpenChange: next => { if (!next) setRemoving(null) },
        onConfirm: () => { const target = removing; setRemoving(null); if (target) void remove(target) },
      }),
      drawer
        ? h(BaseDrawer, {
            key: drawer.mode + ':' + (drawer.item?.id ?? 'new'),
            initial: drawer.item,
            scopes,
            editable: drawer.mode === 'create' ? allow.create : allow.edit,
            onClose: () => setDrawer(null),
            onSaved: syncBases,
          })
        : null)
  }
}
