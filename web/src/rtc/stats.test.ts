import { describe, expect, it } from 'vitest'
import { audioDetails, qualityLimitation, rates, totals, transportStats } from './stats'

const report = [
  { id: 'T1', type: 'transport', selectedCandidatePairId: 'CP1' },
  {
    id: 'CP1',
    type: 'candidate-pair',
    localCandidateId: 'L1',
    remoteCandidateId: 'R1',
    currentRoundTripTime: 0.042,
    availableOutgoingBitrate: 2_500_000,
    availableIncomingBitrate: 1_000_000,
  },
  { id: 'L1', type: 'local-candidate', candidateType: 'srflx', protocol: 'udp' },
  { id: 'R1', type: 'remote-candidate', candidateType: 'host', protocol: 'udp' },
  { id: 'C1', type: 'codec', mimeType: 'audio/opus' },
  { id: 'IA', type: 'inbound-rtp', kind: 'audio', bytesReceived: 10_000, packetsReceived: 100, packetsLost: 2, jitter: 0.012, codecId: 'C1' },
  { id: 'OV', type: 'outbound-rtp', kind: 'video', bytesSent: 50_000, qualityLimitationReason: 'bandwidth' },
]

describe('transportStats', () => {
  it('reads the selected candidate pair', () => {
    expect(transportStats(report)).toEqual({
      rttMs: 42,
      localCandidate: 'srflx',
      remoteCandidate: 'host',
      protocol: 'udp',
      availableOutgoingKbps: 2500,
      availableIncomingKbps: 1000,
    })
  })

  it('returns nulls without a selected pair', () => {
    expect(transportStats([]).rttMs).toBeNull()
  })
})

describe('totals and rates', () => {
  it('computes bitrates and loss between samples', () => {
    const a = totals([report], 1000)
    const later = report.map((e) =>
      e.id === 'IA' ? { ...e, bytesReceived: 22_500, packetsReceived: 190, packetsLost: 12 } : e.id === 'OV' ? { ...e, bytesSent: 175_000 } : e,
    )
    const b = totals([later], 2000)
    const r = rates(a, b)
    expect(r.inboundKbps).toBe(100)
    expect(r.outboundKbps).toBe(1000)
    expect(r.lossPercent).toBe(10)
    expect(rates(null, b)).toEqual({ inboundKbps: 0, outboundKbps: 0, lossPercent: null })
  })
})

describe('audioDetails and qualityLimitation', () => {
  it('reports jitter and codec', () => {
    expect(audioDetails([report])).toEqual({ jitterMs: 12, audioCodec: 'opus' })
  })

  it('reports the encoder limitation', () => {
    expect(qualityLimitation(report)).toBe('bandwidth')
    expect(qualityLimitation([])).toBeNull()
  })
})
