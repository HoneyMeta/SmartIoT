import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { modelNames } from '../src/lib/modelNames.ts'

test('switch language without changing the saved model or the reading', () => {
  const p = { id: 'probe_c', name: '进水温度', nameEn: 'Inlet water temperature', type: 'float', unit: '℃', write: false }
  const raw = { properties: [p], services: [{ id: 'run', name: '启动', nameEn: 'Start', input: [p] }], events: [{ id: 'hot', name: '过热' }] }
  const before = JSON.stringify(raw), values = { probe_c: 24.75 }
  const en = modelNames(raw, true), zh = modelNames(raw, false)
  assert.equal(en.properties[0].name, p.nameEn)
  assert.equal(en.services[0].input[0].name, p.nameEn)
  assert.equal(en.services[0].name, 'Start')
  assert.equal(en.events[0].name, raw.events[0].name)
  assert.equal(zh.properties[0].name, '进水温度')
  assert.equal(values[en.properties[0].id], values[zh.properties[0].id])
  assert.equal(JSON.stringify(raw), before)
})
