import React, { useEffect, useState, useRef } from 'react'
import { pipe } from 'fp-ts/lib/function'
import { isSome, none, some, match as opMatch, Option } from 'fp-ts/lib/Option'
import { getOrElse, match as eitherMatch } from 'fp-ts/lib/Either'
import * as TE from 'fp-ts/lib/TaskEither'
import { Button } from './ui/button'

const API_URL = import.meta.env.VITE_API_URL ?? 'http://localhost:8000'

const POLL_INTERVAL_MS = 3000
const POLL_TIMEOUT_MS = 10000

type SaveStatus = 'idle' | 'saving' | 'saved'

// Part of what GET /audio/{id} returns.
type Transcription =
  | { status: 'pending' }
  | { status: 'done'; transcript: string }
  | { status: 'failed'; error: string }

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

const uploadAudio = (file: File): TE.TaskEither<string, string> =>
  pipe(
    TE.tryCatch(
      () => {
        const body = new FormData()
        body.append('audio', file)
        return fetch(`${API_URL}/audio`, { method: 'POST', body })
      },
      () => 'Failed to save the audio. Could not reach the server.'
    ),
    TE.chain((response) =>
      response.ok
        ? TE.tryCatch(
            async () => ((await response.json()) as { id: string }).id,
            () => 'The audio was saved, but the server response is invalid.'
          )
        : TE.left(`Failed to save the audio. Server error ${response.status}.`)
    )
  )

const fetchTranscription = (
  audioId: string
): TE.TaskEither<string, Transcription> =>
  TE.tryCatch(
    async () => {
      const response = await fetch(`${API_URL}/audio/${audioId}`, {
        signal: AbortSignal.timeout(POLL_TIMEOUT_MS),
      })
      if (!response.ok) throw new Error(`Server error ${response.status}`)
      return (await response.json()) as Transcription
    },
    (reason) => String(reason)
  )

const transcriptionText = (transcription: Transcription): string => {
  switch (transcription.status) {
    case 'pending':
      return 'transcribing...'
    case 'done':
      return transcription.transcript.trim() || 'No speech found in the audio.'
    case 'failed':
      return `Failed to transcribe the audio. ${transcription.error}.`
  }
}

