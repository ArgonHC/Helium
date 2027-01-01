// Texts of the app itself (the web app brings its own translations).
'use strict'

const TEXT = {
  en: {
    open: 'Open Helium',
    quit: 'Quit Helium',
    reload: 'Reload',
    zoomIn: 'Zoom in',
    zoomOut: 'Zoom out',
    zoomReset: 'Actual size',
    cut: 'Cut',
    copy: 'Copy',
    paste: 'Paste',
    selectAll: 'Select all',
    copyLink: 'Copy link address',
    copyImage: 'Copy image',
    downloaded: 'Download finished',
    ptt: 'Push-to-talk (hold)',
    mute: 'Turn the microphone on or off',
    deafen: 'Turn sound and microphone off or on',
  },
  de: {
    open: 'Helium öffnen',
    quit: 'Helium beenden',
    reload: 'Neu laden',
    zoomIn: 'Vergrößern',
    zoomOut: 'Verkleinern',
    zoomReset: 'Originalgröße',
    cut: 'Ausschneiden',
    copy: 'Kopieren',
    paste: 'Einfügen',
    selectAll: 'Alles auswählen',
    copyLink: 'Adresse des Links kopieren',
    copyImage: 'Bild kopieren',
    downloaded: 'Download abgeschlossen',
    ptt: 'Push-to-Talk (gedrückt halten)',
    mute: 'Mikrofon ein- oder ausschalten',
    deafen: 'Ton und Mikrofon aus- oder einschalten',
  },
}

/** @param {string} locale */
function strings(locale) {
  return locale.toLowerCase().startsWith('de') ? TEXT.de : TEXT.en
}

module.exports = { strings }
