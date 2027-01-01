import { fireEvent, screen, waitFor } from '@testing-library/react'
import { expect, it } from 'vitest'
import { fakeApi, renderApp, USER } from './helpers'

const audio = (id: string, transcript: string) => ({
  id,
  transcript,
  status: 'done',
  error: null,
  created_at: '2027-01-01T12:00:00Z',
})

it('deletes an audio only after the confirmation', async () => {
  let audios = [audio('1', 'First'), audio('2', 'Second')]
  const requests = fakeApi({
    'GET /auth/me': { body: USER },
    'GET /audio?page=1': () => ({ body: { audios, has_more: false } }),
    'DELETE /audio/1': () => {
      audios = audios.slice(1)
      return { status: 204 }
    },
  })
  const deletions = () =>
    requests.filter(({ route }) => route.startsWith('DELETE')).length

  renderApp('/audios')
  const [first] = await screen.findAllByRole('button', { name: /^Delete audio/ })
  fireEvent.click(first)
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(deletions()).toBe(0)

  fireEvent.click(screen.getAllByRole('button', { name: /^Delete audio/ })[0])
  fireEvent.click(screen.getByRole('button', { name: 'Yes, delete' }))
  expect(await screen.findByText('Audio deleted.')).toBeTruthy()
  await waitFor(() => expect(screen.queryByText('First')).toBeNull())
  expect(screen.getByText('Second')).toBeTruthy()
  expect(deletions()).toBe(1)
})

it('keeps the audio on the page when it cannot be deleted', async () => {
  fakeApi({
    'GET /auth/me': { body: USER },
    'GET /audio?page=1': {
      body: { audios: [audio('1', 'First')], has_more: false },
    },
    'DELETE /audio/1': { status: 500 },
  })
  renderApp('/audios')
  fireEvent.click(await screen.findByRole('button', { name: /^Delete audio/ }))
  fireEvent.click(screen.getByRole('button', { name: 'Yes, delete' }))
  const alert = await screen.findByRole('alert')
  expect(alert.textContent).toContain('Something went wrong on the server')
  expect(screen.getByText('First')).toBeTruthy()
})
