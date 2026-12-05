// Knowledge bases management: card grid overview with domain scope filtering
// (general / admin / extension scopes) and seamless transition into the
// single-KB 3-tab workspace (Documents, Bleve BM25 Hit Test, Settings).
import { createWorkspace } from './workspace.js'

const SWATCHES = ['#3b82f6', '#6366f1', '#8b5cf6', '#ec4899', '#f43f5e', '#f97316', '#eab308', '#10b981', '#14b8a6', '#06b6d4']

const STYLE = `
.kb-list__tile{display:inline-flex;align-items:center;justify-content:center;width:2.5rem;height:2.5rem;flex:none;border-radius:var(--lumi-radius-control)}
.kb-list__stats{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));padding:var(--lumi-space-3) 0;border-radius:var(--lumi-radius-control);background:color-mix(in oklab,var(--muted) 55%,var(--card))}
.kb-list__stats>div{display:flex;flex-direction:column-reverse;align-items:center;gap:2px;min-width:0;padding-inline:var(--lumi-space-2);text-align:center}
.kb-list__stats>div+div{border-inline-start:1px solid var(--border)}
.kb-list__stats dt{max-width:100%;overflow:hidden;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);text-overflow:ellipsis;white-space:nowrap}
.kb-list__stats dd{margin:0;font-size:var(--lumi-fs-title);font-variant-numeric:tabular-nums;line-height:var(--lumi-leading-tight)}
.kb-list__card{transition:border-color .15s}
.kb-list__card:hover{border-color:color-mix(in oklab,var(--foreground) 18%,var(--border))}
.kb-list__search{flex:0 1 16rem;width:16rem;min-width:12rem;max-width:100%}
`

function tileStyle(color) {
  if (color && /^#[0-9a-f]{6}$/i.test(color)) {
    return { backgroundColor: `color-mix(in oklab, ${color} 15%, transparent)`, color }
  }
  return { backgroundColor: 'var(--muted)', color: 'var(--muted-foreground)' }
}

function formatCompact(n) {
  const v = Number(n) || 0
  if (v >= 1000000) return (v / 1000000).toFixed(1).replace(/\.0$/, '') + 'M'
  if (v >= 1000) return (v / 1000).toFixed(1).replace(/\.0$/, '') + 'k'
  return String(v)
}

const DEFAULT_SCOPES = [{
  key: 'general',
  label: 'General',
  label_key: 'knowledge.scopeGeneral',
  tone: 'neutral',
  allow_manual_create: true,
  builtin: true,
}]

