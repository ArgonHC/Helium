// Voice channel connection: joins through the WebSocket, runs the SFU
// session and the audio engine, and exposes the state the UI renders.

import { create } from 'zustand'
import { isApiError } from '../api/errors'
import { socket } from '../api/socket'
import type { PublishKind, SlotMapping, VideoKind, VideoQuality, VoiceJoinReply, VoiceState } from '../api/types'
import { CompanionClient } from '../audio/companion'
import { audioEngine } from '../audio/engine'
import { mediaErrorKey } from '../audio/devices'
import { priorityDuckGain } from '../features/apps/raid/store'
import { PushToTalk, parseBinding } from '../audio/ptt'
import { E2EESession, e2eeSupport, type E2EEStatus } from '../rtc/e2ee/manager'
import { SfuSession, type RemoteVideo, type SfuState } from '../rtc/sfu'
import type { ConnectionStats } from '../rtc/stats'
import { usePrefs } from './prefs'
import { channelVoiceStates, useRealtime } from './realtime'
import { onSessionTeardown } from './session'
import { toast } from './toasts'

export type VoicePhase = 'idle' | 'joining' | 'connecting' | 'connected' | 'reconnecting'

export interface VoiceStoreState {
  channelId: string | null
  phase: VoicePhase
  join: VoiceJoinReply | null
  selfMute: boolean
  selfDeaf: boolean
  micAvailable: boolean
  pttActive: boolean
  speaking: boolean
  levels: Record<string, number>
  slots: SlotMapping[]
  priority: Record<string, true>
  tracks: Record<string, PublishKind[]>
  videos: Record<string, RemoteVideo>
  localCamera: MediaStream | null
  localScreen: MediaStream | null
  stats: ConnectionStats | null
  e2ee: { status: E2EEStatus; safetyCode: string | null } | null
}

export interface JoinOptions {
  password?: string
}

interface VoiceActions {
  /** Joins a voice channel. Rejects with an ApiError (e.g. wrong_password). */
  joinChannel: (channelId: string, opts?: JoinOptions) => Promise<void>
  leave: () => Promise<void>
  setMute: (muted: boolean) => void
  setDeaf: (deafened: boolean) => void
  toggleMute: () => void
  toggleDeaf: () => void
  startCamera: (deviceId?: string) => Promise<void>
  stopCamera: () => Promise<void>
  startScreen: (opts?: { audio?: boolean; fps?: number; motion?: boolean }) => Promise<void>
  stopScreen: () => Promise<void>
  watchVideo: (userId: string, kind: VideoKind, quality: VideoQuality) => Promise<void>
  unwatchVideo: (userId: string, kind: VideoKind) => Promise<void>
}

const initial: VoiceStoreState = {
  channelId: null,
  phase: 'idle',
  join: null,
  selfMute: false,
  selfDeaf: false,
  micAvailable: false,
  pttActive: false,
  speaking: false,
  levels: {},
  slots: [],
  priority: {},
  tracks: {},
  videos: {},
  localCamera: null,
  localScreen: null,
  stats: null,
  e2ee: null,
}

// Non-serialisable runtime objects of the current connection.
let session: SfuSession | null = null
let e2ee: E2EESession | null = null
let password: string | undefined
let pendingOffer: string | null = null
let pendingCandidates: { target: 'pub' | 'sub'; candidate: RTCIceCandidateInit }[] = []
let generation = 0
let levelsTimer: ReturnType<typeof setTimeout> | undefined
let lastActivity = 0
let rejoinTimer: ReturnType<typeof setTimeout> | undefined
let wasConnectedBeforeDrop = false
/** Other users currently in our voice channel (for join/leave sounds). */
const roomMembers = new Set<string>()

const ptt = new PushToTalk((active) => {
  useVoice.setState({ pttActive: active })
  audioEngine.setGate({ pttActive: active })
  audioEngine.sounds.play(active ? 'pttOn' : 'pttOff')
  if (active) reportActivity()
})

export const companion = new CompanionClient()

function videoKey(userId: string, kind: VideoKind): string {
  return `${userId}/${kind}`
}

function reportActivity(): void {
  const now = Date.now()
  if (now - lastActivity < 60_000 || !useVoice.getState().channelId) return
  lastActivity = now
  socket.send('voice.activity')
}

