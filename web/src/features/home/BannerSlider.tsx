// Dashboard banners: one image, or a slider that changes slides on its own
// (paused while pointed at or focused, and for reduced motion) and can be
// swiped, stepped with the arrows or picked with the dots.

import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Banner } from '../../api/types'
import { Icon } from '../../components/icons'
import { BANNER_RENEW_MS, useBanners } from '../../stores/banners'
import { bannerTarget, wrapIndex } from './banners'

const SWIPE_PX = 40

function prefersReducedMotion(): boolean {
  return typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches === true
}

/** Loads the banners and renews their signed image URLs while shown. */
function useBannerList(): { banners: Banner[]; intervalSeconds: number } {
  const banners = useBanners((s) => s.banners)
  const intervalSeconds = useBanners((s) => s.intervalSeconds)
  useEffect(() => {
    const refresh = () => void useBanners.getState().ensureFresh().catch(() => undefined)
    refresh()
    const timer = setInterval(refresh, BANNER_RENEW_MS / 3)
    return () => clearInterval(timer)
  }, [])
  return { banners, intervalSeconds }
}

export function BannerSlider() {
  const { banners, intervalSeconds } = useBannerList()
  if (banners.length === 0) return null
  return <Slider banners={banners} intervalSeconds={intervalSeconds} />
}

function Slider({ banners, intervalSeconds }: { banners: Banner[]; intervalSeconds: number }) {
  const { t } = useTranslation()
  const count = banners.length
  const [rawIndex, setIndex] = useState(0)
  const index = wrapIndex(rawIndex, count)
  const [paused, setPaused] = useState(prefersReducedMotion)
  const [hovered, setHovered] = useState(false)
  const [focused, setFocused] = useState(false)
  const [hidden, setHidden] = useState(() => typeof document !== 'undefined' && document.visibilityState === 'hidden')
  const swipe = useRef<{ x: number; y: number; id: number } | null>(null)
  const swiped = useRef(false)

  useEffect(() => {
    const onVisibility = () => setHidden(document.visibilityState === 'hidden')
    document.addEventListener('visibilitychange', onVisibility)
    return () => document.removeEventListener('visibilitychange', onVisibility)
  }, [])

  const autoplay = count > 1 && intervalSeconds > 0
  const playing = autoplay && !paused && !hovered && !focused && !hidden
  useEffect(() => {
    if (!playing) return
    // Keyed by index: stepping by hand restarts the wait.
    const timer = setTimeout(() => setIndex(index + 1), intervalSeconds * 1000)
    return () => clearTimeout(timer)
  }, [playing, index, intervalSeconds])

  const go = (delta: number) => setIndex(index + delta)

  const onKeyDown = (e: KeyboardEvent) => {
    if (count < 2) return
    if (e.key === 'ArrowLeft') {
      e.preventDefault()
      go(-1)
    } else if (e.key === 'ArrowRight') {
      e.preventDefault()
      go(1)
    }
  }

  const onPointerDown = (e: PointerEvent) => {
    if (count < 2 || e.button !== 0) return
    swipe.current = { x: e.clientX, y: e.clientY, id: e.pointerId }
    swiped.current = false
  }
  const onPointerUp = (e: PointerEvent) => {
    const start = swipe.current
    swipe.current = null
    if (!start || start.id !== e.pointerId) return
    const dx = e.clientX - start.x
    if (Math.abs(dx) >= SWIPE_PX && Math.abs(dx) > Math.abs(e.clientY - start.y)) {
      swiped.current = true
      go(dx < 0 ? 1 : -1)
    }
  }

  return (
    <section
      aria-roledescription={t('home.banners.carousel')}
      aria-label={t('home.banners.label')}
      className="group relative overflow-hidden rounded-xl border border-border bg-surface-2 shadow-lg shadow-black/20"
      onPointerEnter={(e) => e.pointerType === 'mouse' && setHovered(true)}
      onPointerLeave={() => setHovered(false)}
      onFocus={() => setFocused(true)}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setFocused(false)
      }}
      onKeyDown={onKeyDown}
    >
      <div
        className="flex aspect-[2/1] touch-pan-y transition-transform duration-500 ease-out select-none motion-reduce:transition-none sm:aspect-[3/1]"
        style={{ transform: `translateX(-${index * 100}%)` }}
        aria-live={playing ? 'off' : 'polite'}
        onPointerDown={onPointerDown}
        onPointerUp={onPointerUp}
        onPointerCancel={() => (swipe.current = null)}
        onClickCapture={(e) => {
          // A swipe that ends on a linked banner does not open it.
          if (swiped.current) {
            e.preventDefault()
            e.stopPropagation()
            swiped.current = false
          }
        }}
      >
        {banners.map((b, i) => (
          <Slide
            key={b.id}
            banner={b}
            active={i === index}
            controls={count > 1}
            label={t('home.banners.slide', { n: i + 1, count })}
            linkLabel={t('home.banners.open')}
          />
        ))}
      </div>
      {count > 1 && (
        <>
          <ArrowButton side="left" label={t('home.banners.previous')} onClick={() => go(-1)} />
          <ArrowButton side="right" label={t('home.banners.next')} onClick={() => go(1)} />
          <div className="absolute right-2 bottom-2 flex items-center gap-1 rounded-full bg-black/45 px-2 py-1 backdrop-blur-sm sm:right-3 sm:bottom-3">
            {autoplay && (
              <button
                type="button"
                onClick={() => setPaused(!paused)}
                aria-label={paused ? t('home.banners.play') : t('home.banners.pause')}
                className="mr-0.5 flex h-6 w-6 items-center justify-center rounded-full text-white/85 hover:bg-white/15 hover:text-white"
              >
                <Icon name={paused ? 'play' : 'pause'} size={12} />
              </button>
            )}
            {banners.map((b, i) => (
              <button
                key={b.id}
                type="button"
                onClick={() => setIndex(i)}
                aria-label={t('home.banners.goTo', { n: i + 1, count })}
                aria-current={i === index ? 'true' : undefined}
                className="flex h-6 w-4 items-center justify-center"
              >
                <span className={`block h-2 rounded-full transition-all ${i === index ? 'w-4 bg-white' : 'w-2 bg-white/50 hover:bg-white/80'}`} />
              </button>
            ))}
          </div>
        </>
      )}
    </section>
  )
}

