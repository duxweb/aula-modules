import assert from 'node:assert/strict'
import test from 'node:test'
import { folderActionKeys, renameFolderBranches, removeFolderBranches } from './file-folder-tools.js'

const all = { create: true, rename: true, delete: true }
test('folder actions require explicit row and session permissions; root is create-only', () => {
  assert.deepEqual(folderActionKeys({ id: 1 }, all), [])
  assert.deepEqual(folderActionKeys({ id: 1, can_create: 1, can_rename: 'true', can_delete: false }, all), [])
  const folder = { id: 1, can_create: true, can_rename: true, can_delete: true }
  assert.deepEqual(folderActionKeys(folder, all), ['create', 'rename', 'delete'])
  assert.deepEqual(folderActionKeys(folder, { ...all, rename: false }), ['create', 'delete'])
  assert.deepEqual(folderActionKeys({ ...folder, id: 0 }, all), ['create'])
  assert.deepEqual(folderActionKeys({ ...folder, id: '0', can_create: false }, all), [])
})

test('renaming updates loaded branches without dropping permissions or unrelated nodes', () => {
  const source = { 0: [{ id: '1', name: 'Before', can_delete: true }, { id: '2', name: 'Other' }], 1: [{ id: '3', name: 'Child' }] }
  const next = renameFolderBranches(source, 1, 'After')
  assert.equal(source[0][0].name, 'Before')
  assert.equal(next[0][0].name, 'After')
  assert.equal(next[0][0].can_delete, true)
  assert.equal(next[0][1], source[0][1])
  assert.equal(next[1][0], source[1][0])
  assert.deepEqual(Object.keys(next), ['0', '1'])
})

test('deleting removes only the known subtree and leaves other loaded branches intact', () => {
  const source = { 0: [{ id: '1' }, { id: '2' }], 1: [{ id: '3' }], 3: [], 2: [{ id: '4' }] }
  const next = removeFolderBranches(source, 1)
  assert.deepEqual([...next.removed], ['1', '3'])
  assert.deepEqual(next.branches, { 0: [{ id: '2' }], 2: [{ id: '4' }] })
  assert.equal(source[0].length, 2)
  assert.deepEqual(removeFolderBranches({ 0: [{ id: '9' }] }, 9).branches, { 0: [] })
})
