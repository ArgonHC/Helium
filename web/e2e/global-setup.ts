// Writes the fake microphone input: a voiced, speech-like signal (harmonics
// of a gliding fundamental shaped by two formants, with a syllable envelope)
// that passes the voice activity gate and noise suppression.

import { mkdirSync, writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const RATE = 48_000
const SECONDS = 4

function voiceSamples(): Int16Array {
  const out = new Int16Array(RATE * SECONDS)
  const formants = [
    { f: 700, bw: 130 },
    { f: 1220, bw: 70 },
    { f: 2600, bw: 160 },
  ]
  let phase = 0
  let peak = 0
  const raw = new Float64Array(out.length)
  for (let i = 0; i < out.length; i++) {
    const t = i / RATE
    const f0 = 125 + 20 * Math.sin(2 * Math.PI * 0.7 * t) + 4 * Math.sin(2 * Math.PI * 5.5 * t)
    phase += (2 * Math.PI * f0) / RATE
    let s = 0
    for (let k = 1; k * f0 < 4000; k++) {
      const fk = k * f0
      let gain = 0.05
      for (const { f, bw } of formants) gain += Math.exp(-((fk - f) ** 2) / (2 * bw * bw))
      s += (gain / Math.sqrt(k)) * Math.sin(k * phase)
    }
    const syllable = 0.6 + 0.4 * Math.sin(2 * Math.PI * 3.2 * t) ** 2
    raw[i] = s * syllable
    peak = Math.max(peak, Math.abs(raw[i]))
  }
  for (let i = 0; i < out.length; i++) out[i] = Math.round((raw[i] / peak) * 0.5 * 32767)
  return out
}

function wav(samples: Int16Array): Buffer {
  const data = Buffer.from(samples.buffer, samples.byteOffset, samples.byteLength)
  const header = Buffer.alloc(44)
  header.write('RIFF', 0)
  header.writeUInt32LE(36 + data.length, 4)
  header.write('WAVE', 8)
  header.write('fmt ', 12)
  header.writeUInt32LE(16, 16)
  header.writeUInt16LE(1, 20)
  header.writeUInt16LE(1, 22)
  header.writeUInt32LE(RATE, 24)
  header.writeUInt32LE(RATE * 2, 28)
  header.writeUInt16LE(2, 32)
  header.writeUInt16LE(16, 34)
  header.write('data', 36)
  header.writeUInt32LE(data.length, 40)
  return Buffer.concat([header, data])
}

export default function globalSetup(): void {
  const dir = fileURLToPath(new URL('./.tmp/', import.meta.url))
  mkdirSync(dir, { recursive: true })
  writeFileSync(`${dir}voice.wav`, wav(voiceSamples()))
}
