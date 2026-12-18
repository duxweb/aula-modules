// custom() unwraps data but keeps pagination on the original response.
export function pageTotal(response) {
  return Number(response.raw?.meta?.total ?? response.meta?.total ?? response.data?.length ?? 0)
}

const CHUNK_PAGE_SIZE = 100
const prose = { whiteSpace: 'pre-wrap', lineHeight: 1.9, userSelect: 'text' }

export function createDocumentReader(runtime) {
  const { createElement: h, useEffect, useState } = runtime.React
  const { ui, admin } = runtime

  // The parent keys this component by document revision. Keep earlier pages
  // visible while the next page loads, and retry only the failed page.
  return function DocumentReader({ id }) {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const [chunks, setChunks] = useState([])
    const [total, setTotal] = useState(0)
    const [page, setPage] = useState(1)
    const [attempt, setAttempt] = useState(0)
    const [loading, setLoading] = useState(true)
    const [error, setError] = useState(null)

    useEffect(() => {
      const controller = new AbortController()
      const { signal } = controller
      async function load() {
        try {
          const res = await lumi.getDataProvider().custom({
            url: `knowledge/documents/${id}/chunks`, method: 'GET',
            query: { page, pageSize: CHUNK_PAGE_SIZE }, signal,
          })
          if (signal.aborted) return
          const count = pageTotal(res)
          const items = res.data ?? []
          if (!Array.isArray(items) || (!items.length && count > (page - 1) * CHUNK_PAGE_SIZE)) {
            throw new Error()
          }
          setChunks(previous => page === 1 ? items : previous.concat(items))
          setTotal(count)
        }
        catch (err) {
          if (!signal.aborted) setError(err)
        }
        finally {
          if (!signal.aborted) setLoading(false)
        }
      }
      void load()
      return () => controller.abort()
    }, [lumi, id, page, attempt])

    // Only a structured answer makes this a question. Never split plain
    // content on punctuation, prefixes or other guessed delimiters.
    return h('div', { className: 'flex flex-col gap-6 min-w-0', style: { fontWeight: 400, overflowWrap: 'anywhere' } },
      chunks.map((chunk, i) => h('section', { key: chunk.id, className: 'flex flex-col gap-3 text-sm' },
        chunk.heading_path && chunk.heading_path !== chunks[i - 1]?.heading_path
          ? h('div', { className: 'text-muted-foreground' }, chunk.heading_path) : null,
        chunk.answer ? h('div', { className: 'flex items-start gap-2' },
          h(ui.LumiBadge, { label: t('knowledge.reader.question', 'Q'), tone: 'neutral', appearance: 'soft' }),
          h('div', { className: 'min-w-0 text-foreground', style: { ...prose, lineHeight: 1.6, fontSize: '1rem' } }, chunk.content)) : null,
        h('div', { style: prose }, chunk.answer || chunk.content))),
      loading ? h(admin.LumiLoadingState)
        : error ? h(admin.LumiEmptyState, {
            compact: true, kind: 'error', title: t('knowledge.reader.failed', 'Could not load document content'),
            reason: error.message || t('knowledge.status.failed', 'Failed'), nextStep: t('knowledge.reader.retryHint', 'Check your connection and try again'),
            actionLabel: t('knowledge.retry', 'Retry'), onAction: () => { setError(null); setLoading(true); setAttempt(n => n + 1) },
          })
          : !chunks.length ? h(ui.LumiEmpty, { surface: 'plain', title: t('knowledge.emptyChunks', 'No chunks yet') })
            : chunks.length < total ? h(ui.LumiButton, {
                appearance: 'outline', label: t('knowledge.reader.more', 'Continue reading ({count}/{total})', { count: chunks.length, total }),
                onClick: () => { setLoading(true); setPage(n => n + 1) },
              }) : null)
  }
}
