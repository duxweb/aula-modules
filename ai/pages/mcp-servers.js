// External MCP server management (MCP Client): connect external Streamable HTTP / SSE
// MCP servers, encrypt auth headers, sync remote tools, and configure per-tool risk/enabled state.
const STYLE = `
.ai-mcp__grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,340px),1fr));gap:var(--lumi-space-4)}
.ai-mcp__card{display:flex;flex-direction:column;gap:var(--lumi-space-3);padding:var(--lumi-space-4);border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card)}
.ai-mcp__card-head{display:flex;align-items:flex-start;justify-content:space-between;gap:var(--lumi-space-2)}
.ai-mcp__card-title{margin:0;font-size:var(--lumi-fs-body);font-weight:var(--lumi-font-weight-semibold)}
.ai-mcp__card-url{margin:2px 0 0;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);word-break:break-all}
.ai-mcp__meta{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap;font-size:var(--lumi-fs-caption);color:var(--muted-foreground)}
.ai-mcp__foot{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2);margin-top:auto;padding-top:var(--lumi-space-2);border-top:1px solid var(--border)}
.ai-mcp__actions{display:flex;align-items:center;gap:var(--lumi-space-1)}
.ai-mcp__form{display:flex;flex-direction:column;gap:var(--lumi-space-5)}
.ai-mcp__pair{display:grid;grid-template-columns:repeat(auto-fit,minmax(13.75rem,1fr));gap:var(--lumi-space-4)}
.ai-mcp__section-head{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2)}
.ai-mcp__section-head h3{margin:0;font-size:var(--lumi-fs-title);font-weight:var(--lumi-font-weight-semibold)}
`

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
    h('div', { className: 'ai-mcp__form' },
      h('div', { className: 'ai-mcp__pair' },
        h(ui.LumiFormField, { label: t('ai.provider.name', 'Name'), required: true, error: errors.name, disabled: !editable, value: values.name, onChange: v => set('name', v) }),
        h(ui.LumiFormField, {
          label: t('ai.mcp.transport', 'Transport'), widget: 'Select', required: true, error: errors.transport, disabled: !editable,
          value: values.transport, onChange: v => set('transport', v || 'streamable_http'),
          options: [
            { value: 'streamable_http', label: 'Streamable HTTP' },
            { value: 'sse', label: 'SSE' },
          ],
        })),
      h('div', { className: 'ai-mcp__pair' },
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
        ? h('div', { style: { display: 'flex', flexDirection: 'column', gap: 'var(--lumi-space-3)' } },
            h('div', { className: 'ai-mcp__section-head' },
              h('h3', null, t('ai.mcp.syncedTools', 'Synced tools')),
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
              : h('div', { style: { border: '1px solid var(--border)', borderRadius: 'var(--lumi-radius-control)' } },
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
      ? h('div', { className: 'ai-mcp__actions' },
          h(ui.LumiButton, { label: t('ai.skill.import', 'Import'), icon: 'upload', appearance: 'outline', onClick: () => setImporting(true) }),
          h(ui.LumiButton, { label: t('ai.mcp.add', 'New'), icon: 'plus', appearance: 'solid', onClick: () => setDrawer({ mode: 'create', item: null }) }))
      : undefined

    return h(admin.LumiPage, { stack: true, ariaLabel: t('ai.mcpServers', 'MCP servers') },
      h('style', { href: 'ai-mcp-servers', precedence: 'default' }, STYLE),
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
            : h('div', { className: 'ai-mcp__grid' },
                servers.map(server => h('article', { key: server.id, className: 'ai-mcp__card' },
                  h('div', { className: 'ai-mcp__card-head' },
                    h('div', { style: { minWidth: 0 } },
                      h('h3', { className: 'ai-mcp__card-title' }, server.name),
                      h('p', { className: 'ai-mcp__card-url' }, server.endpoint)),
                    h(ui.LumiBadge, { label: server.transport === 'sse' ? 'SSE' : 'HTTP', tone: 'neutral', appearance: 'soft' })),
                  h('div', { className: 'ai-mcp__meta' },
                    h('span', null, t('ai.mcp.toolCount', '{count} tools', { count: server.tools?.length ?? 0 }))),
                  server.last_error ? h(ui.LumiAlert, { tone: 'danger', message: server.last_error }) : null,
                  h('div', { className: 'ai-mcp__foot' },
                    h(ui.LumiSwitch, { value: Boolean(server.enabled), disabled: !allow.edit, onChange: next => toggleEnabled(server, next) }),
                    h('div', { className: 'ai-mcp__actions' },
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
