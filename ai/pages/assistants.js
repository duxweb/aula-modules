// Assistants management: list with tinted icon tiles, type filter views,
// and an xl tabbed drawer for identity, draggable multi-model routing, and capabilities.
import { SWATCHES, failureText, fieldErrors, getUseAccess } from './shared.js'

const STYLE = `
.ai-asst__search{width:min(17.5rem,100%)}
.ai-asst__preview{display:flex;align-items:center;gap:var(--lumi-space-3);padding:var(--lumi-space-3) var(--lumi-space-4);border-radius:var(--lumi-radius-panel);background:var(--muted)}
.ai-asst__tile{display:inline-flex;align-items:center;justify-content:center;width:2.5rem;height:2.5rem;flex:none;border-radius:var(--lumi-radius-control)}
`

function tileStyle(color) {
  if (color && /^#[0-9a-f]{6}$/i.test(color)) {
    return { backgroundColor: `color-mix(in oklab, ${color} 15%, transparent)`, color }
  }
  return { backgroundColor: 'var(--muted)', color: 'var(--muted-foreground)' }
}

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = getUseAccess(runtime)

  function buildToolTree(tools, t) {
    const groups = new Map()
    for (const item of tools || []) {
      const g = item.group || 'general'
      if (!groups.has(g)) groups.set(g, [])
      groups.get(g).push({
        value: item.name,
        label: item.label_key ? t(item.label_key, item.label || item.name) : (item.label || item.name),
        note: [item.risk, item.description].filter(Boolean).join(' — '),
      })
    }
    return Array.from(groups, ([group, children]) => ({
      value: 'group:' + group,
      label: group,
      children,
    }))
  }

  function buildMCPTree(servers) {
    return (servers || [])
      .filter(s => Array.isArray(s.tools) && s.tools.length > 0)
      .map(s => ({
        value: 'server:' + s.id,
        label: s.name,
        children: s.tools.map(tool => ({
          value: tool.key,
          label: tool.name,
          note: [tool.risk, tool.description].filter(Boolean).join(' — '),
        })),
      }))
  }

  let routeSeq = 0
  const makeRoute = item => ({
    key: 'r' + (routeSeq += 1),
    model_id: item?.model_id ?? null,
    weight: Number(item?.weight) > 0 ? Number(item.weight) : 1,
    reasoning_effort: item?.reasoning_effort ?? '',
    enabled: item?.enabled ?? true,
  })

  const valuesFromAssistant = (record, meta) => record
    ? {
        name: record.name || '',
        icon: record.icon || 'robotic',
        color: record.color || '#3b82f6',
        type: record.type || 'admin',
        description: record.description || '',
        instruction: record.instruction || '',
        model_strategy: record.model_strategy || 'failover',
        models: (record.models?.length ? record.models : []).map(makeRoute),
        tools: Array.isArray(record.tools) ? record.tools : [],
        skill_ids: Array.isArray(record.skill_ids) ? record.skill_ids.map(String) : [],
        mcp_tools: Array.isArray(record.mcp_tools) ? record.mcp_tools : [],
        knowledge_base_ids: Array.isArray(record.knowledge_base_ids) ? record.knowledge_base_ids.map(String) : [],
        approval_mode: record.approval_mode || 'ask',
        max_iterations: record.max_iterations || 20,
        summary_threshold: record.summary_threshold || 80,
        enabled: record.enabled ?? true,
      }
    : {
        name: '',
        icon: 'robotic',
        color: '#3b82f6',
        type: 'admin',
        description: '',
        instruction: '',
        model_strategy: 'failover',
        models: meta.models?.length ? [makeRoute({ model_id: meta.models[0].id })] : [],
        tools: [],
        skill_ids: [],
        mcp_tools: [],
        knowledge_base_ids: [],
        approval_mode: 'ask',
        max_iterations: 20,
        summary_threshold: 80,
        enabled: true,
      }

  function AssistantDrawer({ initial, meta, editable, onClose, onSaved }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const [tab, setTab] = useState('basic')
    const [saving, setSaving] = useState(false)
    const [fetching, setFetching] = useState(Boolean(initial?.id))
    const [errors, setErrors] = useState({})
    const [values, setValues] = useState(() => valuesFromAssistant(initial, meta))

    useEffect(() => {
      if (!initial?.id) {
        setFetching(false)
        return
      }
      let cancelled = false
      setFetching(true)
      lumi.getDataProvider().custom({ url: 'ai/assistants/' + initial.id, method: 'GET' })
        .then((res) => {
          if (!cancelled && res?.data) setValues(valuesFromAssistant(res.data, meta))
        })
        .catch((err) => {
          if (!cancelled) toast.open({ tone: 'danger', message: failureText(t, err) })
        })
        .finally(() => {
          if (!cancelled) setFetching(false)
        })
      return () => { cancelled = true }
    }, [initial?.id, lumi])

    const set = (field, value) => {
      setValues(cur => ({ ...cur, [field]: value }))
      setErrors(cur => (cur[field] ? { ...cur, [field]: undefined } : cur))
    }

    const availableTools = useMemo(
      () => (values.type === 'user' ? meta.tools?.user : meta.tools?.admin) || [],
      [meta.tools, values.type],
    )
    const toolTree = useMemo(() => buildToolTree(availableTools, t), [availableTools, t])
    const mcpTree = useMemo(() => buildMCPTree(meta.mcp_servers), [meta.mcp_servers])
    const modelCascaderOptions = useMemo(() => {
      const grouped = new Map()
      for (const m of (meta.models || [])) {
        const pid = m.provider_id ?? 0
        const key = 'p:' + pid
        if (!grouped.has(key)) {
          grouped.set(key, {
            value: key,
            label: m.provider_name || t('ai.providers', 'Provider'),
            children: [],
          })
        }
        grouped.get(key).children.push({ value: m.id, label: m.model })
      }
      return Array.from(grouped.values())
    }, [meta.models, t])
    const modelMap = useMemo(() => new Map((meta.models || []).map(m => [m.id, m])), [meta.models])
    const skillOptions = useMemo(
      () => (meta.skills || []).map(sk => ({
        value: String(sk.id),
        label: sk.name,
        icon: sk.icon || 'book-open-01',
        description: [
          sk.inject_mode === 'always' ? t('ai.skill.modeAlways', 'Always inject') : t('ai.skill.modeOnDemand', 'On demand'),
          sk.description || sk.slug,
        ].filter(Boolean).join(' — '),
      })),
      [meta.skills, t],
    )

    const kbOptions = useMemo(
      () => (meta.knowledge_bases || []).map(kb => ({
        value: String(kb.id),
        label: kb.name,
        icon: kb.icon || 'book-open-01',
        description: [kb.scope && kb.scope !== 'general' ? kb.scope : '', kb.description].filter(Boolean).join(' — '),
      })),
      [meta.knowledge_bases],
    )

    const changeType = (nextType) => {
      const nextAllowed = new Set(((nextType === 'user' ? meta.tools?.user : meta.tools?.admin) || []).map(item => item.name))
      setValues(cur => ({
        ...cur,
        type: nextType,
        tools: cur.tools.filter(name => nextAllowed.has(name)),
      }))
    }

    const strategyHelp = {
      failover: t('ai.assistant.strategyFailoverHelp', 'Uses models in drag order; fails over to the next model on error'),
      round_robin: t('ai.assistant.strategyRoundRobinHelp', 'Distributes turns evenly across healthy models in order'),
      least_used: t('ai.assistant.strategyLeastUsedHelp', 'Picks the healthy model with the lowest recent global usage'),
      weighted: t('ai.assistant.strategyWeightedHelp', 'Balances traffic proportionally by each row weight'),
    }[values.model_strategy] || ''

    async function save() {
      if (saving) return
      setSaving(true)
      setErrors({})
      try {
        const payload = {
          name: values.name,
          icon: values.icon,
          color: values.color,
          type: values.type,
          description: values.description,
          instruction: values.instruction,
          model_strategy: values.model_strategy,
          models: values.models
            .filter(r => r.model_id)
            .map(r => ({
              model_id: Number(r.model_id),
              weight: Number(r.weight) > 0 ? Number(r.weight) : 1,
              reasoning_effort: r.reasoning_effort || '',
              enabled: Boolean(r.enabled),
            })),
          tools: values.tools.filter(v => !String(v).startsWith('group:')),
          skill_ids: values.skill_ids.map(v => Number(v)).filter(Boolean),
          mcp_tools: values.mcp_tools.filter(v => !String(v).startsWith('server:')),
          knowledge_base_ids: values.knowledge_base_ids.map(v => Number(v)).filter(Boolean),
          approval_mode: values.type === 'admin' ? values.approval_mode : 'auto',
          max_iterations: Number(values.max_iterations) || 20,
          summary_threshold: Number(values.summary_threshold) || 80,
          enabled: Boolean(values.enabled),
        }
        await lumi.getDataProvider().custom(initial
          ? { url: 'ai/assistants/' + initial.id, method: 'PUT', payload }
          : { url: 'ai/assistants', method: 'POST', payload })
        toast.open({ tone: 'success', message: t('ai.assistant.saved', 'Agent saved') })
        onSaved()
        onClose()
      }
      catch (failure) {
        const fields = fieldErrors(failure)
        setErrors(fields)
        if (fields.models || fields.model_strategy || fields.max_iterations || fields.summary_threshold || fields.approval_mode) {
          setTab('models')
        } else if (fields.tools) {
          setTab('capabilities')
        } else if (fields.name || fields.instruction || fields.icon || fields.color) {
          setTab('basic')
        }
        if (!Object.keys(fields).length) toast.open({ tone: 'danger', message: failureText(t, failure) })
      }
      finally {
        setSaving(false)
      }
    }

    const repeaterColumns = [
      { key: 'model_id', label: t('ai.label.model', 'Model'), width: '300px' },
      { key: 'reasoning_effort', label: t('ai.models.reasoningEfforts', 'Reasoning effort'), width: '150px' },
      ...(values.model_strategy === 'weighted' ? [{ key: 'weight', label: t('ai.assistant.weight', 'Weight'), width: '96px' }] : []),
      { key: 'enabled', label: t('ai.provider.enabled', 'Enabled'), width: '72px', align: 'center' },
    ]

    const basicTab = h('div', { className: 'flex flex-col gap-4 pt-4' },
      h('div', { className: 'ai-asst__preview' },
        h('span', { className: 'ai-asst__tile', style: tileStyle(values.color) },
          h(ui.LumiIcon, { name: values.icon || 'robotic', size: 20 })),
        h('div', { className: 'min-w-0 flex-1' },
          h('div', { className: 'flex items-center gap-2' },
            h('span', { className: 'text-sm font-semibold truncate' }, values.name || t('ai.assistant.unnamed', 'Unnamed agent')),
            h(ui.LumiBadge, {
              label: values.type === 'user' ? t('ai.assistant.typeUser', 'User') : t('ai.assistant.typeAdmin', 'Admin'),
              tone: values.type === 'user' ? 'info' : 'brand',
              appearance: 'soft',
            })),
          h('p', { className: 'mt-1 mb-0 text-muted-foreground text-sm truncate' }, values.description || t('ai.assistant.previewHint', 'Configure icon, color, routing strategy and tools')))),
      h(ui.LumiFormField, {
        label: t('ai.provider.name', 'Name'), required: true, error: errors.name, disabled: !editable,
        value: values.name, onChange: value => set('name', value),
      }),
      h(ui.LumiFormField, {
        label: t('ai.assistant.type', 'Agent type'), required: true, error: errors.type,
        help: values.type === 'user'
          ? t('ai.assistant.typeUserHelp', 'For end users and external APIs; only user-scoped tools can be selected')
          : t('ai.assistant.typeAdminHelp', 'For back-office administrators with RBAC and approval controls'),
      },
      h(admin.LumiSegmented, {
        fullWidth: true,
        value: values.type,
        options: [
          { value: 'admin', label: t('ai.assistant.typeAdmin', 'Admin') },
          { value: 'user', label: t('ai.assistant.typeUser', 'User') },
        ],
        onChange: next => { if (editable && next) changeType(next) },
      })),
      h(ui.LumiFormField, { label: t('ai.assistant.icon', 'Icon'), error: errors.icon },
        h(ui.LumiIconPicker, {
          value: values.icon, color: values.color, clearable: true, disabled: !editable,
          onChange: value => set('icon', value || 'robotic'),
        })),
      h(ui.LumiFormField, { label: t('ai.assistant.color', 'Color'), error: errors.color },
        h(ui.LumiColorSwatches, {
          value: values.color, swatches: SWATCHES, allowCustom: true, disabled: !editable,
          onChange: value => set('color', value),
        })),
      h(ui.LumiFormField, {
        label: t('ai.label.description', 'Description'), disabled: !editable,
        value: values.description, onChange: value => set('description', value),
      }),
      h(ui.LumiFormField, {
        label: t('ai.assistant.instruction', 'Instructions'), widget: 'Textarea', rows: 5, error: errors.instruction, disabled: !editable,
        help: t('ai.assistant.instructionHelp', 'Optional. Uses the built-in base prompt when empty; entered text is appended as additional instructions.'),
        value: values.instruction, onChange: value => set('instruction', value),
      }),
      h(ui.LumiSwitch, {
        variant: 'card',
        label: t('ai.provider.enabled', 'Enabled'),
        disabled: !editable,
        value: Boolean(values.enabled),
        onChange: value => set('enabled', Boolean(value)),
      }))

    const modelsTab = h('div', { className: 'flex flex-col gap-4 pt-4' },
      h(ui.LumiFormField, { label: t('ai.assistant.modelStrategy', 'Model routing strategy'), help: strategyHelp, error: errors.model_strategy },
        h(admin.LumiSegmented, {
          fullWidth: true,
          value: values.model_strategy,
          options: [
            { value: 'failover', label: t('ai.assistant.strategyFailover', 'Failover') },
            { value: 'round_robin', label: t('ai.assistant.strategyRoundRobin', 'Round robin') },
            { value: 'least_used', label: t('ai.assistant.strategyLeastUsed', 'Least used') },
            { value: 'weighted', label: t('ai.assistant.strategyWeighted', 'Weighted') },
          ],
          onChange: next => { if (editable && next) set('model_strategy', next) },
        })),
      h(ui.LumiFormField, {
        label: t('ai.assistant.modelRoutes', 'Chat models (drag to reorder)'),
        required: true,
        error: errors.models,
      },
      h(ui.LumiRepeater, {
        value: values.models,
        columns: repeaterColumns,
        rowKey: 'key',
        newRow: { model_id: meta.models?.[0]?.id ?? null, weight: 1, reasoning_effort: '', enabled: true },
        sortable: editable,
        duplicable: false,
        disabled: !editable,
        min: 1,
        addLabel: t('ai.models.addModel', 'Add model'),
        emptyText: t('ai.assistant.noModels', 'Add at least one chat model'),
        onChange: next => set('models', Array.isArray(next) ? next : []),
      },
      values.models.map((row, index) => {
        const metaModel = modelMap.get(row.model_id)
        const cascaderValue = metaModel ? ['p:' + (metaModel.provider_id ?? 0), metaModel.id] : []
        const effortOpts = (metaModel?.reasoning_efforts || []).map(e => ({ value: e, label: e }))
        const patchRow = (field, val) => {
          set('models', values.models.map((item, i) => i === index ? { ...item, [field]: val } : item))
        }
        const changeModel = (path) => {
          const nextId = Array.isArray(path) && path.length ? Number(path[path.length - 1]) : null
          const nextMeta = nextId ? modelMap.get(nextId) : null
          const nextEfforts = nextMeta?.reasoning_efforts || []
          const nextEffort = row.reasoning_effort && nextEfforts.includes(row.reasoning_effort) ? row.reasoning_effort : ''
          set('models', values.models.map((item, i) => i === index ? { ...item, model_id: nextId, reasoning_effort: nextEffort } : item))
        }
        return h(ui.LumiRepeaterRow, { key: row.key, index },
          h(ui.LumiCascader, {
            value: cascaderValue,
            options: modelCascaderOptions,
            searchable: true,
            separator: ' / ',
            disabled: !editable,
            placeholder: t('ai.label.chatModel', 'Chat model'),
            onChange: changeModel,
          }),
          h(ui.LumiSelect, {
            value: row.reasoning_effort || null, options: effortOpts, clearable: true, disabled: !editable || !effortOpts.length,
            placeholder: t('ai.models.defaultShort', 'Default'),
            onChange: val => patchRow('reasoning_effort', val ?? ''),
          }),
          ...(values.model_strategy === 'weighted'
            ? [h(ui.LumiNumberInput, {
                value: row.weight, min: 1, max: 100, disabled: !editable,
                onChange: val => patchRow('weight', val ?? 1),
              })]
            : []),
          h(ui.LumiSwitch, {
            value: Boolean(row.enabled), disabled: !editable,
            onChange: val => patchRow('enabled', Boolean(val)),
          }))
      }))),
      h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
        h(ui.LumiFormField, {
          label: t('ai.label.maximumIterations', 'Maximum iterations'), widget: 'NumberInput', fieldType: 'number', min: 1, max: 100,
          error: errors.max_iterations, disabled: !editable,
          value: values.max_iterations, onChange: value => set('max_iterations', value ?? 20),
        }),
        h(ui.LumiFormField, {
          label: t('ai.assistant.summaryThreshold', 'Context summary threshold'),
          help: t('ai.assistant.summaryThresholdHelp', 'Automatically summarize history when context reaches this percentage'),
          error: errors.summary_threshold,
        },
        h(ui.LumiNumberInput, {
          min: 10, max: 95, step: 5, suffix: '%', disabled: !editable,
          value: values.summary_threshold, onChange: value => set('summary_threshold', value ?? 80),
        }))),
      values.type === 'admin'
        ? h(ui.LumiFormField, {
            label: t('ai.assistant.approvalMode', 'Approval mode'), widget: 'Select', required: true, error: errors.approval_mode, disabled: !editable,
            value: values.approval_mode, onChange: value => set('approval_mode', value ?? 'ask'),
            options: [
              { value: 'ask', label: t('ai.label.ask', 'Ask') },
              { value: 'auto', label: t('ai.label.autoApproveWriteTools', 'Auto approve write tools') },
            ],
          })
        : h('p', { className: 'm-0 text-muted-foreground text-sm' }, t('ai.assistant.userNoApproval', 'User-type agents execute allowed user tools directly without back-office approval.')))

    const capabilitiesTab = h('div', { className: 'flex flex-col gap-4 pt-4' },
      h('div', null,
        h('div', { className: 'flex items-center justify-between gap-2 mb-2' },
          h('strong', null, t('ai.assistant.builtinTools', 'Built-in tools')),
          h('span', { className: 'text-muted-foreground text-caption' }, t('ai.assistant.selectedCount', '{count} selected', { count: values.tools.length }))),
        values.type === 'admin'
          ? h('p', { className: 'm-0 mb-2 text-muted-foreground text-sm' }, t('ai.assistant.adminToolsDefaultHint', "Admin agents automatically inherit back-office management capabilities matching the signed-in administrator's permissions. Select additional agent tools (such as knowledge search) below."))
          : null,
        errors.tools ? h('p', { className: 'm-0 mb-2 text-error text-label' }, errors.tools) : null,
        h('div', { className: 'rounded-panel bg-subtle p-3 max-h-72 overflow-y-auto' },
          h(ui.LumiTree, {
            items: toolTree,
            value: values.tools,
            checkable: true,
            checkStrategy: 'leaf',
            searchable: toolTree.length > 0,
            defaultExpandAll: true,
            disabled: !editable,
            empty: t('ai.assistant.noToolsForType', 'No tools are registered for this agent type yet.'),
            ariaLabel: t('ai.assistant.builtinTools', 'Built-in tools'),
            onChange: next => set('tools', Array.isArray(next) ? next.map(String) : []),
          }))),
      h('div', null,
        h('div', { className: 'flex items-center justify-between gap-2 mb-2' },
          h('strong', null, t('ai.skills', 'Skills')),
          h('span', { className: 'text-muted-foreground text-caption' }, t('ai.assistant.selectedCount', '{count} selected', { count: values.skill_ids.length }))),
        h(ui.LumiListbox, {
          value: values.skill_ids,
          options: skillOptions,
          multiple: true,
          maxHeight: 220,
          disabled: !editable,
          empty: t('ai.assistant.noSkills', 'No enabled skills yet.'),
          ariaLabel: t('ai.skills', 'Skills'),
          onChange: next => set('skill_ids', Array.isArray(next) ? next.map(String) : []),
        })),
      h('div', null,
        h('div', { className: 'flex items-center justify-between gap-2 mb-2' },
          h('strong', null, t('ai.assistant.knowledgeBases', 'Knowledge bases')),
          h('span', { className: 'text-muted-foreground text-caption' }, t('ai.assistant.selectedCount', '{count} selected', { count: values.knowledge_base_ids.length }))),
        h(ui.LumiListbox, {
          value: values.knowledge_base_ids,
          options: kbOptions,
          multiple: true,
          maxHeight: 220,
          disabled: !editable,
          empty: t('ai.assistant.noKnowledgeBases', 'No enabled knowledge bases yet'),
          ariaLabel: t('ai.assistant.knowledgeBases', 'Knowledge bases'),
          onChange: next => set('knowledge_base_ids', Array.isArray(next) ? next.map(String) : []),
        })),
      h('div', null,
        h('div', { className: 'flex items-center justify-between gap-2 mb-2' },
          h('strong', null, t('ai.assistant.mcpTools', 'MCP server tools')),
          h('span', { className: 'text-muted-foreground text-caption' }, t('ai.assistant.selectedCount', '{count} selected', { count: values.mcp_tools.length }))),
        h('div', { className: 'rounded-panel bg-subtle p-3 max-h-72 overflow-y-auto' },
          h(ui.LumiTree, {
            items: mcpTree,
            value: values.mcp_tools,
            checkable: true,
            checkStrategy: 'leaf',
            searchable: mcpTree.length > 0,
            defaultExpandAll: true,
            disabled: !editable,
            empty: t('ai.assistant.noMcpTools', 'Configure and sync an external MCP server first.'),
            ariaLabel: t('ai.assistant.mcpTools', 'MCP server tools'),
            onChange: next => set('mcp_tools', Array.isArray(next) ? next.map(String) : []),
          }))))

    return h(ui.LumiDrawer, {
      id: 'ai-assistant-drawer',
      open: true,
      size: 'xl',
      title: initial ? t('ai.page.assistants.edit.title', 'Edit agent') : t('ai.page.assistants.create.title', 'New agent'),
      onOpenChange: next => { if (!next && !saving) onClose() },
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('ai.models.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        editable
          ? h(ui.LumiButton, { key: 'save', label: t('ai.save', 'Save'), appearance: 'solid', loading: saving, disabled: fetching, onClick: save })
          : null,
      ],
    },
    fetching
      ? h(admin.LumiLoadingState, null)
      : h(ui.LumiTabs, {
      variant: 'line',
      value: tab,
      onChange: setTab,
      items: [
        { value: 'basic', label: t('ai.assistant.tabBasic', 'Basic'), content: basicTab },
        { value: 'models', label: t('ai.assistant.tabModels', 'Models & routing'), content: modelsTab },
        { value: 'capabilities', label: t('ai.assistant.tabCapabilities', 'Tools, skills & MCP'), content: capabilitiesTab },
      ],
    }))
  }

  return function Assistants() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const can = useAccess()
    const [rows, setRows] = useState([])
    const [meta, setMeta] = useState({ models: [], skills: [], mcp_servers: [], tools: { admin: [], user: [] } })
    const [loading, setLoading] = useState(true)
    const [typeFilter, setTypeFilter] = useState('all')
    const [search, setSearch] = useState('')
    const [drawer, setDrawer] = useState(null)
    const [removing, setRemoving] = useState(null)
    const [toggling, setToggling] = useState({})

    const allow = {
      create: can('ai.assistant.create'),
      edit: can('ai.assistant.edit'),
      delete: can('ai.assistant.delete'),
    }

    const load = useCallback(async () => {
      const data = lumi.getDataProvider()
      const [listRes, metaRes] = await Promise.all([
        data.custom({ url: 'ai/assistants', method: 'GET' }),
        data.custom({ url: 'ai/assistants/meta', method: 'GET' }),
      ])
      setRows(Array.isArray(listRes.data) ? listRes.data : [])
      setMeta(metaRes.data || { models: [], skills: [], mcp_servers: [], tools: { admin: [], user: [] } })
    }, [lumi])

    useEffect(() => {
      load().catch(err => toast.open({ tone: 'danger', message: failureText(t, err) })).finally(() => setLoading(false))
    }, [load])

    useEffect(() => {
      const onMutated = () => { void load().catch(() => {}) }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    const visibleRows = useMemo(() => {
      const needle = search.trim().toLowerCase()
      return rows.filter((row) => {
        if (typeFilter !== 'all' && (row.type || 'admin') !== typeFilter) return false
        if (needle && !String(row.name || '').toLowerCase().includes(needle) && !String(row.description || '').toLowerCase().includes(needle)) return false
        return true
      })
    }, [rows, typeFilter, search])

    const strategyLabel = {
      failover: t('ai.assistant.strategyFailover', 'Failover'),
      round_robin: t('ai.assistant.strategyRoundRobin', 'Round robin'),
      least_used: t('ai.assistant.strategyLeastUsed', 'Least used'),
      weighted: t('ai.assistant.strategyWeighted', 'Weighted'),
    }

    const columns = [
      { field: 'name', label: t('ai.provider.name', 'Name'), kind: 'entity', descriptionField: 'description', iconField: 'icon', colorField: 'color' },
      {
        field: 'type', label: t('ai.assistant.type', 'Type'), kind: 'badge',
        valueMap: { admin: t('ai.assistant.typeAdmin', 'Admin'), user: t('ai.assistant.typeUser', 'User') },
        toneMap: { admin: 'brand', user: 'info' },
      },
      { field: 'model_name', label: t('ai.label.model', 'Model') },
      { field: 'model_strategy', label: t('ai.assistant.modelStrategy', 'Strategy'), kind: 'badge', valueMap: strategyLabel },
      { field: 'enabled', label: t('ai.provider.enabled', 'Enabled'), kind: 'switch', editable: allow.edit },
      { field: 'actions', label: t('ai.label.actions', 'Actions'), kind: 'actions' },
    ]

    async function toggleEnabled(row, enabled) {
      if (toggling[row.id]) return
      setToggling(cur => ({ ...cur, [row.id]: true }))
      try {
        await lumi.getDataProvider().custom({ url: 'ai/assistants/' + row.id, method: 'PUT', payload: { enabled: Boolean(enabled) } })
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
      finally {
        setToggling(cur => {
          const next = { ...cur }
          delete next[row.id]
          return next
        })
      }
    }

    async function remove(row) {
      try {
        await lumi.getDataProvider().custom({ url: 'ai/assistants/' + row.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('ai.assistant.deleted', 'Agent deleted') })
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
    }

    const createBtn = allow.create
      ? h(ui.LumiButton, { label: t('ai.create', 'New'), icon: 'plus', appearance: 'solid', onClick: () => setDrawer({ mode: 'create', item: null }) })
      : undefined

    return h(admin.LumiPage, { stack: true, ariaLabel: t('ai.assistants', 'Agents') },
      h('style', { href: 'ai-assistants', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, {
        title: t('ai.assistants', 'Agents'),
        description: t('ai.assistant.pageDesc', 'Configure admin and user agents, routing strategies, tools, skills and MCP servers'),
        actions: createBtn,
      }),
      h('div', { className: 'flex items-center justify-between gap-3 flex-wrap' },
        h(admin.LumiSegmented, {
          value: typeFilter,
          options: [
            { value: 'all', label: t('ai.common.all', 'All') },
            { value: 'admin', label: t('ai.assistant.typeAdmin', 'Admin') },
            { value: 'user', label: t('ai.assistant.typeUser', 'User') },
          ],
          onChange: setTypeFilter,
        }),
        h(ui.LumiInput, {
          className: 'ai-asst__search',
          value: search,
          clearable: true,
          placeholder: t('ai.assistant.search', 'Search agents'),
          onChange: setSearch,
        })),
      !loading && !visibleRows.length
            ? ((typeFilter !== 'all' || search.trim() !== '') && rows.length > 0
                ? h(admin.LumiEmptyState, {
                    kind: 'empty',
                    surface: 'dashed',
                    title: t('ai.empty.filtered', 'No matching results'),
                    reason: t('ai.empty.filteredHint', 'Try adjusting or resetting your filters'),
                    actions: h(ui.LumiButton, {
                      label: t('ai.action.resetFilters', 'Reset filters'),
                      appearance: 'outline',
                      size: 'sm',
                      onClick: () => { setTypeFilter('all'); setSearch('') },
                    }),
                  })
                : h(admin.LumiEmptyState, {
                    kind: 'empty',
                    surface: 'dashed',
                    title: t('ai.assistant.empty', 'No agents yet'),
                    reason: t('ai.assistant.emptyHint', 'Create an admin or user agent to get started'),
                  }))
            : h(admin.LumiDataGrid, { loading,
                rows: visibleRows,
                columns,
                rowKey: 'id',
                page: 1,
                pageSize: Math.max(visibleRows.length, 20),
                total: visibleRows.length,
                onPageChange: () => {},
                renderCell: (row, col) => {
                  if (col.field !== 'enabled') return undefined
                  const busy = Boolean(toggling[row.id])
                  return h(ui.LumiSwitch, {
                    value: Boolean(row.enabled),
                    disabled: !allow.edit || busy,
                    loading: busy,
                    ariaLabel: row.name || t('ai.provider.enabled', 'Enabled'),
                    onChange: next => void toggleEnabled(row, next),
                  })
                },
                renderRowActions: row => [
                  allow.edit ? h(ui.LumiButton, { key: 'edit', icon: 'edit', label: t('ai.edit', 'Edit'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setDrawer({ mode: 'edit', item: row }) }) : null,
                  allow.delete ? h(ui.LumiButton, { key: 'del', icon: 'delete-02', label: t('ai.delete', 'Delete'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setRemoving(row) }) : null,
                ],
              }),
      h(ui.LumiDialog, {
        open: Boolean(removing),
        onOpenChange: next => { if (!next) setRemoving(null) },
        tone: 'danger',
        title: removing ? t('ai.assistant.deleteTitle', 'Delete this agent?') : '',
        description: removing ? removing.name : '',
        confirmText: t('ai.delete', 'Delete'),
        cancelText: t('ai.models.cancel', 'Cancel'),
        onConfirm: () => { const target = removing; setRemoving(null); void remove(target) },
      }),
      drawer
        ? h(AssistantDrawer, {
            key: drawer.mode + ':' + (drawer.item?.id ?? 'new'),
            initial: drawer.item,
            meta,
            editable: drawer.mode === 'create' ? allow.create : allow.edit,
            onClose: () => setDrawer(null),
            onSaved: () => { void load() },
          })
        : null)
  }
}
