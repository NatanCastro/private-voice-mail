const BASE = 'http://internal.invalid'

// Where to go after signing in. The value comes from the URL, so anything that
// could lead to another site becomes the home page.
export const safeRedirect = (value: string | null): string => {
  if (!value?.startsWith('/')) return '/'
  try {
    // The browser's own parser, because it ignores tabs and reads \ as /.
    const url = new URL(value, BASE)
    // "/.//other.site" stays on this origin but its path is "//other.site".
    return url.origin === BASE && !url.pathname.startsWith('//')
      ? url.pathname + url.search + url.hash
      : '/'
  } catch {
    return '/'
  }
}

export const withRedirect = (page: string, destination: string): string =>
  destination === '/'
    ? page
    : `${page}?redirectTo=${encodeURIComponent(destination)}`
