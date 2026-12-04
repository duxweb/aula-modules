// Search engines management: configure multiple free or API-key web search
// providers with priority failover, live testing, and agent web.search tool access.
const STYLE = `
.ai-search__tools{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap}
.ai-search__form{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
.ai-search__pair{display:grid;grid-template-columns:repeat(auto-fit,minmax(12.5rem,1fr));gap:var(--lumi-space-4)}
.ai-search__tri{display:grid;grid-template-columns:repeat(auto-fit,minmax(8.75rem,1fr));gap:var(--lumi-space-3)}
.ai-search__name{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap}
.ai-search__driver-note{padding:var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-control);background:var(--muted);font-size:var(--lumi-fs-label);color:var(--muted-foreground);display:flex;flex-direction:column;gap:var(--lumi-space-1)}
.ai-search__test-box{display:flex;flex-direction:column;gap:var(--lumi-space-3);padding:var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card)}
.ai-search__test-row{display:flex;align-items:center;gap:var(--lumi-space-2)}
.ai-search__hits{display:flex;flex-direction:column;gap:var(--lumi-space-2);max-height:17.5rem;overflow-y:auto}
.ai-search__hit{padding:var(--lumi-space-2) var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-control);display:flex;flex-direction:column;gap:2px}
.ai-search__hit-title{font-weight:var(--lumi-font-weight-medium);color:var(--foreground);text-decoration:none}
.ai-search__hit-title:hover{text-decoration:underline}
.ai-search__hit-url{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.ai-search__hit-snippet{font-size:var(--lumi-fs-label);color:var(--muted-foreground);display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
`

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const failureText = (t, failure) => t('ai.error.' + (failure?.raw?.error ?? failure?.code ?? 'unknown'), failure?.message || 'Request failed')

  const DRIVER_OPTION_HINTS = {
    duckduckgo: { key: 'region', val: 'wt-wt', keys: 'region (wt-wt / cn-zh)' },
    wikipedia: { key: 'lang', val: 'zh', keys: 'lang (zh / en)' },
    searxng: { key: 'engines', val: 'google,bing', keys: 'engines, categories, language' },
    tavily: { key: 'search_depth', val: 'basic', keys: 'search_depth (basic / advanced), topic (general / news)' },
    bocha: { key: 'freshness', val: 'noLimit', keys: 'freshness (noLimit / oneDay / oneWeek / oneMonth)' },
    exa: { key: 'type', val: 'auto', keys: 'type (auto / neural / keyword)' },
    bing: { key: 'mkt', val: 'zh-CN', keys: 'mkt (zh-CN / en-US)' },
    brave: { key: 'country', val: 'CN', keys: 'country, search_lang' },
    serper: { key: 'gl', val: 'cn', keys: 'gl, hl' },
  }

  function parseOptions(raw) {
    if (!raw || typeof raw !== 'string') return []
    try {
      const parsed = JSON.parse(raw)
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return []
      return Object.entries(parsed).map(([name, value], idx) => ({
        _id: 'opt-' + idx,
        name,
        value: value == null ? '' : typeof value === 'string' ? value : JSON.stringify(value),
      }))
    }
    catch {
      return []
    }
  }

  function serializeOptions(rows) {
    if (!Array.isArray(rows) || rows.length === 0) return ''
    const obj = {}
    for (const row of rows) {
      const key = String(row?.name ?? '').trim()
      if (!key) continue
      obj[key] = String(row?.value ?? '').trim()
    }
    return Object.keys(obj).length ? JSON.stringify(obj) : ''
  }

  function SearchEngineDrawer({ initial, drivers, editable, onClose, onSaved }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const [saving, setSaving] = useState(false)
    const [testing, setTesting] = useState(false)
    const [testQuery, setTestQuery] = useState('Go programming language')
    const [testResult, setTestResult] = useState(null)
    const [values, setValues] = useState(() => ({
      name: initial?.name || '',
      driver: initial?.driver || drivers[0]?.name || 'duckduckgo',
      base_url: initial?.base_url || '',
      api_key: '',
      priority: initial?.priority ?? 100,
      max_results: initial?.max_results ?? 5,
      timeout_sec: initial?.timeout_sec ?? 15,
      option_rows: parseOptions(initial?.options),
      enabled: initial?.enabled ?? true,
      is_default: initial?.is_default ?? false,
    }))
    const set = (k, v) => setValues(cur => ({ ...cur, [k]: v }))
    const driverMeta = useMemo(() => drivers.find(d => d.name === values.driver) || null, [drivers, values.driver])
    const optionHint = DRIVER_OPTION_HINTS[values.driver] || null
    const optionColumns = useMemo(() => [
      { key: 'name', label: t('ai.search.optionKey', 'Parameter'), width: '42%' },
      { key: 'value', label: t('ai.search.optionValue', 'Value') },
    ], [t])
    const patchOption = (index, field, val) => {
      setValues(cur => ({
        ...cur,
        option_rows: cur.option_rows.map((item, i) => i === index ? { ...item, [field]: val } : item),
      }))
    }

    const payload = () => ({
      name: values.name.trim(),
      driver: values.driver,
      base_url: values.base_url.trim(),
      api_key: values.api_key.trim(),
      priority: Number(values.priority) || 100,
      max_results: Number(values.max_results) || 5,
      timeout_sec: Number(values.timeout_sec) || 15,
      options: serializeOptions(values.option_rows),
      enabled: Boolean(values.enabled),
      is_default: Boolean(values.is_default),
    })

    async function save() {
      if (saving) return
      setSaving(true)
      try {
        await lumi.getDataProvider().custom(initial?.id
          ? { url: 'ai/search-engines/' + initial.id, method: 'PUT', payload: payload() }
          : { url: 'ai/search-engines', method: 'POST', payload: payload() })
        toast.open({ tone: 'success', message: t('ai.search.saved', 'Search engine saved') })
        onSaved()
        onClose()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
      finally {
        setSaving(false)
      }
    }

    async function runTest() {
      if (testing) return
      setTesting(true)
      setTestResult(null)
      try {
        const res = await lumi.getDataProvider().custom({
          url: 'ai/search-engines/test',
          method: 'POST',
          payload: { ...payload(), id: initial?.id || 0, query: testQuery },
        })
        setTestResult(res.data || null)
        toast.open({ tone: 'success', message: t('ai.search.testOk', 'Search test succeeded') })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
      finally {
        setTesting(false)
      }
    }

    const driverOptions = useMemo(() => drivers.map(d => ({
      value: d.name,
      label: d.free ? `${d.label} (${t('ai.search.free', 'Free')})` : d.label,
    })), [drivers, t])

    return h(ui.LumiDrawer, {
      open: true,
      size: 'lg',
      title: initial?.id ? t('ai.search.editTitle', 'Edit search engine') : t('ai.search.createTitle', 'New search engine'),
      onOpenChange: next => { if (!next && !saving) onClose() },
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('ai.models.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        editable ? h(ui.LumiButton, { key: 'save', label: t('ai.save', 'Save'), appearance: 'solid', loading: saving, onClick: save }) : null,
      ],
    },
    h('div', { className: 'ai-search__form' },
      h('div', { className: 'ai-search__pair' },
        h(ui.LumiFormField, { label: t('ai.search.driver', 'Search driver'), required: true },
          h(ui.LumiSelect, {
            value: values.driver,
            disabled: !editable,
            options: driverOptions,
            onChange: next => {
              if (!next) return
              const meta = drivers.find(d => d.name === next)
              setValues(cur => ({
                ...cur,
                driver: next,
                name: cur.name || meta?.label || '',
                base_url: cur.driver === next ? cur.base_url : '',
              }))
            },
          })),
        h(ui.LumiFormField, {
          label: t('ai.provider.name', 'Name'),
          required: true,
          disabled: !editable,
          placeholder: driverMeta?.label || 'DuckDuckGo',
          value: values.name,
          onChange: v => set('name', v),
        })),
      driverMeta
        ? h('div', { className: 'ai-search__driver-note' },
            h('div', { className: 'ai-search__name' },
              h('strong', { style: { color: 'var(--foreground)' } }, driverMeta.label),
              driverMeta.free ? h(ui.LumiBadge, { label: t('ai.search.freeNoKey', 'Free / No API key'), tone: 'success', appearance: 'soft' }) : null,
              driverMeta.requires_base_url ? h(ui.LumiBadge, { label: t('ai.search.selfHosted', 'Self-hosted URL'), tone: 'info', appearance: 'soft' }) : null),
            h('span', null, driverMeta.description))
        : null,
      h('div', { className: 'ai-search__pair' },
        h(ui.LumiFormField, {
          label: t('ai.provider.apiKey', 'API key'),
          required: Boolean(driverMeta?.requires_key && !initial?.has_api_key),
          disabled: !editable,
          placeholder: initial?.has_api_key
            ? t('ai.models.apiKeyKeep', 'Leave empty to keep stored key')
            : driverMeta?.requires_key
              ? t('ai.search.apiKeyRequired', 'Enter API key')
              : t('ai.search.apiKeyOptional', 'Optional'),
          help: driverMeta?.requires_key
            ? t('ai.models.apiKeyHelp', 'Encrypted at rest')
            : t('ai.search.noKeyNeeded', 'Not required for this driver'),
          value: values.api_key,
          onChange: v => set('api_key', v),
        }),
        h(ui.LumiFormField, {
          label: t('ai.provider.baseUrl', 'Base URL'),
          required: Boolean(driverMeta?.requires_base_url),
          disabled: !editable,
          placeholder: driverMeta?.default_base_url || 'https://...',
          help: driverMeta?.requires_base_url
            ? t('ai.search.baseUrlRequiredHelp', 'Address of your search instance (e.g. http://127.0.0.1:8080)')
            : t('ai.models.baseUrlHelp', 'Leave empty to use the official endpoint'),
          value: values.base_url,
          onChange: v => set('base_url', v),
        })),
      h('div', { className: 'ai-search__tri' },
        h(ui.LumiFormField, { label: t('ai.search.priority', 'Priority'), help: t('ai.search.priorityHelp', 'Smaller runs first'), disabled: !editable, value: String(values.priority), onChange: v => set('priority', v) }),
        h(ui.LumiFormField, { label: t('ai.search.maxResults', 'Max results'), help: '1–20', disabled: !editable, value: String(values.max_results), onChange: v => set('max_results', v) }),
        h(ui.LumiFormField, { label: t('ai.search.timeoutSec', 'Timeout (s)'), help: '3–60', disabled: !editable, value: String(values.timeout_sec), onChange: v => set('timeout_sec', v) })),
      h(ui.LumiFormField, {
        label: t('ai.search.options', 'Driver parameters'),
        help: optionHint
          ? `${t('ai.search.optionsCommon', 'Common keys:')} ${optionHint.keys}`
          : t('ai.search.optionsHelp', 'Optional key-value parameters passed to the driver'),
      },
      h(ui.LumiRepeater, {
        value: values.option_rows,
        columns: optionColumns,
        rowKey: '_id',
        newRow: { name: '', value: '' },
        sortable: false,
        duplicable: false,
        disabled: !editable,
        addLabel: t('ai.search.addOption', 'Add parameter'),
        emptyText: t('ai.search.noOptions', 'No extra parameters'),
        onChange: next => set('option_rows', Array.isArray(next) ? next : []),
      },
      values.option_rows.map((row, index) => h(ui.LumiRepeaterRow, { key: row._id || String(index), index },
        h(ui.LumiInput, {
          value: row.name || '',
          disabled: !editable,
          placeholder: optionHint?.key || 'key',
          onChange: val => patchOption(index, 'name', val),
        }),
        h(ui.LumiInput, {
          value: row.value || '',
          disabled: !editable,
          placeholder: optionHint?.val || 'value',
          onChange: val => patchOption(index, 'value', val),
        }))))),
      h('div', { className: 'ai-search__pair' },
        h(ui.LumiSwitch, { variant: 'card', label: t('ai.search.isDefault', 'Default engine'), disabled: !editable, value: Boolean(values.is_default), onChange: v => set('is_default', Boolean(v)) }),
        h(ui.LumiSwitch, { variant: 'card', label: t('ai.provider.enabled', 'Enabled'), disabled: !editable, value: Boolean(values.enabled), onChange: v => set('enabled', Boolean(v)) })),
      h('div', { className: 'ai-search__test-box' },
        h('div', { className: 'ai-search__test-row' },
          h('div', { style: { flex: 1 } },
            h(ui.LumiInput, {
              value: testQuery,
              placeholder: t('ai.search.testPlaceholder', 'Enter a test query...'),
              onChange: setTestQuery,
            })),
          h(ui.LumiButton, {
            label: t('ai.search.test', 'Test search'),
            appearance: 'outline',
            loading: testing,
            onClick: runTest,
          })),
        testResult
          ? h('div', { className: 'ai-search__hits' },
              h('div', { className: 'ai-search__name' },
                h(ui.LumiBadge, { label: `${testResult.results?.length ?? 0} ${t('ai.search.hits', 'hits')}`, tone: 'success', appearance: 'soft' }),
                h('span', { style: { fontSize: 'var(--lumi-fs-caption)', color: 'var(--muted-foreground)' } }, `${testResult.duration_ms ?? 0} ms`)),
              ...(testResult.results || []).map((hit, idx) =>
                h('div', { key: idx, className: 'ai-search__hit' },
                  h('a', { className: 'ai-search__hit-title', href: hit.url, target: '_blank', rel: 'noreferrer' }, hit.title || hit.url),
                  h('span', { className: 'ai-search__hit-url' }, hit.url),
                  hit.snippet ? h('span', { className: 'ai-search__hit-snippet' }, hit.snippet) : null)))
          : null)))
  }

  return function SearchEngines() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const can = useAccess()
    const [drivers, setDrivers] = useState([])
    const [rows, setRows] = useState([])
    const [loading, setLoading] = useState(true)
    const [drawer, setDrawer] = useState(null)
    const [removing, setRemoving] = useState(null)

    const allow = { create: can('ai.search.create'), edit: can('ai.search.edit'), delete: can('ai.search.delete') }

    const load = useCallback(async () => {
      const [driverRes, listRes] = await Promise.all([
        lumi.getDataProvider().custom({ url: 'ai/search-engines/drivers', method: 'GET' }),
        lumi.getDataProvider().custom({ url: 'ai/search-engines', method: 'GET' }),
      ])
      setDrivers(Array.isArray(driverRes.data) ? driverRes.data : [])
      setRows(Array.isArray(listRes.data) ? listRes.data : [])
      setLoading(false)
    }, [lumi])

    useEffect(() => { void load() }, [load])
    useEffect(() => {
      const onMutated = () => { void load() }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    async function openEditor(row) {
      if (!row?.id) {
        setDrawer({})
        return
      }
      try {
        const res = await lumi.getDataProvider().custom({ url: 'ai/search-engines/' + row.id, method: 'GET' })
        setDrawer(res?.data ?? row)
      }
      catch {
        setDrawer(row)
      }
    }

    async function toggleEnabled(row, next) {
      try {
        await lumi.getDataProvider().custom({
          url: 'ai/search-engines/' + row.id,
          method: 'PUT',
          payload: {
            name: row.name,
            driver: row.driver,
            base_url: row.base_url || '',
            priority: row.priority,
            max_results: row.max_results,
            timeout_sec: row.timeout_sec,
            options: row.options || '',
            enabled: Boolean(next),
            is_default: row.is_default,
          },
        })
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
    }

    async function remove(row) {
      try {
        await lumi.getDataProvider().custom({ url: 'ai/search-engines/' + row.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('ai.search.deleted', 'Search engine deleted') })
        setRemoving(null)
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
    }

    const displayRows = useMemo(() => rows.map(row => ({
      ...row,
      name_sub: row.is_default ? t('ai.models.defaultShort', 'Default') : (row.base_url || ''),
      driver_display: row.free ? `${row.driver_label || row.driver} (${t('ai.search.free', 'Free')})` : (row.driver_label || row.driver),
      key_state: row.has_api_key ? 'configured' : (row.free ? 'free' : 'missing'),
    })), [rows, t])

    const columns = [
      { field: 'name', label: t('ai.provider.name', 'Name'), kind: 'entity', descriptionField: 'name_sub' },
      { field: 'driver_display', label: t('ai.search.driver', 'Driver'), kind: 'badge' },
      { field: 'priority', label: t('ai.search.priority', 'Priority') },
      { field: 'max_results', label: t('ai.search.maxResults', 'Max results') },
      {
        field: 'key_state',
        label: t('ai.provider.apiKey', 'API key'),
        kind: 'badge',
        valueMap: {
          configured: t('ai.search.keyConfigured', 'Configured'),
          free: t('ai.search.noKey', 'Not required'),
          missing: t('ai.search.keyMissing', 'Not set'),
        },
        toneMap: { configured: 'success', free: 'neutral', missing: 'warning' },
      },
      { field: 'enabled', label: t('ai.provider.enabled', 'Enabled'), kind: 'switch', editable: allow.edit },
      { field: 'actions', kind: 'actions', label: t('ai.actions', 'Actions') },
    ]

    return h(admin.LumiPage, { stack: true, ariaLabel: t('ai.searchEngines', 'Search engines') },
      h('style', { href: 'ai-search-engines', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, {
        title: t('ai.searchEngines', 'Search engines'),
        description: t('ai.search.pageDesc', 'Configure web search providers for the web.search agent tool with priority failover'),
        actions: allow.create
          ? h('div', { className: 'ai-search__tools' },
              h(ui.LumiButton, { label: t('ai.search.create', 'New search engine'), icon: 'plus', appearance: 'solid', onClick: () => setDrawer({}) }))
          : null,
      }),
      !loading && rows.length === 0
          ? h(admin.LumiEmptyState, {
              kind: 'empty',
              surface: 'dashed',
              title: t('ai.search.empty', 'No search engines configured'),
              reason: t('ai.search.emptyHint', 'Add a free or API search engine so agents can search the web'),
            })
          : h(admin.LumiDataGrid, { loading,
              rows: displayRows,
              columns,
              rowKey: 'id',
              page: 1,
              pageSize: Math.max(rows.length, 20),
              total: rows.length,
              onPageChange: () => {},
              onCellEdit: ({ row, field, value }) => { if (field === 'enabled') void toggleEnabled(row, value) },
              renderRowActions: row => [
                h(ui.LumiButton, { key: 'edit', icon: 'edit', label: allow.edit ? t('ai.edit', 'Edit') : t('ai.view', 'View'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => void openEditor(row) }),
                allow.delete ? h(ui.LumiButton, { key: 'del', icon: 'delete-02', label: t('ai.delete', 'Delete'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setRemoving(row) }) : null,
              ],
            }),
      drawer !== null
        ? h(SearchEngineDrawer, {
            initial: drawer,
            drivers,
            editable: drawer?.id ? allow.edit : allow.create,
            onClose: () => setDrawer(null),
            onSaved: () => void load(),
          })
        : null,
      h(ui.LumiDialog, {
        open: Boolean(removing),
        tone: 'danger',
        title: removing ? t('ai.search.deleteTitle', 'Delete this search engine?') : '',
        description: removing ? removing.name : '',
        confirmText: t('ai.delete', 'Delete'),
        cancelText: t('ai.models.cancel', 'Cancel'),
        onOpenChange: next => { if (!next) setRemoving(null) },
        onConfirm: () => { const target = removing; setRemoving(null); if (target) void remove(target) },
      }))
  }
}
