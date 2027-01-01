import { fireEvent, screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { fakeApi, renderApp, submitForm, USER } from './helpers'

it('asks to sign in, then goes to the page that was opened', async () => {
  const requests = fakeApi({
    'GET /auth/me': { status: 401 },
    'POST /auth/login': { body: USER },
    'GET /audio?page=1': { body: { audios: [], has_more: false } },
  })
  renderApp('/audios')
  await submitForm('Sign in', 'a-demo-password')

  expect(await screen.findByText(/No audios yet/)).toBeTruthy()
  const login = requests.find(({ route }) => route === 'POST /auth/login')
  expect(JSON.parse(login?.body as string)).toEqual({
    email: USER.email,
    password: 'a-demo-password',
  })
})

it.each([
  [{ status: 401 }, 'Wrong email or password.'],
  [{ status: 429 }, 'Too many attempts. Wait a few minutes and try again.'],
  [
    { status: 429, headers: { 'Retry-After': '61' } },
    'Too many attempts. Try again in 2 minutes.',
  ],
])('explains why signing in failed: %j', async (answer, message) => {
  fakeApi({ 'GET /auth/me': { status: 401 }, 'POST /auth/login': answer })
  renderApp('/login')
  await submitForm('Sign in', 'a-demo-password')
  expect(await screen.findByText(message)).toBeTruthy()
})

it('does not send a password that is too short', async () => {
  const requests = fakeApi({ 'GET /auth/me': { status: 401 } })
  renderApp('/signup')
  await submitForm('Sign up', 'short')
  expect(
    await screen.findByText('Use a password with 10 to 128 characters.')
  ).toBeTruthy()
  expect(requests.map(({ route }) => route)).not.toContain('POST /auth/register')
})

it('lets the person try again when the server is down', async () => {
  let down = true
  fakeApi({
    'GET /auth/me': () => {
      if (down) throw new TypeError('Failed to fetch')
      return { body: USER }
    },
  })
  renderApp('/')
  const retry = await screen.findByRole('button', { name: 'Try again' })
  expect(screen.getByRole('alert').textContent).toContain('Could not reach')
  down = false
  fireEvent.click(retry)
  expect(await screen.findByText('Audio Recorder')).toBeTruthy()
})
