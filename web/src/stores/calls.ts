// Direct 1:1 calls: ringing, accepting, media session and hang-up.

import { create } from 'zustand'
import { isApiError } from '../api/errors'
import { socket } from '../api/socket'
import type { CallIncoming, IceServer } from '../api/types'
import { audioEngine } from '../audio/engine'
import { mediaErrorKey } from '../audio/devices'
import { CallSession, type CallMediaState } from '../rtc/p2p'
import { usePrefs } from './prefs'
import { onSessionTeardown } from './session'
import { toast } from './toasts'
import { inputSettings, setCallAudio, useVoice } from './voice'

export type CallPhase = 'calling' | 'ringing' | 'connecting' | 'connected' | 'reconnecting'

export interface ActiveCall {
  callId: string
  peerId: string
  dmId: string
  direction: 'outgoing' | 'incoming'
  video: boolean
  phase: CallPhase
  connectedAt: number | null
  remoteVideo: MediaStream | null
  localVideo: MediaStream | null
  muted: boolean
}

interface CallsState {
  call: ActiveCall | null
  incoming: CallIncoming[]
  startCall: (userId: string, video: boolean) => Promise<void>
  accept: (callId: string, video: boolean) => Promise<void>
  decline: (callId: string) => void
  hangup: () => Promise<void>
  toggleMute: () => void
  toggleCamera: () => Promise<void>
}

let session: CallSession | null = null
let iceServers: IceServer[] = []
let bufferedSignals: unknown[] = []
const incomingTimers = new Map<string, ReturnType<typeof setTimeout>>()

async function openCamera(): Promise<MediaStream | null> {
  const id = usePrefs.getState().device.cameraDeviceId
  try {
    return await navigator.mediaDevices.getUserMedia({
      video: {
        deviceId: id && id !== 'default' ? { exact: id } : undefined,
        width: { ideal: 1280 },
        height: { ideal: 720 },
        frameRate: { ideal: 30, max: 30 },
      },
      audio: false,
    })
  } catch (err) {
    toast(mediaErrorKey(err), 'warning')
    return null
  }
}

/** Opens the microphone for a call; leaves a joined voice channel first. */
async function prepareAudio(): Promise<MediaStreamTrack> {
  if (useVoice.getState().channelId) await useVoice.getState().leave()
  await audioEngine.ensureContext()
  const track = await audioEngine.startInput(inputSettings())
  setCallAudio({ muted: false })
  return track
}

function cleanup(): void {
  audioEngine.sounds.stopRing()
  session?.close()
  session = null
  bufferedSignals = []
  const call = useCalls.getState().call
  call?.localVideo?.getTracks().forEach((t) => t.stop())
  setCallAudio(null)
  if (!useVoice.getState().channelId) audioEngine.stopInput()
  useCalls.setState({ call: null })
}

function startSession(call: ActiveCall, mic: MediaStreamTrack, polite: boolean): void {
  const s = new CallSession({ socket, engine: audioEngine, callId: call.callId, peerId: call.peerId, polite, iceServers })
  session = s
  s.events.on('state', (state: CallMediaState) => {
    const cur = useCalls.getState().call
    if (!cur || cur.callId !== call.callId) return
    if (state === 'connected') {
      useCalls.setState({ call: { ...cur, phase: 'connected', connectedAt: cur.connectedAt ?? Date.now() } })
    } else if (state === 'reconnecting') {
      useCalls.setState({ call: { ...cur, phase: 'reconnecting' } })
    } else if (state === 'failed') {
      toast('call.error.connectionFailed', 'error')
      void useCalls.getState().hangup()
    }
  })
  s.events.on('remoteVideo', (stream) => {
    const cur = useCalls.getState().call
    if (cur?.callId === call.callId) useCalls.setState({ call: { ...cur, remoteVideo: stream } })
  })
  s.start(mic, call.localVideo?.getVideoTracks()[0] ?? null)
  for (const data of bufferedSignals) void s.handleSignal(data)
  bufferedSignals = []
}

