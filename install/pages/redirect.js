// The installer is a standalone page; the admin shell only forwards to it.
export default runtime => function InstallRedirect() {
  runtime.React.useEffect(() => { window.location.replace('/install') }, [])
  return null
}
