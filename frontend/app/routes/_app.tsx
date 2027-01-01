import { Navigate, Outlet, useLocation } from '@remix-run/react'
import { AppHeader } from '~/components/app-header'
import { SessionGate } from '~/components/session-gate'
import { withRedirect } from '~/lib/redirect'
import { useSession } from '~/lib/session'

// Every page inside this layout is only for people who are signed in.
export default function AppLayout() {
  const { session } = useSession()
  const { pathname, search } = useLocation()

  if (session.status === 'signed-out') {
    return <Navigate to={withRedirect('/login', pathname + search)} replace />
  }
  return (
    <SessionGate>
      {session.status === 'signed-in' && (
        // The key starts the page again if another person signs in.
        <div
          key={session.user.id}
          className="min-h-svh flex flex-col gap-8 bg-zinc-800 text-zinc-50"
        >
          <AppHeader user={session.user} />
          <Outlet />
        </div>
      )}
    </SessionGate>
  )
}
