import { api, choices, clean, kinds, kit, rowsOf } from './shared.js'
import { fieldEditor, indexable, makeField, sortable } from './field-editor.js'
import { preview } from './preview.js'

const paletteGroups = [
  { key: 'groupBasic', items: ['text', 'textarea', 'richtext', 'number', 'money', 'boolean'] },
  { key: 'groupChoice', items: ['select', 'multiselect', 'date', 'datetime'] },
  { key: 'groupMedia', items: ['file', 'image', 'relation', 'repeater'] },
]

export const typeIcons = {
  text: 'text',
  textarea: 'text-align-left',
  richtext: 'file-02',
  number: 'calculator',
  money: 'coins',
  boolean: 'checkmark-circle-02',
  select: 'list-view',
  multiselect: 'tags',
  date: 'calendar-01',
  datetime: 'clock-01',
  file: 'attachment-01',
  image: 'image-01',
  relation: 'link-01',
  repeater: 'layers-01',
}

function fresh() {
  return {
    name: '',
    slug: '',
    kind: 'collection',
    icon: 'database',
    description: '',
    title_field: '',
    fields: [],
    list_config: { page_size: 20, default_sort: '-created_at' },
    enabled: true,
    report_enabled: true,
    mention_enabled: false,
    access: { rate_limit_per_min: 20 },
    publish: { menu_parent: 'data.models', menu_sort: 50 },
    hooks: {},
  }
}

function initialColumns(draft) {
  const short = draft.fields.filter((f) => f.list_visible)
  const title = draft.title_field || draft.fields.find((f) => f.type === 'text')?.key
  const all = title
    ? [...draft.fields.filter((f) => f.key === title), ...draft.fields.filter((f) => f.key !== title)]
    : draft.fields
  return all.map((f, i) => ({
    key: f.key,
    label: '',
    visible:
      f.key === title ||
      (short.length ? f.list_visible : !['richtext', 'textarea', 'repeater'].includes(f.type) && i < 5),
    sortable: (!!f.indexed || !!f.unique) && sortable(f.type),
  }))
}

function withFieldKey(draft, index, field) {
  const previous = draft.fields[index].key
  const next = field.key
  const fields = draft.fields.map((f, i) => (i === index ? field : f))
  if (previous === next || !next) return { ...draft, fields }
  const config = draft.list_config
  const remap = (k) => (k === previous ? next : k)
  return {
    ...draft,
    title_field: remap(draft.title_field),
    fields: fields.map((f) =>
      f.visible_when?.field === previous ? { ...f, visible_when: { ...f.visible_when, field: next } } : f,
    ),
    list_config: {
      ...config,
      columns: config.columns?.map((c) => ({ ...c, key: remap(c.key) })),
      filter_fields: config.filter_fields?.map(remap),
      search_fields: config.search_fields?.map(remap),
      default_sort:
        config.default_sort?.replace(/^-/, '') === previous
          ? (config.default_sort.startsWith('-') ? '-' : '') + next
          : config.default_sort,
      views: config.views?.map((v) => ({
        ...v,
        filters: Object.fromEntries(Object.entries(v.filters || {}).map(([k, value]) => [remap(k), value])),
      })),
    },
  }
}

const entryActions = ['list', 'create', 'edit', 'delete', 'publish', 'export']
function findTreePath(nodes, target) {
  for (const node of nodes || []) {
    if (node.value === target) return [node.value]
    if (node.children?.length) {
      const sub = findTreePath(node.children, target)
      if (sub) return [node.value, ...sub]
    }
  }
  return null
}
const treePath = (nodes, target) => (!target ? [] : findTreePath(nodes, target) || [target])
const fullTypes = ['textarea', 'richtext', 'image', 'file', 'repeater']

