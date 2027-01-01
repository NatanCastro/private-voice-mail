import { act, fireEvent, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { fakeApi, renderApp, submitForm, USER } from './helpers'

const stopTrack = vi.fn()

class FakeMediaRecorder {
  state = 'inactive'
  ondataavailable?: (event: { data: Blob }) => void
  onstop?: () => void
  constructor(public stream: MediaStream) {}
  start() {
    this.state = 'recording'
  }
  stop() {
    this.state = 'inactive'
    const data = new Blob(['voice'], { type: 'audio/webm;codecs=opus' })
    this.ondataavailable?.({ data })
    this.onstop?.()
  }
}

const useMicrophone = (getUserMedia: () => Promise<unknown>) =>
  vi.stubGlobal('navigator', { ...navigator, mediaDevices: { getUserMedia } })

beforeEach(() => {
  stopTrack.mockClear()
  vi.stubGlobal('MediaRecorder', FakeMediaRecorder)
  useMicrophone(async () => ({ getTracks: () => [{ stop: stopTrack }] }))
})

const click = async (name: string) =>
  fireEvent.click(await screen.findByRole('button', { name }))

const record = async () => {
  renderApp('/')
  await click('Start Recording')
  await click('Stop Recording')
  await screen.findByRole('link', { name: 'Download Recording' })
}

it('records, saves and shows the transcript when it is ready', async () => {
  let status = 'pending'
  const requests = fakeApi({
    'GET /auth/me': { body: USER },
    'POST /audio': { status: 201, body: { id: '1' } },
    'GET /audio/1': () => ({
      body: { status, transcript: status === 'done' ? ' Olá! ' : null },
    }),
  })
  await record()
  expect(stopTrack).toHaveBeenCalled()

  vi.useFakeTimers()
  fireEvent.click(screen.getByRole('button', { name: 'save audio' }))
  await act(() => vi.advanceTimersByTimeAsync(0))
  expect(screen.getByText('Audio saved.')).toBeTruthy()

  const upload = requests.find(({ route }) => route === 'POST /audio')
  const file = (upload?.body as FormData).get('audio') as File
  expect(file.name).toBe('recording.webm')
  expect(file.size).toBe('voice'.length)

  await act(() => vi.advanceTimersByTimeAsync(5000))
  expect(screen.getByText('transcribing...')).toBeTruthy()

  status = 'done'
  await act(() => vi.advanceTimersByTimeAsync(5000))
  expect(screen.getByText('Olá!')).toBeTruthy()

  // Nothing else to wait for
  const count = requests.length
  await act(() => vi.advanceTimersByTimeAsync(20000))
  expect(requests).toHaveLength(count)
})

it('keeps the recording when it cannot be saved', async () => {
  fakeApi({ 'GET /auth/me': { body: USER }, 'POST /audio': { status: 507 } })
  await record()
  await click('save audio')

  const alert = await screen.findByRole('alert')
  expect(alert.textContent).toContain('Your account has no space left')
  const save = screen.getByRole<HTMLButtonElement>('button', {
    name: 'save audio',
  })
  expect(save.disabled).toBe(false)
})

it('keeps the recording when the session ends, and it can be saved after signing in', async () => {
  let signedIn = false
  fakeApi({
    'GET /auth/me': { body: USER },
    'POST /auth/login': () => {
      signedIn = true
      return { body: USER }
    },
    'POST /audio': () =>
      signedIn ? { status: 201, body: { id: '1' } } : { status: 401 },
  })
  await record()
  await click('save audio')

  expect(await screen.findByText(/Your unsaved recording was kept/)).toBeTruthy()
  await submitForm('Sign in', 'a-demo-password')
  await click('save audio')
  expect(await screen.findByText('Audio saved.')).toBeTruthy()
})

it('explains when the microphone is not available', async () => {
  fakeApi({ 'GET /auth/me': { body: USER } })
  useMicrophone(async () => {
    throw new DOMException('denied', 'NotAllowedError')
  })
  renderApp('/')
  await click('Start Recording')
  const alert = await screen.findByRole('alert')
  expect(alert.textContent).toContain('Failed to access microphone')
})
