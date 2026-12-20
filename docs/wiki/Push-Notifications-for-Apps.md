# Push notifications for the mobile apps

Browsers receive push notifications through Web Push, which works without
any setup. The Android and iOS [apps](Mobile-and-Desktop-Apps) use Firebase
Cloud Messaging (FCM) and the Apple Push Notification service (APNs)
instead. Helium sends these notifications itself, without a relay service,
so every server that should push to the apps needs the credentials.

> [!IMPORTANT]
> The credentials must belong to whoever builds and publishes the app: the
> Android package name and the iOS bundle ID (`io.github.argonhc.helium`)
> have to match the build your members use. If you build and publish your
> own app, use your own Firebase project and Apple Developer account.

Enter the credentials under **Administration › Integrations › Push
notifications for the mobile apps** (needs *Manage server*). They are stored
encrypted and never shown again.

## Android (Firebase Cloud Messaging)

1. In the [Firebase console](https://console.firebase.google.com), create a
   project and add an Android app with the package name
   `io.github.argonhc.helium`.
2. Download `google-services.json`. It goes into the app build (as the
   repository secret `ANDROID_GOOGLE_SERVICES_JSON` for the GitHub Actions
   build); without it, the app works but cannot receive push.
3. In Firebase, open *Project settings › Service accounts › Generate new
   private key*. Upload this JSON file in Helium as **Service account key
   (JSON)**.

## iOS (Apple Push Notification service)

1. In your [Apple Developer account](https://developer.apple.com/account),
   register the App ID `io.github.argonhc.helium` with the *Push
   Notifications* capability.
2. Under *Keys › +*, enable *Apple Push Notifications service (APNs)*,
   download the `.p8` file and note the key ID and your team ID.
3. In Helium, enter **Key ID**, **Team ID**, **Bundle ID** and the
   **Authentication key (.p8)**.

Debug builds from Xcode register in the APNs sandbox, TestFlight and App
Store builds in production. The app tells the server which one it uses, so
both work with the same key.

## Testing

**Send a test notification** sends a notification to the apps you are signed
in with and reports how many devices received it. The page also shows how
many devices are registered per platform.

## What members get

Members turn push on under **Settings › Notifications** in the app. They then
receive mentions, direct messages, missed calls, event reminders and, for
channels set to *All messages*, every message, with the same rules as in
the browser (muted conversations, quiet hours, do not disturb). Signing out
removes the device.

Building the apps yourself, including Android signing, is described in
[`clients/README.md`](https://github.com/ArgonHC/Helium/blob/main/clients/README.md).
