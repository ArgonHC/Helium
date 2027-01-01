// A private session bus with a small GlobalShortcuts portal, standing in for
// the desktop. It asks (see `answer`) only for shortcuts it does not know,
// like KDE Plasma and GNOME do.
'use strict'

const { spawn } = require('node:child_process')
const { once } = require('node:events')
const dbus = require('@jellybrick/dbus-next')

const { Message, MessageType, Variant } = dbus
const PATH = '/org/freedesktop/portal/desktop'
const SHORTCUTS = 'org.freedesktop.portal.GlobalShortcuts'

async function startBus() {
  const daemon = spawn('dbus-daemon', ['--session', '--nofork', '--nopidfile', '--print-address'], { stdio: ['ignore', 'pipe', 'inherit'] })
  const [line] = await once(daemon.stdout, 'data')
  return { address: String(line).trim().split('\n')[0], stop: () => daemon.kill() }
}

class FakeDesktop {
  version = 2
  /** What the user does in the dialog: keys by id, or null to decline. */
  answer = { ptt: 'F13', mute: 'Meta+M', deafen: '' }
  /** Shortcuts confirmed earlier, by id. */
  known = new Map()
  sessions = new Map()
  calls = []
  tray = false

  async start(address) {
    this.bus = dbus.sessionBus({ busAddress: address })
    this.bus.addMethodHandler((msg) => this.#handle(msg))
    await this.bus.requestName('org.freedesktop.portal.Desktop', 0)
    await this.bus.requestName('org.kde.StatusNotifierWatcher', 0)
  }

  stop() {
    this.bus.disconnect()
  }

  get active() {
    return [...this.sessions].filter(([, s]) => s.bound).map(([path]) => path)
  }

  signal(path, iface, member, signature, body) {
    this.bus.send(Message.newSignal(path, iface, member, signature, body))
  }

  press(id) {
    for (const s of this.active) this.signal(PATH, SHORTCUTS, 'Activated', 'osta{sv}', [s, id, 1n, {}])
  }

  release(id) {
    for (const s of this.active) this.signal(PATH, SHORTCUTS, 'Deactivated', 'osta{sv}', [s, id, 2n, {}])
  }

  #shortcuts(ids) {
    return new Variant('a(sa{sv})', ids.map((id) => [id, { description: new Variant('s', id), trigger_description: new Variant('s', this.known.get(id)) }]))
  }

  #handle(msg) {
    if (msg.type !== MessageType.METHOD_CALL) return false
    const { interface: iface, member, body } = msg
    const reply = (signature = '', out = []) => this.bus.send(Message.newMethodReturn(msg, signature, out))
    if (iface === 'org.freedesktop.DBus.Properties' && member === 'Get') {
      if (body[0] === SHORTCUTS && this.version) reply('v', [new Variant('u', this.version)])
      else if (body[1] === 'IsStatusNotifierHostRegistered') reply('v', [new Variant('b', this.tray)])
      else this.bus.send(Message.newError(msg, 'org.freedesktop.DBus.Error.InvalidArgs', 'no such interface'))
      return true
    }
    if (iface === 'org.freedesktop.portal.Session' && member === 'Close') {
      this.calls.push('Close')
      this.sessions.delete(msg.path)
      reply()
      return true
    }
    if (iface !== SHORTCUTS) return false
    this.calls.push(member)
    if (member === 'ConfigureShortcuts') {
      reply()
      return true
    }
    const options = body.at(-1)
    const sender = msg.sender.slice(1).replaceAll('.', '_')
    const request = `${PATH}/request/${sender}/${options.handle_token.value}`
    reply('o', [request])
    const respond = (code, results) => this.signal(request, 'org.freedesktop.portal.Request', 'Response', 'ua{sv}', [code, results])
    if (member === 'CreateSession') {
      const session = `${PATH}/session/${sender}/${options.session_handle_token.value}`
      this.sessions.set(session, { bound: false })
      respond(0, { session_handle: new Variant('s', session) })
    } else if (member === 'ListShortcuts') {
      respond(0, { shortcuts: this.#shortcuts([...this.known.keys()]) })
    } else if (member === 'BindShortcuts') {
      this.suggested = Object.fromEntries(body[1].map(([id, props]) => [id, props.preferred_trigger?.value ?? null]))
      const ids = body[1].map(([id]) => id)
      const asks = ids.some((id) => !this.known.has(id))
      if (asks) this.calls.push('dialog')
      if (asks && !this.answer) {
        respond(1, {})
        return true
      }
      if (asks) for (const id of ids) this.known.set(id, this.answer[id])
      this.sessions.get(body[0]).bound = true
      respond(0, { shortcuts: this.#shortcuts(ids) })
    }
    return true
  }
}

module.exports = { FakeDesktop, startBus }
