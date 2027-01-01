// Helium app for Linux. Like the Windows and macOS app (clients/desktop) it
// shows the bundled server picker and then the chosen server's own web app.
// That app uses the web view of the system, which has no WebRTC on Linux
// (WebKitGTK), so this one brings its own browser engine with Electron.
// It adds global push-to-talk, mute and deafen keys (hotkeys.js), a tray
// icon that keeps Helium connected while the window is closed, screen
// sharing through the desktop portal, and system notifications.
'use strict'

const fs = require('node:fs')
const path = require('node:path')
const { pathToFileURL } = require('node:url')
const { app, BrowserWindow, clipboard, desktopCapturer, ipcMain, Menu, net, Notification, protocol, session, shell, Tray } = require('electron')
const { Hotkeys } = require('./hotkeys')
const { PICKER_ORIGIN, PICKER_SCHEME, SIGN_IN_FLOW_MS, isExternal, isPicker, navigationTarget, normalizeServer, originOf } = require('./navigation')
const { ShortcutsPortal } = require('./portal')
const { Store } = require('./store')
const { strings } = require('./strings')

/** Permissions of the connected server's web app; everything else is refused. */
const SERVER_PERMISSIONS = new Set(['media', 'display-capture', 'speaker-selection', 'clipboard-sanitized-write', 'fullscreen', 'persistent-storage'])

const resources = app.isPackaged ? process.resourcesPath : path.join(__dirname, '../..')
const pickerDir = path.join(resources, 'connect')
const iconFile = (name) => path.join(resources, app.isPackaged ? 'icons' : 'desktop/src-tauri/icons', name)

const store = new Store(app.getPath('userData'))
const portal = new ShortcutsPortal()

let server = normalizeServer(store.get('server'))
let signInUntil = 0
let quitting = false
/** @type {BrowserWindow | null} */
let win = null
/** @type {Tray | null} */
let tray = null
let text = strings('en')
/** @type {Hotkeys} */
let hotkeys

protocol.registerSchemesAsPrivileged([{ scheme: PICKER_SCHEME, privileges: { standard: true, secure: true, supportFetchAPI: true } }])
app.enableSandbox()
// The app keeps no secrets that need the system's keyring; without this
// Chromium may ask for the KWallet or GNOME keyring password.
app.commandLine.appendSwitch('password-store', 'basic')

// ---------------------------------------------------------------------------
// Pages

function pickerUrl(page = 'index.html', resume = null) {
  return `${PICKER_ORIGIN}/${page}${resume ? `?resume=${encodeURIComponent(resume)}` : ''}`
}

function openExternal(url) {
  if (isExternal(url)) shell.openExternal(url).catch((err) => console.error('opening a link failed:', err.message))
}

function servePicker() {
  const files = new Set(fs.readdirSync(pickerDir))
  protocol.handle(PICKER_SCHEME, (request) => {
    const url = new URL(request.url)
    const file = url.pathname.slice(1)
    if (url.host !== 'app' || !files.has(file)) return new Response(null, { status: 404 })
    return net.fetch(pathToFileURL(path.join(pickerDir, file)).href)
  })
}

function load(url) {
  // A failed load is handled by did-fail-load.
  win?.loadURL(url).catch(() => undefined)
}

/** Applies the navigation rules to a page that is about to load. */
function onNavigate(event) {
  if (!event.isMainFrame) return
  const target = navigationTarget(event.url, { server, signingIn: Date.now() < signInUntil })
  if (target === 'window') {
    if (originOf(event.url) === server) signInUntil = 0
    return
  }
  event.preventDefault()
  if (target === 'browser') openExternal(event.url)
}

// ---------------------------------------------------------------------------
// Commands of the pages (the same as in the Windows and macOS app)

const commands = {
  shell_info: () => ({ platform: 'desktop', version: app.getVersion(), server }),
  change_server() {
    hotkeys.clear()
    server = null
    store.set('server', undefined)
    load(pickerUrl())
  },
  allow_external_navigation() {
    signInUntil = Date.now() + SIGN_IN_FLOW_MS
  },
  notify({ title, body }) {
    showNotification(String(title ?? '').slice(0, 200), String(body ?? '').slice(0, 500))
    if (win && !win.isFocused()) win.flashFrame(true)
  },
  attach: () => hotkeys.attach((event) => win?.webContents.send('helium:event', event)),
  set_hotkeys: ({ hotkeys: wanted }) => hotkeys.set(wanted),
  hotkey_status: () => hotkeys.status(),
  request_hotkey_permission: () => hotkeys.configure(),
}

const pickerCommands = {
  connect_server({ url }) {
    const origin = normalizeServer(url)
    if (!origin) throw new Error('The server address must be an https URL.')
    server = origin
    store.set('server', origin)
    load(origin)
  },
}

