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

async function fixture(mode, width = 900, embedded = false) {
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
  const folders = [{ id: 1, parent_id: 0, name: 'Alpha', can_create: true, can_rename: true, can_delete: true }, { id: 2, parent_id: 0, name: 'Locked', can_create: false, can_rename: false, can_delete: false }]
  const provider = {
    async getList(params) {
      calls.push(params)
      if (params.resource === 'files') return { data: [], total: 0, raw: { extra: { can_upload: false } } }
      const parent = Number(params.filters[0].value)
      return { data: folders.filter(folder => folder.parent_id === parent), raw: { extra: { can_create: true, breadcrumbs: parent ? folders.filter(folder => folder.id === parent).map(folder => ({ id: folder.id, name: folder.name })) : [] } } }
    },
    async custom(params) {
      calls.push(params)
      if (failure) throw new Error(failure)
      const id = Number(params.url.split('/')[1])
      if (params.method === 'POST') folders.push({ id: 3, ...params.payload, can_create: true, can_rename: true, can_delete: true })
      if (params.method === 'PATCH') folders.find(folder => folder.id === id).name = params.payload.name
      if (params.method === 'DELETE') folders.splice(folders.findIndex(folder => folder.id === id), 1)
      return { data: {} }
    },
  }
  const lumi = { getDataProvider: () => provider }
  const Empty = () => null
  const admin = { LumiSegmented: Empty, LumiFilterBar: Empty, LumiPageHeader: Empty, LumiEmptyState: props => h('div', null, props.title), LumiPage: props => h('main', null, props.header, props.children) }
  const runtime = { React, ui, admin, lumi: { useLumi: () => lumi, useAccess: () => () => true, useToast: () => ({ open() {} }) } }
  const Browser = mode === 'picker' ? filePicker(runtime) : fileBrowser(runtime)
  const root = createRoot(document.getElementById('app'))
  await act(async () => { root.render(h(Browser, { mode, open: true, selectedIds: ['99'], onClose: () => { closed++ }, onConfirm: ids => { selected = ids } })); await wait() })
  const click = async element => { assert.ok(element, 'interactive target exists'); await act(async () => { element.click(); await wait() }) }
  const button = (name, scope = document) => [...scope.querySelectorAll('button')].find(element => element.getAttribute('aria-label') === name || element.textContent.trim() === name)
  const action = async (key, name = 'Alpha') => {
    if (mode === 'picker') await click(button('Actions for ' + name))
    else await act(async () => {
      const row = [...document.querySelectorAll('[data-folder-id]')].find(element => element.textContent.includes(name))
      assert.ok(row)
      row.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 30, clientY: 60 }))
      await wait()
    })
    const label = key === 'create' ? 'New subfolder' : key === 'rename' ? (mode === 'picker' ? 'Rename folder' : 'Rename') : (mode === 'picker' ? 'Delete folder' : 'Delete')
    await click([...document.querySelectorAll('[role=menuitem]')].find(element => element.textContent.trim() === label))
  }
  const input = async value => {
    const element = document.querySelector('.lumi-tree__editor input, .lumi-tree__create input, [data-folder-rename] input') ?? document.querySelector('[role=dialog] input')
    assert.ok(element, 'name input exists')
    await act(async () => {
      Object.getOwnPropertyDescriptor(dom.window.HTMLInputElement.prototype, 'value').set.call(element, value)
      element.dispatchEvent(new Event('input', { bubbles: true }))
      element.dispatchEvent(new Event('change', { bubbles: true }))
      await wait()
    })
  }
  const key = async (element, value, extra = {}) => { await act(async () => { element.dispatchEvent(new KeyboardEvent('keydown', { key: value, bubbles: true, cancelable: true, ...extra })); await wait() }) }
  return { calls, folders, action, click, button, input, key, get selection() { return selected }, get closed() { return closed }, fail(value) { failure = value },
    async close() { await act(async () => root.unmount()); dom.window.close() },
  }
}

for (const mode of ['picker', 'page']) test(`real UI ${mode}: permission hiding, rejected changes, rename, create and delete`, async () => {
  const app = await fixture(mode)
  try {
    assert.equal(app.button(mode === 'picker' ? 'Actions for Locked' : 'Folder actions for Locked'), undefined)
    if (mode === 'picker') {
      await app.click(app.button('Actions for Root'))
      assert.deepEqual([...document.querySelectorAll('[role=menuitem]')].map(element => element.textContent.trim()), ['New subfolder'])
      await app.key(document.activeElement, 'Escape')
    }
    else {
      assert.equal(app.button('Folder actions for Root'), undefined)
      assert.equal(document.querySelector('.aula-fb__sub'), null)
    }
    await app.action('rename')
    await app.input('Renamed')
    app.fail('Duplicate folder name')
    await app.click(app.button('Save', document.querySelector('.lumi-tree__editor, [data-folder-rename]')))
    assert.match(document.querySelector('[role=alert]').textContent, /Duplicate folder name/)
    assert.equal(app.folders[0].name, 'Alpha')
    app.fail(null)
    await app.click(app.button('Save', document.querySelector('.lumi-tree__editor, [data-folder-rename]')))
    assert.equal(document.querySelector('.lumi-tree__editor, [data-folder-rename]'), null)
    assert.equal(app.folders[0].name, 'Renamed')
    await app.action('create', 'Renamed')
    await app.input('Child')
    await app.click(app.button(mode === 'picker' ? 'Save' : 'Create folder', document.querySelector(mode === 'picker' ? '.lumi-tree__action-panel' : '[role=dialog]')))
    assert.ok(app.calls.some(call => call.method === 'POST' && call.payload.parent_id === 1 && call.payload.name === 'Child'))
    await app.action('delete', 'Renamed')
    assert.match(document.querySelector(mode === 'picker' ? '[role=alertdialog]' : '[role=dialog]').textContent, /Only empty folders/)
    app.fail('Folder is not empty')
    await app.click(app.button('Delete', document.querySelector(mode === 'picker' ? '[role=alertdialog]' : '[role=dialog]')))
    assert.match(document.querySelector('[role=alert]').textContent, /Folder is not empty/)
    assert.equal(app.folders[0].name, 'Renamed')
    app.fail(null)
    await app.click(app.button('Delete', document.querySelector(mode === 'picker' ? '[role=alertdialog]' : '[role=dialog]')))
    assert.ok(!app.folders.some(folder => folder.id === 1))
    if (mode === 'picker') {
      await app.click(app.button('Confirm (1)'))
      assert.deepEqual(app.selection, ['99'])
      assert.equal(app.closed, 0)
    }
    for (const call of app.calls.filter(call => call.resource === 'file-folders')) {
      assert.deepEqual(call.filters.map(filter => filter.field), ['parent_id'])
      assert.ok(['0', '1'].includes(String(call.filters[0].value)))
    }
  }
  finally { await app.close() }
})

