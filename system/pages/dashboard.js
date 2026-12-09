const STYLE = `
.aula-dashboard .lumi-dashboard-body{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
.aula-dashboard .lumi-metric-cards + .lumi-dashboard-content,.aula-dashboard .lumi-metric-cards + .aula-dashboard__primary{margin-top:0}
.aula-dashboard__header-actions{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap}
.aula-dashboard__alerts{display:flex;flex-direction:column;gap:var(--lumi-space-2)}
.aula-dashboard__metric-link{cursor:pointer;border-radius:var(--lumi-radius-panel);transition:border-color 140ms ease,background-color 140ms ease}
.aula-dashboard__metric-link:focus-visible{outline:2px solid var(--ring);outline-offset:2px}
.aula-dashboard__primary{display:grid;grid-template-columns:minmax(0,2fr) minmax(0,1fr);align-items:stretch;gap:var(--lumi-space-4);width:100%}
@container dashboard (width < 900px){.aula-dashboard__primary{grid-template-columns:minmax(0,1fr)}}
@media (width < 960px){.aula-dashboard__primary{grid-template-columns:minmax(0,1fr)}}
.aula-dashboard__summary{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));padding-bottom:var(--lumi-space-4);margin-bottom:var(--lumi-space-4);border-bottom:1px solid var(--border)}
.aula-dashboard__summary-item{display:flex;flex-direction:column;gap:var(--lumi-space-1);padding-inline:var(--lumi-space-4);border-inline-start:1px solid var(--border);min-width:0}
.aula-dashboard__summary-item:first-child{padding-inline-start:0;border-inline-start:0}
@media (width < 640px){.aula-dashboard__summary{grid-template-columns:repeat(2,minmax(0,1fr));row-gap:var(--lumi-space-3)}.aula-dashboard__summary-item:nth-child(odd){padding-inline-start:0;border-inline-start:0}}
.aula-dashboard__summary-label{font-size:var(--lumi-fs-caption);color:var(--muted-foreground)}
.aula-dashboard__summary-value{font-size:var(--lumi-fs-section);line-height:var(--lumi-leading-tight);font-weight:var(--lumi-font-weight-semibold);font-variant-numeric:tabular-nums;color:var(--foreground);letter-spacing:-0.015em}
.aula-dashboard__summary-value[data-tone="warning"]{color:var(--lumi-warning-fg,var(--foreground))}
.aula-dashboard__widget-strip{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));width:100%}
.aula-dashboard__widget-cell{display:flex;flex-direction:column;gap:var(--lumi-space-1);padding:var(--lumi-space-1) var(--lumi-space-4);border-inline-start:1px solid var(--border);min-width:0}
.aula-dashboard__widget-cell:first-child{padding-inline-start:0;border-inline-start:0}
.aula-dashboard__widget-cell[data-clickable="true"]{cursor:pointer}
.aula-dashboard__widget-cell[data-clickable="true"]:hover .aula-dashboard__stat-value{opacity:0.8}
.aula-dashboard__widget-cell[data-clickable="true"]:focus-visible{outline:2px solid var(--ring);outline-offset:2px;border-radius:var(--lumi-radius-control)}
@media (width < 640px){.aula-dashboard__widget-strip{grid-template-columns:repeat(2,minmax(0,1fr));row-gap:var(--lumi-space-4)}.aula-dashboard__widget-cell:nth-child(odd){padding-inline-start:0;border-inline-start:0}}
.aula-dashboard__stat-label{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-dashboard__stat-value{font-size:var(--lumi-fs-title);line-height:var(--lumi-leading-tight);font-weight:var(--lumi-font-weight-semibold);font-variant-numeric:tabular-nums;color:var(--foreground);letter-spacing:-0.01em}
.aula-dashboard__stat-value[data-tone="warning"]{color:var(--lumi-warning-fg,var(--foreground))}
.aula-dashboard__stat-value[data-tone="danger"]{color:var(--destructive)}
.aula-dashboard__right-stack{display:flex;flex-direction:column;gap:var(--lumi-space-4);min-width:0}
.aula-dashboard__right-stack > .lumi-dashboard-card:last-child{flex:1}
.aula-dashboard__ops-body{display:flex;flex:1;flex-direction:column;gap:var(--lumi-space-4);min-height:0}
.aula-dashboard__ops-strip{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));padding-bottom:var(--lumi-space-4);border-bottom:1px solid var(--border)}
.aula-dashboard__ops-cell{display:flex;flex-direction:column;gap:var(--lumi-space-1);padding-inline:var(--lumi-space-4);border-inline-start:1px solid var(--border);background:none;border-top:0;border-bottom:0;border-inline-end:0;text-align:start;cursor:pointer;min-width:0}
.aula-dashboard__ops-cell:first-child{padding-inline-start:0;border-inline-start:0}
.aula-dashboard__ops-cell:hover .aula-dashboard__ops-head{color:var(--foreground)}
.aula-dashboard__ops-cell:focus-visible{outline:2px solid var(--ring);outline-offset:2px;border-radius:var(--lumi-radius-control)}
.aula-dashboard__ops-head{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2);font-size:var(--lumi-fs-caption);color:var(--muted-foreground);transition:color 140ms ease}
.aula-dashboard__ops-sub{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-dashboard__runtime-strip{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));padding-bottom:var(--lumi-space-4);border-bottom:1px solid var(--border)}
.aula-dashboard__runtime-cell{display:flex;flex-direction:column;gap:var(--lumi-space-1);padding-inline:var(--lumi-space-3);border-inline-start:1px solid var(--border);min-width:0}
.aula-dashboard__runtime-cell:first-child{padding-inline-start:0;border-inline-start:0}
@media (width < 640px){.aula-dashboard__runtime-strip{grid-template-columns:repeat(2,minmax(0,1fr));row-gap:var(--lumi-space-3)}.aula-dashboard__runtime-cell:nth-child(odd){padding-inline-start:0;border-inline-start:0}}
.aula-dashboard__runtime-val{font-size:var(--lumi-fs-section);line-height:var(--lumi-leading-tight);font-weight:var(--lumi-font-weight-semibold);font-variant-numeric:tabular-nums;color:var(--foreground);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.aula-dashboard__shortcuts{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:var(--lumi-space-2)}
@media (width < 640px){.aula-dashboard__shortcuts{grid-template-columns:repeat(2,minmax(0,1fr))}}
.aula-dashboard__shortcut{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2);width:100%;padding:var(--lumi-space-2) var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-control);background:transparent;color:var(--foreground);font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-normal);text-align:start;cursor:pointer;transition:background-color 140ms ease,border-color 140ms ease}
.aula-dashboard__shortcut:hover{background:var(--lumi-hover-bg,var(--accent))}
.aula-dashboard__shortcut:focus-visible{outline:2px solid var(--ring);outline-offset:1px}
.aula-dashboard__shortcut-main{display:flex;align-items:center;gap:var(--lumi-space-2);min-width:0}
.aula-dashboard__shortcut-arrow{color:var(--muted-foreground);flex:none;opacity:0.65;transition:transform 140ms ease,opacity 140ms ease}
.aula-dashboard__shortcut:hover .aula-dashboard__shortcut-arrow{transform:translateX(2px);opacity:1}
.aula-dashboard__shortcut-label{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-dashboard__env-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--lumi-space-2) var(--lumi-space-6);margin-top:auto;padding-top:var(--lumi-space-2)}
.aula-dashboard__env-row{display:flex;align-items:baseline;justify-content:space-between;gap:var(--lumi-space-2);min-width:0;font-size:var(--lumi-fs-caption)}
.aula-dashboard__env-key{color:var(--muted-foreground);white-space:nowrap}
.aula-dashboard__env-val{color:var(--foreground);font-variant-numeric:tabular-nums;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-dashboard__empty-wrap{display:flex;flex:1;align-items:center;justify-content:center;padding:var(--lumi-space-6) var(--lumi-space-3)}
`

