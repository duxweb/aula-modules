import assert from 'node:assert/strict'
import test from 'node:test'
import { newer } from '../pages/index.js'

test('upgrade suggestions follow semantic version precedence', () => {
  const versions = ['v1.0.0-alpha', 'v1.0.0-alpha.1', 'v1.0.0-alpha.beta', 'v1.0.0-beta', 'v1.0.0-beta.2', 'v1.0.0-beta.11', 'v1.0.0-rc.1', 'v1.0.0', 'v1.0.1']
  for (const [i, left] of versions.entries()) {
    for (const [j, right] of versions.entries()) {
      assert.equal(newer(left, right), i > j)
    }
  }
  assert.equal(newer('v1.0.0+build.2', 'v1.0.0+build.1'), false)
})
