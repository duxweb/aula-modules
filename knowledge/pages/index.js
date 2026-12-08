// Knowledge bases management: flush Book-Spine ShelfList built on LumiListPage
// (persistent scope preset tabs + built-in search). Documents and search live on
// their own dedicated top-level menus.
import {
  DEFAULT_SCOPES,
  SHELF_LIST_STYLE,
  SWATCHES,
  createChunkGranularityControl,
  createShelfList,
  detectChunkPreset,
  formatCompact,
  resolveScope,
} from './shared.js'

function tileStyle(color) {
  if (color && /^#[0-9a-f]{6}$/i.test(color)) {
    return { backgroundColor: `color-mix(in oklab, ${color} 15%, transparent)`, color }
  }
  return { backgroundColor: 'var(--muted)', color: 'var(--muted-foreground)' }
}

function strategyParts(t, base) {
  const st = base.chunk_strategy || 'heading'
  const stLabel = st === 'fixed'
    ? t('knowledge.strategyFixed', 'Fixed length')
    : st === 'qa'
      ? t('knowledge.strategyQA', 'Q&A pairs')
      : st === 'delimiter'
        ? t('knowledge.strategyDelimiter', 'Custom delimiter')
        : t('knowledge.strategyHeading', 'Heading / paragraph')
  if (st === 'qa') return [stLabel]
  const preset = detectChunkPreset(base.chunk_size || 800, base.chunk_overlap ?? 100)
  const pLabel = preset === 'compact'
    ? t('knowledge.presetCompact', 'Compact')
    : preset === 'balanced'
      ? t('knowledge.presetBalanced', 'Balanced')
      : preset === 'long'
        ? t('knowledge.presetLong', 'Long')
        : `${base.chunk_size || 800}`
  return [stLabel, pLabel]
}

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const ChunkGranularityControl = createChunkGranularityControl(runtime)
  const ShelfList = createShelfList(runtime)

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
        onSaved()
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
    const can = useAccess()

    const [bases, setBases] = useState([])
    const [scopes, setScopes] = useState(DEFAULT_SCOPES)
    const [loading, setLoading] = useState(true)
    const [scopeFilter, setScopeFilter] = useState('')
    const [search, setSearch] = useState('')
    const [drawer, setDrawer] = useState(null)
    const [removing, setRemoving] = useState(null)
    const [rebuildingId, setRebuildingId] = useState(0)
    const [toggling, setToggling] = useState({})

    const allow = {
      create: can('knowledge.base.create'),
      edit: can('knowledge.base.edit'),
      delete: can('knowledge.base.delete'),
    }

    const load = useCallback(async () => {
      try {
        const res = await lumi.getDataProvider().custom({ url: 'knowledge-bases', method: 'GET' })
        setBases(Array.isArray(res?.data) ? res.data : [])
        if (Array.isArray(res?.scopes) && res.scopes.length > 0) {
          setScopes(res.scopes)
        }
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Failed to load knowledge bases' })
      }
      finally {
        setLoading(false)
      }
    }, [lumi, toast])

    useEffect(() => { void load() }, [load])
    useEffect(() => {
      const onMutated = () => { void load() }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    async function toggleEnabled(base, enabled) {
      if (toggling[base.id]) return
      setToggling(cur => ({ ...cur, [base.id]: true }))
      try {
        await lumi.getDataProvider().custom({
          url: 'knowledge-bases/' + base.id,
          method: 'PUT',
          payload: { enabled: Boolean(enabled) },
        })
        await load()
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
        await load()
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
      const activeScope = scopeFilter && scopeMap[scopeFilter] ? scopeFilter : ''
      return bases.filter(b => {
        const sc = b.scope || 'general'
        if (activeScope && sc !== activeScope) return false
        if (!q) return true
        return (b.name || '').toLowerCase().includes(q)
          || (b.description || '').toLowerCase().includes(q)
          || sc.toLowerCase().includes(q)
          || (b.scope_id || '').toLowerCase().includes(q)
      })
    }, [bases, scopeFilter, scopeMap, search])

    const resultsBody = loading
      ? h(admin.LumiLoadingState, null)
      : visibleBases.length === 0
        ? ((scopeFilter || search.trim() !== '') && bases.length > 0
            ? h(admin.LumiEmptyState, {
                kind: 'empty',
                surface: 'plain',
                title: t('knowledge.emptyFiltered', 'No matching knowledge bases'),
                reason: t('knowledge.emptyFilteredHint', 'Try adjusting or resetting your filters'),
                actions: h(ui.LumiButton, {
                  label: t('knowledge.resetFilters', 'Reset filters'),
                  appearance: 'outline',
                  size: 'sm',
                  onClick: () => { setScopeFilter(''); setSearch('') },
                }),
              })
            : h(admin.LumiEmptyState, {
                kind: 'empty',
                surface: 'plain',
                title: t('knowledge.emptyBases', 'No knowledge bases yet'),
                reason: t('knowledge.emptyBasesHint', 'Create a knowledge base to import documents for full-text search and AI agents'),
              }))
        : h(ShelfList, {
            items: visibleBases,
            getKey: base => base.id,
            getAccent: base => base.color,
            renderIcon: base => h('span', { className: 'kb-shelf__tile', style: tileStyle(base.color) },
              h(ui.LumiIcon, { name: base.icon || 'book-open-01', size: 18 })),
            renderTitle: base => {
              const sc = resolveScope(t, scopeMap, base.scope)
              return h('div', { className: 'flex items-center gap-2 min-w-0' },
                h('span', { className: 'text-sm text-foreground truncate' }, base.name),
                h(ui.LumiBadge, { label: sc.label, tone: sc.tone, appearance: 'soft' }),
                base.scope_id ? h('span', { className: 'text-caption text-muted-foreground truncate' }, `#${base.scope_id}`) : null)
            },
            renderSubtitle: base => base.description
              ? h('p', { className: 'mt-1 mb-0 text-caption text-muted-foreground truncate' }, base.description)
              : h('div', { className: 'mt-1 flex items-center gap-3 text-caption text-muted-foreground truncate' },
                  strategyParts(t, base).map((part, idx) => h('span', { key: idx }, part))),
            renderMetrics: base => [
              h('span', { key: 'docs', className: 'kb-shelf__metric' },
                h('strong', null, formatCompact(base.doc_count)),
                t('knowledge.statDocs', 'Docs')),
              h('span', { key: 'chunks', className: 'kb-shelf__metric' },
                h('strong', null, formatCompact(base.chunk_count)),
                t('knowledge.statChunks', 'Chunks')),
              h('span', { key: 'chars', className: 'kb-shelf__metric' },
                h('strong', null, formatCompact(base.char_count)),
                t('knowledge.statChars', 'Chars')),
            ],
            renderStatus: base => h(ui.LumiSwitch, {
              value: Boolean(base.enabled),
              disabled: !allow.edit || Boolean(toggling[base.id]),
              loading: Boolean(toggling[base.id]),
              ariaLabel: base.name || t('knowledge.enabled', 'Enabled'),
              onChange: next => void toggleEnabled(base, next),
            }),
            renderActions: base => [
              allow.edit
                ? h(ui.LumiButton, {
                    key: 'rebuild',
                    icon: 'refresh',
                    label: t('knowledge.rebuild', 'Rebuild index'),
                    appearance: 'ghost',
                    size: 'sm',
                    shape: 'square',
                    loading: rebuildingId === base.id,
                    disabled: Boolean(rebuildingId),
                    onClick: () => void rebuildIndex(base),
                  })
                : null,
              allow.edit
                ? h(ui.LumiButton, {
                    key: 'edit',
                    icon: 'edit',
                    label: t('knowledge.edit', 'Edit'),
                    appearance: 'ghost',
                    size: 'sm',
                    shape: 'square',
                    onClick: () => setDrawer({ mode: 'edit', item: base }),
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
                    onClick: () => setRemoving(base),
                  })
                : null,
            ],
          })

    return h(Fragment, null,
      h('style', { href: 'knowledge-bases', precedence: 'default' }, SHELF_LIST_STYLE),
      h(admin.LumiListPage, {
        title: t('knowledge.bases', 'Knowledge bases'),
        description: t('knowledge.pageDesc', 'Organize documents, web pages, and Q&A pairs for instant full-text search and AI agents'),
        columnsMenu: false,
        actions: allow.create
          ? h(ui.LumiButton, {
              icon: 'plus',
              appearance: 'solid',
              label: t('knowledge.create', 'New'),
              onClick: () => setDrawer({ mode: 'create', item: null }),
            })
          : undefined,
        views: {
          value: scopeFilter && scopeMap[scopeFilter] ? scopeFilter : '',
          onChange: next => setScopeFilter(next || ''),
          options: [
            { name: '', label: t('knowledge.scopeAll', 'All scopes') },
            ...scopes.map(s => ({
              name: s.key,
              label: resolveScope(t, scopeMap, s.key).label,
            })),
          ],
        },
        search: {
          value: search,
          placeholder: t('knowledge.searchPlaceholder', 'Search knowledge bases'),
          onChange: setSearch,
        },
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
            onSaved: () => { void load() },
          })
        : null)
  }
}