/** Commands the sending page may use: none for other sites and frames. */
function commandsFor(event) {
  const frame = event.senderFrame
  if (!win || !frame || event.sender !== win.webContents || frame !== win.webContents.mainFrame) return null
  if (isPicker(frame.url)) return pickerCommands
  return server && originOf(frame.url) === server ? commands : null
}

ipcMain.on('helium:allowed', (event) => {
  event.returnValue = commandsFor(event) !== null
})

ipcMain.handle('helium:invoke', async (event, name, args) => {
  const allowed = commandsFor(event)
  if (!allowed || typeof name !== 'string' || !Object.hasOwn(allowed, name)) return { error: `The app does not allow ${String(name)} here.` }
  try {
    return { value: await allowed[name](args && typeof args === 'object' ? args : {}) }
  } catch (err) {
    return { error: err instanceof Error ? err.message : String(err) }
  }
})

// ---------------------------------------------------------------------------
// Permissions, screen sharing, downloads

function setUpSession(ses) {
  // Chromium would load dictionaries from Google, even with the spell
  // checker of the window turned off.
  ses.setSpellCheckerLanguages([])
  const fromServer = (url) => !!server && originOf(url) === server
  ses.setPermissionRequestHandler((_contents, permission, callback, details) => {
    callback(SERVER_PERMISSIONS.has(permission) && details.isMainFrame && fromServer(details.requestingUrl))
  })
  ses.setPermissionCheckHandler((_contents, permission, origin) => SERVER_PERMISSIONS.has(permission) && fromServer(origin))

  ses.setDisplayMediaRequestHandler((request, callback) => {
    if (!request.videoRequested || !fromServer(request.securityOrigin)) return callback(null)
    pickScreen().then(
      (source) => callback(source ? { video: source } : null),
      (err) => {
        console.error('screen sharing failed:', err.message)
        callback(null)
      },
    )
  })

  ses.on('will-download', (_event, item) => {
    const file = freeName(app.getPath('downloads'), item.getFilename())
    item.setSavePath(file)
    item.once('done', (_e, state) => {
      if (state === 'completed') showNotification(text.downloaded, path.basename(file))
    })
  })
}

/**
 * On Wayland getSources opens the desktop's own dialog and returns the
 * choice. On X11 it returns everything there is; a menu offers the choice.
 */
async function pickScreen() {
  const wayland = process.env.XDG_SESSION_TYPE === 'wayland' && !!process.env.WAYLAND_DISPLAY
  const sources = await desktopCapturer.getSources({ types: ['screen', 'window'], thumbnailSize: wayland ? { width: 0, height: 0 } : { width: 96, height: 54 } })
  if (wayland || sources.length === 0) return sources[0] ?? null
  return new Promise((resolve) => {
    const item = (source) => ({
      label: source.name.replaceAll('&', '&&').slice(0, 80) || source.id,
      icon: source.thumbnail.isEmpty() ? undefined : source.thumbnail,
      click: () => resolve(source),
    })
    const screens = sources.filter((s) => s.id.startsWith('screen:'))
    const windows = sources.filter((s) => !s.id.startsWith('screen:'))
    const menu = Menu.buildFromTemplate([...screens.map(item), { type: 'separator' }, ...windows.map(item)])
    // The menu also closes when an entry was clicked; the click comes first
    // or right after it.
    menu.popup({ window: win ?? undefined, callback: () => setTimeout(() => resolve(null), 200) })
  })
}

/** A file name that does not exist yet: "name.zip", "name (1).zip", … */
function freeName(dir, name) {
  const { name: base, ext } = path.parse(path.basename(name) || 'download')
  let file = path.join(dir, `${base}${ext}`)
  for (let i = 1; fs.existsSync(file); i++) file = path.join(dir, `${base} (${i})${ext}`)
  return file
}

/** Shown notifications, kept until they are closed so that clicks arrive. */
const notifications = new Set()

function showNotification(title, body) {
  if (!Notification.isSupported()) return
  const n = new Notification({ title, body })
  notifications.add(n)
  n.on('click', showWindow)
  n.on('close', () => notifications.delete(n))
  n.show()
  while (notifications.size > 50) notifications.delete(notifications.values().next().value)
}

// ---------------------------------------------------------------------------
// Window and tray

function showWindow() {
  if (!win) return
  if (win.isMinimized()) win.restore()
  win.show()
  win.focus()
}

