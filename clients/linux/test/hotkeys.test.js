'use strict'

const assert = require('node:assert/strict')
const { after, before, beforeEach, afterEach, describe, it } = require('node:test')
const dbus = require('@jellybrick/dbus-next')
const { Hotkeys } = require('../src/hotkeys')
const { ShortcutsPortal } = require('../src/portal')
const { FakeDesktop, startBus } = require('./fake-desktop')

const key = (code) => ({ kind: 'key', code })
const TEXTS = { ptt: 'Push-to-talk', mute: 'Mute', deafen: 'Deafen' }

async function until(check, what) {
  for (let i = 0; i < 200; i++) {
    if (check()) return
    await new Promise((r) => setTimeout(r, 10))
  }
  assert.fail(`timed out: ${what}`)
}

/** Time for calls that should not happen. */
const settle = () => new Promise((r) => setTimeout(r, 80))

describe('global hotkeys through the desktop portal', () => {
  let bus, desktop, portal, hotkeys, events, settings

  before(async () => (bus = await startBus()))
  after(() => bus.stop())

  beforeEach(async () => {
    desktop = new FakeDesktop()
    await desktop.start(bus.address)
    settings = new Map()
    portal = new ShortcutsPortal(() => dbus.sessionBus({ busAddress: bus.address }))
    hotkeys = new Hotkeys(portal, settings, TEXTS)
    events = []
    hotkeys.attach((e) => events.push(e))
  })
  afterEach(() => {
    portal.removeAllListeners()
    portal.disconnect()
    desktop.stop()
  })

  it('binds while the web app needs the keys and reports press and release', async () => {
    hotkeys.set({ ptt: key('F13'), mute: key('KeyM'), deafen: null })
    await until(() => desktop.active.length === 1, 'binding')
    // A key that types text is not suggested: it would be lost everywhere else.
    assert.deepEqual(desktop.suggested, { ptt: 'F13', mute: null, deafen: null })
    desktop.press('ptt')
    desktop.press('ptt')
    desktop.release('ptt')
    desktop.press('mute')
    desktop.release('mute')
    await until(() => events.length === 3, 'events')
    assert.deepEqual(events, [
      { type: 'ptt', down: true, system: true },
      { type: 'ptt', down: false, system: true },
      { type: 'action', action: 'mute', system: true },
    ])
  })

  it('gives the keys back after voice and lets go of push-to-talk', async () => {
    hotkeys.set({ ptt: key('F13') })
    await until(() => desktop.active.length === 1, 'binding')
    desktop.press('ptt')
    await until(() => events.length === 1, 'press')
    hotkeys.set({ ptt: null, mute: null, deafen: null })
    await until(() => desktop.sessions.size === 0, 'closing')
    assert.deepEqual(events.at(-1), { type: 'ptt', down: false, system: true })
    // The second time the system already knows the keys: no dialog.
    hotkeys.set({ ptt: key('F13') })
    await until(() => desktop.active.length === 1, 'binding again')
    assert.equal(desktop.calls.filter((c) => c === 'dialog').length, 1)
  })

  it('does not ask people who never chose a key', async () => {
    hotkeys.set({ ptt: null, mute: null, deafen: null, listen: true })
    await until(() => desktop.calls.includes('Close'), 'looking for known keys')
    await settle()
    assert.ok(!desktop.calls.includes('BindShortcuts'))
  })

  it('uses keys chosen earlier in the system without a key in Helium', async () => {
    desktop.known = new Map(Object.entries({ ptt: 'F13', mute: '', deafen: '' }))
    hotkeys.set({ ptt: null, mute: null, deafen: null, listen: true })
    await until(() => desktop.active.length === 1, 'binding')
    assert.ok(!desktop.calls.includes('dialog'))
  })

  it('does not ask again after the dialog was declined, except on request', async () => {
    desktop.answer = null
    hotkeys.set({ ptt: key('F13') })
    await until(() => settings.get('shortcutsDeclined') === true, 'declining')
    hotkeys.set({})
    hotkeys.set({ ptt: key('F13') })
    await settle()
    assert.equal(desktop.calls.filter((c) => c === 'dialog').length, 1)

    desktop.answer = { ptt: 'F14', mute: '', deafen: '' }
    const status = await hotkeys.configure()
    assert.deepEqual(status, { supported: true, permitted: true, system: { configurable: true, confirmed: true, keys: { ptt: 'F14', mute: '', deafen: '' } } })
    assert.equal(settings.get('shortcutsDeclined'), undefined)
    assert.ok(!desktop.calls.includes('ConfigureShortcuts'))
  })

  it('opens the system settings when the keys are known already', async () => {
    desktop.known = new Map(Object.entries({ ptt: 'F13', mute: 'Meta+M', deafen: '' }))
    const status = await hotkeys.configure()
    assert.ok(desktop.calls.includes('ConfigureShortcuts'))
    assert.equal(status.system.keys.mute, 'Meta+M')
  })

  it('reports desktops without the portal as unsupported', async () => {
    desktop.version = 0
    assert.deepEqual(await hotkeys.status(), { supported: false, permitted: false })
    hotkeys.set({ ptt: key('F13') })
    await settle()
    assert.ok(!desktop.calls.includes('CreateSession'))
  })

  it('binds again after the portal was restarted', async () => {
    hotkeys.set({ ptt: key('F13') })
    await until(() => desktop.active.length === 1, 'binding')
    desktop.press('ptt')
    await until(() => events.length === 1, 'press')
    const known = desktop.known
    desktop.stop()
    await until(() => events.length === 2, 'release')
    assert.deepEqual(events[1], { type: 'ptt', down: false, system: true })
    desktop = new FakeDesktop()
    desktop.known = known
    await desktop.start(bus.address)
    for (let i = 0; i < 3 && desktop.active.length === 0; i++) await new Promise((r) => setTimeout(r, 1000))
    assert.equal(desktop.active.length, 1)
  })

  it('knows whether the desktop shows tray icons', async () => {
    assert.equal(await portal.hasTray(), false)
    desktop.tray = true
    assert.equal(await portal.hasTray(), true)
  })
})
