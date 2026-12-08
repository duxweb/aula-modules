const MEDIA_MIME_KINDS = new Map([
  ['image/png', 'image'], ['image/jpeg', 'image'], ['image/gif', 'image'], ['image/webp', 'image'],
  ['video/mp4', 'video'], ['video/webm', 'video'],
  ['audio/mpeg', 'audio'], ['audio/wav', 'audio'],
])
const verifiedMedia = new WeakMap()
const mimeType = value => String(value || '').split(';', 1)[0].trim().toLowerCase()
const unavailableMedia = () => Object.assign(new Error('The response is not verified preview media'), { code: 'MEDIA_PREVIEW_UNAVAILABLE' })

/** Byte formatting and signed blob transfer, shared by the file pages. */
export function fileTools(runtime) {
  const core = runtime.lumi
  function bytes(size, locale) {
    if (typeof size !== 'number' || !Number.isFinite(size)) return ''
    const units = ['B', 'KB', 'MB', 'GB', 'TB']
    let value = size
    let unit = 0
    while (value >= 1024 && unit < units.length - 1) {
      value /= 1024
      unit++
    }
    return new Intl.NumberFormat(locale, { maximumFractionDigits: unit ? 1 : 0 }).format(value) + ' ' + units[unit]
  }
  // The signed client adds the Authorization header and renews on a 401.
  async function fetchBlob(lumi, url, { signal, kind } = {}) {
    signal?.throwIfAborted()
    if (kind !== undefined && !['image', 'video', 'audio'].includes(kind)) throw unavailableMedia()
    const response = await core.dataProviderHttp(lumi).download(core.dataProviderPath(lumi, undefined, url), { signal })
    signal?.throwIfAborted()
    const contentType = kind ? mimeType(response.headers?.get('Content-Type')) : ''
    if (kind && MEDIA_MIME_KINDS.get(contentType) !== kind) {
      await response.body?.cancel()
      signal?.throwIfAborted()
      throw unavailableMedia()
    }
    const blob = await response.blob()
    signal?.throwIfAborted()
    if (kind) {
      if (mimeType(blob.type) !== contentType) throw unavailableMedia()
      verifiedMedia.set(blob, { kind, contentType })
    }
    return blob
  }
  function fetchMediaBlob(lumi, url, options = {}) {
    return fetchBlob(lumi, url, { ...options, kind: options.kind || '' })
  }
  function verifiedMediaKind(blob) {
    const verified = verifiedMedia.get(blob)
    return verified && mimeType(blob.type) === verified.contentType ? verified.kind : ''
  }
  function mediaKind(file) {
    if (['image', 'video', 'audio'].includes(file.media_kind)) return file.media_kind
    return ''
  }
  function previewKind(file) {
    return mediaKind(file) || (!file.media_kind && file.previewable === true ? 'image' : '')
  }
  function notifyUnavailable(toast, t, file) {
    toast.open({ key: 'system.file.previewUnavailable', tone: 'info', message: t('system.file.previewUnavailable', '{name} cannot be previewed.', { name: file.name }) })
  }
  function mediaCandidate(file) {
    return /^(image|video|audio)\//i.test(String(file.type || '').trim()) ||
      /\.(avif|bmp|gif|hei[cf]|ico|jpe?g|png|svg|tiff?|webp|apng|mp4|m4v|mov|webm|ogv|avi|mkv|mpe?g|mp3|m4a|aac|oga|ogg|opus|wav|flac|aiff?|weba)$/i.test(String(file.name || ''))
  }
  function saveUrl(url, name) {
    const link = document.createElement('a')
    link.href = url
    link.download = name || 'download'
    link.rel = 'noopener'
    document.body.appendChild(link)
    try {
      link.click()
    }
    finally {
      link.remove()
    }
  }
  // Saves a blob under its stored name; the object URL is local to this tab.
  function saveBlob(blob, name) {
    const url = URL.createObjectURL(blob)
    try {
      saveUrl(url, name)
    }
    finally {
      setTimeout(() => URL.revokeObjectURL(url), 1000)
    }
  }
  return { bytes, fetchBlob, fetchMediaBlob, mediaKind, previewKind, verifiedMediaKind, mediaCandidate, notifyUnavailable, saveBlob, saveUrl }
}

/** Private blob sources for LumiLightbox; kept as previewDialog for existing imports. */
export function previewDialog(runtime) {
  const { createElement: h, useEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const tools = fileTools(runtime)
  return function FilePreview({ file, load, sourceKey = file.id, description, footer, open = true, onOpenChange, onDownload, onUnavailable, onClose }) {
    const { t } = ui.useUiText()
    const loadRef = useRef(load)
    loadRef.current = load
    const tRef = useRef(t)
    tRef.current = t
    const unavailableRef = useRef(onUnavailable)
    unavailableRef.current = onUnavailable
    const requestRef = useRef(null)
    const type = tools.previewKind(file)
    const [state, setState] = useState({})
    useEffect(() => {
      if (!open || !type) {
        setState({})
        return undefined
      }
      const controller = new AbortController()
      requestRef.current = controller
      let url
      const release = () => {
        if (url) URL.revokeObjectURL(url)
        url = undefined
      }
      setState({ sourceKey, request: controller })
      Promise.resolve()
        .then(() => {
          controller.signal.throwIfAborted()
          return loadRef.current({ signal: controller.signal, kind: type })
        })
        .then((blob) => {
          if (controller.signal.aborted) return
          if (tools.verifiedMediaKind(blob) !== type) throw unavailableMedia()
          url = URL.createObjectURL(blob)
          setState({ sourceKey, request: controller, url })
        })
        .catch((failure) => {
          if (controller.signal.aborted) return
          controller.abort()
          release()
          setState({ sourceKey, request: controller, error: failure?.message ? String(failure.message) : tRef.current('system.file.previewFailed', 'Could not load the preview') })
          if (failure?.code === 'MEDIA_PREVIEW_UNAVAILABLE') unavailableRef.current?.()
        })
      return () => {
        controller.abort()
        release()
        if (requestRef.current === controller) requestRef.current = null
      }
    }, [sourceKey, open, type])
    const current = open && state.sourceKey === sourceKey && state.request === requestRef.current ? state : {}
    const items = useMemo(() => [{
      url: current.url || '',
      alt: file.name,
      caption: description ? `${file.name} (${description})` : file.name,
      type,
    }], [current.url, file.name, description, type])
    const download = onDownload ?? footer?.props?.onClick
    if (!type) return null
    return h(ui.LumiLightbox, {
      items,
      open,
      status: current.error ? 'error' : open && !current.url ? 'loading' : undefined,
      error: current.error,
      'aria-label': file.name,
      onOpenChange: next => {
        onOpenChange?.(next)
        if (!next) onClose?.()
      },
      onDownload: download,
      onMediaError: onUnavailable,
    })
  }
}
