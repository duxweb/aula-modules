const STYLE = `
.aula-profile{container:profile / inline-size;width:min(100%,1020px);margin:12px auto 24px;overflow-wrap:anywhere;color:var(--foreground)}
.aula-profile section{min-width:0;border:1px solid var(--lumi-card-border,var(--border));border-radius:16px;background:var(--card);overflow:hidden}
.aula-profile .cover{height:clamp(138px,19cqw,190px);background:#bfdaf7 url('/admin/brand/profile-light.webp') 60% center/cover}
[data-theme=dark] .aula-profile .cover{background:#253a5c url('/admin/brand/profile-dark.webp') 60% center/cover}
.aula-profile .identity{display:flex;align-items:center;gap:22px;padding:0 32px 24px}
.aula-profile .portrait{margin-top:-30px;border:5px solid var(--card);border-radius:50%}
.aula-profile .portrait [data-slot=avatar]{width:100px;height:100px}
.aula-profile .identity>div{flex:1;min-width:0;padding-top:22px}
.aula-profile h1{margin:0 0 4px;font-size:24px;font-weight:600;letter-spacing:-.035em}
.aula-profile .identity>button{margin-top:22px}
.aula-profile :is(dt,small,.handle){font-size:14px;color:var(--muted-foreground)}
.aula-profile .panels{display:grid;grid-template-columns:1fr 1.1fr;gap:20px;margin-top:20px}
.aula-profile .panels section{display:flex;flex-direction:column;padding:0 clamp(18px,3cqw,30px)}
.aula-profile h2{margin:24px 0 14px;font-size:18px;font-weight:var(--lumi-font-weight-normal)}
.aula-profile dl{margin:0 0 10px}
.aula-profile dl>div,.aula-profile footer,.aula-profile dd,.aula-profile .device{display:flex;align-items:center;gap:10px;min-height:55px}
.aula-profile dt{width:34%;flex:none}
.aula-profile dd{margin:0;font-size:15px;min-width:0}
.aula-profile footer{border-top:1px solid var(--border);justify-content:space-between;margin-top:auto;min-height:62px}
.aula-profile footer button,.aula-profile dd button{cursor:pointer;color:var(--lumi-text-info);padding:5px 0;font-size:14px}
.aula-profile footer button:hover{text-decoration:underline}
.aula-profile dd button{color:var(--muted-foreground);padding:6px}
.aula-profile .devices{max-height:236px;overflow:auto;margin-bottom:10px}
.aula-profile .device{min-height:76px;gap:14px;font-size:15px}
.aula-profile .device+.device{border-top:1px solid var(--border)}
.aula-profile .device>span{display:grid;place-items:center;width:40px;height:40px;border-radius:11px;background:var(--muted);flex:none}
.aula-profile .device small{display:block;font-size:13px;margin-top:4px}
.aula-profile .device b{display:inline-block;margin-inline-start:10px;padding:2px 8px;border-radius:6px;background:color-mix(in srgb,var(--lumi-text-success) 10%,transparent);color:var(--lumi-text-success);font-weight:var(--lumi-font-weight-normal);font-size:12px}
@container profile (width < 660px){.aula-profile .panels{grid-template-columns:1fr;gap:14px;margin-top:14px}.aula-profile dl>div,.aula-profile dd{min-height:44px}.aula-profile footer{min-height:54px}.aula-profile h2{margin:18px 0 6px}}
@container profile (width < 520px){.aula-profile .identity{display:grid;grid-template-columns:1fr auto;gap:8px;padding:0 18px 18px}.aula-profile .portrait{justify-self:start}.aula-profile .portrait [data-slot=avatar]{width:76px;height:76px}.aula-profile .identity>button{grid-column:2;grid-row:1;margin:0}.aula-profile .identity>div{grid-column:1/-1;padding:0}.aula-profile .device{gap:9px;font-size:14px}.aula-profile .device>span{width:32px;height:32px}.aula-profile .device b{margin-inline-start:5px}}
`

