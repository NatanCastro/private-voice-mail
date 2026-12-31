import React, { useState, useRef } from 'react'
import { pipe } from 'fp-ts/lib/function'
import { isSome, none, some, match as opMatch, Option } from 'fp-ts/lib/Option'
import { match as eitherMatch } from 'fp-ts/lib/Either'
import * as TE from 'fp-ts/lib/TaskEither'
import { Button } from './ui/button'

const API_URL = import.meta.env.VITE_API_URL ?? 'http://localhost:8000'

type SaveStatus = 'idle' | 'saving' | 'saved'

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

const uploadAudio = (file: File): TE.TaskEither<string, void> =>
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
        ? TE.right(undefined)
        : TE.left(`Failed to save the audio. Server error ${response.status}.`)
    )
  )

export const AudioRecorder: React.FC = () => {
  const [isRecording, setIsRecording] = useState<boolean>(false)
  const [audioURL, setAudioURL] = useState<Option<string>>(none)
  const [mediaRecorder, setMediaRecorder] =
    useState<Option<MediaRecorder>>(none)
  const [audioFile, setAudioFile] = useState<Option<File>>(none)
  const [saveStatus, setSaveStatus] = useState<SaveStatus>('idle')
  const [error, setError] = useState<Option<string>>(none)
  const audioChunksRef = useRef<Blob[]>([])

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
              () => setSaveStatus('saved')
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
