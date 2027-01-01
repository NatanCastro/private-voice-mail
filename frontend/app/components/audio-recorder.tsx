import React, { useEffect, useState, useRef } from 'react'
import { pipe } from 'fp-ts/lib/function'
import { isSome, none, some, match as opMatch, Option } from 'fp-ts/lib/Option'
import * as O from 'fp-ts/lib/Option'
import { match as eitherMatch } from 'fp-ts/lib/Either'
import {
  Audio,
  errorMessage,
  fetchAudio,
  hasStatus,
  uploadAudio,
} from '~/lib/api'
import { Recording, useRecording } from '~/lib/recording'
import { useApiErrorHandler, useUser } from '~/lib/session'
import { usePolling } from '~/lib/use-polling'
import { Transcription } from './transcription'
import { Button } from './ui/button'

const saveErrors = {
  400: 'The server did not accept this audio.',
  413: 'This audio is too large to save. You can still download it.',
  507: 'Your account has no space left. Delete some of your audios and save again. This recording stays here meanwhile.',
}

const pendingAudio: Pick<Audio, 'status' | 'transcript' | 'error'> = {
  status: 'pending',
  transcript: null,
  error: null,
}

const extensionByMimeType: Record<string, string> = {
  'audio/webm': 'webm',
  'audio/ogg': 'ogg',
  'audio/mp4': 'm4a',
  'audio/mpeg': 'mp3',
  'audio/wav': 'wav',
}

// The type may carry parameters, like "audio/webm;codecs=opus".
const recordingFileName = (mimeType: string): string => {
  const baseType = mimeType.split(';')[0].trim().toLowerCase()
  return `recording.${extensionByMimeType[baseType] ?? 'bin'}`
}

const stopTracks = (recorder: MediaRecorder) =>
  recorder.stream.getTracks().forEach((track) => track.stop())

// Stopping the tracks turns the microphone off.
const stopRecorder = (recorder: MediaRecorder) => {
  if (recorder.state !== 'inactive') recorder.stop()
  stopTracks(recorder)
}

