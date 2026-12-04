// Scheduled tasks: create, toggle, run, and inspect cron jobs backed by
// event-registered Runa tasks and multi-worker queues.
const STYLE = `
.sys-ops__tools{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap}
.sys-ops__form{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
.sys-ops__pair{display:grid;grid-template-columns:repeat(auto-fit,minmax(12.5rem,1fr));gap:var(--lumi-space-4)}
.sys-ops__name{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap}
.sys-ops__sub{font-size:var(--lumi-fs-caption);color:var(--muted-foreground)}
.sys-ops__presets{display:flex;align-items:center;gap:var(--lumi-space-1);flex-wrap:wrap;margin-top:var(--lumi-space-1)}
.sys-ops__note{padding:var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-control);background:var(--muted);font-size:var(--lumi-fs-label);color:var(--muted-foreground);display:flex;flex-direction:column;gap:var(--lumi-space-1)}
.sys-ops__preview{padding:var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-control);background:var(--card);display:flex;flex-direction:column;gap:var(--lumi-space-1);font-size:var(--lumi-fs-caption)}
.sys-ops__preview-list{display:flex;flex-wrap:wrap;gap:var(--lumi-space-2)}
.sys-ops__code{font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption)}
.sys-ops__logs{display:flex;flex-direction:column;gap:var(--lumi-space-2)}
.sys-ops__log-card{padding:var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card);display:flex;flex-direction:column;gap:var(--lumi-space-2)}
.sys-ops__log-head{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2);flex-wrap:wrap}
.sys-ops__err{padding:var(--lumi-space-2);border-radius:var(--lumi-radius-control);background:color-mix(in oklab,var(--destructive) 10%,transparent);color:var(--destructive);font-size:var(--lumi-fs-caption);white-space:pre-wrap;word-break:break-word}
`

const CRON_PRESETS = [
  { key: 'everyMin', expr: '* * * * *' },
  { key: 'every5Min', expr: '*/5 * * * *' },
  { key: 'hourly', expr: '0 * * * *' },
  { key: 'daily3', expr: '0 3 * * *' },
  { key: 'weeklySun', expr: '0 2 * * 0' },
]

function formatDuration(ms) {
  const n = Number(ms) || 0
  if (n <= 0) return '0 ms'
  if (n < 1000) return `${n} ms`
  if (n < 60000) return `${(n / 1000).toFixed(n < 10000 ? 2 : 1)} s`
  return `${(n / 60000).toFixed(1)} m`
}

function formatDateTime(value) {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return String(value)
  return date.toLocaleString()
}

function parseParams(raw) {
  if (!raw || typeof raw !== 'string') return []
  try {
    const parsed = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return []
    return Object.entries(parsed).map(([name, value], idx) => ({
      _id: 'p-' + idx,
      name,
      value: value == null ? '' : typeof value === 'string' ? value : JSON.stringify(value),
    }))
  }
  catch {
    return []
  }
}

function serializeParams(rows) {
  if (!Array.isArray(rows) || !rows.length) return ''
  const out = {}
  for (const row of rows) {
    const k = String(row?.name ?? '').trim()
    if (!k) continue
    out[k] = String(row?.value ?? '').trim()
  }
  return Object.keys(out).length ? JSON.stringify(out) : ''
}

