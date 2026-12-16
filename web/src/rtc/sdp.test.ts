import { describe, expect, it } from 'vitest'
import { midStreams, opusPayloadTypes, setOpusParams } from './sdp'

const OFFER = [
  'v=0',
  'o=- 1 2 IN IP4 127.0.0.1',
  's=-',
  't=0 0',
  'a=group:BUNDLE 0 1 2',
  'm=audio 9 UDP/TLS/RTP/SAVPF 111',
  'a=mid:0',
  'a=rtpmap:111 opus/48000/2',
  'a=fmtp:111 minptime=10;useinbandfec=1',
  'a=msid:helium-slots slot-0',
  'm=audio 9 UDP/TLS/RTP/SAVPF 111',
  'a=mid:1',
  'a=rtpmap:111 opus/48000/2',
  'a=msid:helium-slots slot-1',
  'm=video 9 UDP/TLS/RTP/SAVPF 96',
  'a=mid:2',
  'a=rtpmap:96 VP8/90000',
  'a=msid:0190c3a2-1111-7000-8000-000000000001 camera',
  '',
].join('\r\n')

describe('midStreams', () => {
  it('maps mids to stream and track ids', () => {
    const map = midStreams(OFFER)
    expect(map.get('0')).toEqual({ streamId: 'helium-slots', trackId: 'slot-0' })
    expect(map.get('1')).toEqual({ streamId: 'helium-slots', trackId: 'slot-1' })
    expect(map.get('2')).toEqual({ streamId: '0190c3a2-1111-7000-8000-000000000001', trackId: 'camera' })
  })
})

describe('setOpusParams', () => {
  it('finds Opus payload types', () => {
    expect(opusPayloadTypes(OFFER)).toEqual(['111', '111'])
  })

  it('adds and overrides fmtp parameters, keeping line endings', () => {
    const out = setOpusParams(OFFER, { stereo: 1, useinbandfec: 1 })
    expect(out).toContain('a=fmtp:111 minptime=10;useinbandfec=1;stereo=1\r\n')
    expect(out.split('\r\n').length).toBe(OFFER.split('\r\n').length)
  })

  it('creates an fmtp line when missing', () => {
    const sdp = 'm=audio 9 UDP/TLS/RTP/SAVPF 109\na=rtpmap:109 opus/48000/2\na=mid:0\n'
    expect(setOpusParams(sdp, { stereo: 1 })).toContain('a=rtpmap:109 opus/48000/2\na=fmtp:109 stereo=1\n')
  })

  it('leaves SDP without Opus unchanged', () => {
    const sdp = 'm=video 9 UDP/TLS/RTP/SAVPF 96\r\na=rtpmap:96 VP8/90000\r\n'
    expect(setOpusParams(sdp, { stereo: 1 })).toBe(sdp)
  })
})
