export function folderActionKeys(folder, permissions) {
  if (!folder) return []
  if (String(folder.id) === '0') return []
  return [
    permissions.rename && folder.can_rename === true && 'rename',
    permissions.delete && folder.can_delete === true && 'delete',
  ].filter(Boolean)
}

export function renameFolderItem(list, id, name) {
  const key = String(id)
  return (list ?? []).map(row => String(row.id) === key ? { ...row, name } : row)
}

export function removeFolderItem(list, id) {
  const key = String(id)
  return (list ?? []).filter(row => String(row.id) !== key)
}
