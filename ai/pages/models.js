// Model management: providers as cards of one height, each a summary. A
// provider's form holds its connection and its models as one editable list,
// filled by fetching from the provider or by hand, and saves both together.
// Built from Lumi page and UI components; the layout rules below use Lumi's
// theme tokens only, so the page follows the theme and dark mode.
import { brandLogo, brandOf } from './brand-logos.js'

const STYLE = `
.ai-models__grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,320px),1fr));gap:var(--lumi-space-4)}
.ai-models__card{display:flex;flex-direction:column;min-width:0;border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card);transition:border-color .15s}
.ai-models__card:hover{border-color:color-mix(in oklab,var(--foreground) 18%,var(--border))}
.ai-models__head.lumi-panel-header{flex-wrap:nowrap;align-items:center;gap:var(--lumi-space-3);border-bottom:0}
/* The provider's mark in the head's square; an unknown provider gets the generic AI mark. */
.ai-models__head .lumi-panel-header__icon{width:2.5rem;height:2.5rem}
.ai-models__head .lumi-panel-header__icon svg{width:22px;height:22px}
.ai-models__card[data-off] .lumi-panel-header__icon{color:var(--muted-foreground)}
.ai-models__head .lumi-panel-header__title{font-size:var(--lumi-fs-body)}
.ai-models__head .lumi-panel-header__description{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.ai-models__card[data-off] .lumi-panel-header__title{color:var(--muted-foreground)}
/* The figures sit in one quiet tinted band inside the content inset, split by hairlines, value over label. */
.ai-models__stats{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));margin:0 var(--lumi-space-5) var(--lumi-space-3);padding:var(--lumi-space-3) 0;border-radius:var(--lumi-radius-control);background:color-mix(in oklab,var(--muted) 60%,var(--card))}
.ai-models__stats>div{display:flex;flex-direction:column-reverse;align-items:center;gap:2px;min-width:0;padding-inline:var(--lumi-space-3);text-align:center}
.ai-models__stats>div+div{border-inline-start:1px solid var(--border)}
.ai-models__stats dt{max-width:100%;overflow:hidden;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);text-overflow:ellipsis;white-space:nowrap}
.ai-models__stats dd{margin:0;font-size:var(--lumi-fs-title);font-weight:var(--lumi-font-weight-semibold);font-variant-numeric:tabular-nums;line-height:var(--lumi-leading-tight)}
.ai-models__stats dd small{color:var(--muted-foreground);font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-normal)}
/* The card's actions share its foot as equal halves, split by a hairline. */
.ai-models__foot{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);margin-top:auto;padding:0 var(--lumi-space-5) var(--lumi-space-4)}
.ai-models__actions{display:flex;align-items:center;gap:var(--lumi-space-1);flex:none;margin-inline-end:calc(var(--lumi-space-2) * -1)}
.ai-models__actions button{color:var(--muted-foreground)}
.ai-models__actions button:hover:not(:disabled){color:var(--foreground)}
.ai-models__actions button[data-danger]:hover:not(:disabled){color:var(--destructive)}
.ai-models__form{display:flex;flex-direction:column;gap:var(--lumi-space-6)}
.ai-models__section{display:flex;flex-direction:column;gap:var(--lumi-space-4);min-width:0}
.ai-models__section-head{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap}
.ai-models__section-head h3{margin:0;font-size:var(--lumi-fs-title);font-weight:var(--lumi-font-weight-semibold)}
.ai-models__section-head p{margin:2px 0 0;color:var(--muted-foreground);font-size:var(--lumi-fs-label)}
.ai-models__tools{display:flex;align-items:center;gap:var(--lumi-space-2)}
.ai-models__pair{display:grid;grid-template-columns:repeat(auto-fit,minmax(13.75rem,1fr));gap:var(--lumi-space-4)}
.ai-models__rows{border:1px solid var(--border);border-radius:var(--lumi-radius-control)}
.ai-models__scroll{overflow-x:auto;contain:inline-size;scroll-padding-inline-end:7.5rem;border:1px solid var(--border);border-radius:var(--lumi-radius-control);background:var(--popover)}
.ai-models__table{width:max-content;min-width:100%;border-collapse:separate;border-spacing:0}
.ai-models__table thead th{height:2.5rem;padding:0 var(--lumi-space-3);background:color-mix(in oklab,var(--muted) 55%,var(--popover));border-bottom:1px solid var(--border);color:var(--muted-foreground);font-size:var(--lumi-fs-body);font-weight:var(--lumi-font-weight-medium);text-align:start;white-space:nowrap}
.ai-models__table tbody td{padding:var(--lumi-space-2) var(--lumi-space-3);vertical-align:top}
.ai-models__table tbody tr+tr>td{border-top:1px solid var(--border)}
.ai-models__col-model{width:16.25rem;min-width:16.25rem}
.ai-models__col-kind{width:7rem;min-width:7rem}
.ai-models__col-efforts{min-width:16.25rem}
.ai-models__col-efforts [data-slot="tags-input-control"]{flex-wrap:nowrap;white-space:nowrap}
.ai-models__col-efforts [data-slot="tags-input-chip"]>[data-slot="tag"]{flex-shrink:0;white-space:nowrap}
.ai-models__col-efforts [data-slot="tags-input-field"]{min-width:5.5rem;width:5.5rem;flex:1 0 5.5rem}
.ai-models__pin{position:sticky;inset-inline-end:0;z-index:2;width:1px;white-space:nowrap;background:var(--popover);border-inline-start:1px solid var(--border);box-shadow:calc(var(--lumi-space-2) * -1) 0 var(--lumi-space-3) calc(var(--lumi-space-3) * -1) color-mix(in oklab,var(--foreground) 35%,transparent)}
.ai-models__table thead th.ai-models__pin{z-index:3;background:color-mix(in oklab,var(--muted) 55%,var(--popover))}
.ai-models__pin-tools{display:inline-flex;align-items:center;gap:var(--lumi-space-1);min-height:var(--lumi-control-md)}
.ai-models__error{margin:var(--lumi-space-1) 0 0;color:var(--destructive);font-size:var(--lumi-fs-label)}
.ai-models__none{margin:0;padding:var(--lumi-space-5) var(--lumi-space-4);color:var(--muted-foreground);font-size:var(--lumi-fs-label);line-height:var(--lumi-leading-body);text-align:center}
.ai-models__params{display:flex;flex-direction:column;gap:var(--lumi-space-3)}
`

