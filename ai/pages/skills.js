// Skills management: pure-text Agent Skills with on-demand or always injection,
// reference files, and independent SKILL.md / ZIP / GitHub URL import.
const STYLE = `
.ai-skills__tools{display:flex;align-items:center;gap:var(--lumi-space-2)}
.ai-skills__form{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
.ai-skills__pair{display:grid;grid-template-columns:repeat(auto-fit,minmax(13.75rem,1fr));gap:var(--lumi-space-4)}
.ai-skills__files{display:flex;flex-direction:column;gap:var(--lumi-space-3)}
.ai-skills__file-card{display:flex;flex-direction:column;gap:var(--lumi-space-2);padding:var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-control);background:var(--lumi-surface-subtle)}
.ai-skills__file-head{display:flex;align-items:center;gap:var(--lumi-space-2)}
.ai-skills__file-head>:first-child{flex:1;min-width:0}
.ai-skills__section-head{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2)}
.ai-skills__section-head h4{margin:0;font-size:var(--lumi-fs-body);font-weight:var(--lumi-font-weight-semibold)}
.ai-skills__upload-box{display:flex;flex-direction:column;align-items:center;gap:var(--lumi-space-3);padding:var(--lumi-space-6);border:1px dashed var(--border);border-radius:var(--lumi-radius-panel);text-align:center;font-size:var(--lumi-fs-body)}
.ai-skills__muted{margin:0;color:var(--muted-foreground);font-size:var(--lumi-fs-body)}
`

const SWATCHES = ['#8b5cf6', '#3b82f6', '#6366f1', '#ec4899', '#f43f5e', '#f97316', '#eab308', '#10b981', '#14b8a6', '#06b6d4']

