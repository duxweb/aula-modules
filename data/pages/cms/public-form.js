import { kit, native } from './shared.js'

export default function (runtime) {
  const { h, admin, useMemo, useLoad, empty, button } = kit(runtime)
  return function PublicForm({ params = {} }) {
    const slug = params.slug || location.pathname.split('/').filter(Boolean).pop()
    const shell = runtime.lumi.useLumi(),
      { t } = runtime.ui.useUiText()
    const context = useMemo(
      () =>
        runtime.lumi.createLumi({
          i18nProvider: shell.i18nProvider,
          toastProvider: shell.toastProvider,
          notificationProvider: shell.notificationProvider,
          dataProvider: runtime.lumi.createSimpleDataProvider({ apiUrl: '/api/data' }),
        }),
      [shell],
    )
    const page = useLoad(
      async (signal) => {
        const res = await fetch('/api/data/' + encodeURIComponent(slug) + '/form.json', {
          signal,
          credentials: 'omit',
          headers: { 'Accept-Language': shell.i18nProvider?.getLocale() || 'en-US' },
        })
        if (!res.ok) throw Error(t('cms.unavailable'))
        return res.json()
      },
      [slug, shell],
    )
    if (page.loading) return h(admin.LumiLoadingState)
    return h(
      admin.LumiPage,
      { width: 'content' },
      page.error
        ? empty(t('cms.publicForm'), page.error, button(t('cms.retry'), page.reload))
        : native(runtime, context, page.data, { key: slug, agent: false }),
    )
  }
}
