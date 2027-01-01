// Global push-to-talk, mute and deafen keys. The keys belong to the system's
// shortcut settings, not to Helium: Helium only names the three actions and
// suggests the keys chosen in its own settings. They are active only while
// the web app asks for them, that is in a voice channel or call, because the
// system takes an active key away from all other programs.
'use strict'

const { preferredTrigger } = require('./triggers')

const IDS = ['ptt', 'mute', 'deafen']
/** How long the system's settings may stay open outside of voice. */
const CONFIGURE_MS = 60_000

class Hotkeys {
  #portal
  #store
  #descriptions
  #send = null
  #wanted = {}
  #session = null
  #keys = new Map()
  #pttDown = false
  #configuring = null
  #queue = Promise.resolve()

  /**
   * @param {import('./portal').ShortcutsPortal} portal
   * @param {import('./store').Store} store
   * @param {Record<'ptt' | 'mute' | 'deafen', string>} descriptions shown by the system
   */
  constructor(portal, store, descriptions) {
    this.#portal = portal
    this.#store = store
    this.#descriptions = descriptions
    portal.on('pressed', (session, id) => this.#onKey(session, id, true))
    portal.on('released', (session, id) => this.#onKey(session, id, false))
    portal.on('changed', (session, keys) => {
      if (session === this.#session) this.#keys = keys
    })
    portal.on('closed', (session) => {
      if (!this.#session || (session && session !== this.#session)) return
      this.#session = null
      this.#releasePtt()
      // Only the portal went away: bind again once it is back.
      if (session === null) setTimeout(() => this.#sync(), 2000).unref()
    })
  }

  /** Connects a page to the key events; a new page replaces the old one. */
  attach(send) {
    this.clear()
    this.#send = send
  }

  clear() {
    this.#wanted = {}
    this.#sync()
    this.#send = null
  }

  /**
   * Called by the web app whenever its keys or the voice state change.
   * @param {{ ptt?: object | null, mute?: object | null, deafen?: object | null, listen?: boolean }} hotkeys
   *   `listen` is sent in a voice channel or call by servers that know that
   *   the system manages the keys.
   */
  set(hotkeys) {
    this.#wanted = hotkeys && typeof hotkeys === 'object' ? hotkeys : {}
    this.#sync()
  }

  async status() {
    const version = await this.#portal.version()
    if (!version) return { supported: false, permitted: false }
    let keys = this.#keys
    if (!this.#session) {
      try {
        const session = await this.#portal.createSession()
        keys = await this.#portal.list(session)
        await this.#portal.close(session)
      } catch (err) {
        console.error('reading the global shortcuts failed:', err.message)
        keys = new Map()
      }
    }
    const system = { configurable: version >= 2, confirmed: keys.size > 0, keys: {} }
    for (const id of IDS) system.keys[id] = keys.get(id) ?? ''
    return { supported: true, permitted: true, system }
  }

  /** The user wants to choose the keys: the system's dialog or settings. */
  async configure() {
    this.#store.set('shortcutsDeclined', undefined)
    await this.#enqueue(async () => {
      const known = await this.#activate(true)
      if (this.#session && known && (await this.#portal.version()) >= 2) {
        await this.#portal.configure(this.#session)
        clearTimeout(this.#configuring)
        this.#configuring = setTimeout(() => {
          this.#configuring = null
          this.#sync()
        }, CONFIGURE_MS)
        this.#configuring.unref()
      }
    })
    const status = await this.status()
    this.#sync()
    return status
  }

  get #listening() {
    return this.#wanted.listen === true || this.#chosen
  }

  /** A key is set in Helium's own settings. */
  get #chosen() {
    return IDS.some((id) => this.#wanted[id])
  }

  #enqueue(task) {
    const run = this.#queue.then(task)
    this.#queue = run.catch((err) => console.error('global shortcuts:', err.message))
    return run
  }

  #sync() {
    void this.#enqueue(async () => {
      if (this.#listening) await this.#activate(false)
      else if (this.#session && !this.#configuring) {
        const session = this.#session
        this.#session = null
        this.#releasePtt()
        await this.#portal.close(session)
      }
    }).catch(() => undefined)
  }

  /**
   * Makes sure the keys are active. Without `ask`, people who never chose a
   * key in Helium or turned the system's dialog down are left alone.
   * Returns whether the system already knew all shortcuts.
   */
  async #activate(ask) {
    if (this.#session) return true
    if (!ask && this.#store.get('shortcutsDeclined')) return false
    if (!(await this.#portal.version())) return false
    const session = await this.#portal.createSession()
    try {
      const known = await this.#portal.list(session)
      if (!ask && known.size === 0 && !this.#chosen) {
        await this.#portal.close(session)
        return false
      }
      const keys = await this.#portal.bind(
        session,
        IDS.map((id) => ({ id, description: this.#descriptions[id], trigger: preferredTrigger(this.#wanted[id]) })),
      )
      if (!keys) {
        this.#store.set('shortcutsDeclined', true)
        await this.#portal.close(session)
        return false
      }
      this.#session = session
      this.#keys = keys
      return IDS.every((id) => known.has(id))
    } catch (err) {
      await this.#portal.close(session)
      throw err
    }
  }

  #onKey(session, id, down) {
    if (session !== this.#session || !this.#listening) return
    if (id === 'ptt') {
      if (down === this.#pttDown) return
      this.#pttDown = down
      this.#send?.({ type: 'ptt', down, system: true })
    } else if (down && (id === 'mute' || id === 'deafen')) {
      this.#send?.({ type: 'action', action: id, system: true })
    }
  }

  #releasePtt() {
    if (!this.#pttDown) return
    this.#pttDown = false
    this.#send?.({ type: 'ptt', down: false, system: true })
  }
}

module.exports = { Hotkeys }
