import assert from 'node:assert/strict'
import test from 'node:test'
import { folderActionKeys, renameFolderItem, removeFolderItem } from './file-folder-tools.js'

const all = { rename: true, delete: true }
test('category actions require explicit row and session permissions; root has no mutations', () => {
  assert.deepEqual(folderActionKeys({ id: 1 }, all), [])
  assert.deepEqual(folderActionKeys({ id: 1, can_rename: 'true', can_delete: false }, all), [])
  const category = { id: 1, can_rename: true, can_delete: true }
  assert.deepEqual(folderActionKeys(category, all), ['rename', 'delete'])
  assert.deepEqual(folderActionKeys(category, { ...all, rename: false }), ['delete'])
  assert.deepEqual(folderActionKeys({ ...category, id: 0 }, all), [])
  assert.deepEqual(folderActionKeys({ ...category, id: '0' }, all), [])
})

test('renaming updates matching category without dropping permissions or unrelated items', () => {
  const source = [{ id: '1', name: 'Before', can_delete: true }, { id: '2', name: 'Other' }]
  const next = renameFolderItem(source, 1, 'After')
  assert.equal(source[0].name, 'Before')
  assert.equal(next[0].name, 'After')
  assert.equal(next[0].can_delete, true)
  assert.equal(next[1], source[1])
})

test('deleting removes only the matching category and leaves other items intact', () => {
  const source = [{ id: '1', name: 'Alpha' }, { id: '2', name: 'Beta' }]
  const next = removeFolderItem(source, 1)
  assert.deepEqual(next, [{ id: '2', name: 'Beta' }])
  assert.equal(source.length, 2)
  assert.deepEqual(removeFolderItem([{ id: '9' }], 9), [])
})
