// Dedicated AI usage analytics dashboard: KPIs (including TTFT & throughput),
// multi-series / multi-metric trend chart, model/source/agent breakdowns,
// and width-responsive calendar & weekday-by-hour heatmaps.
const STYLE = `
.ai-usage__range{width:14.75rem;flex:none}
.ai-usage__select{width:6.5rem;flex:none}
.ai-usage__filter{width:8.5rem;flex:none}
.ai-usage__overview{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr) minmax(0,1.45fr);gap:var(--lumi-space-4);align-items:stretch}
.ai-usage__perf-card,.ai-usage__perf-card>[data-slot="card"],.ai-usage__perf-card [data-slot="card-content"]{display:flex;flex-direction:column;flex:1}
.ai-usage__gauges{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--lumi-space-4);padding:var(--lumi-space-4)}
.ai-usage__gauge{display:flex;flex-direction:column;gap:var(--lumi-space-2);min-width:0}
.ai-usage__gauge-top{display:flex;align-items:baseline;justify-content:space-between;gap:var(--lumi-space-2)}
.ai-usage__gauge-label{font-size:var(--lumi-fs-label);color:var(--muted-foreground);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ai-usage__gauge-value{font-size:var(--lumi-fs-title);font-weight:var(--lumi-font-weight-semibold);font-variant-numeric:tabular-nums;line-height:var(--lumi-leading-tight);letter-spacing:-0.02em}
.ai-usage__gauge-sub{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);font-variant-numeric:tabular-nums;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ai-usage__latencies{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:var(--lumi-space-3);margin-top:auto;padding:var(--lumi-space-3) var(--lumi-space-4) var(--lumi-space-4);border-top:1px solid var(--border)}
.ai-usage__latency{display:flex;flex-direction:column;gap:2px;min-width:0}
.ai-usage__latency-label{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ai-usage__latency-value{font-size:var(--lumi-fs-body);font-weight:var(--lumi-font-weight-semibold);font-variant-numeric:tabular-nums;line-height:var(--lumi-leading-tight);white-space:nowrap}
.ai-usage__latency-sub{font-size:var(--lumi-fs-caption);color:var(--muted-foreground);font-variant-numeric:tabular-nums;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ai-usage__three{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,280px),1fr));gap:var(--lumi-space-4)}
.ai-usage__heatmaps{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--lumi-space-4)}
.ai-usage__empty{display:flex;min-height:11.875rem;align-items:center;justify-content:center}
@media (max-width:1080px){.ai-usage__overview{grid-template-columns:repeat(2,minmax(0,1fr))}.ai-usage__perf-card{grid-column:1 / -1}}
@media (max-width:960px){.ai-usage__heatmaps{grid-template-columns:1fr}}
@media (max-width:640px){.ai-usage__overview{grid-template-columns:1fr}.ai-usage__gauges{grid-template-columns:1fr}.ai-usage__latencies{grid-template-columns:1fr}}
`

