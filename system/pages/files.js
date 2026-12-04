import { fileBrowser } from '../ext/file-browser.js'

export default function (runtime) {
  const { createElement: h } = runtime.React
  const { LumiPage } = runtime.admin
  const FileBrowser = fileBrowser(runtime)

  return function FilesPage() {
    const { t } = runtime.ui.useUiText()
    const route = runtime.lumi.useParsedLocation()
    const file = route.query?.file ?? new URLSearchParams(globalThis.location?.search).get('file')
    const title = t('system.fileBrowser.title', 'File library')
    return h(LumiPage, { stack: true, fill: true, className: 'aula-files-page', ariaLabel: title },
      h(FileBrowser, { mode: 'page', allowUpload: true, initialFileId: String((Array.isArray(file) ? file[0] : file) ?? '') }))
  }
}
