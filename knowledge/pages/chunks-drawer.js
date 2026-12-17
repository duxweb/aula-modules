// Read-only document TOC (PageIndex) and chunk browser drawer:
// inspect headings, search chunks, and expand long content with selectable text.
const CHUNKS_STYLE = `
.kb-chunk__card{display:flex;flex-direction:column;border:1px solid var(--lumi-card-border,var(--border));border-radius:var(--lumi-radius-panel);background:var(--card);overflow:hidden;transition:border-color 150ms}
.kb-chunk__card:hover{border-color:color-mix(in oklab,var(--foreground) 20%,var(--border))}
.kb-chunk__head{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap;padding:10px 16px;border-bottom:1px solid var(--border);background:color-mix(in oklab,var(--muted) 32%,var(--card))}
.kb-chunk__body{display:flex;flex-direction:column;gap:10px;padding:14px 16px}
.kb-chunk__text{margin:0;font-size:var(--lumi-fs-body);line-height:1.65;color:var(--foreground);white-space:pre-wrap;overflow-wrap:anywhere;user-select:text}
.kb-chunk__clamp{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:4;overflow:hidden}
.kb-chunk__answer{padding:10px 12px;border-radius:var(--lumi-radius-control);background:var(--lumi-surface-subtle);font-size:var(--lumi-fs-body);line-height:1.6;color:var(--foreground);white-space:pre-wrap;overflow-wrap:anywhere;user-select:text}
.kb-chunk__toggle{display:flex;align-items:center;justify-content:center;gap:6px;width:100%;padding:8px 16px;border:0;border-top:1px solid var(--border);background:transparent;font-size:var(--lumi-fs-caption);color:var(--muted-foreground);cursor:pointer;transition:background-color 150ms,color 150ms}
.kb-chunk__toggle:hover{background:color-mix(in oklab,var(--muted) 45%,var(--card));color:var(--foreground)}
.kb-chunk__chevron{width:12px;height:12px;flex:none;transition:transform 150ms}
.kb-chunk__chevron[data-open="true"]{transform:rotate(180deg)}
`

function isCollapsible(text) {
  if (!text) return false
  return text.split('\n').length > 4 || text.length > 220
}

