import { cleanup } from '@testing-library/react'
import { afterEach, vi } from 'vitest'

// jsdom has no object URLs
URL.createObjectURL = () => 'blob:recording'
URL.revokeObjectURL = () => {}

// The router passes the signals of jsdom to the Request of Node, which refuses
// them. No test cancels a page change, so leave them out.
const NodeRequest = globalThis.Request
globalThis.Request = class extends NodeRequest {
  constructor(input: RequestInfo | URL, init?: RequestInit) {
    super(input, { ...init, signal: undefined })
  }
}

afterEach(() => {
  cleanup()
  vi.useRealTimers()
})
