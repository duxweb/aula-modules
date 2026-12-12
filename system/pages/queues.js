// Queue monitor: multi-worker & queue real-time statistics plus persisted job
// execution history with payload inspection, retry, and cleanup.
import { formatDateTime, formatDuration as formatDurationMs, getUseAccess } from './shared.js'

const STYLE = `
.sys-q__overview{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr) minmax(0,1.45fr);gap:var(--lumi-space-4);align-items:stretch}
.sys-q__perf-card,.sys-q__perf-card>[data-slot="card"],.sys-q__perf-card [data-slot="card-content"]{display:flex;flex-direction:column;flex:1}
.sys-q__gauges{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--lumi-space-4);padding:var(--lumi-space-4)}
.sys-q__gauge{display:flex;flex-direction:column;gap:var(--lumi-space-2);min-width:0}
.sys-q__gauge-top{display:flex;align-items:baseline;justify-content:space-between;gap:var(--lumi-space-2)}
.sys-q__gauge-label{font-size:var(--lumi-fs-label);color:var(--muted-foreground);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.sys-q__gauge-value{font-size:var(--lumi-fs-title);font-weight:var(--lumi-font-weight-semibold);font-variant-numeric:tabular-nums;line-height:var(--lumi-leading-tight);letter-spacing:-0.02em}
.sys-q__gauge-sub{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);font-variant-numeric:tabular-nums;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.sys-q__latencies{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:var(--lumi-space-3);margin-top:auto;padding:var(--lumi-space-3) var(--lumi-space-4) var(--lumi-space-4);border-top:1px solid var(--border)}
.sys-q__latency{display:flex;flex-direction:column;gap:2px;min-width:0}
.sys-q__latency-label{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.sys-q__latency-value{font-size:var(--lumi-fs-body);font-weight:var(--lumi-font-weight-semibold);font-variant-numeric:tabular-nums;line-height:var(--lumi-leading-tight);white-space:nowrap}
.sys-q__latency-sub{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);font-variant-numeric:tabular-nums;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.sys-q__section{display:grid;grid-template-columns:repeat(auto-fit,minmax(20rem,1fr));gap:var(--lumi-space-4)}
.sys-q__card{display:flex;flex-direction:column;gap:var(--lumi-space-2);padding:var(--lumi-space-3);border:0;border-radius:var(--lumi-radius-panel);background:var(--lumi-surface-subtle);transition:background .15s}
.sys-q__card:hover{background:var(--lumi-hover-bg)}
.sys-q__select{min-width:10rem}
.sys-q__search{min-width:12.5rem}
.sys-q__pre{margin:0;padding:var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-control);background:var(--muted);font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption);white-space:pre-wrap;word-break:break-word;max-height:17.5rem;overflow:auto}
@media (max-width:1080px){.sys-q__overview{grid-template-columns:repeat(2,minmax(0,1fr))}.sys-q__perf-card{grid-column:1 / -1}}
@media (max-width:640px){.sys-q__overview{grid-template-columns:1fr}.sys-q__gauges{grid-template-columns:1fr}.sys-q__latencies{grid-template-columns:1fr}}
`

function trimDecimal(str) {
  return str.includes('.') ? str.replace(/\.?0+$/, '') : str
}

function formatCompact(n) {
  const v = Number(n) || 0
  const abs = Math.abs(v)
  const sign = v < 0 ? '-' : ''
  if (abs >= 1_000_000_000) return sign + trimDecimal((abs / 1_000_000_000).toFixed(1)) + 'B'
  if (abs >= 1_000_000) return sign + trimDecimal((abs / 1_000_000).toFixed(1)) + 'M'
  if (abs >= 1_000) return sign + trimDecimal((abs / 1_000).toFixed(1)) + 'k'
  return String(v)
}

function formatSpeed(perMin) {
  const v = Number(perMin) || 0
  if (v <= 0) return '0 /min'
  if (v >= 60) return `${trimDecimal((v / 60).toFixed(1))} /s`
  if (v < 1) return `${trimDecimal((v * 60).toFixed(1))} /h`
  return `${trimDecimal(v.toFixed(1))} /min`
}