// Names for the built-in protocols; any other protocol shows its own name.
const PROTOCOL_NAMES = {
  openai: 'OpenAI compatible',
  'openai-responses': 'OpenAI Responses',
  anthropic: 'Anthropic',
  gemini: 'Google Gemini',
  deepseek: 'DeepSeek',
  ark: 'Volcengine Ark',
  qwen: 'Alibaba Qwen',
  ollama: 'Ollama',
}

const DEFAULT_CONTEXT_WINDOW = 200000
const INPUT_MODALITIES = ['text', 'image', 'video', 'audio', 'pdf']
const OUTPUT_MODALITIES = ['text', 'image', 'video', 'audio']

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  // Without an access check every control shows; the API refuses what is not allowed.
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)

  const protocolName = (t, name) => t('ai.protocol.' + name, PROTOCOL_NAMES[name] ?? name)
  const kindName = (t, kind) => kind === 'embedding' ? t('ai.label.embedding', 'Embedding') : t('ai.label.chat', 'Chat')
  const modalityName = (t, mod) => ({
    text: t('ai.models.modality.text', 'Text'),
    image: t('ai.models.modality.image', 'Image'),
    video: t('ai.models.modality.video', 'Video'),
    audio: t('ai.models.modality.audio', 'Audio'),
    pdf: t('ai.models.modality.pdf', 'PDF'),
  }[mod] ?? mod)
  // The API answers with a stable code; the text is chosen here, in the reader's language.
  const failureText = (t, failure) => t('ai.error.' + (failure?.raw?.error ?? failure?.code ?? 'unknown'), failure?.message || 'Request failed')
  const fieldErrors = failure => Object.fromEntries((Array.isArray(failure?.errors) ? failure.errors : []).map(item => [item.path, item.message]))

  // A row of the model list. `key` is stable while the form is open.
  let nextRow = 0
  const rowOf = (model) => {
    const kind = model.kind ?? 'chat'
    return {
      key: 'row' + (nextRow += 1),
      id: model.id ?? 0,
      model: model.model ?? '',
      kind,
      context_window: Number(model.context_window) > 0 ? Number(model.context_window) : DEFAULT_CONTEXT_WINDOW,
      max_tokens: Number(model.max_tokens) || 0,
      temperature: Number(model.temperature) || 0,
      reasoning_efforts: Array.isArray(model.reasoning_efforts) ? model.reasoning_efforts : [],
      input_modalities: Array.isArray(model.input_modalities) ? model.input_modalities : ['text'],
      output_modalities: Array.isArray(model.output_modalities) ? model.output_modalities : (kind === 'embedding' ? [] : ['text']),
      enabled: model.enabled ?? true,
      assistants: model.assistants ?? 0,
    }
  }

  const rowFromRemote = item => rowOf({
    model: item.id,
    kind: item.kind,
    context_window: item.context_window,
    max_tokens: item.max_tokens,
    reasoning_efforts: item.reasoning_efforts,
    input_modalities: item.input_modalities,
    output_modalities: item.output_modalities,
  })

  // The provider's form: its connection and its models in one drawer. Models
  // are fetched directly into the list (pre-filled from models.dev), or fetched automatically on save.
  function ProviderDrawer({ provider: initial, protocols, allow, onClose, onChanged }) {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const defaults = useMemo(() => Object.fromEntries(protocols.map(item => [item.name, item.base_url || ''])), [protocols])
    const first = protocols.find(item => item.name === 'openai')?.name ?? protocols[0]?.name ?? ''
    const provider = initial
    const [values, setValues] = useState(() => initial
      ? { protocol: initial.protocol, name: initial.name, base_url: initial.base_url || '', api_key: initial.api_key || '', enabled: Boolean(initial.enabled) }
      : { protocol: first, name: protocolName(t, first), base_url: defaults[first] ?? '', api_key: '', enabled: true })
    const [rows, setRows] = useState(() => (initial?.models ?? []).map(rowOf))
    const toast = runtime.lumi.useToast()
    const [errors, setErrors] = useState({})
    const [saving, setSaving] = useState(false)
    const [fetching, setFetching] = useState(false)
    const discoverAbort = useRef(null)
    const protocol = protocols.find(item => item.name === values.protocol)
    const kinds = ['chat', 'embedding'].filter(kind => !protocol || protocol[kind])
    const editable = provider ? allow.editProvider : allow.createProvider
    const listable = allow.models

    useEffect(() => () => { discoverAbort.current?.abort() }, [])

    // Writing in a field answers its error.
    const set = (name, value) => {
      setValues(current => ({ ...current, [name]: value }))
      setErrors(current => (current[name] ? { ...current, [name]: undefined } : current))
    }
    const setRow = (key, name, value) => {
      setRows(current => current.map(row => row.key === key ? { ...row, [name]: value } : row))
      setErrors(current => Object.fromEntries(Object.entries(current).filter(([path]) => !path.startsWith('models.'))))
    }

    // The name and address follow the chosen type until the reader writes their own.
    function chooseProtocol(next) {
      setValues(current => ({
        ...current,
        protocol: next,
        name: !current.name || current.name === protocolName(t, current.protocol) ? protocolName(t, next) : current.name,
        base_url: !current.base_url || current.base_url === (defaults[current.protocol] ?? '') ? defaults[next] ?? '' : current.base_url,
      }))
    }

    async function discoverRemoteModels(signal) {
      const data = lumi.getDataProvider()
      const draft = { protocol: values.protocol, base_url: values.base_url, api_key: values.api_key }
      const result = await data.custom(provider
        ? { url: 'ai/providers/' + provider.id + '/models/discover', method: 'POST', ...(editable ? { payload: draft } : {}), signal }
        : { url: 'ai/providers/models/discover', method: 'POST', payload: draft, signal })
      return Array.isArray(result.data) ? result.data : []
    }

    async function fetchModels() {
      if (fetching || saving) return
      discoverAbort.current?.abort()
      const controller = new AbortController()
      discoverAbort.current = controller
      setFetching(true)
      try {
        const items = await discoverRemoteModels(controller.signal)
        if (controller.signal.aborted) return
        const usable = items.filter(item => !protocol || protocol[item.kind])
        if (!usable.length) {
          toast.open({ tone: 'warning', message: t('ai.models.remoteEmpty', 'The provider lists no models') })
          return
        }
        const existing = new Set(rows.map(row => row.model))
        const fresh = usable.filter(item => !existing.has(item.id)).map(rowFromRemote)
        if (fresh.length) setRows(current => [...current, ...fresh])
        toast.open({
          tone: 'success',
          message: fresh.length
            ? t('ai.models.fetchedAdded', 'Fetched {total} models, added {added}', { total: usable.length, added: fresh.length })
            : t('ai.models.fetchedAllExist', 'All {total} models are already listed', { total: usable.length }),
        })
      }
      catch (failure) {
        if (controller.signal.aborted) return
        toast.open({ tone: 'danger', message: failureText(t, failure) })
      }
      finally {
        if (discoverAbort.current === controller) discoverAbort.current = null
        setFetching(false)
      }
    }

    async function save() {
      if (saving || fetching) return
      if (editable && !values.name.trim()) {
        setErrors({ name: t('ai.error.providerName', 'Enter a provider name') })
        return
      }
      setSaving(true)
      setErrors({})
      const data = lumi.getDataProvider()
      try {
        let rowsToSave = rows
        let autoFetchedCount = 0
        if (!rowsToSave.length && editable && values.enabled && protocol?.discover && allow.fetch) {
          const remote = await discoverRemoteModels()
          const usable = remote.filter(item => !protocol || protocol[item.kind])
          rowsToSave = usable.map(rowFromRemote)
          autoFetchedCount = rowsToSave.length
        }

        let saved = provider
        if (editable) {
          const payload = { name: values.name, protocol: values.protocol, base_url: values.base_url, enabled: values.enabled }
          if (values.api_key) payload.api_key = values.api_key
          const result = await data.custom(provider
            ? { url: 'ai/providers/' + provider.id, method: 'PUT', payload }
            : { url: 'ai/providers', method: 'POST', payload })
          const id = provider?.id ?? result.data?.id ?? result.raw?.id ?? result.raw?.data?.id
          saved = { ...provider, ...payload, id, has_key: Boolean(provider?.has_key || values.api_key) }
        }
        if (listable && (provider || rowsToSave.length)) {
          await data.custom({
            url: 'ai/providers/' + saved.id + '/models', method: 'PUT',
            payload: {
              models: rowsToSave.map(row => ({
                id: row.id,
                model: row.model,
                name: row.model,
                kind: row.kind,
                context_window: Number(row.context_window) || DEFAULT_CONTEXT_WINDOW,
                max_tokens: Number(row.max_tokens) || 0,
                temperature: Number(row.temperature) || 0,
                reasoning_efforts: Array.isArray(row.reasoning_efforts) ? row.reasoning_efforts : [],
                input_modalities: Array.isArray(row.input_modalities) ? row.input_modalities : ['text'],
                output_modalities: Array.isArray(row.output_modalities) ? row.output_modalities : [],
                enabled: row.enabled,
              })),
            },
          })
        }
        toast.open({
          tone: 'success',
          message: autoFetchedCount > 0
            ? t('ai.models.savedWithCount', 'Provider saved with {count} models', { count: autoFetchedCount })
            : t('ai.models.saved', 'Provider saved'),
        })
        onChanged()
        onClose()
      }
      catch (failure) {
        const fields = fieldErrors(failure)
        setErrors(fields)
        if (!Object.keys(fields).length) toast.open({ tone: 'danger', message: failureText(t, failure) })
      }
      finally {
        setSaving(false)
      }
    }

    // The first error of a row, shown beneath it.
    const rowError = index => Object.entries(errors).find(([path, message]) => message && path.startsWith('models.' + index + '.'))
    const fetchable = Boolean(protocol?.discover && allow.fetch && (provider || editable))
    const inputModOptions = INPUT_MODALITIES.map(mod => ({ value: mod, label: modalityName(t, mod) }))
    const outputModOptions = OUTPUT_MODALITIES.map(mod => ({ value: mod, label: modalityName(t, mod) }))

    const list = rows.length
      ? h('div', { className: 'ai-models__scroll' },
          h('table', { className: 'ai-models__table' },
            h('thead', null,
              h('tr', null,
                h('th', { className: 'ai-models__col-model' }, t('ai.model.model', 'Model identifier')),
                h('th', { className: 'ai-models__col-kind' }, t('ai.model.kind', 'Kind')),
                h('th', { className: 'ai-models__col-efforts' }, t('ai.models.reasoningEfforts', 'Reasoning effort')),
                h('th', { className: 'ai-models__pin', 'aria-hidden': true }))),
            h('tbody', null,
              ...rows.map((row, index) => {
                const failed = rowError(index)
                const bad = name => Boolean(errors['models.' + index + '.' + name])
                const label = row.model || t('ai.models.newRow', 'New model')
                return h('tr', { key: row.key },
                  h('td', { className: 'ai-models__col-model' },
                    h(ui.LumiInput, {
                      value: row.model, disabled: !listable, invalid: bad('model'), placeholder: 'gpt-4o',
                      ariaLabel: t('ai.model.model', 'Model identifier'), onChange: value => setRow(row.key, 'model', value),
                    }),
                    failed ? h('p', { className: 'ai-models__error', role: 'alert' }, failed[1]) : null),
                  h('td', { className: 'ai-models__col-kind' },
                    h(ui.LumiSelect, {
                      value: row.kind, disabled: !listable, invalid: bad('kind'),
                      options: kinds.includes(row.kind) ? kinds.map(kind => ({ value: kind, label: kindName(t, kind) })) : [...kinds, row.kind].map(kind => ({ value: kind, label: kindName(t, kind) })),
                      ariaLabel: t('ai.model.kind', 'Kind'), onChange: value => setRow(row.key, 'kind', value ?? row.kind),
                    })),
                  h('td', { className: 'ai-models__col-efforts' },
                    h(ui.LumiTagsInput, {
                      value: row.reasoning_efforts, disabled: !listable, invalid: bad('reasoning_efforts'),
                      placeholder: t('ai.models.effortPlaceholder', 'Enter to add'),
                      ariaLabel: t('ai.models.reasoningEfforts', 'Reasoning effort'),
                      onChange: value => setRow(row.key, 'reasoning_efforts', Array.isArray(value) ? value : []),
                    })),
                  h('td', { className: 'ai-models__pin' },
                    h('div', { className: 'ai-models__pin-tools' },
                      h(ui.LumiSwitch, {
                        value: Boolean(row.enabled), disabled: !listable,
                        ariaLabel: t('ai.models.enableModel', 'Enable {name}', { name: label }), onChange: value => setRow(row.key, 'enabled', Boolean(value)),
                      }),
                      h(ui.LumiPopover, {
                        icon: 'sliders', shape: 'square', appearance: 'ghost', size: 'sm', align: 'end', width: 'lg',
                        label: t('ai.models.params', 'Parameters'), title: t('ai.models.params', 'Parameters'), description: row.model || undefined,
                      },
                      h('div', { className: 'ai-models__params' },
                        h(ui.LumiFormField, {
                          label: t('ai.models.contextWindow', 'Context window'), widget: 'NumberInput', fieldType: 'number', min: 0, step: 1000, disabled: !listable,
                          error: errors['models.' + index + '.context_window'], help: t('ai.models.contextWindowHelp', 'Default 200,000 (200k)'),
                          value: row.context_window, onChange: value => setRow(row.key, 'context_window', value ?? DEFAULT_CONTEXT_WINDOW),
                        }),
                        h(ui.LumiFormField, {
                          label: t('ai.models.maxOutput', 'Max output tokens'), widget: 'NumberInput', fieldType: 'number', min: 0, step: 256, disabled: !listable,
                          error: errors['models.' + index + '.max_tokens'], help: t('ai.models.maxTokensHelp', '0 uses the provider\'s default.'),
                          value: row.max_tokens, onChange: value => setRow(row.key, 'max_tokens', value ?? 0),
                        }),
                        h(ui.LumiFormField, {
                          label: t('ai.label.temperature', 'Temperature'), widget: 'NumberInput', fieldType: 'number', min: 0, max: 2, step: 0.1, disabled: !listable,
                          error: errors['models.' + index + '.temperature'],
                          value: row.temperature, onChange: value => setRow(row.key, 'temperature', value ?? 0),
                        }),
                        h(ui.LumiFormField, {
                          label: t('ai.models.inputModalities', 'Input capabilities'), error: errors['models.' + index + '.input_modalities'],
                        },
                        h(ui.LumiCheckboxGroup, {
                          direction: 'row', options: inputModOptions, value: row.input_modalities, disabled: !listable,
                          onChange: value => setRow(row.key, 'input_modalities', Array.isArray(value) ? value : []),
                        })),
                        h(ui.LumiFormField, {
                          label: t('ai.models.outputModalities', 'Output capabilities'), error: errors['models.' + index + '.output_modalities'],
                        },
                        h(ui.LumiCheckboxGroup, {
                          direction: 'row', options: outputModOptions, value: row.output_modalities, disabled: !listable,
                          onChange: value => setRow(row.key, 'output_modalities', Array.isArray(value) ? value : []),
                        })))),
                      h(ui.LumiButton, {
                        icon: 'delete-02', shape: 'square', appearance: 'ghost', size: 'sm', disabled: !listable || row.assistants > 0,
                        label: row.assistants > 0 ? t('ai.models.usedBy', 'Used by assistants: {count}', { count: row.assistants }) : t('ai.models.remove', 'Remove'),
                        onClick: () => setRows(current => current.filter(item => item.key !== row.key)),
                      }))))
              }))))
      : h('div', { className: 'ai-models__rows' },
          h(ui.LumiEmpty, {
            size: 'xs',
            title: protocol?.discover
              ? (!provider
                  ? t('ai.models.noModelsNew', 'Fetch models, add one manually, or save to fetch automatically')
                  : t('ai.models.noModels', 'Fetch models, add one manually, or save to fetch automatically'))
              : t('ai.models.noModelsManual', 'Add a model by its identifier'),
          }))

    return h(ui.LumiDrawer, {
      open: true, size: 'xl',
      title: provider ? t('ai.page.providers.edit.title', 'Edit provider') : t('ai.page.providers.create.title', 'New provider'),
      onOpenChange: (next) => { if (!next && !saving) onClose() },
      footerStart: rows.length ? h('span', { style: { color: 'var(--muted-foreground)', fontSize: 'var(--lumi-fs-label)' } }, t('ai.models.rowCount', '{count} models', { count: rows.length })) : undefined,
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('ai.models.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        editable || listable
          ? h(ui.LumiButton, { key: 'save', label: t('ai.save', 'Save'), appearance: 'solid', loading: saving, disabled: fetching, onClick: save })
          : null,
      ],
    },
    h('div', { className: 'ai-models__form' },
      h('section', { className: 'ai-models__section' },
        h('div', { className: 'ai-models__pair' },
          h(ui.LumiFormField, {
            label: t('ai.models.providerType', 'Provider type'), widget: 'Select', required: true, error: errors.protocol, disabled: !editable,
            value: values.protocol, onChange: chooseProtocol,
            options: protocols.map(item => ({ value: item.name, label: protocolName(t, item.name) })),
          }),
          h(ui.LumiFormField, {
            label: t('ai.provider.name', 'Name'), widget: 'Input', required: true, error: errors.name, disabled: !editable,
            value: values.name, onChange: value => set('name', value),
          })),
        h('div', { className: 'ai-models__pair' },
          h(ui.LumiFormField, {
            label: t('ai.provider.baseUrl', 'Base URL'), widget: 'Input', error: errors.base_url, disabled: !editable,
            help: t('ai.models.baseUrlHelp', 'Leave empty to use the provider\'s official address.'),
            placeholder: defaults[values.protocol] || 'https://', value: values.base_url, onChange: value => set('base_url', value),
          }),
          h(ui.LumiFormField, {
            label: t('ai.provider.apiKey', 'API key'), widget: 'Input', type: 'password', autoComplete: 'new-password', error: errors.api_key, disabled: !editable,
            help: t('ai.models.apiKeyHelp', 'Encrypted at rest; click the eye icon to view'),
            value: values.api_key, onChange: value => set('api_key', value),
          })),
        provider
          ? h(ui.LumiSwitch, {
              variant: 'card',
              label: t('ai.provider.enabled', 'Enabled'),
              description: t('ai.models.enabledHelp', 'Off keeps the models but none can be used'),
              disabled: !editable,
              value: Boolean(values.enabled),
              onChange: value => set('enabled', Boolean(value)),
            })
          : null),
      h('section', { className: 'ai-models__section' },
        h('div', { className: 'ai-models__section-head' },
          h('div', null,
            h('h3', null, t('ai.models', 'Models')),
            h('p', null, t('ai.models.listHint', 'Models assistants and knowledge bases can use'))),
          listable
            ? h('div', { className: 'ai-models__tools' },
                protocol?.discover && allow.fetch
                  ? h(ui.LumiButton, {
                      label: t('ai.models.fetch', 'Fetch models'), icon: 'download', appearance: 'outline', size: 'sm', loading: fetching, disabled: !fetchable || saving,
                      onClick: fetchModels,
                    })
                  : null,
                h(ui.LumiButton, {
                  label: t('ai.models.addModel', 'Add model'), icon: 'plus', appearance: 'ghost', size: 'sm', disabled: saving,
                  onClick: () => setRows(current => [...current, rowOf({ kind: kinds[0] ?? 'chat' })]),
                }))
            : null),
        list)))
  }

  return function Models() {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const can = useAccess()
    const [providers, setProviders] = useState([])
    const [protocols, setProtocols] = useState([])
    const [loading, setLoading] = useState(true)
    const [busy, setBusy] = useState('')
    // Only an overview that failed to load stays on the page; write results are toasts.
    const [error, setError] = useState('')
    const toast = runtime.lumi.useToast()
    // One layer at a time. `key` renews a layer's state each time it opens.
    const [layer, setLayer] = useState({ kind: '', key: 0 })
    // The provider waiting on a delete confirmation, asked in a dialog.
    const [removing, setRemoving] = useState(null)

    const load = useCallback(async (signal) => {
      const result = await lumi.getDataProvider().custom({ url: 'ai/model-overview', method: 'GET', signal })
      const next = result.data?.providers ?? []
      setProviders(next)
      setProtocols(result.data?.protocols ?? [])
      return next
    }, [lumi])

    useEffect(() => {
      const controller = new AbortController()
      load(controller.signal)
        .catch((failure) => { if (!controller.signal.aborted) setError(failure.message) })
        .finally(() => { if (!controller.signal.aborted) setLoading(false) })
      return () => controller.abort()
    }, [load])

    useEffect(() => {
      const onMutated = () => { void load().catch(() => {}) }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    const protocolOf = provider => protocols.find(item => item.name === provider?.protocol)
    const open = (kind, extra) => setLayer(current => ({ kind, key: current.key + 1, ...extra }))
    const close = () => setLayer(current => ({ ...current, kind: '' }))
    const allow = {
      createProvider: can('ai.provider.create'),
      editProvider: can('ai.provider.edit'),
      deleteProvider: can('ai.provider.delete'),
      fetch: can('ai.provider.discover'),
      models: can('ai.model.store'),
    }

    // Runs one write at a time; `key` marks which control shows the spinner.
    async function run(key, action) {
      if (busy) return
      setBusy(key)
      try {
        await action(lumi.getDataProvider())
        await load()
        setError('')
      }
      catch (failure) {
        toast.open({ tone: 'danger', message: failureText(t, failure) })
      }
      finally {
        setBusy('')
      }
    }

    const reload = () => load().catch(failure => setError(failure.message))

    // Every card shows the same lines, so a row of cards shares one height.
    function providerCard(provider) {
      const key = 'provider:' + provider.id
      const protocol = protocolOf(provider)
      const count = kind => provider.models.filter(model => model.kind === kind).length
      const enabled = provider.models.filter(model => model.enabled).length
      const stat = (label, value, total) => h('div', null,
        h('dt', null, label),
        h('dd', null, value, total === undefined ? null : h('small', null, ' / ' + total)))
      return h('article', { key: provider.id, className: 'ai-models__card', 'data-off': provider.enabled ? undefined : true },
        h(admin.LumiPanelHeader, {
          className: 'ai-models__head',
          as: 'h3',
          icon: brandLogo(h, brandOf(provider)) ?? 'sparkles',
          title: provider.name,
          description: provider.base_url || protocol?.base_url || t('ai.models.defaultAddress', 'Default address'),
        }),
        h('dl', { className: 'ai-models__stats' },
          stat(t('ai.models.chatCount', 'Chat models'), count('chat')),
          stat(t('ai.models.embeddingCount', 'Embeddings'), count('embedding')),
          stat(t('ai.models.enabledLabel', 'Enabled'), enabled, provider.models.length)),
        h('footer', { className: 'ai-models__foot' },
          h(ui.LumiSwitch, {
              ariaLabel: t('ai.models.enableProvider', 'Enable {name}', { name: provider.name }),
              value: Boolean(provider.enabled), disabled: Boolean(busy) || !allow.editProvider,
              onChange: next => run(key + ':toggle', data => data.custom({ url: 'ai/providers/' + provider.id, method: 'PUT', payload: { enabled: next } })),
            }),
          h('div', { className: 'ai-models__actions' },
            h(ui.LumiButton, {
              label: allow.editProvider || allow.models ? t('ai.models.manage', 'Manage') : t('ai.models.view', 'View'),
              icon: allow.editProvider || allow.models ? 'edit' : 'eye', appearance: 'ghost', size: 'sm', shape: 'square', disabled: Boolean(busy),
              onClick: () => open('provider', { provider }),
            }),
            allow.deleteProvider
              ? h(ui.LumiButton, {
                  label: t('ai.models.delete', 'Delete'), icon: 'delete-02', appearance: 'ghost', size: 'sm', shape: 'square', disabled: Boolean(busy), 'data-danger': '',
                  onClick: () => setRemoving(provider),
                })
              : null)))
    }

    const addProvider = allow.createProvider && protocols.length
      ? h(ui.LumiButton, { label: t('ai.models.addProvider', 'Add provider'), icon: 'plus', appearance: 'solid', disabled: Boolean(busy), onClick: () => open('provider', { provider: null }) })
      : undefined

    let content
    if (loading) {
      content = h(admin.LumiLoadingState, null)
    }
    else if (!providers.length) {
      content = h(admin.LumiEmptyState, {
        kind: 'empty',
        surface: 'dashed',
        title: t('ai.models.empty', 'No providers yet'),
        reason: t('ai.models.emptyHint', 'Add a provider, then fetch its models'),
        nextStep: '',
      })
    }
    else {
      content = h('div', { className: 'ai-models__grid' }, ...providers.map(providerCard))
    }

    return h(admin.LumiPage, { stack: true, ariaLabel: t('ai.models', 'Models') },
      h('style', { href: 'ai-models', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, {
        title: t('ai.models', 'Models'),
        description: t('ai.models.description', 'Providers and models for assistants and knowledge bases'),
        actions: addProvider,
      }),
      error ? h(ui.LumiAlert, { tone: 'danger', message: error }) : null,
      content,
      h(ui.LumiDialog, {
        open: Boolean(removing),
        onOpenChange: next => { if (!next) setRemoving(null) },
        tone: 'danger',
        title: removing ? t('ai.models.deleteProviderTitle', 'Delete {name}?', { name: removing.name }) : '',
        // Said before the attempt: the API refuses a provider an assistant depends on.
        description: removing?.models.some(model => model.assistants > 0)
          ? t('ai.error.provider_in_use', 'An assistant uses this provider\'s model; switch it first')
          : t('ai.models.deleteProviderHint', 'Its models are deleted too'),
        confirmText: t('ai.models.delete', 'Delete'),
        cancelText: t('ai.models.cancel', 'Cancel'),
        onConfirm: () => {
          const target = removing
          setRemoving(null)
          run('provider:' + target.id + ':remove', data => data.custom({ url: 'ai/providers/' + target.id, method: 'DELETE' }))
        },
      }),
      layer.kind === 'provider'
        ? h(ProviderDrawer, {
            key: 'provider:' + layer.key, provider: layer.provider, protocols, allow,
            onClose: close, onChanged: reload,
          })
        : null)
  }
}
