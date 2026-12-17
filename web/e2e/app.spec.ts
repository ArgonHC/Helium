// Core flows against a real server: language switch, TOTP enrollment and
// sign-in, real-time chat, and a voice channel with two participants.

import { expect, test, type BrowserContext, type Page } from '@playwright/test'
import {
  ADMIN,
  MEMBER,
  PASSWORD,
  cspViolations,
  freshTotp,
  inboundAudioPackets,
  instrument,
  outputLevelDb,
  signIn,
  submitPassword,
} from './support'

test.describe.configure({ mode: 'serial' })

let adminSecret = ''

test('switches the interface language', async ({ page }) => {
  await page.goto('/login')
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
  await page.getByLabel('Language').selectOption('de')
  await expect(page.getByRole('heading', { name: 'Anmelden' })).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute('lang', 'de')
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Anmelden' })).toBeVisible()
})

test('rejects a wrong password', async ({ page }) => {
  await page.goto('/login')
  await page.getByLabel('User name or e-mail').fill(MEMBER)
  await page.getByLabel('Password', { exact: true }).fill(`${PASSWORD}-wrong`)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page).toHaveURL(/\/login$/)
})

test('administrator enrolls an authenticator app', async ({ page }) => {
  await submitPassword(page, ADMIN)
  await expect(page).toHaveURL(/\/setup-2fa$/)
  await page.getByRole('button', { name: 'Use an authenticator app' }).click()
  await expect(page.getByRole('img', { name: 'QR code for your authenticator app' })).toBeVisible()
  await page.getByText('Cannot scan? Enter this key manually').click()
  adminSecret = (await page.locator('details code').innerText()).replace(/\s+/g, '')
  expect(adminSecret).toMatch(/^[A-Z2-7]{16,}$/)

  await page.getByLabel('Code from your authenticator app').fill(await freshTotp(adminSecret))
  await page.getByLabel('Your current password').fill(PASSWORD)
  await page.getByRole('button', { name: 'Enable' }).click()

  await expect(page.getByRole('heading', { name: 'Your recovery codes' })).toBeVisible()
  const codes = page.getByRole('list', { name: 'Your recovery codes' }).getByRole('listitem')
  expect(await codes.count()).toBeGreaterThanOrEqual(8)
  const done = page.getByRole('button', { name: 'Continue' })
  await expect(done).toBeDisabled()
  await page.getByLabel('I have saved my recovery codes.').check()
  await done.click()
  await expect(page.getByRole('navigation', { name: 'Channels and direct messages' })).toBeVisible()
})

test('administrator signs in with the second factor and signs out', async ({ page }) => {
  test.skip(!adminSecret, 'needs the enrolled secret')
  await signIn(page, ADMIN, adminSecret)
  // The session survives a reload through the refresh cookie.
  await page.reload()
  await expect(page.getByRole('navigation', { name: 'Channels and direct messages' })).toBeVisible()
  await page.getByRole('region', { name: 'Your account' }).getByRole('button', { name: 'Sign out' }).click()
  // Signing out asks first.
  await page.getByRole('dialog', { name: 'Sign out?' }).getByRole('button', { name: 'Sign out' }).click()
  await expect(page).toHaveURL(/\/login$/)
  await page.goto('/')
  await expect(page).toHaveURL(/\/login$/)
})

test.describe('with two signed-in users', () => {
  let adminContext: BrowserContext
  let memberContext: BrowserContext
  let admin: Page
  let member: Page

  test.beforeAll(async ({ browser }) => {
    test.skip(!adminSecret, 'needs the enrolled secret')
    adminContext = await browser.newContext()
    memberContext = await browser.newContext()
    await instrument(adminContext)
    await instrument(memberContext)
    admin = await adminContext.newPage()
    member = await memberContext.newPage()
    await signIn(admin, ADMIN, adminSecret)
    await signIn(member, MEMBER)
  })

  test.afterAll(async () => {
    await adminContext?.close()
    await memberContext?.close()
  })

  test('chat messages and typing indicators arrive in real time', async () => {
    for (const page of [admin, member]) {
      await page.getByRole('link', { name: /general/ }).click()
      await expect(page.getByRole('textbox', { name: 'Message' })).toBeVisible()
    }
    const hello = `Hello from ${ADMIN} ${Date.now()}`
    await admin.getByRole('textbox', { name: 'Message' }).fill(hello)
    await admin.getByRole('textbox', { name: 'Message' }).press('Enter')
    await expect(member.getByRole('log').getByText(hello)).toBeVisible()
    await expect(admin.getByRole('log').getByText(hello)).toBeVisible()

    const reply = `Hi there ${Date.now()}`
    await member.getByRole('textbox', { name: 'Message' }).pressSequentially(reply, { delay: 10 })
    await expect(admin.getByText(`${MEMBER} is typing…`)).toBeVisible()
    await member.getByRole('button', { name: 'Send' }).click()
    await expect(admin.getByRole('log').getByText(reply)).toBeVisible()
    await expect(admin.getByText(`${MEMBER} is typing…`)).toBeHidden()

    // History is loaded from the server after a reload.
    await member.reload()
    await expect(member.getByRole('log').getByText(hello)).toBeVisible()
  })

  test('voice channel carries audio between participants', async () => {
    for (const page of [admin, member]) {
      await page.getByRole('button', { name: 'Join voice channel Lounge' }).click()
      await expect(page.getByRole('region', { name: 'Voice connection' }).getByText('Voice connected')).toBeVisible()
    }
    const lounge = (page: Page) => page.getByRole('button', { name: 'Join voice channel Lounge' }).locator('xpath=..')
    await expect(lounge(admin).getByRole('listitem')).toHaveCount(2)
    await expect(lounge(member).getByRole('listitem')).toHaveCount(2)

    // The server's active-speaker levels mark the other participant as speaking.
    await expect(lounge(admin).locator('li[data-speaking]', { hasText: MEMBER })).toBeVisible()
    await expect(lounge(member).locator('li[data-speaking]', { hasText: ADMIN })).toBeVisible()

    // Audio packets arrive and the decoded voice reaches the speakers.
    for (const page of [admin, member]) {
      await expect.poll(() => inboundAudioPackets(page), { timeout: 20_000 }).toBeGreaterThan(100)
      await expect.poll(() => outputLevelDb(page), { timeout: 20_000 }).toBeGreaterThan(-40)
    }

    // Muting stops the transmission: the other side falls silent.
    await admin.getByRole('region', { name: 'Your account' }).getByRole('button', { name: 'Mute' }).click()
    await expect(lounge(member).locator('li[data-speaking]', { hasText: ADMIN })).toBeHidden()
    await expect.poll(() => outputLevelDb(member), { timeout: 20_000 }).toBeLessThan(-70)
    await admin.getByRole('region', { name: 'Your account' }).getByRole('button', { name: 'Unmute' }).click()
    await expect.poll(() => outputLevelDb(member), { timeout: 20_000 }).toBeGreaterThan(-40)

    await member.getByRole('region', { name: 'Voice connection' }).getByRole('button', { name: 'Leave' }).click()
    await expect(lounge(admin).getByRole('listitem')).toHaveCount(1)
  })

  test('runs without Content Security Policy violations', async () => {
    for (const page of [admin, member]) expect(await cspViolations(page)).toEqual([])
  })
})
