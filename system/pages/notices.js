// Supply the same day and night landscapes as the account page.
export default function (runtime) {
  const { React: { createElement: h }, admin } = runtime
  return function NoticesPage() {
    return h(admin.LumiNoticesPage, {
      cover: '/admin/brand/profile-light.webp',
      coverDark: '/admin/brand/profile-dark.webp',
    })
  }
}
