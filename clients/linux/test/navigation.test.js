'use strict'

const assert = require('node:assert/strict')
const { describe, it } = require('node:test')
const { isExternal, isPicker, navigationTarget, normalizeServer, originOf } = require('../src/navigation')

const server = 'https://chat.example.com'

describe('navigation rules', () => {
  const target = (url, options = {}) => navigationTarget(url, { server, signingIn: false, ...options })

  it('keeps the picker and the connected server in the window', () => {
    assert.equal(target('helium://app/index.html'), 'window')
    assert.equal(target('https://chat.example.com/channels/1'), 'window')
    assert.equal(target('about:blank'), 'window')
  })

  it('opens files and other sites in the browser', () => {
    assert.equal(target('https://chat.example.com/api/files/1?exp=1&sig=x'), 'browser')
    assert.equal(target('https://example.org/'), 'browser')
    assert.equal(target('https://chat.example.com:8443/'), 'browser')
    assert.equal(target('https://chat.example.com.evil.test/'), 'browser')
    assert.equal(target('mailto:a@example.com'), 'browser')
  })

  it('allows other https sites only during a sign-in', () => {
    assert.equal(target('https://id.example.org/auth', { signingIn: true }), 'window')
    assert.equal(target('http://id.example.org/auth', { signingIn: true }), 'browser')
  })

  it('blocks local files and other programs', () => {
    for (const url of ['file:///etc/passwd', 'javascript:alert(1)', 'data:text/html,x', 'steam://run/1', 'not a url']) {
      assert.equal(target(url), 'block', url)
      assert.equal(target(url, { signingIn: true }), 'block', url)
      assert.equal(isExternal(url), false, url)
    }
  })

  it('does not take other hosts of the picker scheme for the picker', () => {
    assert.equal(isPicker('helium://app/index.html'), true)
    assert.equal(isPicker('helium://other/index.html'), false)
    assert.equal(target('helium://other/index.html'), 'block')
    assert.equal(originOf('file:///etc/passwd'), null)
  })
})

describe('server addresses', () => {
  it('accepts https origins only', () => {
    assert.equal(normalizeServer(' https://chat.example.com/login?x=1 '), 'https://chat.example.com')
    assert.equal(normalizeServer('https://chat.example.com:8443'), 'https://chat.example.com:8443')
    for (const url of ['http://chat.example.com', 'https://user:pw@chat.example.com', 'chat.example.com', '', null, 5]) {
      assert.equal(normalizeServer(url), null, String(url))
    }
  })
})
