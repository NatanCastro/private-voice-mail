import { describe, expect, it } from 'vitest'
import { safeRedirect, withRedirect } from '~/lib/redirect'

describe('safeRedirect', () => {
  it.each(['/', '/audios', '/audios?page=2#last'])('keeps %s', (path) => {
    expect(safeRedirect(path)).toBe(path)
  })

  it.each([
    null,
    '',
    'audios',
    'https://other.site',
    '//other.site',
    '/\\other.site',
    '/\t/other.site',
    '/.//other.site',
    'javascript:alert(1)',
  ])('sends %j to the home page', (value) => {
    expect(safeRedirect(value)).toBe('/')
  })
})

it('withRedirect keeps the destination in one parameter', () => {
  expect(withRedirect('/login', '/')).toBe('/login')
  const url = new URL(withRedirect('/login', '/audios?a=1&b=2'), 'http://a')
  expect(url.searchParams.get('redirectTo')).toBe('/audios?a=1&b=2')
})
