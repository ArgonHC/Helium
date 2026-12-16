import { useEffect, useRef } from 'react'

/** Renders a MediaStream in a muted, inline video element. */
export function VideoView({ stream, mirror = false, label, fit = 'cover' }: { stream: MediaStream; mirror?: boolean; label: string; fit?: 'cover' | 'contain' }) {
  const ref = useRef<HTMLVideoElement>(null)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    el.srcObject = stream
    void el.play().catch(() => undefined)
    return () => {
      el.srcObject = null
    }
  }, [stream])
  return (
    <video
      ref={ref}
      aria-label={label}
      autoPlay
      playsInline
      muted
      className={`h-full w-full bg-black ${fit === 'cover' ? 'object-cover' : 'object-contain'} ${mirror ? '-scale-x-100' : ''}`}
    />
  )
}
