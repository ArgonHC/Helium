// Bridge between the pages and the app. It offers the same interface as
// Tauri does in the Windows and macOS app, limited to what the server picker
// (clients/connect/connect.js) and the web app (web/src/native/desktop.ts)
// use, so both work here without changes, including the web app of servers
// that are older than this app. The app checks every call again (main.js).
'use strict'

const { contextBridge, ipcRenderer } = require('electron')

if (process.isMainFrame && ipcRenderer.sendSync('helium:allowed')) {
  let nextId = 1
  let nextIndex = 0
  const callbacks = new Map()
  let channel = null

  ipcRenderer.on('helium:event', (_event, message) => {
    // Tauri channels number their messages to keep them in order.
    if (channel !== null) callbacks.get(channel)?.({ index: nextIndex++, message })
  })

  contextBridge.exposeInMainWorld('__TAURI_INTERNALS__', {
    async invoke(command, args = {}) {
      if (command === 'attach') {
        channel = args.events.id
        nextIndex = 0
        args = {}
      }
      const { value, error } = await ipcRenderer.invoke('helium:invoke', command, args)
      // Tauri commands fail with a string.
      if (error !== undefined) throw error
      return value
    },
    transformCallback(callback, once = false) {
      const id = nextId++
      callbacks.set(id, (payload) => {
        if (once) callbacks.delete(id)
        callback?.(payload)
      })
      return id
    },
    unregisterCallback(id) {
      callbacks.delete(id)
    },
  })
}
