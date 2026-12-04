import attachments from './attachments.js'

export { libraryPicker } from './attachments.js'

export default (runtime) => {
  const Attachments = attachments(runtime)
  return {
    upload: { sign: { url: '/upload/sign', complete: '/upload/complete' } },
    // Spec element: { "type": "SystemAttachments", "props": { "resource": "...", "id": { "$state": "/drawer/id" } } }
    components: {
      SystemAttachments: ({ props }) => runtime.React.createElement(Attachments, props),
    },
  }
}
