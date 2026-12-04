import { api, kinds, kit, rowsOf } from './shared.js'

export default function (runtime) {
  const { h, ui, admin, useState, usePage, useLoad, style, button } = kit(runtime)
  return function Collections() {
    const p = usePage()
    const { t } = p
    const [keyword, setKeyword] = useState('')
    const [kind, setKind] = useState('')
    const [page, setPage] = useState(1)
    const [size, setSize] = useState(20)
    const [del, setDel] = useState(null)
    const data = useLoad(
      (signal) =>
        api(
          p.lumi,
          'data/collections?' + new URLSearchParams({ keyword, kind, page, pageSize: size }),
          'GET',
          undefined,
          signal,
        ),
      [p.lumi, keyword, kind, page, size],
      180,
    )
    const rows = rowsOf(data.data).map((row) => ({
      ...row,
      enabled: row.enabled !== false,
      published: row.publish?.enabled ? 'yes' : 'no',
    }))
    const saveEnabled = ({ row, value }) =>
      p.act(async () => {
        const item = await api(p.lumi, 'data/collections/' + row.id, 'GET')
        await api(p.lumi, 'data/collections/' + row.id, 'PUT', { ...item, enabled: value })
        data.reload()
      })
    const create =
      p.can('data.collection.create') &&
      button(t('newCollection'), () => p.go('/data/collections/builder'), { icon: 'plus', appearance: 'solid' })
    const icon = (k, g, fn) => button(t(k), fn, { icon: g, shape: 'square', size: 'sm', appearance: 'ghost' })
    return h(
      runtime.React.Fragment,
      null,
      style(),
      h(admin.LumiListPage, {
        title: t('collections'),
        actions: create,
        views: {
          options: [
            { name: '', label: t('allKinds') },
            ...kinds.map((k) => ({ name: k, label: t('kind.' + k) })),
          ],
          value: kind,
          onChange: (v) => {
            setKind(v)
            setPage(1)
          },
        },
        search: {
          value: keyword,
          placeholder: t('search'),
          onChange: (v) => {
            setKeyword(v)
            setPage(1)
          },
        },
        grid: {
          rows,
          rowKey: 'id',
          loading: data.loading,
          page,
          pageSize: size,
          total: data.data?.meta?.total ?? rows.length,
          pageSizeOptions: [20, 50, 100],
          onPageChange: setPage,
          onPageSizeChange: (v) => {
            setSize(v)
            setPage(1)
          },
          columns: [
            { field: 'name', label: t('name'), kind: 'entity', descriptionField: 'slug' },
            {
              field: 'kind',
              label: t('kind'),
              kind: 'badge',
              valueMap: Object.fromEntries(kinds.map((k) => [k, t('kind.' + k)])),
            },
            {
              field: 'published',
              label: t('publish'),
              kind: 'badge',
              valueMap: { yes: t('yes'), no: t('no') },
              toneMap: { yes: 'success', no: 'neutral' },
            },
            { field: 'enabled', label: t('enabled'), kind: 'switch', editable: p.can('data.collection.edit') },
            { field: 'actions', kind: 'actions', label: t('actions') },
          ],
          onCellEdit: saveEnabled,
          renderRowActions: (r) =>
            [
              r.enabled !== false &&
                p.can('data.entry.list') &&
                icon('open', 'view', () =>
                  p.go((r.publish?.enabled ? '/data/v/' : '/data/entries/') + r.slug),
                ),
              r.kind === 'form' &&
                r.access?.public_submit &&
                icon('publicForm', 'link-01', () =>
                  window.open('/data/forms/' + r.slug, '_blank', 'noopener'),
                ),
              p.can('data.collection.edit') &&
                icon('action.edit', 'edit', () => p.go('/data/collections/builder/' + r.id)),
              p.can('data.collection.reindex') &&
                icon('action.reindex', 'refresh', () =>
                  p.act(async () => {
                    await api(p.lumi, 'data/collections/' + r.id + '/reindex', 'POST', {})
                    p.toast.open({ tone: 'success', message: t('reindexQueued') })
                  }),
                ),
              p.can('data.collection.delete') && icon('action.delete', 'delete-02', () => setDel(r)),
            ].filter(Boolean),
        },
      }),
      h(ui.LumiDialog, {
        open: !!del,
        title: t('confirmDeleteCollection'),
        description: del?.name,
        tone: 'danger',
        cancelText: t('cancel'),
        confirmText: t('action.delete'),
        onOpenChange: (v) => {
          if (!v) setDel(null)
        },
        onConfirm: () =>
          p.act(async () => {
            await api(p.lumi, 'data/collections/' + del.id, 'DELETE')
            setDel(null)
            if (rows.length === 1 && page > 1) setPage(page - 1)
            else data.reload()
          }),
      }),
    )
  }
}
