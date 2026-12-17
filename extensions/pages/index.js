// Extension Center: installed process plugins, module market, and (when AI is
// loaded) pure-text Skill market and remote HTTP/SSE MCP market.
const STYLE = `
.ext-hub__notice{display:flex;align-items:center;gap:var(--lumi-space-3)}
.ext-hub__notice>:first-child{flex:1;min-width:0}
.ext-hub__toolbar{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap}
.ext-hub__actions{display:flex;align-items:center;gap:var(--lumi-space-2)}
.ext-hub__search{width:min(15rem,100%)}
.ext-hub__mark{flex:none;display:grid;place-items:center;width:2.5rem;height:2.5rem;border-radius:var(--lumi-radius-panel);background:var(--lumi-surface-subtle);color:var(--foreground);font-weight:var(--lumi-font-weight-semibold);font-size:var(--lumi-fs-section);text-transform:uppercase}
.ext-hub__mark[data-size=sm]{width:var(--lumi-control-md);height:var(--lumi-control-md);border-radius:var(--lumi-radius-control);font-size:var(--lumi-fs-label)}
.ext-hub__mark[data-size=lg]{width:3.5rem;height:3.5rem;border-radius:var(--lumi-radius-xl);font-size:var(--lumi-fs-page)}
.ext-hub__name{font-weight:var(--lumi-font-weight-semibold);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.ext-hub__version{flex:none;color:var(--muted-foreground);font-family:var(--lumi-font-mono);font-size:var(--lumi-fs-caption);font-weight:var(--lumi-font-weight-normal)}
.ext-hub__desc{margin:0;color:var(--muted-foreground);font-size:var(--lumi-fs-body)}
.ext-hub__dot{display:inline-flex;align-items:center;gap:var(--lumi-space-2);white-space:nowrap;color:var(--muted-foreground);font-size:var(--lumi-fs-body)}
.ext-hub__dot::before{content:"";width:var(--lumi-space-2);height:var(--lumi-space-2);border-radius:var(--lumi-radius-full);background:var(--ext-dot,currentColor)}
.ext-hub__dot[data-tone=success]{--ext-dot:var(--lumi-success)}
.ext-hub__dot[data-tone=warning]{--ext-dot:var(--lumi-warning)}
.ext-hub__dot[data-tone=danger]{--ext-dot:var(--lumi-danger)}

.ext-hub__split{display:grid;grid-template-columns:var(--lumi-layout-aside) minmax(0,1fr);gap:var(--lumi-space-4);align-items:start}
@media (max-width:860px){.ext-hub__split{grid-template-columns:1fr}}
.ext-hub__side,.ext-hub__detail{border:1px solid var(--lumi-card-border,var(--border));border-radius:var(--lumi-radius-panel);background:var(--card)}
.ext-hub__side{display:grid;gap:2px;padding:var(--lumi-space-2)}
.ext-hub__side .ext-hub__search{width:auto;margin:var(--lumi-space-1) var(--lumi-space-1) var(--lumi-space-2)}
.ext-hub__item{display:flex;align-items:center;gap:var(--lumi-space-3);width:100%;padding:var(--lumi-space-2) var(--lumi-space-3);border:0;border-radius:var(--lumi-radius-control);background:transparent;color:inherit;font:inherit;text-align:start;cursor:pointer}
.ext-hub__item:hover{background:var(--lumi-hover-bg)}
.ext-hub__item[aria-current=true]{background:var(--lumi-surface-subtle);box-shadow:inset 0 0 0 1px var(--border)}
.ext-hub__item-body{display:grid;flex:1;min-width:0}
.ext-hub__item-title{display:flex;align-items:center;gap:var(--lumi-space-2);min-width:0}
.ext-hub__flag{flex:none;width:var(--lumi-space-2);height:var(--lumi-space-2);border-radius:var(--lumi-radius-full);background:var(--lumi-warning)}
.ext-hub__empty{padding:var(--lumi-space-4);color:var(--muted-foreground);text-align:center}

.ext-hub__detail{overflow:hidden}
.ext-hub__hero{display:flex;align-items:center;gap:var(--lumi-space-4);padding:var(--lumi-space-6)}
.ext-hub__hero-body{display:grid;gap:var(--lumi-space-1);flex:1;min-width:0}
.ext-hub__toggle{flex:none;display:flex;align-items:center}
.ext-hub__hero-title{display:flex;align-items:center;gap:var(--lumi-space-2);min-width:0;font-size:var(--lumi-fs-section)}
.ext-hub__section{display:grid;gap:var(--lumi-space-3);padding:var(--lumi-space-5) var(--lumi-space-6);border-top:1px solid var(--border)}
.ext-hub__section h4{margin:0;font-size:var(--lumi-fs-body);font-weight:var(--lumi-font-weight-semibold)}
.ext-hub__facts{display:grid;grid-template-columns:repeat(auto-fit,minmax(9.5rem,1fr));gap:var(--lumi-space-3) var(--lumi-space-6);margin:0}
.ext-hub__facts>div{display:grid;gap:2px}
.ext-hub__facts dt{color:var(--muted-foreground)}
.ext-hub__facts dd{margin:0;font-weight:var(--lumi-font-weight-medium)}
.ext-hub__zone{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap}

.ext-hub__filters{display:flex;gap:var(--lumi-space-2);flex-wrap:wrap}
.ext-hub__filter{display:inline-flex;align-items:center;gap:var(--lumi-space-2);height:var(--lumi-control-sm);padding:0 var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-full);background:var(--card);color:var(--muted-foreground);font:inherit;cursor:pointer}
.ext-hub__filter:hover{color:var(--foreground)}
.ext-hub__filter[aria-pressed=true]{background:var(--foreground);border-color:var(--foreground);color:var(--background)}
.ext-hub__group{display:flex;align-items:baseline;gap:var(--lumi-space-2);margin-bottom:calc(-1 * var(--lumi-space-2))}
.ext-hub__group h3{margin:0;font-size:var(--lumi-fs-body);font-weight:var(--lumi-font-weight-semibold)}
.ext-hub__group span{color:var(--muted-foreground)}
.ext-hub__grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(18rem,1fr));gap:var(--lumi-space-4)}
.ext-hub__card{display:flex;flex-direction:column;gap:var(--lumi-space-3);min-width:0;padding:var(--lumi-space-5);border:1px solid var(--lumi-card-border,var(--border));border-radius:var(--lumi-radius-panel);background:var(--card);cursor:pointer;transition:border-color .15s,transform .15s}
.ext-hub__card:hover{border-color:color-mix(in oklab,var(--foreground) 18%,var(--border));transform:translateY(-1px)}
.ext-hub__card-head{display:flex;align-items:flex-start;gap:var(--lumi-space-3)}
.ext-hub__card-body{display:grid;gap:var(--lumi-space-1);flex:1;min-width:0}
.ext-hub__card-title{display:flex;align-items:center;gap:var(--lumi-space-2);min-width:0}
.ext-hub__card .ext-hub__desc{display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;min-height:2.8em}
.ext-hub__card-foot{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2);min-height:var(--lumi-control-sm);margin-top:auto;padding-top:var(--lumi-space-3);border-top:1px solid var(--border)}
.ext-hub__state{display:inline-flex;align-items:center;gap:var(--lumi-space-2);color:var(--muted-foreground);font-size:var(--lumi-fs-caption)}
.ext-hub__state[data-tone=success]{color:var(--lumi-text-success)}
.ext-hub__state svg{width:1em;height:1em}
.ext-hub__command{display:flex;align-items:center;gap:var(--lumi-space-2);padding:var(--lumi-space-1) var(--lumi-space-1) var(--lumi-space-1) var(--lumi-space-3);border-radius:var(--lumi-radius-control);background:var(--lumi-surface-subtle);box-shadow:inset 0 0 0 1px var(--border);font-family:var(--lumi-font-mono);font-size:var(--lumi-code-font-size)}
.ext-hub__command code{flex:1;min-width:0;overflow-x:auto;white-space:nowrap}
.ext-hub__command code::before{content:"$ ";color:var(--muted-foreground)}
.ext-hub__drawer{display:grid;gap:var(--lumi-space-4)}
`