/** A direct call owns the microphone while no voice channel is joined. */
let callAudio: { muted: boolean } | null = null
/** The microphone test in the settings runs outside of voice and calls. */
let micTest = false

/** Lets the call store drive the gate (mute, push-to-talk) during a call. */
export function setCallAudio(state: { muted: boolean } | null): void {
  callAudio = state
  applyGate()
}

/** Applies preferences and the channel's rules to the gate. */
function applyGate(): void {
  const s = useVoice.getState()
  const prefs = usePrefs.getState().synced
  if (!s.channelId && (callAudio || micTest)) {
    const mode = prefs.inputMode === 'ptt' ? 'ptt' : 'vad'
    audioEngine.setGate({ mode, thresholdDb: prefs.vadThresholdDb, holdMs: prefs.vadHoldMs, muted: callAudio ? callAudio.muted : false })
    if (mode === 'ptt') {
      ptt.configure(parseBinding(prefs.pttKey), prefs.pttReleaseMs)
      ptt.attach()
    } else {
      ptt.dispose()
    }
    return
  }
  const join = s.join
  const forcePtt = join?.force_push_to_talk ?? false
  const selfState = s.channelId ? useRealtime.getState().voice[useRealtime.getState().selfId ?? ''] : undefined
  const serverMuted = !!selfState && (selfState.server_mute || selfState.suppressed)
  const mode = forcePtt || prefs.inputMode === 'ptt' ? 'ptt' : 'vad'
  audioEngine.setGate({
    mode: join?.audio.music_mode && mode === 'vad' ? 'open' : mode,
    thresholdDb: prefs.vadThresholdDb,
    holdMs: prefs.vadHoldMs,
    muted: s.selfMute || s.selfDeaf || serverMuted || (join ? !join.can_speak : false),
  })
  if (s.channelId && mode === 'ptt') {
    ptt.configure(parseBinding(prefs.pttKey), prefs.pttReleaseMs)
    ptt.attach()
  } else {
    ptt.dispose()
  }
}

/**
 * Opens the microphone for the level meter and loopback test in the settings.
 * In a voice channel or call the running capture is reused.
 */
export async function startMicTest(): Promise<void> {
  micTest = true
  await audioEngine.ensureContext()
  if (!audioEngine.inputActive) await audioEngine.startInput(inputSettings())
  applyGate()
}

/** Ends the microphone test; the microphone closes unless voice or a call uses it. */
export function stopMicTest(): void {
  if (!micTest) return
  micTest = false
  audioEngine.setLoopback(false)
  if (!useVoice.getState().channelId && !callAudio) audioEngine.stopInput()
  applyGate()
}

export function inputSettings() {
  const p = usePrefs.getState()
  const join = useVoice.getState().join
  return {
    deviceId: p.device.inputDeviceId,
    echoCancellation: p.synced.echoCancellation,
    autoGainControl: p.synced.autoGainControl,
    noiseSuppression: p.synced.noiseSuppression,
    gain: p.synced.inputGain,
    musicMode: join?.audio.music_mode ?? false,
    stereo: join?.audio.stereo ?? false,
  }
}

function teardownConnection(): void {
  generation++
  clearTimeout(levelsTimer)
  clearTimeout(rejoinTimer)
  ptt.dispose()
  session?.close()
  session = null
  e2ee?.dispose()
  e2ee = null
  pendingOffer = null
  pendingCandidates = []
  roomMembers.clear()
  const s = useVoice.getState()
  for (const stream of [s.localCamera, s.localScreen]) stream?.getTracks().forEach((t) => t.stop())
  audioEngine.stopInput()
  audioEngine.detachAllRemote()
}

function members() {
  const st = useRealtime.getState()
  const channelId = useVoice.getState().channelId
  if (!channelId) return []
  return channelVoiceStates(st.voice, channelId).map((vs) => ({ userId: vs.user_id, joinedAt: vs.joined_at }))
}

