import { errorMessage } from '~/lib/api'
import { useSession } from '~/lib/session'
import { Button } from './ui/button'

// Shows the page only once it is known whether the person is signed in.
export const SessionGate = ({ children }: { children: React.ReactNode }) => {
  const { session, retry } = useSession()

  if (session.status === 'loading' || session.status === 'unknown') {
    return (
      <main className="min-h-svh flex flex-col items-center justify-center gap-4 bg-zinc-800 p-4 text-center text-zinc-50">
        {session.status === 'loading' ? (
          <p role="status">Loading...</p>
        ) : (
          <>
            <p role="alert">{errorMessage(session.error)}</p>
            <Button variant="secondary" onClick={retry}>
              Try again
            </Button>
          </>
        )}
      </main>
    )
  }
  return <>{children}</>
}
