// RNNoise noise suppression (WebAssembly, AudioWorklet). The binary is loaded
// once per page and reused for every AudioContext.

import { RnnoiseWorkletNode, loadRnnoise } from '@sapphi-red/web-noise-suppressor'
import rnnoiseWasmUrl from '@sapphi-red/web-noise-suppressor/rnnoise.wasm?url'
import rnnoiseSimdWasmUrl from '@sapphi-red/web-noise-suppressor/rnnoise_simd.wasm?url'
import rnnoiseWorkletUrl from '@sapphi-red/web-noise-suppressor/rnnoiseWorklet.js?url'

let wasm: Promise<ArrayBuffer> | null = null
const registered = new WeakSet<BaseAudioContext>()

export function rnnoiseSupported(ctx: BaseAudioContext): boolean {
  return typeof WebAssembly === 'object' && typeof AudioWorkletNode === 'function' && ctx.sampleRate === 48000
}

/** Creates an RNNoise node for `ctx` (48 kHz only). */
export async function createRnnoiseNode(ctx: AudioContext, channels: number): Promise<RnnoiseWorkletNode> {
  if (!rnnoiseSupported(ctx)) throw new Error('RNNoise needs a 48 kHz AudioContext with AudioWorklet support')
  wasm ??= loadRnnoise({ url: rnnoiseWasmUrl, simdUrl: rnnoiseSimdWasmUrl }).catch((err: unknown) => {
    wasm = null
    throw err
  })
  const binary = await wasm
  if (!registered.has(ctx)) {
    await ctx.audioWorklet.addModule(rnnoiseWorkletUrl)
    registered.add(ctx)
  }
  return new RnnoiseWorkletNode(ctx, { maxChannels: channels, wasmBinary: binary })
}