function createWindow() {
  const size = store.get('window') ?? {}
  const pixels = (value, min, fallback) => (Number.isInteger(value) && value >= min && value <= 16384 ? value : fallback)
  win = new BrowserWindow({
    width: pixels(size.width, 420, 1280),
    height: pixels(size.height, 560, 800),
    minWidth: 420,
    minHeight: 560,
    title: 'Helium',
    icon: iconFile('128x128@2x.png'),
    backgroundColor: '#0b0d12',
    show: false,
    webPreferences: {
      preload: path.join(__dirname, 'preload.js'),
      contextIsolation: true,
      sandbox: true,
      // Voice goes on while the window is hidden.
      backgroundThrottling: false,
      spellcheck: false,
    },
  })
  if (size.maximized === true) win.maximize()
  win.once('ready-to-show', () => win?.show())
  win.on('focus', () => win?.flashFrame(false))
  win.on('close', onClose)
  win.on('closed', () => (win = null))

  const contents = win.webContents
  contents.on('will-navigate', onNavigate)
  contents.on('will-redirect', onNavigate)
  contents.setWindowOpenHandler(({ url }) => {
    openExternal(url)
    return { action: 'deny' }
  })
  contents.on('did-fail-load', (_event, code, description, url, isMainFrame) => {
    // -3: cancelled, for example because a link opened in the browser.
    if (!isMainFrame || code === -3 || isPicker(url)) return
    console.error(`loading ${originOf(url)} failed: ${description}`)
    load(pickerUrl('unreachable.html'))
  })
  contents.on('render-process-gone', (_event, { reason }) => {
    if (reason === 'clean-exit' || quitting) return
    console.error(`the page crashed (${reason}), starting again`)
    hotkeys.clear()
    setTimeout(() => load(pickerUrl('index.html', server)), 1000)
  })
  contents.on('context-menu', (_event, params) => contextMenu(params))
  // With a known server the picker connects on its own (and shows the error
  // with a retry when the server cannot be reached).
  load(pickerUrl('index.html', server))
}

function onClose(event) {
  if (!win) return
  const { width, height } = win.getNormalBounds()
  store.set('window', { width, height, maximized: win.isMaximized() })
  if (quitting) return
  // Closing the window keeps Helium running in the tray, if there is one.
  event.preventDefault()
  portal.hasTray().then((visible) => (visible ? win?.hide() : app.quit()))
}

/** The web app has own menus; this one is for text fields, links and images. */
function contextMenu(params) {
  const { editFlags: can } = params
  const items = []
  if (params.isEditable) {
    items.push(
      { label: text.cut, role: 'cut', enabled: can.canCut },
      { label: text.copy, role: 'copy', enabled: can.canCopy },
      { label: text.paste, role: 'paste', enabled: can.canPaste },
      { type: 'separator' },
      { label: text.selectAll, role: 'selectAll', enabled: can.canSelectAll },
    )
  } else if (params.selectionText.trim()) {
    items.push({ label: text.copy, role: 'copy' })
  }
  if (isExternal(params.linkURL)) items.push({ label: text.copyLink, click: () => clipboard.writeText(params.linkURL) })
  if (params.mediaType === 'image' && params.hasImageContents) {
    items.push({ label: text.copyImage, click: () => win?.webContents.copyImageAt(params.x, params.y) })
  }
  if (items.length) Menu.buildFromTemplate(items).popup({ window: win ?? undefined })
}

/** Never visible, but its keyboard shortcuts work. */
function setMenu() {
  const view = [
    { label: text.reload, role: 'reload' },
    { label: text.zoomIn, role: 'zoomIn' },
    { label: text.zoomIn, role: 'zoomIn', accelerator: 'CommandOrControl+=' },
    { label: text.zoomOut, role: 'zoomOut' },
    { label: text.zoomReset, role: 'resetZoom' },
    { label: text.quit, accelerator: 'CommandOrControl+Q', click: () => app.quit() },
  ]
  if (!app.isPackaged) view.push({ role: 'toggleDevTools' })
  Menu.setApplicationMenu(Menu.buildFromTemplate([{ label: 'Helium', submenu: view }]))
}

function createTray() {
  tray = new Tray(iconFile('32x32.png'))
  tray.setToolTip('Helium')
  tray.setContextMenu(
    Menu.buildFromTemplate([
      { label: text.open, click: showWindow },
      { label: text.quit, click: () => app.quit() },
    ]),
  )
  tray.on('click', showWindow)
}

// ---------------------------------------------------------------------------

if (!app.requestSingleInstanceLock()) {
  app.quit()
} else {
  app.on('second-instance', showWindow)
  app.on('before-quit', () => {
    quitting = true
    // Chromium writes cookies with a delay; without this a fresh sign-in
    // could be lost.
    session.defaultSession.cookies.flushStore().catch(() => undefined)
  })
  app.on('window-all-closed', () => app.quit())
  app.on('will-quit', () => {
    tray?.destroy()
    portal.disconnect()
  })
  app.whenReady().then(() => {
    text = strings(app.getPreferredSystemLanguages()[0] ?? app.getLocale())
    hotkeys = new Hotkeys(portal, store, { ptt: text.ptt, mute: text.mute, deafen: text.deafen })
    servePicker()
    setUpSession(session.defaultSession)
    setMenu()
    createWindow()
    win?.setMenuBarVisibility(false)
    createTray()
  })
}
