// Voice stage: participant tiles with speaking indicators, cameras and
// screen shares in a grid, focus (pin) and fullscreen per tile, and the
// control bar (mute, deafen, camera, screen, E2EE safety code, leave).

import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Permission, hasPermission } from '../../api/permissions'
import type { ChannelView, VideoKind, VideoQuality } from '../../api/types'
import { Dialog } from '../../components/Dialog'
import { Icon } from '../../components/icons'
import { Menu, MenuCheckboxItem, MenuItem, MenuSeparator } from '../../components/Menu'
import { Avatar, Button, IconButton } from '../../components/ui'
import { useMenu } from '../../components/useMenu'
import { VideoView } from '../../components/VideoView'
import { apiErrorText } from '../../i18n'
import { channelVoiceStates, displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { useUi } from '../../stores/ui'
import { MembersToggle } from '../../components/MembersToggle'
import { SidebarToggle } from '../../components/SidebarToggle'
import { useVoice } from '../../stores/voice'
import { RaidOverviewButton, RaidRoleBadge } from '../apps/raid/RaidRoles'
import { RecordButton, RecordingBanner } from '../apps/podcaster/Podcaster'
import { SoundboardButton, SoundboardTag } from '../apps/soundboard/Soundboard'
import { WoWMainTag } from '../apps/wow/WoW'
import { UserMenu } from '../users/UserMenu'

interface Tile {
  key: string
  userId: string
  kind: 'person' | 'screen'
}

export function VoiceStage({ channel }: { channel: ChannelView }) {
  const { t } = useTranslation()
  const voice = useRealtime((s) => s.voice)
  const selfId = useRealtime((s) => s.selfId)
  const current = useVoice((s) => s.channelId)
  const tracks = useVoice((s) => s.tracks)
  const localScreen = useVoice((s) => s.localScreen)
  const [focus, setFocus] = useState<string | null>(null)
  const [joining, setJoining] = useState(false)
  const members = channelVoiceStates(voice, channel.id)
  const joined = current === channel.id

  // Screen shares get their own tiles and come first.
  const tiles: Tile[] = []
  for (const vs of members) {
    const shares = vs.user_id === selfId ? !!localScreen : (tracks[vs.user_id] ?? []).includes('screen') || (!joined && vs.screen)
    if (shares) tiles.push({ key: `${vs.user_id}/screen`, userId: vs.user_id, kind: 'screen' })
  }
  for (const vs of members) tiles.push({ key: `${vs.user_id}/person`, userId: vs.user_id, kind: 'person' })
  const focused = focus ? (tiles.find((tile) => tile.key === focus) ?? null) : null
  const others = focused ? tiles.filter((tile) => tile.key !== focused.key) : tiles

  // Subscribe to the remote videos that are shown, at a quality that fits the tile size.
  const wanted: [string, VideoKind, VideoQuality][] = []
  if (joined) {
    const small = tiles.length > 4 || focused !== null
    for (const tile of tiles) {
      if (tile.userId === selfId) continue
      const kind: VideoKind = tile.kind === 'screen' ? 'screen' : 'camera'
      if (!(tracks[tile.userId] ?? []).includes(kind)) continue
      const quality: VideoQuality = tile.key === focused?.key ? 'high' : kind === 'screen' ? 'medium' : small ? 'low' : 'medium'
      wanted.push([tile.userId, kind, quality])
    }
  }
  const wantedKey = wanted.map((w) => w.join(':')).join(',')
  const subscribed = useRef(new Map<string, [string, VideoKind]>())
  useEffect(() => {
    const next = new Map<string, [string, VideoKind]>()
    for (const part of wantedKey ? wantedKey.split(',') : []) {
      const [userId, kind, quality] = part.split(':') as [string, VideoKind, VideoQuality]
      next.set(`${userId}/${kind}`, [userId, kind])
      useVoice
        .getState()
        .watchVideo(userId, kind, quality)
        .catch((err: unknown) => console.warn('video subscription failed', err))
    }
    for (const [key, [userId, kind]] of subscribed.current) {
      if (!next.has(key)) void useVoice.getState().unwatchVideo(userId, kind)
    }
    subscribed.current = next
  }, [wantedKey])
  useEffect(() => {
    const subs = subscribed.current
    return () => {
      for (const [userId, kind] of subs.values()) void useVoice.getState().unwatchVideo(userId, kind)
      subs.clear()
    }
  }, [])

  const join = () => {
    if (channel.has_password) {
      toast('voice.passwordInSidebar', 'info')
      return
    }
    setJoining(true)
    useVoice
      .getState()
      .joinChannel(channel.id)
      .catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
      .finally(() => setJoining(false))
  }

  const canConnect = hasPermission(channel.permissions, Permission.Connect)

  return (
    <section className="flex min-h-0 flex-1 flex-col" aria-label={channel.name}>
      <header className="flex h-12 shrink-0 items-center gap-3 border-b border-border px-4">
        <SidebarToggle />
        <Icon name="volume" size={18} className="text-faint" />
        <h1 className="truncate font-semibold">{channel.name}</h1>
        {channel.topic && <p className="hidden truncate text-sm text-muted md:block">{channel.topic}</p>}
        <span className="ml-auto text-xs text-muted">{t('voice.participants', { count: members.length })}</span>
        <RaidOverviewButton channelId={channel.id} />
        <MembersToggle />
      </header>
      <RecordingBanner channelId={channel.id} />
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-3">
        {members.length === 0 && (
          <div className="flex flex-1 flex-col items-center justify-center gap-3 text-center text-muted">
            <Icon name="volume" size={40} className="text-faint" />
            <p>{t('voice.empty')}</p>
          </div>
        )}
        {focused && (
          <div className="min-h-[50%] flex-1">
            <StageTile tile={focused} joined={joined} focused onFocus={() => setFocus(null)} />
          </div>
        )}
        {others.length > 0 && (
          <ul
            className={
              focused
                ? 'flex shrink-0 gap-2 overflow-x-auto pb-1'
                : `grid flex-1 content-center gap-3 ${tiles.length <= 1 ? 'grid-cols-1' : tiles.length <= 4 ? 'grid-cols-1 sm:grid-cols-2' : 'grid-cols-[repeat(auto-fill,minmax(13rem,1fr))]'}`
            }
            aria-label={t('voice.participantsLabel')}
          >
            {others.map((tile) => (
              <li key={tile.key} className={focused ? 'w-48 shrink-0' : 'min-w-0'}>
                <StageTile tile={tile} joined={joined} focused={false} onFocus={() => setFocus(tile.key)} />
              </li>
            ))}
          </ul>
        )}
      </div>
      {joined ? (
        <ControlBar />
      ) : (
        canConnect && (
          <div className="flex min-h-footer items-center justify-center border-t border-border p-3">
            <Button onClick={join} busy={joining}>
              <Icon name="phone" size={16} />
              {t('voice.joinChannel', { name: channel.name })}
            </Button>
          </div>
        )
      )}
    </section>
  )
}

function StageTile({ tile, joined, focused, onFocus }: { tile: Tile; joined: boolean; focused: boolean; onFocus: () => void }) {
  const { t } = useTranslation()
  const user = useRealtime((s) => s.users[tile.userId])
  const vs = useRealtime((s) => s.voice[tile.userId])
  const selfId = useRealtime((s) => s.selfId)
  const selfSpeaking = useVoice((s) => s.speaking)
  const level = useVoice((s) => s.levels[tile.userId] ?? 0)
  const priority = useVoice((s) => !!s.priority[tile.userId])
  const localCamera = useVoice((s) => s.localCamera)
  const localScreen = useVoice((s) => s.localScreen)
  const remote = useVoice((s) => s.videos[`${tile.userId}/${tile.kind === 'screen' ? 'screen' : 'camera'}`])
  const menu = useMenu()
  const ref = useRef<HTMLDivElement>(null)
  const self = tile.userId === selfId
  const name = displayName(user)
  const speaking = tile.kind === 'person' && (self ? joined && selfSpeaking : level > 0)
  const stream = tile.kind === 'screen' ? (self ? localScreen : remote?.stream) : self ? localCamera : remote?.stream
  const muted = !!vs && (vs.self_mute || vs.server_mute || vs.suppressed)
  const deafened = !!vs && (vs.self_deaf || vs.server_deaf)

  const fullscreen = () => {
    const el = ref.current
    if (!el) return
    if (document.fullscreenElement) void document.exitFullscreen()
    else void el.requestFullscreen?.().catch(() => undefined)
  }

  return (
    <div
      ref={ref}
      data-speaking={speaking || undefined}
      onContextMenu={menu.openAt}
      onDoubleClick={fullscreen}
      className={`group relative flex h-full overflow-hidden rounded-lg border-2 bg-surface-2 transition-colors ${speaking ? 'border-speaking' : 'border-transparent'} ${focused ? '' : 'aspect-video'}`}
    >
      <div className="flex h-full w-full items-center justify-center bg-surface-3">
        {stream ? (
          <VideoView
            stream={stream}
            mirror={self && tile.kind === 'person'}
            fit={tile.kind === 'screen' || focused ? 'contain' : 'cover'}
            label={tile.kind === 'screen' ? t('voice.screenOf', { name }) : t('voice.cameraOf', { name })}
          />
        ) : tile.kind === 'screen' ? (
          <p className="px-4 text-center text-sm text-muted">{joined ? t('voice.screenLoading') : t('voice.joinToWatch')}</p>
        ) : (
          <Avatar name={name} url={user?.avatar_url} size={focused ? 112 : 64} speaking={speaking} />
        )}
      </div>
      <div className="absolute inset-x-0 bottom-0 flex items-center gap-1.5 bg-gradient-to-t from-black/70 to-transparent px-2 pt-6 pb-1.5 text-sm text-white">
        {tile.kind === 'screen' && <Icon name="screen" size={14} />}
        {tile.kind === 'person' && vs && <RaidRoleBadge channelId={vs.channel_id} userId={tile.userId} />}
        <span className="truncate">{tile.kind === 'screen' ? t('voice.screenOf', { name }) : name}</span>
        {tile.kind === 'person' && <WoWMainTag userId={tile.userId} size={16} onDark />}
        {priority && tile.kind === 'person' && <Icon name="star" size={14} className="text-warning" />}
        {tile.kind === 'person' && muted && (
          <span title={t('voice.muted')}>
            <Icon name="micOff" size={14} className={vs?.server_mute ? 'text-danger' : ''} />
            <span className="sr-only">{t('voice.muted')}</span>
          </span>
        )}
        {tile.kind === 'person' && deafened && (
          <span title={t('voice.deafened')}>
            <Icon name="headphonesOff" size={14} className={vs?.server_deaf ? 'text-danger' : ''} />
            <span className="sr-only">{t('voice.deafened')}</span>
          </span>
        )}
      </div>
      {tile.kind === 'person' && (
        <div className="pointer-events-none absolute top-1.5 left-1.5 max-w-[70%]">
          <SoundboardTag userId={tile.userId} />
        </div>
      )}
      <div className="absolute top-1.5 right-1.5 flex gap-1 opacity-0 transition-opacity group-hover:opacity-100 focus-within:opacity-100">
        <IconButton
          icon="pin"
          size="sm"
          tone={focused ? 'active' : 'default'}
          className="bg-black/50 text-white hover:bg-black/70"
          pressed={focused}
          label={focused ? t('voice.unfocus') : t('voice.focus', { name })}
          onClick={onFocus}
        />
        <IconButton icon="maximize" size="sm" className="bg-black/50 text-white hover:bg-black/70" label={t('voice.fullscreen')} onClick={fullscreen} />
        <IconButton icon="more" size="sm" className="bg-black/50 text-white hover:bg-black/70" label={t('users.actionsFor', { name })} onClick={(e) => menu.openFrom(e.currentTarget)} />
      </div>
      {menu.anchor && <UserMenu userId={tile.userId} anchor={menu.anchor} onClose={menu.close} />}
    </div>
  )
}

const SCREEN_PRESETS = [
  { id: 'text', fps: 15, motion: false },
  { id: 'balanced', fps: 30, motion: false },
  { id: 'motion', fps: 60, motion: true },
] as const

function ControlBar() {
  const { t } = useTranslation()
  const join = useVoice((s) => s.join)
  const selfMute = useVoice((s) => s.selfMute)
  const selfDeaf = useVoice((s) => s.selfDeaf)
  const camera = useVoice((s) => s.localCamera)
  const screen = useVoice((s) => s.localScreen)
  const e2ee = useVoice((s) => s.e2ee)
  const pttActive = useVoice((s) => s.pttActive)
  const [screenAudio, setScreenAudio] = useState(true)
  const [showCode, setShowCode] = useState(false)
  const screenMenu = useMenu()
  const v = useVoice.getState()
  const screenSupported = typeof navigator.mediaDevices?.getDisplayMedia === 'function'

  return (
    <div role="toolbar" aria-label={t('voice.controls')} className="flex min-h-footer flex-wrap items-center justify-center gap-2 border-t border-border bg-surface px-3 py-2">
      <IconButton
        icon={selfMute ? 'micOff' : 'mic'}
        size="lg"
        tone={selfMute ? 'danger' : pttActive ? 'success' : 'active'}
        pressed={selfMute}
        label={selfMute ? t('voice.unmute') : t('voice.mute')}
        onClick={() => v.toggleMute()}
      />
      <IconButton
        icon={selfDeaf ? 'headphonesOff' : 'headphones'}
        size="lg"
        tone={selfDeaf ? 'danger' : 'active'}
        pressed={selfDeaf}
        label={selfDeaf ? t('voice.undeafen') : t('voice.deafen')}
        onClick={() => v.toggleDeaf()}
      />
      {join?.can_video && (
        <IconButton
          icon={camera ? 'camera' : 'cameraOff'}
          size="lg"
          tone={camera ? 'success' : 'active'}
          pressed={!!camera}
          label={camera ? t('voice.cameraOff') : t('voice.cameraOn')}
          onClick={() => void (camera ? v.stopCamera() : v.startCamera())}
        />
      )}
      {join?.can_screen && screenSupported && (
        <div className="flex">
          <IconButton
            icon={screen ? 'screenOff' : 'screen'}
            size="lg"
            tone={screen ? 'success' : 'active'}
            pressed={!!screen}
            className="rounded-r-none"
            label={screen ? t('voice.screenOff') : t('voice.screenOn')}
            onClick={() => void (screen ? v.stopScreen() : v.startScreen({ audio: screenAudio, fps: 30, motion: false }))}
          />
          <IconButton
            icon="chevronDown"
            size="lg"
            tone="active"
            className="w-6 rounded-l-none border-l border-border"
            label={t('voice.screenOptions')}
            aria-haspopup="menu"
            onClick={(e) => screenMenu.toggleFrom(e.currentTarget)}
          />
          {screenMenu.anchor && (
            <Menu anchor={screenMenu.anchor} onClose={screenMenu.close} label={t('voice.screenOptions')}>
              {SCREEN_PRESETS.map((p) => (
                <MenuItem
                  key={p.id}
                  label={t(`voice.screenPreset.${p.id}`)}
                  hint={`${p.fps} fps`}
                  onSelect={() => {
                    void (async () => {
                      if (useVoice.getState().localScreen) await v.stopScreen()
                      await v.startScreen({ audio: screenAudio, fps: p.fps, motion: p.motion })
                    })()
                  }}
                />
              ))}
              <MenuSeparator />
              <MenuCheckboxItem label={t('voice.screenAudio')} checked={screenAudio} onChange={setScreenAudio} />
            </Menu>
          )}
        </div>
      )}
      {e2ee && (
        <IconButton
          icon="shieldCheck"
          size="lg"
          tone={e2ee.status === 'active' ? 'success' : e2ee.status === 'failed' ? 'danger' : 'active'}
          label={t('voice.e2eeDetails')}
          onClick={() => setShowCode(true)}
        />
      )}
      <RecordButton />
      <SoundboardButton />
      <IconButton icon="settings" size="lg" tone="active" label={t('settings.audio.title')} onClick={() => useUi.getState().openSettings('audio')} />
      <IconButton icon="phoneOff" size="lg" tone="danger" label={t('voice.leave')} onClick={() => void v.leave()} />
      {showCode && e2ee && (
        <Dialog title={t('voice.e2eeTitle')} onClose={() => setShowCode(false)} size="sm">
          <div className="flex flex-col gap-3 text-sm">
            <p>{t(`voice.e2ee.${e2ee.status}`)}</p>
            {e2ee.safetyCode && <p className="rounded-md bg-surface-2 p-3 text-center font-mono text-lg tracking-widest">{e2ee.safetyCode}</p>}
            <p className="text-muted">{t('voice.e2eeExplain')}</p>
          </div>
        </Dialog>
      )}
    </div>
  )
}
