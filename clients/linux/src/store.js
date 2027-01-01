// Small JSON file in the app's configuration folder: the connected server,
// the window size and whether the user turned the global shortcuts down.
'use strict'

const fs = require('node:fs')
const path = require('node:path')

class Store {
  #file
  #data = {}

  constructor(dir) {
    this.#file = path.join(dir, 'helium.json')
    try {
      const data = JSON.parse(fs.readFileSync(this.#file, 'utf8'))
      if (data && typeof data === 'object' && !Array.isArray(data)) this.#data = data
    } catch (err) {
      if (err.code !== 'ENOENT') console.error('reading the settings failed:', err.message)
    }
  }

  get(key) {
    return this.#data[key]
  }

  /** Stores a value; undefined removes it. */
  set(key, value) {
    this.#data = { ...this.#data, [key]: value }
    try {
      fs.mkdirSync(path.dirname(this.#file), { recursive: true })
      // Written completely or not at all, also when the computer is switched off.
      fs.writeFileSync(`${this.#file}.tmp`, JSON.stringify(this.#data), { mode: 0o600 })
      fs.renameSync(`${this.#file}.tmp`, this.#file)
    } catch (err) {
      console.error('saving the settings failed:', err.message)
    }
  }
}

module.exports = { Store }