export const useCalls = create<CallsState>((set, get) => ({
  call: null,
  incoming: [],

  async startCall(userId, video) {
    if (get().call) return
    let mic: MediaStreamTrack
    try {
      mic = await prepareAudio()
    } catch (err) {
      setCallAudio(null)
      toast(mediaErrorKey(err), 'error')
      return
    }
    const localVideo = video ? await openCamera() : null
    try {
      const reply = await socket.request('call.invite', { user_id: userId, video })
      iceServers = reply.ice_servers
      set({
        call: {
          callId: reply.call_id,
          peerId: userId,
          dmId: reply.dm_id,
          direction: 'outgoing',
          video,
          phase: 'calling',
          connectedAt: null,
          remoteVideo: null,
          localVideo,
          muted: false,
        },
      })
      audioEngine.sounds.startRing('outgoing')
      pendingMic = mic
    } catch (err) {
      localVideo?.getTracks().forEach((t) => t.stop())
      setCallAudio(null)
      if (!useVoice.getState().channelId) audioEngine.stopInput()
      const code = isApiError(err) ? err.code : 'error'
      toast(code === 'user_offline' ? 'call.error.offline' : code === 'busy' ? 'call.error.busy' : 'call.error.failed', 'warning')
    }
  },

  async accept(callId, video) {
    const inc = get().incoming.find((c) => c.call_id === callId)
    if (!inc) return
    if (get().call) await get().hangup()
    removeIncoming(callId)
    audioEngine.sounds.stopRing()
    let mic: MediaStreamTrack
    try {
      mic = await prepareAudio()
    } catch (err) {
      setCallAudio(null)
      toast(mediaErrorKey(err), 'error')
      socket.send('call.decline', { call_id: callId })
      return
    }
    const localVideo = video ? await openCamera() : null
    iceServers = inc.ice_servers
    const call: ActiveCall = {
      callId,
      peerId: inc.from,
      dmId: inc.dm_id,
      direction: 'incoming',
      video: inc.video,
      phase: 'connecting',
      connectedAt: null,
      remoteVideo: null,
      localVideo,
      muted: false,
    }
    set({ call })
    try {
      await socket.request('call.accept', { call_id: callId })
    } catch (err) {
      console.warn('accepting the call failed', err)
      toast('call.error.failed', 'error')
      cleanup()
      return
    }
    startSession(call, mic, true)
  },

  decline(callId) {
    removeIncoming(callId)
    if (get().incoming.length === 0) audioEngine.sounds.stopRing()
    socket.send('call.decline', { call_id: callId })
  },

  async hangup() {
    const call = get().call
    if (!call) return
    const transport = session ? await session.transport() : undefined
    socket.send('call.hangup', transport ? { call_id: call.callId, transport } : { call_id: call.callId })
    cleanup()
    audioEngine.sounds.play('callEnd')
  },

  toggleMute() {
    const call = get().call
    if (!call) return
    const muted = !call.muted
    set({ call: { ...call, muted } })
    setCallAudio({ muted })
    audioEngine.sounds.play(muted ? 'mute' : 'unmute')
  },

  async toggleCamera() {
    const call = get().call
    if (!call) return
    if (call.localVideo) {
      call.localVideo.getTracks().forEach((t) => t.stop())
      set({ call: { ...call, localVideo: null } })
      await session?.setCamera(null)
      return
    }
    const stream = await openCamera()
    if (!stream) return
    set({ call: { ...get().call!, localVideo: stream } })
    await session?.setCamera(stream.getVideoTracks()[0])
  },
}))

let pendingMic: MediaStreamTrack | null = null

function removeIncoming(callId: string): void {
  clearTimeout(incomingTimers.get(callId))
  incomingTimers.delete(callId)
  useCalls.setState((s) => ({ incoming: s.incoming.filter((c) => c.call_id !== callId) }))
}

socket.events.on('call.incoming', (inc) => {
  useCalls.setState((s) => ({ incoming: [...s.incoming.filter((c) => c.call_id !== inc.call_id), inc] }))
  if (!useCalls.getState().call) audioEngine.sounds.startRing('incoming')
  incomingTimers.set(
    inc.call_id,
    setTimeout(() => {
      removeIncoming(inc.call_id)
      if (useCalls.getState().incoming.length === 0) audioEngine.sounds.stopRing()
    }, inc.expires_in_ms),
  )
})

socket.events.on('call.accepted', ({ call_id }) => {
  const call = useCalls.getState().call
  if (!call || call.callId !== call_id || call.direction !== 'outgoing') return
  audioEngine.sounds.stopRing()
  const next: ActiveCall = { ...call, phase: 'connecting' }
  useCalls.setState({ call: next })
  const mic = pendingMic ?? audioEngine.sendTrack
  pendingMic = null
  if (mic) startSession(next, mic, false)
})

socket.events.on('call.signal', ({ call_id, data }) => {
  const call = useCalls.getState().call
  if (!call || call.callId !== call_id) return
  if (session) void session.handleSignal(data)
  else bufferedSignals.push(data)
})

socket.events.on('call.ended', ({ call_id, reason }) => {
  if (useCalls.getState().incoming.some((c) => c.call_id === call_id)) {
    removeIncoming(call_id)
    if (useCalls.getState().incoming.length === 0 && !useCalls.getState().call) audioEngine.sounds.stopRing()
    return
  }
  const call = useCalls.getState().call
  if (!call || call.callId !== call_id) return
  cleanup()
  audioEngine.sounds.play('callEnd')
  if (reason === 'declined' || reason === 'timeout' || reason === 'disconnected') toast(`call.ended.${reason}`, 'info')
})

audioEngine.events.on('sendTrack', (track) => {
  void session?.replaceMic(track)
})

// A dropped WebSocket ends calls on the server.
socket.events.on('status', (status) => {
  if (status === 'reconnecting' && useCalls.getState().call) {
    cleanup()
    toast('call.error.connectionLost', 'warning')
  }
})

onSessionTeardown(() => {
  for (const t of incomingTimers.values()) clearTimeout(t)
  incomingTimers.clear()
  pendingMic = null
  cleanup()
  useCalls.setState({ incoming: [] })
})