export default function (runtime) {
  const { React: { createElement: h, useState }, admin, ui, lumi } = runtime
  const endpoint = 'me/profile'
  return function ProfilePage() {
    const { t } = ui.useUiText()
    const app = lumi.useLumi()
    const toast = lumi.useToast()
    const [devicePage, setDevicePage] = useState(1)
    const me = lumi.useCustom({ url: endpoint + '?devicePage=' + devicePage, method: 'GET' })
    const user = me.data?.data
    const [dialog, setDialog] = useState('')
    const [draft, setDraft] = useState({})
    const [error, setError] = useState('')
    const [busy, setBusy] = useState(false)
    const state = me.isPending ? { kind: 'loading' } : me.error || !user ? {
      kind: 'error', title: t('system.profile.failed', 'Could not load your profile'), reason: me.error?.message || '',
      nextStep: t('system.profile.hint', 'Check your connection and try again'),
      actionLabel: t('system.profile.retry', 'Retry'), onAction: () => void me.refetch(),
    } : undefined
    if (state) return h(admin.LumiPage, { state })
    const actions = {
      edit: t('system.profile.edit', 'Edit profile'),
      password: t('system.profile.change', 'Change password'),
      revoke: t('system.profile.other', 'Sign out other devices'),
    }
    function open(kind) {
      setError('')
      setDraft(kind === 'edit' ? { name: user.name, avatar: user.avatar } : {})
      setDialog(kind)
    }
    const set = key => value => setDraft(old => ({ ...old, [key]: value || '' }))
    const input = (key, label, autoComplete) => h('label', { style: { display: 'grid', gap: 7 } }, label,
      h(ui.LumiInput, { value: draft[key] || '', type: autoComplete ? 'password' : 'text', autoComplete, onChange: set(key) }))
    async function save() {
      if (busy) return
      const password = dialog === 'password'
      const revoke = dialog === 'revoke'
      if (password && draft.password !== draft.confirm) return setError(t('system.profile.mismatch', 'The new passwords do not match'))
      if (password && (!draft.current || !draft.password || Array.from(draft.password).length < 6)) return setError(t('system.profile.passwordHint', 'Use at least 6 characters and no more than 72 bytes'))
      if (dialog === 'edit' && !draft.name.trim()) return setError(t('system.profile.invalid', 'Enter a valid display name and avatar'))
      setBusy(true)
      try {
        await app.getDataProvider().custom({
          url: endpoint + (password ? '/password' : revoke ? '/sign-out-others' : ''), method: revoke ? 'POST' : 'PUT',
          payload: password ? { current: draft.current, password: draft.password } : draft,
        })
        open('')
        if (dialog === 'edit') { window.location.reload(); return }
        setDevicePage(1)
        await me.refetch()
        toast.open({ tone: 'success', message: t('system.profile.saved', 'Changes saved') })
      } catch (e) {
        setError(e.message || t('system.profile.saveFailed', 'Could not save changes'))
      } finally { setBusy(false) }
    }
    async function copy() {
      try {
        await navigator.clipboard.writeText(String(user.id))
        toast.open({ tone: 'success', message: t('system.profile.copied', 'Account ID copied') })
      } catch { toast.open({ tone: 'info', message: t('system.profile.copyFailed', 'Select the ID to copy it manually') }) }
    }
    const devices = user.devices
    const row = (label, ...content) => h('div', null, h('dt', null, label), h('dd', null, ...content))
    const action = kind => h('button', { type: 'button', onClick: () => open(kind) }, actions[kind])
    return h(admin.LumiPage, null,
      h('style', { href: 'aula-profile', precedence: 'default' }, STYLE),
      h('div', { className: 'aula-profile', 'aria-label': t('system.profile.title', 'Profile') },
        h('section', null, h('div', { className: 'cover' }), h('div', { className: 'identity' },
          h(ui.LumiAvatar, { className: 'portrait', name: user.name || user.username, src: user.avatar }),
          h('div', null, h('h1', null, user.name || user.username), h('span', { className: 'handle' }, '@' + user.username)),
          h(ui.LumiButton, { label: actions.edit, icon: 'pencil-edit-02', appearance: 'outline', onClick: () => open('edit') }))),
        h('div', { className: 'panels' },
          h('section', null, h('h2', null, t('system.profile.info', 'Account information')),
            h('dl', null, row(t('system.field.username', 'Username'), user.username),
              row(t('system.profile.id', 'Account ID'), user.id, h('button', { type: 'button', 'aria-label': t('system.profile.copy', 'Copy account ID'), onClick: copy }, h(ui.LumiIcon, { name: 'copy-01', size: 15 }))),
              row(t('system.field.role_id', 'Role'), user.superuser ? t('system.profile.superuser', 'Super administrator') : user.role || '—'),
              row(t('system.field.created_at', 'Created'), new Date(user.created).toLocaleDateString())),
            h('footer', null, h('small', null, t('lumi.login.password', 'Password')), action('password'))),
          h('section', null, h('h2', null, t('system.profile.devices', 'Signed-in devices')),
            h('div', { className: 'devices' }, devices.map((item, index) => h('div', { key: index, className: 'device' },
              h('span', null, h(ui.LumiIcon, { name: /iOS|Android|iPad/.test(item.device) ? 'smart-phone-01' : 'computer', size: 21 })),
              h('div', null, item.device || t('system.profile.unknown', 'Other browser'), item.current && h('b', null, t('system.profile.current', 'This device')),
                h('small', null, item.signed_in ? t('system.profile.signedIn', 'Signed in') : t('system.profile.expires', 'Expires'), ' ', new Date((item.signed_in || item.expires) * 1000).toLocaleString()))))),
            user.other_devices > user.device_page_size && h(ui.LumiPagination, {
              page: devicePage, pageSize: user.device_page_size, total: user.other_devices, variant: 'simple',
              showTotal: false, onPageChange: setDevicePage, ariaLabel: t('system.profile.devices', 'Signed-in devices'),
            }),
            h('footer', null, user.other_devices ? action('revoke') : h('small', null, t('system.profile.noOthers', 'No other devices are signed in')))))),
      dialog && h(ui.LumiDialog, { open: true, title: actions[dialog], loading: busy, onCancel: () => open(''), onConfirm: save,
        confirmText: dialog === 'revoke' ? actions.revoke : t('system.action.save', 'Save'), cancelText: t('system.action.cancel', 'Cancel') },
        h(ui.LumiStack, { gap: 'lg' },
          dialog === 'edit' ? h(ui.LumiAvatarPicker, { seed: draft.name, value: draft.avatar, onChange: set('avatar') }) : null,
          dialog === 'edit' ? input('name', t('system.profile.name', 'Display name')) : null,
          dialog === 'password' ? input('current', t('system.profile.old', 'Current password'), 'current-password') : null,
          dialog === 'password' ? input('password', t('system.profile.new', 'New password'), 'new-password') : null,
          dialog === 'password' ? input('confirm', t('system.profile.confirm', 'Confirm new password'), 'new-password') : null,
          dialog !== 'edit' && h('p', null, t('system.profile.keep', 'You will stay signed in on this device. Other devices will need to sign in again.')),
          error && h('p', { role: 'alert', style: { color: 'var(--destructive)' } }, error))))
  }
}
