// Connection statistics from RTCPeerConnection.getStats(): round-trip time,
// jitter, packet loss, bitrates, codec and the ICE candidate type in use.

export type CandidateType = 'host' | 'srflx' | 'prflx' | 'relay'

export interface ConnectionStats {
  rttMs: number | null
  jitterMs: number | null
  /** Packet loss of received audio over the last interval, 0-100. */
  lossPercent: number | null
  inboundKbps: number
  outboundKbps: number
  availableOutgoingKbps: number | null
  availableIncomingKbps: number | null
  audioCodec: string | null
  localCandidate: CandidateType | null
  remoteCandidate: CandidateType | null
  protocol: 'udp' | 'tcp' | null
  /** Camera encoder limitation ("bandwidth", "cpu", "none"). */
  qualityLimitation: string | null
  timestamp: number
}

export interface Totals {
  timestamp: number
  bytesReceived: number
  bytesSent: number
  packetsReceived: number
  packetsLost: number
}

type StatsEntry = Record<string, unknown> & { id: string; type: string; timestamp?: number }

function num(v: unknown): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null
}

function entries(report: RTCStatsReport | StatsEntry[] | Map<string, StatsEntry>): StatsEntry[] {
  if (Array.isArray(report)) return report
  const out: StatsEntry[] = []
  ;(report as Map<string, StatsEntry>).forEach((v) => out.push(v))
  return out
}

/** Extracts transport-level data (selected candidate pair) from one report. */
export function transportStats(report: RTCStatsReport | StatsEntry[]): Pick<
  ConnectionStats,
  'rttMs' | 'localCandidate' | 'remoteCandidate' | 'protocol' | 'availableOutgoingKbps' | 'availableIncomingKbps'
> {
  const list = entries(report)
  const byId = new Map(list.map((e) => [e.id, e]))
  let pair: StatsEntry | undefined
  const transport = list.find((e) => e.type === 'transport' && typeof e.selectedCandidatePairId === 'string')
  if (transport) pair = byId.get(transport.selectedCandidatePairId as string)
  pair ??= list.find((e) => e.type === 'candidate-pair' && (e.selected === true || (e.nominated === true && e.state === 'succeeded')))
  if (!pair) {
    return { rttMs: null, localCandidate: null, remoteCandidate: null, protocol: null, availableOutgoingKbps: null, availableIncomingKbps: null }
  }
  const local = byId.get(pair.localCandidateId as string)
  const remote = byId.get(pair.remoteCandidateId as string)
  const rtt = num(pair.currentRoundTripTime)
  const out = num(pair.availableOutgoingBitrate)
  const inc = num(pair.availableIncomingBitrate)
  return {
    rttMs: rtt === null ? null : Math.round(rtt * 1000),
    localCandidate: (local?.candidateType as CandidateType | undefined) ?? null,
    remoteCandidate: (remote?.candidateType as CandidateType | undefined) ?? null,
    protocol: (local?.protocol as 'udp' | 'tcp' | undefined) ?? null,
    availableOutgoingKbps: out === null ? null : Math.round(out / 1000),
    availableIncomingKbps: inc === null ? null : Math.round(inc / 1000),
  }
}

/** Sums RTP counters over all reports. */
export function totals(reports: (RTCStatsReport | StatsEntry[])[], now: number): Totals {
  const t: Totals = { timestamp: now, bytesReceived: 0, bytesSent: 0, packetsReceived: 0, packetsLost: 0 }
  for (const report of reports) {
    for (const e of entries(report)) {
      if (e.type === 'inbound-rtp') {
        t.bytesReceived += num(e.bytesReceived) ?? 0
        if (e.kind === 'audio') {
          t.packetsReceived += num(e.packetsReceived) ?? 0
          t.packetsLost += Math.max(0, num(e.packetsLost) ?? 0)
        }
      } else if (e.type === 'outbound-rtp') {
        t.bytesSent += num(e.bytesSent) ?? 0
      }
    }
  }
  return t
}

/** Computes interval rates between two totals. */
export function rates(prev: Totals | null, cur: Totals): { inboundKbps: number; outboundKbps: number; lossPercent: number | null } {
  if (!prev || cur.timestamp <= prev.timestamp) return { inboundKbps: 0, outboundKbps: 0, lossPercent: null }
  const seconds = (cur.timestamp - prev.timestamp) / 1000
  const kbps = (bytes: number) => Math.max(0, Math.round((bytes * 8) / 1000 / seconds))
  const received = cur.packetsReceived - prev.packetsReceived
  const lost = cur.packetsLost - prev.packetsLost
  const expected = received + lost
  return {
    inboundKbps: kbps(cur.bytesReceived - prev.bytesReceived),
    outboundKbps: kbps(cur.bytesSent - prev.bytesSent),
    lossPercent: expected > 0 ? Math.round((Math.max(0, lost) / expected) * 1000) / 10 : null,
  }
}

/** Audio jitter (ms, max over inbound audio streams) and the codec in use. */
export function audioDetails(reports: (RTCStatsReport | StatsEntry[])[]): { jitterMs: number | null; audioCodec: string | null } {
  let jitter: number | null = null
  let codec: string | null = null
  for (const report of reports) {
    const list = entries(report)
    const byId = new Map(list.map((e) => [e.id, e]))
    for (const e of list) {
      if ((e.type === 'inbound-rtp' || e.type === 'outbound-rtp') && e.kind === 'audio') {
        const j = num(e.jitter)
        if (e.type === 'inbound-rtp' && j !== null && (num(e.packetsReceived) ?? 0) > 0) jitter = Math.max(jitter ?? 0, j * 1000)
        if (!codec && typeof e.codecId === 'string') {
          const c = byId.get(e.codecId)
          if (c && typeof c.mimeType === 'string') codec = c.mimeType.replace(/^audio\//, '')
        }
      }
    }
  }
  return { jitterMs: jitter === null ? null : Math.round(jitter), audioCodec: codec }
}

/** The camera encoder's quality limitation reason, if a camera is sent. */
export function qualityLimitation(report: RTCStatsReport | StatsEntry[]): string | null {
  for (const e of entries(report)) {
    if (e.type === 'outbound-rtp' && e.kind === 'video' && typeof e.qualityLimitationReason === 'string') {
      return e.qualityLimitationReason
    }
  }
  return null
}
