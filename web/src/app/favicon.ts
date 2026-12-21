// The browser tab shows the server icon while the server has one.

import { useEffect } from 'react'

const originals = new WeakMap<HTMLLinkElement, { href: string | null; type: string | null; sizes: string | null }>()

/** Shows the server icon in the browser tab (null restores the Helium icons). */
export function setFavicon(url: string | null): void {
  for (const link of document.querySelectorAll<HTMLLinkElement>('link[rel="icon"]')) {
    let o = originals.get(link)
    if (!o) {
      o = { href: link.getAttribute('href'), type: link.getAttribute('type'), sizes: link.getAttribute('sizes') }
      originals.set(link, o)
    }
    const attrs: [string, string | null][] = url
      ? [
          ['href', url],
          ['type', null],
          ['sizes', null],
        ]
      : [
          ['href', o.href],
          ['type', o.type],
          ['sizes', o.sizes],
        ]
    for (const [name, value] of attrs) {
      if (value === null) link.removeAttribute(name)
      else link.setAttribute(name, value)
    }
  }
}

/** Keeps the browser tab icon on the given server icon while mounted. */
export function useFavicon(url: string | null | undefined): void {
  useEffect(() => {
    if (!url) return
    setFavicon(url)
    return () => setFavicon(null)
  }, [url])
}
