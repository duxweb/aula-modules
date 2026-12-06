import assert from 'node:assert/strict'
import test from 'node:test'
import { createRequire } from 'node:module'
import * as browserModule from './file-browser.js'
import * as pickerModule from './file-picker.js'

const fileBrowser = browserModule.fileBrowser ?? browserModule.default.fileBrowser
const filePicker = pickerModule.libraryPicker ?? pickerModule.default.libraryPicker

const require = createRequire(new URL('../../../dux-js/packages/ui/package.json', import.meta.url))
const React = require('react')
const { JSDOM } = require('jsdom')
const { act, createElement: h } = React
const wait = () => new Promise(resolve => setTimeout(resolve, 25))
let createRoot, ui

async function fixture(mode, width = 900, embedded = false, initialFiles = []) {
  const dom = new JSDOM(embedded ? '<div role="dialog"><div id="app"></div></div>' : '<div id="app"></div>', { url: 'http://localhost/', pretendToBeVisual: true })
  for (const key of ['window', 'document', 'HTMLElement', 'HTMLInputElement', 'HTMLButtonElement', 'Element', 'Node', 'Event', 'KeyboardEvent', 'MouseEvent', 'CustomEvent', 'MutationObserver', 'SVGElement', 'DocumentFragment', 'DOMException']) globalThis[key] = dom.window[key]
  for (const key of Object.getOwnPropertyNames(dom.window).filter(key => /^(HTML|SVG).*Element$/.test(key) || key === 'NodeFilter')) globalThis[key] = dom.window[key]
  Object.defineProperty(globalThis, 'navigator', { value: dom.window.navigator, configurable: true })
  globalThis.getComputedStyle = dom.window.getComputedStyle.bind(dom.window)
  globalThis.requestAnimationFrame = dom.window.requestAnimationFrame.bind(dom.window)
  globalThis.cancelAnimationFrame = dom.window.cancelAnimationFrame.bind(dom.window)
  globalThis.IS_REACT_ACT_ENVIRONMENT = true
  Object.defineProperty(dom.window.HTMLElement.prototype, 'clientWidth', { get: () => width })
  dom.window.HTMLElement.prototype.scrollIntoView = () => {}
  globalThis.ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  createRoot ??= require('react-dom/client').createRoot
  ui ??= await import('../../../dux-js/packages/ui/dist/index.js')
  const calls = []
  let failure = null, selected, closed = 0
  let nextId = 3
  const folders = [
    { id: 1, parent_id: 0, name: 'Alpha', can_create: false, can_rename: true, can_delete: true, can_move_in: true },
    { id: 2, parent_id: 0, name: 'Locked', can_create: false, can_rename: false, can_delete: false, can_move_in: false },
  ]
  const files = initialFiles.map(file => ({ ...file }))
  const provider = {
    async getList(params) {
      calls.push(params)
      if (params.resource === 'files') return { data: files.map(file => ({ ...file })), total: files.length, raw: { extra: { can_upload: true } } }
      return { data: folders.map(f => ({ ...f })), raw: { extra: { can_create: true, can_upload: true, can_move_in: true, breadcrumbs: [] } } }
    },
    async deleteOne(params) {
      calls.push({ method: 'DELETE_ONE', ...params })
      const index = files.findIndex(file => String(file.id) === String(params.id))
      if (index >= 0) files.splice(index, 1)
      return { data: { ok: true } }
    },
    async custom(params) {
      calls.push(params)
      if (failure) throw new Error(failure)
      if (params.url.startsWith('files/') && params.method === 'PATCH') {
        const fileId = decodeURIComponent(params.url.split('/')[1])
        const row = files.find(file => String(file.id) === fileId)
        if (row && params.payload.folder_id !== undefined) row.folder_id = params.payload.folder_id
        return { data: row ?? {} }
      }
      const id = Number(params.url.split('/')[1])
      if (params.method === 'POST') {
        const created = { id: nextId++, parent_id: 0, name: params.payload.name, can_create: false, can_rename: true, can_delete: true, can_move_in: true }
        folders.push(created)
        return { data: created }
      }
      if (params.method === 'PATCH') {
        const row = folders.find(folder => folder.id === id)
        if (row) row.name = params.payload.name
        return { data: row }
      }
      if (params.method === 'DELETE') {
        const index = folders.findIndex(folder => folder.id === id)
        if (index >= 0) folders.splice(index, 1)
        return { data: { ok: true } }
      }
      return { data: {} }
    },
  }
  const lumi = { getDataProvider: () => provider }
  const Empty = () => null
  const admin = { LumiSegmented: Empty, LumiFilterBar: Empty, LumiPageHeader: Empty, LumiEmptyState: props => h('div', null, props.title), LumiPage: props => h('main', null, props.header, props.children) }
  const runtime = { React, ui, admin, lumi: { useLumi: () => lumi, useAccess: () => () => true, useToast: () => ({ open() {} }) } }
  const Browser = mode === 'picker' ? filePicker(runtime) : fileBrowser(runtime)
  const root = createRoot(document.getElementById('app'))
  await act(async () => { root.render(h(Browser, { mode, open: true, allowUpload: true, selectedIds: ['99'], onClose: () => { closed++ }, onConfirm: ids => { selected = ids } })); await wait() })
  const click = async element => { assert.ok(element, 'interactive target exists'); await act(async () => { element.click(); await wait() }) }
  const button = (name, scope = document) => [...scope.querySelectorAll('button')].find(element => element.getAttribute('aria-label') === name || element.textContent.trim() === name)
  const categoryRow = id => document.querySelector(`[data-category-id="${id}"]`)
  const topDialog = () => [...document.querySelectorAll('[role=dialog]')].at(-1)
  const input = async value => {
    const element = document.querySelector('[data-folder-rename] input') ?? topDialog()?.querySelector('input[name="name"], input:not([type="search"])')
    assert.ok(element, 'name input exists')
    await act(async () => {
      Object.getOwnPropertyDescriptor(dom.window.HTMLInputElement.prototype, 'value').set.call(element, value)
      element.dispatchEvent(new Event('input', { bubbles: true }))
      element.dispatchEvent(new Event('change', { bubbles: true }))
      await wait()
    })
  }
  const key = async (element, value, extra = {}) => { await act(async () => { element.dispatchEvent(new KeyboardEvent('keydown', { key: value, bubbles: true, cancelable: true, ...extra })); await wait() }) }
  return { calls, folders, files, categoryRow, topDialog, click, button, input, key, get selection() { return selected }, get closed() { return closed }, fail(value) { failure = value },
    async close() { await act(async () => root.unmount()); dom.window.close() },
  }
}

