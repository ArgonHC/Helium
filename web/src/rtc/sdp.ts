// Small SDP helpers. Helium never rewrites codecs or ICE data; it only maps
// media sections to stream/track ids and adds Opus decoder preferences.

export interface MidStream {
  streamId: string
  trackId: string
}

function sections(sdp: string): string[][] {
  const lines = sdp.split(/\r?\n/)
  const out: string[][] = []
  let current: string[] | null = null
  for (const line of lines) {
    if (line.startsWith('m=')) {
      current = [line]
      out.push(current)
    } else if (current) {
      current.push(line)
    }
  }
  return out
}

/** Maps each media section's mid to the stream and track id of its a=msid. */
export function midStreams(sdp: string): Map<string, MidStream> {
  const map = new Map<string, MidStream>()
  for (const sec of sections(sdp)) {
    let mid: string | null = null
    let msid: MidStream | null = null
    for (const line of sec) {
      if (line.startsWith('a=mid:')) mid = line.slice(6).trim()
      else if (line.startsWith('a=msid:')) {
        const [streamId, trackId] = line.slice(7).trim().split(/\s+/, 2)
        if (streamId && trackId) msid = { streamId, trackId }
      }
    }
    if (mid !== null && msid) map.set(mid, msid)
  }
  return map
}

/** Opus payload types declared in the SDP. */
export function opusPayloadTypes(sdp: string): string[] {
  const out: string[] = []
  for (const m of sdp.matchAll(/^a=rtpmap:(\d+) opus\/48000(?:\/2)?\r?$/gim)) out.push(m[1])
  return out
}

/**
 * Sets fmtp parameters of every Opus payload type (e.g. stereo=1 in the
 * answer of the subscriber connection, so that the browser decodes stereo).
 */
export function setOpusParams(sdp: string, params: Record<string, string | number>): string {
  const types = new Set(opusPayloadTypes(sdp))
  if (types.size === 0) return sdp
  const eol = sdp.includes('\r\n') ? '\r\n' : '\n'
  const lines = sdp.split(/\r?\n/)
  const seen = new Set<string>()
  for (let i = 0; i < lines.length; i++) {
    const m = /^a=fmtp:(\d+) (.*)$/.exec(lines[i])
    if (!m || !types.has(m[1])) continue
    seen.add(m[1])
    const values = new Map<string, string>()
    for (const part of m[2].split(';')) {
      const [k, v] = part.split('=', 2)
      if (k?.trim()) values.set(k.trim(), (v ?? '').trim())
    }
    for (const [k, v] of Object.entries(params)) values.set(k, String(v))
    lines[i] = `a=fmtp:${m[1]} ${[...values].map(([k, v]) => `${k}=${v}`).join(';')}`
  }
  // Payload types without an fmtp line get one after their rtpmap.
  for (const pt of types) {
    if (seen.has(pt)) continue
    const idx = lines.findIndex((l) => l.startsWith(`a=rtpmap:${pt} `))
    if (idx >= 0) {
      lines.splice(idx + 1, 0, `a=fmtp:${pt} ${Object.entries(params).map(([k, v]) => `${k}=${v}`).join(';')}`)
    }
  }
  return lines.join(eol)
}
