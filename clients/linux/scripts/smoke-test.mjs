// Starts the installed Flatpak and checks that the server picker shows up
// inside the sandbox and that a second start finds the running app. Needs a
// display and a session bus: xvfb-run -a dbus-run-session -- node scripts/smoke-test.mjs

import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { setTimeout as sleep } from 'node:timers/promises'

const APP_ID = 'io.github.argonhc.helium'
const PORT = 9333

const run = (...args) => spawn('flatpak', ['run', APP_ID, ...args], { stdio: 'inherit' })

async function pages() {
  const res = await fetch(`http://127.0.0.1:${PORT}/json/list`, { signal: AbortSignal.timeout(2000) })
  return (await res.json()).filter((t) => t.type === 'page')
}

/** Runs an expression in the page through the DevTools protocol. */
async function evaluate(page, expression) {
  const ws = new WebSocket(page.webSocketDebuggerUrl)
  await once(ws, 'open')
  ws.send(JSON.stringify({ id: 1, method: 'Runtime.evaluate', params: { expression, awaitPromise: true, returnByValue: true } }))
  const [message] = await once(ws, 'message')
  ws.close()
  return JSON.parse(message.data).result.result.value
}

const app = run(`--remote-debugging-port=${PORT}`)
const exited = once(app, 'exit')
let failed = false
try {
  let page
  for (let i = 0; i < 60 && !page; i++) {
    assert.equal(app.exitCode, null, 'the app quit on its own')
    await sleep(500)
    page = (await pages().catch(() => [])).find((p) => p.url.startsWith('helium://app/'))
  }
  assert.ok(page, 'the server picker did not load')
  assert.equal(await evaluate(page, `document.querySelector('#connect button').textContent.length > 0 && !!window.__TAURI_INTERNALS__`), true)
  assert.match(
    await evaluate(page, `window.__TAURI_INTERNALS__.invoke('connect_server', { url: 'http://insecure.example' }).catch(String)`),
    /must be an https URL/,
  )

  const second = run()
  const [code] = await Promise.race([once(second, 'exit'), sleep(15_000, ['still running'])])
  assert.equal(code, 0, `second start: ${code}`)
  assert.equal(app.exitCode, null, 'the second start ended the first one')
  assert.equal((await pages()).length, 1)
  console.log('The Flatpak starts, shows the server picker and runs only once.')
} catch (err) {
  failed = true
  console.error(err)
} finally {
  spawn('flatpak', ['kill', APP_ID], { stdio: 'inherit' })
  await Promise.race([exited, sleep(5000)])
}
process.exit(failed ? 1 : 0)
