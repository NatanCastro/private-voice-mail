import { Audio } from '~/lib/api'
import { cn } from '~/lib/utils'

const transcriptionText = ({
  status,
  transcript,
  error,
}: TranscriptionProps['audio']): string => {
  switch (status) {
    case 'pending':
      return 'transcribing...'
    case 'done':
      return transcript?.trim() || 'No speech found in the audio.'
    case 'failed':
      return `Failed to transcribe the audio.${error ? ` ${error}.` : ''}`
  }
}

type TranscriptionProps = {
  audio: Pick<Audio, 'status' | 'transcript' | 'error'>
  className?: string
}

export const Transcription = ({ audio, className }: TranscriptionProps) => (
  <p
    className={cn(
      'whitespace-pre-wrap break-words',
      audio.status === 'failed' ? 'text-red-400' : 'text-zinc-50',
      className
    )}
  >
    {transcriptionText(audio)}
  </p>
)
