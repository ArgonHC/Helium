# Helium apps

The apps are thin native shells around the web app of a Helium server. They
bundle only a server picker (`connect/`) and then load the chosen server's own
web app, so an app never needs an update when the server is updated. On top
of the browser version they add:

| | Android | iOS | Windows, macOS, Linux |
|---|---|---|---|
| Voice and calls with the screen off or the app in the background | ✅ foreground service | ✅ background audio | ✅ tray |
| Push notifications while the app is closed | ✅ FCM | ✅ APNs | stays connected in the tray |
| Global push-to-talk, mute and deafen keys | – | – | ✅ |
| Notifications while connected | ✅ | ✅ | ✅ |

| Folder | What it is |
|---|---|
| `connect/` | Server picker (plain HTML, CSS and JavaScript) shared by all apps |
| `mobile/` | Android and iOS app ([Capacitor](https://capacitorjs.com)) |
| `desktop/` | Windows and macOS app ([Tauri](https://tauri.app)) |
| `linux/` | Linux app ([Electron](https://www.electronjs.org)), packaged as a [Flatpak](https://flatpak.org) |

The web app side lives in `web/src/native/`.

## Requirements for the server

- A TLS certificate from a public CA (Let's Encrypt, or your own one imported
  in the admin panel). The apps only connect over https. A self-signed
  certificate works in the Windows, macOS and iOS apps only after it was
  installed as trusted on the device; the Android app accepts no
  user-installed certificates, and the Linux app does not see the ones of the
  system.
- Helium 0.4.0 or later (the picker checks `GET /api/client`, which older servers do not have).
- For push notifications on phones: credentials under *Admin › Integrations ›
  Push notifications for the mobile apps* (see below).

## Builds from GitHub Actions

`.github/workflows/apps.yml` builds every app on changes in `clients/` and
for release tags:

| Job | Output |
|---|---|
| Android app | APK (signed release build with the secrets below, else a debug build) |
| iOS app | Simulator build only: a check that the project compiles |
| Desktop app (Windows) | NSIS installer `Helium_<version>_x64-setup.exe` |
| Desktop app (macOS) | `Helium_<version>_universal.dmg` (Apple Silicon and Intel) |
| Linux app (Flatpak) | `Helium-<version>-linux-x86_64.flatpak`; CI also installs and starts it |

For a tag `v*.*.*` the APK, the desktop installers and the Flatpak are attached to the
GitHub release of that tag (publish the release first; the job can be re-run).
If the build of one platform fails, the others are attached anyway and the
last job names the missing one; *Re-run failed jobs* adds it later. Helium
servers find the files by their names (`*-setup.exe`, `*.dmg`, `*.flatpak`, `*.apk`) and
offer them to their members, so keep these patterns.
The app version is always taken from `VERSION`.

Repository secrets (*Settings › Secrets and variables › Actions*), all optional:

| Secret | Purpose |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | Upload keystore, base64 encoded (`base64 -w0 helium.keystore`) |
| `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD` | Its passwords and key alias |
| `ANDROID_GOOGLE_SERVICES_JSON` | Content of `google-services.json` from Firebase (push on Android) |

Create a keystore once and keep it safe; Android only installs updates signed
with the same key:

```sh
keytool -genkeypair -v -keystore helium.keystore -alias helium -keyalg RSA -keysize 4096 -validity 10000
```

The desktop installers are not code-signed with a certificate. Windows
SmartScreen and macOS Gatekeeper warn on first start (macOS: *System
Settings › Privacy & Security › Open Anyway*). The macOS app has an ad-hoc
signature, without which Apple Silicon refuses to start it. Signing needs a
code signing certificate (Windows) or an Apple Developer ID; see the Tauri
guides on [Windows](https://tauri.app/distribute/sign/windows/) and
[macOS](https://tauri.app/distribute/sign/macos/) code signing.

## Push notifications

The server sends native push itself; there is no relay service. The
credentials therefore have to belong to whoever builds and publishes the app
(the bundle ID / application ID must match). Every server that should push
to that build needs them.

### Android (Firebase Cloud Messaging)

1. Create a project in the [Firebase console](https://console.firebase.google.com)
   and add an Android app with the package name `io.github.argonhc.helium`.
2. Download `google-services.json` and store its content in the
   `ANDROID_GOOGLE_SERVICES_JSON` secret (or copy it to
   `mobile/android/app/` for a local build). Without it the app works, but
   without push.
3. *Project settings › Service accounts › Generate new private key*: paste
   or upload this JSON file in Helium under *Admin › Integrations*.

### iOS (Apple Push Notification service)

1. In the [Apple Developer account](https://developer.apple.com/account),
   register the App ID `io.github.argonhc.helium` with the *Push
   Notifications* capability.
2. *Keys › +*, enable *Apple Push Notifications service (APNs)*, download the
   `.p8` file and note the key ID and your team ID.
3. Enter key ID, team ID, bundle ID and the `.p8` key in Helium under
   *Admin › Integrations*.

Debug builds from Xcode register in the APNs sandbox, TestFlight and App Store
builds in production; the app reports which one, so both work with the same
key. *Send a test notification* on the admin page goes to your own devices.

## Building locally

### Mobile (`mobile/`)

Needs Node.js 24, plus Android Studio (Android) or a current Xcode on a Mac (iOS).

```sh
cd clients/mobile
npm ci
npx cap sync          # copies connect/ and the configuration into the projects
npx cap open android  # or: npx cap open ios
```

- Android: build and run from Android Studio, or `cd android && ./gradlew assembleDebug`.
  For a signed release build set `HELIUM_ANDROID_KEYSTORE` (path),
  `HELIUM_ANDROID_KEYSTORE_PASSWORD`, `HELIUM_ANDROID_KEY_ALIAS` and
  `HELIUM_ANDROID_KEY_PASSWORD`, then run `./gradlew assembleRelease`
  (or `bundleRelease` for Google Play).
- iOS: select your team under *Signing & Capabilities* in Xcode, then run on
  a device or archive for TestFlight and the App Store
  (*Product › Archive*). The project already declares push notifications,
  background audio and the microphone and camera usage texts.

### Desktop (`desktop/`)

Needs Node.js 20 or later, Rust (stable) and the
[Tauri prerequisites](https://tauri.app/start/prerequisites/) of your system.

```sh
cd clients/desktop
npm ci
npx tauri dev     # run
npx tauri build   # installer for this system
```

Linux builds of this app compile and run for development, but are not
shipped: WebKitGTK has no WebRTC, so voice does not work (disabled in 2.54,
announced for the
[next release cycle](https://webkitgtk.org/2026/09/16/webkitgtk-2.54-highlights.html)).
Linux has its own app instead.

### Linux (`linux/`)

Needs Node.js 22.12 or later.

```sh
cd clients/linux
npm ci
npm start         # run
npm test          # unit tests; the shortcut tests start a private dbus-daemon
npm run package   # dist/Helium-linux-x64, runs without Flatpak
```

The Flatpak needs `flatpak` and `flatpak-builder` (on Bazzite
`flatpak install flathub org.flatpak.Builder`, then
`flatpak run org.flatpak.Builder` instead of `flatpak-builder`):

```sh
flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
flatpak-builder --user --install --install-deps-from=flathub --force-clean \
  dist/build flatpak/io.github.argonhc.helium.yml
flatpak run io.github.argonhc.helium
```

- `src/preload.js` offers the part of Tauri's interface that the server
  picker and `web/src/native/desktop.ts` use. New commands for the desktop
  apps therefore belong into both `desktop/src-tauri/src/main.rs` and
  `linux/src/main.js`.
- Global hotkeys go through the
  [GlobalShortcuts portal](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.GlobalShortcuts.html),
  because Wayland does not let apps read keys of other windows. The portal
  identifies the app by its Flatpak ID; outside of Flatpak it may refuse.
- Electron brings the browser engine and its security fixes. Dependabot
  proposes updates once a month.

## Behaviour and limits

- **Server switch:** *Settings › My account › App › Change server*, or the
  link at the bottom of the sign-in page. Each server keeps its own sign-in.
- **Sign-in with other sites:** SSO and sign-in with an account of another
  Helium server open inside the app. Some identity providers (Google) refuse
  sign-ins in embedded web views; use a password or passkey there, or the
  browser.
- **Links:** links to other sites and files from chats open in the system
  browser; the desktop app saves other downloads (backups) to the Downloads
  folder.
- **Background:** the phone apps close the connection 30 seconds after they
  went to the background (unless voice or a call is active), so that the
  server sends push notifications instead. Some Android vendors stop
  background apps aggressively; allowing Helium to run unrestricted in the
  battery settings helps in voice channels.
- **iOS:** voice keeps running with the screen locked through background
  audio. Incoming calls ring only while the app is open; otherwise a
  missed-call notification arrives (no CallKit).
- **Global hotkeys (desktop):** they are only read while you are in a voice
  channel or call. On Linux the system asks for the keys and reserves them
  during that time. On macOS, Helium asks for *Input Monitoring*
  (*System Settings › Privacy & Security*); restart the app after allowing it.
- **Security:** only the server you connected to may use the app's native
  functions; other sites never load with them. The desktop apps grant that
  server notifications, the hotkeys above and the server switch, nothing else.
