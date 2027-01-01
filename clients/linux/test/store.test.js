'use strict'

const assert = require('node:assert/strict')
const fs = require('node:fs')
const os = require('node:os')
const path = require('node:path')
const { it } = require('node:test')
const { Store } = require('../src/store')

it('remembers values and survives a damaged file', (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'helium-store-'))
  t.after(() => fs.rmSync(dir, { recursive: true }))
  const nested = path.join(dir, 'new')
  const store = new Store(nested)
  assert.equal(store.get('server'), undefined)
  store.set('server', 'https://chat.example.com')
  assert.equal(new Store(nested).get('server'), 'https://chat.example.com')
  store.set('server', undefined)
  assert.equal(new Store(nested).get('server'), undefined)
  fs.writeFileSync(path.join(nested, 'helium.json'), '{"server"')
  assert.equal(new Store(nested).get('server'), undefined)
})