export function createChunksDrawer(runtime) {
  const { createElement: h, useCallback, useEffect, useState } = runtime.React
  const ui = runtime.ui

  return function ChunksDrawer({ doc, onClose }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()

    const [loading, setLoading] = useState(true)
    const [chunks, setChunks] = useState([])
    const [total, setTotal] = useState(0)
    const [keyword, setKeyword] = useState('')
    const [toc, setToc] = useState([])
    const [expandedIds, setExpandedIds] = useState({})

    useEffect(() => {
      setExpandedIds({})
      try {
        const parsed = typeof doc.toc === 'string' ? JSON.parse(doc.toc) : doc.toc
        setToc(Array.isArray(parsed) ? parsed : [])
      }
      catch {
        setToc([])
      }
    }, [doc])

    const load = useCallback(async () => {
      setLoading(true)
      try {
        const qs = new URLSearchParams({ page: '1', pageSize: '100' })
        if (keyword.trim()) qs.set('keyword', keyword.trim())
        const res = await lumi.getDataProvider().custom({ url: `knowledge/documents/${doc.id}/chunks?${qs.toString()}`, method: 'GET' })
        const list = Array.isArray(res?.data) ? res.data : []
        setChunks(list)
        setTotal(Number(res?.meta?.total ?? list.length))
      }
      catch (err) {
        toast.open({ tone: 'danger', message: err?.message || 'Failed to load chunks' })
      }
      finally {
        setLoading(false)
      }
    }, [doc.id, keyword, lumi, toast])

    useEffect(() => { void load() }, [load])

    return h(ui.LumiDrawer, {
      id: 'knowledge-chunks-drawer',
      open: true,
      size: 'xl',
      title: doc.title || doc.filename || t('knowledge.chunksTitle', 'Chunks & TOC'),
      onOpenChange: next => { if (!next) onClose() },
      footerStart: h('span', { className: 'text-caption text-muted-foreground tabular-nums' }, `${total} ${t('knowledge.statChunks', 'Chunks')}`),
      footerEnd: [
        h(ui.LumiButton, { key: 'close', label: t('knowledge.cancel', 'Cancel'), appearance: 'outline', onClick: onClose }),
      ],
    },
    h('div', { className: 'flex flex-col gap-4' },
      h('style', { href: 'knowledge-chunks', precedence: 'default' }, CHUNKS_STYLE),
      toc.length > 0
        ? h('div', { className: 'rounded-panel bg-subtle p-3 flex flex-col gap-2' },
            h('span', { className: 'text-label text-muted-foreground' }, t('knowledge.tocTitle', 'Table of contents (PageIndex)')),
            h('div', { className: 'flex flex-wrap gap-2' },
              toc.map(node => h(ui.LumiButton, {
                key: node.id,
                size: 'sm',
                appearance: keyword === node.title ? 'solid' : 'outline',
                label: `${node.title} (#${node.chunk_start}${node.chunk_end > node.chunk_start ? '-' + node.chunk_end : ''})`,
                onClick: () => setKeyword(cur => cur === node.title ? '' : node.title),
              }))))
        : null,
      h('div', { className: 'lumi-list-page__search', style: { flex: '1 1 auto', minWidth: 0 } },
        h(ui.LumiIcon, { name: 'search', 'aria-hidden': true }),
        h(ui.LumiInput, {
          value: keyword,
          clearable: true,
          placeholder: t('knowledge.chunkSearchPlaceholder', 'Search chunks or headings'),
          ariaLabel: t('knowledge.chunkSearchPlaceholder', 'Search chunks or headings'),
          onChange: setKeyword,
        })),
      loading
        ? h(ui.LumiSkeleton, { variant: 'list-row', lines: 5 })
        : chunks.length === 0
          ? h(ui.LumiEmpty, { size: 'sm', surface: 'plain', title: t('knowledge.emptyChunks', 'No chunks yet') })
          : h('div', { className: 'flex flex-col gap-3' },
              chunks.map(ch => {
                const collapsible = isCollapsible(ch.content)
                const expanded = Boolean(expandedIds[ch.id])
                return h('article', { key: ch.id, className: 'kb-chunk__card' },
                  h('div', { className: 'kb-chunk__head' },
                    h('div', { className: 'flex items-center gap-2 min-w-0 flex-1 flex-wrap' },
                      h(ui.LumiBadge, { label: `#${ch.seq}`, tone: 'neutral', appearance: 'soft' }),
                      ch.heading_path ? h('span', { className: 'text-sm text-foreground truncate' }, ch.heading_path) : null),
                    h('div', { className: 'flex items-center gap-3 shrink-0 text-caption text-muted-foreground tabular-nums' },
                      h('span', null, `${ch.char_count} ${t('knowledge.statChars', 'Chars')}`),
                      h('span', null, t('knowledge.chunkHits', '{count} hits', { count: ch.hit_count ?? 0 })))),
                  h('div', { className: 'kb-chunk__body' },
                    h('p', {
                      className: 'kb-chunk__text' + (collapsible && !expanded ? ' kb-chunk__clamp' : ''),
                    }, ch.content),
                    ch.answer
                      ? h('div', { className: 'kb-chunk__answer' }, ch.answer)
                      : null),
                  collapsible
                    ? h('button', {
                        type: 'button',
                        className: 'kb-chunk__toggle',
                        onClick: () => setExpandedIds(cur => ({ ...cur, [ch.id]: !cur[ch.id] })),
                      },
                      h('svg', {
                        className: 'kb-chunk__chevron',
                        'data-open': expanded ? 'true' : undefined,
                        viewBox: '0 0 12 12',
                        fill: 'none',
                        stroke: 'currentColor',
                        strokeWidth: '1.5',
                        strokeLinecap: 'round',
                        strokeLinejoin: 'round',
                        'aria-hidden': true,
                      }, h('path', { d: 'M3 4.5L6 7.5L9 4.5' })),
                      expanded ? t('knowledge.collapse', 'Collapse') : t('knowledge.expandAll', 'Expand'))
                    : null)
              }))))
  }
}
