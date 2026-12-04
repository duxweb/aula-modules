// The public form uses the same Lumi providers as the admin, with its own page layout.
export default function publicShell(runtime) {
  const h = runtime.React.createElement
  return {
    shell: function FormShell({ children }) {
      return h(
        'main',
        { style: { maxWidth: '56rem', margin: '0 auto', padding: 'clamp(1rem, 4vw, 3rem)' } },
        children,
      )
    },
  }
}