test('real narrow picker: keyboard context menu, inline Escape and root create preserve picker and drawer', async () => {
  const app = await fixture('picker', 420, true)
  try {
    await app.click(app.button('Show folders'))
    const tree = document.querySelector('[data-fb-tree]')
    assert.equal(tree.hidden, false)
    const row = app.button('Actions for Alpha').closest('[role=treeitem]')
    await act(async () => row.focus())
    await app.key(row, 'F10', { shiftKey: true })
    await app.click([...document.querySelectorAll('[role=menuitem]')].find(element => element.textContent === 'Rename folder'))
    await app.key(document.querySelector('.lumi-tree__editor input'), 'Escape')
    assert.equal(document.querySelector('.lumi-tree__editor'), null)
    assert.equal(tree.hidden, false)
    assert.equal(app.closed, 0)
    assert.ok(!app.calls.some(call => call.method === 'PATCH'))
    await app.action('create', 'Root')
    await app.input('Root child')
    await app.click(app.button('Save', document.querySelector('.lumi-tree__action-panel')))
    assert.ok(app.calls.some(call => call.method === 'POST' && call.payload.parent_id === 0 && call.payload.name === 'Root child'))
    assert.equal(tree.hidden, false)
    assert.equal(app.closed, 0)
  }
  finally { await app.close() }
})

test('real picker preserves current folder, expansions and focus; deleting current folder returns to its parent', async () => {
  const app = await fixture('picker')
  try {
    const rootRow = app.button('Actions for Root').closest('[role=treeitem]')
    await app.click(app.button('Actions for Alpha').closest('[role=treeitem]').querySelector('.lumi-tree__row'))
    assert.equal(app.button('Actions for Alpha').closest('[role=treeitem]').getAttribute('aria-selected'), 'true')
    const expanded = rootRow.getAttribute('aria-expanded')
    await app.action('rename')
    await app.input('Current renamed')
    await app.click(app.button('Save', document.querySelector('.lumi-tree__editor')))
    const currentRow = app.button('Actions for Current renamed').closest('[role=treeitem]')
    assert.equal(currentRow.getAttribute('aria-selected'), 'true')
    assert.equal(rootRow.getAttribute('aria-expanded'), expanded)
    assert.equal(document.activeElement, currentRow)
    await app.action('create', 'Root')
    await app.input('Sibling')
    await app.click(app.button('Save', document.querySelector('.lumi-tree__action-panel')))
    assert.equal(currentRow.getAttribute('aria-selected'), 'true')
    assert.equal(rootRow.getAttribute('aria-expanded'), expanded)
    await app.action('delete', 'Current renamed')
    await app.click(app.button('Delete', document.querySelector('[role=alertdialog]')))
    assert.equal(rootRow.getAttribute('aria-selected'), 'true')
    assert.equal(app.button('Actions for Current renamed'), undefined)
    await app.click(app.button('Confirm (1)'))
    assert.deepEqual(app.selection, ['99'])
  }
  finally { await app.close() }
})

test('real management-page overflow menu exposes only the permitted folder operations', async () => {
  const app = await fixture('page')
  try {
    const trigger = app.button('Folder actions for Alpha')
    assert.ok(trigger)
    await act(async () => { trigger.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 })); await wait() })
    assert.deepEqual([...document.querySelectorAll('[role=menuitem]')].map(element => element.textContent.trim()), ['New subfolder', 'Rename', 'Delete'])
    await app.key(document.activeElement, 'Escape')
    assert.equal(document.querySelector('[role=menu]'), null)
  }
  finally { await app.close() }
})

test('real management-page shows breadcrumb in page header only inside subfolders and returns to root on click', async () => {
  const app = await fixture('page')
  try {
    assert.equal(document.querySelector('.aula-fb__sub'), null)
    assert.equal(document.querySelector('.aula-fb__header-crumbs'), null)
    await app.click(document.querySelector('[data-fb-folder="1"]'))
    const crumbs = document.querySelector('.aula-fb__header-crumbs')
    assert.ok(crumbs)
    assert.deepEqual([...crumbs.querySelectorAll('[data-slot="breadcrumb-item"]')].map(el => el.textContent.trim()), ['File library', 'Alpha'])
    await app.click(app.button('File library', crumbs))
    assert.equal(document.querySelector('.aula-fb__header-crumbs'), null)
    assert.ok(document.querySelector('[data-fb-folder="1"]'))
  }
  finally { await app.close() }
})
