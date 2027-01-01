import { useState } from 'react'
import { NavLink } from '@remix-run/react'
import { pipe } from 'fp-ts/lib/function'
import { match } from 'fp-ts/lib/Either'
import { isSome, none, some, Option } from 'fp-ts/lib/Option'
import { errorMessage, hasStatus, logout, User } from '~/lib/api'
import { useSession } from '~/lib/session'
import { Button } from './ui/button'

const navLinkClass = ({ isActive }: { isActive: boolean }) =>
  `underline-offset-4 hover:underline ${isActive ? 'underline' : ''}`

export const AppHeader = ({ user }: { user: User }) => {
  const { setSession } = useSession()
  const [signingOut, setSigningOut] = useState(false)
  const [error, setError] = useState<Option<string>>(none)

  const signOut = async () => {
    setSigningOut(true)
    setError(none)
    const result = await logout()
    setSigningOut(false)
    const signedOut = () => setSession({ status: 'signed-out', expired: false })
    pipe(
      result,
      match(
        (apiError) =>
          hasStatus(apiError, 401)
            ? signedOut()
            : setError(
                some(`You are still signed in. ${errorMessage(apiError)}`)
              ),
        signedOut
      )
    )
  }

  return (
    <header className="bg-zinc-900 p-4">
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <nav aria-label="Main" className="flex gap-6">
          <NavLink to="/" end className={navLinkClass}>
            Recorder
          </NavLink>
          <NavLink to="/audios" className={navLinkClass}>
            My audios
          </NavLink>
        </nav>
        <div className="flex min-w-0 items-center gap-4">
          <span className="truncate text-sm text-zinc-300" title={user.email}>
            <span className="sr-only">Signed in as </span>
            {user.email}
          </span>
          <Button
            size="sm"
            variant="secondary"
            onClick={signOut}
            disabled={signingOut}
          >
            {signingOut ? 'Signing out...' : 'Sign out'}
          </Button>
        </div>
      </div>
      {isSome(error) && (
        <p role="alert" className="mt-3 text-red-400">
          {error.value}
        </p>
      )}
    </header>
  )
}
