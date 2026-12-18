// Read-only administrator history. The live workspace owns all conversation actions.
import { getUseAccess } from './shared.js'

const STYLE = `
.ai-sessions{display:grid;grid-template-columns:clamp(285px,26vw,350px) minmax(0,1fr);grid-template-rows:minmax(0,1fr);min-height:0;overflow:hidden;background:var(--card);border:1px solid var(--lumi-card-border,var(--border));border-radius:var(--lumi-radius-panel);box-shadow:var(--lumi-shadow-panel);font-size:var(--lumi-fs-body);font-weight:400}
.ai-sessions__inbox,.ai-sessions__reader{display:flex;flex-direction:column;min-width:0;min-height:0;overflow:hidden}
.ai-sessions__inbox{border-inline-end:1px solid var(--border);background:color-mix(in srgb,var(--muted) 42%,var(--card))}
.ai-sessions__search{padding:15px 15px 9px}
.ai-sessions__scroll{flex:1;min-height:0;min-width:0}
.ai-sessions__list,.ai-sessions__history{margin:0;list-style:none;padding:0}
.ai-sessions__list>li{padding-inline:10px}
.ai-sessions__list>li:last-child{padding-bottom:16px}
.ai-sessions__day{padding:14px 11px 7px;line-height:20px;color:var(--muted-foreground)}
.ai-sessions__item{display:block;width:100%;padding:12px;border-radius:var(--lumi-radius-control);text-align:start;cursor:pointer;line-height:22px}
.ai-sessions__item:hover,.ai-sessions__activity summary:hover{background:var(--lumi-hover-bg)}
.ai-sessions__item:focus-visible,.ai-sessions__activity summary:focus-visible{outline:2px solid var(--ring);outline-offset:-2px}
.ai-sessions__item[aria-current]{background:var(--lumi-brand-tint);color:var(--brand)}
.ai-sessions__item[aria-current] :is(time,.ai-sessions__meta){color:color-mix(in srgb,var(--brand) 72%,var(--muted-foreground))}
.ai-sessions__line,.ai-sessions__head,.ai-sessions__find,.ai-sessions__meta,.ai-sessions__badge,.ai-sessions__activity summary{display:flex;align-items:center;gap:8px;min-width:0}
.ai-sessions__line{justify-content:space-between}
.ai-sessions__line time,.ai-sessions__badge,.ai-sessions__find output{font-size:var(--lumi-fs-caption);white-space:nowrap;font-variant-numeric:tabular-nums}
.ai-sessions__line time,.ai-sessions__meta,.ai-sessions__badge,.ai-sessions__find,.ai-sessions__activity,.ai-sessions__copy{color:var(--muted-foreground)}
.ai-sessions__cut{display:block;min-width:0;text-overflow:ellipsis;overflow:hidden;white-space:nowrap}
.ai-sessions__meta{line-height:20px;margin-top:5px;gap:7px;white-space:nowrap}
.ai-sessions__meta :is(svg,time,i){flex:none}
.ai-sessions__meta i{width:1px;height:12px;background:var(--input)}
.ai-sessions__item .ai-sessions__meta{align-items:flex-start;white-space:normal;overflow-wrap:anywhere}
.ai-sessions__item .ai-sessions__meta>span:first-child{flex:none;max-width:42%}
.ai-sessions__item .ai-sessions__meta i{margin-top:4px}
.ai-sessions__item .ai-sessions__meta svg{margin-top:3px}
.ai-sessions__more{text-align:center;margin-top:8px}
.ai-sessions__state{padding:16px;overflow:auto}
.ai-sessions__head,.ai-sessions__find{padding:12px 22px;border-bottom:1px solid var(--border);flex:none}
.ai-sessions__fill{flex:1;min-width:0}
.ai-sessions__head h2{font-size:1rem;line-height:25px;font-weight:400;margin:0}
.ai-sessions__head .ai-sessions__meta{margin-top:2px}
.ai-sessions__badge{flex:none;gap:5px;border-radius:6px;padding:2px 8px;background:var(--muted);line-height:18px}
.ai-sessions__find{padding-block:8px;gap:4px}
.ai-sessions__find output{margin-inline:4px}
.ai-sessions__history{width:100%;max-width:850px;box-sizing:border-box;margin-inline:auto;padding:28px clamp(20px,4vw,56px) 52px;--lumi-leading-body:1.87;--session-font:15px}
.ai-sessions__message{display:flex;align-items:flex-start;gap:12px;min-width:0;overflow-wrap:anywhere}
.ai-sessions__history>li+li{margin-top:26px}
.ai-sessions__avatar{display:grid;place-items:center;flex:none;width:30px;height:30px;border-radius:9px;background:var(--lumi-brand-tint);color:var(--brand)}
.ai-sessions__body{min-width:0;max-width:90%}
.ai-sessions__author{line-height:22px;margin:2px 0 6px}
.ai-sessions__message[data-owner]{flex-direction:row-reverse}
.ai-sessions__message[data-owner] .ai-sessions__avatar{color:var(--muted-foreground);background:var(--muted)}
.ai-sessions__message[data-owner] .ai-sessions__author{text-align:end}
.ai-sessions__message[data-owner] .ai-sessions__body{max-width:82%;display:flex;flex-direction:column;align-items:flex-end}
.ai-sessions__question{max-width:100%;white-space:pre-wrap;padding:10px 16px;border-radius:14px 4px 14px 14px;background:var(--lumi-brand-tint);line-height:var(--lumi-leading-body);font-size:var(--session-font)}
.ai-sessions__body .ai-sessions__prose{font-size:var(--session-font);min-width:0;max-width:100%}
.ai-sessions__prose :is(ol,ul):not(:first-child){margin-top:10px}
.ai-sessions__prose+.ai-sessions__prose{margin-top:10px}
.ai-sessions__copy{margin-top:3px;display:flex;align-items:center;gap:6px}
.ai-sessions__activity{margin:5px 0 12px;background:color-mix(in srgb,var(--muted) 82%,var(--card));border-radius:var(--lumi-radius-control);overflow:hidden}
.ai-sessions__activity summary{list-style:none;cursor:pointer;padding:8px 12px;line-height:22px}
.ai-sessions__activity summary::-webkit-details-marker{display:none}
.ai-sessions__activity summary svg{flex:none}
.ai-sessions__arrow{margin-inline-start:auto;display:flex;transform:rotate(90deg)}
.ai-sessions__activity[open] .ai-sessions__arrow{transform:rotate(-90deg)}
.ai-sessions__detail{padding:0 12px 12px;line-height:1.8;white-space:pre-wrap;max-height:20rem;overflow:auto}
.ai-sessions__activity [data-tone=success]{color:var(--lumi-text-success)}
.ai-sessions__activity [data-tone=danger]{color:var(--lumi-text-danger)}
.ai-sessions__activity .ai-sessions__badge[data-tone=success]{background:color-mix(in srgb,var(--lumi-success) 8%,transparent)}
.ai-sessions__history::highlight(ai-session-hit){background:color-mix(in srgb,var(--lumi-warning) 32%,transparent)}
.ai-sessions__history::highlight(ai-session-current){background:var(--lumi-warning);color:var(--foreground)}
/* On small screens Lumi normally lets the document grow. Keep just this reader in the available workspace. */
@media(width < 900px){
  [data-lumi-shell-main]:has(.ai-sessions){display:flex;flex-direction:column;overflow:hidden}
  .lumi-admin-page:has(.ai-sessions){display:flex;flex-direction:column;min-height:0;flex:1}
  .ai-sessions{flex:1}
}
@media(max-width:830px){.ai-sessions{grid-template-columns:246px minmax(0,1fr)}.ai-sessions__history{padding:22px 16px}.ai-sessions__head{padding:12px}.ai-sessions__meta time{display:none}}
@media(max-width:700px){.ai-sessions{grid-template-columns:minmax(0,1fr)}.ai-sessions__inbox{border:none}.ai-sessions[data-reading] .ai-sessions__inbox,.ai-sessions:not([data-reading]) .ai-sessions__reader{display:none}.ai-sessions__head,.ai-sessions__find{padding-inline:10px;gap:4px}.ai-sessions__head h2{font-size:15px}.ai-sessions__history{padding:19px 12px 32px;--session-font:var(--lumi-fs-body)}.ai-sessions__message{gap:8px}.ai-sessions__history>li+li{margin-top:16px}.ai-sessions__copy{margin-block:0 -7px}.ai-sessions__body,.ai-sessions__message[data-owner] .ai-sessions__body{max-width:calc(100% - 38px)}.ai-sessions__activity summary{gap:6px;padding-inline:10px}}
`

