// Minimal AudioWorkletGlobalScope declarations (TypeScript ships no
// "AudioWorklet" lib). Only what Helium's worklets use is declared.

interface AudioWorkletProcessorImpl {
  readonly port: MessagePort
  process(inputs: Float32Array[][], outputs: Float32Array[][], parameters: Record<string, Float32Array>): boolean
}

declare const AudioWorkletProcessor: {
  prototype: AudioWorkletProcessorImpl
  new (options?: { processorOptions?: unknown }): AudioWorkletProcessorImpl
}

declare function registerProcessor(
  name: string,
  processorCtor: new (options: { processorOptions?: unknown }) => AudioWorkletProcessorImpl,
): void

declare const sampleRate: number
declare const currentTime: number
