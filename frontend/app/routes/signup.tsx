import type { MetaFunction } from '@remix-run/node'
import { AuthForm } from '~/components/auth-form'

export const meta: MetaFunction = () => [{ title: 'Sign up - Voice mail' }]

export default function Signup() {
  return <AuthForm mode="signup" />
}