function formatISO(date) {
  const y = date.getFullYear()
  const m = String(date.getMonth() + 1).padStart(2, '0')
  const d = String(date.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

function rangeForPreset(preset) {
  const now = new Date()
  const end = formatISO(now)
  const start = new Date(now)
  if (preset === 'today') return { start: end, end }
  if (preset === '7d') { start.setDate(start.getDate() - 6); return { start: formatISO(start), end } }
  if (preset === '30d') { start.setDate(start.getDate() - 29); return { start: formatISO(start), end } }
  if (preset === 'month') { start.setDate(1); return { start: formatISO(start), end } }
  start.setDate(start.getDate() - 6)
  return { start: formatISO(start), end }
}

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

function formatDuration(ms) {
  const v = Number(ms) || 0
  if (v <= 0) return '0 ms'
  if (v < 1_000) return `${Math.round(v)} ms`
  if (v < 10_000) return `${trimDecimal((v / 1_000).toFixed(2))} s`
  if (v < 60_000) return `${trimDecimal((v / 1_000).toFixed(1))} s`
  if (v < 3_600_000) {
    const totalSec = Math.round(v / 1_000)
    const min = Math.floor(totalSec / 60)
    const sec = totalSec % 60
    return sec === 0 ? `${min}m` : `${min}m ${sec}s`
  }
  const totalMin = Math.round(v / 60_000)
  const hr = Math.floor(totalMin / 60)
  const min = totalMin % 60
  return min === 0 ? `${hr}h` : `${hr}h ${min}m`
}

function formatThroughput(tps) {
  const v = Number(tps) || 0
  if (v <= 0) return '0 tok/s'
  if (v >= 1_000) return `${formatCompact(v)} tok/s`
  return `${trimDecimal(v.toFixed(1))} tok/s`
}

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function UsagePage() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const [preset, setPreset] = useState('7d')
    const [range, setRange] = useState(() => rangeForPreset('7d'))
    const [granularity, setGranularity] = useState('day')
    const [groupBy, setGroupBy] = useState('total')
    const [assistantId, setAssistantId] = useState('')
    const [modelId, setModelId] = useState('')
    const [source, setSource] = useState('')
    const [trendMetric, setTrendMetric] = useState('tokens')
    const [filterMeta, setFilterMeta] = useState({ assistants: [], models: [] })
    const [stats, setStats] = useState(null)
    const [loadingStats, setLoadingStats] = useState(true)

    const sourceLabel = useMemo(() => ({
      admin_chat: t('ai.usage.sourceAdmin', 'Admin chat'),
      user_chat: t('ai.usage.sourceUser', 'User chat'),
      external_api: t('ai.usage.sourceExternal', 'External API'),
      embedding: t('ai.usage.sourceEmbedding', 'Embedding'),
    }), [t])

    const dayLabels = useMemo(() => ({
      Mon: t('ai.usage.dayMon', 'Mon'),
      Tue: t('ai.usage.dayTue', 'Tue'),
      Wed: t('ai.usage.dayWed', 'Wed'),
      Thu: t('ai.usage.dayThu', 'Thu'),
      Fri: t('ai.usage.dayFri', 'Fri'),
      Sat: t('ai.usage.daySat', 'Sat'),
      Sun: t('ai.usage.daySun', 'Sun'),
    }), [t])
    const mapDays = rows => (rows || []).map(label => dayLabels[label] || label)

    useEffect(() => {
      void lumi.getDataProvider().custom({ url: 'ai/usage/filters', method: 'GET' })
        .then(res => setFilterMeta(res.data || { assistants: [], models: [] }))
        .catch(() => {})
    }, [lumi])

    const loadStats = useCallback(async () => {
      setLoadingStats(true)
      try {
        const params = new URLSearchParams()
        if (range.start) params.set('start', range.start)
        if (range.end) params.set('end', range.end)
        if (granularity) params.set('granularity', granularity)
        if (groupBy && groupBy !== 'total') params.set('group_by', groupBy)
        if (assistantId) params.set('assistant_id', assistantId)
        if (modelId) params.set('model_id', modelId)
        if (source) params.set('source', source)
        const res = await lumi.getDataProvider().custom({ url: 'ai/usage/stats?' + params.toString(), method: 'GET' })
        setStats(res.data || null)
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || t('ai.error.unknown', 'Request failed') })
      }
      finally {
        setLoadingStats(false)
      }
    }, [lumi, range.start, range.end, granularity, groupBy, assistantId, modelId, source])

    useEffect(() => {
      void loadStats()
    }, [loadStats])

    useEffect(() => {
      const onMutated = () => { void loadStats() }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [loadStats])

    const agentUsageRef = useRef(null)
    agentUsageRef.current = { preset, range, granularity, groupBy, assistantId, modelId, source, summary: stats?.summary }
    useEffect(() => lumi.agentBridge?.registerState('usage', () => {
      const cur = agentUsageRef.current
      if (!cur) return undefined
      return {
        preset: cur.preset,
        range: cur.range,
        granularity: cur.granularity,
        groupBy: cur.groupBy,
        ...(cur.assistantId ? { assistantId: cur.assistantId } : {}),
        ...(cur.modelId ? { modelId: cur.modelId } : {}),
        ...(cur.source ? { source: cur.source } : {}),
        ...(cur.summary ? { summary: cur.summary } : {}),
      }
    }), [lumi.agentBridge])

    const pickPreset = (next) => {
      setPreset(next)
      setRange(rangeForPreset(next))
      if (next === 'today') setGranularity('hour')
      else if (next === '7d' || next === '30d' || next === 'month') setGranularity('day')
    }

    const summary = stats?.summary
    const metricVal = (pt) => {
      if (trendMetric === 'requests') return pt.requests || 0
      if (trendMetric === 'ttft') return pt.avg_ttft_ms || 0
      if (trendMetric === 'latency') return pt.avg_duration_ms || 0
      return pt.total_tokens || 0
    }
    const isGrouped = groupBy !== 'total' && Array.isArray(stats?.trend_series) && stats.trend_series.length > 0
    const trendPoints = useMemo(() => {
      if (isGrouped) {
        return stats.trend_series.map(pt => ({
          label: pt.label,
          value: metricVal(pt),
          series: groupBy === 'source' ? (sourceLabel[pt.series] || pt.series) : pt.series,
        }))
      }
      return (stats?.trend || []).map(pt => ({
        label: pt.label,
        value: metricVal(pt),
      }))
    }, [stats, trendMetric, isGrouped, groupBy, sourceLabel])

    const modelPoints = useMemo(() => (stats?.by_model || []).slice(0, 10).map(item => ({
      key: item.key,
      label: item.label,
      value: item.total_tokens || item.requests,
      display: formatCompact(item.total_tokens) + ' · ' + formatCompact(item.requests),
    })), [stats])

    const sourcePoints = useMemo(() => (stats?.by_source || []).map(item => ({
      label: sourceLabel[item.key] || item.label,
      value: item.requests,
    })), [stats, sourceLabel])

    const assistantItems = useMemo(() => (stats?.by_assistant || []).slice(0, 8).map(item => ({
      key: item.key,
      label: item.label,
      value: item.total_tokens || item.requests,
      display: formatCompact(item.total_tokens) + ' · ' + formatCompact(item.requests),
    })), [stats])

    const kpiSeries = useMemo(() => {
      const trend = stats?.trend || []
      return {
        requests: trend.map(pt => pt.requests || 0),
        tokens: trend.map(pt => pt.total_tokens || 0),
      }
    }, [stats])

    const reqCount = summary?.requests ?? 0
    const errCount = summary?.error_count ?? 0
    const okCount = Math.max(0, reqCount - errCount)
    const cacheRate = summary?.cache_hit_rate ?? 0
    const cachedTokens = summary?.cached_tokens ?? 0
    const promptTokens = summary?.prompt_tokens ?? 0
    const successRate = summary?.success_rate ?? 100
    const successTone = errCount === 0 ? 'success' : successRate < 80 ? 'danger' : 'warning'
    const tokenFootParts = [
      `${t('ai.usage.promptShort', 'In')}: ${formatCompact(promptTokens)}`,
      `${t('ai.usage.completionShort', 'Out')}: ${formatCompact(summary?.completion_tokens ?? 0)}`,
    ]
    if (cachedTokens > 0) {
      tokenFootParts.push(`${t('ai.usage.cachedShort', 'Cached')}: ${formatCompact(cachedTokens)}`)
    }

    return h(admin.LumiPage, { stack: true, ariaLabel: t('ai.usage', 'Usage') },
      h('style', { href: 'ai-usage', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, {
        title: t('ai.usage', 'Usage'),
        description: t('ai.usage.pageDesc', 'Multi-dimensional token analytics, latency metrics and activity heatmaps'),
      }),
      loadingStats && !stats
        ? h(admin.LumiLoadingState, null)
        : h('div', { className: 'flex flex-col gap-4' },
            h('div', { className: 'flex items-center justify-between gap-3 flex-wrap' },
              h(admin.LumiSegmented, {
                value: preset,
                options: [
                  { value: 'today', label: t('ai.usage.today', 'Today') },
                  { value: '7d', label: t('ai.usage.last7d', 'Last 7d') },
                  { value: '30d', label: t('ai.usage.last30d', 'Last 30d') },
                  { value: 'month', label: t('ai.usage.thisMonth', 'This month') },
                ],
                onChange: pickPreset,
              }),
              h('div', { className: 'flex items-center gap-2 flex-wrap' },
                h('div', { className: 'ai-usage__range' },
                  h(ui.LumiDateRangePicker, {
                    value: range.start && range.end ? [range.start, range.end] : null,
                    onChange: (next) => {
                      if (Array.isArray(next) && next[0] && next[1]) {
                        setPreset('')
                        setRange({ start: next[0], end: next[1] })
                      }
                    },
                  })),
                h('div', { className: 'ai-usage__select' },
                  h(ui.LumiSelect, {
                    value: granularity,
                    options: [
                      { value: 'hour', label: t('ai.usage.byHour', 'Hourly') },
                      { value: 'day', label: t('ai.usage.byDay', 'Daily') },
                      { value: 'week', label: t('ai.usage.byWeek', 'Weekly') },
                      { value: 'month', label: t('ai.usage.byMonth', 'Monthly') },
                    ],
                    onChange: val => val && setGranularity(val),
                  })),
                h('div', { className: 'ai-usage__filter' },
                  h(ui.LumiSelect, {
                    value: assistantId || null,
                    clearable: true,
                    placeholder: t('ai.usage.allAgents', 'All agents'),
                    options: filterMeta.assistants || [],
                    onChange: val => setAssistantId(val || ''),
                  })),
                h('div', { className: 'ai-usage__filter' },
                  h(ui.LumiSelect, {
                    value: modelId || null,
                    clearable: true,
                    placeholder: t('ai.usage.allModels', 'All models'),
                    options: filterMeta.models || [],
                    onChange: val => setModelId(val || ''),
                  })),
                h('div', { className: 'ai-usage__filter' },
                  h(ui.LumiSelect, {
                    value: source || null,
                    clearable: true,
                    placeholder: t('ai.usage.allSources', 'All sources'),
                    options: [
                      { value: 'admin_chat', label: sourceLabel.admin_chat },
                      { value: 'user_chat', label: sourceLabel.user_chat },
                      { value: 'external_api', label: sourceLabel.external_api },
                      { value: 'embedding', label: sourceLabel.embedding },
                    ],
                    onChange: val => setSource(val || ''),
                  })))),
            h('div', { className: 'ai-usage__overview' },
              h(admin.LumiMetricCard, {
                label: t('ai.usage.requests', 'Requests'),
                value: formatCompact(reqCount),
                description: `${t('ai.usage.errorCount', '{count} failed', { count: errCount })} · ${t('ai.usage.activeCallers', '{count} active callers', { count: summary?.active_callers ?? 0 })}`,
                change: summary?.requests_delta ? `${summary.requests_delta > 0 ? '+' : ''}${summary.requests_delta}%` : undefined,
                series: kpiSeries.requests,
                tone: 'primary',
              }),
              h(admin.LumiMetricCard, {
                label: t('ai.usage.totalTokens', 'Total tokens'),
                value: formatCompact(summary?.total_tokens ?? 0),
                description: tokenFootParts.join(' · '),
                change: summary?.tokens_delta ? `${summary.tokens_delta > 0 ? '+' : ''}${summary.tokens_delta}%` : undefined,
                series: kpiSeries.tokens,
                tone: 'brand',
              }),
              h(admin.LumiDashboardCard, {
                title: t('ai.usage.perfHealth', 'Performance & quality'),
                action: h(ui.LumiBadge, {
                  label: `${successRate}%`,
                  tone: successTone,
                  appearance: 'soft',
                }),
                flush: true,
                className: 'ai-usage__perf-card',
              },
                h('div', { className: 'ai-usage__gauges' },
                  h('div', { className: 'ai-usage__gauge' },
                    h('div', { className: 'ai-usage__gauge-top' },
                      h('span', { className: 'ai-usage__gauge-label' }, t('ai.usage.cacheHitRate', 'Cache hit rate')),
                      h('span', { className: 'ai-usage__gauge-value' }, `${cacheRate}%`)),
                    h(ui.LumiProgress, {
                      value: cacheRate,
                      max: 100,
                      tone: 'info',
                      'aria-label': t('ai.usage.cacheHitRate', 'Cache hit rate'),
                    }),
                    h('span', { className: 'ai-usage__gauge-sub' },
                      cachedTokens > 0
                        ? `${t('ai.usage.cachedShort', 'Cached')} ${formatCompact(cachedTokens)} / ${formatCompact(promptTokens)}`
                        : t('ai.usage.noCacheHit', 'No cache hits'))),
                  h('div', { className: 'ai-usage__gauge' },
                    h('div', { className: 'ai-usage__gauge-top' },
                      h('span', { className: 'ai-usage__gauge-label' }, t('ai.usage.successRate', 'Success rate')),
                      h('span', { className: 'ai-usage__gauge-value' }, `${successRate}%`)),
                    h(ui.LumiProgress, {
                      value: successRate,
                      max: 100,
                      tone: successTone,
                      'aria-label': t('ai.usage.successRate', 'Success rate'),
                    }),
                    h('span', { className: 'ai-usage__gauge-sub' },
                      `${t('ai.usage.okCount', '{count} ok', { count: formatCompact(okCount) })} · ${t('ai.usage.errorCount', '{count} failed', { count: formatCompact(errCount) })}`))),
                h('div', { className: 'ai-usage__latencies' },
                  h('div', { className: 'ai-usage__latency' },
                    h('span', { className: 'ai-usage__latency-label' }, t('ai.usage.avgTTFT', 'Avg TTFT')),
                    h('span', { className: 'ai-usage__latency-value' }, formatDuration(summary?.avg_ttft_ms ?? 0)),
                    h('span', { className: 'ai-usage__latency-sub' }, `P95 ${formatDuration(summary?.p95_ttft_ms ?? 0)}`)),
                  h('div', { className: 'ai-usage__latency' },
                    h('span', { className: 'ai-usage__latency-label' }, t('ai.usage.avgLatency', 'Avg latency')),
                    h('span', { className: 'ai-usage__latency-value' }, formatDuration(summary?.avg_duration_ms ?? 0)),
                    h('span', { className: 'ai-usage__latency-sub' }, `P95 ${formatDuration(summary?.p95_duration_ms ?? 0)}`)),
                  h('div', { className: 'ai-usage__latency' },
                    h('span', { className: 'ai-usage__latency-label' }, t('ai.usage.throughput', 'Throughput')),
                    h('span', { className: 'ai-usage__latency-value' }, formatThroughput(summary?.tokens_per_sec ?? 0)),
                    h('span', { className: 'ai-usage__latency-sub' }, `${t('ai.usage.completionShort', 'Out')} ${formatCompact(summary?.completion_tokens ?? 0)}`))))),
            h(admin.LumiDashboardCard, {
              title: t('ai.usage.trend', 'Usage trend'),
              action: h('div', { className: 'flex items-center gap-2 flex-wrap' },
                h(admin.LumiSegmented, {
                  value: groupBy,
                  options: [
                    { value: 'total', label: t('ai.usage.groupTotal', 'Total') },
                    { value: 'model', label: t('ai.usage.groupModel', 'By model') },
                    { value: 'assistant', label: t('ai.usage.groupAssistant', 'By agent') },
                    { value: 'source', label: t('ai.usage.groupSource', 'By source') },
                  ],
                  onChange: setGroupBy,
                }),
                h(admin.LumiSegmented, {
                  value: trendMetric,
                  options: [
                    { value: 'tokens', label: t('ai.usage.tokens', 'Tokens') },
                    { value: 'requests', label: t('ai.usage.requests', 'Requests') },
                    { value: 'ttft', label: t('ai.usage.ttft', 'TTFT') },
                    { value: 'latency', label: t('ai.usage.latency', 'Latency') },
                  ],
                  onChange: setTrendMetric,
                })),
            },
            h(ui.LumiChart, {
              type: isGrouped ? 'line' : 'area',
              points: trendPoints,
              ariaLabel: t('ai.usage.trend', 'Usage trend'),
              height: 250,
              color: 1,
            })),
            h('div', { className: 'ai-usage__three' },
              h(admin.LumiDashboardCard, { title: t('ai.usage.byModel', 'Usage by model') },
                modelPoints.length
                  ? h(admin.LumiBarChart, { points: modelPoints, ariaLabel: t('ai.usage.byModel', 'Usage by model'), showValues: true })
                  : h('div', { className: 'ai-usage__empty' }, h(ui.LumiEmpty, { size: 'sm', title: t('ai.usage.noData', 'No usage in this range') }))),
              h(admin.LumiDashboardCard, { title: t('ai.usage.bySource', 'Requests by source') },
                sourcePoints.length
                  ? h(ui.LumiChart, { type: 'donut', points: sourcePoints, ariaLabel: t('ai.usage.bySource', 'Requests by source'), height: 210 })
                  : h('div', { className: 'ai-usage__empty' }, h(ui.LumiEmpty, { size: 'sm', title: t('ai.usage.noData', 'No usage in this range') }))),
              h(admin.LumiDashboardCard, { title: t('ai.usage.byAssistant', 'Top agents') },
                assistantItems.length
                  ? h(admin.LumiProportionList, { items: assistantItems, ariaLabel: t('ai.usage.byAssistant', 'Top agents'), showShare: true })
                  : h('div', { className: 'ai-usage__empty' }, h(ui.LumiEmpty, { size: 'sm', title: t('ai.usage.noData', 'No usage in this range') })))),
            h('div', { className: 'ai-usage__heatmaps' },
              h(admin.LumiDashboardCard, { title: t('ai.usage.calendarHeatmap', 'Daily activity') },
                h(admin.LumiHeatmap, {
                  ariaLabel: t('ai.usage.calendarHeatmap', 'Daily activity'),
                  rows: mapDays(stats?.calendar_heatmap?.rows),
                  columns: stats?.calendar_heatmap?.columns || [],
                  cells: stats?.calendar_heatmap?.cells || [],
                  fit: 'window',
                  tone: 'success',
                })),
              h(admin.LumiDashboardCard, { title: t('ai.usage.hourlyHeatmap', 'Hourly activity') },
                h(admin.LumiHeatmap, {
                  ariaLabel: t('ai.usage.hourlyHeatmap', 'Hourly activity'),
                  rows: mapDays(stats?.hourly_heatmap?.rows),
                  columns: stats?.hourly_heatmap?.columns || [],
                  cells: stats?.hourly_heatmap?.cells || [],
                  fit: 'bucket',
                  tone: 'brand',
                })))))
  }
}