export const AudioRecorder: React.FC = () => {
  const user = useUser()
  const handleApiError = useApiErrorHandler()
  const [recording, setRecording] = useRecording()
  const [mediaRecorder, setMediaRecorder] =
    useState<Option<MediaRecorder>>(none)
  const [audioURL, setAudioURL] = useState<Option<string>>(none)
  const [transcription, setTranscription] = useState(pendingAudio)
  const [error, setError] = useState<Option<string>>(none)
  const mounted = useRef(false)

  const isRecording = isSome(mediaRecorder)
  const file = isSome(recording) ? recording.value.file : null
  const save: Recording['save'] = isSome(recording)
    ? recording.value.save
    : { status: 'idle' }
  const savedId = save.status === 'saved' ? save.id : null

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  // Leaving the page ends the recording, and what was recorded is kept.
  useEffect(
    () => () => {
      if (isSome(mediaRecorder)) stopRecorder(mediaRecorder.value)
    },
    [mediaRecorder]
  )

  useEffect(() => {
    if (!file) return
    const url = URL.createObjectURL(file)
    setAudioURL(some(url))
    return () => {
      setAudioURL(none)
      URL.revokeObjectURL(url)
    }
  }, [file])

  useEffect(() => setTranscription(pendingAudio), [savedId])

  usePolling(
    async () => {
      if (savedId === null) return
      pipe(
        await fetchAudio(savedId)(),
        eitherMatch(
          (apiError) =>
            handleApiError(apiError, () => {
              // Other errors may be temporary, so it counts as still pending.
              if (hasStatus(apiError, 404)) {
                setTranscription({
                  status: 'failed',
                  transcript: null,
                  error: 'The audio was deleted',
                })
              }
            }),
          setTranscription
        )
      )
    },
    savedId !== null && !isRecording && transcription.status === 'pending'
  )

  const startRecording = async () => {
    try {
      setError(none)
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true })
      const recorder = new MediaRecorder(stream)
      if (!mounted.current) {
        stopTracks(recorder)
        return
      }
      const chunks: Blob[] = []

      recorder.ondataavailable = (event) => chunks.push(event.data)
      recorder.onstop = () => {
        // Firefox clears recorder.mimeType on stop, so read it from the data.
        const mimeType = chunks[0]?.type ?? ''
        const file = new File(chunks, recordingFileName(mimeType), {
          type: mimeType,
        })
        setRecording(
          some({ file, ownerId: user.id, save: { status: 'idle' } })
        )
      }

      recorder.start()
      setMediaRecorder(some(recorder))
    } catch (error) {
      setError(
        some('Failed to access microphone. Please check your permissions.')
      )
    }
  }

  const saveAudio = async ({ file }: Recording) => {
    // The person may leave the page or record again during the upload.
    const setSave = (save: Recording['save']) =>
      setRecording(
        O.map((current) =>
          current.file === file ? { ...current, save } : current
        )
      )

    setError(none)
    setSave({ status: 'saving' })
    pipe(
      await uploadAudio(file)(),
      eitherMatch(
        (apiError) => {
          setSave({ status: 'idle' })
          handleApiError(apiError, () =>
            setError(
              some(
                apiError.type === 'invalid-response'
                  ? 'The audio was saved, but the server response is invalid.'
                  : `Failed to save the audio. ${errorMessage(apiError, saveErrors)}`
              )
            )
          )
        },
        ({ id }) => setSave({ status: 'saved', id })
      )
    )
  }

  const toggleRecording = () =>
    pipe(
      mediaRecorder,
      opMatch(
        () => {
          startRecording()
        },
        // The effect above stops the recorder.
        () => setMediaRecorder(none)
      )
    )

  return (
    <div className='w-full grow flex flex-col items-center justify-between gap-8 p-4 text-white'>
      <h1 className="text-4xl text-zinc-50">Audio Recorder</h1>

      <main className='flex flex-col items-center gap-8'>
        <Button
          onClick={toggleRecording}
          variant={isRecording ? 'destructive' : 'default'}
          size={'lg'}
          className='rounded-2xl'
          disabled={save.status === 'saving'}
        >
          {isRecording ? (
            'Stop Recording'
          ) : (
            'Start Recording'
          )}
        </Button>

        {isSome(recording) && isSome(audioURL) && (
          <div className='flex flex-col gap-8 items-center'>
            {/* eslint-disable-next-line jsx-a11y/media-has-caption -- a recording just made has no captions */}
            <audio controls src={audioURL.value}></audio>
            <div className='flex flex-wrap justify-center gap-4'>
              <Button asChild className='rounded-2xl' size={'lg'} variant={'secondary'}>
                <a
                  href={audioURL.value}
                  download={recording.value.file.name}
                >
                  Download Recording
                </a>
              </Button>
              <Button
                className="rounded-2xl"
                size={'lg'}
                onClick={() => saveAudio(recording.value)}
                disabled={isRecording || save.status !== 'idle'}
              >
                {save.status === 'saving' ? 'saving...' : 'save audio'}
              </Button>
            </div>
          </div>
        )}

        <div role="status" className="flex flex-col items-center gap-8 empty:hidden">
          {savedId !== null && (
            <>
              <p className="text-zinc-50">Audio saved.</p>
              <Transcription
                audio={transcription}
                className="max-w-prose max-h-60 overflow-y-auto"
              />
            </>
          )}
        </div>
        {isSome(error) && (
          <p role="alert" className="max-w-prose text-center text-red-400">
            {error.value}
          </p>
        )}
      </main>

      <footer className='w-full text-justify'>
        Lorem ipsum dolor, sit amet consectetur adipisicing elit. Ipsum blanditiis repellendus et eligendi cumque eos mollitia, consectetur ea labore illo quae. Sequi inventore ullam doloremque? Tenetur numquam quaerat rerum ratione?
        Nam alias rerum deserunt, consectetur architecto dolorum eveniet possimus non dignissimos esse enim vel incidunt odit nulla porro rem delectus culpa saepe similique expedita animi, sed vitae? Dolores, architecto sapiente!
      </footer>
    </div>
  )
}
