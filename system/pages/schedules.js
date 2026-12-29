// Scheduled tasks: create, toggle, run, and inspect cron jobs backed by
// event-registered Runa tasks and multi-worker queues.
import {
  formatDateTime,
  formatDuration,
  getUseAccess,
  parseParams,
  serializeParams,
} from './shared.js'

const CRON_PRESETS = [
  { key: 'everyMin', expr: '* * * * *' },
  { key: 'every5Min', expr: '*/5 * * * *' },
  { key: 'hourly', expr: '0 * * * *' },
  { key: 'daily3', expr: '0 3 * * *' },
  { key: 'weeklySun', expr: '0 2 * * 0' },
]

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
  const useAccess = getUseAccess(runtime)

  function ScheduleDrawer({ initial, tasks, queues, editable, onClose, onSaved }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const [saving, setSaving] = useState(false)
    const [preview, setPreview] = useState({ runs: [], error: '' })
    const initialDisplayName = initial?.display_name || initial?.name || ''
    const [values, setValues] = useState(() => ({
      name: initialDisplayName,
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
        const trimmedName = values.name.trim()
        const nameUnchanged = Boolean(initial?.id) && trimmedName === initialDisplayName.trim() && values.task_key === initial.task_key
        const payload = {
          name: nameUnchanged ? (initial.name || trimmedName) : trimmedName,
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
      id: 'system-schedule-form',
      open: true,
      size: 'lg',
      title: initial?.id ? t('system.schedule.editTitle', 'Edit scheduled task') : t('system.schedule.createTitle', 'New scheduled task'),
      onOpenChange: next => { if (!next && !saving) onClose() },
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('system.action.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        editable ? h(ui.LumiButton, { key: 'save', label: t('system.action.save', 'Save'), appearance: 'solid', loading: saving, onClick: save }) : null,
      ],
    },
    h('div', { className: 'flex flex-col gap-4' },
      h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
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
        ? h('div', { className: 'flex flex-col gap-1 p-3 rounded-panel bg-subtle text-sm text-muted-foreground' },
            h('div', { className: 'flex items-center gap-2 flex-wrap' },
              h('strong', { className: 'text-foreground' }, taskMeta.label || taskMeta.key),
              h(ui.LumiBadge, { label: taskMeta.key, tone: 'neutral', appearance: 'soft' }),
              taskMeta.ai_allowed ? h(ui.LumiBadge, { label: t('system.schedule.aiAllowed', 'AI callable'), tone: 'brand', appearance: 'soft' }) : null),
            taskMeta.description ? h('span', null, taskMeta.description) : null)
        : null,
      h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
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
        ? h('div', { className: 'flex items-center gap-1 flex-wrap mt-1' },
            ...CRON_PRESETS.map(p => h(ui.LumiButton, {
              key: p.key,
              size: 'sm',
              appearance: values.cron_expr.trim() === p.expr ? 'solid' : 'outline',
              label: t('system.schedule.preset.' + p.key, p.expr),
              onClick: () => set('cron_expr', p.expr),
            })))
        : null,
      preview.runs.length > 0
        ? h('div', { className: 'flex flex-col gap-2 p-3 rounded-panel bg-subtle text-sm' },
            h('span', { className: 'text-caption text-muted-foreground' }, t('system.schedule.nextRuns', 'Upcoming runs')),
            h('div', { className: 'flex flex-wrap gap-2' },
              ...preview.runs.map((run, idx) => h(ui.LumiBadge, { key: idx, label: formatDateTime(run), tone: 'neutral', appearance: 'soft' }))))
        : null,
      h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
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
      h('div', { className: 'grid grid-cols-1 md:grid-cols-2 gap-4' },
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
      id: 'system-schedule-logs',
      open: true,
      size: 'lg',
      title: job.display_name || job.name,
      description: t('system.schedule.logsTitle', 'Run history'),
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
        : h('div', { className: 'flex flex-col gap-2' },
            ...logs.map(log => h('div', { key: log.id, className: 'flex flex-col gap-2 p-3 rounded-panel bg-subtle' },
              h('div', { className: 'flex items-center justify-between gap-2 flex-wrap' },
                h('div', { className: 'flex items-center gap-2 flex-wrap' },
                  h(ui.LumiBadge, { label: t('system.schedule.status.' + (log.status || 'unknown'), log.status || '-'), tone: statusTone(log.status), appearance: 'soft' }),
                  h(ui.LumiBadge, { label: log.trigger || 'cron', tone: 'neutral', appearance: 'soft' }),
                  h(ui.LumiBadge, { label: log.mode === 'queue' ? `${log.queue || 'default'}` : 'direct', tone: 'neutral', appearance: 'soft' })),
                h('div', { className: 'flex items-center gap-3 text-caption text-muted-foreground tabular-nums' },
                  h('span', null, formatDateTime(log.started_at)),
                  h('span', null, formatDuration(log.duration_ms)))),
              log.queue_job_id ? h('span', { className: 'text-caption text-muted-foreground font-mono' }, `Job ID: ${log.queue_job_id}`) : null,
              log.error ? h('div', { className: 'p-2 rounded-control bg-error/10 text-error text-caption whitespace-pre-wrap break-words' }, log.error) : null))))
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
    const [togglingIds, setTogglingIds] = useState({})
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
      if (togglingIds[row.id]) return
      const prev = Boolean(row.enabled)
      setTogglingIds(cur => ({ ...cur, [row.id]: true }))
      setRows(cur => cur.map(item => item.id === row.id ? { ...item, enabled: Boolean(next) } : item))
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
        setRows(cur => cur.map(item => item.id === row.id ? { ...item, enabled: prev } : item))
        toast.open({ tone: 'danger', message: err?.message || t('system.schedule.saveFailed', 'Failed to update scheduled task') })
      }
      finally {
        setTogglingIds(cur => {
          const copy = { ...cur }
          delete copy[row.id]
          return copy
        })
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
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('system.schedule.deleteFailed', 'Delete failed') })
      }
    }

    const taskMap = useMemo(() => {
      const m = {}
      for (const task of tasks) {
        if (task?.key) m[task.key] = task
      }
      return m
    }, [tasks])

    const displayRows = useMemo(() => rows.map(row => {
      const task = taskMap[row.task_key]
      const fallbackTaskName = task?.label_key && (!row.name || (task.default_label && row.name === task.default_label))
        ? t(task.label_key, row.name || task.label)
        : ''
      const displayName = row.display_name
        || (row.name_key ? t(row.name_key, row.name) : '')
        || fallbackTaskName
        || row.name
      return {
        ...row,
        display_name: displayName,
        schedule_sub: row.next_run_at ? `${t('system.schedule.nextShort', 'Next')}: ${formatDateTime(row.next_run_at)}` : '',
        mode_label: row.mode === 'direct' ? t('system.schedule.modeDirectShort', 'Direct') : (row.queue || 'default'),
        last_status_key: row.last_status || '',
        last_run_text: row.last_run_at ? `${formatDateTime(row.last_run_at)} ${formatDuration(row.last_duration_ms)}` : '-',
      }
    }), [rows, taskMap, t])

    const columns = [
      { field: 'display_name', label: t('system.schedule.name', 'Job name'), kind: 'entity', descriptionField: 'task_key' },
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
      { field: 'last_run_text', label: t('system.schedule.lastRunTime', 'Last executed') },
      { field: 'enabled', label: t('system.schedule.enabled', 'Enabled'), kind: 'switch', editable: allow.edit },
      { field: 'actions', kind: 'actions', label: t('system.label.actions', 'Actions') },
    ]

    return h(admin.LumiPage, { stack: true, ariaLabel: t('system.schedules', 'Scheduled tasks') },
      h(admin.LumiPageHeader, {
        title: t('system.schedules', 'Scheduled tasks'),
        description: t('system.schedule.pageDesc', 'Schedule event-registered tasks with cron rules and multi-worker queue dispatch'),
        actions: allow.create
          ? h('div', { className: 'flex items-center gap-2 flex-wrap' },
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
                allow.delete
                  ? h(ui.LumiPopconfirm, {
                      key: 'del',
                      title: t('system.schedule.deleteTitle', 'Delete this scheduled task?'),
                      description: row.display_name || row.name,
                      confirmText: t('system.action.delete', 'Delete'),
                      cancelText: t('system.action.cancel', 'Cancel'),
                      tone: 'danger',
                      onConfirm: () => remove(row),
                    }, h(ui.LumiButton, { icon: 'delete-02', label: t('system.action.delete', 'Delete'), appearance: 'ghost', size: 'sm', shape: 'square' }))
                  : null,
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
      logsJob ? h(LogsDrawer, { job: logsJob, onClose: () => setLogsJob(null) }) : null)
  }
}