function statusTone(status) {
  switch (status) {
    case 'succeeded': return 'success'
    case 'queued':
    case 'running': return 'info'
    case 'skipped': return 'warning'
    case 'failed': return 'danger'
    default: return 'neutral'
  }
}

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)

  function ScheduleDrawer({ initial, tasks, queues, editable, onClose, onSaved }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const [saving, setSaving] = useState(false)
    const [preview, setPreview] = useState({ runs: [], error: '' })
    const [values, setValues] = useState(() => ({
      name: initial?.name || '',
      task_key: initial?.task_key || tasks[0]?.key || '',
      cron_expr: initial?.cron_expr || tasks[0]?.default_cron || '0 3 * * *',
      timezone: initial?.timezone || '',
      mode: initial?.mode || 'queue',
      queue: initial?.queue || tasks[0]?.default_queue || 'default',
      param_rows: initial?.id ? parseParams(initial?.params) : (tasks[0]?.params || []).map((p, idx) => ({ _id: 'def-' + idx, name: p.name, value: p.default || '' })),
      allow_concurrent: Boolean(initial?.allow_concurrent),
      enabled: initial?.enabled ?? true,
      description: initial?.description || '',
    }))
    const set = (k, v) => setValues(cur => ({ ...cur, [k]: v }))
    const taskMeta = useMemo(() => tasks.find(item => item.key === values.task_key) || null, [tasks, values.task_key])

    const paramColumns = useMemo(() => [
      { key: 'name', label: t('system.schedule.paramKey', 'Parameter'), width: '42%' },
      { key: 'value', label: t('system.schedule.paramValue', 'Value') },
    ], [t])

    const patchParam = (index, field, val) => {
      setValues(cur => ({
        ...cur,
        param_rows: cur.param_rows.map((item, i) => i === index ? { ...item, [field]: val } : item),
      }))
    }

    useEffect(() => {
      const expr = values.cron_expr.trim()
      if (!expr) {
        setPreview({ runs: [], error: '' })
        return
      }
      let active = true
      const timer = setTimeout(async () => {
        try {
          const res = await lumi.getDataProvider().custom({
            url: `system/schedules/preview?cron_expr=${encodeURIComponent(expr)}&timezone=${encodeURIComponent(values.timezone.trim())}&count=5`,
            method: 'GET',
          })
          if (active) setPreview({ runs: res?.data?.runs || [], error: '' })
        }
        catch (err) {
          if (active) setPreview({ runs: [], error: err?.message || t('system.schedule.invalidCron', 'Invalid cron expression') })
        }
      }, 250)
      return () => { active = false; clearTimeout(timer) }
    }, [values.cron_expr, values.timezone, lumi, t])

    const taskOptions = useMemo(() => tasks.map(item => ({
      value: item.key,
      label: item.label && item.label !== item.key ? `${item.label} (${item.key})` : item.key,
    })), [tasks])

    const queueOptions = useMemo(() => {
      const list = queues.length ? queues : [{ name: 'default', label: 'default' }]
      return list.map(q => ({ value: q.name, label: q.label && q.label !== q.name ? `${q.label} (${q.name})` : q.name }))
    }, [queues])

    const modeOptions = useMemo(() => [
      { value: 'queue', label: t('system.schedule.modeQueue', 'Queue (async)') },
      { value: 'direct', label: t('system.schedule.modeDirect', 'Direct (inline)') },
    ], [t])

    async function save() {
      if (saving) return
      setSaving(true)
      try {
        const payload = {
          name: values.name.trim(),
          task_key: values.task_key,
          cron_expr: values.cron_expr.trim(),
          timezone: values.timezone.trim(),
          mode: values.mode,
          queue: values.queue || 'default',
          params: serializeParams(values.param_rows),
          allow_concurrent: Boolean(values.allow_concurrent),
          enabled: Boolean(values.enabled),
          description: values.description.trim(),
        }
        await lumi.getDataProvider().custom(initial?.id
          ? { url: 'system/schedules/' + initial.id, method: 'PUT', payload }
          : { url: 'system/schedules', method: 'POST', payload })
        toast.open({ tone: 'success', message: t('system.schedule.saved', 'Scheduled task saved') })
        onSaved()
        onClose()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('system.schedule.saveFailed', 'Failed to save scheduled task') })
      }
      finally {
        setSaving(false)
      }
    }

    return h(ui.LumiDrawer, {
      open: true,
      size: 'lg',
      title: initial?.id ? t('system.schedule.editTitle', 'Edit scheduled task') : t('system.schedule.createTitle', 'New scheduled task'),
      onOpenChange: next => { if (!next && !saving) onClose() },
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('system.action.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        editable ? h(ui.LumiButton, { key: 'save', label: t('system.action.save', 'Save'), appearance: 'solid', loading: saving, onClick: save }) : null,
      ],
    },
    h('div', { className: 'sys-ops__form' },
      h('div', { className: 'sys-ops__pair' },
        h(ui.LumiFormField, { label: t('system.schedule.task', 'Registered task'), required: true },
          h(ui.LumiSelect, {
            value: values.task_key,
            disabled: !editable,
            options: taskOptions,
            onChange: next => {
              if (!next) return
              const meta = tasks.find(item => item.key === next)
              setValues(cur => ({
                ...cur,
                task_key: next,
                name: cur.name || meta?.label || next,
                cron_expr: meta?.default_cron || cur.cron_expr,
                queue: meta?.default_queue || cur.queue,
                param_rows: cur.param_rows.length
                  ? cur.param_rows
                  : (meta?.params || []).map((p, idx) => ({ _id: 'def-' + idx, name: p.name, value: p.default || '' })),
              }))
            },
          })),
        h(ui.LumiFormField, {
          label: t('system.schedule.name', 'Job name'),
          required: true,
          disabled: !editable,
          placeholder: taskMeta?.label || t('system.schedule.namePlaceholder', 'Daily audit log cleanup'),
          value: values.name,
          onChange: v => set('name', v),
        })),
      taskMeta
        ? h('div', { className: 'sys-ops__note' },
            h('div', { className: 'sys-ops__name' },
              h('strong', { style: { color: 'var(--foreground)' } }, taskMeta.label || taskMeta.key),
              h(ui.LumiBadge, { label: taskMeta.key, tone: 'neutral', appearance: 'soft' }),
              taskMeta.ai_allowed ? h(ui.LumiBadge, { label: t('system.schedule.aiAllowed', 'AI callable'), tone: 'brand', appearance: 'soft' }) : null),
            taskMeta.description ? h('span', null, taskMeta.description) : null)
        : null,
      h('div', { className: 'sys-ops__pair' },
        h(ui.LumiFormField, {
          label: t('system.schedule.cron', 'Cron expression'),
          required: true,
          disabled: !editable,
          placeholder: '0 3 * * *',
          error: preview.error || undefined,
          value: values.cron_expr,
          onChange: v => set('cron_expr', v),
        }),
        h(ui.LumiFormField, {
          label: t('system.schedule.timezone', 'Timezone'),
          disabled: !editable,
          placeholder: 'Asia/Shanghai',
          help: t('system.schedule.timezoneHelp', 'Leave empty for server local timezone'),
          value: values.timezone,
          onChange: v => set('timezone', v),
        })),
      editable
        ? h('div', { className: 'sys-ops__presets' },
            ...CRON_PRESETS.map(p => h(ui.LumiButton, {
              key: p.key,
              size: 'xs',
              appearance: values.cron_expr.trim() === p.expr ? 'solid' : 'outline',
              label: t('system.schedule.preset.' + p.key, p.expr),
              onClick: () => set('cron_expr', p.expr),
            })))
        : null,
      preview.runs.length > 0
        ? h('div', { className: 'sys-ops__preview' },
            h('span', { className: 'sys-ops__sub' }, t('system.schedule.nextRuns', 'Upcoming runs')),
            h('div', { className: 'sys-ops__preview-list' },
              ...preview.runs.map((run, idx) => h(ui.LumiBadge, { key: idx, label: formatDateTime(run), tone: 'neutral', appearance: 'soft' }))))
        : null,
      h('div', { className: 'sys-ops__pair' },
        h(ui.LumiFormField, { label: t('system.schedule.mode', 'Execution mode') },
          h(ui.LumiSelect, { value: values.mode, disabled: !editable, options: modeOptions, onChange: v => v && set('mode', v) })),
        h(ui.LumiFormField, { label: t('system.schedule.queue', 'Target queue') },
          h(ui.LumiSelect, { value: values.queue, disabled: !editable || values.mode !== 'queue', options: queueOptions, onChange: v => v && set('queue', v) }))),
      h(ui.LumiFormField, {
        label: t('system.schedule.params', 'Task parameters'),
        help: t('system.schedule.paramsHelp', 'Optional key-value parameters passed to the task handler'),
      },
      h(ui.LumiRepeater, {
        value: values.param_rows,
        columns: paramColumns,
        rowKey: '_id',
        newRow: { name: '', value: '' },
        sortable: false,
        duplicable: false,
        disabled: !editable,
        addLabel: t('system.schedule.addParam', 'Add parameter'),
        emptyText: t('system.schedule.noParams', 'No parameters configured'),
        onChange: next => set('param_rows', Array.isArray(next) ? next : []),
      },
      values.param_rows.map((row, index) => h(ui.LumiRepeaterRow, { key: row._id || String(index), index },
        h(ui.LumiInput, { value: row.name || '', disabled: !editable, placeholder: 'days', onChange: val => patchParam(index, 'name', val) }),
        h(ui.LumiInput, { value: row.value || '', disabled: !editable, placeholder: '30', onChange: val => patchParam(index, 'value', val) }))))),
      h(ui.LumiFormField, {
        label: t('system.schedule.description', 'Description'),
        disabled: !editable,
        value: values.description,
        onChange: v => set('description', v),
      }),
      h('div', { className: 'sys-ops__pair' },
        h(ui.LumiSwitch, { variant: 'card', label: t('system.schedule.allowConcurrent', 'Allow concurrent'), disabled: !editable, value: Boolean(values.allow_concurrent), onChange: v => set('allow_concurrent', Boolean(v)) }),
        h(ui.LumiSwitch, { variant: 'card', label: t('system.schedule.enabled', 'Enabled'), disabled: !editable, value: Boolean(values.enabled), onChange: v => set('enabled', Boolean(v)) }))))
  }

  function LogsDrawer({ job, onClose }) {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const [loading, setLoading] = useState(true)
    const [logs, setLogs] = useState([])

    useEffect(() => {
      let active = true
      setLoading(true)
      lumi.getDataProvider().custom({ url: `system/schedules/${job.id}/logs?page=1&pageSize=50`, method: 'GET' })
        .then(res => { if (active) setLogs(Array.isArray(res?.data) ? res.data : []) })
        .finally(() => { if (active) setLoading(false) })
      return () => { active = false }
    }, [job.id, lumi])

    return h(ui.LumiDrawer, {
      open: true,
      size: 'lg',
      title: `${t('system.schedule.logsTitle', 'Run history')} · ${job.name}`,
      onOpenChange: next => { if (!next) onClose() },
    },
    loading
      ? h(ui.LumiSkeleton, { variant: 'list-row', lines: 4 })
      : logs.length === 0
        ? h(admin.LumiEmptyState, {
            kind: 'empty',
            surface: 'dashed',
            title: t('system.schedule.logsEmpty', 'No execution records yet'),
            reason: t('system.schedule.logsEmptyHint', 'Trigger this job manually or wait for its next scheduled run'),
          })
        : h('div', { className: 'sys-ops__logs' },
            ...logs.map(log => h('div', { key: log.id, className: 'sys-ops__log-card' },
              h('div', { className: 'sys-ops__log-head' },
                h('div', { className: 'sys-ops__name' },
                  h(ui.LumiBadge, { label: t('system.schedule.status.' + (log.status || 'unknown'), log.status || '-'), tone: statusTone(log.status), appearance: 'soft' }),
                  h(ui.LumiBadge, { label: log.trigger || 'cron', tone: 'neutral', appearance: 'soft' }),
                  h(ui.LumiBadge, { label: log.mode === 'queue' ? `${log.queue || 'default'}` : 'direct', tone: 'neutral', appearance: 'soft' })),
                h('span', { className: 'sys-ops__sub' }, `${formatDateTime(log.started_at)} · ${formatDuration(log.duration_ms)}`)),
              log.queue_job_id ? h('span', { className: 'sys-ops__sub sys-ops__code' }, `Job ID: ${log.queue_job_id}`) : null,
              log.error ? h('div', { className: 'sys-ops__err' }, log.error) : null))))
  }

  return function SchedulesPage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const can = useAccess()
    const [loading, setLoading] = useState(true)
    const [rows, setRows] = useState([])
    const [tasks, setTasks] = useState([])
    const [queues, setQueues] = useState([])
    const [drawer, setDrawer] = useState(null)
    const [logsJob, setLogsJob] = useState(null)
    const [removing, setRemoving] = useState(null)
    const [runningId, setRunningId] = useState(0)

    const allow = {
      create: can('system.schedule.create'),
      edit: can('system.schedule.edit'),
      delete: can('system.schedule.delete'),
      run: can('system.schedule.run'),
    }

    const load = useCallback(async () => {
      try {
        const [jobsRes, tasksRes, qRes] = await Promise.all([
          lumi.getDataProvider().custom({ url: 'system/schedules', method: 'GET' }),
          lumi.getDataProvider().custom({ url: 'system/schedules/tasks', method: 'GET' }),
          lumi.getDataProvider().custom({ url: 'system/queues/overview', method: 'GET' }),
        ])
        setRows(Array.isArray(jobsRes?.data) ? jobsRes.data : [])
        setTasks(Array.isArray(tasksRes?.data) ? tasksRes.data : [])
        setQueues(Array.isArray(qRes?.data?.queues) ? qRes.data.queues : [])
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Request failed' })
      }
      finally {
        setLoading(false)
      }
    }, [lumi, toast])

    useEffect(() => { void load() }, [load])
    useEffect(() => {
      const onMutated = () => { void load() }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    async function toggleEnabled(row, next) {
      try {
        await lumi.getDataProvider().custom({
          url: 'system/schedules/' + row.id,
          method: 'PUT',
          payload: {
            name: row.name,
            task_key: row.task_key,
            cron_expr: row.cron_expr,
            timezone: row.timezone || '',
            mode: row.mode || 'queue',
            queue: row.queue || 'default',
            params: row.params || '',
            allow_concurrent: Boolean(row.allow_concurrent),
            enabled: Boolean(next),
            description: row.description || '',
          },
        })
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('system.schedule.saveFailed', 'Failed to update scheduled task') })
      }
    }

    async function runNow(row) {
      if (runningId) return
      setRunningId(row.id)
      try {
        const res = await lumi.getDataProvider().custom({ url: `system/schedules/${row.id}/run`, method: 'POST', payload: {} })
        const st = res?.data?.status || 'queued'
        toast.open({
          tone: st === 'failed' ? 'danger' : 'success',
          message: st === 'failed' ? (res?.data?.error || t('system.schedule.runFailed', 'Run failed')) : t('system.schedule.runTriggered', 'Scheduled task triggered'),
        })
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('system.schedule.runFailed', 'Run failed') })
      }
      finally {
        setRunningId(0)
      }
    }

    async function remove(row) {
      try {
        await lumi.getDataProvider().custom({ url: 'system/schedules/' + row.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('system.schedule.deleted', 'Scheduled task deleted') })
        setRemoving(null)
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('system.schedule.deleteFailed', 'Delete failed') })
      }
    }

    const displayRows = useMemo(() => rows.map(row => ({
      ...row,
      schedule_sub: row.next_run_at ? `${t('system.schedule.nextShort', 'Next')}: ${formatDateTime(row.next_run_at)}` : '',
      mode_label: row.mode === 'direct' ? t('system.schedule.modeDirectShort', 'Direct') : (row.queue || 'default'),
      last_status_key: row.last_status || '',
      last_run_text: row.last_run_at ? `${formatDateTime(row.last_run_at)} · ${formatDuration(row.last_duration_ms)}` : '-',
    })), [rows, t])

    const columns = [
      { field: 'name', label: t('system.schedule.name', 'Job name'), kind: 'entity', descriptionField: 'task_key' },
      { field: 'cron_expr', label: t('system.schedule.cron', 'Schedule'), kind: 'entity', descriptionField: 'schedule_sub' },
      { field: 'mode_label', label: t('system.schedule.mode', 'Execution'), kind: 'badge' },
      {
        field: 'last_status_key',
        label: t('system.schedule.lastRun', 'Last run'),
        kind: 'badge',
        valueMap: {
          running: t('system.schedule.status.running', 'Running'),
          queued: t('system.schedule.status.queued', 'Queued'),
          succeeded: t('system.schedule.status.succeeded', 'Succeeded'),
          failed: t('system.schedule.status.failed', 'Failed'),
          skipped: t('system.schedule.status.skipped', 'Skipped'),
        },
        toneMap: { running: 'info', queued: 'info', succeeded: 'success', failed: 'danger', skipped: 'warning' },
      },
      { field: 'enabled', label: t('system.schedule.enabled', 'Enabled'), kind: 'switch', editable: allow.edit },
      { field: 'actions', kind: 'actions', label: t('system.label.actions', 'Actions') },
    ]

    return h(admin.LumiPage, { stack: true, ariaLabel: t('system.schedules', 'Scheduled tasks') },
      h('style', { href: 'system-schedules', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, {
        title: t('system.schedules', 'Scheduled tasks'),
        description: t('system.schedule.pageDesc', 'Schedule event-registered tasks with cron rules and multi-worker queue dispatch'),
        actions: allow.create
          ? h('div', { className: 'sys-ops__tools' },
              h(ui.LumiButton, { label: t('system.schedule.create', 'New scheduled task'), icon: 'plus', appearance: 'solid', onClick: () => setDrawer({}) }))
          : null,
      }),
      !loading && rows.length === 0
          ? h(admin.LumiEmptyState, {
              kind: 'empty',
              surface: 'dashed',
              title: t('system.schedule.empty', 'No scheduled tasks configured'),
              reason: t('system.schedule.emptyHint', 'Pick an event-registered task and assign a cron rule to automate it'),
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
                allow.run ? h(ui.LumiButton, { key: 'run', icon: 'play', label: t('system.action.scheduleRun', 'Run now'), appearance: 'ghost', size: 'sm', shape: 'square', loading: runningId === row.id, disabled: Boolean(runningId), onClick: () => void runNow(row) }) : null,
                h(ui.LumiButton, { key: 'logs', icon: 'clock-01', label: t('system.schedule.logs', 'Run history'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setLogsJob(row) }),
                h(ui.LumiButton, { key: 'edit', icon: 'edit', label: allow.edit ? t('system.action.edit', 'Edit') : t('system.action.view', 'View'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setDrawer(row) }),
                allow.delete ? h(ui.LumiButton, { key: 'del', icon: 'delete-02', label: t('system.action.delete', 'Delete'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setRemoving(row) }) : null,
              ],
            }),
      drawer !== null
        ? h(ScheduleDrawer, {
            initial: drawer,
            tasks,
            queues,
            editable: drawer?.id ? allow.edit : allow.create,
            onClose: () => setDrawer(null),
            onSaved: () => void load(),
          })
        : null,
      logsJob ? h(LogsDrawer, { job: logsJob, onClose: () => setLogsJob(null) }) : null,
      h(ui.LumiDialog, {
        open: Boolean(removing),
        tone: 'danger',
        title: removing ? t('system.schedule.deleteTitle', 'Delete this scheduled task?') : '',
        description: removing ? removing.name : '',
        confirmText: t('system.action.delete', 'Delete'),
        cancelText: t('system.action.cancel', 'Cancel'),
        onOpenChange: next => { if (!next) setRemoving(null) },
        onConfirm: () => { const target = removing; setRemoving(null); if (target) void remove(target) },
      }))
  }
}