async function connect(channelId: string, rejoin: boolean): Promise<void> {
  const gen = ++generation
  const state = useVoice.getState()
  useVoice.setState({ channelId, phase: rejoin ? 'reconnecting' : 'joining' })
  await audioEngine.ensureContext()
  let mic: MediaStreamTrack | null = null
  try {
    mic = await audioEngine.startInput(inputSettings())
  } catch (err) {
    toast(mediaErrorKey(err), 'warning')
  }
  if (gen !== generation) return
  const selfMute = state.selfMute || !mic
  let reply: VoiceJoinReply
  try {
    reply = await socket.request('voice.join', {
      channel_id: channelId,
      password,
      self_mute: selfMute,
      self_deaf: state.selfDeaf,
    })
  } catch (err) {
    if (gen === generation) {
      audioEngine.stopInput()
      useVoice.setState({ ...initial, selfMute: state.selfMute, selfDeaf: state.selfDeaf })
    }
    throw err
  }
  if (gen !== generation) {
    socket.send('voice.leave')
    return
  }
  if (reply.e2ee && !e2eeSupport()) {
    socket.send('voice.leave')
    audioEngine.stopInput()
    useVoice.setState({ ...initial, selfMute: state.selfMute, selfDeaf: state.selfDeaf })
    throw Object.assign(new Error('e2ee unsupported'), { code: 'e2ee_unsupported' })
  }
  // Participants of the room (the server sends them in the reply).
  const selfId = useRealtime.getState().selfId
  roomMembers.clear()
  for (const vs of reply.participants) {
    useRealtime.getState().apply('voice.state', vs)
    if (vs.user_id !== selfId) roomMembers.add(vs.user_id)
  }

  if (reply.e2ee) {
    e2ee = new E2EESession({
      channelId,
      selfId: useRealtime.getState().selfId ?? '',
      send: (data, to) => socket.send('e2ee.relay', to ? { to, data } : { data }),
      members,
    })
    e2ee.events.on('status', (status) => useVoice.setState((s) => ({ e2ee: { status, safetyCode: s.e2ee?.safetyCode ?? null } })))
    e2ee.events.on('safetyCode', (code) => useVoice.setState((s) => ({ e2ee: { status: s.e2ee?.status ?? 'waiting', safetyCode: code } })))
    useVoice.setState({ e2ee: { status: 'starting', safetyCode: null } })
  }
  const sfu = new SfuSession({ socket, join: reply, engine: audioEngine, e2ee })
  session = sfu
  sfu.events.on('state', (s: SfuState) => onSfuState(gen, s))
  sfu.events.on('stats', (stats) => useVoice.setState({ stats }))
  sfu.events.on('video', (v) => useVoice.setState((s) => ({ videos: { ...s.videos, [videoKey(v.userId, v.kind)]: v } })))
  sfu.events.on('videoEnded', ({ userId, kind }) =>
    useVoice.setState((s) => {
      const videos = { ...s.videos }
      delete videos[videoKey(userId, kind)]
      return { videos }
    }),
  )
  if (pendingOffer) {
    void sfu.handleOffer(pendingOffer)
    pendingOffer = null
  }
  for (const c of pendingCandidates) void sfu.handleCandidate(c.target, c.candidate)
  pendingCandidates = []

  audioEngine.setSlotMap(reply.slot_map)
  audioEngine.setVolumes(Object.entries(usePrefs.getState().volumes))
  audioEngine.setDeafened(state.selfDeaf)
  useVoice.setState({
    channelId,
    phase: 'connecting',
    join: reply,
    selfMute,
    micAvailable: !!mic,
    slots: reply.slot_map,
    levels: {},
    priority: {},
    tracks: Object.fromEntries(
      reply.participants.map((vs) => [
        vs.user_id,
        [...(vs.video ? (['camera'] as const) : []), ...(vs.screen ? (['screen'] as const) : [])],
      ]),
    ),
    videos: {},
  })
  applyGate()
  if (e2ee) await e2ee.start()
  if (gen !== generation) return
  try {
    await sfu.start(mic)
  } catch (err) {
    console.error('publishing failed', err)
    scheduleRejoin(gen)
    return
  }
  if (!rejoin) audioEngine.sounds.play('join')
}

function onSfuState(gen: number, s: SfuState): void {
  if (gen !== generation) return
  if (s === 'connected') {
    useVoice.setState({ phase: 'connected' })
  } else if (s === 'disconnected') {
    useVoice.setState({ phase: 'reconnecting' })
  } else if (s === 'failed') {
    scheduleRejoin(gen)
  }
}

