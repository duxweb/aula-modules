import { dateMacros, fieldLabel, options } from './shared.js'

export function operators(field) {
  if (field?.operators?.length) return field.operators
  const base = ['eq', 'ne', 'in', 'is_null']
  if (['date', 'datetime'].includes(field?.type)) return [...base, 'gt', 'gte', 'lt', 'lte', 'between', 'relative_date']
  if (['number', 'money', 'duration_ms', 'percent'].includes(field?.type)) return [...base, 'gt', 'gte', 'lt', 'lte', 'between']
  return field?.type === 'string' ? [...base, 'like'] : base
}

export function filterControls(c, runtime) {
  const { h, input, select, field } = c
  function Value({ page, spec, op, value, onChange }) {
    const dictionary = runtime.lumi.useDictionary(spec?.dictionary)
    const choices = (dictionary.options?.length ? dictionary.options : spec?.options || []).map(o => ({ value: o.value, label: fieldLabel(o, page.t) }))
    const numeric = ['money', 'percent', 'number', 'duration_ms'].includes(spec?.type)
    const convert = v => numeric && String(v).trim() !== '' && Number.isFinite(Number(v)) ? Number(v) : v
    if (op === 'is_null') return null
    if (op === 'relative_date') return select(value || '', options(dateMacros, page.text), onChange, { ariaLabel: page.text('value') })
    if (op === 'between') {
      const pair = Array.isArray(value) ? value : ['', '']
      return h('div', { className: 'rpt-tools' }, [0, 1].map(i => input(pair[i], v => onChange(i ? [pair[0], convert(v)] : [convert(v), pair[1]]),
        { key: i, placeholder: page.text(i ? 'to' : 'from'), ariaLabel: page.text(i ? 'to' : 'from') })))
    }
    if (op === 'in' && !choices.length) return input(Array.isArray(value) ? value.join(',') : value, v => onChange(v.split(',').map(s => s.trim()).filter(s => s !== '').map(convert)), { placeholder: page.text('commaList'), ariaLabel: page.text('value') })
    if (spec?.type === 'bool' && !choices.length) choices.push({ value: 'true', label: page.text('yes') }, { value: 'false', label: page.text('no') })
    if (choices.length) {
      const multiple = op === 'in'
      const cast = v => spec.type === 'bool' ? String(v) === 'true' : convert(v)
      return select(multiple ? (Array.isArray(value) ? value.map(String) : []) : value == null ? '' : String(value),
        choices.map(o => ({ ...o, value: String(o.value) })), v => onChange(multiple ? (v || []).map(cast) : cast(v)), { multiple, ariaLabel: page.text('value') })
    }
    return input(value, v => onChange(convert(v)), { ariaLabel: page.text('value') })
  }
  function Row({ page, filter, fields, onChange, fixedField = false }) {
    const spec = fields.find(f => f.name === filter.field)
    const ops = operators(spec)
    return h('div', { className: 'rpt-grid' },
      !fixedField && field(page.text('field'), select(filter.field || '', fields.map(f => ({ value: f.name, label: fieldLabel(f, page.t) })),
        name => onChange({ field: name, operator: operators(fields.find(f => f.name === name))[0], value: '' }))),
      field(fixedField ? fieldLabel(spec || { name: filter.field }, page.t) : page.text('operator'), select(filter.operator, options(ops, page.text), op => onChange({
        ...filter, operator: op, value: op === 'is_null' ? true : op === 'relative_date' ? dateMacros[0] : op === 'in' ? [] : op === 'between' ? ['', ''] : '',
      }))),
      filter.operator !== 'is_null' && field(page.text('value'), h(Value, { page, spec, op: filter.operator, value: filter.value, onChange: value => onChange({ ...filter, value }) })))
  }
  return Row
}

const numericTypes = ['number', 'money', 'duration_ms', 'percent']

// The report page filters through the shared list filter bar. The field type
// picks the control, so the reader only enters values.
export function runtimeFilterSchema(fields, names, t) {
  return {
    fields: (names || []).map(name => fields.find(f => f.name === name)).filter(Boolean).map(f => {
      const ops = operators(f)
      const base = { field: f.name, label: fieldLabel(f, t) }
      if (f.options?.length) return { ...base, widget: 'select', options: f.options.map(o => ({ value: o.value, label: fieldLabel(o, t) })) }
      if (f.dictionary) return { ...base, widget: 'select', source: { dictionary: f.dictionary } }
      if (f.type === 'bool') return { ...base, widget: 'select', options: [{ value: true, label: t('report.yes') }, { value: false, label: t('report.no') }] }
      if (['date', 'datetime'].includes(f.type) && ops.includes('between')) return { ...base, widget: 'dateRange' }
      if (numericTypes.includes(f.type) && ops.includes('between')) return { ...base, widget: 'numberRange' }
      return { ...base, widget: 'search' }
    }),
  }
}

const blank = v => v == null || v === '' || (Array.isArray(v) && v.length === 0)

// runtimeFilterList turns the filter bar's values into report filters.
export function runtimeFilterList(fields, names, value) {
  const out = []
  for (const name of names || []) {
    const f = fields.find(x => x.name === name)
    const v = value?.[name]
    if (!f || blank(v)) continue
    const ops = operators(f)
    if (Array.isArray(v)) {
      const [from, to] = v
      if (!blank(from) && !blank(to)) out.push({ field: name, operator: 'between', value: [from, to] })
      else if (!blank(from)) out.push({ field: name, operator: 'gte', value: from })
      else if (!blank(to)) out.push({ field: name, operator: 'lte', value: to })
      continue
    }
    if (typeof v === 'string' && !f.options?.length && !f.dictionary && f.type !== 'bool') {
      if (numericTypes.includes(f.type)) { if (Number.isFinite(Number(v))) out.push({ field: name, operator: 'eq', value: Number(v) }); continue }
      out.push(ops.includes('like') ? { field: name, operator: 'like', value: '%' + v + '%' } : { field: name, operator: 'eq', value: v })
      continue
    }
    out.push({ field: name, operator: 'eq', value: v })
  }
  return out
}
