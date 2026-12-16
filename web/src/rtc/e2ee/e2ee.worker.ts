// Dedicated worker that encrypts outgoing and decrypts incoming encoded
// frames. Supports RTCRtpScriptTransform (rtctransform event) and the
// Chromium Insertable Streams API (streams transferred by message).

import { DecryptError, decryptFrame, encryptFrame, importMediaKey, type MediaKind } from './frame'

type Operation = 'encrypt' | 'decrypt'

interface TransformOptions {
  operation: Operation
  kind: MediaKind
}

type InMessage =
  | { type: 'setKey'; index: number; raw: ArrayBuffer }
  | { type: 'setSendIndex'; index: number }
  | { type: 'reset' }
  | ({ type: 'stream'; readable: ReadableStream; writable: WritableStream } & TransformOptions)

type EncodedFrame = (RTCEncodedAudioFrame | RTCEncodedVideoFrame) & { type?: string }

const MAX_KEYS = 4
const keys = new Map<number, CryptoKey>()
const keyOrder: number[] = []
let sendIndex = -1
let lastErrorReport = 0
const counters = { encrypted: 0, decrypted: 0, failed: 0, dropped: 0 }

const scope = self as unknown as DedicatedWorkerGlobalScope

function reportError(reason: string): void {
  const now = Date.now()
  if (now - lastErrorReport < 1000) return
  lastErrorReport = now
  scope.postMessage({ type: 'error', reason, counters: { ...counters } })
}

function isKeyframe(frame: EncodedFrame): boolean {
  return frame.type === 'key'
}

function transform(opts: TransformOptions): TransformStream<EncodedFrame, EncodedFrame> {
  return new TransformStream<EncodedFrame, EncodedFrame>({
    async transform(frame, controller) {
      const keyframe = opts.kind === 'video' && isKeyframe(frame)
      if (opts.operation === 'encrypt') {
        const key = keys.get(sendIndex)
        if (!key) {
          // Never send media in the clear: drop until a key exists.
          counters.dropped++
          return
        }
        frame.data = await encryptFrame(frame.data, key, sendIndex, opts.kind, keyframe)
        counters.encrypted++
        controller.enqueue(frame)
        return
      }
      try {
        frame.data = await decryptFrame(frame.data, keys, opts.kind, keyframe)
        counters.decrypted++
        controller.enqueue(frame)
      } catch (err) {
        counters.failed++
        reportError(err instanceof DecryptError ? err.reason : 'auth')
      }
    },
  })
}

function pipe(readable: ReadableStream, writable: WritableStream, opts: TransformOptions): void {
  readable
    .pipeThrough(transform(opts))
    .pipeTo(writable)
    .catch((err: unknown) => {
      scope.postMessage({ type: 'closed', reason: err instanceof Error ? err.message : String(err) })
    })
}

scope.onrtctransform = (ev: RTCTransformEvent) => {
  const { readable, writable } = ev.transformer
  pipe(readable, writable, ev.transformer.options as TransformOptions)
}

scope.onmessage = async (ev: MessageEvent<InMessage>) => {
  const msg = ev.data
  switch (msg.type) {
    case 'setKey': {
      const key = await importMediaKey(msg.raw)
      if (!keys.has(msg.index)) keyOrder.push(msg.index)
      keys.set(msg.index, key)
      while (keyOrder.length > MAX_KEYS) {
        const old = keyOrder.shift()
        if (old !== undefined && old !== sendIndex) keys.delete(old)
      }
      scope.postMessage({ type: 'keySet', index: msg.index })
      break
    }
    case 'setSendIndex':
      sendIndex = msg.index
      break
    case 'reset':
      keys.clear()
      keyOrder.length = 0
      sendIndex = -1
      break
    case 'stream':
      pipe(msg.readable, msg.writable, { operation: msg.operation, kind: msg.kind })
      break
  }
}
