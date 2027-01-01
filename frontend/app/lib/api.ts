import { pipe } from 'fp-ts/lib/function'
import * as TE from 'fp-ts/lib/TaskEither'

const API_URL = import.meta.env.VITE_API_URL ?? 'http://localhost:8000'

const TIMEOUT_MS = 10000

export type User = { id: string; email: string }

export type Audio = {
  id: string
  name: string
  extention: string
  mime_type: string
  size: number
  status: 'pending' | 'done' | 'failed'
  transcript: string | null
  error: string | null
  created_at: string
}

export type AudioPage = { audios: Audio[]; has_more: boolean }

export type Credentials = { email: string; password: string }

export type ApiError =
  | { type: 'unreachable' }
  | { type: 'invalid-response' }
  | { type: 'status'; status: number; retryAfter: number | null }

type ApiResult<A> = TE.TaskEither<ApiError, A>

// Retry-After can also be a date. Then, or if CORS hides it, this is null.
const retryAfterSeconds = (response: Response): number | null => {
  const seconds = Number(response.headers.get('Retry-After'))
  return seconds > 0 ? seconds : null
}

const request = (path: string, init: RequestInit = {}): ApiResult<Response> =>
  pipe(
    TE.tryCatch(
      () => fetch(`${API_URL}${path}`, { ...init, credentials: 'include' }),
      (): ApiError => ({ type: 'unreachable' })
    ),
    TE.chain((response) =>
      response.ok
        ? TE.right(response)
        : TE.left<ApiError>({
            type: 'status',
            status: response.status,
            retryAfter: retryAfterSeconds(response),
          })
    )
  )

// An upload can take long, so it is the only request without a time limit.
const quickRequest =
  (path: string, init: RequestInit = {}): ApiResult<Response> =>
  () =>
    request(path, { ...init, signal: AbortSignal.timeout(TIMEOUT_MS) })()

const json = <A>(response: Response): ApiResult<A> =>
  TE.tryCatch(
    async () => (await response.json()) as A,
    (): ApiError => ({ type: 'invalid-response' })
  )

const sendCredentials = (
  path: string,
  credentials: Credentials
): ApiResult<User> =>
  pipe(
    quickRequest(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(credentials),
    }),
    TE.chain((response) => json<User>(response))
  )

export const register = (credentials: Credentials): ApiResult<User> =>
  sendCredentials('/auth/register', credentials)

export const login = (credentials: Credentials): ApiResult<User> =>
  sendCredentials('/auth/login', credentials)

export const logout: ApiResult<void> = pipe(
  quickRequest('/auth/logout', { method: 'POST' }),
  TE.map(() => undefined)
)

export const fetchUser: ApiResult<User> = pipe(
  quickRequest('/auth/me'),
  TE.chain((response) => json<User>(response))
)

export const uploadAudio = (file: File): ApiResult<{ id: string }> => {
  const body = new FormData()
  body.append('audio', file)
  return pipe(
    request('/audio', { method: 'POST', body }),
    TE.chain((response) => json<{ id: string }>(response))
  )
}

export const fetchAudio = (id: string): ApiResult<Audio> =>
  pipe(
    quickRequest(`/audio/${id}`),
    TE.chain((response) => json<Audio>(response))
  )

export const fetchAudioPage = (page: number): ApiResult<AudioPage> =>
  pipe(
    quickRequest(`/audio?page=${page}`),
    TE.chain((response) => json<AudioPage>(response))
  )

export const deleteAudio = (id: string): ApiResult<void> =>
  pipe(
    quickRequest(`/audio/${id}`, { method: 'DELETE' }),
    TE.map(() => undefined)
  )

export const audioFileUrl = (id: string): string =>
  `${API_URL}/audio/${id}/file`

export const hasStatus = (error: ApiError, status: number): boolean =>
  error.type === 'status' && error.status === status

const waitText = (seconds: number): string => {
  const [amount, unit] =
    seconds < 60
      ? [Math.ceil(seconds), 'second']
      : [Math.ceil(seconds / 60), 'minute']
  return `${amount} ${unit}${amount === 1 ? '' : 's'}`
}

// What to tell the person. Each action can explain some statuses better.
export const errorMessage = (
  error: ApiError,
  byStatus: Record<number, string> = {}
): string => {
  switch (error.type) {
    case 'unreachable':
      return 'Could not reach the server. Check your connection and try again.'
    case 'invalid-response':
      return 'The server sent an unexpected response.'
    case 'status':
      if (byStatus[error.status]) return byStatus[error.status]
      if (error.status === 429) {
        return error.retryAfter === null
          ? 'Too many attempts. Wait a few minutes and try again.'
          : `Too many attempts. Try again in ${waitText(error.retryAfter)}.`
      }
      return `Something went wrong on the server (error ${error.status}). Try again later.`
  }
}
