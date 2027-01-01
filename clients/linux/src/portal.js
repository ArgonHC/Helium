// Client for org.freedesktop.portal.GlobalShortcuts, the way for programs to
// receive keys while other programs are focused on Wayland (KDE Plasma,
// GNOME 48 and later). The user picks the keys in a dialog of the system, and
// the system reports presses and releases of these keys only. Electron's own
// globalShortcut module does not report releases, which push-to-talk needs.
// https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.GlobalShortcuts.html
'use strict'

const { EventEmitter } = require('node:events')
const { randomBytes } = require('node:crypto')
const dbus = require('@jellybrick/dbus-next')

const PORTAL = 'org.freedesktop.portal.Desktop'
const PORTAL_PATH = '/org/freedesktop/portal/desktop'
const SHORTCUTS = 'org.freedesktop.portal.GlobalShortcuts'
const REQUEST = 'org.freedesktop.portal.Request'
const SESSION = 'org.freedesktop.portal.Session'
const DBUS = 'org.freedesktop.DBus'
const PROPERTIES = 'org.freedesktop.DBus.Properties'

const text = (value) => new dbus.Variant('s', value)
const token = () => `helium_${randomBytes(8).toString('hex')}`

/** a(sa{sv}) to Map(id, trigger description); "" means no key is set. */
function readShortcuts(variant) {
  const out = new Map()
  for (const [id, props] of variant?.value ?? []) out.set(id, props.trigger_description?.value ?? '')
  return out
}

/**
 * Events: "pressed" (session, id), "released" (session, id), "changed"
 * (session, Map), "closed" (session, or null when the portal went away and
 * all sessions with it).
 */
class ShortcutsPortal extends EventEmitter {
  #connect
  #bus = null
  #ready = null
  /** Request path to the functions waiting for its response. */
  #requests = new Map()

  constructor(connect = () => dbus.sessionBus()) {
    super()
    this.#connect = connect
  }

  #open() {
    this.#ready ??= this.#start().catch((err) => {
      this.#reset(err)
      throw err
    })
    return this.#ready
  }

  async #start() {
    const bus = this.#connect()
    this.#bus = bus
    bus.on('error', (err) => this.#reset(err))
    bus.on('message', (msg) => this.#onMessage(msg))
    const rule = (rest) => bus.call(this.#message(DBUS, '/org/freedesktop/DBus', DBUS, 'AddMatch', 's', [`type='signal',${rest}`]))
    await rule(`sender='${PORTAL}',interface='${REQUEST}'`)
    await rule(`sender='${PORTAL}',interface='${SESSION}'`)
    await rule(`sender='${PORTAL}',interface='${SHORTCUTS}'`)
    await rule(`sender='${DBUS}',interface='${DBUS}',member='NameOwnerChanged',arg0='${PORTAL}'`)
  }

  #message(destination, path, iface, member, signature = '', body = []) {
    return new dbus.Message({ destination, path, interface: iface, member, signature, body })
  }

  #reset(err) {
    this.#bus?.removeAllListeners('message')
    this.#bus?.disconnect()
    this.#bus = null
    this.#ready = null
    this.#lost(err)
  }

  /** The portal (or the bus) is gone: nothing will answer any more. */
  #lost(err) {
    for (const { reject } of this.#requests.values()) reject(err)
    this.#requests.clear()
    this.emit('closed', null)
  }

  #onMessage(msg) {
    if (msg.type !== dbus.MessageType.SIGNAL) return
    const { interface: iface, member, path, body } = msg
    if (iface === REQUEST && member === 'Response') {
      const request = this.#requests.get(path)
      this.#requests.delete(path)
      request?.resolve({ code: body[0], results: body[1] })
    } else if (iface === SESSION && member === 'Closed') {
      this.emit('closed', path)
    } else if (iface === SHORTCUTS) {
      if (member === 'Activated') this.emit('pressed', body[0], body[1])
      else if (member === 'Deactivated') this.emit('released', body[0], body[1])
      else if (member === 'ShortcutsChanged') this.emit('changed', body[0], readShortcuts({ value: body[1] }))
    } else if (iface === DBUS && member === 'NameOwnerChanged' && body[0] === PORTAL && body[1]) {
      this.#lost(new Error('the desktop portal was restarted'))
    }
  }

  /** Calls a method that answers through a Request object. */
  async #request(member, signature, args, options = {}) {
    await this.#open()
    const bus = this.#bus
    const handle = token()
    const path = `${PORTAL_PATH}/request/${bus.name.slice(1).replaceAll('.', '_')}/${handle}`
    const response = new Promise((resolve, reject) => this.#requests.set(path, { resolve, reject }))
    // Answered by the catch below when the call itself fails.
    response.catch(() => undefined)
    try {
      await bus.call(this.#message(PORTAL, PORTAL_PATH, SHORTCUTS, member, signature, [...args, { ...options, handle_token: text(handle) }]))
    } catch (err) {
      this.#requests.delete(path)
      throw err
    }
    return response
  }

  /** Version of the interface, 0 when the desktop does not offer it. */
  async version() {
    try {
      await this.#open()
      const reply = await this.#bus.call(this.#message(PORTAL, PORTAL_PATH, PROPERTIES, 'Get', 'ss', [SHORTCUTS, 'version']))
      return Number(reply.body[0].value) || 0
    } catch {
      return 0
    }
  }

  /** Returns the session handle. */
  async createSession() {
    const { code, results } = await this.#request('CreateSession', 'a{sv}', [], { session_handle_token: text(token()) })
    if (code !== 0) throw new Error(`the desktop refused a shortcut session (${code})`)
    return results.session_handle.value
  }

  /** Shortcuts of this app that the user already confirmed earlier. */
  async list(session) {
    const { code, results } = await this.#request('ListShortcuts', 'oa{sv}', [session])
    return code === 0 ? readShortcuts(results.shortcuts) : new Map()
  }

  /**
   * Activates the shortcuts. The system asks the user for the ones it does
   * not know yet. Returns the keys by id, or null when the user declined.
   * @param {{ id: string, description: string, trigger?: string | null }[]} shortcuts
   */
  async bind(session, shortcuts) {
    const list = shortcuts.map(({ id, description, trigger }) => [
      id,
      { description: text(description), ...(trigger ? { preferred_trigger: text(trigger) } : {}) },
    ])
    const { code, results } = await this.#request('BindShortcuts', 'oa(sa{sv})sa{sv}', [session, list, ''])
    return code === 0 ? readShortcuts(results.shortcuts) : null
  }

  /** Opens the system's settings for the shortcuts (version 2). */
  async configure(session) {
    await this.#open()
    await this.#bus.call(this.#message(PORTAL, PORTAL_PATH, SHORTCUTS, 'ConfigureShortcuts', 'osa{sv}', [session, '', {}]))
  }

  async close(session) {
    if (!this.#bus) return
    try {
      await this.#bus.call(this.#message(PORTAL, session, SESSION, 'Close'))
    } catch {
      // Already closed.
    }
  }

  /** Whether the desktop shows tray icons (GNOME needs an extension). */
  async hasTray() {
    try {
      await this.#open()
      const reply = await this.#bus.call(
        this.#message('org.kde.StatusNotifierWatcher', '/StatusNotifierWatcher', PROPERTIES, 'Get', 'ss', [
          'org.kde.StatusNotifierWatcher',
          'IsStatusNotifierHostRegistered',
        ]),
      )
      return reply.body[0].value === true
    } catch {
      return false
    }
  }

  disconnect() {
    this.#reset(new Error('disconnected'))
  }
}

module.exports = { ShortcutsPortal }