for (const mode of ['picker', 'page']) test(`unified ${mode}: flat category sidebar CRUD, permissions, filtering and delete fallback`, async () => {
  const app = await fixture(mode)
  try {
    // Sidebar renders All files (default active), Uncategorized, and flat categories
    const sidebar = document.querySelector('[data-fb-sidebar]')
    assert.ok(sidebar && sidebar.hidden === false)
    assert.equal(app.categoryRow('all').hasAttribute('data-active'), true)
    assert.ok(app.categoryRow('0'))
    assert.ok(app.categoryRow('1'))
    assert.ok(app.categoryRow('2'))

    // Initial files call omits folder_id for 'All files'
    const firstFilesCall = app.calls.find(call => call.resource === 'files')
    assert.deepEqual(firstFilesCall.filters, [])

    // Locked category exposes no rename/delete actions; Alpha exposes both
    assert.equal(app.categoryRow('2').querySelector('[data-category-action]'), null)
    assert.ok(app.categoryRow('1').querySelector('[data-category-action="rename"]'))
    assert.ok(app.categoryRow('1').querySelector('[data-category-action="delete"]'))

    // Selecting Uncategorized passes folder_id=0; selecting Alpha passes folder_id=1
    await app.click(app.categoryRow('0').querySelector('.aula-fb__cat-btn'))
    assert.equal(app.categoryRow('0').hasAttribute('data-active'), true)
    assert.ok(app.calls.some(call => call.resource === 'files' && call.filters.some(f => f.field === 'folder_id' && f.value === '0')))

    await app.click(app.categoryRow('1').querySelector('.aula-fb__cat-btn'))
    assert.equal(app.categoryRow('1').hasAttribute('data-active'), true)
    assert.ok(app.calls.some(call => call.resource === 'files' && call.filters.some(f => f.field === 'folder_id' && f.value === '1')))

    // Inline rename with error recovery
    await app.click(app.categoryRow('1').querySelector('[data-category-action="rename"]'))
    await app.input('Renamed')
    app.fail('Duplicate category name')
    await app.click(app.button('Save', document.querySelector('[data-folder-rename]')))
    assert.match(document.querySelector('[role=alert]').textContent, /Duplicate category name/)
    assert.equal(app.folders[0].name, 'Alpha')
    app.fail(null)
    await app.click(app.button('Save', document.querySelector('[data-folder-rename]')))
    assert.equal(document.querySelector('[data-folder-rename]'), null)
    assert.equal(app.folders[0].name, 'Renamed')
    assert.equal(app.categoryRow('1').hasAttribute('data-active'), true)

    // Create top-level category via sidebar '+' button (always parent_id: 0)
    await app.click(app.button('New category', sidebar))
    await app.input('Banners')
    await app.click(app.button('Create', app.topDialog()))
    assert.ok(app.calls.some(call => call.method === 'POST' && call.payload.parent_id === 0 && call.payload.name === 'Banners'))

    // Delete active category: notice explains files move to Uncategorized, and selection returns to 'all'
    await app.click(app.categoryRow('1').querySelector('[data-category-action="delete"]'))
    assert.match(app.topDialog().textContent, /Uncategorized/)
    await app.click(app.button('Delete', app.topDialog()))
    assert.equal(app.categoryRow('1'), null)
    assert.equal(app.categoryRow('all').hasAttribute('data-active'), true)

    if (mode === 'picker') {
      await app.click(app.button('Confirm (1)'))
      assert.deepEqual(app.selection, ['99'])
      assert.equal(app.closed, 0)
    }

    // All file-folders calls strictly query parent_id=0
    for (const call of app.calls.filter(call => call.resource === 'file-folders')) {
      assert.deepEqual(call.filters.map(filter => filter.field), ['parent_id'])
      assert.equal(String(call.filters[0].value), '0')
    }
  }
  finally { await app.close() }
})

