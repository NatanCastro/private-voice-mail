import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from '@remix-run/react'
import { pipe } from 'fp-ts/lib/function'
import * as A from 'fp-ts/lib/Array'
import { match } from 'fp-ts/lib/Either'
import { isSome, none, some, Option } from 'fp-ts/lib/Option'
import * as TE from 'fp-ts/lib/TaskEither'
import {
  Audio,
  AudioPage,
  deleteAudio,
  errorMessage,
  fetchAudioPage,
  hasStatus,
} from '~/lib/api'
import { useApiErrorHandler } from '~/lib/session'
import { usePolling } from '~/lib/use-polling'
import { AudioItem } from './audio-item'
import { Button } from './ui/button'

// Audios saved or deleted meanwhile move the others between pages, so all the
// pages on the screen are always read together.
const fetchPages = (count: number) =>
  pipe(
    A.makeBy(count, (index) => fetchAudioPage(index + 1)),
    TE.sequenceArray,
    TE.map(
      (pages): AudioPage => ({
        audios: pipe(
          pages.flatMap((page) => page.audios),
          A.uniq<Audio>({ equals: (a, b) => a.id === b.id })
        ),
        has_more: pages[pages.length - 1].has_more,
      })
    )
  )

export const AudioList = () => {
  const handleApiError = useApiErrorHandler()
  const [list, setList] = useState<Option<AudioPage>>(none)
  const [pageCount, setPageCount] = useState(1)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<Option<string>>(none)
  const [notice, setNotice] = useState('')
  const headingRef = useRef<HTMLHeadingElement>(null)
  const itemsRef = useRef<HTMLUListElement>(null)
  const deletedIndex = useRef<number | null>(null)
  const lastLoad = useRef(0)

  const load = useCallback(
    async (count: number, background = false) => {
      lastLoad.current += 1
      const thisLoad = lastLoad.current
      if (!background) {
        setLoading(true)
        setError(none)
      }

      const result = await fetchPages(count)()
      if (lastLoad.current !== thisLoad) return

      setLoading(false)
      pipe(
        result,
        match(
          (apiError) =>
            handleApiError(apiError, () => {
              // In the background, the next try may work.
              if (!background) setError(some(errorMessage(apiError)))
            }),
          (loaded) => {
            setList(some(loaded))
            setPageCount(count)
            setError(none)
          }
        )
      )
    },
    [handleApiError]
  )

  useEffect(() => {
    load(1)
    return () => {
      lastLoad.current += 1
    }
  }, [load])

  // The focused button went away with the deleted audio, so go to the audio
  // that took its place.
  useEffect(() => {
    if (deletedIndex.current === null) return
    const items = itemsRef.current?.children
    const next = items?.[Math.min(deletedIndex.current, items.length - 1)]
    const target = next?.querySelector('button') ?? headingRef.current
    target?.focus()
    deletedIndex.current = null
  }, [list])

  const audios = isSome(list) ? list.value.audios : []
  const hasMore = isSome(list) && list.value.has_more

  usePolling(
    () => load(pageCount, true),
    !loading && audios.some((audio) => audio.status === 'pending')
  )

  // Returns the message to show if it fails.
  const handleDelete = async (id: string): Promise<Option<string>> => {
    setNotice('')
    const result = await deleteAudio(id)()
    const removed = () => {
      setList((current) =>
        isSome(current)
          ? some({
              ...current.value,
              audios: current.value.audios.filter((audio) => audio.id !== id),
            })
          : current
      )
      setNotice('Audio deleted.')
      deletedIndex.current = audios.findIndex((audio) => audio.id === id)
      load(pageCount, true)
      return none
    }
    return pipe(
      result,
      match((apiError): Option<string> => {
        if (hasStatus(apiError, 404)) return removed()
        handleApiError(apiError, () => {})
        return some(errorMessage(apiError))
      }, removed)
    )
  }

  return (
    <main className="w-full max-w-2xl mx-auto flex flex-col gap-6 p-4">
      <h1
        ref={headingRef}
        tabIndex={-1}
        className="text-4xl text-center focus:outline-none"
      >
        My Audios
      </h1>

      <p role="status" className="text-center empty:hidden">
        {loading && !isSome(list) ? 'Loading...' : notice}
      </p>

      {isSome(list) && audios.length === 0 && (
        <p className="text-center">
          No audios yet.{' '}
          <Link to="/" className="underline underline-offset-4">
            Record one
          </Link>
        </p>
      )}

      {audios.length > 0 && (
        <ul ref={itemsRef} className="flex flex-col gap-4">
          {audios.map((audio) => (
            <AudioItem key={audio.id} audio={audio} onDelete={handleDelete} />
          ))}
        </ul>
      )}

      {isSome(error) && (
        <p role="alert" className="text-center text-red-400">
          {error.value}
        </p>
      )}
      {!isSome(list) && isSome(error) && (
        <Button
          variant="secondary"
          className="self-center"
          onClick={() => load(1)}
        >
          Try again
        </Button>
      )}
      {hasMore && (
        <Button
          variant="secondary"
          className="self-center"
          onClick={() => load(pageCount + 1)}
          disabled={loading}
        >
          {loading ? 'Loading...' : 'Load more'}
        </Button>
      )}
    </main>
  )
}
