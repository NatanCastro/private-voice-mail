import type { MetaFunction } from '@remix-run/node'
import { AuthForm } from '~/components/auth-form'

export const meta: MetaFunction = () => [{ title: 'Sign in - Voice mail' }]

export default function Login() {
  return <AuthForm mode="login" />
}
