package admin_test

import (
	"os/exec"
	"testing"
)

// Exercise the module without a browser, server, or database. Capture the
// props handed to the host and drive the reader with deferred provider calls.
func TestDocumentsReader(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required to run the document reader test")
	}
	cmd := exec.CommandContext(t.Context(), node, "--input-type=module", "-e", `
import assert from 'node:assert/strict'
import createPage from './documents.js'
import { createDocumentReader } from './document-reader.js'

const host = new Proxy({}, { get: (_, name) => name })
const t = (_, fallback, params) => fallback.replace(/\{(\w+)\}/g, (_, key) => params[key])
const tick = () => new Promise(resolve => setImmediate(resolve))
const requests = []
const provider = { custom: opts => new Promise((resolve, reject) => requests.push({ ...opts, resolve, reject })) }
const lumi = { getDataProvider: () => provider }
const query = { knowledge_base_id: '7', lang: 'en-US' }
let pathname = '/admin/knowledge/documents'
let bases = [{ id: 7, name: 'Manuals' }, { id: 9, name: 'Reports' }]
let lastQuery, navigation, permitted = true, denied, docsEnabled
const doc = { id: 45, title: 'Notes', knowledge_base_id: 7, enabled: false, status: 'ready', source_type: 'qa', chunk_count: 101, char_count: 146 }
const runtime = {
  admin: host, ui: { useUiText: () => ({ t }), LumiEmpty: 'empty', LumiButton: 'button', LumiDialog: 'dialog', LumiBadge: 'badge', LumiAlert: 'alert' },
  lumi: {
    useLumi: () => lumi, useToast: () => ({}), useLocale: () => 'en-US',
    useAccess: () => key => permitted && key !== denied,
    useParsedLocation: () => ({ pathname, query }),
    useNavigation: () => ({ go: value => { navigation = value } }),
    useCustom(opts) {
      if (opts.url === 'knowledge-bases') return { data: { data: bases } }
      docsEnabled = opts.enabled !== false
      lastQuery = opts.query
      return { data: { data: [doc], raw: { meta: { total: 63 } } }, isSuccess: true }
    },
  },
}
globalThis.window = new EventTarget()
function mount(factory) {
  const state = [], effects = []
  let i, j
  runtime.React = {
    createElement: (type, props, ...children) => ({ type, props, children }),
    useRef: current => ({ current }), useMemo: fn => fn(), useCallback: fn => fn,
    useState(initial) {
      const k = i++
      if (!(k in state)) state[k] = typeof initial === 'function' ? initial() : initial
      return [state[k], v => { state[k] = typeof v === 'function' ? v(state[k]) : v }]
    },
    useEffect(fn, deps) {
      const k = j++, prev = effects[k]
      if (prev && deps.every((v, n) => v === prev.deps[n])) return
      prev?.cleanup?.()
      effects[k] = { deps, cleanup: fn() }
    },
  }
  const render = factory(runtime)
  return { render: props => { i = j = 0; return render(props) }, close: () => effects.forEach(e => e.cleanup?.()) }
}
const page = mount(createPage)
const list = () => page.render({ params: {}, query }).children[1].props
let props = list()
assert.equal(props.results.type, 'LumiContentList')
assert.equal(props.grid, undefined)
assert.equal(props.results.props.pager.total, 63)
assert.equal(props.results.props.pager.pageSize, 20)
assert.equal(lastQuery.knowledge_base_id, '7')
assert.equal(props.results.props.rows[0].base_name, 'Manuals')
const split = props.results.props
const row = split.rows[0]
assert.equal(props.description, undefined)
assert.equal(props.search, undefined)
assert.equal(split.search.placeholder, 'Search documents')
assert.equal(split.renderDetail, undefined)
assert.equal(split.metaField, split.sourceField)
assert.equal(split.timeField, split.sizeField)
assert.notEqual(props.frameTitle, '')
assert.equal(split.descriptionField, undefined)
assert.equal(row[split.sourceField], 'Q&A')
assert.equal(row[split.sizeField], '146 chars')
assert.deepEqual(split.getStatus(row), { label: 'Ready', tone: 'success' })
assert.deepEqual(split.getAvailability(row), { label: 'Disabled', active: false })
assert.equal(props.title, 'Documents')
assert.equal(props.meta, undefined)
assert.equal(props.panel.active, 1)
assert.deepEqual(props.panel.bar.schema.fields.map(f => f.field), ['knowledge_base_id', 'source_type'])
assert.equal(props.panel.bar.schema.fields[0].widget, 'select')
assert.equal(props.panel.bar.value.knowledge_base_id, '7')
const [warning, reader] = split.renderBody(row, 0).children
assert.equal(warning, null)
assert.equal(reader.props.id, doc.id)
const failed = { ...row, enabled: true, status: 'failed', error: 'Error' }
assert.equal(split.renderBody(failed, 0).children[0].type, 'alert')
const actions = split.getActions(row)
assert.deepEqual(actions.map(a => a.key), ['enable', 'edit', 'rechunk', 'delete'])
assert.deepEqual(actions.map(a => a.icon), ['play', 'edit', 'refresh', 'delete-02'])
assert.equal(split.getActions(failed)[0].icon, 'pause')
assert.equal(split.getActions(failed)[0].label, 'Disable')
assert.equal(split.getActions(failed)[2].label, 'Retry')
assert.equal(actions.at(-1).danger, true)
actions[0].onSelect()
const enable = requests.pop()
assert.equal(enable.method, 'PUT')
assert.equal(enable.url, 'knowledge/documents/45')
assert.deepEqual(enable.payload, { enabled: true })
actions.at(-1).onSelect()
const dialog = page.render().children.find(el => el?.type === 'dialog' && el.props.open)
assert.equal(dialog.props.description, 'Notes')
dialog.props.onOpenChange(false)
assert.equal(requests.length, 0)
actions.at(-1).onSelect()
page.render().children.find(el => el?.type === 'dialog' && el.props.open).props.onConfirm()
const deletion = requests.pop()
assert.equal(deletion.method, 'DELETE')
assert.equal(deletion.url, 'knowledge/documents/45')
denied = 'knowledge.document.rechunk'
assert.deepEqual(list().results.props.getActions(row).map(a => a.key), ['enable', 'edit', 'delete'])
denied = undefined
permitted = false
assert.equal(list().results.props.renderBody(row, 0).children.at(-1).type, 'empty')
assert.deepEqual(list().results.props.getActions(row), [])
permitted = true
assert.ok(!props.actions?.children?.length)
props.results.props.pager.onPageChange(3)
assert.equal(list().results.props.pager.page, 3)
query.knowledge_base_id = '9'
list(); props = list()
assert.equal(lastQuery.knowledge_base_id, '9')
assert.equal(lastQuery.page, 1)
assert.equal(props.panel.bar.value.knowledge_base_id, '9')
props.panel.bar.onChange({ ...props.panel.bar.value, source_type: 'qa' })
props = list()
assert.equal(lastQuery.knowledge_base_id, '9')
assert.equal(props.panel.active, 2)
props.panel.bar.onChange({ source_type: 'qa' })
props = list()
assert.equal(props.meta, undefined)
assert.equal(props.results, undefined)
assert.equal(props.search.placeholder, 'Search documents')
assert.equal(props.grid.renderRowActions(row)[0].props.key, 'chunks')
assert.ok(props.grid.bulkActions.length)
assert.equal(props.panel.bar.schema.fields[0].field, 'knowledge_base_id')
assert.equal(lastQuery.knowledge_base_id, undefined)
assert.equal(lastQuery.source_type, 'qa')
assert.equal(props.panel.active, 1)
assert.equal(navigation.query.knowledge_base_id, undefined)
assert.equal(navigation.query.lang, 'en-US')
assert.equal(navigation.replace, true)
delete query.knowledge_base_id
list().panel.bar.onChange({ source_type: 'qa', knowledge_base_id: '7' })
assert.equal(navigation.query.knowledge_base_id, '7')
query.knowledge_base_id = '7'
props = list()
assert.equal(props.results.type, 'LumiContentList')
assert.equal(props.meta, undefined)
props.panel.onReset()
assert.equal(navigation.query.knowledge_base_id, undefined)
props = list()
assert.ok(props.grid)
assert.equal(props.panel.active, 0)
assert.equal(lastQuery.knowledge_base_id, undefined)
assert.equal(lastQuery.source_type, undefined)
props.grid.onCellEdit({ row, field: 'enabled', value: false })
assert.deepEqual(requests.pop().payload, { enabled: false })
// The module receives its own params, independently of the foreground URL.
const manual = mount(createPage)
const manualList = () => manual.render({ params: { id: '7' }, query: { knowledge_base_id: '9' } }).children[1].props
pathname = '/admin/knowledge/bases/9/read'
let fixed = manualList()
assert.equal(lastQuery.knowledge_base_id, '7')
assert.equal(fixed.results.type, 'LumiContentList')
assert.equal(fixed.title, 'Documents')
assert.equal(fixed.meta, undefined)
assert.equal(fixed.panel.active, 0)
assert.equal(fixed.panel.bar.value.knowledge_base_id, undefined)
assert.deepEqual(fixed.panel.bar.schema.fields.map(f => f.field), ['source_type'])
navigation = undefined
fixed.panel.bar.onChange({ source_type: 'url', knowledge_base_id: '9' })
assert.ok(!fixed.actions?.children?.length)
fixed = manualList()
assert.equal(lastQuery.source_type, 'url')
assert.deepEqual(fixed.panel.bar.value, { source_type: 'url' })
assert.equal(fixed.panel.active, 1)
assert.equal(lastQuery.knowledge_base_id, '7')
assert.equal(fixed.results.type, 'LumiContentList')
const reports = mount(createPage)
const reportsList = () => reports.render({ params: {}, query: { knowledge_base_id: '7' } }).children[1].props
assert.equal(reportsList().results.type, 'LumiContentList')
assert.equal(lastQuery.knowledge_base_id, '9')
pathname = '/knowledge/bases/7/read'
const direct = mount(createPage)
assert.equal(direct.render().children[1].props.results.type, 'LumiContentList')
assert.equal(lastQuery.knowledge_base_id, '7')
direct.close()
manualList().panel.onReset()
fixed = manualList()
assert.equal(fixed.results.type, 'LumiContentList')
assert.equal(lastQuery.knowledge_base_id, '7')
assert.equal(lastQuery.source_type, undefined)
assert.equal(navigation, undefined)
assert.equal(reportsList().meta, undefined)
assert.deepEqual(reportsList().panel.bar.schema.fields.map(f => f.field), ['source_type'])
assert.equal(lastQuery.knowledge_base_id, '9')
pathname = '/admin/knowledge/documents'
const management = mount(createPage)
management.render({ params: {}, query: { knowledge_base_id: '7' } })
assert.equal(lastQuery.knowledge_base_id, '7')
management.close()
delete query.knowledge_base_id
list(); list()
assert.equal(lastQuery.knowledge_base_id, undefined)
manualList()
assert.equal(lastQuery.knowledge_base_id, '7')
bases = bases.filter(b => b.id !== 9)
const missing = reportsList()
assert.equal(lastQuery.knowledge_base_id, '9')
assert.equal(missing.results.props.rows.length, 0)
assert.equal(missing.results.props.pager.total, 0)
assert.ok(!missing.actions)
assert.equal(missing.meta, undefined)
assert.deepEqual(missing.panel.bar.schema.fields.map(f => f.field), ['source_type'])
const invalid = mount(createPage)
assert.equal(invalid.render({ params: { id: '0' }, query: { knowledge_base_id: '7' } }).type, 'LumiEmptyState')
assert.equal(docsEnabled, false)
invalid.close(); manual.close(); reports.close(); page.close()

const old = mount(createDocumentReader)
old.render({ id: 44 }); old.close()
assert.ok(requests[0].signal.aborted)
const current = mount(createDocumentReader)
const body = () => current.render(reader.props).children
assert.equal(body().at(-1).type, 'LumiLoadingState')
assert.equal(requests[1].url, 'knowledge/documents/45/chunks')
assert.deepEqual(requests[1].query, { page: 1, pageSize: 100 })
const data = Array.from({ length: 100 }, (_, id) => ({ id, content: 'Question ' + id, answer: 'Answer ' + id }))
data[1] = { id: 1, content: 'Q: Literal text\nA: No structured answer' }
requests[1].resolve({ data, raw: { meta: { total: 101 } } })
requests[0].resolve({ data: [] })
await tick()
assert.equal(body()[0].length, 100)
assert.equal(body()[0][0].children[1].children[0].props.label, 'Q')
assert.equal(body()[0][0].children[1].children[1].children[0], data[0].content)
assert.equal(body()[0][1].children[1], null)
assert.equal(body()[0][1].children.at(-1).children[0], data[1].content)
body().at(-1).props.onClick(); body()
assert.equal(requests[2].query.page, 2)
requests[2].reject(new Error('Offline')); await tick()
assert.equal(body()[0].length, 100)
body().at(-1).props.onAction(); body()
assert.equal(requests[3].query.page, 2)
requests[3].resolve({ data: [{ id: 100, content: 'Question', answer: 'Last answer' }], raw: { meta: { total: 101 } } })
await tick()
assert.equal(body()[0].length, 101)
assert.equal(body()[0][100].children.at(-1).children[0], 'Last answer')
assert.equal(body().at(-1), null)
current.close()
const empty = mount(createDocumentReader)
empty.render({ id: 46 })
requests[4].resolve({ data: [], raw: { meta: { total: 0 } } })
await tick()
assert.equal(empty.render({ id: 46 }).children.at(-1).type, 'empty')
empty.close()
`)
	cmd.Dir = "../pages"
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("document reader: %v\n%s", err, out)
	}
}