const formatDuration = ms => formatDurationMs(ms, '-')

function prettyJSON(raw) {
  if (!raw) return '{}'
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  }
  catch {
    return raw
  }
}

function statusTone(status) {
  switch (status) {
    case 'succeeded': return 'success'
    case 'running':
    case 'pending':
    case 'delayed': return 'info'
    case 'retried': return 'warning'
    case 'failed': return 'danger'
    default: return 'neutral'
  }
}

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = getUseAccess(runtime)

  return function QueuesPage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const can = useAccess()
    const [loading, setLoading] = useState(true)
    const [refreshing, setRefreshing] = useState(false)
    const [overview, setOverview] = useState(null)
    const [jobs, setJobs] = useState([])
    const [total, setTotal] = useState(0)
    const [page, setPage] = useState(1)
    const [pageSize, setPageSize] = useState(20)
    const [queueFilter, setQueueFilter] = useState('')
    const [statusFilter, setStatusFilter] = useState('')
    const [keyword, setKeyword] = useState('')
    const [debouncedKeyword, setDebouncedKeyword] = useState('')
    const [detail, setDetail] = useState(null)
    const [purging, setPurging] = useState(false)
    const [purgeBusy, setPurgeBusy] = useState(false)
    const [retryingId, setRetryingId] = useState(0)

    const allow = {
      retry: can('system.queue.retry'),
      delete: can('system.queue.delete'),
      purge: can('system.queue.purge'),
    }

    useEffect(() => {
      const timer = setTimeout(() => {
        setDebouncedKeyword(keyword)
        setPage(cur => (cur === 1 ? cur : 1))
      }, 250)
      return () => clearTimeout(timer)
    }, [keyword])

    const load = useCallback(async (manual = false) => {
      if (manual) setRefreshing(true)
      try {
        const qs = new URLSearchParams({
          page: String(page),
          pageSize: String(pageSize),
        })
        if (queueFilter) qs.set('queue', queueFilter)
        if (statusFilter) qs.set('status', statusFilter)
        if (debouncedKeyword.trim()) qs.set('keyword', debouncedKeyword.trim())
        const [ovRes, jobsRes] = await Promise.all([
          lumi.getDataProvider().custom({ url: 'system/queues/overview', method: 'GET' }),
          lumi.getDataProvider().custom({ url: `system/queues?${qs.toString()}`, method: 'GET' }),
        ])
        setOverview(ovRes?.data || null)
        setJobs(Array.isArray(jobsRes?.data) ? jobsRes.data : [])
        setTotal(Number(jobsRes?.meta?.total ?? 0))
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Request failed' })
      }
      finally {
        setLoading(false)
        if (manual) setRefreshing(false)
      }
    }, [lumi, toast, page, pageSize, queueFilter, statusFilter, debouncedKeyword])

    useEffect(() => { void load() }, [load])
    useEffect(() => {
      const onMutated = () => { void load() }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    async function retryJob(row) {
      if (retryingId || row.status !== 'failed') return
      setRetryingId(row.id)
      try {
        await lumi.getDataProvider().custom({ url: `system/queues/jobs/${row.id}/retry`, method: 'POST', payload: {} })
        toast.open({ tone: 'success', message: t('system.queue.retried', 'Job re-enqueued') })
        setDetail(null)
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('system.queue.retryFailed', 'Retry failed') })
      }
      finally {
        setRetryingId(0)
      }
    }

    async function deleteJob(row) {
      try {
        await lumi.getDataProvider().custom({ url: `system/queues/jobs/${row.id}`, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('system.queue.deleted', 'Job record deleted') })
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('system.queue.deleteFailed', 'Delete failed') })
      }
    }

    async function purgeCompleted() {
      if (purgeBusy) return
      setPurgeBusy(true)
      try {
        const res = await lumi.getDataProvider().custom({ url: 'system/queues/purge', method: 'POST', payload: { status: 'completed', older_than_days: 0 } })
        toast.open({ tone: 'success', message: t('system.queue.purged', 'Cleared {count} finished records', { count: res?.data?.deleted ?? 0 }) })
        setPurging(false)
        await load()
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('system.queue.purgeFailed', 'Purge failed') })
      }
      finally {
        setPurgeBusy(false)
      }
    }

    const summary = overview?.summary || {}
    const queues = overview?.queues || []
    const workers = overview?.workers || []
    const total24h = Number(summary.last_24h_total ?? 0)
    const ok24h = Number(summary.last_24h_succeeded ?? 0)
    const fail24h = Number(summary.last_24h_failed ?? 0)
    const last1h = Number(summary.last_1h_total ?? 0)
    const backlog = Number(summary.total_pending ?? 0) + Number(summary.total_delayed ?? 0) + Number(summary.total_reserved ?? 0)
    const workerGroups = Number(summary.worker_groups ?? 0)
    const onlineWorkers = Number(summary.online_workers ?? 0)
    const onlineRate = workerGroups > 0 ? Math.min(100, Math.round((onlineWorkers / workerGroups) * 100)) : 0
    const hasFinished = ok24h + fail24h > 0
    const successRate = hasFinished ? Number(summary.success_rate ?? 0) : 100
    const successTone = !hasFinished ? 'neutral' : successRate >= 95 ? 'success' : successRate >= 80 ? 'warning' : 'danger'

    const queueOptions = useMemo(() => [
      { value: '', label: t('system.queue.allQueues', 'All queues') },
      ...queues.map(q => ({ value: q.name, label: q.label && q.label !== q.name ? `${q.label} (${q.name})` : q.name })),
    ], [queues, t])

    const statusOptions = useMemo(() => [
      { value: '', label: t('system.queue.status.all', 'All') },
      { value: 'pending', label: t('system.queue.status.pending', 'Pending') },
      { value: 'delayed', label: t('system.queue.status.delayed', 'Delayed') },
      { value: 'running', label: t('system.queue.status.running', 'Running') },
      { value: 'succeeded', label: t('system.queue.status.succeeded', 'Succeeded') },
      { value: 'retried', label: t('system.queue.status.retried', 'Retried') },
      { value: 'failed', label: t('system.queue.status.failed', 'Failed') },
    ], [t])

    const displayJobs = useMemo(() => jobs.map(row => ({
      ...row,
      display_name: row.task_name || row.job_name,
      queue_worker: row.worker ? `${row.queue || 'default'} / ${row.worker}` : (row.queue || 'default'),
      attempt_label: `${row.attempt ?? 0} / ${Math.max(1, (row.max_attempt ?? 0) + 1)}`,
      duration_label: formatDuration(row.duration_ms),
    })), [jobs])

    const columns = [
      { field: 'display_name', label: t('system.queue.job', 'Task / Job'), kind: 'entity', descriptionField: 'job_id' },
      { field: 'queue_worker', label: t('system.queue.queueWorker', 'Queue / Worker'), kind: 'badge' },
      {
        field: 'status',
        label: t('system.queue.statusLabel', 'Status'),
        kind: 'badge',
        valueMap: {
          pending: t('system.queue.status.pending', 'Pending'),
          delayed: t('system.queue.status.delayed', 'Delayed'),
          running: t('system.queue.status.running', 'Running'),
          succeeded: t('system.queue.status.succeeded', 'Succeeded'),
          retried: t('system.queue.status.retried', 'Retried'),
          failed: t('system.queue.status.failed', 'Failed'),
        },
        toneMap: { pending: 'info', delayed: 'info', running: 'info', succeeded: 'success', retried: 'warning', failed: 'danger' },
      },
      { field: 'attempt_label', label: t('system.queue.attempts', 'Attempts') },
      { field: 'duration_label', label: t('system.queue.duration', 'Duration') },
      { field: 'queued_at', label: t('system.queue.queuedAt', 'Queued at'), kind: 'datetime' },
      { field: 'actions', kind: 'actions', label: t('system.label.actions', 'Actions') },
    ]

    return h(admin.LumiPage, { stack: true, ariaLabel: t('system.queues', 'Queue monitor') },
      h('style', { href: 'system-queues', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, {
        title: t('system.queues', 'Queue monitor'),
        description: t('system.queue.pageDesc', 'Monitor multi-worker queue throughput, live backlog, and job execution records'),
        actions: h('div', { className: 'flex items-center gap-2 flex-wrap' },
          h(ui.LumiTooltip, { content: t('system.queue.refresh', 'Refresh') },
            h(ui.LumiButton, { icon: 'refresh', label: t('system.queue.refresh', 'Refresh'), appearance: 'outline', shape: 'square', loading: refreshing, onClick: () => void load(true) })),
          allow.purge
            ? h(ui.LumiTooltip, { content: t('system.action.queuePurge', 'Purge history') },
                h(ui.LumiButton, { icon: 'delete-02', label: t('system.action.queuePurge', 'Purge history'), appearance: 'outline', shape: 'square', onClick: () => setPurging(true) }))
            : null),
      }),
      loading
        ? h(admin.LumiLoadingState, null)
        : [
            h('div', { key: 'kpis', className: 'sys-q__overview' },
              h(admin.LumiMetricCard, {
                label: t('system.queue.metric24h', 'Last 24h processed'),
                value: formatCompact(total24h),
                description: h('span', { className: 'inline-flex items-center gap-3 flex-wrap' },
                  h('span', null, `${t('system.queue.okShort', 'Succeeded')} ${formatCompact(ok24h)}`),
                  h('span', null, `${t('system.queue.failedShort', 'Failed')} ${formatCompact(fail24h)}`),
                  h('span', null, `${t('system.queue.last1hShort', '1h')} ${formatCompact(last1h)}`)),
                series: Array.isArray(summary.hourly_processed) ? summary.hourly_processed : [],
                tone: 'primary',
              }),
              h(admin.LumiMetricCard, {
                label: t('system.queue.metricBacklog', 'Live backlog'),
                value: formatCompact(backlog),
                description: h('span', { className: 'inline-flex items-center gap-3 flex-wrap' },
                  h('span', null, `${t('system.queue.pendingShort', 'Pending')} ${summary.total_pending ?? 0}`),
                  h('span', null, `${t('system.queue.delayedShort', 'Delayed')} ${summary.total_delayed ?? 0}`),
                  h('span', null, `${t('system.queue.reservedShort', 'Active')} ${summary.total_reserved ?? 0}`),
                  h('span', null, `${t('system.queue.driverFailed', 'In queue')} ${summary.total_failed ?? 0}`)),
                series: Array.isArray(summary.hourly_failed) ? summary.hourly_failed : [],
                tone: 'brand',
              }),
              h(admin.LumiDashboardCard, {
                title: t('system.queue.perfHealth', 'Execution quality & speed'),
                action: h(ui.LumiBadge, {
                  label: hasFinished ? `${successRate}%` : '-',
                  tone: successTone,
                  appearance: 'soft',
                }),
                flush: true,
                className: 'sys-q__perf-card',
              },
                h('div', { className: 'sys-q__gauges' },
                  h('div', { className: 'sys-q__gauge' },
                    h('div', { className: 'sys-q__gauge-top' },
                      h('span', { className: 'sys-q__gauge-label' }, t('system.queue.successRate', 'Success rate')),
                      h('span', { className: 'sys-q__gauge-value' }, hasFinished ? `${successRate}%` : '-')),
                    h(ui.LumiProgress, {
                      value: hasFinished ? successRate : 0,
                      max: 100,
                      tone: successTone === 'neutral' ? 'success' : successTone,
                      'aria-label': t('system.queue.successRate', 'Success rate'),
                    }),
                    h('div', { className: 'sys-q__gauge-sub flex items-center gap-3 flex-wrap' },
                      h('span', null, `${formatCompact(ok24h)} ${t('system.queue.okShort', 'Succeeded')}`),
                      h('span', null, `${formatCompact(fail24h)} ${t('system.queue.failedShort', 'Failed')}`))),
                  h('div', { className: 'sys-q__gauge' },
                    h('div', { className: 'sys-q__gauge-top' },
                      h('span', { className: 'sys-q__gauge-label' }, t('system.queue.workerReadiness', 'Worker readiness')),
                      h('span', { className: 'sys-q__gauge-value' }, `${onlineRate}%`)),
                    h(ui.LumiProgress, {
                      value: onlineRate,
                      max: 100,
                      tone: 'brand',
                      'aria-label': t('system.queue.workerReadiness', 'Worker readiness'),
                    }),
                    h('div', { className: 'sys-q__gauge-sub flex items-center gap-3 flex-wrap' },
                      h('span', null, `${onlineWorkers} / ${workerGroups} ${t('system.queue.onlineWorkersSub', 'online')}`),
                      h('span', null, `${t('system.queue.concurrency', 'Concurrency')} ${summary.total_concurrency ?? 0}`)))),
                h('div', { className: 'sys-q__latencies' },
                  h('div', { className: 'sys-q__latency' },
                    h('span', { className: 'sys-q__latency-label' }, t('system.queue.throughput', 'Throughput')),
                    h('span', { className: 'sys-q__latency-value' }, formatSpeed(summary.jobs_per_minute)),
                    h('span', { className: 'sys-q__latency-sub' }, t('system.queue.last1hCount', 'Last 1h: {count}', { count: formatCompact(last1h) }))),
                  h('div', { className: 'sys-q__latency' },
                    h('span', { className: 'sys-q__latency-label' }, t('system.queue.avgLatency', 'Avg duration')),
                    h('span', { className: 'sys-q__latency-value' }, formatDuration(summary.avg_duration_ms)),
                    h('span', { className: 'sys-q__latency-sub' }, t('system.queue.avg24hSub', '24h average'))),
                  h('div', { className: 'sys-q__latency' },
                    h('span', { className: 'sys-q__latency-label' }, t('system.queue.p95Latency', 'P95 duration')),
                    h('span', { className: 'sys-q__latency-value' }, formatDuration(summary.p95_duration_ms)),
                    h('span', { className: 'sys-q__latency-sub' }, t('system.queue.p95Sub', '95th percentile')))))),
            h('div', { key: 'overview', className: 'sys-q__section' },
              h(admin.LumiDashboardCard, {
                title: t('system.queue.workersTitle', 'Worker groups'),
                action: h(ui.LumiBadge, { label: String(workers.length), tone: 'neutral', appearance: 'soft' }),
              },
                h('div', { className: 'flex flex-col gap-2' },
                  ...workers.map(w => h('div', { key: w.name, className: 'sys-q__card rounded-panel bg-subtle' },
                    h('div', { className: 'flex items-center justify-between gap-2 flex-wrap' },
                      h('div', { className: 'flex items-center gap-2 flex-wrap' },
                        h('strong', null, w.label || w.name),
                        h('span', { className: 'text-caption text-muted-foreground font-mono' }, w.name)),
                      h('div', { className: 'flex items-center gap-2 flex-wrap' },
                        h(ui.LumiBadge, { label: w.status === 'running' ? t('system.queue.workerRunning', 'Running') : t('system.queue.workerStopped', 'Idle'), tone: w.status === 'running' ? 'success' : 'neutral', appearance: 'soft' }),
                        h(ui.LumiBadge, { label: `×${w.concurrency}`, tone: 'neutral', appearance: 'soft' }))),
                    h('div', { className: 'flex items-center gap-3 flex-wrap text-caption text-muted-foreground tabular-nums' },
                      h('span', null, `${t('system.queue.instances', 'Instances')}: ${w.instances}`),
                      h('span', null, `${t('system.queue.queuesLabel', 'Queues')}: ${(w.queues || []).join(', ') || '-'}`),
                      h('span', null, `${t('system.queue.processed', 'Processed')}: ${formatCompact(w.processed)}`),
                      w.processed > 0
                        ? h('span', null, `${t('system.queue.successRate', 'Success rate')}: ${Math.round((w.succeeded / w.processed) * 100)}%`)
                        : null,
                      h('span', null, `${t('system.queue.status.failed', 'Failed')}: ${w.failed}`)))))),
              h(admin.LumiDashboardCard, {
                title: t('system.queue.queuesTitle', 'Registered queues'),
                action: h(ui.LumiBadge, { label: String(queues.length), tone: 'neutral', appearance: 'soft' }),
              },
                h('div', { className: 'flex flex-col gap-2' },
                  ...queues.map(q => h('div', { key: q.name, className: 'sys-q__card rounded-panel bg-subtle' },
                    h('div', { className: 'flex items-center justify-between gap-2 flex-wrap' },
                      h('div', { className: 'flex items-center gap-2 flex-wrap' },
                        h('strong', null, q.label || q.name),
                        h('span', { className: 'text-caption text-muted-foreground font-mono' }, q.name)),
                      h(ui.LumiBadge, { label: q.driver || 'memory', tone: 'info', appearance: 'soft' })),
                    h('div', { className: 'flex items-center gap-3 flex-wrap text-caption text-muted-foreground tabular-nums' },
                      h('span', null, `${t('system.queue.workersShort', 'Workers')}: ${(q.workers || []).join(', ') || '-'}`),
                      h('span', null, `${t('system.queue.pendingShort', 'Pending')}: ${q.pending}`),
                      h('span', null, `${t('system.queue.delayedShort', 'Delayed')}: ${q.delayed}`),
                      h('span', null, `${t('system.queue.reservedShort', 'Active')}: ${q.reserved}`),
                      h('span', null, `${t('system.queue.status.failed', 'Failed')}: ${q.failed}`))))))),
            h('div', { key: 'filters', className: 'flex items-center justify-between gap-3 flex-wrap' },
              h(admin.LumiSegmented, {
                value: statusFilter,
                options: statusOptions,
                onChange: next => { setStatusFilter(next ?? ''); setPage(1) },
              }),
              h('div', { className: 'flex items-center gap-2 flex-wrap' },
                h('div', { className: 'sys-q__select' },
                  h(ui.LumiSelect, {
                    value: queueFilter,
                    options: queueOptions,
                    onChange: next => { setQueueFilter(next ?? ''); setPage(1) },
                  })),
                h('div', { className: 'sys-q__search' },
                  h(ui.LumiInput, {
                    value: keyword,
                    placeholder: t('system.queue.searchPlaceholder', 'Search job ID, task, error...'),
                    onChange: val => setKeyword(val),
                  })))),
            jobs.length === 0
              ? h(admin.LumiEmptyState, {
                  key: 'empty',
                  kind: 'empty',
                  surface: 'dashed',
                  title: t('system.queue.empty', 'No queue job records'),
                  reason: t('system.queue.emptyHint', 'Jobs dispatched through Runa tasks, events, or schedules appear here automatically'),
                })
              : h(admin.LumiDataGrid, {
                  key: 'grid',
                  rows: displayJobs,
                  columns,
                  rowKey: 'id',
                  page,
                  pageSize,
                  total,
                  onPageChange: (nextPage, nextSize) => {
                    setPage(nextPage)
                    if (nextSize) setPageSize(nextSize)
                  },
                  renderRowActions: row => [
                    h(ui.LumiButton, { key: 'view', icon: 'eye', label: t('system.action.view', 'Details'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setDetail(row) }),
                    allow.retry && row.status === 'failed'
                      ? h(ui.LumiButton, { key: 'retry', icon: 'refresh', label: t('system.action.queueRetry', 'Retry'), appearance: 'ghost', size: 'sm', shape: 'square', loading: retryingId === row.id, disabled: Boolean(retryingId), onClick: () => void retryJob(row) })
                      : null,
                    allow.delete
                      ? h(ui.LumiPopconfirm, {
                          key: 'del',
                          title: t('system.queue.deleteTitle', 'Delete this job record?'),
                          description: row.display_name || row.job_id,
                          confirmText: t('system.action.delete', 'Delete'),
                          cancelText: t('system.action.cancel', 'Cancel'),
                          tone: 'danger',
                          onConfirm: () => deleteJob(row),
                        }, h(ui.LumiButton, { icon: 'delete-02', label: t('system.action.delete', 'Delete'), appearance: 'ghost', size: 'sm', shape: 'square' }))
                      : null,
                  ],
                }),
          ],
      detail
        ? h(ui.LumiDrawer, {
            id: 'system-queue-detail',
            open: true,
            size: 'lg',
            title: detail.task_name || detail.job_name,
            description: t('system.queue.detailTitle', 'Queue job detail'),
            onOpenChange: next => { if (!next) setDetail(null) },
            footerEnd: [
              h(ui.LumiButton, { key: 'close', label: t('system.action.close', 'Close'), appearance: 'outline', onClick: () => setDetail(null) }),
              allow.retry && detail.status === 'failed' ? h(ui.LumiButton, { key: 'retry', label: t('system.action.queueRetry', 'Retry job'), appearance: 'solid', loading: retryingId === detail.id, onClick: () => void retryJob(detail) }) : null,
            ],
          },
          h('div', { className: 'flex flex-col gap-4' },
            h('div', { className: 'flex items-center gap-2 flex-wrap' },
              h(ui.LumiBadge, { label: t('system.queue.status.' + (detail.status || 'pending'), detail.status || 'pending'), tone: statusTone(detail.status), appearance: 'soft' }),
              h(ui.LumiBadge, { label: detail.queue || 'default', tone: 'neutral', appearance: 'soft' }),
              detail.worker ? h(ui.LumiBadge, { label: detail.worker, tone: 'neutral', appearance: 'soft' }) : null,
              h('span', { className: 'text-caption text-muted-foreground' }, formatDuration(detail.duration_ms))),
            h('div', { className: 'flex items-center gap-3 flex-wrap text-caption text-muted-foreground tabular-nums' },
              h('span', { className: 'font-mono text-caption' }, `ID: ${detail.job_id}`),
              h('span', null, `${t('system.queue.queuedAt', 'Queued at')}: ${formatDateTime(detail.queued_at)}`),
              detail.started_at ? h('span', null, `${t('system.queue.startedAt', 'Started')}: ${formatDateTime(detail.started_at)}`) : null,
              detail.finished_at ? h('span', null, `${t('system.queue.finishedAt', 'Finished')}: ${formatDateTime(detail.finished_at)}`) : null),
            detail.error ? h('div', { className: 'p-3 rounded-control bg-error/10 text-error text-caption whitespace-pre-wrap break-words' }, detail.error) : null,
            h('div', { className: 'flex flex-col gap-2' },
              h('span', { className: 'text-label text-muted-foreground' }, t('system.queue.payload', 'Payload')),
              h('pre', { className: 'sys-q__pre' }, prettyJSON(detail.payload)))))
        : null,
      h(ui.LumiDialog, {
        open: purging,
        tone: 'warning',
        title: t('system.queue.purgeTitle', 'Purge finished queue records?'),
        description: t('system.queue.purgeDesc', 'Delete all succeeded and failed queue job history records'),
        confirmText: t('system.action.queuePurge', 'Purge history'),
        cancelText: t('system.action.cancel', 'Cancel'),
        loading: purgeBusy,
        onOpenChange: next => { if (!next && !purgeBusy) setPurging(false) },
        onConfirm: () => { void purgeCompleted() },
      }))
  }
}
