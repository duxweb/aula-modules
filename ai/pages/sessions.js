// Sessions: every administrator's conversations with agents, newest first,
// on the left; the chosen one on the right as it happened, approvals
// included. Reading only: a conversation is continued by its owner in the
// assistant panel. Built from Lumi components and theme tokens.
const STYLE = `
.ai-sessions{display:grid;grid-template-columns:minmax(16.25rem,21.25rem) minmax(0,1fr);grid-template-rows:minmax(0,1fr);gap:var(--lumi-space-4);align-items:stretch}
.ai-sessions__panel{display:flex;flex-direction:column;min-width:0;min-height:0;overflow:hidden;border:1px solid var(--lumi-card-border,var(--border));border-radius:var(--lumi-radius-panel);background:var(--card)}
.ai-sessions__search{flex:none;padding:var(--lumi-space-3);border-bottom:1px solid var(--border)}
.ai-sessions__list-box,.ai-sessions__thread-box{flex:1;min-height:0}
.ai-sessions__list-box{padding:var(--lumi-space-3)}
.ai-sessions__list{display:flex;flex-direction:column;gap:var(--lumi-space-1);margin:0;padding:0;list-style:none}
.ai-sessions__item{display:flex;flex-direction:column;gap:2px;width:100%;padding:var(--lumi-space-2) var(--lumi-control-px-md);border:1px solid transparent;border-radius:var(--lumi-radius-control);background:none;color:inherit;text-align:start;cursor:pointer}
.ai-sessions__item:hover{background:color-mix(in oklab,var(--lumi-hover-bg) 65%,transparent)}
.ai-sessions__item:focus-visible{outline:none;border-color:var(--ring)}
.ai-sessions__item[aria-current="true"]{background:var(--lumi-selected-bg);color:var(--lumi-selected-fg)}
.ai-sessions__item[aria-current="true"] .ai-sessions__meta{color:color-mix(in oklab,var(--lumi-selected-fg) 70%,transparent)}
.ai-sessions__title{overflow:hidden;font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-normal);text-overflow:ellipsis;white-space:nowrap}
.ai-sessions__meta{display:flex;align-items:center;gap:var(--lumi-space-2);overflow:hidden;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);white-space:nowrap}
.ai-sessions__meta-part{overflow:hidden;text-overflow:ellipsis;min-width:0}
.ai-sessions__more{display:flex;justify-content:center;padding-top:var(--lumi-space-2)}
.ai-sessions__thread-box{padding:var(--lumi-space-4) var(--lumi-space-5)}
@media (width < 900px){.ai-sessions{grid-template-columns:minmax(0,1fr);grid-template-rows:none}.ai-sessions__list-panel{max-height:20rem}}
`

const PAGE_SIZE = 30

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function SessionsPage() {
    const lumi = runtime.lumi.useLumi()
    const { t, locale } = ui.useUiText()
    const request = useCallback((url, query) => lumi.getDataProvider().custom({ url, method: 'GET', query }), [lumi])
    const [search, setSearch] = useState('')
    const [keyword, setKeyword] = useState('')
    const [rows, setRows] = useState([])
    const [total, setTotal] = useState(0)
    const [page, setPage] = useState(1)
    const [loading, setLoading] = useState(true)
    const [selected, setSelected] = useState(null)
    const [thread, setThread] = useState({ loading: false, messages: [] })

    useEffect(() => {
      const timer = setTimeout(() => setKeyword(search.trim()), 300)
      return () => clearTimeout(timer)
    }, [search])

    const load = useCallback(async (next, append) => {
      setLoading(true)
      try {
        const result = await request('ai/conversations', { page: next, pageSize: PAGE_SIZE, ...(keyword ? { keyword } : {}) })
        const items = result.data ?? []
        setRows(current => append ? [...current, ...items] : items)
        setTotal(result.raw?.meta?.total ?? items.length)
        setPage(next)
      }
      finally {
        setLoading(false)
      }
    }, [request, keyword])
    useEffect(() => { load(1, false) }, [load])
    useEffect(() => {
      const onMutated = () => { void load(1, false) }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    useEffect(() => {
      if (!selected)
        return
      let live = true
      setThread({ loading: true, messages: [] })
      request('ai/conversations/' + encodeURIComponent(selected))
        .then((result) => { if (live) setThread({ loading: false, messages: result.data?.messages ?? [] }) })
        .catch(() => { if (live) setThread({ loading: false, messages: [], failed: true }) })
      return () => { live = false }
    }, [selected, request])

    const when = value => value ? new Date(value).toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short' }) : ''
    const current = rows.find(row => row.id === selected)

    const list = rows.length
      ? h(ui.LumiScrollArea, { className: 'ai-sessions__list-box', viewportAs: 'ul', contentClassName: 'ai-sessions__list' },
          rows.map(row => h('li', { key: row.id },
            h('button', { type: 'button', className: 'ai-sessions__item', 'aria-current': row.id === selected ? 'true' : undefined, onClick: () => setSelected(row.id) },
              h('span', { className: 'ai-sessions__title' }, row.title || t('ai.sessions.untitled', 'Untitled')),
              h('span', { className: 'ai-sessions__meta' },
                ...[row.owner_name, row.assistant_name, when(row.updated_at)].filter(Boolean).map((part, idx) =>
                  h('span', { key: idx, className: 'ai-sessions__meta-part' }, part)))))),
          rows.length < total
            ? h('li', { className: 'ai-sessions__more' }, h(ui.LumiButton, { size: 'sm', appearance: 'ghost', label: t('ai.sessions.more', 'Load more'), loading, onClick: () => load(page + 1, true) }))
            : null)
      : loading
        ? null
        : h(admin.LumiEmptyState, { kind: 'empty', title: t('ai.sessions.empty', 'No conversations yet'), reason: t('ai.sessions.emptyHint', 'Administrators\' conversations with agents appear here'), nextStep: '' })

    const detail = !selected
      ? h(admin.LumiEmptyState, { kind: 'empty', title: t('ai.sessions.pick', 'Pick a conversation'), reason: t('ai.sessions.pickHint', 'Choose one on the left to read it'), nextStep: '' })
      : thread.loading
        ? h(admin.LumiLoadingState, null)
        : h(ui.LumiScrollArea, { className: 'ai-sessions__thread-box' },
            h(ui.LumiChatThread, { messages: thread.messages, ariaLabel: current?.title ?? t('ai.sessions', 'Sessions') }))

    return h(admin.LumiPage, { stack: true, fill: true, ariaLabel: t('ai.sessions', 'Sessions') },
      h('style', { href: 'ai-sessions', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, { title: t('ai.sessions', 'Sessions'), description: t('ai.sessions.description', 'Every administrator\'s conversations with agents') }),
      h('div', { className: 'ai-sessions' },
        h('section', { className: 'ai-sessions__panel ai-sessions__list-panel', 'aria-label': t('ai.sessions', 'Sessions') },
          h('div', { className: 'ai-sessions__search' },
            h(ui.LumiInput, { type: 'search', value: search, clearable: true, placeholder: t('ai.sessions.search', 'Search conversations'), ariaLabel: t('ai.sessions.search', 'Search conversations'), onChange: value => setSearch(String(value ?? '')) })),
          list),
        h('section', { className: 'ai-sessions__panel', 'aria-label': current?.title ?? t('ai.sessions.pick', 'Pick a conversation') },
          current ? h(admin.LumiPanelHeader, { as: 'h3', title: current.title || t('ai.sessions.untitled', 'Untitled'), description: [current.owner_name, current.assistant_name].filter(Boolean).join(' / ') }) : null,
          detail)))
  }
}