test('narrow picker: drawer toggle, inline rename Escape preserves drawer and picker', async () => {
  const app = await fixture('picker', 420, true)
  try {
    const sidebar = document.querySelector('[data-fb-sidebar]')
    assert.equal(sidebar.hidden, true)
    await app.click(app.button('Show categories'))
    assert.equal(sidebar.hidden, false)
    await app.click(app.categoryRow('1').querySelector('[data-category-action="rename"]'))
    await app.key(document.querySelector('[data-folder-rename] input'), 'Escape')
    assert.equal(document.querySelector('[data-folder-rename]'), null)
    assert.equal(sidebar.hidden, false)
    assert.equal(app.closed, 0)
    assert.ok(!app.calls.some(call => call.method === 'PATCH'))
  }
  finally { await app.close() }
})

test('page mode multi-select: checkboxes, floating selection bar, select all, batch move and batch delete', async () => {
  const app = await fixture('page', 900, false, [
    { id: 'f1', name: 'one.png', type: 'image/png', size: 1024, folder_id: 0, writable: true, created_at: '2026-01-01T00:00:00Z' },
    { id: 'f2', name: 'two.png', type: 'image/png', size: 2048, folder_id: 0, writable: true, created_at: '2026-01-01T00:00:00Z' },
    { id: 'f3', name: 'readonly.png', type: 'image/png', size: 512, folder_id: 0, writable: false, created_at: '2026-01-01T00:00:00Z' },
  ])
  try {
    // Initially no floating batch bar; writable items have checkbox, read-only does not
    assert.equal(document.querySelector('[data-fb-batch]'), null)
    assert.ok(document.querySelector('[data-fb-select="f1"]'))
    assert.ok(document.querySelector('[data-fb-select="f2"]'))
    assert.equal(document.querySelector('[data-fb-select="f3"]'), null)

    // Select first file -> floating LumiSelectionBar appears with count 1
    await app.click(document.querySelector('[data-fb-select="f1"]'))
    const batch = document.querySelector('[data-fb-batch]')
    assert.ok(batch)
    assert.ok(batch.querySelector('[data-slot="selection-bar"]'))
    assert.match(batch.querySelector('[data-slot="selection-count"]').textContent, /1/)

    // Click Select all -> both writable files selected (count 2)
    await app.click(app.button('Select all', batch))
    assert.match(batch.querySelector('[data-slot="selection-count"]').textContent, /2/)

    // Batch move to category Alpha (id=1)
    await app.click(app.button('Move to category', batch))
    const moveDialog = app.topDialog()
    assert.ok(moveDialog)
    await app.click([...moveDialog.querySelectorAll('[role=option]')].find(el => el.textContent.includes('Alpha')))
    await app.click(app.button('Move', moveDialog))
    assert.equal(app.files.find(f => f.id === 'f1').folder_id, 1)
    assert.equal(app.files.find(f => f.id === 'f2').folder_id, 1)
    assert.equal(document.querySelector('[data-fb-batch]'), null)

    // Select both again and batch delete
    await app.click(document.querySelector('[data-fb-select="f1"]'))
    await app.click(document.querySelector('[data-fb-select="f2"]'))
    await app.click(app.button('Delete', document.querySelector('[data-fb-batch]')))
    await app.click(app.button('Delete', app.topDialog()))
    assert.deepEqual(app.files.map(f => f.id), ['f3'])
    assert.equal(document.querySelector('[data-fb-batch]'), null)
  }
  finally { await app.close() }
})
