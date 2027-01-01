import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import { pipe } from 'fp-ts/lib/function'
import { match } from 'fp-ts/lib/Either'
import { ApiError, fetchUser, hasStatus, User } from './api'

export type Session =
  | { status: 'loading' }
  // The API did not say whether the person is signed in.
  | { status: 'unknown'; error: ApiError }
  | { status: 'signed-out'; expired: boolean }
  | { status: 'signed-in'; user: User }

type SessionContextValue = {
  session: Session
  setSession: (session: Session) => void
  retry: () => void
}

const SessionContext = createContext<SessionContextValue | null>(null)

// The session cookie belongs to the API and JavaScript cannot read it, so only
// the browser can ask the API who is signed in. The server always renders
// "loading".
export const SessionProvider = ({
  children,
}: {
  children: React.ReactNode
}) => {
  const [session, setSessionState] = useState<Session>({ status: 'loading' })
  const version = useRef(0)

  const setSession = useCallback((next: Session) => {
    version.current += 1
    setSessionState(next)
  }, [])

  const check = useCallback(async () => {
    const startedAt = version.current
    const result = await fetchUser()
    // Someone signed in or out meanwhile, so this answer is old.
    if (version.current !== startedAt) return

    pipe(
      result,
      match(
        (error) =>
          setSessionState((current) => {
            if (hasStatus(error, 401)) {
              return current.status === 'signed-out'
                ? current
                : {
                    status: 'signed-out',
                    expired: current.status === 'signed-in',
                  }
            }
            // A temporary problem must not take the page away.
            return current.status === 'loading'
              ? { status: 'unknown', error }
              : current
          }),
        (user) =>
          setSessionState((current) =>
            current.status === 'signed-in' && current.user.id === user.id
              ? current
              : { status: 'signed-in', user }
          )
      )
    )
  }, [])

  const retry = useCallback(() => {
    setSession({ status: 'loading' })
    check()
  }, [check, setSession])

  // The session may have ended, or changed in another tab, while away.
  useEffect(() => {
    const handleVisibility = () => {
      if (!document.hidden) check()
    }
    check()
    document.addEventListener('visibilitychange', handleVisibility)
    return () =>
      document.removeEventListener('visibilitychange', handleVisibility)
  }, [check])

  const value = useMemo(
    () => ({ session, setSession, retry }),
    [session, setSession, retry]
  )
  return (
    <SessionContext.Provider value={value}>{children}</SessionContext.Provider>
  )
}

export const useSession = (): SessionContextValue => {
  const value = useContext(SessionContext)
  if (!value) throw new Error('useSession needs a SessionProvider')
  return value
}

// For the pages inside the signed-in layout.
export const useUser = (): User => {
  const { session } = useSession()
  if (session.status !== 'signed-in') throw new Error('Nobody is signed in')
  return session.user
}

// Sends the person to the sign-in page on 401. Other errors go to onError.
export const useApiErrorHandler = () => {
  const { setSession } = useSession()
  return useCallback(
    (error: ApiError, onError: (error: ApiError) => void) =>
      hasStatus(error, 401)
        ? setSession({ status: 'signed-out', expired: true })
        : onError(error),
    [setSession]
  )
}