interface SlideProps {
  banner: Banner
  active: boolean
  /** Arrows and dots are shown: keep the caption clear of the dots. */
  controls: boolean
  label: string
  linkLabel: string
}

function Slide({ banner, active, controls, label, linkLabel }: SlideProps) {
  const target = bannerTarget(banner.link_url)
  const caption = (banner.title || banner.text) && (
    <div
      className={`absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/75 via-black/35 to-transparent px-4 pt-10 sm:px-6 ${controls ? 'pb-10 sm:pr-44 sm:pb-5' : 'pb-3 sm:pb-5'}`}
    >
      {banner.title && <p className="line-clamp-1 text-base font-semibold text-white drop-shadow sm:text-2xl">{banner.title}</p>}
      {banner.text && <p className="mt-0.5 line-clamp-2 max-w-2xl text-xs whitespace-pre-line text-white/90 drop-shadow sm:text-base">{banner.text}</p>}
    </div>
  )
  const content: ReactNode = (
    <>
      <img src={banner.image_url} alt="" draggable={false} decoding="async" className="absolute inset-0 h-full w-full object-cover" />
      {caption}
      {target && !target.internal && (
        <span className="absolute top-3 right-3 flex h-7 w-7 items-center justify-center rounded-full bg-black/45 text-white/90 opacity-0 transition-opacity group-hover:opacity-100">
          <Icon name="external" size={14} />
        </span>
      )}
    </>
  )
  const linkClass = 'absolute inset-0 block focus-visible:outline-2 focus-visible:-outline-offset-4 focus-visible:outline-white'
  const name = banner.title ?? linkLabel
  return (
    <div
      role="group"
      aria-roledescription="slide"
      aria-label={label}
      aria-hidden={!active}
      inert={!active}
      className="relative h-full w-full shrink-0"
    >
      {target?.internal ? (
        <Link to={target.to} className={linkClass} aria-label={name} draggable={false}>
          {content}
        </Link>
      ) : target ? (
        <a href={target.href} target="_blank" rel="noopener noreferrer" className={linkClass} aria-label={name} draggable={false}>
          {content}
        </a>
      ) : (
        content
      )}
    </div>
  )
}

function ArrowButton({ side, label, onClick }: { side: 'left' | 'right'; label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={label}
      className={`absolute top-1/2 ${side === 'left' ? 'left-3' : 'right-3'} hidden h-9 w-9 -translate-y-1/2 items-center justify-center rounded-full bg-black/45 text-white opacity-0 backdrop-blur-sm transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 hover:bg-black/65 focus-visible:opacity-100 sm:flex [@media(hover:none)]:opacity-100`}
    >
      <Icon name={side === 'left' ? 'chevronLeft' : 'chevronRight'} size={20} />
    </button>
  )
}
