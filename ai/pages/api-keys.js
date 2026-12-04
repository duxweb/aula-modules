// External API keys management: issue & manage aula_sk_ keys for OpenAI-compatible
// (/api/v1/*) and native (/api/ai/v1/*) endpoints, with eye-reveal secret display.
const STYLE = `
.ai-keys__form{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
.ai-keys__pair{display:grid;grid-template-columns:repeat(auto-fit,minmax(12.5rem,1fr));gap:var(--lumi-space-4)}
.ai-keys__secret{display:flex;align-items:center;gap:var(--lumi-space-2)}
.ai-keys__secret>*:first-child{flex:1;min-width:0}
`

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const failureText = (t, failure) => t('ai.error.' + (failure?.raw?.error ?? failure?.code ?? 'unknown'), failure?.message || 'Request failed')
  const fieldErrors = failure => Object.fromEntries((Array.isArray(failure?.errors) ? failure.errors : []).map(item => [item.path, item.message]))

  function APIKeyDrawer({ initial, assistants, editable, onClose, onSaved }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const [saving, setSaving] = useState(false)
    const [errors, setErrors] = useState({})
    const [revealedKey, setRevealedKey] = useState(initial?.key || '')
    const [values, setValues] = useState(() => ({
      name: initial?.name || '',
      assistant_ids: Array.isArray(initial?.assistant_ids) ? initial.assistant_ids.map(String) : [],
      scopes: Array.isArray(initial?.scopes) && initial.scopes.length ? initial.scopes : ['openai', 'chat'],
      allow_admin_assistants: Boolean(initial?.allow_admin_assistants),
      rpm_limit: initial?.rpm_limit ?? 60,
      daily_token_limit: initial?.daily_token_limit ?? 0,
      total_token_limit: initial?.total_token_limit ?? 0,
      enabled: initial?.enabled ?? true,
    }))
    const set = (k, v) => {
      setValues(cur => ({ ...cur, [k]: v }))
      setErrors(cur => (cur[k] ? { ...cur, [k]: undefined } : cur))
    }

    const assistantOptions = useMemo(
      () => (assistants || [])
        .filter(a => values.allow_admin_assistants || a.type === 'user')
        .map(a => ({ value: String(a.id), label: `${a.name} (${a.type === 'user' ? t('ai.assistant.typeUser', 'User') : t('ai.assistant.typeAdmin', 'Admin')})` })),
      [assistants, values.allow_admin_assistants, t],
    )

    async function copyKey() {
      if (!revealedKey) return
      try {
        await navigator.clipboard.writeText(revealedKey)
        toast.open({ tone: 'success', message: t('ai.apiKey.copied', 'API key copied') })
      }
      catch {
        toast.open({ tone: 'warning', message: t('ai.apiKey.copyFailed', 'Copy failed') })
      }
    }

    async function save() {
      if (saving) return
      setSaving(true)
      setErrors({})
      try {
        const payload = {
          name: values.name,
          assistant_ids: values.assistant_ids.map(Number).filter(Boolean),
          scopes: values.scopes,
          allow_admin_assistants: Boolean(values.allow_admin_assistants),
          rpm_limit: Number(values.rpm_limit) || 0,
          daily_token_limit: Number(values.daily_token_limit) || 0,
          total_token_limit: Number(values.total_token_limit) || 0,
          enabled: Boolean(values.enabled),
        }
        const res = await lumi.getDataProvider().custom(initial
          ? { url: 'ai/api-keys/' + initial.id, method: 'PUT', payload }
          : { url: 'ai/api-keys', method: 'POST', payload })
        if (!initial && res.data?.key) {
          setRevealedKey(res.data.key)
          toast.open({ tone: 'success', message: t('ai.apiKey.saved', 'API key saved') })
          onSaved()
          return
        }
        toast.open({ tone: 'success', message: t('ai.apiKey.saved', 'API key saved') })
        onSaved()
        onClose()
      }
      catch (err) {
        const fields = fieldErrors(err)
        setErrors(fields)
        if (!Object.keys(fields).length) toast.open({ tone: 'danger', message: failureText(t, err) })
      }
      finally {
        setSaving(false)
      }
    }

    return h(ui.LumiDrawer, {
      open: true,
      size: 'lg',
      title: initial ? t('ai.apiKey.editTitle', 'Edit API key') : t('ai.apiKey.createTitle', 'New API key'),
      onOpenChange: next => { if (!next && !saving) onClose() },
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('ai.models.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        editable ? h(ui.LumiButton, { key: 'save', label: t('ai.save', 'Save'), appearance: 'solid', loading: saving, onClick: save }) : null,
      ],
    },
    h('div', { className: 'ai-keys__form' },
      revealedKey
        ? h(ui.LumiFormField, {
            label: t('ai.apiKey.secret', 'API key'),
            help: t('ai.models.apiKeyHelp', 'Encrypted at rest; click the eye icon to view'),
          },
          h('div', { className: 'ai-keys__secret' },
            h(ui.LumiInput, { value: revealedKey, type: 'password', readonly: true }),
            h(ui.LumiButton, { icon: 'copy-01', label: t('ai.apiKey.copy', 'Copy'), appearance: 'outline', onClick: copyKey })))
        : null,
      h(ui.LumiFormField, { label: t('ai.provider.name', 'Name'), required: true, error: errors.name, disabled: !editable, value: values.name, onChange: v => set('name', v) }),
      h(ui.LumiFormField, { label: t('ai.apiKey.scopes', 'Allowed protocols'), error: errors.scopes },
        h(ui.LumiCheckboxGroup, {
          direction: 'row',
          value: values.scopes,
          disabled: !editable,
          options: [
            { value: 'openai', label: t('ai.apiKey.scopeOpenAI', 'OpenAI (/api/v1)') },
            { value: 'chat', label: t('ai.apiKey.scopeChat', 'Native chat (/api/ai/v1)') },
            { value: 'embeddings', label: t('ai.apiKey.scopeEmbeddings', 'Embeddings') },
          ],
          onChange: next => set('scopes', Array.isArray(next) ? next : []),
        })),
      h(ui.LumiFormField, {
        label: t('ai.apiKey.assistants', 'Authorized agents'),
        help: t('ai.apiKey.assistantsHelp', 'Leave empty to allow all enabled user agents'),
      },
      h(ui.LumiMultiSelect, {
        value: values.assistant_ids,
        options: assistantOptions,
        searchable: true,
        clearable: true,
        disabled: !editable,
        placeholder: t('ai.apiKey.allUserAgents', 'All enabled user agents'),
        onChange: next => set('assistant_ids', Array.isArray(next) ? next.map(String) : []),
      })),
      h(ui.LumiSwitch, {
        variant: 'card',
        label: t('ai.apiKey.allowAdmin', 'Allow admin-type agents'),
        disabled: !editable,
        value: Boolean(values.allow_admin_assistants),
        onChange: v => set('allow_admin_assistants', Boolean(v)),
      }),
      h('div', { className: 'ai-keys__pair' },
        h(ui.LumiFormField, { label: t('ai.apiKey.rpm', 'RPM limit'), widget: 'NumberInput', fieldType: 'number', min: 0, disabled: !editable, value: values.rpm_limit, onChange: v => set('rpm_limit', v ?? 0) }),
        h(ui.LumiFormField, { label: t('ai.apiKey.dailyTokens', 'Daily token limit'), widget: 'NumberInput', fieldType: 'number', min: 0, disabled: !editable, help: t('ai.apiKey.zeroUnlimited', '0 = unlimited'), value: values.daily_token_limit, onChange: v => set('daily_token_limit', v ?? 0) }),
        h(ui.LumiFormField, { label: t('ai.apiKey.totalTokens', 'Total token limit'), widget: 'NumberInput', fieldType: 'number', min: 0, disabled: !editable, help: t('ai.apiKey.zeroUnlimited', '0 = unlimited'), value: values.total_token_limit, onChange: v => set('total_token_limit', v ?? 0) })),
      h(ui.LumiSwitch, { variant: 'card', label: t('ai.provider.enabled', 'Enabled'), disabled: !editable, value: Boolean(values.enabled), onChange: v => set('enabled', Boolean(v)) })))
  }

  return function APIKeys() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const can = useAccess()
    const [rows, setRows] = useState([])
    const [assistants, setAssistants] = useState([])
    const [loading, setLoading] = useState(true)
    const [drawer, setDrawer] = useState(null)
    const [removing, setRemoving] = useState(null)

    const allow = { create: can('ai.api-key.create'), edit: can('ai.api-key.edit'), delete: can('ai.api-key.delete') }

    const load = useCallback(async () => {
      const data = lumi.getDataProvider()
      const [keysRes, asstRes] = await Promise.all([
        data.custom({ url: 'ai/api-keys', method: 'GET' }),
        data.custom({ url: 'ai/assistants', method: 'GET' }).catch(() => ({ data: [] })),
      ])
      const next = Array.isArray(keysRes.data) ? keysRes.data : []
      setRows(next)
      setAssistants(Array.isArray(asstRes.data) ? asstRes.data : [])
      return next
    }, [lumi])

    useEffect(() => {
      load().catch(err => toast.open({ tone: 'danger', message: failureText(t, err) })).finally(() => setLoading(false))
    }, [load])

    useEffect(() => {
      const onMutated = () => { void load().catch(() => {}) }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    async function openEdit(row) {
      try {
        const fresh = await load()
        setDrawer({ mode: 'edit', item: fresh.find(item => item.id === row.id) || row })
      }
      catch {
        setDrawer({ mode: 'edit', item: row })
      }
    }

    async function toggleEnabled(row, enabled) {
      try {
        await lumi.getDataProvider().custom({ url: 'ai/api-keys/' + row.id, method: 'PUT', payload: { enabled: Boolean(enabled) } })
        await load()
      }
      catch (err) { toast.open({ tone: 'danger', message: failureText(t, err) }) }
    }

    async function remove(row) {
      try {
        await lumi.getDataProvider().custom({ url: 'ai/api-keys/' + row.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('ai.apiKey.deleted', 'API key deleted') })
        await load()
      }
      catch (err) { toast.open({ tone: 'danger', message: failureText(t, err) }) }
    }

    const columns = [
      { field: 'name', label: t('ai.provider.name', 'Name') },
      { field: 'key_prefix', label: t('ai.apiKey.secret', 'API key'), kind: 'code' },
      { field: 'scopes', label: t('ai.apiKey.scopes', 'Protocols'), kind: 'tags' },
      { field: 'rpm_limit', label: t('ai.apiKey.rpm', 'RPM') },
      { field: 'used_tokens', label: t('ai.apiKey.usedTokens', 'Used tokens') },
      { field: 'enabled', label: t('ai.provider.enabled', 'Enabled'), kind: 'switch', editable: allow.edit },
      { field: 'actions', label: t('ai.label.actions', 'Actions'), kind: 'actions' },
    ]

    const createBtn = allow.create
      ? h(ui.LumiButton, { label: t('ai.create', 'New'), icon: 'plus', appearance: 'solid', onClick: () => setDrawer({ mode: 'create', item: null }) })
      : undefined

    return h(admin.LumiPage, { stack: true, ariaLabel: t('ai.apiKeys', 'API keys') },
      h('style', { href: 'ai-api-keys', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, {
        title: t('ai.apiKeys', 'API keys'),
        description: t('ai.apiKey.pageDesc', 'Issue API keys for OpenAI-compatible (/api/v1) and native (/api/ai/v1) integration'),
        actions: createBtn,
      }),
      !loading && !rows.length
            ? h(admin.LumiEmptyState, {
                kind: 'empty',
                surface: 'dashed',
                title: t('ai.apiKey.empty', 'No API keys yet'),
                reason: t('ai.apiKey.emptyHint', 'Create a key to connect external applications or SDKs'),
              })
            : h(admin.LumiDataGrid, { loading,
                rows,
                columns,
                rowKey: 'id',
                page: 1,
                pageSize: Math.max(rows.length, 20),
                total: rows.length,
                onPageChange: () => {},
                onCellEdit: ({ row, field, value }) => { if (field === 'enabled') void toggleEnabled(row, value) },
                renderRowActions: row => [
                  allow.edit ? h(ui.LumiButton, { key: 'edit', icon: 'edit', label: t('ai.edit', 'Edit'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => void openEdit(row) }) : null,
                  allow.delete ? h(ui.LumiButton, { key: 'del', icon: 'delete-02', label: t('ai.delete', 'Delete'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setRemoving(row) }) : null,
                ],
              }),
      h(ui.LumiDialog, {
        open: Boolean(removing),
        onOpenChange: next => { if (!next) setRemoving(null) },
        tone: 'danger',
        title: removing ? t('ai.apiKey.deleteTitle', 'Delete this API key?') : '',
        description: removing ? removing.name : '',
        confirmText: t('ai.delete', 'Delete'),
        cancelText: t('ai.models.cancel', 'Cancel'),
        onConfirm: () => { const target = removing; setRemoving(null); void remove(target) },
      }),
      drawer
        ? h(APIKeyDrawer, {
            key: drawer.mode + ':' + (drawer.item?.id ?? 'new'),
            initial: drawer.item,
            assistants,
            editable: drawer.mode === 'create' ? allow.create : allow.edit,
            onClose: () => setDrawer(null),
            onSaved: () => { void load() },
          })
        : null)
  }
}