/** Re-joins the current channel after a media failure or a reconnect. */
function scheduleRejoin(gen: number, delay = 1000): void {
  if (gen !== generation) return
  const channelId = useVoice.getState().channelId
  if (!channelId) return
  clearTimeout(rejoinTimer)
  useVoice.setState({ phase: 'reconnecting' })
  rejoinTimer = setTimeout(() => {
    if (useVoice.getState().channelId !== channelId) return
    teardownConnection()
    connect(channelId, true).catch((err: unknown) => {
      if (isApiError(err) && err.code === 'not_connected') {
        // The WebSocket is down: "ready" triggers the rejoin.
        wasConnectedBeforeDrop = true
        return
      }
      toast('voice.error.rejoinFailed', 'error')
      useVoice.setState({ ...initial })
    })
  }, delay)
}

export const useVoice = create<VoiceStoreState & VoiceActions>((set, get) => ({
  ...initial,

  async joinChannel(channelId, opts = {}) {
    if (get().channelId === channelId && get().phase !== 'idle') return
    if (get().channelId) teardownConnection()
    password = opts.password
    await connect(channelId, false)
  },

  async leave() {
    if (!get().channelId) return
    teardownConnection()
    socket.send('voice.leave')
    password = undefined
    wasConnectedBeforeDrop = false
    audioEngine.sounds.play('leave')
    set({ ...initial, selfMute: get().selfMute, selfDeaf: get().selfDeaf })
  },

  setMute(muted) {
    const s = get()
    if (!muted && !s.micAvailable && s.channelId) {
      toast('media.error.noMicrophone', 'warning')
      return
    }
    // Unmuting also undeafens.
    const selfDeaf = muted ? s.selfDeaf : false
    set({ selfMute: muted, selfDeaf })
    audioEngine.setDeafened(selfDeaf)
    applyGate()
    if (s.channelId) socket.send('voice.state', { self_mute: muted, self_deaf: selfDeaf })
    audioEngine.sounds.play(muted ? 'mute' : 'unmute')
  },

  setDeaf(deafened) {
    const s = get()
    // Deafening also mutes; undeafening restores the microphone unless it is unavailable.
    const selfMute = deafened ? true : s.micAvailable || !s.channelId ? false : true
    set({ selfDeaf: deafened, selfMute })
    audioEngine.setDeafened(deafened)
    applyGate()
    if (s.channelId) socket.send('voice.state', { self_mute: selfMute, self_deaf: deafened })
    audioEngine.sounds.play(deafened ? 'deafen' : 'undeafen')
  },

  toggleMute() {
    get().setMute(!get().selfMute)
  },

  toggleDeaf() {
    get().setDeaf(!get().selfDeaf)
  },

  async startCamera(deviceId) {
    if (!session || !get().join?.can_video) return
    const id = deviceId ?? usePrefs.getState().device.cameraDeviceId
    let stream: MediaStream
    try {
      stream = await navigator.mediaDevices.getUserMedia({
        video: {
          deviceId: id && id !== 'default' ? { exact: id } : undefined,
          width: { ideal: 1280 },
          height: { ideal: 720 },
          frameRate: { ideal: 30, max: 30 },
        },
        audio: false,
      })
    } catch (err) {
      toast(mediaErrorKey(err), 'error')
      return
    }
    const track = stream.getVideoTracks()[0]
    track.contentHint = 'motion'
    track.addEventListener('ended', () => void get().stopCamera())
    get().localCamera?.getTracks().forEach((t) => t.stop())
    set({ localCamera: stream })
    await session.setCamera(track)
  },

  async stopCamera() {
    get().localCamera?.getTracks().forEach((t) => t.stop())
    set({ localCamera: null })
    await session?.setCamera(null)
  },

  async startScreen(opts = {}) {
    if (!session || !get().join?.can_screen) return
    let stream: MediaStream
    try {
      stream = await navigator.mediaDevices.getDisplayMedia({
        video: { frameRate: { ideal: opts.fps ?? 30, max: opts.fps ?? 30 } },
        audio: opts.audio ?? true,
      })
    } catch (err) {
      // Cancelled: browsers report NotAllowedError, the Linux app AbortError.
      if (err instanceof DOMException && ['NotAllowedError', 'AbortError'].includes(err.name)) return
      toast(mediaErrorKey(err), 'error')
      return
    }
    const video = stream.getVideoTracks()[0]
    const audio = stream.getAudioTracks()[0] ?? null
    video.contentHint = opts.motion ? 'motion' : 'detail'
    video.addEventListener('ended', () => void get().stopScreen())
    get().localScreen?.getTracks().forEach((t) => t.stop())
    set({ localScreen: stream })
    await session.setScreen(video, audio)
  },

  async stopScreen() {
    get().localScreen?.getTracks().forEach((t) => t.stop())
    set({ localScreen: null })
    await session?.setScreen(null, null)
  },

  async watchVideo(userId, kind, quality) {
    await session?.subscribeVideo(userId, kind, quality)
  },

  async unwatchVideo(userId, kind) {
    await session?.unsubscribeVideo(userId, kind)
  },
}))

