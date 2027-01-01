// Puts the app together in dist/Helium-linux-x64: Electron, app.asar with
// src/ and its one dependency, and the files it shares with the other apps.
// flatpak/io.github.argonhc.helium.yml wraps the folder into the Flatpak.

import { chmod, cp, mkdir, readFile, rm, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { flipFuses, FuseV1Options, FuseVersion } from '@electron/fuses'
import { packager } from '@electron/packager'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const clients = path.dirname(root)
const version = (await readFile(path.join(clients, '../VERSION'), 'utf8')).trim()

const [dir] = await packager({
  dir: root,
  out: path.join(root, 'dist'),
  overwrite: true,
  platform: 'linux',
  arch: 'x64',
  name: 'Helium',
  executableName: 'helium',
  appVersion: version,
  // app.getVersion() reads the version from package.json.
  afterCopy: [
    async ({ buildPath }) => {
      const file = path.join(buildPath, 'package.json')
      const { scripts, devDependencies, ...pkg } = JSON.parse(await readFile(file, 'utf8'))
      await writeFile(file, JSON.stringify({ ...pkg, version }, null, 2))
    },
  ],
  asar: true,
  ignore: [/^\/(dist|flatpak|scripts|test)($|\/)/, /^\/\.gitignore$/, /^\/\.flatpak-builder($|\/)/],
})

// The packager works in a private temporary folder and moves it here.
await chmod(dir, 0o755)
const resources = path.join(dir, 'resources')
await cp(path.join(clients, 'connect'), path.join(resources, 'connect'), { recursive: true })
await mkdir(path.join(resources, 'icons'), { recursive: true })
for (const icon of ['32x32.png', '128x128@2x.png']) {
  await cp(path.join(clients, 'desktop/src-tauri/icons', icon), path.join(resources, 'icons', icon))
}
// The description for software centers, with the version filled in.
const metainfo = 'io.github.argonhc.helium.metainfo.xml'
const xml = await readFile(path.join(root, 'flatpak', metainfo), 'utf8')
await writeFile(path.join(root, 'dist', metainfo), xml.replace('@VERSION@', version).replace('@DATE@', new Date().toISOString().slice(0, 10)))

// The sandbox of the Flatpak replaces the setuid helper.
await rm(path.join(dir, 'chrome-sandbox'), { force: true })

await flipFuses(path.join(dir, 'helium'), {
  version: FuseVersion.V1,
  [FuseV1Options.RunAsNode]: false,
  [FuseV1Options.EnableNodeOptionsEnvironmentVariable]: false,
  [FuseV1Options.EnableNodeCliInspectArguments]: false,
  [FuseV1Options.OnlyLoadAppFromAsar]: true,
  [FuseV1Options.GrantFileProtocolExtraPrivileges]: false,
})
console.log(`Helium ${version}: ${path.relative(process.cwd(), dir)}`)