export const AudioRecorder: React.FC = () => {
  const [isRecording, setIsRecording] = useState<boolean>(false)
  const [audioURL, setAudioURL] = useState<Option<string>>(none)
  const [mediaRecorder, setMediaRecorder] =
    useState<Option<MediaRecorder>>(none)
  const [audioFile, setAudioFile] = useState<Option<File>>(none)
  const [saveStatus, setSaveStatus] = useState<SaveStatus>('idle')
  const [savedAudioId, setSavedAudioId] = useState<Option<string>>(none)
  const [transcription, setTranscription] = useState<Transcription>({
    status: 'pending',
  })
  const [error, setError] = useState<Option<string>>(none)
  const audioChunksRef = useRef<Blob[]>([])

  useEffect(() => {
    setTranscription({ status: 'pending' })
    if (!isSome(savedAudioId)) return

    let stopped = false
    let timer: ReturnType<typeof setTimeout>

    const poll = async () => {
      const result = await fetchTranscription(savedAudioId.value)()
      if (stopped) return

      // An error may be temporary, so it counts as still pending.
      const current = pipe(
        result,
        getOrElse((): Transcription => ({ status: 'pending' }))
      )
      setTranscription(current)
      if (current.status === 'pending') {
        timer = setTimeout(poll, POLL_INTERVAL_MS)
      }
    }
    poll()

    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [savedAudioId])

  const handleDataAvailable = (event: BlobEvent) => {
    audioChunksRef.current.push(event.data)
  }

  const handleStopRecording = () => {
    // Firefox clears recorder.mimeType on stop, so read it from the data.
    const mimeType = audioChunksRef.current[0]?.type ?? ''
    const file = new File(audioChunksRef.current, recordingFileName(mimeType), {
      type: mimeType,
    })
    const audioUrl = URL.createObjectURL(file)
    setAudioURL(some(audioUrl))
    setAudioFile(some(file))
    setSaveStatus('idle')
    audioChunksRef.current = []
  }

  const startRecording = async () => {
    try {
      setError(none)
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true })
      const recorder = new MediaRecorder(stream)

      recorder.ondataavailable = handleDataAvailable
      recorder.onstop = handleStopRecording

      recorder.start()
      setMediaRecorder(some(recorder))
      setIsRecording(true)
      setSaveStatus('idle')
      setSavedAudioId(none)
    } catch (error) {
      setError(
        some('Failed to access microphone. Please check your permissions.')
      )
    }
  }

  const stopRecording = () => {
    pipe(
      mediaRecorder,
      opMatch(
        () => { },
        (mr) => {
          mr.stop()
          setIsRecording(false)
          setMediaRecorder(none)
        }
      )
    )
  }

  const saveAudio = () => {
    pipe(
      audioFile,
      opMatch(
        () => {},
        async (file) => {
          setError(none)
          setSaveStatus('saving')
          pipe(
            await uploadAudio(file)(),
            eitherMatch(
              (message) => {
                setError(some(message))
                setSaveStatus('idle')
              },
              (id) => {
                setSaveStatus('saved')
                setSavedAudioId(some(id))
              }
            )
          )
        }
      )
    )
  }

  const toggleRecording = () => {
    isRecording ? stopRecording() : startRecording()
  }

  return (
    <div className='w-svw h-svh flex flex-col items-center justify-between p-4 text-white'>
      <h1 className="text-4xl text-zinc-50">Audio Recorder</h1>

      <main className='flex flex-col items-center gap-8'>
        <Button
          onClick={toggleRecording}
          variant={isRecording ? 'destructive' : 'default'}
          size={'lg'}
          className='rounded-2xl'
          disabled={saveStatus === 'saving'}
        >
          {isRecording ? (
            'Stop Recording'
          ) : (
            'Start Recording'
          )}
        </Button>

        {isSome(audioURL) && (
          <div className='flex flex-col gap-8 items-center'>
            {/* eslint-disable-next-line jsx-a11y/media-has-caption -- a recording just made has no captions */}
            <audio controls src={audioURL.value}></audio>
            <div className='flex justify-between gap-4'>
              <Button className='rounded-2xl' size={'lg'} variant={'secondary'}>
                <a
                  href={audioURL.value}
                  download={isSome(audioFile) ? audioFile.value.name : true}
                  className="float-right"
                >
                  Download Recording
                </a>
              </Button>
              <Button
                className="rounded-2xl"
                size={'lg'}
                onClick={saveAudio}
                disabled={isRecording || saveStatus === 'saving'}
              >
                {saveStatus === 'saving' ? 'saving...' : 'save audio'}
              </Button>
            </div>
          </div>
        )}

        {saveStatus === 'saved' && (
          <p role="status" className="text-zinc-50">
            Audio saved.
          </p>
        )}
        {isSome(savedAudioId) && (
          <p
            role="status"
            className={`max-w-prose max-h-60 overflow-y-auto whitespace-pre-wrap break-words ${
              transcription.status === 'failed'
                ? 'text-red-400'
                : 'text-zinc-50'
            }`}
          >
            {transcriptionText(transcription)}
          </p>
        )}
        {isSome(error) && (
          <p role="alert" className="text-red-400">
            {error.value}
          </p>
        )}
      </main>

      <footer className='w-svw px-4 text-justify'>
        Lorem ipsum dolor, sit amet consectetur adipisicing elit. Ipsum blanditiis repellendus et eligendi cumque eos mollitia, consectetur ea labore illo quae. Sequi inventore ullam doloremque? Tenetur numquam quaerat rerum ratione?
        Nam alias rerum deserunt, consectetur architecto dolorum eveniet possimus non dignissimos esse enim vel incidunt odit nulla porro rem delectus culpa saepe similique expedita animi, sed vitae? Dolores, architecto sapiente!
      </footer>
    </div>
  )
}
