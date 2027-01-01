import { useEffect, useRef, useState } from 'react'
import { isLeft } from 'fp-ts/lib/Either'
import { isSome, none, some, Option } from 'fp-ts/lib/Option'
import { Audio, audioFileUrl, errorMessage, fetchAudio } from '~/lib/api'
import { useApiErrorHandler } from '~/lib/session'
import { Transcription } from './transcription'
import { Button } from './ui/button'

const formatDate = (date: string): string =>
  new Date(date).toLocaleString('en', {
    dateStyle: 'medium',
    timeStyle: 'short',
  })

type AudioItemProps = {
  audio: Audio
  onDelete: (id: string) => Promise<Option<string>>
}

export const AudioItem = ({ audio, onDelete }: AudioItemProps) => {
  const handleApiError = useApiErrorHandler()
  const [step, setStep] = useState<'idle' | 'confirming' | 'deleting'>('idle')
  const [error, setError] = useState<Option<string>>(none)
  const deleteRef = useRef<HTMLButtonElement>(null)
  const cancelRef = useRef<HTMLButtonElement>(null)
  const date = formatDate(audio.created_at)

  useEffect(() => {
    if (step === 'confirming') cancelRef.current?.focus()
  }, [step])

  const cancel = () => {
    setStep('idle')
    setError(none)
    // The button only comes back after the next render.
    requestAnimationFrame(() => deleteRef.current?.focus())
  }

  const confirm = async () => {
    setStep('deleting')
    setError(none)
    const failure = await onDelete(audio.id)
    if (isSome(failure)) {
      setError(failure)
      setStep('confirming')
    }
  }

  // The player does not say why it failed, so ask the API.
  const handlePlayerError = async () => {
    const result = await fetchAudio(audio.id)()
    if (isLeft(result)) {
      handleApiError(result.left, (apiError) =>
        setError(
          some(errorMessage(apiError, { 404: 'This audio no longer exists.' }))
        )
      )
    } else {
      setError(some('Could not play this audio.'))
    }
  }

  return (
    <li className="flex flex-col gap-3 rounded-2xl bg-zinc-900 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2 min-h-8">
        <h2 className="font-medium">
          <time dateTime={audio.created_at}>{date}</time>
        </h2>
        {step === 'idle' ? (
          <Button
            ref={deleteRef}
            size="sm"
            variant="secondary"
            aria-label={`Delete audio from ${date}`}
            onClick={() => setStep('confirming')}
          >
            Delete
          </Button>
        ) : (
          <div
            role="group"
            aria-labelledby={`confirm-${audio.id}`}
            className="flex flex-wrap items-center gap-2"
          >
            <span id={`confirm-${audio.id}`} className="text-sm">
              Delete this audio?
            </span>
            <Button
              size="sm"
              variant="destructive"
              onClick={confirm}
              disabled={step === 'deleting'}
            >
              {step === 'deleting' ? 'Deleting...' : 'Yes, delete'}
            </Button>
            <Button
              ref={cancelRef}
              size="sm"
              variant="secondary"
              onClick={cancel}
              onKeyDown={(event) => event.key === 'Escape' && cancel()}
              disabled={step === 'deleting'}
            >
              Cancel
            </Button>
          </div>
        )}
      </div>
      {/* eslint-disable-next-line jsx-a11y/media-has-caption -- the transcript is below */}
      <audio
        controls
        preload="none"
        src={audioFileUrl(audio.id)}
        onError={handlePlayerError}
        className="w-full"
      />
      <Transcription audio={audio} />
      {isSome(error) && (
        <p role="alert" className="text-red-400">
          {error.value}
        </p>
      )}
    </li>
  )
}