// ---------------------------------------------------------------------------
// WebSocket events
// ---------------------------------------------------------------------------

socket.events.on('rtc.offer', ({ sdp }) => {
  if (session) void session.handleOffer(sdp)
  else if (useVoice.getState().channelId) pendingOffer = sdp
})

socket.events.on('rtc.candidate', ({ target, candidate }) => {
  if (session) void session.handleCandidate(target, candidate)
  else if (useVoice.getState().channelId) pendingCandidates.push({ target, candidate })
})

socket.events.on('rtc.failed', ({ channel_id }) => {
  if (channel_id === useVoice.getState().channelId) scheduleRejoin(generation, 0)
})

socket.events.on('voice.levels', ({ channel_id, levels }) => {
  if (channel_id !== useVoice.getState().channelId) return
  const map: Record<string, number> = {}
  for (const l of levels) map[l.user_id] = l.level
  useVoice.setState({ levels: map })
  clearTimeout(levelsTimer)
  levelsTimer = setTimeout(() => useVoice.setState({ levels: {} }), 600)
})

socket.events.on('voice.slots', ({ slots }) => {
  audioEngine.setSlotMap(slots)
  useVoice.setState({ slots })
})

socket.events.on('voice.priority', ({ channel_id, user_id, active }) => {
  if (channel_id !== useVoice.getState().channelId) return
  audioEngine.setPriority(user_id, active, priorityDuckGain(channel_id, user_id))
  useVoice.setState((s) => {
    const priority = { ...s.priority }
    if (active) priority[user_id] = true
    else delete priority[user_id]
    return { priority }
  })
})

socket.events.on('voice.tracks', ({ channel_id, user_id, kinds }) => {
  if (channel_id !== useVoice.getState().channelId) return
  const gone = (['camera', 'screen'] as VideoKind[]).filter((k) => !kinds.includes(k))
  session?.dropSubscriptions(user_id, gone)
  useVoice.setState((s) => ({ tracks: { ...s.tracks, [user_id]: kinds } }))
})

socket.events.on('voice.move', ({ channel_id }) => {
  const s = useVoice.getState()
  if (!s.channelId) return
  teardownConnection()
  password = undefined
  connect(channel_id, false).catch((err: unknown) => {
    console.error('moving to another channel failed', err)
    toast('voice.error.moveFailed', 'error')
    useVoice.setState({ ...initial })
  })
})

socket.events.on('voice.kicked', ({ reason }) => {
  if (!useVoice.getState().channelId) return
  teardownConnection()
  password = undefined
  wasConnectedBeforeDrop = false
  useVoice.setState({ ...initial, selfMute: useVoice.getState().selfMute, selfDeaf: useVoice.getState().selfDeaf })
  audioEngine.sounds.play('leave')
  toast(`voice.kicked.${reason === 'joined_elsewhere' || reason === 'afk' ? reason : 'generic'}`, 'warning')
})

socket.events.on('voice.state', (vs: VoiceState) => {
  const s = useVoice.getState()
  const selfId = useRealtime.getState().selfId
  if (!s.channelId) return
  if (vs.user_id === selfId) {
    // Server-side mute, deafen or suppression changed.
    applyGate()
    return
  }
  const inRoom = vs.channel_id === s.channelId
  if (inRoom && !roomMembers.has(vs.user_id)) {
    roomMembers.add(vs.user_id)
    audioEngine.sounds.play('userJoin')
  } else if (!inRoom && roomMembers.delete(vs.user_id)) {
    session?.dropSubscriptions(vs.user_id)
    audioEngine.sounds.play('userLeave')
  } else {
    return
  }
  // Run after the realtime store applied the same event.
  queueMicrotask(() => e2ee?.membersChanged())
})