const PAGE_SIZE = 30
const MOBILE = '(max-width:700px)'

function dates(locale, t) {
  const today = new Date()
  const yesterday = new Date(today)
  yesterday.setDate(today.getDate() - 1)
  const clock = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' })
  const short = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' })
  const full = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })
  return (value) => {
    const date = new Date(value || NaN)
    const relative = date.toDateString() === today.toDateString() ? t('ai.sessions.today', 'Today')
      : date.toDateString() === yesterday.toDateString() ? t('ai.sessions.yesterday', 'Yesterday') : ''
    const group = relative || t('ai.sessions.earlier', 'Earlier')
    if (Number.isNaN(date.getTime())) return { group }
    return { group, time: relative ? clock.format(date) : short.format(date), full: full.format(date),
      heading: relative ? `${relative} ${clock.format(date)}` : full.format(date) }
  }
}

// Use DOM ranges, not rewritten Markdown. Include text spanning inline formatting.
function findRanges(root, query) {
  const hits = []
  const pattern = new RegExp(query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'giu')
  for (const block of root.querySelectorAll('.ai-sessions__question,[data-slot="markdown"],.ai-sessions__answer')) {
    const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT)
    const nodes = []
    let stream = ''
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (!node.length || node.parentElement.closest('button,[aria-hidden=true],[hidden]')) continue
      nodes.push({ node, start: stream.length })
      stream += node.data
    }
    let i = 0
    for (const { index, 0: word } of stream.matchAll(pattern)) {
      const range = new Range()
      while (nodes[i + 1]?.start <= index) i++
      range.setStart(nodes[i].node, index - nodes[i].start)
      const end = index + word.length
      while (nodes[i + 1]?.start < end) i++
      range.setEnd(nodes[i].node, end - nodes[i].start)
      hits.push(range)
    }
  }
  return hits
}

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useRef, useState, memo } = runtime.React
  const { ui, admin } = runtime
  const useAccess = getUseAccess(runtime)
  const icon = (name, size = 14) => h(ui.LumiIcon, { name, size })
  const action = (icon, label, onClick, props) => h(ui.LumiButton, { icon, label, onClick, appearance: 'ghost', shape: 'square', size: 'sm', ...props })
  const cut = text => h('span', { className: 'ai-sessions__cut', title: text }, text)

  function State({ title, retry }) {
    const { t } = ui.useUiText()
    return h('div', { className: 'ai-sessions__state' }, h(admin.LumiEmptyState, {
      kind: 'empty', surface: 'dashed', compact: true, title, reason: '', nextStep: '',
      onAction: retry, actionLabel: retry ? t('ai.sessions.retry', 'Retry') : undefined,
    }))
  }

  function Find({ viewport, close }) {
    const { t } = ui.useUiText()
    const [query, setQuery] = useState('')
    const [hits, setHits] = useState([])
    const [index, setIndex] = useState(0)
    const move = step => { if (hits.length) setIndex(i => (i + step + hits.length) % hits.length) }
    useEffect(() => {
      const root = viewport.current
      if (!query.trim() || !root) { setHits([]); return }
      const update = () => {
        const ranges = findRanges(root, query.trim())
        setHits(ranges)
        setIndex(0)
        if (CSS.highlights) {
          const highlight = new Highlight()
          for (const range of ranges) highlight.add(range)
          CSS.highlights.set('ai-session-hit', highlight)
        }
      }
      update()
      // Lumi loads its Markdown and code highlighter asynchronously.
      const observer = new MutationObserver(update)
      observer.observe(root, { childList: true, subtree: true, characterData: true })
      return () => { observer.disconnect(); CSS.highlights?.delete('ai-session-hit') }
    }, [query, viewport])
    useEffect(() => {
      const match = hits[index], root = viewport.current
      if (!match || !root) return
      const bounds = root.getBoundingClientRect(), rect = match.getBoundingClientRect()
      if (rect.top < bounds.top || rect.bottom > bounds.bottom)
        root.scrollTop += rect.top - bounds.top - bounds.height / 2
      if (CSS.highlights) {
        CSS.highlights.set('ai-session-current', new Highlight(match))
        return () => CSS.highlights.delete('ai-session-current')
      }
      const selection = window.getSelection()
      selection.removeAllRanges()
      selection.addRange(match)
      return () => { if (selection.rangeCount && selection.getRangeAt(0) === match) selection.removeAllRanges() }
    }, [hits, index, viewport])
    const label = t('ai.sessions.find', 'Find messages')
    return h('div', { className: 'ai-sessions__find', onKeyDown: (event) => {
      if (event.nativeEvent.isComposing) return
      if (event.key === 'Escape') close()
      if (event.key === 'Enter' && event.target.tagName === 'INPUT') { event.preventDefault(); move(event.shiftKey ? -1 : 1) }
    } },
    h('div', { className: 'ai-sessions__fill' }, h(ui.LumiInput, { autoFocus: true, value: query, placeholder: label, ariaLabel: label, onChange: setQuery })),
    query.trim() ? h('output', null, hits.length ? `${index + 1}/${hits.length}` : '0') : null,
    action('arrow-up', t('ai.sessions.previous', 'Previous match'), () => move(-1), { disabled: hits.length < 2 }),
    action('arrow-down', t('ai.sessions.next', 'Next match'), () => move(1), { disabled: hits.length < 2 }),
    action('close', t('ai.sessions.closeFind', 'Close search'), close))
  }

  function Copy({ text }) {
    const { t } = ui.useUiText()
    const [status, setStatus] = useState('')
    useEffect(() => {
      if (!status) return
      const timer = setTimeout(() => setStatus(''), 2000)
      return () => clearTimeout(timer)
    }, [status])
    async function copy() {
      try { await navigator.clipboard.writeText(text); setStatus('copied') }
      catch { setStatus('failed') }
    }
    const done = status === 'copied'
    return h('div', { className: 'ai-sessions__copy' },
      action(done ? 'check' : 'copy-01', done ? t('ai.sessions.copied', 'Copied') : t('ai.sessions.copy', 'Copy reply'), copy),
      h('span', { role: 'status' }, status === 'failed' ? t('ai.sessions.copyFailed', 'Copy failed') : null))
  }

  function Activity({ tool, approval }) {
    const { t } = ui.useUiText()
    const [open, setOpen] = useState(false)
    const toolLabel = tool?.toolName && t('lumi.agent.tool.' + tool.toolName, tool.toolName)
    const title = tool?.title || toolLabel || approval?.title || (approval ? t('ai.sessions.approval', 'Approval record') : t('ai.sessions.tool', 'Tool call'))
    const record = approval?.title && approval.title !== title && !(typeof tool?.output === 'string' && tool.output.includes(approval.title)) ? approval.title : ''
    const decision = approval && {
      approved: t('lumi.agent.approvalApproved', 'Approved'), rejected: t('lumi.agent.approvalRejected', 'Rejected'),
      pending: t('lumi.agent.approvalPending', 'Awaiting approval'), expired: t('lumi.agent.approvalExpired', 'Expired'),
      failed: t('lumi.agent.approvalFailed', 'Did not complete'), running: t('lumi.agent.approvalRunning', 'Running'),
    }[approval.status]
    const failed = tool?.status === 'error'
    const done = tool?.status === 'success' || tool?.status === 'done'
    return h('details', { className: 'ai-sessions__activity', onToggle: e => setOpen(e.currentTarget.open) },
      h('summary', { 'aria-label': approval ? `${t('ai.sessions.approval', 'Approval record')}: ${title} ${decision || ''}` : undefined }, icon(approval ? 'edit' : 'book-open-01', 16), cut(title),
        done ? h('span', { 'data-tone': 'success', 'aria-label': t('lumi.agent.toolSuccess', 'Done') }, icon('check')) : null,
        failed ? h('span', { 'data-tone': 'danger' }, t('lumi.agent.toolError', 'Failed')) : null,
        tool && !done && !failed && !decision ? icon('clock') : null,
        decision ? h('span', { className: 'ai-sessions__badge', 'data-tone': approval.status === 'approved' ? 'success' : undefined }, decision) : null,
        h('span', { className: 'ai-sessions__arrow' }, icon('chevron-right'))),
      open ? h('div', { className: 'ai-sessions__detail' },
        record ? h('div', null, record) : null, approval?.description, approval?.reason ? h('div', null, approval.reason) : null,
        approval?.fields?.map((field, i) => h('div', { key: i }, field.label, ': ', String(field.value))),
        approval?.items?.map(item => h('div', { key: item.id }, [item.label, item.description].filter(Boolean).join(' '))),
        tool?.summary, tool?.errorText ? h('div', null, tool.errorText) : null,
        tool?.output != null ? h('div', null, typeof tool.output === 'string' ? tool.output : JSON.stringify(tool.output, null, 2)) : null,
        !record && tool?.output == null && !tool?.errorText && !approval?.description && !approval?.reason ? h('div', null, approval?.title || title) : null) : null)
  }

  // Thread auto-follows the newest message. History instead begins at the top,
  // uses named speakers and pairs each decision with its recorded call.
  const History = memo(function History({ messages, owner, agent, title }) {
    const approvals = new Map(), calls = new Set()
    for (const message of messages) {
      for (const part of message.parts) {
        if (!part.toolCallId) continue
        if (part.type === 'tool-call') calls.add(part.toolCallId)
        if (part.type === 'approval') approvals.set(part.toolCallId, part)
      }
    }
    return h('ol', { className: 'ai-sessions__history', 'aria-label': title }, messages.map(({ id, role, parts }, index) => {
      const key = `${id}:${index}`
      const own = role === 'user'
      if (role === 'system') return h('li', { key }, h(ui.LumiChatMessage, { id, role, parts, actions: [] }))
      const text = parts.filter(p => p.type === 'text').map(p => p.text).join('\n\n')
      const sources = parts.filter(p => p.type === 'source')
      const content = []
      let pending = []
      function flush() {
        if (!pending.length) return
        const block = pending
        pending = []
        if (block.every(p => p.type === 'text') && !sources.length) {
          for (const p of block) content.push(h(ui.LumiMarkdown, { key: content.length, className: 'ai-sessions__prose', text: p.text }))
        } else {
          content.push(h(ui.LumiChatMessage, { key: content.length, id, role, parts: [...block, ...sources], actions: [] }))
        }
      }
      if (own && text) content.push(h('div', { key: 'text', className: 'ai-sessions__question' }, text))
      for (const part of parts) {
        if (part.type === 'source' || (own && part.type === 'text')) continue
        if (part.type === 'approval' && calls.has(part.toolCallId)) continue
        if (part.type === 'tool-call' || part.type === 'approval') {
          flush()
          const isTool = part.type === 'tool-call'
          content.push(h(Activity, { key: content.length, tool: isTool ? part : null, approval: isTool ? approvals.get(part.toolCallId) : part }))
        } else if (part.type === 'question') {
          // The live question component can reopen a settled answer for editing.
          flush()
          const values = Array.isArray(part.answer) ? part.answer : [part.answer]
          const answer = values.filter(v => v != null).map(v => part.options?.find(option => option.value === v)?.label ?? String(v))
          content.push(h('div', { key: content.length, className: 'ai-sessions__answer' }, part.title,
            part.description ? h('p', null, part.description) : null,
            answer.length ? h('p', null, answer.join(', ')) : null))
        } else pending.push(part)
      }
      flush()
      if (!content.length && sources.length) content.push(h(ui.LumiChatMessage, { key: 'sources', id, role, parts: sources, actions: [] }))
      if (!content.length) return null
      return h('li', { key, className: 'ai-sessions__message', 'data-owner': own || undefined },
        h('span', { className: 'ai-sessions__avatar', 'aria-hidden': true }, own ? Array.from(owner)[0] : icon('sparkles', 17)),
        h('div', { className: 'ai-sessions__body' }, h('div', { className: 'ai-sessions__author' }, own ? owner : agent),
          content, !own && text ? h(Copy, { text }) : null))
    }))
  })

  function Reader({ row, date, request, back, allowed }) {
    const { t } = ui.useUiText()
    const [messages, setMessages] = useState(null)
    const [failed, setFailed] = useState(false)
    const [attempt, setAttempt] = useState(0)
    const [finding, setFinding] = useState(false)
    const viewport = useRef(null)
    const tools = useRef(null)
    const title = row.title || t('ai.sessions.untitled', 'Untitled')
    const owner = row.owner_name || t('ai.sessions.owner', 'Administrator')
    const agent = row.assistant_name || t('ai.sessions.agent', 'Agent')
    useEffect(() => {
      if (!allowed) { setMessages(null); return }
      let live = true
      setFailed(false)
      request('ai/conversations/' + encodeURIComponent(row.id))
        .then(result => { if (live) setMessages(result.data?.messages ?? []) })
        .catch(() => { if (live) setFailed(true) })
      return () => { live = false }
    }, [request, row.id, row.updated_at, attempt, allowed])
    const close = () => { setFinding(false); tools.current?.querySelector('button')?.focus() }
    return h('section', { className: 'ai-sessions__reader', 'aria-label': title },
      h('div', { className: 'ai-sessions__head' },
        back ? action('chevron-left', t('ai.sessions.back', 'Back to list'), back) : null,
        h('div', { className: 'ai-sessions__fill' }, h('h2', { className: 'ai-sessions__cut', title }, title),
          h('div', { className: 'ai-sessions__meta' }, cut(owner), icon('chevron-right'), cut(agent), h('time', { title: date.full }, date.heading))),
        h('span', { className: 'ai-sessions__badge' }, icon('lock-key', 13), t('ai.sessions.readOnly', 'Read only')),
        h('span', { ref: tools }, action('search', t('ai.sessions.find', 'Find messages'), () => setFinding(!finding), { disabled: !messages?.length || failed || !allowed, 'aria-expanded': finding }))),
      finding && allowed && !failed ? h(Find, { viewport, close }) : null,
      !allowed ? h(State, { title: t('ai.sessions.denied', 'You do not have permission to view this') })
        : failed ? h(State, { title: t('ai.sessions.readFailed', 'Could not load messages'), retry: () => setAttempt(n => n + 1) })
          : !messages ? h(admin.LumiLoadingState)
            : messages.length ? h(ui.LumiScrollArea, { className: 'ai-sessions__scroll', viewportRef: viewport }, h(History, { messages, owner, agent, title }))
              : h(State, { title: t('ai.sessions.noMessages', 'No messages yet') }))
  }

  return function SessionsPage() {
    const lumi = runtime.lumi.useLumi()
    const { t, locale } = ui.useUiText()
    const can = useAccess()
    const allowed = can('ai.session.all')
    const request = useCallback((url, query) => lumi.getDataProvider().custom({ url, method: 'GET', query }), [lumi])
    const [mobile, setMobile] = useState(() => window.matchMedia(MOBILE).matches)
    const [reading, setReading] = useState(false)
    const [search, setSearch] = useState('')
    const [keyword, setKeyword] = useState('')
    const [selected, setSelected] = useState(null)
    const [list, setList] = useState({ rows: [], loading: true })
    const sequence = useRef(0)
    const inbox = useRef(null)
    useEffect(() => {
      const media = window.matchMedia(MOBILE)
      const change = () => { setMobile(media.matches); setReading(false) }
      media.addEventListener('change', change)
      return () => media.removeEventListener('change', change)
    }, [])
    useEffect(() => {
      const timer = setTimeout(() => setKeyword(search.trim()), 300)
      return () => clearTimeout(timer)
    }, [search])
    const load = useCallback(async (page = 1) => {
      if (!allowed) return
      const token = ++sequence.current
      setList(prev => ({ ...prev, loading: true, failed: false }))
      try {
        const result = await request('ai/conversations', { page, pageSize: PAGE_SIZE, ...(keyword ? { keyword } : {}) })
        if (token !== sequence.current) return
        const items = result.data ?? []
        setList(prev => {
          const rows = page === 1 ? items : [...new Map([...prev.rows, ...items].map(row => [row.id, row])).values()]
          return { rows, page, more: items.length > 0 && rows.length < result.raw?.meta?.total }
        })
        if (page === 1) {
          setSelected(id => items.some(row => row.id === id) ? id : items[0]?.id)
          if (!items.length) setReading(false)
        }
      } catch {
        if (token === sequence.current) setList(prev => ({ ...prev, failed: page, loading: false }))
      }
    }, [allowed, request, keyword])
    useEffect(() => {
      setList({ rows: [], loading: true })
      setReading(false)
      load()
      const refresh = () => load()
      window.addEventListener('lumi:data-mutated', refresh)
      return () => { sequence.current++; window.removeEventListener('lumi:data-mutated', refresh) }
    }, [load])
    const label = t('ai.sessions', 'Sessions')
    const searchLabel = t('ai.sessions.search', 'Search conversation titles')
    const when = dates(locale, t)
    const current = list.rows.find(row => row.id === selected)
    const back = () => {
      setReading(false)
      requestAnimationFrame(() => inbox.current?.querySelector('[aria-current]')?.focus({ preventScroll: true }))
    }
    let previous
    const entries = list.rows.map(row => {
      const date = when(row.updated_at)
      const heading = previous !== date.group
      previous = date.group
      return h('li', { key: row.id },
        heading ? h('div', { className: 'ai-sessions__day' }, date.group) : null,
        h('button', { type: 'button', className: 'ai-sessions__item', 'aria-current': selected === row.id ? 'true' : undefined,
          onClick: () => { setSelected(row.id); setReading(true) } },
        h('span', { className: 'ai-sessions__line' }, cut(row.title || t('ai.sessions.untitled', 'Untitled')), h('time', { title: date.full }, date.time)),
        h('span', { className: 'ai-sessions__meta' },
          h('span', null, row.owner_name || t('ai.sessions.owner', 'Administrator')), h('i'), icon('sparkles'),
          h('span', null, row.assistant_name || t('ai.sessions.agent', 'Agent')))))
    })
    const failure = list.failed ? h(State, { title: t('ai.sessions.listFailed', 'Could not load conversations'), retry: () => load(list.failed) }) : null
    return h(admin.LumiPage, { stack: true, fill: true, ariaLabel: label },
      h('style', { href: 'ai-sessions', precedence: 'default' }, STYLE),
      h(admin.LumiPageHeader, { title: label }),
      !allowed ? h(State, { title: t('ai.sessions.denied', 'You do not have permission to view this') }) : h('div', { className: 'ai-sessions', 'data-reading': reading && current ? '' : undefined },
        h('section', { className: 'ai-sessions__inbox', 'aria-label': label, ref: inbox },
          h('div', { className: 'ai-sessions__search' }, h(ui.LumiInput, { value: search, clearable: true, prefix: icon('search', 16), placeholder: searchLabel, ariaLabel: searchLabel, onChange: setSearch })),
          entries.length ? h(ui.LumiScrollArea, { className: 'ai-sessions__scroll', viewportAs: 'ul', contentClassName: 'ai-sessions__list' }, entries,
            failure || list.more ? h('li', { className: 'ai-sessions__more' }, failure || h(ui.LumiButton, { appearance: 'ghost', label: t('ai.sessions.more', 'Load more'), loading: list.loading, onClick: () => load(list.page + 1) })) : null)
            : list.loading ? h(admin.LumiLoadingState) : failure || h(State, { title: keyword ? t('ai.sessions.noResults', 'No matching conversations') : t('ai.sessions.empty', 'No conversations yet') })),
        current && (!mobile || reading) ? h(Reader, { key: current.id, row: current, date: when(current.updated_at), request, back: mobile ? back : null, allowed: can('ai.session.read') }) : null))
  }
}
