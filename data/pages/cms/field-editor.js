import { choices, compatibleTypes, fieldTypes, kit } from './shared.js'
const supportedSubfields = ['text', 'number', 'select', 'boolean', 'date']
const scalarTypes = ['text', 'number', 'money', 'boolean', 'select', 'relation', 'date', 'datetime']
export const sortable = (type) => scalarTypes.includes(type)
export const indexable = (type) => sortable(type) || type === 'multiselect'

export function makeField(type, fields, t) {
  let i = 1
  while (fields.some((f) => f.key === type + '_' + i)) i++
  return {
    key: type + '_' + i,
    label: t('type.' + type),
    type,
    width: ['textarea', 'richtext', 'image', 'file', 'repeater'].includes(type) ? 'full' : 'half',
    public: true,
    list_visible: !['repeater', 'richtext', 'textarea', 'file', 'image'].includes(type),
    ...(['select', 'multiselect'].includes(type)
      ? { options: [{ label: t('value') + ' 1', value: '1' }] }
      : {}),
    ...(type === 'repeater'
      ? { subfields: [{ key: 'item', label: t('value'), type: 'text', public: true }] }
      : {}),
  }
}

export function fieldEditor(runtime) {
  const { h, ui, admin, useState, input, number, select, field, toggle, grid, stack, repeater } = kit(runtime)
  return function FieldInspector({ p, f, set, fields, meta, section }) {
    const { t } = p
    const [tab, setTab] = useState('basic')
    const [relSource, setRelSource] = useState(() => (f.relation?.resource ? 'resource' : 'collection'))
    const [customResource, setCustomResource] = useState(false)
    const activeTab = section || tab
    const validation = f.validation || {}
    const c = f.visible_when
    const prop = (k, v) => set({ ...f, [k]: v })
    const rule = (k, v) => prop('validation', { ...validation, [k]: v })
    const str = (k) => input(t(k), f[k], (v) => prop(k, v))
    const check = (k) => toggle(t(k), f[k], (v) => prop(k, v))
    const fieldChoices = fields
      .filter((x) => x !== f && x.key !== f.key)
      .map((x) => ({ value: x.key, label: x.label || x.key }))
    const setCondition = (key, v) => prop('visible_when', { ...c, [key]: v })
    const asValue = (v, type) =>
      type === 'boolean'
        ? v === true || v === 'true'
        : ['number', 'money', 'relation'].includes(type) && v !== ''
          ? Number(v)
          : v
    const dependencyType = fields.find((x) => x.key === c?.field)?.type
    const toneOptions = choices(['neutral', 'primary', 'info', 'success', 'warning', 'danger', 'brand'], (x) =>
      t('tone.' + x),
    )
    const options = (row, update) => {
      const list = row.options || []
      const edit = (i, patch) => update({ options: list.map((x, j) => (j === i ? { ...x, ...patch } : x)) })
      return field(
        t('options'),
        h(
          ui.LumiRepeater,
          {
            value: list,
            layout: 'card',
            columns: [
              { key: 'value', label: t('value') },
              { key: 'label', label: t('optionLabel') },
              { key: 'tone', label: t('tone'), span: 2 },
            ],
            ariaLabel: t('options'),
            newRow: { value: String(list.length + 1), label: t('value') + ' ' + (list.length + 1), tone: 'neutral' },
            duplicable: false,
            onChange: (v) => update({ options: v }),
          },
          list.map((o, i) =>
            h(
              ui.LumiRepeaterRow,
              { key: 'opt_' + i, index: i },
              h(ui.LumiInput, { size: 'sm', value: o.value ?? '', ariaLabel: t('value'), onChange: (v) => edit(i, { value: v }) }),
              h(ui.LumiInput, { size: 'sm', value: o.label ?? '', ariaLabel: t('optionLabel'), onChange: (v) => edit(i, { label: v }) }),
              h(ui.LumiSelect, { size: 'sm', value: o.tone || 'neutral', options: toneOptions, ariaLabel: t('tone'), onChange: (v) => edit(i, { tone: v }) }),
            ),
          ),
        ),
      )
    }
    const typedDefault = [
      'number', 'money', 'boolean', 'text', 'textarea', 'richtext', 'select', 'date', 'datetime',
    ].includes(f.type)

    // A new type keeps the shared settings and drops the ones it cannot use;
    // they would be invisible in this panel yet still saved and validated.
    const changeType = (type) => {
      if (type === f.type) return
      const base = makeField(type, [], t)
      const keep = (types, value) => (types.includes(type) ? value : undefined)
      const kin = compatibleTypes(f.type).includes(type)
      set({
        ...f,
        type,
        default: kin ? f.default : undefined,
        validation: kin ? f.validation : undefined,
        options: keep(['select', 'multiselect'], f.options || base.options),
        dictionary: keep(['select', 'multiselect'], f.dictionary),
        subfields: keep(['repeater'], f.subfields || base.subfields),
        relation: keep(['relation'], f.relation),
        rows: keep(['textarea', 'richtext'], f.rows),
        precision: keep(['number', 'money'], f.precision),
        prefix: keep(['number', 'money'], f.prefix),
        suffix: keep(['number', 'money'], f.suffix),
        accept: keep(['file', 'image'], f.accept),
        max: keep(['file', 'image'], f.max),
        multiple: keep(['file', 'image', 'relation'], f.multiple),
        indexed: indexable(type) ? f.indexed : undefined,
        unique: indexable(type) ? f.unique : undefined,
        filterable: indexable(type) ? f.filterable : undefined,
        width: type === 'richtext' ? 'full' : f.width,
      })
    }
    const basicPanel = h(
      'div',
      { className: 'cms-stack-sm' },
      select(t('type'), f.type, choices(fieldTypes, (x) => t('type.' + x)), changeType),
      str('label'),
      // Entries keep their values under a saved field's key; renaming it would orphan them.
      h(
        'div',
        { className: 'cms-stack-xs', key: 'key' },
        input(t('key'), f.key, (v) => prop('key', v), { readonly: !!f._saved }),
        !f._saved && h('span', { className: 'cms-muted' }, t('lockedAfterSave')),
      ),
      str('help'),
      typedDefault &&
        (f.type === 'boolean'
          ? toggle(t('default'), f.default, (v) => prop('default', v))
          : ['number', 'money'].includes(f.type)
            ? number(t('default'), f.default, (v) => prop('default', v))
            : input(t('default'), f.default, (v) => prop('default', v))),
      h(
        'div',
        { className: 'cms-stack-sm', key: 'switches' },
        check('required'),
        (() => {
          const isSystemRelation = f.type === 'relation' && !!f.relation?.resource
          return toggle(t('public'), isSystemRelation ? false : f.public, (v) => prop('public', v), {
            disabled: isSystemRelation,
          })
        })(),
        indexable(f.type) && check('indexed'),
        indexable(f.type) && check('unique'),
      ),
    )

    const rulesPanel = h(
      'div',
      { className: 'cms-stack-sm' },
      ['textarea', 'richtext'].includes(f.type) &&
        number(t('rows'), f.rows, (v) => prop('rows', v), { min: 1 }),
      ['text', 'textarea', 'richtext', 'money', 'number'].includes(f.type) &&
        grid(
          number(t('min'), validation.min, (v) => rule('min', v)),
          number(t('max'), validation.max, (v) => rule('max', v)),
        ),
      ['text', 'textarea'].includes(f.type) &&
        stack(
          select(
            t('format'),
            validation.format || '',
            [
              { value: '', label: t('format.none') },
              ...choices(['email', 'phone', 'url'], (x) => t('format.' + x)),
            ],
            (v) => rule('format', v),
          ),
          input(t('pattern'), validation.pattern, (v) => rule('pattern', v)),
        ),
      ['number', 'money'].includes(f.type) &&
        stack(
          number(t('precision'), f.precision, (v) => prop('precision', v), { min: 0, max: 15 }),
          grid(str('prefix'), str('suffix')),
        ),
      ['file', 'image'].includes(f.type) &&
        stack(
          str('accept'),
          check('multiple'),
          number(t('maxFiles'), f.max, (v) => prop('max', v), { min: 1 }),
        ),
      ['select', 'multiselect'].includes(f.type) &&
        stack(
          meta.dictionaries.length
            ? select(
                t('dictionary'),
                f.dictionary || '',
                [{ value: '', label: t('format.none') }, ...meta.dictionaries],
                (v) => prop('dictionary', v),
              )
            : str('dictionary'),
          !f.dictionary && options(f, (patch) => set({ ...f, ...patch })),
        ),
      f.type === 'relation' &&
        (() => {
          const resources = meta.resources || []
          const relMode = f.relation?.resource ? 'resource' : f.relation?.collection ? 'collection' : relSource
          const matchedResource = resources.find((r) => r.value === f.relation?.resource)
          const usingCustomResource = relMode === 'resource' && (customResource || (!!f.relation?.resource && !matchedResource))
          const selectedCollection = (meta.collections || []).find((x) => x.value === f.relation?.collection)
          const dedupeOptions = (list) => {
            const seen = new Set()
            return list.filter((item) => {
              if (!item || !item.value || seen.has(item.value)) return false
              seen.add(item.value)
              return true
            })
          }
          const collectionLabelOptions = selectedCollection?.fields?.length
            ? dedupeOptions([
                { value: 'title', label: t('titleField'), description: 'title' },
                ...selectedCollection.fields,
                ...(f.relation?.label_field ? [{ value: f.relation.label_field, label: f.relation.label_field }] : []),
              ])
            : []
          const resourceLabelOptions = matchedResource?.fields?.length
            ? dedupeOptions([
                ...matchedResource.fields.map((name) => ({ value: name, label: name })),
                ...(f.relation?.label_field ? [{ value: f.relation.label_field, label: f.relation.label_field }] : []),
              ])
            : []
          return stack(
            field(
              t('relationSource'),
              h(admin.LumiSegmented, {
                ariaLabel: t('relationSource'),
                fullWidth: true,
                value: relMode,
                options: [
                  { value: 'collection', label: t('relationSourceCollection') },
                  { value: 'resource', label: t('relationSourceResource') },
                ],
                onChange: (next) => {
                  setRelSource(next)
                  setCustomResource(false)
                  if (next === 'collection' && f.relation?.resource) prop('relation', undefined)
                  if (next === 'resource' && f.relation?.collection) prop('relation', undefined)
                },
              }),
            ),
            relMode === 'collection'
              ? stack(
                  select(
                    t('relationCollection'),
                    f.relation?.collection || null,
                    meta.collections || [],
                    (v) => prop('relation', v ? { collection: v, label_field: 'title', value_field: 'id' } : undefined),
                    { filterable: true, clearable: true, placeholder: t('format.none') },
                  ),
                  collectionLabelOptions.length
                    ? select(
                        t('relationLabel'),
                        f.relation?.label_field || 'title',
                        collectionLabelOptions,
                        (v) => prop('relation', { ...f.relation, label_field: v }),
                      )
                    : input(t('relationLabel'), f.relation?.label_field, (v) =>
                        prop('relation', { ...f.relation, label_field: v }),
                      ),
                )
              : stack(
                  select(
                    t('relationResource'),
                    usingCustomResource ? '__custom__' : f.relation?.resource || null,
                    [
                      ...resources,
                      {
                        value: '__custom__',
                        label: t('relationCustom'),
                        description: t('relationCustomHint'),
                        icon: 'edit-02',
                      },
                    ],
                    (v) => {
                      if (v === '__custom__') {
                        setCustomResource(true)
                        if (matchedResource) prop('relation', undefined)
                        return
                      }
                      setCustomResource(false)
                      if (!v) {
                        prop('relation', undefined)
                        return
                      }
                      const chosen = resources.find((r) => r.value === v)
                      set({
                        ...f,
                        public: false,
                        relation: {
                          resource: v,
                          label_field: chosen?.labelField || 'name',
                          value_field: 'id',
                        },
                      })
                    },
                    { filterable: true, clearable: true, placeholder: t('format.none') },
                  ),
                  usingCustomResource &&
                    input(t('relationCustomPath'), f.relation?.resource, (v) =>
                      set({
                        ...f,
                        ...(v ? { public: false } : {}),
                        relation: v
                          ? { resource: v, label_field: f.relation?.label_field || 'name', value_field: 'id' }
                          : undefined,
                      }),
                    ),
                  resourceLabelOptions.length
                    ? select(
                        t('relationLabel'),
                        f.relation?.label_field || matchedResource?.labelField || 'name',
                        resourceLabelOptions,
                        (v) => prop('relation', { ...f.relation, label_field: v }),
                      )
                    : input(t('relationLabel'), f.relation?.label_field, (v) =>
                        prop('relation', { ...f.relation, label_field: v }),
                      ),
                ),
          )
        })(),
      f.type === 'repeater' &&
        (() => {
          const subs = f.subfields || []
          const editSub = (i, patch) => prop('subfields', subs.map((x, j) => (j === i ? { ...x, ...patch } : x)))
          const subTypeOptions = choices(supportedSubfields, (x) => t('type.' + x))
          return field(
            t('subfields'),
            h(
              ui.LumiRepeater,
              {
                value: subs,
                layout: 'card',
                columns: [
                  { key: 'label', label: t('label') },
                  { key: 'key', label: t('key') },
                  { key: 'type', label: t('type'), span: 2 },
                  { key: 'required', label: t('required') },
                  { key: 'public', label: t('public') },
                ],
                ariaLabel: t('subfields'),
                newRow: makeField('text', subs, t),
                duplicable: false,
                onChange: (v) => prop('subfields', v),
              },
              subs.map((sub, i) =>
                h(
                  ui.LumiRepeaterRow,
                  { key: sub.key || 'sub_' + i, index: i },
                  h(ui.LumiInput, { size: 'sm', value: sub.label ?? '', ariaLabel: t('label'), onChange: (v) => editSub(i, { label: v }) }),
                  h(ui.LumiInput, { size: 'sm', value: sub.key ?? '', ariaLabel: t('key'), onChange: (v) => editSub(i, { key: v }) }),
                  h(ui.LumiSelect, { size: 'sm', value: sub.type || 'text', options: subTypeOptions, ariaLabel: t('type'), onChange: (v) => editSub(i, { type: v }) }),
                  h(ui.LumiSwitch, { value: !!sub.required, ariaLabel: t('required'), onChange: (v) => editSub(i, { required: v }) }),
                  h(ui.LumiSwitch, { value: !!sub.public, ariaLabel: t('public'), onChange: (v) => editSub(i, { public: v }) }),
                ),
              ),
            ),
          )
        })(),
    )

    const conditionPanel = h(
      'div',
      { className: 'cms-stack-sm' },
      fieldChoices.length > 0
        ? toggle(t('visibleWhen'), !!c, (v) =>
            prop('visible_when', v ? { field: fieldChoices[0].value, op: 'eq', value: '' } : undefined),
          )
        : h('p', { className: 'cms-muted' }, t('emptyFields')),
      c &&
        stack(
          select(t('dependsOn'), c.field, fieldChoices, (v) => setCondition('field', v)),
          select(
            t('operator'),
            c.op,
            choices(['eq', 'ne', 'in', 'not_in', 'gt', 'gte', 'lt', 'lte', 'truthy', 'falsy'], (v) =>
              t('op.' + v),
            ),
            (v) => setCondition('op', v),
          ),
          !['truthy', 'falsy'].includes(c.op) &&
            (['in', 'not_in'].includes(c.op)
              ? field(
                  t('conditionValue'),
                  h(ui.LumiTagsInput, {
                    value: Array.isArray(c.value) ? c.value.map(String) : [],
                    onChange: (v) =>
                      setCondition(
                        'value',
                        v.map((x) => asValue(x, dependencyType)),
                      ),
                  }),
                )
              : dependencyType === 'boolean'
                ? toggle(t('conditionValue'), c.value, (v) => setCondition('value', v))
                : input(t('conditionValue'), c.value, (v) =>
                    setCondition('value', asValue(v, dependencyType)),
                  )),
        ),
    )

    const panel = activeTab === 'basic' ? basicPanel : activeTab === 'rules' ? rulesPanel : conditionPanel
    if (section) return panel
    return h(
      'div',
      { className: 'cms-stack-sm' },
      h(admin.LumiSegmented, {
        ariaLabel: t('properties'),
        fullWidth: true,
        value: tab,
        options: [
          { value: 'basic', label: t('tabBasic') },
          { value: 'rules', label: t('tabRules') },
          { value: 'condition', label: t('tabCondition') },
        ],
        onChange: setTab,
      }),
      panel,
    )
  }
}