socket.events.on('voice.left', ({ user_id, channel_id }) => {
  const s = useVoice.getState()
  if (channel_id !== s.channelId || user_id === useRealtime.getState().selfId) return
  roomMembers.delete(user_id)
  session?.dropSubscriptions(user_id)
  useVoice.setState((st) => {
    const tracks = { ...st.tracks }
    delete tracks[user_id]
    return { tracks }
  })
  audioEngine.sounds.play('userLeave')
  queueMicrotask(() => e2ee?.membersChanged())
})

socket.events.on('e2ee.relay', ({ from, channel_id, data }) => {
  if (e2ee && channel_id === useVoice.getState().channelId) void e2ee.handleRelay(from, data)
})

socket.events.on('status', (status) => {
  const s = useVoice.getState()
  if (!s.channelId) return
  if (status === 'reconnecting') {
    // The server ends the voice session with the connection; re-join on ready.
    wasConnectedBeforeDrop = true
    teardownConnection()
    useVoice.setState({ phase: 'reconnecting', videos: {}, levels: {}, localCamera: null, localScreen: null })
    audioEngine.sounds.play('disconnected')
  }
})

socket.events.on('ready', () => {
  const channelId = useVoice.getState().channelId
  if (!wasConnectedBeforeDrop || !channelId) return
  wasConnectedBeforeDrop = false
  connect(channelId, true).then(
    () => audioEngine.sounds.play('reconnected'),
    (err: unknown) => {
      console.error('re-joining voice failed', err)
      toast('voice.error.rejoinFailed', 'error')
      useVoice.setState({ ...initial })
    },
  )
})

// Local speaking state, AFK activity and engine notifications.
audioEngine.events.on('speaking', (speaking) => {
  useVoice.setState({ speaking })
  if (speaking) reportActivity()
})
audioEngine.events.on('noiseFallback', () => toast('media.noiseFallback', 'warning'))
audioEngine.events.on('inputLost', () => {
  if (!useVoice.getState().channelId) return
  toast('media.error.inputLost', 'warning')
  audioEngine.startInput(inputSettings()).catch(() => {
    useVoice.setState({ micAvailable: false, selfMute: true })
    applyGate()
  })
})
audioEngine.events.on('sendTrack', (track) => {
  void session?.replaceMic(track)
})

if (typeof window !== 'undefined') {
  const activity = () => reportActivity()
  window.addEventListener('pointerdown', activity, { passive: true })
  window.addEventListener('keydown', activity, { passive: true })
}

// Preference changes apply immediately.
usePrefs.subscribe((p, prev) => {
  if (p.synced !== prev.synced || p.device !== prev.device) {
    audioEngine.sounds.configure(p.synced.soundPack, p.synced.soundVolume)
    audioEngine.setOutputVolume(p.synced.outputVolume)
    if (p.device.outputDeviceId !== prev.device.outputDeviceId) void audioEngine.setOutputDevice(p.device.outputDeviceId)
    if (useVoice.getState().channelId || callAudio || micTest) {
      void audioEngine.updateInput(inputSettings()).catch((err: unknown) => toast(mediaErrorKey(err), 'error'))
      applyGate()
    }
    companion.configure(p.device.companionEnabled, p.device.companionToken)
  }
  if (p.volumes !== prev.volumes) audioEngine.setVolumes(Object.entries(p.volumes))
})

const initialPrefs = usePrefs.getState()
audioEngine.sounds.configure(initialPrefs.synced.soundPack, initialPrefs.synced.soundVolume)
audioEngine.setOutputVolume(initialPrefs.synced.outputVolume)
void audioEngine.setOutputDevice(initialPrefs.device.outputDeviceId)
companion.configure(initialPrefs.device.companionEnabled, initialPrefs.device.companionToken)
companion.events.on('ptt', (down) => ptt.setExternal(down))
companion.events.on('action', (action) => {
  if (!useVoice.getState().channelId) return
  if (action === 'toggle_mute') useVoice.getState().toggleMute()
  else useVoice.getState().toggleDeaf()
})

onSessionTeardown(async () => {
  if (useVoice.getState().channelId) {
    teardownConnection()
    socket.send('voice.leave')
  }
  password = undefined
  wasConnectedBeforeDrop = false
  useVoice.setState({ ...initial })
  companion.dispose()
})