export default function (runtime) {
  const { createElement: h, useCallback, useEffect, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const useAccess = runtime.lumi.useAccess ?? (() => () => true)
  const failureText = (t, failure) => t('ai.error.' + (failure?.raw?.error ?? failure?.code ?? 'unknown'), failure?.message || 'Request failed')
  const fieldErrors = failure => Object.fromEntries((Array.isArray(failure?.errors) ? failure.errors : []).map(item => [item.path, item.message]))

  function SkillDrawer({ initial, editable, onClose, onSaved }) {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const [saving, setSaving] = useState(false)
    const [errors, setErrors] = useState({})
    const [values, setValues] = useState(() => ({
      name: initial?.name || '',
      slug: initial?.slug || '',
      icon: initial?.icon || 'book-open-01',
      color: initial?.color || '#8b5cf6',
      description: initial?.description || '',
      inject_mode: initial?.inject_mode || 'on_demand',
      source_type: initial?.source_type || 'manual',
      source_url: initial?.source_url || '',
      source_ref: initial?.source_ref || '',
      version: initial?.version || '',
      content: initial?.content || '',
      files: Array.isArray(initial?.files) ? initial.files.map(f => ({ path: f.path || '', content: f.content || '' })) : [],
      enabled: initial?.enabled ?? true,
    }))
    const skippedScripts = Array.isArray(initial?.skipped_scripts) ? initial.skipped_scripts : []
    const set = (k, v) => {
      setValues(cur => ({ ...cur, [k]: v }))
      setErrors(cur => (cur[k] ? { ...cur, [k]: undefined } : cur))
    }

    function addFile() {
      set('files', [...values.files, { path: 'references/guide.md', content: '' }])
    }

    function editFile(idx, patch) {
      set('files', values.files.map((item, i) => (i === idx ? { ...item, ...patch } : item)))
    }

    function removeFile(idx) {
      set('files', values.files.filter((_, i) => i !== idx))
    }

    async function save() {
      if (saving) return
      setSaving(true)
      setErrors({})
      try {
        const payload = {
          ...values,
          files: values.files.filter(f => f.path.trim() !== ''),
        }
        await lumi.getDataProvider().custom(initial?.id
          ? { url: 'ai/skills/' + initial.id, method: 'PUT', payload }
          : { url: 'ai/skills', method: 'POST', payload })
        toast.open({ tone: 'success', message: t('ai.skill.saved', 'Skill saved') })
        onSaved()
        onClose()
      }
      catch (err) {
        const fields = fieldErrors(err)
        setErrors(fields)
        if (!Object.keys(fields).length) toast.open({ tone: 'danger', message: failureText(t, err) })
      }
      finally {
        setSaving(false)
      }
    }

    return h(ui.LumiDrawer, {
      open: true,
      size: 'lg',
      title: initial?.id ? t('ai.skill.editTitle', 'Edit skill') : t('ai.skill.createTitle', 'New skill'),
      onOpenChange: next => { if (!next && !saving) onClose() },
      footerEnd: [
        h(ui.LumiButton, { key: 'cancel', label: t('ai.models.cancel', 'Cancel'), appearance: 'outline', disabled: saving, onClick: onClose }),
        editable ? h(ui.LumiButton, { key: 'save', label: t('ai.save', 'Save'), appearance: 'solid', loading: saving, onClick: save }) : null,
      ],
    },
    h('div', { className: 'ai-skills__form' },
      skippedScripts.length > 0
        ? h(ui.LumiAlert, {
            tone: 'warning',
            title: t('ai.skill.skippedScriptsTitle', 'Executable scripts skipped'),
            message: t('ai.skill.skippedScriptsDesc', 'Web server loads pure-text instructions only. Skipped: {files}', { files: skippedScripts.join(', ') }),
          })
        : null,
      h('div', { className: 'ai-skills__pair' },
        h(ui.LumiFormField, { label: t('ai.provider.name', 'Name'), required: true, error: errors.name, disabled: !editable, value: values.name, onChange: v => set('name', v) }),
        h(ui.LumiFormField, { label: t('ai.skill.slug', 'Slug'), required: true, error: errors.slug, disabled: !editable, placeholder: 'code-review', value: values.slug, onChange: v => set('slug', v) })),
      h('div', { className: 'ai-skills__pair' },
        h(ui.LumiFormField, { label: t('ai.assistant.icon', 'Icon'), error: errors.icon },
          h(ui.LumiIconPicker, { value: values.icon, color: values.color, clearable: true, disabled: !editable, onChange: v => set('icon', v || 'book-open-01') })),
        h(ui.LumiFormField, { label: t('ai.assistant.color', 'Color'), error: errors.color },
          h(ui.LumiColorSwatches, { value: values.color, swatches: SWATCHES, allowCustom: true, disabled: !editable, onChange: v => set('color', v) }))),
      h('div', { className: 'ai-skills__pair' },
        h(ui.LumiFormField, { label: t('ai.skill.injectMode', 'Mode'), error: errors.inject_mode },
          h(admin.LumiSegmented, {
            value: values.inject_mode,
            options: [
              { value: 'on_demand', label: t('ai.skill.modeOnDemand', 'On demand') },
              { value: 'always', label: t('ai.skill.modeAlways', 'Always') },
            ],
            onChange: next => { if (editable && next) set('inject_mode', next) },
          })),
        h(ui.LumiFormField, { label: t('ai.skill.version', 'Version'), disabled: !editable, placeholder: '1.0.0', value: values.version, onChange: v => set('version', v) })),
      h(ui.LumiFormField, { label: t('ai.label.description', 'Description'), disabled: !editable, value: values.description, onChange: v => set('description', v) }),
      h(ui.LumiFormField, {
        label: t('ai.skill.content', 'Instructions (Markdown)'), widget: 'Textarea', required: true, rows: 10, error: errors.content, disabled: !editable,
        value: values.content, onChange: v => set('content', v),
      }),
      h('div', { className: 'ai-skills__files' },
        h('div', { className: 'ai-skills__section-head' },
          h('h4', null, t('ai.skill.files', 'Reference files')),
          editable ? h(ui.LumiButton, { label: t('ai.skill.addFile', 'Add file'), icon: 'plus', appearance: 'outline', size: 'sm', onClick: addFile }) : null),
        values.files.length === 0
          ? h('p', { className: 'ai-skills__muted' }, t('ai.skill.noFiles', 'No reference files'))
          : values.files.map((file, idx) => h('div', { key: idx, className: 'ai-skills__file-card' },
              h('div', { className: 'ai-skills__file-head' },
                h(ui.LumiInput, { value: file.path, disabled: !editable, placeholder: 'references/guide.md', onChange: v => editFile(idx, { path: v }) }),
                editable ? h(ui.LumiButton, { icon: 'delete-02', label: t('ai.delete', 'Delete'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => removeFile(idx) }) : null),
              h(ui.LumiTextarea, { value: file.content, rows: 4, disabled: !editable, placeholder: t('ai.skill.fileContent', 'Reference content'), onChange: v => editFile(idx, { content: v }) })))),
      h(ui.LumiSwitch, { variant: 'card', label: t('ai.provider.enabled', 'Enabled'), disabled: !editable, value: Boolean(values.enabled), onChange: v => set('enabled', Boolean(v)) })))
  }

  return function Skills() {
    const lumi = runtime.lumi.useLumi()
    const toast = runtime.lumi.useToast()
    const { t } = ui.useUiText()
    const can = useAccess()
    const [rows, setRows] = useState([])
    const [loading, setLoading] = useState(true)
    const [drawer, setDrawer] = useState(null)
    const [importing, setImporting] = useState(false)
    const [importTab, setImportTab] = useState('markdown')
    const [importBusy, setImportBusy] = useState(false)
    const [markdown, setMarkdown] = useState('')
    const [importURL, setImportURL] = useState('')
    const [importToken, setImportToken] = useState('')
    const [removing, setRemoving] = useState(null)
    const zipInput = useRef(null)

    const allow = { create: can('ai.skill.create'), edit: can('ai.skill.edit'), delete: can('ai.skill.delete') }

    const load = useCallback(async () => {
      const res = await lumi.getDataProvider().custom({ url: 'ai/skills', method: 'GET' })
      const next = Array.isArray(res.data) ? res.data : []
      setRows(next)
      return next
    }, [lumi])

    useEffect(() => {
      load().catch(err => toast.open({ tone: 'danger', message: failureText(t, err) })).finally(() => setLoading(false))
    }, [load])

    useEffect(() => {
      const onMutated = () => { void load().catch(() => {}) }
      window.addEventListener('lumi:data-mutated', onMutated)
      return () => window.removeEventListener('lumi:data-mutated', onMutated)
    }, [load])

    async function openEdit(row) {
      try {
        const res = await lumi.getDataProvider().custom({ url: 'ai/skills/' + row.id, method: 'GET' })
        if (!res?.data) {
          toast.open({ tone: 'danger', message: t('ai.skill.loadFailed', 'Could not load skill') })
          return
        }
        setDrawer({ mode: 'edit', item: res.data })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
    }

    async function runImport() {
      if (importBusy) return
      if (importTab === 'zip') {
        zipInput.current?.click()
        return
      }
      setImportBusy(true)
      try {
        let res
        if (importTab === 'url') {
          res = await lumi.getDataProvider().custom({
            url: 'ai/skills/import-url',
            method: 'POST',
            payload: { url: importURL, token: importToken },
          })
        }
        else {
          res = await lumi.getDataProvider().custom({ url: 'ai/skills/import', method: 'POST', payload: { markdown } })
        }
        setImporting(false)
        setMarkdown('')
        setImportURL('')
        setImportToken('')
        setDrawer({ mode: 'create', item: res.data || {} })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
      finally {
        setImportBusy(false)
      }
    }

    async function uploadZip(event) {
      const file = event.target.files?.[0]
      event.target.value = ''
      if (!file) return
      setImportBusy(true)
      try {
        const body = new FormData()
        body.append('file', file)
        const res = await lumi.getDataProvider().custom({ url: 'ai/skills/import-zip', method: 'POST', payload: body })
        setImporting(false)
        setDrawer({ mode: 'create', item: res.data || {} })
      }
      catch (err) {
        toast.open({ tone: 'danger', message: failureText(t, err) })
      }
      finally {
        setImportBusy(false)
      }
    }

    async function toggleEnabled(row, enabled) {
      try {
        await lumi.getDataProvider().custom({ url: 'ai/skills/' + row.id, method: 'PUT', payload: { enabled: Boolean(enabled) } })
        await load()
      }
      catch (err) { toast.open({ tone: 'danger', message: failureText(t, err) }) }
    }

    async function remove(row) {
      try {
        await lumi.getDataProvider().custom({ url: 'ai/skills/' + row.id, method: 'DELETE' })
        toast.open({ tone: 'success', message: t('ai.skill.deleted', 'Skill deleted') })
        await load()
      }
      catch (err) { toast.open({ tone: 'danger', message: failureText(t, err) }) }
    }

    const columns = [
      { field: 'name', label: t('ai.provider.name', 'Name'), kind: 'entity', descriptionField: 'description', iconField: 'icon', colorField: 'color' },
      { field: 'slug', label: t('ai.skill.slug', 'Slug'), kind: 'code' },
      {
        field: 'source_type', label: t('ai.skill.source', 'Source'), kind: 'badge',
        valueMap: {
          manual: t('ai.skill.sourceManual', 'Manual'),
          github: 'GitHub',
          url: 'URL',
          zip: t('ai.skill.sourceZip', 'Archive'),
          market: t('ai.skill.sourceMarket', 'Center'),
        },
        toneMap: { manual: 'neutral', github: 'info', url: 'info', zip: 'info', market: 'brand' },
      },
      {
        field: 'inject_mode', label: t('ai.skill.injectMode', 'Mode'), kind: 'badge',
        valueMap: { on_demand: t('ai.skill.modeOnDemand', 'On demand'), always: t('ai.skill.modeAlways', 'Always') },
        toneMap: { on_demand: 'info', always: 'brand' },
      },
      { field: 'file_count', label: t('ai.skill.fileCount', 'Files') },
      { field: 'enabled', label: t('ai.provider.enabled', 'Enabled'), kind: 'switch', editable: allow.edit },
      { field: 'actions', label: t('ai.label.actions', 'Actions'), kind: 'actions' },
    ]

    const headerActions = allow.create
      ? h('div', { className: 'ai-skills__tools' },
          h(ui.LumiButton, { label: t('ai.skill.import', 'Import'), icon: 'upload', appearance: 'outline', onClick: () => { setImportTab('markdown'); setImporting(true) } }),
          h(ui.LumiButton, { label: t('ai.create', 'New'), icon: 'plus', appearance: 'solid', onClick: () => setDrawer({ mode: 'create', item: null }) }))
      : undefined

    return h(admin.LumiPage, { stack: true, ariaLabel: t('ai.skills', 'Skills') },
      h('style', { href: 'ai-skills', precedence: 'default' }, STYLE),
      h('input', { ref: zipInput, type: 'file', accept: '.zip,.skill', hidden: true, onChange: uploadZip }),
      h(admin.LumiPageHeader, {
        title: t('ai.skills', 'Skills'),
        description: t('ai.skill.pageDesc', 'Reusable pure-text instruction packs and reference docs for agents'),
        actions: headerActions,
      }),
      !loading && !rows.length
            ? h(admin.LumiEmptyState, {
                kind: 'empty',
                surface: 'dashed',
                title: t('ai.skill.empty', 'No skills yet'),
                reason: t('ai.skill.emptyHint', 'Create a skill or import from SKILL.md, ZIP, or GitHub'),
              })
            : h(admin.LumiDataGrid, {
                loading,
                rows,
                columns,
                rowKey: 'id',
                page: 1,
                pageSize: Math.max(rows.length, 20),
                total: rows.length,
                onPageChange: () => {},
                onCellEdit: ({ row, field, value }) => { if (field === 'enabled') void toggleEnabled(row, value) },
                renderRowActions: row => [
                  allow.edit ? h(ui.LumiButton, { key: 'edit', icon: 'edit', label: t('ai.edit', 'Edit'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => void openEdit(row) }) : null,
                  allow.delete ? h(ui.LumiButton, { key: 'del', icon: 'delete-02', label: t('ai.delete', 'Delete'), appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => setRemoving(row) }) : null,
                ],
              }),
      h(ui.LumiDialog, {
        open: importing,
        onOpenChange: next => { if (!importBusy) setImporting(next) },
        size: 'md',
        title: t('ai.skill.importTitle', 'Import skill'),
        confirmText: importTab === 'zip' ? undefined : t('ai.skill.parseImport', 'Import'),
        cancelText: t('ai.models.cancel', 'Cancel'),
        loading: importBusy,
        onConfirm: runImport,
      },
      h('div', { className: 'ai-skills__form' },
        h(admin.LumiSegmented, {
          fullWidth: true,
          value: importTab,
          onChange: next => { if (next) setImportTab(next) },
          options: [
            { value: 'markdown', label: t('ai.skill.tabMarkdown', 'SKILL.md') },
            { value: 'url', label: t('ai.skill.tabURL', 'GitHub / URL') },
            { value: 'zip', label: t('ai.skill.tabZip', 'ZIP / .skill') },
          ],
        }),
        importTab === 'markdown'
          ? h(ui.LumiTextarea, {
              value: markdown,
              rows: 10,
              placeholder: '---\nname: Code Review\nslug: code-review\ndescription: Review pull requests\n---\n\n# Instructions...',
              onChange: setMarkdown,
            })
          : importTab === 'url'
              ? h('div', { className: 'ai-skills__form' },
                  h(ui.LumiFormField, {
                    label: t('ai.skill.urlLabel', 'Repository or file URL'),
                    placeholder: 'owner/repo/skills/pdf',
                    value: importURL,
                    onChange: setImportURL,
                  }),
                  h(ui.LumiFormField, {
                    label: t('ai.skill.tokenLabel', 'Access token (optional)'),
                    placeholder: 'ghp_...',
                    value: importToken,
                    onChange: setImportToken,
                  }))
              : h('div', { className: 'ai-skills__upload-box' },
                  h('p', { className: 'ai-skills__muted' }, t('ai.skill.zipHint', 'Upload a .zip or .skill archive. Executable scripts are automatically skipped.')),
                  h(ui.LumiButton, {
                    label: t('ai.skill.selectZip', 'Choose file'),
                    icon: 'upload',
                    appearance: 'outline',
                    loading: importBusy,
                    onClick: () => zipInput.current?.click(),
                  })))),
      h(ui.LumiDialog, {
        open: Boolean(removing),
        onOpenChange: next => { if (!next) setRemoving(null) },
        tone: 'danger',
        title: removing ? t('ai.skill.deleteTitle', 'Delete this skill?') : '',
        description: removing ? removing.name : '',
        confirmText: t('ai.delete', 'Delete'),
        cancelText: t('ai.models.cancel', 'Cancel'),
        onConfirm: () => { const target = removing; setRemoving(null); void remove(target) },
      }),
      drawer
        ? h(SkillDrawer, {
            key: drawer.mode + ':' + (drawer.item?.id ?? 'new'),
            initial: drawer.item,
            editable: drawer.mode === 'create' ? allow.create : allow.edit,
            onClose: () => setDrawer(null),
            onSaved: () => { void load() },
          })
        : null)
  }
}
