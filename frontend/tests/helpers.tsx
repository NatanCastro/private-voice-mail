import { createRemixStub } from '@remix-run/testing'
import { fireEvent, render, screen } from '@testing-library/react'
import { vi } from 'vitest'
import { RecordingProvider } from '~/lib/recording'
import { SessionProvider } from '~/lib/session'
import AppLayout from '~/routes/_app'
import Recorder from '~/routes/_app._index'
import Audios from '~/routes/_app.audios'
import Login from '~/routes/login'
import Signup from '~/routes/signup'

export const USER = { id: 'user-1', email: 'ana@example.com' }

type Answer = { status?: number; body?: unknown; headers?: HeadersInit }

/**
 * Replaces the API. The keys are like "GET /audio/1". An answer can be a
 * function, to change between requests. Returns the requests that were made.
 */
export const fakeApi = (answers: Record<string, Answer | (() => Answer)>) => {
  const requests: { route: string; body: unknown }[] = []
  vi.stubGlobal('fetch', async (url: string, init: RequestInit = {}) => {
    const { pathname, search } = new URL(url)
    const route = `${init.method ?? 'GET'} ${pathname}${search}`
    requests.push({ route, body: init.body })
    const answer = answers[route]
    if (!answer) throw new TypeError(`No answer for ${route}`)
    const { status = 200, body, headers } =
      typeof answer === 'function' ? answer() : answer
    return new Response(body === undefined ? null : JSON.stringify(body), {
      status,
      headers,
    })
  })
  return requests
}

/** Shows the whole app, with its real pages, at a path. */
export const renderApp = (path: string) => {
  const App = createRemixStub([
    {
      Component: AppLayout,
      children: [
        { path: '/', Component: Recorder },
        { path: '/audios', Component: Audios },
      ],
    },
    { path: '/login', Component: Login },
    { path: '/signup', Component: Signup },
  ])
  return render(
    <SessionProvider>
      <RecordingProvider>
        <App initialEntries={[path]} />
      </RecordingProvider>
    </SessionProvider>
  )
}

/** Fills in the sign-in or sign-up form, and sends it. */
export const submitForm = async (button: string, password: string) => {
  fireEvent.change(await screen.findByLabelText('Email'), {
    target: { value: USER.email },
  })
  fireEvent.change(screen.getByLabelText('Password'), {
    target: { value: password },
  })
  fireEvent.click(screen.getByRole('button', { name: button }))
}
