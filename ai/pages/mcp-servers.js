// External MCP server management (MCP Client): connect external Streamable HTTP / SSE
// MCP servers, encrypt auth headers, sync remote tools, and configure per-tool risk/enabled state.

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const failureText = (t, failure) => t('ai.error.' + (failure?.raw?.error ?? failure?.code ?? 'unknown'), failure?.message || 'Request failed')
  const fieldErrors = failure => Object.fromEntries((Array.isArray(failure?.errors) ? failure.errors : []).map(item => [item.path, item.message]))

  function MCPDrawer({ initial, editable, onClose, onSaved }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const [saving, setSaving] = useState(false)
    const [syncing, setSyncing] = useState(false)
    const [errors, setErrors] = useState({})
    const [tools, setTools] = useState(() => initial?.tools || [])
    const [values, setValues] = useState(() => ({
      name: initial?.name || '',
      transport: initial?.transport || 'streamable_http',
      endpoint: initial?.endpoint || '',
      auth_token: initial?.headers?.Authorization || '',
      timeout_sec: initial?.timeout_sec || 30,
      enabled: initial?.enabled ?? true,
    }))
    const set = (k, v) => {
      setValues(cur => ({ ...cur, [k]: v }))
      setErrors(cur => (cur[k] ? { ...cur, [k]: undefined } : cur))
    }

    async function save() {
      if (saving) return
      setSaving(true)
      setErrors({})
      try {
        const headers = {}
        if (initial?.headers && typeof initial.headers === 'object') {
          for (const [k, v] of Object.entries(initial.headers)) {
            if (k !== 'Authorization' && v) headers[k] = v
          }
        }
        if (values.auth_token.trim()) headers.Authorization = values.auth_token.trim()
        const payload = {
          name: values.name,
          transport: values.transport,
          endpoint: values.endpoint,
          headers,
          timeout_sec: Number(values.timeout_sec) || 30,
          enabled: Boolean(values.enabled),
        }
        const res = await lumi.getDataProvider().custom(initial
          ? { url: 'ai/mcp-servers/' + initial.id, method: 'PUT', payload }
          : { url: 'ai/mcp-servers', method: 'POST', payload })
        const savedId = initial?.id ?? res.data?.id
        if (savedId && tools.length) {
          await lumi.getDataProvider().custom({
            url: 'ai/mcp-servers/' + savedId + '/tools',
            method: 'PUT',
            payload: { tools: tools.map(item => ({ id: item.id, risk: item.risk, enabled: Boolean(item.enabled) })) },
          })
        }
        toast.open({ tone: 'success', message: t('ai.mcp.saved', 'MCP server saved') })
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

    async function syncTools() {
      if (!initial?.id || syncing) return
      setSyncing(true)
      try {
        const res = await lumi.getDataProvider().custom({ url: 'ai/mcp-servers/' + initial.id + '/sync', method: 'POST' })
        const list = Array.isArray(res.data) ? res.data : []
        setTools(list)
        toast.open({ tone: 'success', message: t('ai.mcp.synced', 'Synced {count} tools', { count: list.length }) })
        onSaved()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
      finally {
        setSyncing(false)
      }
    }

    return h(ui.LumiDrawer, {
      open: true,
      size: 'xl',
      title: initial ? t('ai.mcp.editTitle', 'Edit MCP server') : t('ai.mcp.createTitle', 'New MCP server'),
      onOpenChange: next => { if (!next && !saving) onClose() },
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('ai.models.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        editable ? h(ui.LumiButton, { key: 'save', label: t('ai.save', 'Save'), appearance: 'solid', loading: saving, onClick: save }) : null,
      ],
    },
    h('div', { className: 'flex flex-col gap-5' },
      h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
        h(ui.LumiFormField, { label: t('ai.provider.name', 'Name'), required: true, error: errors.name, disabled: !editable, value: values.name, onChange: v => set('name', v) }),
        h(ui.LumiFormField, {
          label: t('ai.mcp.transport', 'Transport'), widget: 'Select', required: true, error: errors.transport, disabled: !editable,
          value: values.transport, onChange: v => set('transport', v || 'streamable_http'),
          options: [
            { value: 'streamable_http', label: 'Streamable HTTP' },
            { value: 'sse', label: 'SSE' },
          ],
        })),
      h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
        h(ui.LumiFormField, {
          label: t('ai.mcp.endpoint', 'Endpoint URL'), required: true, error: errors.endpoint, disabled: !editable,
          placeholder: 'https://mcp.example.com/mcp', value: values.endpoint, onChange: v => set('endpoint', v),
        }),
        h(ui.LumiFormField, {
          label: t('ai.mcp.timeout', 'Timeout (seconds)'), widget: 'NumberInput', fieldType: 'number', min: 3, max: 180, error: errors.timeout_sec, disabled: !editable,
          value: values.timeout_sec, onChange: v => set('timeout_sec', v ?? 30),
        })),
      h(ui.LumiFormField, {
        label: t('ai.mcp.authHeader', 'Authorization header'), widget: 'Input', type: 'password', autoComplete: 'new-password', disabled: !editable,
        placeholder: 'Bearer ...', help: t('ai.models.apiKeyHelp', 'Encrypted at rest; click the eye icon to view'),
        value: values.auth_token, onChange: v => set('auth_token', v),
      }),
      h(ui.LumiSwitch, { variant: 'card', label: t('ai.provider.enabled', 'Enabled'), disabled: !editable, value: Boolean(values.enabled), onChange: v => set('enabled', Boolean(v)) }),
      initial
        ? h('div', { className: 'flex flex-col gap-3' },
            h('div', { className: 'flex items-center justify-between gap-2' },
              h('h3', { className: 'm-0 text-title font-semibold' }, t('ai.mcp.syncedTools', 'Synced tools')),
              h(ui.LumiButton, { label: t('ai.mcp.sync', 'Sync tools'), icon: 'refresh', appearance: 'outline', size: 'sm', loading: syncing, onClick: syncTools })),
            tools.length
              ? h(admin.LumiDataGrid, {
                  rows: tools,
                  rowKey: 'id',
                  page: 1,
                  pageSize: Math.max(tools.length, 20),
                  total: tools.length,
                  onPageChange: () => {},
                  columns: [
                    { field: 'name', label: t('ai.provider.name', 'Name'), kind: 'code' },
                    { field: 'description', label: t('ai.label.description', 'Description') },
                    {
                      field: 'risk', label: t('ai.label.risk', 'Risk'), kind: 'badge', editable,
                      options: [{ value: 'read', label: t('ai.mcp.riskRead', 'Read') }, { value: 'write', label: t('ai.mcp.riskWrite', 'Write') }],
                      valueMap: { read: t('ai.mcp.riskRead', 'Read'), write: t('ai.mcp.riskWrite', 'Write') },
                      toneMap: { read: 'info', write: 'warning' },
                    },
                    { field: 'enabled', label: t('ai.provider.enabled', 'Enabled'), kind: 'switch', editable },
                  ],
                  onCellEdit: ({ row, field, value }) => {
                    setTools(cur => cur.map(item => item.id === row.id ? { ...item, [field]: value } : item))
                  },
                })
              : h('div', { className: 'border border-border rounded-control' },
                  h(ui.LumiEmpty, { size: 'xs', title: t('ai.mcp.noTools', 'Click "Sync tools" to fetch available tools from this server.') })))
        : null))
  }

  return function MCPServers() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const can = useAccess()
    const [servers, setServers] = useState([])
    const [loading, setLoading] = useState(true)
    const [busy, setBusy] = useState('')
    const [drawer, setDrawer] = useState(null)
    const [removing, setRemoving] = useState(null)
    const [importing, setImporting] = useState(false)
    const [importJSON, setImportJSON] = useState('')
    const [importBusy, setImportBusy] = useState(false)

    const allow = { create: can('ai.mcp-server.create'), edit: can('ai.mcp-server.edit'), delete: can('ai.mcp-server.delete') }

    const load = useCallback(async () => {
      const res = await lumi.getDataProvider().custom({ url: 'ai/mcp-servers', method: 'GET' })
      const next = Array.isArray(res.data) ? res.data : []
      setServers(next)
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

    async function openEdit(server) {
      try {
        const fresh = await load()
        setDrawer({ mode: 'edit', item: fresh.find(item => item.id === server.id) || server })
      }
      catch {
        setDrawer({ mode: 'edit', item: server })
      }
    }

    async function syncServer(server) {
      if (busy) return
      setBusy('sync:' + server.id)
      try {
        const res = await lumi.getDataProvider().custom({ url: 'ai/mcp-servers/' + server.id + '/sync', method: 'POST' })
        toast.open({ tone: 'success', message: t('ai.mcp.synced', 'Synced {count} tools', { count: res.data?.length ?? 0 }) })
        await load()
      }
      catch (err) { toast.open({ tone: 'danger', message: failureText(t, err) }) }
      finally { setBusy('') }
    }

    async function toggleEnabled(server, enabled) {
      try {
        await lumi.getDataProvider().custom({ url: 'ai/mcp-servers/' + server.id, method: 'PUT', payload: { enabled: Boolean(enabled) } })
        await load()
      }
      catch (err) { toast.open({ tone: 'danger', message: failureText(t, err) }) }
    }

    async function remove(server) {
      try {
        await lumi.getDataProvider().custom({ url: 'ai/mcp-servers/' + server.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('ai.mcp.deleted', 'MCP server deleted') })
        await load()
      }
      catch (err) { toast.open({ tone: 'danger', message: failureText(t, err) }) }
    }

    async function runImportJSON() {
      if (importBusy) return
      setImportBusy(true)
      try {
        const res = await lumi.getDataProvider().custom({
          url: 'ai/mcp-servers/import-json',
          method: 'POST',
          payload: { json: importJSON, sync: true },
        })
        const imported = res.data?.imported?.length ?? 0
        const skipped = res.data?.skipped?.length ?? 0
        toast.open({
          tone: imported > 0 ? 'success' : 'warning',
          message: skipped > 0
            ? t('ai.mcp.importedWithSkipped', 'Imported {imported}, skipped {skipped}', { imported, skipped })
            : t('ai.mcp.importedCount', 'Imported {imported} MCP servers', { imported }),
        })
        setImporting(false)
        setImportJSON('')
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
      finally {
        setImportBusy(false)
      }
    }

    const createBtn = allow.create
      ? h('div', { className: 'flex items-center gap-1' },
          h(ui.LumiButton, { label: t('ai.skill.import', 'Import'), icon: 'upload', appearance: 'outline', onClick: () => setImporting(true) }),
          h(ui.LumiButton, { label: t('ai.mcp.add', 'New'), icon: 'plus', appearance: 'solid', onClick: () => setDrawer({ mode: 'create', item: null }) }))
      : undefined

    return h(admin.LumiPage, { stack: true, ariaLabel: t('ai.mcpServers', 'MCP servers') },
      h(admin.LumiPageHeader, {
        title: t('ai.mcpServers', 'MCP servers'),
        description: t('ai.mcp.pageDesc', 'Connect external MCP servers and authorize their tools for agents'),
        actions: createBtn,
      }),
      loading
        ? h(admin.LumiLoadingState, null)
        : !servers.length
            ? h(admin.LumiEmptyState, {
                kind: 'empty',
                surface: 'dashed',
                title: t('ai.mcp.empty', 'No MCP servers yet'),
                reason: t('ai.mcp.emptyHint', 'Add an external Streamable HTTP or SSE MCP server and sync its tools'),
              })
            : h('div', { className: 'grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4' },
                servers.map(server => h('article', { key: server.id, className: 'lumi-box flex flex-col gap-3' },
                  h('div', { className: 'flex items-start justify-between gap-2' },
                    h('div', { className: 'min-w-0' },
                      h('h3', { className: 'm-0 text-body font-semibold' }, server.name),
                      h('p', { className: 'mt-1 mb-0 text-muted-foreground text-body break-all' }, server.endpoint)),
                    h(ui.LumiBadge, { label: server.transport === 'sse' ? 'SSE' : 'HTTP', tone: 'neutral', appearance: 'soft' })),
                  h('div', { className: 'flex items-center gap-2 flex-wrap text-body text-muted-foreground' },
                    h('span', null, t('ai.mcp.toolCount', '{count} tools', { count: server.tools?.length ?? 0 }))),
                  server.last_error ? h(ui.LumiAlert, { tone: 'danger', message: server.last_error }) : null,
                  h('div', { className: 'flex items-center justify-between gap-2 mt-auto pt-2 border-t border-border' },
                    h(ui.LumiSwitch, { value: Boolean(server.enabled), disabled: !allow.edit, onChange: next => toggleEnabled(server, next) }),
                    h('div', { className: 'flex items-center gap-1' },
                      h(ui.LumiButton, {
                        icon: 'refresh', label: t('ai.mcp.sync', 'Sync tools'), appearance: 'ghost', size: 'sm', shape: 'square',
                        loading: busy === 'sync:' + server.id, disabled: Boolean(busy), onClick: () => syncServer(server),
                      }),
                      allow.edit ? h(ui.LumiButton, { icon: 'edit', label: t('ai.edit', 'Edit'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => void openEdit(server) }) : null,
                      allow.delete ? h(ui.LumiButton, { icon: 'delete-02', label: t('ai.delete', 'Delete'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setRemoving(server) }) : null))))),
      h(ui.LumiDialog, {
        open: importing,
        onOpenChange: next => { if (!importBusy) setImporting(next) },
        size: 'md',
        title: t('ai.mcp.importJSON', 'Import JSON'),
        confirmText: t('ai.skill.parseImport', 'Import'),
        cancelText: t('ai.models.cancel', 'Cancel'),
        loading: importBusy,
        onConfirm: runImportJSON,
      },
      h(ui.LumiTextarea, {
        value: importJSON,
        rows: 10,
        placeholder: '{\n  "mcpServers": {\n    "docs": {\n      "url": "https://example.com/mcp",\n      "transport": "streamable_http"\n    }\n  }\n}',
        onChange: setImportJSON,
      })),
      h(ui.LumiDialog, {
        open: Boolean(removing),
        onOpenChange: next => { if (!next) setRemoving(null) },
        tone: 'danger',
        title: removing ? t('ai.mcp.deleteTitle', 'Delete this MCP server?') : '',
        description: removing ? removing.name : '',
        confirmText: t('ai.delete', 'Delete'),
        cancelText: t('ai.models.cancel', 'Cancel'),
        onConfirm: () => { const target = removing; setRemoving(null); void remove(target) },
      }),
      drawer
        ? h(MCPDrawer, {
            key: drawer.mode + ':' + (drawer.item?.id ?? 'new'),
            initial: drawer.item,
            editable: drawer.mode === 'create' ? allow.create : allow.edit,
            onClose: () => setDrawer(null),
            onSaved: () => { void load() },
          })
        : null)
  }
}
