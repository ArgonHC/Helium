// Server picker of the Helium apps (Android, iOS, desktop). It checks that
// the address belongs to a Helium server (GET /api/client, CORS) and asks
// the native shell to open it; the shell then loads the server's own web
// app. Recent servers are kept in localStorage.
'use strict'

const TEXT = {
  en: {
    title: 'Connect to your Helium server',
    lead: 'Enter the address you open Helium with in the browser.',
    address: 'Server address',
    connect: 'Connect',
    connecting: 'Connecting…',
    recent: 'Recent servers',
    remove: 'Remove {host}',
    invalid: 'Enter an address like chat.example.com.',
    https: 'Helium apps only connect over https.',
    unreachable: 'The server cannot be reached. Check the address and your connection.',
    notHelium: 'This address does not belong to a Helium server, or the server runs an older version.',
    failed: 'The app could not open the server.',
  },
  de: {
    title: 'Mit deinem Helium-Server verbinden',
    lead: 'Gib die Adresse ein, mit der du Helium im Browser öffnest.',
    address: 'Serveradresse',
    connect: 'Verbinden',
    connecting: 'Verbinde …',
    recent: 'Zuletzt verwendet',
    remove: '{host} entfernen',
    invalid: 'Gib eine Adresse wie chat.example.com ein.',
    https: 'Die Helium-Apps verbinden sich nur über https.',
    unreachable: 'Der Server ist nicht erreichbar. Prüfe die Adresse und deine Verbindung.',
    notHelium: 'Unter dieser Adresse läuft kein Helium-Server, oder seine Version ist zu alt.',
    failed: 'Die App konnte den Server nicht öffnen.',
  },
}

const lang = (navigator.language || 'en').toLowerCase().startsWith('de') ? 'de' : 'en'
const t = (key, vars = {}) => TEXT[lang][key].replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? '')

const STORAGE_KEY = 'helium.servers'
const MAX_RECENT = 8

/** Native shell: Capacitor (Android, iOS) or Tauri (desktop). */
function openServer(url) {
  const cap = window.Capacitor
  if (cap && typeof cap.nativePromise === 'function') return cap.nativePromise('Helium', 'connect', { url })
  const tauri = window.__TAURI_INTERNALS__
  if (tauri && typeof tauri.invoke === 'function') return tauri.invoke('connect_server', { url })
  window.location.assign(url)
  return Promise.resolve()
}

/** Normalizes user input to an https origin, or throws an error key. */
function normalize(input) {
  let value = input.trim()
  if (!value) throw new Error('invalid')
  if (/^http:\/\//i.test(value)) throw new Error('https')
  if (!/^https:\/\//i.test(value)) value = `https://${value}`
  let u
  try {
    u = new URL(value)
  } catch {
    throw new Error('invalid')
  }
  if (u.protocol !== 'https:' || !u.hostname || u.username || u.password || !/[.:]/.test(u.host)) throw new Error('invalid')
  return u.origin
}

async function probe(origin) {
  const ctrl = new AbortController()
  const timer = setTimeout(() => ctrl.abort(), 10000)
  let res
  try {
    res = await fetch(`${origin}/api/client`, { signal: ctrl.signal, credentials: 'omit', cache: 'no-store' })
  } catch {
    throw new Error('unreachable')
  } finally {
    clearTimeout(timer)
  }
  let body = null
  try {
    body = await res.json()
  } catch {
    body = null
  }
  if (!res.ok || !body || body.app !== 'helium') throw new Error('notHelium')
  return typeof body.server_name === 'string' && body.server_name ? body.server_name.slice(0, 100) : new URL(origin).host
}

function loadRecent() {
  try {
    const list = JSON.parse(localStorage.getItem(STORAGE_KEY) || '[]')
    return Array.isArray(list) ? list.filter((s) => s && typeof s.url === 'string' && typeof s.name === 'string') : []
  } catch {
    return []
  }
}

function saveRecent(list) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(list.slice(0, MAX_RECENT)))
  } catch {
    // Private mode or full storage: the list is a convenience only.
  }
}

const form = document.getElementById('connect')
const input = document.getElementById('address')
const submit = document.getElementById('submit')
const error = document.getElementById('error')
const recent = document.getElementById('recent')
const servers = document.getElementById('servers')

function showError(key) {
  error.textContent = TEXT[lang][key] ? t(key) : t('failed')
  error.hidden = false
}

function setBusy(busy) {
  submit.disabled = busy
  input.disabled = busy
  submit.textContent = busy ? t('connecting') : t('connect')
  for (const b of servers.querySelectorAll('button')) b.disabled = busy
}

async function connect(raw) {
  error.hidden = true
  let origin
  try {
    origin = normalize(raw)
  } catch (err) {
    showError(err.message)
    return
  }
  setBusy(true)
  try {
    const name = await probe(origin)
    saveRecent([{ url: origin, name }, ...loadRecent().filter((s) => s.url !== origin)])
    await openServer(origin)
  } catch (err) {
    showError(err && err.message)
    setBusy(false)
    renderRecent()
  }
}

function renderRecent() {
  const list = loadRecent()
  servers.replaceChildren()
  recent.hidden = list.length === 0
  for (const s of list) {
    const host = new URL(s.url).host
    const li = document.createElement('li')
    const open = document.createElement('button')
    open.type = 'button'
    open.className = 'open'
    const name = document.createElement('span')
    name.className = 'name'
    name.textContent = s.name
    const hostEl = document.createElement('span')
    hostEl.className = 'host'
    hostEl.textContent = host
    open.append(name, hostEl)
    open.addEventListener('click', () => {
      input.value = host
      void connect(s.url)
    })
    const remove = document.createElement('button')
    remove.type = 'button'
    remove.className = 'remove'
    remove.textContent = '×'
    remove.title = t('remove', { host })
    remove.setAttribute('aria-label', t('remove', { host }))
    remove.addEventListener('click', () => {
      saveRecent(loadRecent().filter((x) => x.url !== s.url))
      renderRecent()
    })
    li.append(open, remove)
    servers.append(li)
  }
}

document.documentElement.lang = lang
for (const el of document.querySelectorAll('[data-i18n]')) el.textContent = t(el.dataset.i18n)
document.title = 'Helium'
form.addEventListener('submit', (e) => {
  e.preventDefault()
  void connect(input.value)
})
renderRecent()
// unreachable.html is the error page of the apps (the chosen server did not load).
const hint = document.body.dataset.error
if (hint && TEXT[lang][hint]) {
  showError(hint)
  const last = loadRecent()[0]
  if (last) input.value = new URL(last.url).host
}
// The desktop app starts here with the last server and connects right away,
// so that an unreachable server shows this page with a retry.
const resume = new URLSearchParams(window.location.search).get('resume')
if (resume) {
  try {
    input.value = new URL(resume).host
    void connect(resume)
  } catch {
    // Not a URL: the picker stays empty.
  }
}
