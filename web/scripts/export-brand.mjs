// Exports the raster brand assets from the vector sources in docs/brand:
// PWA icons, Apple touch icon, notification badge, favicon.ico and the
// GitHub social preview image. Run it after changing a source file:
//
//   cd web && npx playwright install chromium && npm run brand
//
// The social preview uses the Inter and JetBrains Mono fonts; install them
// locally so that the output matches the committed image.
import { chromium } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { copyFile, writeFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'

const root = new URL('../../', import.meta.url)
const brand = new URL('docs/brand/', root)
const publicDir = new URL('web/public/', root)
const iconsDir = new URL('icons/', publicDir)

/** Square PNG exports: source file, transparent background, outputs. */
const icons = [
  { source: 'app-icon.svg', transparent: true, outputs: [['icon-192.png', 192], ['icon-512.png', 512]] },
  { source: 'app-icon-maskable.svg', transparent: false, outputs: [['icon-maskable-512.png', 512]] },
  { source: 'app-icon-full.svg', transparent: false, outputs: [['apple-touch-icon.png', 180]] },
  { source: 'badge.svg', transparent: true, outputs: [['badge-96.png', 96]] },
]
const faviconSizes = [16, 32, 48]

async function renderSvg(page, svg, size, transparent) {
  await page.setViewportSize({ width: size, height: size })
  await page.setContent(
    `<!doctype html><style>html,body{margin:0;background:transparent}svg{display:block;width:${size}px;height:${size}px}</style>${svg}`,
  )
  return page.screenshot({ type: 'png', omitBackground: transparent })
}

/** Packs PNG images into an ICO container (PNG payloads, Windows Vista+). */
function packIco(images) {
  const header = Buffer.alloc(6)
  header.writeUInt16LE(0, 0)
  header.writeUInt16LE(1, 2)
  header.writeUInt16LE(images.length, 4)
  const directory = Buffer.alloc(16 * images.length)
  let offset = header.length + directory.length
  images.forEach(({ size, data }, i) => {
    const entry = i * 16
    directory.writeUInt8(size >= 256 ? 0 : size, entry)
    directory.writeUInt8(size >= 256 ? 0 : size, entry + 1)
    directory.writeUInt8(0, entry + 2)
    directory.writeUInt8(0, entry + 3)
    directory.writeUInt16LE(1, entry + 4)
    directory.writeUInt16LE(32, entry + 6)
    directory.writeUInt32LE(data.length, entry + 8)
    directory.writeUInt32LE(offset, entry + 12)
    offset += data.length
  })
  return Buffer.concat([header, directory, ...images.map((image) => image.data)])
}

const browser = await chromium.launch({ executablePath: process.env.HELIUM_CHROMIUM_PATH || undefined })
try {
  const page = await browser.newPage({ deviceScaleFactor: 1 })

  for (const { source, transparent, outputs } of icons) {
    const svg = readFileSync(new URL(source, brand), 'utf8')
    for (const [name, size] of outputs) {
      await writeFile(new URL(name, iconsDir), await renderSvg(page, svg, size, transparent))
      console.info(`web/public/icons/${name}`)
    }
  }

  const favicon = readFileSync(new URL('favicon.svg', brand), 'utf8')
  const favicons = []
  for (const size of faviconSizes) favicons.push({ size, data: await renderSvg(page, favicon, size, true) })
  await writeFile(new URL('favicon.ico', publicDir), packIco(favicons))
  console.info('web/public/favicon.ico')

  await copyFile(new URL('app-icon.svg', brand), new URL('icon.svg', iconsDir))
  await copyFile(new URL('favicon.svg', brand), new URL('favicon.svg', iconsDir))
  console.info('web/public/icons/icon.svg, web/public/icons/favicon.svg')

  await page.setViewportSize({ width: 1280, height: 640 })
  await page.goto(new URL('social-preview.html', brand).href)
  await page.evaluate(() => globalThis.document.fonts.ready)
  await page.screenshot({ path: fileURLToPath(new URL('social-preview.png', brand)), type: 'png' })
  console.info('docs/brand/social-preview.png')
} finally {
  await browser.close()
}
