export function folderActionKeys(folder, permissions) {
  if (!folder) return []
  const root = String(folder.id) === '0'
  return [
    permissions.create && folder.can_create === true && 'create',
    !root && permissions.rename && folder.can_rename === true && 'rename',
    !root && permissions.delete && folder.can_delete === true && 'delete',
  ].filter(Boolean)
}

export function renameFolderBranches(branches, id, name) {
  const key = String(id)
  return Object.fromEntries(Object.entries(branches).map(([parent, rows]) => [parent,
    rows.map(row => String(row.id) === key ? { ...row, name } : row),
  ]))
}

export function removeFolderBranches(branches, id) {
  const removed = new Set([String(id)])
  const visit = key => {
    for (const row of branches[key] ?? []) {
      const child = String(row.id)
      if (removed.has(child)) continue
      removed.add(child)
      visit(child)
    }
  }
  visit(String(id))
  const next = Object.fromEntries(Object.entries(branches)
    .filter(([parent]) => !removed.has(parent))
    .map(([parent, rows]) => [parent, rows.filter(row => !removed.has(String(row.id)))]))
  return { branches: next, removed }
}
