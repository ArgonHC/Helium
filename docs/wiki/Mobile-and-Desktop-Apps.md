# Mobile and desktop apps

Helium works in every modern browser and can be installed as a web app
(PWA). In addition there are native apps for **Android**, **iOS**,
**Windows**, **macOS** and **Linux** (Bazzite, Fedora and others). They load the web app of the server you choose,
so one app works with every Helium server and never needs an update when the
server is updated.

> [!NOTE]
> The apps are new (since Helium 0.4.0) and have not been tested widely on
> real devices yet. Please report problems as
> [issues](https://github.com/ArgonHC/Helium/issues/new/choose).

## What the apps add

| | Android | iOS | Windows, macOS, Linux |
|---|---|---|---|
| Voice and calls with the screen off or the app in the background | ✅ | ✅ | ✅ (tray) |
| Push notifications while the app is closed | ✅ | ✅ | stays connected in the tray |
| Global push-to-talk, mute and deafen keys | – | – | ✅ |
| Notifications while connected | ✅ | ✅ | ✅ |

## Download and install

Your Helium server offers the installers directly:

- The **dashboard** shows the installer for your system. Close the hint if
  you do not need it.
- **Settings › App downloads** lists all systems.
- Before signing in: **Get the app** at the bottom of the sign-in page, or
  `https://<your server>/download`.

The files come from the
[releases page](https://github.com/ArgonHC/Helium/releases). If a release
has no installer for a system yet, the server offers the one of the previous
release, which works just as well. A server with update checks turned off
only links to the releases page.

| System | File |
|---|---|
| Windows 10/11 (64-bit) | `Helium_<version>_x64-setup.exe` |
| macOS (Apple Silicon and Intel) | `Helium_<version>_universal.dmg` |
| Linux (64-bit x86: Bazzite, Fedora, SteamOS, Ubuntu, …) | `Helium-<version>-linux-x86_64.flatpak` |
| Android | `Helium-<version>-android-*.apk` |

- **Windows**: the installer is not code-signed yet. SmartScreen warns on
  first start: choose *More info › Run anyway*.
- **macOS**: open the DMG and drag Helium into *Applications*. The app is
  not notarized yet, so macOS blocks the first start: open *System
  Settings › Privacy & Security* and choose *Open Anyway*. If macOS says
  that Helium 0.4.0 or 0.5.0 is damaged (these builds have no signature at
  all), run `xattr -cr /Applications/Helium.app` in the Terminal once.
- **Android**: allow your browser or file manager to install apps, then open
  the APK. Release 0.4.0 ships a test (debug) build without Android push;
  a later signed build cannot be installed over it, so uninstall the test
  build first.
- **iOS**: there is no App Store build yet. You can build and install the app
  yourself with Xcode and an Apple Developer account (see
  [`clients/README.md`](https://github.com/ArgonHC/Helium/blob/main/clients/README.md)).
- **Linux**: see the next section.

### Linux (Bazzite, Fedora and others)

The app is a [Flatpak](https://flatpak.org). It installs on Bazzite and other
image-based systems (Fedora Silverblue and Kinoite, SteamOS) without layering
packages, and the same way on a regular Fedora.

Open the downloaded file with your software center (Bazaar 0.8 or later,
Discover or GNOME Software), or install it in a terminal:

```sh
cd ~/Downloads
flatpak install --user ./Helium-*-linux-x86_64.flatpak
```

Flatpak downloads the runtime from Flathub the first time, unless another app
has brought it already. Helium then appears in the application menu.

- **Update**: install the newer file the same way. The app loads the web app
  from your server, so new Helium features arrive without it; a newer file
  mainly brings a newer browser engine.
- **Remove**: `flatpak uninstall --user io.github.argonhc.helium`, with
  `--delete-data` also the sign-in.
- The app is larger than on Windows and macOS, because it brings its own
  browser engine (Chromium): the web view of Linux systems (WebKitGTK) has no
  voice and video support.

### Installing the web app instead

In Chrome, Chromium or Edge, use the install icon in the address bar. On iPhone and
iPad, open the server in Safari and choose *Share › Add to Home Screen*;
this is also needed for push notifications on iOS.

## Connecting to a server

On first start, enter the address of your Helium server (for example
`chat.example.com`) and sign in as usual. The server needs a valid TLS
certificate (Let's Encrypt or another public CA) and Helium 0.4.0 or later.
If the server moves to a new domain, enter the new address once under
**Change server**.

To switch servers later, use **Settings › My account › App › Change server**
or the link at the bottom of the sign-in page. Each server keeps its own
sign-in.

## Phones (Android and iOS)

- Voice channels and calls keep running with the screen off or the app in
  the background. On Android an ongoing notification offers *Mute* and
  *Leave*.
- When the app is in the background without voice or a call, it disconnects
  after 30 seconds, so the server sends push notifications instead.
- **Push notifications** for mentions, direct messages, missed calls and
  event reminders work once the server administrator has set them up (see
  [Push for the mobile apps](Push-Notifications-for-Apps)). Turn them on
  under **Settings › Notifications**.
- Some Android vendors stop background apps aggressively. Allowing Helium to
  run unrestricted in the battery settings helps in voice channels.
- On iOS, incoming calls ring only while the app is open; otherwise you get
  a missed-call notification.

## Desktop (Windows, macOS and Linux)

- **Global hotkeys**: push-to-talk (your usual key from **Settings › Voice
  and audio**) and separate **mute** and **deafen** keys work while another
  program, such as a game, is in the foreground. Keyboard keys and middle or
  side mouse buttons are supported. They are only read while you are in a
  voice channel or call.
- On macOS, Helium asks once for *Input Monitoring*
  (*System Settings › Privacy & Security*); restart the app after allowing it.
- On **Linux** the keys belong to your system: open **Settings › Voice and
  audio › Global hotkeys › Choose keys** and pick them in the dialog of KDE
  Plasma or GNOME (48 or later). While you are in voice, the system keeps
  these keys from all other programs, so choose keys you do not type with,
  such as <kbd>Pause</kbd>, an F key or a combination. Change them later with
  **Change keys** or in the shortcut settings of your system.
- Closing the window keeps Helium running in the **tray**, with system
  notifications. Quit it from the tray menu to go offline. GNOME shows tray
  icons only with an extension such as *AppIndicator*; without a tray, closing
  the window quits Helium.
- **Screen sharing on Linux** opens the dialog of your desktop, where you pick
  a screen or window. It is shared without sound.

## Sign-in and links

- Single sign-on and sign-in with an account of another Helium server open
  inside the app. Some identity providers (for example Google) refuse
  embedded sign-ins; use a password or passkey there, or the browser.
- Links to other sites and files from chats open in your system browser.

## Security

Only the server you connected to may use the app's native functions; other
sites never get them. The desktop app grants that server notifications, the
hotkeys and the server switch, nothing else.
