import { useEffect, useRef, useState } from 'react'
import { Link, Navigate, useSearchParams } from '@remix-run/react'
import { pipe } from 'fp-ts/lib/function'
import { match } from 'fp-ts/lib/Either'
import { isSome, none, some, Option } from 'fp-ts/lib/Option'
import { errorMessage, login, register } from '~/lib/api'
import { useRecording } from '~/lib/recording'
import { safeRedirect, withRedirect } from '~/lib/redirect'
import { useSession } from '~/lib/session'
import { SessionGate } from './session-gate'
import { Button } from './ui/button'
import { Input } from './ui/input'

const PASSWORD_MIN = 10
const PASSWORD_MAX = 128

const pages = {
  login: {
    title: 'Sign in',
    submit: login,
    submitting: 'Signing in...',
    autoComplete: 'current-password',
    errors: {
      400: 'Check the email and the password.',
      401: 'Wrong email or password.',
    },
    otherText: 'No account yet?',
    otherPath: '/signup',
    otherTitle: 'Sign up',
  },
  signup: {
    title: 'Sign up',
    submit: register,
    submitting: 'Creating account...',
    autoComplete: 'new-password',
    errors: {
      400: `Check the email, and use a password with ${PASSWORD_MIN} to ${PASSWORD_MAX} characters.`,
      409: 'There is already an account with this email.',
    },
    otherText: 'Already have an account?',
    otherPath: '/login',
    otherTitle: 'Sign in',
  },
}

type Field = 'email' | 'password' | 'submit'
type FormError = { message: string; field: Field }

const fieldByStatus: Record<number, Field> = {
  400: 'email',
  401: 'password',
  409: 'email',
}

type AuthFormProps = { mode: keyof typeof pages }

export const AuthForm = ({ mode }: AuthFormProps) => {
  const page = pages[mode]
  const isSignup = mode === 'signup'
  const { session, setSession } = useSession()
  const [recording] = useRecording()
  const [searchParams] = useSearchParams()
  const [submitting, setSubmitting] = useState(false)
  const [showPassword, setShowPassword] = useState(false)
  const [error, setError] = useState<Option<FormError>>(none)
  const formRef = useRef<HTMLFormElement>(null)
  const destination = safeRedirect(searchParams.get('redirectTo'))

  // The fields are disabled while submitting, which takes the focus away.
  useEffect(() => {
    if (!isSome(error)) return
    formRef.current
      ?.querySelector<HTMLElement>(`[name="${error.value.field}"]`)
      ?.focus()
  }, [error])

  if (session.status === 'signed-in') {
    return <Navigate to={destination} replace />
  }

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const email = String(data.get('email')).trim()
    const password = String(data.get('password'))
    const length = [...password].length

    if (isSignup && (length < PASSWORD_MIN || length > PASSWORD_MAX)) {
      setError(
        some({
          message: `Use a password with ${PASSWORD_MIN} to ${PASSWORD_MAX} characters.`,
          field: 'password',
        })
      )
      return
    }

    setError(none)
    setSubmitting(true)
    const result = await page.submit({ email, password })()
    setSubmitting(false)
    pipe(
      result,
      match(
        (apiError) =>
          setError(
            some({
              message: errorMessage(apiError, page.errors),
              field:
                (apiError.type === 'status' &&
                  fieldByStatus[apiError.status]) ||
                'submit',
            })
          ),
        (user) => setSession({ status: 'signed-in', user })
      )
    )
  }

  const expired = session.status === 'signed-out' && session.expired
  const hasUnsaved = isSome(recording) && recording.value.save.status === 'idle'

  return (
    <SessionGate>
      <main className="min-h-svh flex flex-col items-center justify-center gap-8 bg-zinc-800 p-4 text-zinc-50">
        <h1 className="text-4xl">{page.title}</h1>

        {expired && (
          <p role="status" className="max-w-sm text-center">
            Your session has ended. Sign in again to continue.
            {hasUnsaved && ' Your unsaved recording was kept.'}
          </p>
        )}

        <form
          ref={formRef}
          method="post"
          onSubmit={handleSubmit}
          className="w-full max-w-sm"
        >
          <fieldset disabled={submitting} className="flex flex-col gap-4">
            <div className="flex flex-col gap-2">
              <label htmlFor="email">Email</label>
              <Input
                id="email"
                name="email"
                type="email"
                autoComplete="email"
                required
              />
            </div>
            <div className="flex flex-col gap-2">
              <label htmlFor="password">Password</label>
              <Input
                id="password"
                name="password"
                type={showPassword ? 'text' : 'password'}
                autoComplete={page.autoComplete}
                aria-describedby={isSignup ? 'password-hint' : undefined}
                required
              />
              {isSignup && (
                <p id="password-hint" className="text-sm text-zinc-300">
                  {PASSWORD_MIN} to {PASSWORD_MAX} characters.
                </p>
              )}
              <label className="flex items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  checked={showPassword}
                  onChange={(event) => setShowPassword(event.target.checked)}
                />
                Show password
              </label>
            </div>
            <Button name="submit" size="lg" className="rounded-2xl">
              {submitting ? page.submitting : page.title}
            </Button>
          </fieldset>
          <p role="alert" className="mt-4 text-center text-red-400">
            {isSome(error) && error.value.message}
          </p>
        </form>

        <p>
          {page.otherText}{' '}
          <Link
            to={withRedirect(page.otherPath, destination)}
            className="underline underline-offset-4"
          >
            {page.otherTitle}
          </Link>
        </p>
      </main>
    </SessionGate>
  )
}
