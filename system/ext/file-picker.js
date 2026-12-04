import { fileBrowser } from './file-browser.js'

const PICKER_STYLE = `
.aula-library-picker{display:flex;flex-direction:column;min-width:0;min-height:0;max-height:85dvh;overflow:auto}
.aula-library-dialog.aula-library-dialog{width:min(64rem,calc(100vw - 2rem));max-width:calc(100vw - 2rem);padding:0;gap:0}
.aula-library-dialog .aula-library-picker{max-height:min(85dvh,48rem);overflow:hidden}
.aula-library-host>.aula-library-branch,.aula-library-branch>.aula-library-branch{display:contents}
:is(.aula-library-host,.aula-library-branch)>:not(.aula-library-branch,.aula-library-picker){display:none}
`

export function libraryPicker(runtime) {
  const { createElement: h, Fragment, useLayoutEffect, useRef, useState } = runtime.React
  const { LumiFilePickerDialog, useUiText } = runtime.ui
  const FileBrowser = fileBrowser(runtime)

  return function LibraryPicker({ onClose, saving = false, ...props }) {
    const { t } = useUiText()
    const title = t('system.attachment.pickTitle', 'Choose from the file library')
    const anchor = useRef(null)
    const content = useRef(null)
    const close = useRef(null)
    const opener = useRef(null)
    const [panel, setPanel] = useState(undefined)
    close.current = () => { if (!saving) onClose() }

    useLayoutEffect(() => {
      opener.current = document.activeElement
      const host = anchor.current.closest('[data-slot="dialog-content"], [data-slot="drawer-content"], [role="dialog"], dialog[open]')
      setPanel(host?.matches('[data-slot="drawer-content"]') ? null : host)
      return () => { if (opener.current?.isConnected) opener.current.focus({ preventScroll: true }) }
    }, [])

    useLayoutEffect(() => {
      if (!panel) return
      const root = content.current
      const branches = []
      for (let node = root.parentElement; node && node !== panel; node = node.parentElement) {
        branches.push(node)
        node.classList.add('aula-library-branch')
      }
      panel.classList.add('aula-library-host')
      const labels = ['aria-label', 'aria-labelledby', 'aria-describedby'].map(key => [key, panel.getAttribute(key)])
      panel.removeAttribute('aria-labelledby')
      panel.removeAttribute('aria-describedby')
      panel.setAttribute('aria-label', title)
      if (!root.contains(document.activeElement)) root.focus({ preventScroll: true })

      const escape = event => {
        if (event.key !== 'Escape' || event.defaultPrevented || !panel.contains(event.target)) return
        const layer = event.target.closest?.('[data-slot="lightbox"], [data-slot="dialog-content"], [data-slot="drawer-content"], [role="dialog"], dialog[open]')
        if ((layer && layer !== panel) || event.target.closest?.('[data-folder-rename], .lumi-tree__editor, .lumi-tree__action-panel, [role="menu"]') || root.querySelector('[role="menu"]')) return
        event.preventDefault()
        event.stopPropagation()
        close.current()
      }
      const outside = event => {
        if (event.defaultPrevented || !event.target.closest?.('[data-slot="dialog-overlay"], [data-slot="drawer-overlay"]')) return
        const layer = document.activeElement?.closest?.('[data-slot="lightbox"], [data-slot="dialog-content"], [data-slot="drawer-content"], [role="dialog"], dialog[open]')
        if (layer && layer !== panel) return
        event.preventDefault()
        close.current()
      }
      const submit = event => {
        if (!event.target.contains(root)) return
        event.preventDefault()
        event.stopPropagation()
      }
      window.addEventListener('keydown', escape, true)
      document.addEventListener('dismissableLayer.pointerDownOutside', outside, true)
      panel.addEventListener('submit', submit, true)
      return () => {
        window.removeEventListener('keydown', escape, true)
        document.removeEventListener('dismissableLayer.pointerDownOutside', outside, true)
        panel.removeEventListener('submit', submit, true)
        panel.classList.remove('aula-library-host')
        for (const node of branches) node.classList.remove('aula-library-branch')
        for (const [key, value] of labels) {
          if (value === null) panel.removeAttribute(key)
          else panel.setAttribute(key, value)
        }
        if (opener.current?.isConnected) opener.current.focus({ preventScroll: true })
      }
    }, [panel, title])

    const browser = h('div', { ref: content, className: 'aula-library-picker', tabIndex: -1, 'data-lumi-fill': '' },
      h('style', { href: 'aula-library-picker', precedence: 'default' }, PICKER_STYLE),
      h(FileBrowser, { ...props, mode: 'picker', saving, onClose: () => close.current() }))
    return h(Fragment, null,
      h('span', { hidden: true, ref: anchor }),
      panel === undefined ? null : panel ? browser : h(LumiFilePickerDialog, {
        open: true, chrome: 'headless', size: 'xl', className: 'aula-library-dialog', title,
        multiple: props.multiple !== false, confirming: saving,
        onCancel: () => close.current(),
        onConfirm: files => props.onConfirm?.(files.map(file => String(file.id)), files),
      }, browser))
  }
}
