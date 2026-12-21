// The server's own icon, or the Helium logo while the server has none (or
// its image cannot be loaded).

import { useState } from 'react'
import { useRealtime } from '../stores/realtime'
import { Logo } from './ui'

export function ServerIcon({ size = 32, className = '', url }: { size?: number; className?: string; url?: string | null }) {
  const own = useRealtime((s) => s.server?.icon_url ?? null)
  const src = url === undefined ? own : url
  const [failed, setFailed] = useState<string | null>(null)
  if (!src || failed === src) return <Logo size={size} className={className} />
  return (
    <img
      src={src}
      alt=""
      width={size}
      height={size}
      draggable={false}
      onError={() => setFailed(src)}
      className={`shrink-0 rounded-[20%] object-contain ${className}`}
      style={{ width: size, height: size }}
    />
  )
}
