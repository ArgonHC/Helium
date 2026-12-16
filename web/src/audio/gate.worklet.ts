// AudioWorklet that applies the VAD / push-to-talk gate to the processed
// microphone signal and reports levels to the main thread (~30 per second).

import { Gate, SILENCE_DB, type GateConfig } from './gate'

interface GateMessage {
  type: 'config'
  config: Partial<GateConfig>
}

const REPORT_INTERVAL_S = 1 / 30

class GateProcessor extends AudioWorkletProcessor {
  private gate: Gate
  private lastReport = 0
  private peakDb = SILENCE_DB
  private voice = false
  private open = false

  constructor(options: { processorOptions?: unknown }) {
    super(options)
    const initial = (options.processorOptions ?? {}) as Partial<GateConfig>
    this.gate = new Gate(sampleRate, initial)
    this.port.onmessage = (ev: MessageEvent<GateMessage>) => {
      if (ev.data?.type === 'config') this.gate.configure(ev.data.config)
    }
  }

  override process(inputs: Float32Array[][], outputs: Float32Array[][]): boolean {
    const input = inputs[0]
    const output = outputs[0]
    if (!output || output.length === 0) return true
    if (!input || input.length === 0) {
      for (const ch of output) ch.fill(0)
      return true
    }
    // Mono gate decision from the first channel; the gain is applied to all
    // channels (stereo music mode) using the same envelope.
    const result = this.gate.process(input[0], output[0])
    const gain = this.gate.currentGain
    for (let c = 1; c < output.length; c++) {
      const src = input[c] ?? input[0]
      const dst = output[c]
      for (let i = 0; i < dst.length; i++) dst[i] = src[i] * gain
    }
    this.peakDb = Math.max(this.peakDb, result.levelDb)
    this.voice ||= result.voice
    this.open ||= result.open
    if (currentTime - this.lastReport >= REPORT_INTERVAL_S) {
      this.port.postMessage({ type: 'level', db: this.peakDb, voice: this.voice, open: this.open })
      this.lastReport = currentTime
      this.peakDb = SILENCE_DB
      this.voice = false
      this.open = false
    }
    return true
  }
}

registerProcessor('helium-gate', GateProcessor)