function formatBytes(bytes) {
  const value = Number(bytes) || 0
  if (value <= 0)
    return { value: '0', unit: 'B' }
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let idx = 0
  let num = value
  while (num >= 1024 && idx < units.length - 1) {
    num /= 1024
    idx += 1
  }
  const formatted = idx === 0 ? String(Math.round(num)) : (num >= 100 ? num.toFixed(0) : num.toFixed(1))
  return { value: formatted, unit: units[idx] }
}

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function DashboardPage() {
    const lumi = runtime.lumi.useLumi()
    const { t, translate, locale } = ui.useUiText()
    const [days, setDays] = useState('14')
    const [chartMode, setChartMode] = useState('bar')
    const [data, setData] = useState(null)
    const [loading, setLoading] = useState(true)
    const [refreshing, setRefreshing] = useState(false)
    const [error, setError] = useState(null)

    const load = useCallback(async (windowDays, silent = false) => {
      if (silent)
        setRefreshing(true)
      else
        setLoading(true)
      setError(null)
      try {
        const result = await lumi.getDataProvider().custom({
          url: 'system/dashboard',
          method: 'GET',
          query: { days: Number(windowDays) || 14 },
        })
        setData(result?.data ?? null)
      }
      catch (err) {
        setError(err instanceof Error ? err.message : t('system.dashboard.loadFailed', 'Failed to load dashboard'))
      }
      finally {
        setLoading(false)
        setRefreshing(false)
      }
    }, [lumi, t])

    useEffect(() => {
      void load(days, Boolean(data))
    }, [days, load])

    useEffect(() => {
      const onMutated = () => { void load(days, true) }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [days, load])

    const agentStateRef = useRef(null)
    agentStateRef.current = { days: Number(days) || 14, data }
    useEffect(() => lumi.agentBridge?.registerState('dashboard', () => {
      const cur = agentStateRef.current
      if (!cur?.data) return undefined
      return {
        days: cur.days,
        metrics: (cur.data.metrics || []).map(m => ({ key: m.key, value: m.value, bytes: m.bytes, count: m.count, change: m.change })),
        alerts: (cur.data.alerts || []).map(a => ({ key: a.key, tone: a.tone, params: a.params })),
        ops: cur.data.ops,
        system: cur.data.system,
      }
    }), [lumi.agentBridge])

    const go = useCallback((href) => {
      if (!href)
        return
      lumi.routerProvider?.go({ to: href })
    }, [lumi])

    const dayNumber = Number(days) || 14

    const formatTime = useCallback((iso) => {
      if (!iso)
        return ''
      try {
        return new Date(iso).toLocaleString(locale, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
      }
      catch {
        return iso
      }
    }, [locale])

    const periodOptions = useMemo(() => [
      { value: '7', label: t('system.dashboard.range.7', '7d') },
      { value: '14', label: t('system.dashboard.range.14', '14d') },
      { value: '30', label: t('system.dashboard.range.30', '30d') },
    ], [t])

    const chartModeOptions = useMemo(() => [
      { value: 'bar', label: t('system.dashboard.chart.bar', 'Bar') },
      { value: 'matrix', label: t('system.dashboard.chart.matrix', 'Matrix') },
    ], [t])

    const metricCards = useMemo(() => {
      const items = data?.metrics ?? []
      return items.map((item) => {
        const key = item.key
        const label = item.labelKey ? translate(item.labelKey, undefined, item.labelKey) : key
        if (key === 'sessions') {
          return {
            key,
            label,
            icon: item.icon || 'users',
            value: item.value ?? 0,
            chart: 'line',
            series: Array.isArray(item.series) ? item.series : undefined,
            description: translate('system.dashboard.metric.sessionsDesc', { enabled: item.enabled ?? 0, total: item.total ?? 0 }, `${item.enabled ?? 0} / ${item.total ?? 0} enabled`),
            href: item.href,
          }
        }
        if (key === 'operations') {
          const desc = item.failed > 0
            ? translate('system.dashboard.metric.operationsFailedDesc', { days: dayNumber, failed: item.failed }, `Last ${dayNumber}d, ${item.failed} failed`)
            : translate('system.dashboard.metric.operationsDesc', { days: dayNumber }, `Last ${dayNumber} days`)
          return {
            key,
            label,
            icon: item.icon || 'activity-01',
            value: item.value ?? 0,
            change: item.change || undefined,
            chart: 'bar',
            series: Array.isArray(item.series) ? item.series : undefined,
            description: desc,
            href: item.href,
          }
        }
        if (key === 'jobs') {
          const desc = item.failed > 0
            ? translate('system.dashboard.metric.jobsFailedDesc', { enabled: item.enabled ?? 0, failed: item.failed }, `${item.enabled ?? 0} schedules, ${item.failed} failed`)
            : translate('system.dashboard.metric.jobsDesc', { enabled: item.enabled ?? 0, pending: item.pending ?? 0 }, `${item.enabled ?? 0} schedules, ${item.pending ?? 0} queued`)
          return {
            key,
            label,
            icon: item.icon || 'clock',
            value: item.value ?? 100,
            unit: item.unit || '%',
            chart: 'progress',
            progress: item.progress ?? item.value ?? 100,
            tone: item.tone || 'success',
            description: desc,
            href: item.href,
          }
        }
        if (key === 'storage') {
          const size = formatBytes(item.bytes)
          const desc = item.storage
            ? translate('system.dashboard.metric.storageDescNamed', { count: item.count ?? 0, storage: item.storage }, `${item.count ?? 0} files (${item.storage})`)
            : translate('system.dashboard.metric.storageDesc', { count: item.count ?? 0 }, `${item.count ?? 0} files`)
          return {
            key,
            label,
            icon: item.icon || 'hard-drive',
            value: size.value,
            unit: size.unit,
            chart: 'area',
            series: Array.isArray(item.series) ? item.series : undefined,
            description: desc,
            href: item.href,
          }
        }
        return { key, label, value: item.value ?? 0, icon: item.icon, href: item.href }
      })
    }, [data, translate, dayNumber])

    const trendPoints = useMemo(() => {
      return (data?.operationPoints ?? []).map((pt) => {
        const failed = Number(pt.failed) || 0
        const note = failed > 0
          ? translate('system.dashboard.trendFailedNote', { count: failed }, `${failed} failed`)
          : undefined
        return {
          key: pt.key,
          label: pt.label,
          value: Number(pt.value) || 0,
          ...(pt.tone ? { tone: pt.tone } : {}),
          ...(note ? { note } : {}),
        }
      })
    }, [data, translate])

    const breakdownItems = useMemo(() => {
      return (data?.breakdown ?? []).map(item => ({
        key: item.key,
        label: item.labelKey ? translate(item.labelKey, undefined, item.label || item.key) : (item.label || item.key),
        value: Number(item.value) || 0,
        ...(item.other ? { other: true } : {}),
      }))
    }, [data, translate])

    const activityItems = useMemo(() => {
      return (data?.activity ?? []).map(item => ({
        key: item.key,
        title: item.titleKey ? translate(item.titleKey, item.titleParams, item.titleKey) : item.key,
        description: item.description,
        status: item.status
          ? {
              tone: item.status.tone,
              label: item.status.labelKey ? translate(item.status.labelKey, undefined, item.status.labelKey) : '',
            }
          : undefined,
        meta: formatTime(item.timestamp),
      }))
    }, [data, translate, formatTime])

    const alerts = data?.alerts ?? []
    const widgets = data?.widgets ?? []
    const shortcuts = data?.shortcuts ?? []
    const ops = data?.ops ?? {}
    const summary = data?.trendSummary ?? {}
    const sys = data?.system ?? {}

    const headerActions = h('div', { className: 'aula-dashboard__header-actions' },
      h(admin.LumiSegmented, {
        options: periodOptions,
        value: days,
        size: 'sm',
        ariaLabel: t('system.dashboard.range.label', 'Time window'),
        onChange: next => setDays(String(next)),
      }),
      h(ui.LumiButton, {
        size: 'sm',
        appearance: 'outline',
        icon: 'refresh',
        label: t('system.dashboard.refresh', 'Refresh'),
        loading: refreshing,
        onClick: () => void load(days, true),
      }),
    )

    const pageStyle = h('style', { href: 'aula-dashboard', precedence: 'default' }, STYLE)

    if (loading && !data) {
      return h(admin.LumiPage, { className: 'lumi-dashboard-page aula-dashboard', ariaLabel: t('system.dashboard.title', 'Dashboard') },
        pageStyle,
        h(admin.LumiPageHeader, {
          title: t('system.dashboard.title', 'Dashboard'),
          description: t('system.dashboard.description', 'Operational health, audit trends and module overview'),
          actions: headerActions,
        }),
        h(admin.LumiLoadingState, null),
      )
    }

    if (error && !data) {
      return h(admin.LumiPage, {
        className: 'lumi-dashboard-page aula-dashboard',
        ariaLabel: t('system.dashboard.title', 'Dashboard'),
        state: {
          kind: 'error',
          title: t('system.dashboard.loadFailed', 'Failed to load dashboard'),
          reason: error,
          nextStep: t('system.dashboard.tryRefresh', 'Refresh the page to try again'),
        },
      })
    }

    const uptimeText = translate('system.dashboard.duration', {
      days: sys.uptimeDays ?? 0,
      hours: sys.uptimeHours ?? 0,
      minutes: sys.uptimeMinutes ?? 0,
    }, `${sys.uptimeDays ?? 0}d ${sys.uptimeHours ?? 0}h ${sys.uptimeMinutes ?? 0}m`)

    const memAlloc = formatBytes(sys.memAllocBytes)
    const memSys = formatBytes(sys.memSysBytes)
    const runtimeMetrics = [
      {
        key: 'memory',
        label: t('system.dashboard.rt.memory', 'Memory'),
        value: `${memAlloc.value} ${memAlloc.unit}`,
        sub: translate('system.dashboard.rt.memSys', { size: `${memSys.value} ${memSys.unit}` }, `Sys ${memSys.value} ${memSys.unit}`),
      },
      {
        key: 'goroutines',
        label: t('system.dashboard.rt.goroutines', 'Goroutines'),
        value: String(sys.goroutines ?? 0),
        sub: translate('system.dashboard.rt.gcCycles', { count: sys.gcCycles ?? 0 }, `${sys.gcCycles ?? 0} GC runs`),
      },
      {
        key: 'cpu',
        label: t('system.dashboard.rt.cpu', 'CPU cores'),
        value: translate('system.dashboard.rt.cpuCores', { count: sys.cpuCores ?? 0 }, String(sys.cpuCores ?? 0)),
        sub: t('system.dashboard.rt.cpuHint', 'Logical cores'),
      },
      {
        key: 'db',
        label: t('system.dashboard.rt.dbConns', 'DB conns'),
        value: String(sys.dbOpenConns ?? 0),
        sub: translate('system.dashboard.rt.dbPool', { inUse: sys.dbInUseConns ?? 0, idle: sys.dbIdleConns ?? 0 }, `${sys.dbInUseConns ?? 0} active ${sys.dbIdleConns ?? 0} idle`),
      },
    ]

    const envRows = [
      sys.runtime ? { key: 'runtime', label: t('system.dashboard.runtime', 'Go runtime'), value: sys.runtime } : null,
      sys.platform ? { key: 'platform', label: t('system.dashboard.platform', 'Platform'), value: sys.platform } : null,
      sys.database ? { key: 'database', label: t('system.dashboard.database', 'Database'), value: sys.database } : null,
      { key: 'uptime', label: t('system.dashboard.uptime', 'Uptime'), value: uptimeText },
    ].filter(Boolean)

    return h(admin.LumiPage, { className: 'lumi-dashboard-page aula-dashboard', ariaLabel: t('system.dashboard.title', 'Dashboard') },
      pageStyle,
      h(admin.LumiPageHeader, {
        title: t('system.dashboard.title', 'Dashboard'),
        description: t('system.dashboard.description', 'Operational health, audit trends and module overview'),
        actions: headerActions,
      }),
      h('div', { className: 'lumi-dashboard-body' },
        // Layer 1: Conditional anomaly alerts (omitted when system is healthy)
        alerts.length > 0
          ? h('div', { className: 'aula-dashboard__alerts' },
              alerts.map(alert => h(ui.LumiAlert, {
                key: alert.key,
                tone: alert.tone || 'warning',
                title: translate(alert.titleKey, alert.params, alert.titleKey),
                description: translate(alert.descriptionKey, alert.params, alert.descriptionKey),
                action: alert.href
                  ? h(ui.LumiButton, {
                      size: 'sm',
                      appearance: 'ghost',
                      label: translate(alert.actionKey, undefined, t('system.dashboard.viewDetails', 'View')),
                      onClick: () => go(alert.href),
                    })
                  : undefined,
              })))
          : null,

        // Layer 2: 4 Operational KPI Metric Cards
        metricCards.length > 0
          ? h('div', { className: 'lumi-metric-cards', 'aria-label': t('lumi.dashboard.metrics', 'Key metrics') },
              metricCards.map(({ key, href, ...metric }) =>
                h('div', {
                  key,
                  className: href ? 'aula-dashboard__metric-link' : undefined,
                  role: href ? 'link' : undefined,
                  tabIndex: href ? 0 : undefined,
                  onClick: href ? () => go(href) : undefined,
                  onKeyDown: href
                    ? (e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          go(href)
                        }
                      }
                    : undefined,
                }, h(admin.LumiMetricCard, { ...metric, scale: 'md' }))))
          : null,

        // Layer 3: 2:1 Primary Visual Row (Activity Trend + Action Breakdown)
        h('div', { className: 'aula-dashboard__primary' },
          h(admin.LumiDashboardCard, {
            title: t('system.dashboard.trend', 'Activity trend'),
            description: translate('system.dashboard.trendWindow', { days: dayNumber }, `Daily admin operations in the last ${dayNumber} days`),
            action: h(admin.LumiSegmented, {
              options: chartModeOptions,
              value: chartMode,
              size: 'sm',
              ariaLabel: t('system.dashboard.chart.mode', 'Chart view'),
              onChange: next => setChartMode(String(next)),
            }),
          },
            h('div', { className: 'aula-dashboard__summary' },
              h('div', { className: 'aula-dashboard__summary-item' },
                h('span', { className: 'aula-dashboard__summary-label' }, t('system.dashboard.summary.total', 'Operations')),
                h('span', { className: 'aula-dashboard__summary-value' }, String(summary.total ?? 0)),
              ),
              h('div', { className: 'aula-dashboard__summary-item' },
                h('span', { className: 'aula-dashboard__summary-label' }, t('system.dashboard.summary.dailyAvg', 'Daily avg')),
                h('span', { className: 'aula-dashboard__summary-value' }, String(summary.dailyAvg ?? 0)),
              ),
              h('div', { className: 'aula-dashboard__summary-item' },
                h('span', { className: 'aula-dashboard__summary-label' }, t('system.dashboard.summary.logins', 'Sign-ins')),
                h('span', { className: 'aula-dashboard__summary-value' }, String(summary.logins ?? 0)),
              ),
              h('div', { className: 'aula-dashboard__summary-item' },
                h('span', { className: 'aula-dashboard__summary-label' }, t('system.dashboard.summary.failed', 'Failures')),
                h('span', { className: 'aula-dashboard__summary-value', 'data-tone': (summary.failed ?? 0) > 0 ? 'warning' : undefined }, String(summary.failed ?? 0)),
              ),
            ),
            chartMode === 'matrix'
              ? h(admin.LumiMatrixChart, {
                  points: trendPoints,
                  ariaLabel: t('system.dashboard.trend', 'Activity trend'),
                  rows: 10,
                  labelEvery: dayNumber <= 7 ? 1 : dayNumber <= 14 ? 2 : 5,
                })
              : h(admin.LumiBarChart, {
                  points: trendPoints,
                  ariaLabel: t('system.dashboard.trend', 'Activity trend'),
                  tone: 'neutral',
                  highlight: 'peak',
                  axis: true,
                }),
          ),

          h(admin.LumiDashboardCard, {
            title: t('system.dashboard.breakdown.title', 'Activity breakdown'),
            description: t('system.dashboard.breakdown.description', 'Top action categories in the selected period'),
          },
            breakdownItems.length > 0
              ? h(admin.LumiProportionList, {
                  items: breakdownItems,
                  ariaLabel: t('system.dashboard.breakdown.title', 'Activity breakdown'),
                  showShare: true,
                  sort: 'desc',
                })
              : h('div', { className: 'aula-dashboard__empty-wrap' },
                  h(ui.LumiEmpty, {
                    size: 'sm',
                    title: t('system.dashboard.breakdown.empty', 'No recorded activity in this window'),
                  })),
          ),
        ),

        // Layer 4: Module Extension Widgets (ai, knowledge, plugins)
        widgets.length > 0
          ? h('div', { className: 'lumi-dashboard-content' },
              widgets.map(widget => h(admin.LumiDashboardCard, {
                key: widget.id,
                title: widget.titleKey ? translate(widget.titleKey, undefined, widget.title || widget.id) : (widget.title || widget.id),
                description: widget.descriptionKey ? translate(widget.descriptionKey, undefined, widget.description || '') : widget.description,
                span: widget.span === 'full' ? 'full' : undefined,
                action: widget.href
                  ? h(ui.LumiButton, {
                      size: 'sm',
                      appearance: 'ghost',
                      label: widget.actionLabelKey
                        ? translate(widget.actionLabelKey, undefined, widget.actionLabel || t('system.dashboard.viewDetails', 'View'))
                        : (widget.actionLabel || t('system.dashboard.viewDetails', 'View')),
                      onClick: () => go(widget.href),
                    })
                  : undefined,
              },
                (widget.items?.length ?? 0) > 0
                  ? h('div', { className: 'aula-dashboard__widget-strip' },
                      widget.items.map(item => h('div', {
                        key: item.key,
                        className: 'aula-dashboard__widget-cell',
                        'data-clickable': item.href ? 'true' : undefined,
                        role: item.href ? 'link' : undefined,
                        tabIndex: item.href ? 0 : undefined,
                        onClick: item.href ? () => go(item.href) : undefined,
                        onKeyDown: item.href
                          ? (e) => {
                              if (e.key === 'Enter' || e.key === ' ') {
                                e.preventDefault()
                                go(item.href)
                              }
                            }
                          : undefined,
                      },
                        h('span', { className: 'aula-dashboard__stat-label' },
                          item.labelKey ? translate(item.labelKey, undefined, item.label || item.key) : (item.label || item.key)),
                        h('span', { className: 'aula-dashboard__stat-value', 'data-tone': item.tone || undefined },
                          item.valueKey ? translate(item.valueKey, item.valueParams, item.value || '') : (item.value ?? '0')),
                      )))
                  : h('div', { className: 'aula-dashboard__empty-wrap' },
                      h(ui.LumiEmpty, { size: 'sm', title: t('system.dashboard.widgetEmpty', 'No data') })),
              )))
          : null,

        // Layer 5: Bottom 2-Column Row (Recent Activity + Ops & Quick Shortcuts + Quiet Env Footer)
        h('div', { className: 'lumi-dashboard-content' },
          h(admin.LumiDashboardCard, {
            title: t('system.dashboard.activity', 'Recent activity'),
            description: t('system.dashboard.activityDescription', 'Latest sign-ins and changes'),
            flush: true,
            action: data?.canReadLogs
              ? h(ui.LumiButton, {
                  size: 'sm',
                  appearance: 'ghost',
                  label: t('system.dashboard.viewLogs', 'View logs'),
                  onClick: () => go('/system/logs'),
                })
              : undefined,
          },
            activityItems.length > 0
              ? h(admin.LumiRecordList, {
                  ariaLabel: t('system.dashboard.activity', 'Recent activity'),
                  items: activityItems,
                })
              : h('div', { className: 'aula-dashboard__empty-wrap' },
                  h(ui.LumiEmpty, {
                    size: 'sm',
                    title: t('system.dashboard.activityEmpty', 'No activity or no access to logs'),
                  })),
          ),

          h('div', { className: 'aula-dashboard__right-stack' },
            shortcuts.length > 0
              ? h(admin.LumiDashboardCard, {
                  title: t('system.dashboard.shortcutsTitle', 'Quick access'),
                  description: t('system.dashboard.shortcutsDesc', 'Frequent admin pages'),
                },
                  h('div', { className: 'aula-dashboard__shortcuts' },
                    shortcuts.map(sc => h('button', {
                      key: sc.key,
                      type: 'button',
                      className: 'aula-dashboard__shortcut',
                      onClick: () => go(sc.href),
                    },
                      h('span', { className: 'aula-dashboard__shortcut-main' },
                        h(ui.LumiIcon, { name: sc.icon || 'arrow-right-01', size: 15 }),
                        h('span', { className: 'aula-dashboard__shortcut-label' }, translate(sc.labelKey, undefined, sc.key)),
                      ),
                      h(ui.LumiIcon, { name: 'chevron-right', size: 14, className: 'aula-dashboard__shortcut-arrow' }),
                    ))))
              : null,

            h(admin.LumiDashboardCard, {
              title: t('system.dashboard.runtimeCard', 'Service & background ops'),
              description: t('system.dashboard.runtimeCardDesc', 'Schedules, queues and current runtime'),
            },
              h('div', { className: 'aula-dashboard__ops-body' },
                (ops.canReadSchedules || ops.canReadQueues)
                  ? h('div', { className: 'aula-dashboard__ops-strip' },
                      ops.canReadSchedules
                        ? h('button', {
                            type: 'button',
                            className: 'aula-dashboard__ops-cell',
                            onClick: () => go('/system/schedules'),
                          },
                            h('span', { className: 'aula-dashboard__ops-head' },
                              h('span', null, t('system.dashboard.ops.schedules', 'Schedules')),
                              h(ui.LumiIcon, { name: 'chevron-right', size: 14 }),
                            ),
                            h('span', {
                              className: 'aula-dashboard__stat-value',
                              'data-tone': (ops.schedulesFailed ?? 0) > 0 ? 'warning' : undefined,
                            }, `${ops.schedulesEnabled ?? 0} / ${ops.schedulesTotal ?? 0}`),
                            h('span', { className: 'aula-dashboard__ops-sub' },
                              (ops.schedulesFailed ?? 0) > 0
                                ? translate('system.dashboard.ops.schedulesFailedSub', { count: ops.schedulesFailed }, `${ops.schedulesFailed} failed on last run`)
                                : t('system.dashboard.ops.schedulesHealthy', 'All schedules healthy')),
                          )
                        : null,
                      ops.canReadQueues
                        ? h('button', {
                            type: 'button',
                            className: 'aula-dashboard__ops-cell',
                            onClick: () => go('/system/queues'),
                          },
                            h('span', { className: 'aula-dashboard__ops-head' },
                              h('span', null, t('system.dashboard.ops.queue', 'Queue jobs')),
                              h(ui.LumiIcon, { name: 'chevron-right', size: 14 }),
                            ),
                            h('span', {
                              className: 'aula-dashboard__stat-value',
                              'data-tone': (ops.queueFailed ?? 0) > 0 ? 'danger' : undefined,
                            }, (ops.queueFailed ?? 0) > 0
                              ? translate('system.dashboard.ops.queueFailed', { count: ops.queueFailed }, `${ops.queueFailed} failed`)
                              : translate('system.dashboard.ops.queuePending', { count: (ops.queuePending ?? 0) + (ops.queueRunning ?? 0) }, `${(ops.queuePending ?? 0) + (ops.queueRunning ?? 0)} active`)),
                            h('span', { className: 'aula-dashboard__ops-sub' },
                              translate('system.dashboard.ops.queueCompletedSub', { days: dayNumber, count: ops.queueCompleted ?? 0 }, `${ops.queueCompleted ?? 0} completed in last ${dayNumber}d`)),
                          )
                        : null,
                    )
                  : null,

                h('div', { className: 'aula-dashboard__runtime-strip' },
                  runtimeMetrics.map(item => h('div', { key: item.key, className: 'aula-dashboard__runtime-cell' },
                    h('span', { className: 'aula-dashboard__stat-label' }, item.label),
                    h('span', { className: 'aula-dashboard__runtime-val' }, item.value),
                    h('span', { className: 'aula-dashboard__ops-sub' }, item.sub),
                  ))),

                envRows.length > 0
                  ? h('div', { className: 'aula-dashboard__env-grid' },
                      envRows.map(row => h('div', { key: row.key, className: 'aula-dashboard__env-row' },
                        h('span', { className: 'aula-dashboard__env-key' }, row.label),
                        h('span', { className: 'aula-dashboard__env-val' }, row.value),
                      )))
                  : null,
              ),
            ),
          ),
        ),
      ),
    )
  }
}