function resolveScope(t, scopeMap, scope) {
  const key = scope || 'general'
  const spec = scopeMap[key]
  const label = spec?.label_key ? t(spec.label_key, spec.label || key) : (spec?.label || (key === 'general' ? t('knowledge.scopeGeneral', 'General') : key))
  const tone = spec?.tone || (key === 'general' ? 'neutral' : 'brand')
  return { key, label, tone }
}

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const Workspace = createWorkspace(runtime)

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
      chunk_overlap: initial?.chunk_overlap || 100,
      chunk_delimiter: initial?.chunk_delimiter || '',
      enabled: initial?.enabled ?? true,
    }))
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
    const showScopeField = selectableScopes.length > 1 || scopeLocked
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
          chunk_overlap: Number(values.chunk_overlap) || 100,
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
      showScopeField
        ? h(ui.LumiFormField, { label: t('knowledge.scope', 'Scope'), disabled: !editable || scopeLocked },
            scopeOptions.length <= 3
              ? h(admin.LumiSegmented, {
                  fullWidth: true,
                  value: values.scope || 'general',
                  options: scopeOptions,
                  onChange: next => { if (editable && !scopeLocked && next) set('scope', next) },
                })
              : h(ui.LumiSelect, {
                  value: values.scope || 'general',
                  disabled: !editable || scopeLocked,
                  options: scopeOptions,
                  onChange: next => { if (next) set('scope', next) },
                }))
        : null,
      showScopeIdField
        ? h(ui.LumiFormField, {
            label: t('knowledge.scopeId', 'Scope ID'),
            help: t('knowledge.scopeIdHelp', 'Optional identifier for extensions to isolate bases by site, project, or tenant'),
            disabled: !editable,
            value: values.scope_id,
            onChange: v => set('scope_id', v),
          })
        : null,
      h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
        h(ui.LumiFormField, { label: t('knowledge.icon', 'Icon') },
          h(ui.LumiIconPicker, { value: values.icon, color: values.color, disabled: !editable, onChange: v => set('icon', v || 'book-open-01') })),
        h(ui.LumiFormField, { label: t('knowledge.color', 'Color') },
          h(ui.LumiColorSwatches, { value: values.color, swatches: SWATCHES, allowCustom: true, disabled: !editable, onChange: v => set('color', v) }))),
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
      h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
        h(ui.LumiFormField, { label: t('knowledge.chunkSize', 'Chunk size'), widget: 'NumberInput', fieldType: 'number', min: 100, max: 10000, step: 100, disabled: !editable, value: values.chunk_size, onChange: v => set('chunk_size', v ?? 800) }),
        h(ui.LumiFormField, { label: t('knowledge.chunkOverlap', 'Chunk overlap'), widget: 'NumberInput', fieldType: 'number', min: 0, max: 5000, step: 50, disabled: !editable, value: values.chunk_overlap, onChange: v => set('chunk_overlap', v ?? 100) })),
      values.chunk_strategy === 'delimiter'
        ? h(ui.LumiFormField, {
            label: t('knowledge.chunkDelimiter', 'Delimiter'),
            help: t('knowledge.chunkDelimiterHelp', 'Supports escaped newlines such as \\n\\n or ---'),
            disabled: !editable,
            value: values.chunk_delimiter,
            onChange: v => set('chunk_delimiter', v),
          })
        : null,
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
    const [activeId, setActiveId] = useState(() => {
      const params = new URLSearchParams(window.location.search)
      const id = Number(params.get('id') || 0)
      return id > 0 ? id : 0
    })
    const [drawer, setDrawer] = useState(null)
    const [removing, setRemoving] = useState(null)

    const allow = {
      create: can('knowledge.base.create'),
      edit: can('knowledge.base.edit'),
      delete: can('knowledge.base.delete'),
      upload: can('knowledge.document.upload'),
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

    const selectBase = (id) => {
      setActiveId(id)
      const url = new URL(window.location.href)
      if (id) url.searchParams.set('id', String(id))
      else url.searchParams.delete('id')
      window.history.replaceState({}, '', url.toString())
    }

    async function toggleEnabled(base, enabled) {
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
    }

    async function remove(base) {
      try {
        await lumi.getDataProvider().custom({ url: 'knowledge-bases/' + base.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('knowledge.deleted', 'Knowledge base deleted') })
        if (activeId === base.id) selectBase(0)
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Delete failed' })
      }
    }

    const activeBase = useMemo(() => bases.find(b => b.id === activeId) || null, [bases, activeId])

    const scopeMap = useMemo(() => {
      const m = {}
      for (const s of scopes) m[s.key] = s
      return m
    }, [scopes])
    const showScopeFilter = scopes.length > 1

    const visibleBases = useMemo(() => {
      const q = search.trim().toLowerCase()
      const activeScope = showScopeFilter && scopeFilter && scopeMap[scopeFilter] ? scopeFilter : ''
      return bases.filter(b => {
        const sc = b.scope || 'general'
        if (activeScope && sc !== activeScope) return false
        if (!q) return true
        return (b.name || '').toLowerCase().includes(q)
          || (b.description || '').toLowerCase().includes(q)
          || sc.toLowerCase().includes(q)
          || (b.scope_id || '').toLowerCase().includes(q)
      })
    }, [bases, scopeFilter, showScopeFilter, scopeMap, search])

    if (activeBase) {
      return h(admin.LumiPage, { stack: true, ariaLabel: activeBase.name },
        h(Workspace, {
          base: activeBase,
          scopes,
          allow,
          onBack: () => selectBase(0),
          onBaseUpdated: () => { void load() },
        }))
    }

    return h(admin.LumiPage, { stack: true, ariaLabel: t('knowledge.bases', 'Knowledge bases') },
      h('style', { href: 'knowledge-bases', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, {
        title: t('knowledge.bases', 'Knowledge bases'),
        description: t('knowledge.pageDesc', 'Manage documents, web pages, and Q&A pairs with Bleve full-text search and TOC indexing without embedding models'),
        actions: allow.create
          ? h(ui.LumiButton, {
              icon: 'plus',
              appearance: 'solid',
              label: t('knowledge.create', 'New'),
              onClick: () => setDrawer({ mode: 'create', item: null }),
            })
          : undefined,
      }),
      h('div', { className: 'flex items-center justify-between gap-3 flex-wrap' },
        showScopeFilter
          ? h(admin.LumiSegmented, {
              value: scopeFilter && scopeMap[scopeFilter] ? scopeFilter : '',
              onChange: next => setScopeFilter(next ?? ''),
              options: [
                { value: '', label: t('knowledge.scopeAll', 'All scopes') },
                ...scopes.map(s => ({
                  value: s.key,
                  label: s.label_key ? t(s.label_key, s.label || s.key) : (s.label || s.key),
                })),
              ],
            })
          : null,
        h('div', { className: 'lumi-list-page__search kb-list__search' },
          h(ui.LumiIcon, { name: 'search', 'aria-hidden': true }),
          h(ui.LumiInput, {
            value: search,
            clearable: true,
            placeholder: t('knowledge.searchPlaceholder', 'Search knowledge bases'),
            ariaLabel: t('knowledge.searchPlaceholder', 'Search knowledge bases'),
            onChange: setSearch,
          }))),
      loading
        ? h(admin.LumiLoadingState, null)
        : visibleBases.length === 0
          ? h(admin.LumiEmptyState, {
              kind: 'empty',
              surface: 'dashed',
              title: t('knowledge.emptyBases', 'No knowledge bases yet'),
              reason: t('knowledge.emptyBasesHint', 'Create a knowledge base to import documents for full-text search and AI agents'),
            })
          : h('div', { className: 'grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4' },
              visibleBases.map(base => {
                const sc = resolveScope(t, scopeMap, base.scope)
                const showBadge = showScopeFilter || (base.scope && base.scope !== 'general') || Boolean(base.scope_id)
                return h('article', {
                  key: base.id,
                  className: 'kb-list__card lumi-box flex flex-col gap-3',
                },
                h('div', { className: 'flex items-start justify-between gap-2' },
                  h('div', {
                    className: 'flex items-center gap-3 min-w-0 flex-1 cursor-pointer',
                    onClick: () => selectBase(base.id),
                  },
                  h('span', { className: 'kb-list__tile', style: tileStyle(base.color) },
                    h(ui.LumiIcon, { name: base.icon || 'book-open-01', size: 20 })),
                  h('div', { className: 'min-w-0 flex-1' },
                    h('h3', { className: 'm-0 text-body font-semibold truncate' }, base.name),
                    h('p', { className: 'mt-1 mb-0 text-body text-muted-foreground truncate' }, base.description || (base.scope_id ? `#${base.scope_id}` : t('knowledge.engineTag', 'Bleve FTS'))))),
                  showBadge
                    ? h('div', { className: 'flex items-center gap-1 shrink-0' },
                        h(ui.LumiBadge, { label: sc.label, tone: sc.tone, appearance: 'soft' }))
                    : null),
                h('dl', { className: 'kb-list__stats m-0 cursor-pointer', onClick: () => selectBase(base.id) },
                  h('div', null,
                    h('dt', null, t('knowledge.statDocs', 'Docs')),
                    h('dd', null, formatCompact(base.doc_count))),
                  h('div', null,
                    h('dt', null, t('knowledge.statChunks', 'Chunks')),
                    h('dd', null, formatCompact(base.chunk_count))),
                  h('div', null,
                    h('dt', null, t('knowledge.statChars', 'Chars')),
                    h('dd', null, formatCompact(base.char_count)))),
                h('div', { className: 'flex items-center justify-between gap-2 mt-auto pt-2 border-t border-border' },
                  h(ui.LumiSwitch, { value: Boolean(base.enabled), disabled: !allow.edit, onChange: next => void toggleEnabled(base, next) }),
                  h('div', { className: 'flex items-center gap-1' },
                    h(ui.LumiButton, {
                      icon: 'arrow-right-01',
                      label: t('knowledge.manage', 'Manage'),
                      appearance: 'ghost',
                      size: 'sm',
                      onClick: () => selectBase(base.id),
                    }),
                    allow.edit
                      ? h(ui.LumiButton, {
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
                          icon: 'delete-02',
                          label: t('knowledge.delete', 'Delete'),
                          appearance: 'ghost',
                          size: 'sm',
                          shape: 'square',
                          onClick: () => setRemoving(base),
                        })
                      : null)))
              })),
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
