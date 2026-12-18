const STYLE = `
.aula-dashboard .lumi-dashboard-body{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
.aula-dashboard{--chart-1:var(--brand);--chart-2:#11aaa6;--chart-3:#a381f2;--chart-4:#f8b34b}
.aula-dashboard__hero{padding:22px 20px 18px;background:linear-gradient(100deg,#ffffff9e,transparent 65%),#bfdaf7 url('/admin/brand/profile-light.webp') 55% center/cover;border-radius:14px}
[data-theme=dark] .aula-dashboard__hero{background:linear-gradient(100deg,#132134be,transparent 80%),#253a5c url('/admin/brand/profile-dark.webp') center/cover}
.aula-dashboard__hero .lumi-page-header{margin:0 5px 54px;align-items:flex-start;flex-wrap:wrap}
.aula-dashboard__hero .lumi-page-header h1{font-size:clamp(23px,2.4cqw,29px);letter-spacing:-.035em}
.aula-dashboard__hero .lumi-page-header p{font-size:var(--lumi-fs-label);color:var(--foreground);opacity:.82}
.aula-dashboard__updated{display:inline-flex;align-items:center;gap:8px;margin-inline-end:12px;padding-inline-end:12px;border-inline-end:1px solid color-mix(in oklab,var(--foreground) 18%,transparent);line-height:1}
.aula-dashboard__updated:before,.aula-dashboard__legend span:before{content:'';width:7px;height:7px;flex:none;border-radius:50%;background:#23b588}
.aula-dashboard .lumi-segmented{border:0;border-radius:10px;background:var(--muted)}
.aula-dashboard__hero .lumi-segmented{height:36px;background:var(--card)}
.aula-dashboard .lumi-segmented__option{border-radius:7px;display:grid;place-items:center}
.aula-dashboard__hero .lumi-segmented__option{padding-inline:14px}
.aula-dashboard .lumi-segmented__option[data-active]{background:var(--brand);color:var(--brand-foreground)}
.aula-dashboard .aula-dashboard__hero .lumi-metric-cards{margin:0;gap:10px;grid-template-columns:repeat(4,minmax(0,1fr))}
.aula-dashboard .lumi-metric-card{height:100%;min-height:124px;display:grid;align-items:center;grid-template-columns:minmax(0,auto) minmax(0,1fr);padding:16px 18px;gap:8px 12px;border-radius:11px}
.aula-dashboard .lumi-metric-card__head{padding:0;min-height:0;grid-column:1/-1;border:0}
.aula-dashboard .lumi-metric-card__figure{display:contents}
.aula-dashboard .lumi-metric-card .lumi-metric-card__value{gap:5px;font-size:clamp(24px,2.8cqw,32px)}
.aula-dashboard .lumi-metric-card__foot{grid-column:1/-1;grid-row:3;font-size:var(--lumi-fs-caption)}
.aula-dashboard .lumi-metric-card > .lumi-metric-card__spark{grid-column:2;grid-row:2;margin:0;padding:0;width:100%;max-width:96px;height:32px;gap:3px;justify-self:end}
.aula-dashboard .lumi-metric-card__spark[data-placeholder]{opacity:.4}
.aula-dashboard .lumi-metric-card__col{min-width:0}
.aula-dashboard .lumi-metric-card__col:not([data-last]) i{background:color-mix(in oklab,var(--brand) 66%,transparent)}
.aula-dashboard .lumi-metric-card[data-chart=area] .lumi-metric-card__spark{color:var(--chart-3)}
.aula-dashboard .lumi-metric-card__progress{height:18px;border-radius:2px;mask:repeating-linear-gradient(90deg,black 0 4px,transparent 4px 6px)}
.aula-dashboard .lumi-metric-card[data-tone=success] .lumi-metric-card__progress-fill{background:#52c49a}
.aula-dashboard [data-slot=alert]{border:0;border-radius:12px;padding-block:11px}
.aula-dashboard [data-slot=alert] [data-slot=alert-title]{font-size:var(--lumi-fs-body);padding-inline-end:30px}
.aula-dashboard__alert,.aula-dashboard__legend,.aula-dashboard__legend span{display:flex;align-items:center;gap:7px}
.aula-dashboard__alert{justify-content:space-between;white-space:normal}
.aula-dashboard .lumi-dashboard-card > [data-slot=card]{border-radius:12px}
.aula-dashboard .lumi-dashboard-card:not([data-flush]) [data-slot=card-header]{border:0;padding:20px 20px 0}
.aula-dashboard .lumi-dashboard-card:not([data-flush]) [data-slot=card-content]{padding:16px 20px 20px}
.aula-dashboard .lumi-dashboard-card [data-slot=card-title]{font-size:var(--lumi-fs-section)}
.aula-dashboard__legend{gap:10px 20px;flex-wrap:wrap;margin-bottom:14px;color:var(--muted-foreground);font-size:var(--lumi-fs-label)}
.aula-dashboard__legend b{color:var(--foreground);font-weight:var(--lumi-font-weight-medium)}
.aula-dashboard__legend span:before{background:var(--chart-1)}
.aula-dashboard__legend span+span:before{background:var(--chart-2)}
.aula-dashboard .lumi-chart[data-chart-type=donut][data-legend]:not([data-auto-height]) .lumi-chart__body{grid-template-columns:minmax(0,1fr);gap:14px}
.aula-dashboard .lumi-chart__legend li{padding:3px 0}
.aula-dashboard .lumi-chart__center strong{font-size:var(--lumi-fs-page)}
.aula-dashboard__metric-link{cursor:pointer;border-radius:var(--lumi-radius-panel);transition:border-color 140ms ease,background-color 140ms ease}
.aula-dashboard__metric-link:focus-visible{outline:2px solid var(--ring);outline-offset:2px}
.aula-dashboard__primary{display:grid;grid-template-columns:minmax(0,2fr) minmax(0,1fr);align-items:stretch;gap:var(--lumi-space-4);width:100%}
.aula-dashboard__primary > :only-child{grid-column:1/-1}
@container dashboard (width < 900px){
  .aula-dashboard__primary{grid-template-columns:minmax(0,1fr)}
  .aula-dashboard .aula-dashboard__hero .lumi-metric-cards{grid-template-columns:repeat(2,minmax(0,1fr))}
  .aula-dashboard__hero .lumi-page-header{margin-bottom:32px}
}
@container dashboard (width < 540px){
  .aula-dashboard__hero{padding:16px 10px 10px}
  .aula-dashboard__hero .lumi-page-header{margin:0 4px 24px;gap:14px;display:grid}
  .aula-dashboard__hero .lumi-page-header__actions{justify-content:start}
  .aula-dashboard__hero .lumi-segmented{height:auto}
  .aula-dashboard__hero .lumi-segmented .lumi-segmented__option{padding-inline:14px}
  .aula-dashboard__hero .lumi-page-header p{font-size:var(--lumi-fs-caption)}
  .aula-dashboard .aula-dashboard__hero .lumi-metric-cards{gap:7px}
  .aula-dashboard .lumi-metric-card{padding:12px;gap:6px;min-height:106px}
  .aula-dashboard .lumi-metric-card > .lumi-metric-card__spark{height:20px;max-width:54px}
  .aula-dashboard .lumi-metric-card__change{display:none}
  .aula-dashboard .lumi-metric-card .lumi-metric-card__value{font-size:var(--lumi-fs-page)}
  .aula-dashboard .lumi-metric-card__unit{font-size:var(--lumi-fs-caption)}
  .aula-dashboard .lumi-dashboard-card:not([data-flush]) [data-slot=card-header]{padding:14px 12px 0}
  .aula-dashboard .lumi-dashboard-card:not([data-flush]) [data-slot=card-content]{padding:12px}
  .aula-dashboard .lumi-segmented__option{padding-inline:7px}
}
@container dashboard (width < 350px){
  .aula-dashboard .lumi-metric-card > .lumi-metric-card__spark{display:none}
  .aula-dashboard .lumi-metric-card__value{grid-column:1/-1}
}
.aula-dashboard__lower{--pad:22px;display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--lumi-space-4);font-variant-numeric:tabular-nums}
.aula-dashboard__lower [data-slot=card]{border-radius:14px;min-width:0}
.aula-dashboard__lower .lumi-dashboard-card:not([data-flush]) [data-slot=card-header]{display:flex;align-items:center;justify-content:space-between;padding:12px var(--pad);min-height:62px}
.aula-dashboard__lower .lumi-dashboard-card:not([data-flush]) [data-slot=card-content]{padding:0 var(--pad) 18px;gap:0}
.aula-dashboard__lower .aula-dashboard__sub,.aula-dashboard__lower small{font-size:var(--lumi-fs-caption);font-weight:400;color:var(--muted-foreground);letter-spacing:0}
.aula-dashboard__lower .aula-dashboard__sub{gap:5px;margin-inline-end:-7px}
.aula-dashboard__lower .aula-dashboard__sub:hover{color:var(--foreground)}
.aula-dashboard__lower [data-slot=badge][data-tone][data-appearance]{background:transparent;border:0;padding:0;font-size:var(--lumi-fs-caption);font-weight:400;gap:6px}
.aula-dashboard__lower [data-span=full],.aula-dashboard__lower .aula-dashboard__module:only-child,.aula-dashboard__quick,.aula-dashboard__service{grid-column:1/-1}
.aula-dashboard__quick [data-slot=card-content]:first-child{padding:12px;gap:4px}
.aula-dashboard__quick-title{display:none}
.aula-dashboard__shortcut-row{display:grid;grid-auto-flow:column;grid-auto-columns:minmax(0,1fr)}
.aula-dashboard__shortcut-row .aula-dashboard__shortcut{gap:11px;height:auto;min-height:54px;padding:6px 4px;white-space:normal;overflow-wrap:anywhere;line-height:1.3;font-weight:450;color:var(--lumi-fg-secondary);border-radius:10px}
.aula-dashboard__tile{display:grid;place-items:center;flex:none;width:34px;height:34px;border-radius:10px;color:var(--tint,var(--muted-foreground));background:color-mix(in oklab,currentColor 12%,transparent)}
.aula-dashboard__tile svg{width:18px;height:18px}
.aula-dashboard__tile[data-key=administrators]{--tint:var(--brand)}
.aula-dashboard__tile[data-key=files]{--tint:var(--chart-4)}
.aula-dashboard__tile[data-key=schedules],.aula-dashboard__module[data-widget="knowledge.overview"]{--tint:var(--chart-2)}
.aula-dashboard__tile[data-key=queues],.aula-dashboard__module[data-widget="ai.overview"]{--tint:var(--chart-3)}
.aula-dashboard__tile[data-key=menus]{--tint:color-mix(in oklab,var(--chart-1),var(--chart-2))}
.aula-dashboard__feed{grid-row:span 2}
.aula-dashboard__feed--wide{grid-column:1/-1;grid-row:auto}
.aula-dashboard__feed [data-slot=activity-feed-item]{grid-template-columns:auto minmax(0,1fr) auto auto;gap:10px;align-items:center;padding-block:9px}
.aula-dashboard__feed [data-slot=activity-feed-item]>*{grid-row:1;align-self:center}
.aula-dashboard__feed [data-slot=activity-feed-summary]{color:var(--muted-foreground);font-size:var(--lumi-fs-label);overflow-wrap:anywhere}
.aula-dashboard__feed [data-slot=activity-feed-summary] strong{margin-inline-end:5px}
.aula-dashboard__feed [data-slot=activity-feed-status]{grid-column:3}
.aula-dashboard__feed [data-slot=activity-feed-time]{grid-column:4;min-width:55px;text-align:end}
.aula-dashboard__feed [data-slot=avatar]{width:24px;height:24px}
.aula-dashboard__module{--tint:var(--brand);container-type:inline-size}
.aula-dashboard__module [data-slot=card-content]:first-child{padding:0 var(--pad) 20px;gap:0;justify-content:center;flex:1}
.aula-dashboard__module-head{display:flex;align-items:center;gap:13px;min-height:93px;padding-block:10px}
.aula-dashboard__module-head h2{font-size:var(--lumi-fs-section);font-weight:var(--lumi-font-weight-semibold);overflow-wrap:anywhere}
.aula-dashboard__module-head .aula-dashboard__tile{height:42px;width:42px;border-radius:13px}
.aula-dashboard__module-head .aula-dashboard__tile svg{width:23px;height:23px}
.aula-dashboard__module-head .aula-dashboard__sub{height:21px;padding:0;margin-top:3px;justify-content:flex-start}
.aula-dashboard__module-head .aula-dashboard__sub:hover{background:transparent;color:var(--tint)}
.aula-dashboard__art{width:min(30%,142px);margin-inline-start:auto;margin-inline-end:-8px;color:var(--tint);opacity:.7}
.aula-dashboard__module .lumi-stat-strip{grid-template-columns:repeat(auto-fit,minmax(21%,1fr));margin:0;gap:14px 0}
.aula-dashboard__module .lumi-stat-strip__item{padding:0 6px 0 0;border:0;border-radius:0;gap:5px;background:none}
.aula-dashboard__module .lumi-stat-strip__item+.lumi-stat-strip__item{border-inline-start:1px solid var(--border);padding-inline-start:clamp(8px,3.5cqw,20px)}
.aula-dashboard__module .lumi-stat-strip__label,.aula-dashboard__stat>span,.aula-dashboard__env dt{font-size:var(--lumi-fs-caption);color:var(--muted-foreground)}
.aula-dashboard__module .lumi-stat-strip__label{flex:1;align-items:flex-start;overflow-wrap:anywhere}
.aula-dashboard__module .lumi-stat-strip__value,.aula-dashboard__stat b{font-size:21px;font-weight:var(--lumi-font-weight-normal);line-height:1.3;letter-spacing:-.025em;overflow-wrap:anywhere}
.aula-dashboard__module .lumi-stat-strip__value button{font:inherit;padding:0;height:auto}
.aula-dashboard__status,.aula-dashboard__stat>span,.aula-dashboard__stat b{display:flex;align-items:center;gap:7px}
.aula-dashboard__status{flex-wrap:wrap;gap:4px 14px}
.aula-dashboard__runtime,.aula-dashboard__env:not([hidden]){display:grid;grid-template-columns:repeat(var(--count,6),minmax(0,1fr));row-gap:18px}
.aula-dashboard__runtime .aula-dashboard__stat{display:flex;flex-direction:column;align-items:flex-start;text-align:start;gap:8px;padding:4px 0;color:var(--foreground);border:0;height:auto;font-weight:400;white-space:normal;border-radius:0}
.aula-dashboard__runtime .aula-dashboard__stat+.aula-dashboard__stat{padding-inline-start:var(--pad);border-inline-start:1px solid var(--border)}
.aula-dashboard__runtime button:hover{background:none}
.aula-dashboard__runtime button:hover>span{color:var(--brand)}
.aula-dashboard__stat b{align-items:baseline;flex-wrap:wrap;gap:4px 6px}
.aula-dashboard__stat[data-warning] :is(b,small){color:var(--lumi-text-warning)}
.aula-dashboard__env{padding-top:17px;margin:18px 0 0;border-top:1px solid var(--border);column-gap:var(--pad);font-size:var(--lumi-fs-label)}
.aula-dashboard__env dt{margin-bottom:5px}
.aula-dashboard__env dd{margin:0;overflow-wrap:anywhere}
@container dashboard (width < 1000px){
  .aula-dashboard__lower{--pad:16px}
  .aula-dashboard__runtime,.aula-dashboard__env:not([hidden]){grid-template-columns:repeat(3,minmax(0,1fr))}
  .aula-dashboard__runtime .aula-dashboard__stat:nth-child(3n+1){padding-inline-start:0;border:0}
  .aula-dashboard__shortcut-row .aula-dashboard__shortcut{flex-direction:column;gap:7px;font-size:var(--lumi-fs-caption)}
}
@container dashboard (width < 840px){
  .aula-dashboard__lower{grid-template-columns:minmax(0,1fr)}
  .aula-dashboard__feed{grid-row:auto}
}
@container dashboard (width < 680px){
  .aula-dashboard__shortcut-row{grid-auto-flow:row;grid-template-columns:repeat(3,minmax(0,1fr));gap:6px}
  .aula-dashboard__shortcut-row .aula-dashboard__shortcut{flex-direction:row}
  .aula-dashboard__status small{display:none}
}
@container dashboard (width < 520px){
  .aula-dashboard__lower{--pad:14px;gap:12px}
  .aula-dashboard__lower .lumi-dashboard-card:not([data-flush]) [data-slot=card-header]{min-height:50px;flex-wrap:wrap}
  .aula-dashboard__quick [data-slot=card-content]:first-child{padding:8px 14px}
  .aula-dashboard__quick-title{display:block;font-size:var(--lumi-fs-section);font-weight:var(--lumi-font-weight-semibold)}
  .aula-dashboard__quick:lang(en) nav{grid-template-columns:repeat(auto-fit,minmax(min(128px,100%),1fr))}
  .aula-dashboard__shortcut-row .aula-dashboard__shortcut{min-height:40px;gap:5px}
  .aula-dashboard__shortcut .aula-dashboard__tile{width:28px;height:28px}
  .aula-dashboard__stat>span svg:last-child:not(:first-child){display:none}
  .aula-dashboard__stat>span{gap:4px}
  .aula-dashboard__runtime .aula-dashboard__stat+.aula-dashboard__stat{padding-inline-start:8px}
  .aula-dashboard__runtime .aula-dashboard__stat:nth-child(3n+1){padding-inline-start:0}
  .aula-dashboard__stat b{font-size:18px}
  .aula-dashboard__feed [data-slot=activity-feed-item]{gap:6px}
  .aula-dashboard__feed [data-slot=activity-feed-summary]{font-size:var(--lumi-fs-caption)}
  .aula-dashboard__feed [data-slot=activity-feed-time]{min-width:36px}
}
@container dashboard (width < 355px){
  .aula-dashboard__runtime,.aula-dashboard__env:not([hidden]){grid-template-columns:repeat(2,minmax(0,1fr))}
  .aula-dashboard__runtime .aula-dashboard__stat:nth-child(even){padding-inline-start:var(--pad);border-inline-start:1px solid var(--border)}
  .aula-dashboard__runtime .aula-dashboard__stat:nth-child(odd){padding-inline-start:0;border:0}
  .aula-dashboard__feed [data-slot=activity-feed-status]{grid-row:2;grid-column:3}
  .aula-dashboard__feed [data-slot=activity-feed-time]{grid-column:3;grid-row:1}
  .aula-dashboard__feed [data-slot=activity-feed-item]{grid-template-columns:auto minmax(0,1fr) auto;row-gap:0}
  .aula-dashboard__feed [data-slot=activity-feed-item]>:is(span:first-child,p){grid-row:span 2}
}
@container (width < 460px){
  .aula-dashboard__module-head{min-height:82px}
  .aula-dashboard__module .lumi-stat-strip__value{font-size:18px}
}
@container (width < 340px){
  .aula-dashboard__module .lumi-stat-strip{grid-template-columns:repeat(2,minmax(0,1fr))}
  .aula-dashboard__module .lumi-stat-strip__item:nth-child(odd){border:0;padding-inline-start:0}
}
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

  const icon = (name, size = 16) => h(ui.LumiIcon, { name, size })

  function Shortcuts({ items, go }) {
    const { t, translate, locale } = ui.useUiText()
    const title = t('system.dashboard.shortcutsTitle', 'Quick access')
    return h(ui.LumiCard, { className: 'aula-dashboard__quick', lang: locale },
      h('h2', { className: 'aula-dashboard__quick-title' }, title),
      h('nav', { className: 'aula-dashboard__shortcut-row', 'aria-label': title },
        items.map(sc => h(ui.LumiButton, {
          key: sc.key, appearance: 'ghost', className: 'aula-dashboard__shortcut',
          onClick: () => go(sc.href),
        }, h('span', { className: 'aula-dashboard__tile', 'data-key': sc.key }, icon(sc.icon || 'arrow-right-01', 18)),
        translate(sc.labelKey, undefined, sc.key)))))
  }

  function artwork(id) {
    const book = id === 'knowledge.overview'
    if (!book && id !== 'ai.overview') return null
    return h('svg', { className: 'aula-dashboard__art', viewBox: '0 0 165 92', 'aria-hidden': true, fill: 'none', stroke: 'currentColor', strokeWidth: 1.15 },
      Array.from({ length: book ? 10 : 23 }, (_, i) => book
        ? h('rect', { key: i, x: -34, y: -34, width: 68, height: 68, rx: 8, transform: 'translate(92 ' + (28 + i * 3.55) + ') scale(1.22 .54) rotate(45)', opacity: 1 - i * .084 })
        : h('ellipse', { key: i, cx: 84 + 1.6 * i, cy: 46, rx: 19, ry: 38, transform: 'rotate(' + (i * 5 - 38) + ' ' + (84 + i * 1.6) + ' 46)', opacity: .62 + .32 * Math.sin(i / 5) })))
  }

  function Widget({ widget, go }) {
    const { t, translate, locale } = ui.useUiText()
    const text = (key, fallback) => key ? translate(key, undefined, fallback) : fallback
    const title = text(widget.titleKey, widget.title || widget.id)
    const description = text(widget.descriptionKey, widget.description)
    const items = (widget.items || []).map(item => {
      const label = text(item.labelKey, item.label || item.key)
      const value = item.valueKey ? translate(item.valueKey, item.valueParams, item.value || '') : (item.value ?? '0')
      const formatted = /^(0|[1-9][0-9]*)$/.test(value) && Number.isSafeInteger(Number(value)) ? Number(value).toLocaleString(locale) : value
      return {
        key: item.key, tone: item.tone, label,
        hint: text(item.descriptionKey, item.description),
        value: item.href ? h(ui.LumiButton, {
          appearance: 'ghost', 'aria-label': label + ' ' + formatted, onClick: () => go(item.href),
        }, formatted, icon('arrow-up-right-01', 13)) : formatted,
      }
    })
    return h(ui.LumiCard, { className: 'aula-dashboard__module', 'data-widget': widget.id, 'data-span': widget.span },
      h('div', { className: 'aula-dashboard__module-head' },
        h('span', { className: 'aula-dashboard__tile' }, icon(widget.icon || 'grid-view', 23)),
        h('div', null,
          h('h2', { title: description }, title),
          widget.href ? h(ui.LumiButton, {
            appearance: 'ghost', size: 'sm', className: 'aula-dashboard__sub',
            label: text(widget.actionLabelKey, widget.actionLabel || t('system.dashboard.viewDetails', 'View')),
            icon: 'arrow-up-right-01', iconPosition: 'right', onClick: () => go(widget.href),
          }) : description && h('small', null, description)),
        artwork(widget.id)),
      items.length ? h(admin.LumiStatStrip, { ariaLabel: title, items })
        : h(ui.LumiEmpty, { size: 'sm', title: t('system.dashboard.widgetEmpty', 'No data') }))
  }

  function Runtime({ sys, ops, days, go, stale }) {
    const { t, translate } = ui.useUiText()
    const [expanded, setExpanded] = useState(false)
    const envId = runtime.React.useId()
    const duration = { days: sys.uptimeDays, hours: sys.uptimeHours, minutes: sys.uptimeMinutes }
    const uptime = duration.days ? translate('system.dashboard.rt.days', duration, '{days}d {hours}h')
      : duration.hours ? translate('system.dashboard.rt.hours', duration, '{hours}h {minutes}m')
        : duration.minutes ? translate('system.dashboard.rt.minutes', duration, '{minutes}m')
          : t('system.dashboard.rt.justStarted', 'under a minute')
    const memory = formatBytes(sys.memAllocBytes)
    const reserved = formatBytes(sys.memSysBytes)
    const schedules = ops.canReadSchedules
    const queues = ops.canReadQueues
    const issues = (schedules && ops.schedulesFailed > 0) || (queues && ops.queueFailed > 0)
    const failed = t('system.dashboard.rt.failed', 'failed')
    const metrics = [
      schedules && { label: t('system.dashboard.ops.schedules', 'Schedules'), icon: 'clock', href: '/system/schedules',
        value: ops.schedulesFailed || ops.schedulesEnabled, warning: ops.schedulesFailed > 0, unit: ops.schedulesFailed ? failed : '/ ' + ops.schedulesTotal },
      queues && { label: t('system.dashboard.ops.queue', 'Queue jobs'), icon: 'layers-01', href: '/system/queues',
        value: ops.queueFailed || ops.queueRunning, warning: ops.queueFailed > 0, unit: ops.queueFailed ? failed : t('system.dashboard.rt.active', 'running') },
      { label: t('system.dashboard.rt.memory', 'Memory'), icon: 'hard-drive', value: memory.value, unit: memory.unit },
      { label: t('system.dashboard.rt.goroutines', 'Goroutines'), icon: 'workflow', value: sys.goroutines },
      { label: t('system.dashboard.rt.cpu', 'CPU cores'), icon: 'cpu', value: sys.cpuCores, unit: t('system.dashboard.rt.coreUnit', 'cores') },
      { label: t('system.dashboard.rt.dbConns', 'DB connections'), icon: 'database', value: sys.dbOpenConns, unit: translate('system.dashboard.rt.idle', { count: sys.dbIdleConns }, '{count} idle') },
    ].filter(Boolean)
    const details = [
      [t('system.dashboard.runtime', 'Go runtime'), sys.runtime],
      [t('system.dashboard.platform', 'Platform'), sys.platform],
      [t('system.dashboard.database', 'Database'), sys.database],
      [t('system.dashboard.rt.reserved', 'Runtime memory'), reserved.value + ' ' + reserved.unit],
      [t('system.dashboard.rt.gc', 'GC cycles'), sys.gcCycles],
      [t('system.dashboard.rt.inUse', 'Active connections'), sys.dbInUseConns],
      [t('system.dashboard.uptime', 'Uptime'), translate('system.dashboard.duration', duration, uptime)],
      schedules && [t('system.dashboard.rt.enabled', 'Enabled schedules'), ops.schedulesEnabled + ' / ' + ops.schedulesTotal],
      queues && [t('system.dashboard.rt.pending', 'Queued'), ops.queuePending],
      queues && [t('system.dashboard.rt.running', 'Running jobs'), ops.queueRunning],
      queues && [translate('system.dashboard.rt.finished', { days }, 'Completed in {days}d'), ops.queueCompleted],
    ].filter(row => row && row[1] != null && row[1] !== '')
    return h(admin.LumiDashboardCard, {
      className: 'aula-dashboard__service',
      title: h('span', { className: 'aula-dashboard__status' }, t('system.dashboard.runtimeCard', 'Service status'),
        !stale && (schedules || queues) && h(ui.LumiBadge, { dot: true, tone: issues ? 'warning' : 'success',
          label: issues ? t('system.dashboard.rt.issues', 'Task failures') : t('system.dashboard.rt.healthy', 'Running normally') }),
        h('small', null, translate('system.dashboard.rt.up', { duration: uptime }, 'Up {duration}'))),
      action: h(ui.LumiButton, { appearance: 'ghost', size: 'sm', className: 'aula-dashboard__sub',
        'aria-expanded': expanded, 'aria-controls': envId, icon: expanded ? 'arrow-up-01' : 'arrow-down-01', iconPosition: 'right',
        label: expanded ? t('system.dashboard.rt.hide', 'Collapse') : t('system.dashboard.rt.details', 'Environment'),
        onClick: () => setExpanded(!expanded) }),
    },
    h('div', { className: 'aula-dashboard__runtime', style: { '--count': metrics.length } },
      metrics.map(item => h(item.href ? ui.LumiButton : 'div', {
        key: item.icon, className: 'aula-dashboard__stat', 'data-warning': item.warning || undefined,
        ...(item.href ? { appearance: 'ghost', onClick: () => go(item.href) } : {}),
      },
      h('span', null, icon(item.icon), item.label, item.href && icon('arrow-up-right-01', 13)),
      h('b', null, item.value, item.unit && h('small', null, item.unit))))),
    h('dl', { className: 'aula-dashboard__env', id: envId, hidden: !expanded },
      details.map(([label, value]) => h('div', { key: label }, h('dt', null, label), h('dd', null, value)))))
  }

  return function DashboardPage() {
    const lumi = runtime.lumi.useLumi()
    const { t, translate, locale } = ui.useUiText()
    const { data: identity } = runtime.lumi.useIdentity()
    const [dismissed, setDismissed] = useState({})
    const request = useRef(0)
    const [days, setDays] = useState('14')
    const [chartMode, setChartMode] = useState('bar')
    const [data, setData] = useState(null)
    const [error, setError] = useState(null)

    const load = useCallback(async (windowDays) => {
      const id = ++request.current
      setError(null)
      try {
        const result = await lumi.getDataProvider().custom({
          url: 'system/dashboard',
          method: 'GET',
          query: { days: Number(windowDays) || 14 },
        })
        if (request.current === id)
          setData(result?.data ?? null)
      }
      catch (err) {
        if (request.current !== id) return
        setError(err instanceof Error ? err.message : t('system.dashboard.loadFailed', 'Failed to load dashboard'))
      }
    }, [lumi, t])

    useEffect(() => {
      void load(days)
      return () => { request.current++ }
    }, [days, load])

    useEffect(() => {
      const onMutated = () => { void load(days) }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [days, load])

    const agentStateRef = useRef(null)
    agentStateRef.current = { days: data?.days ?? Number(days), data }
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

    const dayNumber = data?.days ?? Number(days)

    const periodOptions = useMemo(() => [
      { value: '7', label: t('system.dashboard.range.7', '7d') },
      { value: '14', label: t('system.dashboard.range.14', '14d') },
      { value: '30', label: t('system.dashboard.range.30', '30d') },
    ], [t])

    const chartModeOptions = useMemo(() => [
      ['line', 'chart-line', t('system.dashboard.chart.line', 'Line')],
      ['bar', 'bar-chart', t('system.dashboard.chart.bar', 'Bar')],
      ['matrix', 'grid-view', t('system.dashboard.chart.matrix', 'Matrix')],
    ].map(([value, icon, label]) => ({
      value,
      label: h('span', { title: label }, h(ui.LumiIcon, { name: icon, size: 16, label, fallback: label })),
    })), [t])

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
          logins: Number(pt.logins) || 0,
          ...(pt.tone ? { tone: pt.tone } : {}),
          ...(note ? { note } : {}),
        }
      })
    }, [data, translate])

    const breakdownItems = useMemo(() => {
      return (data?.breakdown ?? []).map(item => ({
        key: item.key,
        label: translate(item.labelKey || `system.dashboard.breakdown.${item.key}`, undefined, item.label || item.key),
        value: Number(item.value) || 0,
        ...(item.other ? { other: true } : {}),
      }))
    }, [data, translate])

    const activityItems = useMemo(() => {
      const today = new Date(data?.system?.serverTime || Date.now())
      const clock = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
      const date = new Intl.DateTimeFormat(locale, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
      return (data?.activity ?? []).map(item => {
        const stamp = new Date(item.timestamp)
        const action = item.kind === 'login'
          ? item.success ? t('system.dashboard.activity.signedIn', 'signed in') : t('system.dashboard.activity.signInAttempt', 'tried to sign in')
          : item.success && item.action === 'system.file.download' ? t('system.dashboard.activity.downloaded', 'downloaded a file')
            : item.success && item.action === 'system.file.upload' ? t('system.dashboard.activity.uploaded', 'uploaded a file')
              : t(item.action || 'system.log.kind.operation', t('system.log.kind.operation', 'Operation'))
        return {
          key: item.key, action, avatar: item.avatar,
          actor: item.titleParams?.actor || t('system.dashboard.activity.system', 'System'),
          dateTime: item.timestamp,
          timestamp: Number.isNaN(stamp.getTime()) ? '' : (stamp.toDateString() === today.toDateString() ? clock : date).format(stamp),
          status: item.success
            ? { label: t('system.status.succeeded', 'Success'), tone: 'success' }
            : { label: t('system.status.failed', 'Failed'), tone: 'danger' },
        }
      })
    }, [data, t, locale])

    const alerts = (data?.alerts ?? []).filter(alert => !(alert.key in dismissed) || dismissed[alert.key] !== alert.params?.count)
    const widgets = data?.widgets ?? []
    const shortcuts = data?.shortcuts ?? []
    const ops = data?.ops ?? {}
    const summary = data?.trendSummary ?? {}
    const sys = data?.system ?? {}

    const series = useMemo(() => [
      { key: 'value', name: t('system.dashboard.chart.operations', 'Admin actions'), total: summary.total },
      { key: 'logins', name: t('system.dashboard.chart.logins', 'Successful sign-ins'), total: summary.logins },
    ], [t, summary.total, summary.logins])
    const chartPoints = useMemo(() => trendPoints.flatMap(point => series.map(({ key, name }) => ({
      label: point.label, series: name, value: point[key],
    }))), [trendPoints, series])

    const periodSelector = h(admin.LumiSegmented, {
      options: periodOptions,
      value: String(dayNumber),
      ariaLabel: t('system.dashboard.range.label', 'Time window'),
      onChange: next => setDays(String(next)),
    })

    const pageStyle = h('style', { href: 'aula-dashboard', precedence: 'default' }, STYLE)

    const now = new Date(sys.serverTime || Date.now())
    const hour = now.getHours()
    const name = identity?.name || identity?.username
    const greeting = !name ? t('system.dashboard.title', 'Dashboard')
      : hour < 12 ? translate('system.dashboard.morning', { name }, `Good morning, ${name}`)
        : hour < 18 ? translate('system.dashboard.afternoon', { name }, `Good afternoon, ${name}`)
          : translate('system.dashboard.evening', { name }, `Good evening, ${name}`)
    const time = now.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })
    const pageProps = { className: 'lumi-dashboard-page aula-dashboard', ariaLabel: t('system.dashboard.title', 'Dashboard') }
    const hero = h('div', { className: 'aula-dashboard__hero' },
      h(admin.LumiPageHeader, {
        title: greeting,
        description: h('span', null,
          sys.serverTime && !error ? h('span', { className: 'aula-dashboard__updated' }, translate('system.dashboard.updated', { time }, `Updated at ${time}`)) : null,
          now.toLocaleDateString(locale, { month: 'long', day: 'numeric', weekday: 'long' }),
        ),
        actions: periodSelector,
      }),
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
    )

    if (!error && !data)
      return h(admin.LumiPage, pageProps, pageStyle, hero, h(admin.LumiLoadingState))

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

    const paired = data.canReadLogs && widgets.length >= 2 && widgets.slice(0, 2).every(widget => widget.span !== 'full')
    const firstWidgets = paired ? widgets.slice(0, 2) : []
    const remaining = widgets.slice(firstWidgets.length)

    return h(admin.LumiPage, pageProps,
      pageStyle,
      h('div', { className: 'lumi-dashboard-body' },
        hero,
        error ? h(ui.LumiAlert, { tone: 'danger', title: error }) : null,
        alerts.map(alert => h(ui.LumiAlert, {
          key: alert.key,
          tone: alert.tone || 'warning',
          closable: true,
          onClose: () => setDismissed(prev => ({ ...prev, [alert.key]: alert.params?.count })),
          title: h('span', { className: 'aula-dashboard__alert' },
            translate(alert.descriptionKey || alert.titleKey, alert.params, alert.titleKey),
            alert.href ? h(ui.LumiButton, {
              appearance: 'ghost', icon: 'arrow-right-01', iconPosition: 'right',
              label: translate(alert.actionKey, undefined, t('system.dashboard.viewDetails', 'View')),
              onClick: () => go(alert.href),
            }) : null,
          ),
        })),

        h('div', { className: 'aula-dashboard__primary' },
          h(admin.LumiDashboardCard, {
            title: t('system.dashboard.trend', 'Activity trend'),
            action: h(admin.LumiSegmented, {
              options: chartModeOptions,
              value: chartMode,
              ariaLabel: t('system.dashboard.chart.mode', 'Chart view'),
              onChange: next => setChartMode(String(next)),
            }),
          },
            h('div', { className: 'aula-dashboard__legend' },
              series.slice(0, chartMode === 'matrix' ? 1 : 2).map(item => h('span', { key: item.key }, item.name, h('b', null, item.total ?? 0))),
            ),
            chartMode === 'matrix'
              ? h(admin.LumiMatrixChart, {
                  points: trendPoints,
                  ariaLabel: t('system.dashboard.trend', 'Activity trend'),
                  rows: 10,
                  labelEvery: dayNumber <= 7 ? 1 : dayNumber <= 14 ? 2 : 5,
                })
              : h(ui.LumiChart, {
                  type: chartMode === 'line' ? 'line' : 'column',
                  points: chartPoints, locale, showLegend: false, height: 'auto',
                  ariaLabel: t('system.dashboard.trend', 'Activity trend'),
                }),
          ),

          h(admin.LumiDashboardCard, {
            title: t('system.dashboard.breakdown.title', 'Activity breakdown'),
            action: data?.canReadLogs ? h(ui.LumiButton, {
              appearance: 'ghost', shape: 'square', icon: 'arrow-up-right-01',
              label: t('system.dashboard.viewLogs', 'View logs'), onClick: () => go('/system/logs'),
            }) : undefined,
          },
            breakdownItems.length > 0
              ? h(ui.LumiChart, {
                  type: 'donut', points: breakdownItems, locale, height: 156,
                  ariaLabel: t('system.dashboard.breakdown.title', 'Activity breakdown'),
                })
              : h('div', { className: 'aula-dashboard__empty-wrap' },
                  h(ui.LumiEmpty, {
                    size: 'sm',
                    title: t('system.dashboard.breakdown.empty', 'No recorded activity in this window'),
                  })),
          ),
        ),

        h('div', { className: 'aula-dashboard__lower' },
          shortcuts.length > 0 && h(Shortcuts, { items: shortcuts, go }),
          data.canReadLogs && h(admin.LumiDashboardCard, {
            className: 'aula-dashboard__feed' + (paired ? '' : ' aula-dashboard__feed--wide'),
            title: t('system.dashboard.activity', 'Recent activity'),
            action: h(ui.LumiButton, {
              appearance: 'ghost', className: 'aula-dashboard__sub', size: 'sm',
              label: t('system.dashboard.viewLogs', 'View logs'),
              icon: 'arrow-right-01', iconPosition: 'right', onClick: () => go('/system/logs'),
            }),
          }, h(ui.LumiActivityFeed, {
            items: activityItems, ariaLabel: t('system.dashboard.activity', 'Recent activity'),
            empty: t('system.dashboard.activityEmpty', 'No recent activity'),
          })),
          firstWidgets.map(widget => h(Widget, { key: widget.id, widget, go })),
          remaining.length > 0 && h('div', { className: 'lumi-dashboard-content', 'data-span': 'full' },
            remaining.map(widget => h(Widget, { key: widget.id, widget, go }))),
          h(Runtime, { sys, ops, days: dayNumber, go, stale: Boolean(error) }),
        ),
      ),
    )
  }
}