// Compare numeric identifiers as strings so large version components stay exact.
export function newer(next, current) {
  const parse = (value) => {
    const match = /^v?(0|[1-9]\d*)(?:\.(0|[1-9]\d*))?(?:\.(0|[1-9]\d*))?(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$/.exec(value)
    return match && [match[1], match[2] || '0', match[3] || '0', ...(match[4]?.split('.') || [])]
  }
  const a = parse(next)
  const b = parse(current)
  if (!a || !b) return false
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    if (a[i] === b[i]) continue
    const numericA = /^\d+$/.test(a[i])
    const numericB = /^\d+$/.test(b[i])
    if (numericA !== numericB) return numericB
    if (numericA && a[i].length !== b[i].length) return a[i].length > b[i].length
    return a[i] > b[i]
  }
  // A release beats any prerelease. Otherwise a longer equal prefix wins.
  if (a.length === 3 || b.length === 3) return a.length < b.length
  return a.length > b.length
}

const CHECK = 'M5 12l5 5 9-10'
const version = v => (v ? 'v' + String(v).replace(/^v/, '') : '')

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function ExtensionCenter() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const go = runtime.lumi.useGo ? runtime.lumi.useGo() : null
    const { t } = ui.useUiText()

    const [view, setView] = useState('installed')
    const [caps, setCaps] = useState({ has_plugins: true, plugins_supported: true, has_skills: false, has_mcp: false })
    const [plugins, setPlugins] = useState([])
    const [modules, setModules] = useState([])
    const [skills, setSkills] = useState([])
    const [mcpList, setMCPList] = useState([])
    const [sourceErrors, setSourceErrors] = useState([])
    const [loading, setLoading] = useState(true)
    const [busy, setBusy] = useState('')
    const [error, setError] = useState('')
    const [changed, setChanged] = useState(false)
    const [copied, setCopied] = useState('')
    const [selected, setSelected] = useState('')
    const [query, setQuery] = useState('')
    const [filter, setFilter] = useState('all')
    const [openedModule, setOpenedModule] = useState('')
    const [connectingMCP, setConnectingMCP] = useState(null)
    const [mcpAuth, setMCPAuth] = useState('')
    const fileInput = useRef(null)

    const load = useCallback(async signal => {
      const provider = lumi.getDataProvider()
      const capRes = await provider.custom({ url: 'extensions/capabilities', method: 'GET', signal })
      const c = capRes.data || { has_plugins: true, plugins_supported: true, has_skills: false, has_mcp: false }
      setCaps(c)

      const tasks = [
        provider.custom({ url: 'extensions/plugins', method: 'GET', signal }),
        provider.custom({ url: 'extensions/market/modules', method: 'GET', signal }),
        c.has_skills ? provider.custom({ url: 'extensions/market/skills', method: 'GET', signal }) : Promise.resolve(null),
        c.has_mcp ? provider.custom({ url: 'extensions/market/mcp', method: 'GET', signal }) : Promise.resolve(null),
      ]
      const [instRes, modRes, skillRes, mcpRes] = await Promise.all(tasks)
      setPlugins(instRes?.data ?? [])
      setModules(modRes?.data ?? [])
      setSkills(skillRes?.data ?? [])
      setMCPList(mcpRes?.data ?? [])
      const errs = [
        ...(modRes?.raw?.meta?.source_errors || []),
        ...(skillRes?.raw?.meta?.source_errors || []),
        ...(mcpRes?.raw?.meta?.source_errors || []),
      ]
      setSourceErrors(errs)
    }, [lumi])

    useEffect(() => {
      const controller = new AbortController()
      load(controller.signal)
        .catch(err => { if (!controller.signal.aborted) setError(err.message) })
        .finally(() => { if (!controller.signal.aborted) setLoading(false) })
      return () => controller.abort()
    }, [load])

    async function run(key, action) {
      if (busy) return
      setBusy(key)
      setError('')
      try {
        const res = await action(lumi.getDataProvider())
        if (res?.data?.reload) setChanged(true)
        await load()
        return res
      }
      catch (err) {
        setError(err.message || 'Request failed')
      }
      finally {
        setBusy('')
      }
    }

    function upload(event) {
      const file = event.target.files?.[0]
      event.target.value = ''
      if (!file) return
      const body = new FormData()
      body.append('file', file)
      setView('installed')
      void run('upload', p => p.custom({ url: 'extensions/plugins/install', method: 'POST', payload: body }))
    }

    function copy(text) {
      navigator.clipboard?.writeText(text).then(() => {
        setCopied(text)
        setTimeout(() => setCopied(cur => (cur === text ? '' : cur)), 1500)
      }).catch(() => {})
    }

    const entries = useMemo(() => new Map(modules.map(item => [item.name, item])), [modules])
    const installedById = useMemo(() => new Map(plugins.map(item => [item.id, item])), [plugins])

    function upgradeFor(plugin) {
      const entry = entries.get(plugin.id)
      return entry?.plugin_available && newer(entry.version, plugin.version) ? entry.version : ''
    }

    function mark(name, size) {
      return h('span', { className: 'ext-hub__mark bg-subtle text-foreground', 'data-size': size, 'aria-hidden': true }, String(name || '?').replace(/^.*\//, '').slice(0, 1))
    }

    function stateInfo(item) {
      if (item.last_error) return { tone: 'danger', label: t('extensions.failed', 'Error') }
      if (!item.enabled) return { tone: 'neutral', label: t('extensions.disabled', 'Disabled') }
      if (item.running) return { tone: 'success', label: t('extensions.running', 'Running') }
      return { tone: 'warning', label: t('extensions.stopped', 'Stopped') }
    }

    function dot(item) {
      const cur = stateInfo(item)
      return h('span', { className: 'ext-hub__dot', 'data-tone': cur.tone }, cur.label)
    }

    function checkIcon() {
      return h('svg', { viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', strokeWidth: 2, strokeLinecap: 'round', strokeLinejoin: 'round', 'aria-hidden': true }, h('path', { d: CHECK }))
    }

    function installedBadge(label) {
      return h('span', { className: 'ext-hub__state', 'data-tone': 'success' }, checkIcon(), label || t('extensions.installed', 'Installed'))
    }

    const searchBox = h(ui.LumiInput, {
      className: 'ext-hub__search',
      value: query,
      onChange: setQuery,
      clearable: true,
      size: 'sm',
      placeholder: t('extensions.search', 'Search'),
      ariaLabel: t('extensions.search', 'Search'),
    })

    const goSettings = () => {
      if (go) go({ to: '/system/settings' })
      else window.location.href = '/admin/system/settings'
    }

    const uploadButton = h(ui.LumiButton, {
      label: t('extensions.upload', 'Upload package'),
      icon: 'upload',
      appearance: 'solid',
      loading: busy === 'upload',
      disabled: Boolean(busy) || !caps.plugins_supported,
      onClick: () => fileInput.current?.click(),
    })

    const sourcesButton = h(ui.LumiButton, {
      label: t('extensions.manageSources', 'Sources'),
      icon: 'settings-01',
      appearance: 'outline',
      onClick: goSettings,
    })

    // ---- Tab 1: Installed plugins ----
    function installedView() {
      if (!plugins.length) {
        return h(admin.LumiEmptyState, {
          kind: 'empty',
          surface: 'dashed',
          title: t('extensions.empty', 'No plugins installed'),
          reason: t('extensions.emptyHint', 'Upload a signed package or install from the market'),
          nextStep: '',
        })
      }
      const needle = query.trim().toLowerCase()
      const shown = needle ? plugins.filter(item => item.id.toLowerCase().includes(needle)) : plugins
      const current = installedById.get(selected) ?? plugins[0]
      const entry = entries.get(current.id)
      const next = upgradeFor(current)
      return h('div', { className: 'ext-hub__split' },
        h('nav', { className: 'ext-hub__side' },
          searchBox,
          shown.length
            ? shown.map(item => h('button', {
                key: item.id,
                type: 'button',
                className: 'ext-hub__item',
                'aria-current': item.id === current.id,
                onClick: () => setSelected(item.id),
              },
              mark(item.id, 'sm'),
              h('span', { className: 'ext-hub__item-body' },
                h('span', { className: 'ext-hub__item-title' },
                  h('span', { className: 'ext-hub__name' }, item.id),
                  h('span', { className: 'ext-hub__version' }, version(item.version)),
                  upgradeFor(item) ? h('span', { className: 'ext-hub__flag' }) : null),
                dot(item))))
            : h('p', { className: 'ext-hub__empty' }, t('extensions.noMatches', 'No matches'))),
        h('section', { className: 'ext-hub__detail' },
          h('div', { className: 'ext-hub__hero' },
            mark(current.id, 'lg'),
            h('div', { className: 'ext-hub__hero-body' },
              h('div', { className: 'ext-hub__hero-title' },
                h('span', { className: 'ext-hub__name' }, current.id),
                h('span', { className: 'ext-hub__version' }, version(current.version))),
              entry?.description ? h('p', { className: 'ext-hub__desc' }, entry.description) : null),
            h('div', { className: 'ext-hub__toggle' }, h(ui.LumiSwitch, {
              label: current.enabled ? t('extensions.enabled', 'Enabled') : t('extensions.disabled', 'Disabled'),
              value: Boolean(current.enabled),
              disabled: Boolean(busy) || !caps.plugins_supported,
              onChange: () => run(current.id + ':toggle', p => p.custom({ url: 'extensions/plugins/' + encodeURIComponent(current.id) + (current.enabled ? '/disable' : '/enable'), method: 'POST' })),
            }))),
          current.last_error ? h('div', { className: 'ext-hub__section' }, h(ui.LumiAlert, { tone: 'danger', title: t('extensions.failedTitle', 'Failed to start'), message: current.last_error })) : null,
          h('div', { className: 'ext-hub__section' },
            h('dl', { className: 'ext-hub__facts' },
              h('div', null, h('dt', null, t('extensions.status', 'Status')), h('dd', null, dot(current))),
              h('div', null, h('dt', null, t('extensions.version', 'Version')), h('dd', null, version(current.version))),
              h('div', null, h('dt', null, t('extensions.latest', 'Latest')),
                h('dd', null, entry?.plugin_available ? (next ? version(next) : t('extensions.upToDate', 'Up to date')) : '—')))),
          h('div', { className: 'ext-hub__section' },
            h('div', { className: 'ext-hub__zone' },
              h('div', null,
                h('h4', null, t('extensions.uninstall', 'Uninstall')),
                h('p', { className: 'ext-hub__desc' }, t('extensions.removeConfirm', 'Business tables are kept and restored on reinstall'))),
              h(ui.LumiPopconfirm, {
                label: t('extensions.uninstall', 'Uninstall'),
                appearance: 'outline',
                size: 'sm',
                tone: 'danger',
                title: t('extensions.removeTitle', 'Uninstall {name}?', { name: current.id }),
                description: t('extensions.removeConfirm', 'Business tables are kept and restored on reinstall'),
                confirmText: t('extensions.uninstall', 'Uninstall'),
                disabled: Boolean(busy),
                onConfirm: () => run(current.id + ':remove', p => p.custom({ url: 'extensions/plugins/' + encodeURIComponent(current.id), method: 'DELETE' })),
              })))))
    }

    // ---- Tab 2: Module & plugin market ----
    const command = item => 'aula module add ' + item.name

    function copyButton(item, size) {
      const cmd = command(item)
      const done = copied === cmd
      return h(ui.LumiButton, {
        label: done ? t('extensions.copied', 'Copied') : t('extensions.command', 'Command'),
        icon: done ? 'check' : 'copy-01',
        appearance: 'outline',
        size,
        onClick: () => copy(cmd),
      })
    }

    function modulesView() {
      if (!modules.length) {
        return h(admin.LumiEmptyState, {
          kind: 'empty',
          surface: 'dashed',
          title: t('extensions.marketEmpty', 'No items available'),
          reason: t('extensions.marketEmptyHint', 'Add software sources in System Settings → Extension sources'),
          nextStep: '',
        })
      }
      const needle = query.trim().toLowerCase()
      const shown = modules.filter(item =>
        (filter === 'all' || (filter === 'plugins' && item.plugin_available) || (filter === 'modules' && !item.plugin_available))
        && (!needle || item.name.toLowerCase().includes(needle) || String(item.description || '').toLowerCase().includes(needle)))
      const groups = [
        [t('extensions.groupPlugins', 'Plugins'), t('extensions.groupPluginsHint', 'One-click install'), shown.filter(i => i.plugin_available)],
        [t('extensions.groupModules', 'Source modules'), t('extensions.groupModulesHint', 'Add with a command, then rebuild'), shown.filter(i => !i.plugin_available)],
      ].filter(([, , items]) => items.length)

      return h(Fragment, null,
        h('div', { className: 'ext-hub__toolbar' },
          h('div', { className: 'ext-hub__filters' },
            [['all', t('extensions.filterAll', 'All')], ['plugins', t('extensions.filterPlugins', 'Plugins')], ['modules', t('extensions.filterModules', 'Modules')]].map(([val, label]) =>
              h('button', { key: val, type: 'button', className: 'ext-hub__filter', 'aria-pressed': filter === val, onClick: () => setFilter(val) }, label))),
          searchBox),
        groups.length
          ? groups.map(([title, hint, items]) => h(Fragment, { key: title },
              h('div', { className: 'ext-hub__group' }, h('h3', null, title), h('span', null, hint)),
              h('div', { className: 'ext-hub__grid' }, items.map(item => {
                const plugin = installedById.get(item.name)
                const canUpgrade = plugin && upgradeFor(plugin)
                let left = h('span', { className: 'ext-hub__state' }, item.source || '')
                let right = null
                if (item.plugin_available) {
                  if (canUpgrade) {
                    right = h(ui.LumiButton, {
                      label: t('extensions.upgrade', 'Upgrade'), icon: 'circle-arrow-up-01', appearance: 'outline', size: 'sm',
                      loading: busy === 'mod:' + item.name, disabled: Boolean(busy) || !caps.plugins_supported,
                      onClick: () => run('mod:' + item.name, p => p.custom({ url: 'extensions/market/modules/install', method: 'POST', payload: { name: item.name, version: item.version } })),
                    })
                  }
                  else if (plugin) left = installedBadge()
                  else {
                    right = h(ui.LumiButton, {
                      label: t('extensions.install', 'Install'), icon: 'download', appearance: 'brand', size: 'sm',
                      loading: busy === 'mod:' + item.name, disabled: Boolean(busy) || !caps.plugins_supported,
                      onClick: () => run('mod:' + item.name, p => p.custom({ url: 'extensions/market/modules/install', method: 'POST', payload: { name: item.name, version: item.version } })),
                    })
                  }
                }
                else if (item.included || plugin) left = installedBadge()
                else right = copyButton(item, 'sm')

                return h('article', { key: item.name, className: 'ext-hub__card', onClick: () => setOpenedModule(item.name) },
                  h('div', { className: 'ext-hub__card-head' },
                    mark(item.name),
                    h('div', { className: 'ext-hub__card-body' },
                      h('div', { className: 'ext-hub__card-title' },
                        h('span', { className: 'ext-hub__name' }, item.name),
                        h('span', { className: 'ext-hub__version' }, version(item.version))),
                      h('p', { className: 'ext-hub__desc' }, item.description || t('extensions.noDescription', 'No description')))),
                  h('div', { className: 'ext-hub__card-foot', onClick: e => e.stopPropagation() }, left, right))
              }))))
          : h(admin.LumiEmptyState, { kind: 'empty', surface: 'dashed', title: t('extensions.noMatches', 'No matches'), reason: '', nextStep: '' }))
    }

    // ---- Tab 3: Skill market (pure-text) ----
    async function installSkill(item) {
      const res = await run('skill:' + item.slug, p => p.custom({
        url: 'extensions/market/skills/install',
        method: 'POST',
        payload: { slug: item.slug, url: item.url, overwrite: Boolean(item.installed) },
      }))
      if (res?.data) {
        const skipped = res.data.skipped_scripts || []
        const baseMsg = res.data.updated ? t('extensions.skillUpdated', 'Skill updated') : t('extensions.skillInstalled', 'Skill installed')
        toast.open({
          tone: skipped.length ? 'warning' : 'success',
          message: skipped.length ? `${baseMsg} (${t('extensions.skillSkippedScripts', 'Skipped scripts: {files}', { files: skipped.join(', ') })})` : baseMsg,
        })
      }
    }

    function skillsView() {
      if (!skills.length) {
        return h(admin.LumiEmptyState, {
          kind: 'empty',
          surface: 'dashed',
          title: t('extensions.skillsEmpty', 'No skill sources configured'),
          reason: t('extensions.skillsEmptyHint', 'Add a JSON skill index or GitHub repo in Extension sources'),
          nextStep: '',
        })
      }
      const needle = query.trim().toLowerCase()
      const shown = needle
        ? skills.filter(item => item.name.toLowerCase().includes(needle) || item.slug.toLowerCase().includes(needle) || String(item.description || '').toLowerCase().includes(needle))
        : skills
      return h(Fragment, null,
        h('div', { className: 'ext-hub__toolbar' }, h('span'), searchBox),
        shown.length
          ? h('div', { className: 'ext-hub__grid' }, shown.map(item => h('article', { key: item.slug, className: 'ext-hub__card' },
              h('div', { className: 'ext-hub__card-head' },
                mark(item.slug),
                h('div', { className: 'ext-hub__card-body' },
                  h('div', { className: 'ext-hub__card-title' },
                    h('span', { className: 'ext-hub__name' }, item.name),
                    item.version ? h('span', { className: 'ext-hub__version' }, version(item.version)) : null),
                  h('p', { className: 'ext-hub__desc' }, item.description || t('extensions.noDescription', 'No description')))),
              h('div', { className: 'ext-hub__card-foot' },
                item.installed ? installedBadge() : h('span', { className: 'ext-hub__state' }, item.source || ''),
                h(ui.LumiButton, {
                  label: item.installed ? t('extensions.update', 'Update') : t('extensions.install', 'Install'),
                  icon: item.installed ? 'refresh' : 'download',
                  appearance: item.installed ? 'outline' : 'brand',
                  size: 'sm',
                  loading: busy === 'skill:' + item.slug,
                  disabled: Boolean(busy),
                  onClick: () => void installSkill(item),
                })))))
          : h(admin.LumiEmptyState, { kind: 'empty', surface: 'dashed', title: t('extensions.noMatches', 'No matches'), reason: '', nextStep: '' }))
    }

    // ---- Tab 4: MCP market (remote HTTP/SSE) ----
    async function confirmConnectMCP() {
      if (!connectingMCP) return
      const headers = {}
      if (mcpAuth.trim()) headers.Authorization = mcpAuth.trim()
      const res = await run('mcp:' + connectingMCP.endpoint, p => p.custom({
        url: 'extensions/market/mcp/install',
        method: 'POST',
        payload: {
          name: connectingMCP.name,
          transport: connectingMCP.transport || 'streamable_http',
          endpoint: connectingMCP.endpoint,
          headers,
        },
      }))
      if (res?.data) {
        const syncErr = res.data.sync_error
        toast.open({
          tone: syncErr ? 'warning' : 'success',
          message: syncErr ? `${t('extensions.mcpConnected', 'MCP server connected')} (${syncErr})` : t('extensions.mcpConnected', 'MCP server connected'),
        })
        setConnectingMCP(null)
        setMCPAuth('')
      }
    }

    function mcpView() {
      if (!mcpList.length) {
        return h(admin.LumiEmptyState, {
          kind: 'empty',
          surface: 'dashed',
          title: t('extensions.mcpEmpty', 'No MCP sources configured'),
          reason: t('extensions.mcpEmptyHint', 'Add a remote HTTP/SSE MCP index in Extension sources'),
          nextStep: '',
        })
      }
      const needle = query.trim().toLowerCase()
      const shown = needle
        ? mcpList.filter(item => item.name.toLowerCase().includes(needle) || String(item.description || '').toLowerCase().includes(needle))
        : mcpList
      return h(Fragment, null,
        h('div', { className: 'ext-hub__toolbar' }, h('span'), searchBox),
        shown.length
          ? h('div', { className: 'ext-hub__grid' }, shown.map(item => h('article', { key: item.endpoint, className: 'ext-hub__card' },
              h('div', { className: 'ext-hub__card-head' },
                mark(item.name),
                h('div', { className: 'ext-hub__card-body' },
                  h('div', { className: 'ext-hub__card-title' },
                    h('span', { className: 'ext-hub__name' }, item.name),
                    h(ui.LumiBadge, { label: item.transport === 'sse' ? 'SSE' : 'HTTP', tone: 'neutral', appearance: 'soft' })),
                  h('p', { className: 'ext-hub__desc' }, item.description || item.endpoint))),
              h('div', { className: 'ext-hub__card-foot' },
                item.installed ? installedBadge(t('extensions.connected', 'Connected')) : h('span', { className: 'ext-hub__state' }, item.source || ''),
                h(ui.LumiButton, {
                  label: item.installed ? t('extensions.update', 'Update') : t('extensions.connect', 'Connect'),
                  icon: 'link-01',
                  appearance: item.installed ? 'outline' : 'brand',
                  size: 'sm',
                  disabled: Boolean(busy),
                  onClick: () => { setConnectingMCP(item); setMCPAuth('') },
                })))))
          : h(admin.LumiEmptyState, { kind: 'empty', surface: 'dashed', title: t('extensions.noMatches', 'No matches'), reason: '', nextStep: '' }))
    }

    const tabs = [
      { value: 'installed', label: t('extensions.tab.installed', 'Installed') },
      { value: 'modules', label: t('extensions.tab.modules', 'Modules') },
      ...(caps.has_skills ? [{ value: 'skills', label: t('extensions.tab.skills', 'Skills') }] : []),
      ...(caps.has_mcp ? [{ value: 'mcp', label: t('extensions.tab.mcp', 'MCP') }] : []),
    ]

    const moduleItem = entries.get(openedModule)
    const content = loading
      ? h(admin.LumiLoadingState, null)
      : view === 'installed' ? installedView()
      : view === 'modules' ? modulesView()
      : view === 'skills' ? skillsView()
      : mcpView()

    return h(admin.LumiPage, { stack: true, ariaLabel: t('extensions.title', 'Extension Center') },
      h('style', { href: 'aula-extensions', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, {
        title: t('extensions.title', 'Extension Center'),
        description: t('extensions.description', 'Manage process plugins, source modules, AI skills, and remote MCP servers'),
        actions: h('div', { className: 'ext-hub__actions' }, sourcesButton, uploadButton),
      }),
      h('input', { ref: fileInput, type: 'file', accept: '.tar.gz,.tgz', hidden: true, onChange: upload }),
      !caps.plugins_supported && view === 'installed'
        ? h(ui.LumiAlert, { tone: 'warning', title: t('extensions.unsupportedTitle', 'Plugins unavailable'), message: t('extensions.database', 'Process plugins need MySQL or PostgreSQL') })
        : null,
      error ? h(ui.LumiAlert, { tone: 'danger', title: t('extensions.errorTitle', 'Action failed'), message: error }) : null,
      sourceErrors.length
        ? h(ui.LumiAlert, { tone: 'warning', title: t('extensions.sourceErrors', 'Some sources failed to load'), message: sourceErrors.map(e => e.source + ': ' + e.error).join('; ') })
        : null,
      changed
        ? h('div', { className: 'ext-hub__notice' },
            h(ui.LumiAlert, { tone: 'info', message: t('extensions.refreshHint', 'Reload to update menus and extensions') }),
            h(ui.LumiButton, { label: t('extensions.reload', 'Reload'), icon: 'refresh', appearance: 'outline', onClick: () => window.location.reload() }))
        : null,
      h('div', { className: 'ext-hub__toolbar' }, h(admin.LumiSegmented, {
        ariaLabel: t('extensions.title', 'Extension Center'),
        value: view,
        onChange: next => { setView(next); setQuery('') },
        options: tabs,
      })),
      content,
      h(ui.LumiDrawer, {
        id: 'extensions-detail',
        open: Boolean(moduleItem),
        onOpenChange: open => { if (!open) setOpenedModule('') },
        title: moduleItem ? moduleItem.name + ' ' + version(moduleItem.version) : '',
        size: 'sm',
      },
      moduleItem
        ? h('div', { className: 'ext-hub__drawer' },
            h('p', { className: 'ext-hub__desc' }, moduleItem.description || t('extensions.noDescription', 'No description')),
            moduleItem.plugin_available
              ? h('p', { className: 'ext-hub__desc' }, t('extensions.installHint', 'The server downloads and verifies the package; no rebuild needed'))
              : h(Fragment, null,
                  h('div', { className: 'ext-hub__command' }, h('code', null, command(moduleItem)), copyButton(moduleItem, 'sm')),
                  h('p', { className: 'ext-hub__desc' }, t('extensions.moduleHint', 'Run in the project root, then rebuild and restart'))))
        : null),
      h(ui.LumiDialog, {
        open: Boolean(connectingMCP),
        onOpenChange: open => { if (!open && !busy) setConnectingMCP(null) },
        size: 'sm',
        title: connectingMCP ? connectingMCP.name : '',
        confirmText: t('extensions.connect', 'Connect'),
        cancelText: t('extensions.cancel', 'Cancel'),
        loading: Boolean(connectingMCP && busy === 'mcp:' + connectingMCP.endpoint),
        onConfirm: () => void confirmConnectMCP(),
      },
      connectingMCP
        ? h('div', { className: 'ext-hub__drawer' },
            h('p', { className: 'ext-hub__desc' }, connectingMCP.description || connectingMCP.endpoint),
            h(ui.LumiFormField, {
              label: t('extensions.mcpAuthLabel', 'Auth token (optional)'),
              placeholder: connectingMCP.auth_hint || t('extensions.mcpAuthPlaceholder', 'Bearer xxx'),
              value: mcpAuth,
              onChange: setMCPAuth,
            }))
        : null))
  }
}