export default function (runtime) {
  const k = kit(runtime)
  const { h, ui, admin, useState, useMemo, useRef, useLoad, usePage, style, button, field, input, number, select, toggle } = k
  const { empty, grid, stack } = k
  const FieldInspector = fieldEditor(runtime)
  const Preview = preview(runtime)
  const seg = (label, value, options, onChange) =>
    h(ui.LumiFormField, { label, key: label }, h(admin.LumiSegmented, { ariaLabel: label, fullWidth: true, value, options, onChange }))
  const icon = (name, size = 15) => h(ui.LumiIcon, { name, size })

  function Editor({ p, initial, meta }) {
    const { t } = p
    const [draft, setDraft] = useState(() => ({
      ...fresh(),
      ...initial,
      fields: (initial?.fields || []).map((f) => ({ ...f, _key: crypto.randomUUID(), _saved: true })),
    }))
    const [section, setSection] = useState('form')
    const [device, setDevice] = useState('desktop')
    const [chosen, setChosen] = useState(() => '')
    const [colKey, setColKey] = useState('')
    const [listTab, setListTab] = useState('column')
    const [deleting, setDeleting] = useState('')
    const lastRoles = useRef(null)

    const data = useMemo(() => clean(draft), [draft])
    const needLiveMode = section === 'list' ? 'list' : ''
    const live = useLoad(
      async (signal) => {
        if (!needLiveMode || !data.fields.length) return null
        const form = await api(p.lumi, 'data/preview-spec', 'POST', { mode: 'form', collection: data }, signal)
        return {
          compiled: await api(p.lumi, 'data/preview-spec', 'POST', { mode: 'list', collection: data }, signal),
          formSpec: form.spec,
        }
      },
      [data, needLiveMode, p.lumi],
      260,
    )

    const set = (key, value) => setDraft((d) => ({ ...d, [key]: value }))
    const patch = (key, values) => setDraft((d) => ({ ...d, [key]: { ...d[key], ...values } }))
    const lc = draft.list_config || {}
    const access = draft.access || {}
    const publish = draft.publish || {}
    const hooks = draft.hooks || {}
    const fields = draft.fields
    const labelOf = (key) => fields.find((f) => f.key === key)?.label || key
    const asOption = (f) => ({ value: f.key, label: f.label || f.key })

    const remove = () => {
      const key = fields.find((f) => f._key === deleting)?.key
      setDraft((d) => ({
        ...d,
        title_field: d.title_field === key ? '' : d.title_field,
        fields: d.fields
          .filter((f) => f._key !== deleting)
          .map((f) => (f.visible_when?.field === key ? { ...f, visible_when: undefined } : f)),
        list_config: {
          ...lc,
          columns: lc.columns?.filter((c) => c.key !== key),
          filter_fields: lc.filter_fields?.filter((x) => x !== key),
          search_fields: lc.search_fields?.filter((x) => x !== key),
          default_sort: lc.default_sort?.replace(/^-/, '') === key ? '-created_at' : lc.default_sort,
          views: lc.views?.map((v) => ({
            ...v,
            filters: Object.fromEntries(Object.entries(v.filters || {}).filter(([k]) => k !== key)),
          })),
        },
      }))
      if (chosen === deleting) setChosen('')
      setDeleting('')
    }
    const update = (i, f) => setDraft((d) => withFieldKey(d, i, f))

    /* 表单设计（基于 LumiDesigner 注册制布局设计器 + 真实 Lumi 表单控件实时预览） */
    const renderRealControl = (f) => {
      const opts = (f.options || []).map((o) => ({ value: String(o.value ?? ''), label: o.label || String(o.value ?? '') }))
      switch (f.type) {
        case 'textarea':
          return h(ui.LumiTextarea, { rows: f.rows || 4, value: '' })
        case 'richtext':
          return h(ui.LumiRichText, { rows: f.rows || 4, value: '' })
        case 'number':
        case 'money':
          return h(ui.LumiNumberInput, {
            value: null,
            prefix: f.prefix || undefined,
            suffix: f.suffix || undefined,
            precision: f.precision || undefined,
          })
        case 'boolean':
          return h(ui.LumiSwitch, { value: !!f.default })
        case 'select':
        case 'relation':
          return h(ui.LumiSelect, { value: '', options: opts })
        case 'multiselect':
          return h(ui.LumiMultiSelect, { value: [], options: opts })
        case 'date':
          return h(ui.LumiDatePicker, { value: '' })
        case 'datetime':
          return h(ui.LumiDateTimePicker, { value: '' })
        case 'file':
          return h(ui.LumiUpload, { value: [], multiple: !!f.multiple, maxFiles: f.max || (f.multiple ? 5 : 1) })
        case 'image':
          return h(ui.LumiImageGrid, { value: [], max: f.max || (f.multiple ? 6 : 1) })
        case 'repeater': {
          const subs = f.subfields?.length ? f.subfields : [{ key: 'item', label: t('value'), type: 'text' }]
          return h(
            ui.LumiRepeater,
            {
              value: [{}],
              layout: 'card',
              columns: subs.map((s) => ({ key: s.key, label: s.label || s.key, required: !!s.required })),
              duplicable: false,
            },
            h(
              ui.LumiRepeaterRow,
              { key: 'sample', index: 0 },
              subs.map((s) =>
                s.type === 'boolean'
                  ? h(ui.LumiSwitch, { key: s.key, value: false })
                  : s.type === 'number'
                    ? h(ui.LumiNumberInput, { key: s.key, value: null })
                    : s.type === 'select'
                      ? h(ui.LumiSelect, { key: s.key, value: '', options: [] })
                      : s.type === 'date'
                        ? h(ui.LumiDatePicker, { key: s.key, value: '' })
                        : h(ui.LumiInput, { key: s.key, value: '' }),
              ),
            ),
          )
        }
        default:
          return h(ui.LumiInput, { value: '' })
      }
    }

    const renderFieldCanvas = ({ node: f, selected }) =>
      h(
        'div',
        { className: 'cms-field-wrap' },
        !selected && h('code', { className: 'cms-field-key' }, f.key),
        h(
          'div',
          { className: 'cms-field-live', 'aria-hidden': true },
          h(
            ui.LumiFormField,
            {
              name: f.key,
              label: f.label || f.key,
              required: !!f.required,
              help: f.help || undefined,
              widget: f.type === 'boolean' ? 'Switch' : undefined,
            },
            renderRealControl(f),
          ),
        ),
      )

    const inspectorState = useRef(null)
    inspectorState.current = { fields, meta, update, p }

    const formRegistry = useMemo(() => {
      const renderInspectorTab = (tabKey) => ({ node }) => {
        const current = inspectorState.current
        const idx = node ? current.fields.findIndex((f) => f._key === node.id) : -1
        return idx >= 0
          ? h(FieldInspector, {
              key: current.fields[idx]._key + ':' + tabKey,
              p: current.p,
              f: current.fields[idx],
              set: (next) => current.update(idx, next),
              fields: current.fields,
              meta: current.meta,
              section: tabKey,
            })
          : null
      }
      return ui.createDesignerRegistry({
        groups: paletteGroups.map((group, order) => ({ id: group.key, label: t(group.key), order })),
        items: paletteGroups.flatMap((group, gIdx) =>
          group.items.map((type, iIdx) => ({
            type,
            label: t('type.' + type),
            group: group.key,
            icon: typeIcons[type],
            keywords: [type],
            order: gIdx * 100 + iIdx,
            defaultSpan: fullTypes.includes(type) ? 'full' : 'half',
            create: ({ nodes: current }) => {
              const id = crypto.randomUUID()
              return { ...makeField(type, current, t), id, _key: id }
            },
            getSpan: (node, dev) => (dev === 'phone' || node.width !== 'half' || node.type === 'richtext' ? 'full' : 'half'),
            renderCanvas: renderFieldCanvas,
          })),
        ),
        inspectors: [
          { id: 'basic', label: t('tabBasic'), order: 1, render: renderInspectorTab('basic') },
          { id: 'rules', label: t('tabRules'), order: 2, render: renderInspectorTab('rules') },
          { id: 'condition', label: t('tabCondition'), order: 3, render: renderInspectorTab('condition') },
        ],
        tools: [
          {
            id: 'width',
            slot: 'node-floating',
            order: 0,
            visible: ({ node, device: dev }) => !!node && node.type !== 'richtext' && dev !== 'phone',
            render: ({ node, designer }) => {
              const half = node.width === 'half'
              return h(
                'button',
                {
                  type: 'button',
                  className: 'cms-width-btn',
                  title: t('width') + ': ' + t(half ? 'full' : 'half'),
                  onClick: () =>
                    designer.update(node.id, (cur) => ({
                      ...cur,
                      width: half ? 'full' : 'half',
                    })),
                },
                half ? '50%' : '100%',
              )
            },
          },
          {
            id: 'duplicate',
            slot: 'node-floating',
            icon: 'copy',
            label: t('duplicate'),
            order: 1,
            onClick: ({ node, designer }) => node && designer.duplicate(node.id),
          },
          {
            id: 'delete',
            slot: 'node-floating',
            icon: 'delete-02',
            label: t('action.delete'),
            order: 2,
            onClick: ({ node }) => node && setDeleting(node.id),
          },
        ],
      })
    }, [t])

    const designerNodes = useMemo(() => fields.map((f) => ({ ...f, id: f._key })), [fields])
    const setDesignerNodes = (next) => set('fields', next.map(({ id, ...rest }) => ({ ...rest, _key: rest._key || id })))

    const formDevices = useMemo(
      () => [
        { value: 'desktop', label: t('desktop'), icon: 'computer', width: '48rem', columns: 2 },
        { value: 'phone', label: t('phone'), icon: 'smart-phone-01', width: '25rem', columns: 1 },
      ],
      [t],
    )

    const dropIntoHalfSlot = ({ source, type, nodeId, afterNodeId }) => {
      const current = fields.slice()
      const afterIdx = current.findIndex((f) => f._key === afterNodeId)
      if (afterIdx < 0) return
      if (source === 'palette' && type) {
        const created = {
          ...makeField(type, current, t),
          _key: crypto.randomUUID(),
          width: type === 'richtext' ? 'full' : 'half',
        }
        current.splice(afterIdx + 1, 0, created)
        set('fields', current)
        setChosen(created._key)
        return
      }
      if (source === 'node' && nodeId) {
        const fromIdx = current.findIndex((f) => f._key === nodeId)
        if (fromIdx < 0 || fromIdx === afterIdx) return
        const [moving] = current.splice(fromIdx, 1)
        const updated = {
          ...moving,
          width: moving.type === 'richtext' ? 'full' : 'half',
        }
        const insertAt = current.findIndex((f) => f._key === afterNodeId) + 1
        current.splice(insertAt, 0, updated)
        set('fields', current)
        setChosen(updated._key)
      }
    }

    const formSection = h(ui.LumiDesigner, {
      registry: formRegistry,
      nodes: designerNodes,
      onChange: setDesignerNodes,
      selectedId: chosen || null,
      onSelect: (id) => setChosen(id || ''),
      onDropIntoSlot: dropIntoHalfSlot,
      dropHint: t('dropHere'),
      slotDropHint: t('dropHalfSlot'),
      duplicateNode: (node, current) => {
        const id = crypto.randomUUID()
        return { ...structuredClone(node), id, _key: id, _saved: false, key: makeField(node.type, current, t).key }
      },
      paletteTitle: t('palette'),
      searchPlaceholder: t('searchPalette'),
      canvasTitle: t('canvas'),
      emptyTitle: t('fields'),
      emptyDescription: t('emptyFields'),
      inspectorTitle: t('properties'),
      inspectorEmptyTitle: t('pickField'),
      devices: formDevices,
      device,
      onDeviceChange: setDevice,
    })

    /* 列表设计 */
    const stored = lc.columns?.length ? lc.columns : initialColumns(draft)
    const columns = [
      ...stored.filter((c) => fields.some((f) => f.key === c.key)),
      ...fields.filter((f) => !stored.some((c) => c.key === f.key)).map((f) => ({ key: f.key, label: '', visible: false })),
    ]
    const filterFields = lc.filter_fields ?? fields.filter((f) => f.filterable).map((f) => f.key)
    const writeColumns = (next) => patch('list_config', { columns: next })
    const editColumn = (key, change) => writeColumns(columns.map((c) => (c.key === key ? { ...c, ...change } : c)))
    const activeKey = columns.some((c) => c.key === colKey) ? colKey : columns[0]?.key
    const activeCol = columns.find((c) => c.key === activeKey)
    const activeField = fields.find((f) => f.key === activeKey)

    const columnList = h(
      admin.LumiDashboardCard,
      { title: t('displayColumns'), action: h('span', { className: 'cms-muted' }, columns.filter((c) => c.visible !== false).length + ' / ' + columns.length) },
      h(
        ui.LumiScrollArea,
        { className: 'cms-scroll' },
        h(
          'div',
          { className: 'cms-scroll-inner' },
          !columns.length
            ? h('div', { className: 'cms-empty-center' }, h(ui.LumiEmpty, { size: 'sm', surface: 'plain', title: t('emptyFields') }))
            : h(ui.LumiSortableList, {
                className: 'cms-col-list',
                items: columns,
                getKey: (c) => c.key,
                onReorder: (_from, _to, next) => writeColumns(next),
                renderItem: ({ item: c }) =>
                  h(
                    'div',
                    {
                      className: 'cms-col-row' + (c.key === activeKey ? ' is-active' : '') + (c.visible === false ? ' is-off' : ''),
                      onClick: () => {
                        setColKey(c.key)
                        setListTab('column')
                      },
                    },
                    h('span', { className: 'cms-grip' }, icon('drag-drop-vertical', 14)),
                    h('strong', null, c.label || labelOf(c.key)),
                    filterFields.includes(c.key) && h('span', { className: 'cms-col-filter' }, icon('filter', 13)),
                    h('code', null, c.key),
                    h(
                      'span',
                      {
                        onPointerDown: (e) => e.stopPropagation(),
                        onClick: (e) => e.stopPropagation(),
                      },
                      h(ui.LumiSwitch, { value: c.visible !== false, ariaLabel: t('show'), onChange: (v) => editColumn(c.key, { visible: v }) }),
                    ),
                  ),
              }),
        ),
      ),
    )

    const sortKey = (lc.default_sort || '-created_at').replace(/^-/, '')
    const descending = (lc.default_sort || '-created_at').startsWith('-')
    const viewChoices = [{ value: 'status', label: t('status') }, ...fields.filter((f) => indexable(f.type)).map(asOption)]
    const statusValues = draft.kind === 'form' ? ['pending', 'processed', 'ignored'] : ['published', 'draft', 'archived']
    const statusOptions = statusValues.map((v) => ({ value: v, label: t('status.' + v) }))
    const views = lc.views || []
    const setViews = (next) => patch('list_config', { views: next })
    const editView = (idx, change) => setViews(views.map((v, i) => (i === idx ? { ...v, ...change } : v)))
    const nextViewKey = () => {
      let n = views.length + 1
      while (views.some((v) => v.key === 'view_' + n)) n++
      return 'view_' + n
    }
    const viewsEditor = field(
      t('views'),
      h(
        ui.LumiRepeater,
        {
          value: views,
          layout: 'card',
          columns: [
            { key: 'label', label: t('label') },
            { key: 'key', label: t('key') },
            { key: 'filters', label: t('conditions'), span: 2 },
          ],
          ariaLabel: t('views'),
          newRow: { key: nextViewKey(), label: '', filters: { status: statusValues[0] } },
          duplicable: false,
          onChange: setViews,
        },
        views.map((view, vi) => {
          const entries = Object.entries(view.filters || {})
          const writeEntries = (nextEntries) =>
            editView(vi, { filters: Object.fromEntries(nextEntries.filter(([k]) => k)) })
          const addCond = () => {
            const nextKey = viewChoices.find((x) => !(x.value in (view.filters || {})))?.value || 'status'
            writeEntries([...entries, [nextKey, nextKey === 'status' ? statusValues[0] : '']])
          }
          return h(
            ui.LumiRepeaterRow,
            { key: view.key + '_' + vi, index: vi },
            h(ui.LumiInput, {
              size: 'sm',
              value: view.label || '',
              ariaLabel: t('label'),
              onChange: (v) => editView(vi, { label: v }),
            }),
            h(ui.LumiInput, {
              size: 'sm',
              value: view.key || '',
              ariaLabel: t('key'),
              onChange: (v) => editView(vi, { key: v }),
            }),
            h(
              'div',
              { className: 'cms-view-conds' },
              entries.map(([k, val], ci) => {
                const targetField = fields.find((f) => f.key === k)
                const valOptions =
                  k === 'status'
                    ? statusOptions
                    : targetField?.options?.length
                      ? targetField.options.map((o) => ({ value: String(o.value), label: o.label }))
                      : null
                return h(
                  'div',
                  { key: k + '_' + ci, className: 'cms-view-cond' },
                  h(ui.LumiSelect, {
                    size: 'sm',
                    value: k,
                    options: viewChoices,
                    ariaLabel: t('key'),
                    onChange: (nk) => writeEntries(entries.map((e, j) => (j === ci ? [nk, nk === 'status' ? statusValues[0] : ''] : e))),
                  }),
                  valOptions
                    ? h(ui.LumiSelect, {
                        size: 'sm',
                        value: String(val ?? ''),
                        options: valOptions,
                        ariaLabel: t('value'),
                        onChange: (nv) => writeEntries(entries.map((e, j) => (j === ci ? [k, nv] : e))),
                      })
                    : h(ui.LumiInput, {
                        size: 'sm',
                        value: String(val ?? ''),
                        ariaLabel: t('value'),
                        onChange: (nv) => writeEntries(entries.map((e, j) => (j === ci ? [k, nv] : e))),
                      }),
                  button('', () => writeEntries(entries.filter((_, j) => j !== ci)), {
                    icon: 'cancel-01',
                    appearance: 'ghost',
                    shape: 'square',
                    size: 'sm',
                    ariaLabel: t('action.delete'),
                  }),
                )
              }),
              button(t('conditions'), addCond, { icon: 'plus', appearance: 'dashed', size: 'sm', className: 'w-full' }),
            ),
          )
        }),
      ),
    )

    const listSettings = h(
      'div',
      { className: 'cms-stack-sm' },
      select(
        t('searchFields'),
        lc.search_fields || [],
        fields.filter((f) => ['text', 'select'].includes(f.type)).map(asOption),
        (v) => patch('list_config', { search_fields: v }),
        true,
      ),
      grid(
        select(t('sort'), sortKey, [...fields.filter((f) => sortable(f.type)).map(asOption), { value: 'created_at', label: t('created') }], (v) =>
          patch('list_config', { default_sort: (descending ? '-' : '') + v }),
        ),
        seg(t('direction'), descending ? 'desc' : 'asc', [
          { value: 'desc', label: t('descending') },
          { value: 'asc', label: t('ascending') },
        ], (v) => patch('list_config', { default_sort: (v === 'desc' ? '-' : '') + sortKey })),
      ),
      seg(t('pageSize'), String(lc.page_size || 20), ['10', '20', '50', '100'].map((v) => ({ value: v, label: v })), (v) =>
        patch('list_config', { page_size: Number(v) }),
      ),
      toggle(t('showExport'), lc.show_export, (v) => patch('list_config', { show_export: v })),
      select(t('rowActions'), lc.row_actions || ['edit', 'delete'], ['edit', 'copy', 'delete'].map((v) => ({ value: v, label: t('action.' + v) })), (v) =>
        patch('list_config', { row_actions: v }),
      true),
      select(
        t('bulkActions'),
        lc.bulk_actions || [],
        ['delete', ...(draft.kind === 'form' ? ['pending', 'processed', 'ignored'] : ['published', 'draft', 'archived'])].map((v) => ({
          value: v,
          label: t(v === 'delete' ? 'bulk.delete' : 'bulk.status.' + v),
        })),
        (v) => patch('list_config', { bulk_actions: v }),
        true,
      ),
      viewsEditor,
    )

    const columnProps = activeCol
      ? h(
          'div',
          { className: 'cms-stack-sm' },
          input(t('columnLabel'), activeCol.label, (v) => editColumn(activeKey, { label: v }), { placeholder: labelOf(activeKey) }),
          seg(t('align'), activeCol.align || 'left', choices(['left', 'center', 'right'], (k) => t('align.' + k)), (v) =>
            editColumn(activeKey, { align: v }),
          ),
          number(t('width'), activeCol.width ?? null, (v) => editColumn(activeKey, { width: v }), { min: 0, max: 1200, placeholder: t('auto') }),
          activeField && sortable(activeField.type) && toggle(t('sortable'), activeCol.sortable, (v) => editColumn(activeKey, { sortable: v })),
          toggle(t('fixed'), activeCol.fixed === 'left', (v) => editColumn(activeKey, { fixed: v ? 'left' : '' })),
          activeField &&
            indexable(activeField.type) &&
            toggle(t('asFilter'), filterFields.includes(activeKey), (v) =>
              patch('list_config', { filter_fields: v ? [...filterFields, activeKey] : filterFields.filter((x) => x !== activeKey) }),
            ),
        )
      : h('div', { className: 'cms-empty-center' }, h(ui.LumiEmpty, { size: 'sm', surface: 'plain', title: t('emptyFields') }))

    const listInspector = h(
      ui.LumiCard,
      null,
      h(
        'div',
        { className: 'cms-panel-head' },
        h(admin.LumiSegmented, {
          ariaLabel: t('listDesign'),
          fullWidth: true,
          value: listTab,
          options: [
            { value: 'column', label: t('columnProps') },
            { value: 'list', label: t('listSettings') },
          ],
          onChange: setListTab,
        }),
      ),
      h(
        ui.LumiScrollArea,
        { className: 'cms-scroll' },
        h('div', { className: 'cms-scroll-inner' }, listTab === 'column' ? columnProps : listSettings),
      ),
    )

    const previewTitle = draft.name || t('listPreview')
    const listSection = h(
      'div',
      { className: 'cms-studio' },
      columnList,
      h(
        ui.LumiCard,
        null,
        h(
          ui.LumiScrollArea,
          { className: 'cms-scroll' },
          h(
            'div',
            { className: 'cms-scroll-inner' },
            !fields.length
              ? h(
                  'div',
                  { className: 'cms-empty-center' },
                  empty(t('listPreview'), t('noSchema'), button(t('formDesign'), () => setSection('form'), { size: 'sm' })),
                )
              : live.error
                ? h('div', { className: 'cms-empty-center' }, empty(t('loadingFailed'), live.error))
                : live.data
                  ? h(Preview, {
                      p,
                      ...live.data,
                      title: previewTitle,
                      selectedCol: activeKey,
                      selectableCols: columns.map((c) => c.key),
                      onSelectCol: (key) => {
                        setColKey(key)
                        setListTab('column')
                      },
                    })
                  : h(
                      'div',
                      { className: 'cms-list-stage' },
                      h(admin.LumiListPage, {
                        title: previewTitle,
                        grid: {
                          loading: true,
                          rows: [],
                          columns: columns.filter((c) => c.visible !== false).map((c) => ({ field: c.key, label: c.label || labelOf(c.key) })),
                          rowKey: 'id',
                          page: 1,
                          pageSize: 20,
                          total: 0,
                          onPageChange: () => {},
                        },
                      }),
                    ),
          ),
        ),
      ),
      listInspector,
    )

    /* 权限与发布 */
    const titleChoices = fields.filter((f) => sortable(f.type)).map(asOption)
    const roleRules = access.roles || []
    const byRole = roleRules.length > 0
    // A matrix can only narrow the route permissions a role already holds.
    const globalGrant = { list: 'list', create: 'create', edit: 'edit', delete: 'delete', publish: 'edit', export: 'list' }
    const granted = (roleId, act) => {
      const own = meta.grants?.[roleId]
      return !own || own.includes('*') || own.includes('data.entry.' + globalGrant[act])
    }
    const setRoles = (next) => patch('access', { roles: next })
    const editRole = (roleId, change) =>
      setRoles(roleRules.map((r) => (r.role_id === roleId ? { ...r, ...change(r) } : r)))
    // Switching role control off and on again within one edit restores the matrix.
    const toggleByRole = (on) => {
      if (!on) lastRoles.current = roleRules
      setRoles(
        on
          ? lastRoles.current?.length
            ? lastRoles.current
            : meta.roles.map((r) => ({ role_id: r.value, actions: entryActions.filter((a) => granted(r.value, a)), scope: '' }))
          : [],
      )
    }
    const scopeChoices = ['', 'all', 'department', 'self', 'published'].map((v) => ({ value: v, label: t('scope.' + (v || 'default')) }))
    const matrixColumns = [
      { field: 'label', label: t('role') },
      ...entryActions.map((a) => ({ field: 'act_' + a, label: t('act.' + a), align: 'center' })),
      { field: 'scope', label: t('scope'), width: '10rem' },
    ]
    const matrixCard = h(
      admin.LumiDashboardCard,
      {
        title: t('roleAccess'),
        flush: meta.roles.length > 0,
        action: h(ui.LumiSwitch, { value: byRole, ariaLabel: t('byRole'), onChange: toggleByRole, disabled: !meta.roles.length }),
      },
      !meta.roles.length
        ? h(ui.LumiEmpty, { size: 'sm', surface: 'plain', title: t('noRoles') })
        : h(ui.LumiTable, {
            className: 'cms-matrix-table',
            columns: matrixColumns,
            rows: meta.roles,
            rowKey: 'value',
            renderCell: (role, column) => {
              if (column.field === 'label') return role.label
              const rule = roleRules.find((r) => r.role_id === role.value)
              const acts = rule?.actions || []
              if (column.field === 'scope') {
                return h(
                  'div',
                  { className: 'cms-matrix-scope' },
                  h(ui.LumiSelect, {
                    size: 'sm',
                    ariaLabel: role.label + ' ' + t('scope'),
                    value: rule?.scope || '',
                    options: scopeChoices,
                    disabled: !byRole || !acts.length,
                    onChange: (v) => (rule ? editRole(role.value, () => ({ scope: v })) : setRoles([...roleRules, { role_id: role.value, actions: [], scope: v }])),
                  }),
                )
              }
              const a = column.field.slice(4)
              const allowed = granted(role.value, a)
              const on = byRole ? !!rule && acts.includes(a) && allowed : allowed
              return h(
                'span',
                { title: allowed ? undefined : t('noGlobalGrant') },
                h(ui.LumiCheckbox, {
                  value: on,
                  ariaLabel: role.label + ' ' + t('act.' + a),
                  disabled: !byRole || !allowed,
                  onChange: () => {
                    // Every other action works on rows the role can view.
                    let next
                    if (on) next = a === 'list' ? [] : acts.filter((x) => x !== a)
                    else next = a === 'list' || acts.includes('list') ? [...acts, a] : ['list', ...acts, a]
                    if (rule) editRole(role.value, () => ({ actions: next }))
                    else setRoles([...roleRules, { role_id: role.value, actions: next, scope: '' }])
                  },
                }),
              )
            },
          }),
    )
    const fieldRoles = byRole ? meta.roles.filter((r) => roleRules.find((x) => x.role_id === r.value)?.actions?.length) : meta.roles
    const modeChoices = ['', 'readonly', 'hidden'].map((v) => ({ value: v, label: t('fieldMode.' + (v || 'editable')) }))
    const setFieldMode = (i, roleId, mode) => {
      const f = fields[i]
      const rest = (f.roles || []).filter((r) => r.role_id !== roleId)
      update(i, { ...f, roles: mode ? [...rest, { role_id: roleId, mode }] : rest })
    }
    const fieldAccessColumns = [
      { field: '_field', label: t('field') },
      ...fieldRoles.map((r) => ({ field: 'role_' + r.value, label: r.label, width: '10rem' })),
    ]
    const fieldCard =
      meta.roles.length > 0 &&
      fields.length > 0 &&
      h(
        admin.LumiDashboardCard,
        { title: t('fieldAccess'), flush: true },
        h(ui.LumiTable, {
          className: 'cms-matrix-table',
          columns: fieldAccessColumns,
          rows: fields,
          rowKey: '_key',
          renderCell: (f, column, i) => {
            if (column.field === '_field') return f.label || f.key
            const roleId = column.field.slice(5)
            const r = fieldRoles.find((item) => String(item.value) === roleId)
            return h(
              'div',
              { className: 'cms-matrix-scope' },
              h(ui.LumiSelect, {
                size: 'sm',
                ariaLabel: (f.label || f.key) + ' ' + (r?.label || roleId),
                value: (f.roles || []).find((x) => String(x.role_id) === roleId)?.mode || '',
                options: modeChoices,
                onChange: (v) => setFieldMode(i, r ? r.value : roleId, v),
              }),
            )
          },
        }),
      )
    const accessSection = h(
      'div',
      { className: 'cms-split' },
      stack(
        matrixCard,
        fieldCard,
        h(
          admin.LumiDashboardCard,
          { title: t('access') },
          h(
            'div',
            { className: 'cms-stack-sm' },
            toggle(t('dataScope'), access.data_scope_enabled, (v) => patch('access', { data_scope_enabled: v })),
            toggle(t('publicRead'), access.public_read, (v) => patch('access', { public_read: v })),
            draft.kind === 'form' &&
              toggle(t('publicSubmit'), access.public_submit, (v) => patch('access', { public_submit: v })),
            draft.kind === 'form' &&
              access.public_submit &&
              grid(
                number(t('rateLimit'), access.rate_limit_per_min || 20, (v) => patch('access', { rate_limit_per_min: v })),
                input(t('successMessage'), access.submit_success_message, (v) => patch('access', { submit_success_message: v })),
              ),
          ),
        ),
        h(
          admin.LumiDashboardCard,
          { title: t('notify') },
          stack(
            grid(
              select(t('notifyRoles'), hooks.notify_role_ids || [], meta.roles, (v) => patch('hooks', { notify_role_ids: v }), true),
              select(t('notifyAdmins'), hooks.notify_admin_ids || [], meta.admins, (v) => patch('hooks', { notify_admin_ids: v }), true),
            ),
            input(t('webhook'), hooks.webhook_url, (v) => patch('hooks', { webhook_url: v })),
          ),
        ),
      ),
      h(
        admin.LumiDashboardCard,
        { title: t('model') },
        stack(
          input(t('name'), draft.name, (v) => set('name', v)),
          h(
            'div',
            { className: 'cms-stack-xs' },
            input(t('slug'), draft.slug, (v) => set('slug', v), { readonly: !!initial?.id }),
            !initial?.id && h('span', { className: 'cms-muted' }, t('lockedAfterSave')),
          ),
          grid(
            select(t('kind'), draft.kind, choices(kinds, (x) => t('kind.' + x)), (v) =>
              setDraft((d) => ({ ...d, kind: v, access: { ...d.access, public_submit: v === 'form' && d.access?.public_submit } })),
            ),
            input(t('icon'), draft.icon, (v) => set('icon', v)),
          ),
          select(t('titleField'), draft.title_field || '', [{ value: '', label: t('auto') }, ...titleChoices], (v) => set('title_field', v)),
          input(t('description'), draft.description, (v) => set('description', v)),
          h('div', { className: 'cms-rule' }),
          h(
            'div',
            { className: 'cms-stack-sm' },
            toggle(t('publish'), publish.enabled, (v) => patch('publish', { enabled: v })),
            publish.enabled &&
              grid(
                field(
                  t('menuParent'),
                  h(ui.LumiCascader, {
                    options: meta.parents || [],
                    value: treePath(meta.parents || [], publish.menu_parent || 'data.models'),
                    changeOnSelect: true,
                    onChange: (path) => patch('publish', { menu_parent: path.at(-1) || '' }),
                    ariaLabel: t('menuParent'),
                  }),
                ),
                number(t('menuSort'), publish.menu_sort ?? 50, (v) => patch('publish', { menu_sort: v })),
              ),
            toggle(t('reportEnabled'), draft.report_enabled !== false, (v) => set('report_enabled', v)),
            toggle(t('mentionEnabled'), !!draft.mention_enabled, (v) => set('mention_enabled', v)),
          ),
        ),
      ),
    )

    const save = () => {
      if (!draft.name.trim() || !draft.slug.trim()) {
        setSection('access')
        p.toast.open({ tone: 'warning', message: t('needBasics') })
        return
      }
      return p.act(async () => {
        const id = initial?.id
        await api(p.lumi, 'data/collections' + (id ? '/' + id : ''), id ? 'PUT' : 'POST', data)
        p.toast.open({ tone: 'success', message: t('saved') })
        if (!id) p.close('/data/collections')
      })
    }

    return h(
      runtime.React.Fragment,
      null,
      h(
        admin.LumiPage,
        { stack: true, fill: section !== 'access' },
        style(),
        h(admin.LumiPageHeader, {
          title: draft.name || initial?.name || t('builder'),
          center: h(admin.LumiSegmented, {
            ariaLabel: t('builder'),
            value: section,
            options: [
              { value: 'form', label: t('formDesign') },
              { value: 'list', label: t('listDesign') },
              { value: 'access', label: t('accessPublish') },
            ],
            onChange: setSection,
          }),
          actions: button(t('save'), save, { appearance: 'solid', loading: p.busy, disabled: !fields.length }),
        }),
        section === 'form' ? formSection : section === 'list' ? listSection : accessSection,
      ),
      h(ui.LumiDialog, {
        open: !!deleting,
        title: t('confirmDelete'),
        description: fields.find((x) => x._key === deleting)?.label,
        tone: 'danger',
        onOpenChange: (v) => {
          if (!v) setDeleting('')
        },
        onConfirm: remove,
        confirmText: t('action.delete'),
        cancelText: t('cancel'),
      }),
    )
  }

  return function Builder({ params = {}, query = {} }) {
    const p = usePage()
    const id = params.id || query.id
    const dict = p.can('system.dictionary.list')
    const collectionsAccess = p.can('data.collection.list')
    const rolesAccess = p.can('system.role.list')
    const adminsAccess = p.can('system.administrator.list')
    const load = useLoad(
      async (signal) => {
        const optional = (allowed, url) =>
          allowed
            ? api(p.lumi, url, 'GET', undefined, signal)
                .then(rowsOf)
                .catch(() => [])
            : Promise.resolve([])
        const [initial, parents, dictionaries, collections, resources, roles, admins] = await Promise.all([
          id ? api(p.lumi, 'data/collections/' + id, 'GET', undefined, signal) : null,
          optional(true, 'data/menu-parents'),
          optional(dict, 'system/dictionaries'),
          optional(collectionsAccess, 'data/collections?pageSize=200'),
          optional(true, 'data/resources'),
          optional(rolesAccess, 'roles?pageSize=200'),
          optional(adminsAccess, 'administrators?pageSize=200'),
        ])
        const opts = (rows) => rows.map((r) => ({ value: r.id, label: r.name || r.username || String(r.id) }))
        return {
          initial,
          meta: {
            parents: parents.length ? parents : [{ value: 'data.models', label: p.t('title') }],
            dictionaries: dictionaries.map((x) => ({ value: x.code, label: x.name })),
            collections: collections.map((x) => ({
              value: x.slug,
              label: x.name,
              description: x.slug,
              icon: x.icon || 'database',
              fields: (x.fields || [])
                .filter((f) => ['text', 'number', 'money', 'select', 'date', 'datetime'].includes(f.type))
                .map((f) => ({ value: f.key, label: f.label || f.key, description: f.key })),
            })),
            resources: resources.map((x) => ({
              value: x.path,
              label: x.label,
              description: x.path,
              icon: x.icon || 'database',
              labelField: x.label_field || 'name',
              fields: x.fields || [],
            })),
            roles: opts(roles),
            grants: Object.fromEntries(roles.map((r) => [r.id, r.permissions || []])),
            admins: opts(admins),
          },
        }
      },
      [p.lumi, id, dict, collectionsAccess, rolesAccess, adminsAccess],
    )
    if (load.loading) return h(admin.LumiLoadingState)
    return load.error
      ? empty(p.t('loadingFailed'), load.error, button(p.t('retry'), load.reload))
      : h(Editor, { key: id || 'new', p, ...load.data })
  }
}
