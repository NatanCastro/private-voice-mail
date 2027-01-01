import { createContext, useContext, useEffect, useState } from 'react'
import { none, Option } from 'fp-ts/lib/Option'
import * as O from 'fp-ts/lib/Option'
import { useSession } from './session'

export type Recording = {
  file: File
  ownerId: string
  save: { status: 'idle' | 'saving' } | { status: 'saved'; id: string }
}

type RecordingState = [
  Option<Recording>,
  React.Dispatch<React.SetStateAction<Option<Recording>>>,
]

const RecordingContext = createContext<RecordingState | null>(null)

// Keeps the last recording while the person visits other pages, so it is not
// lost when the session ends and they have to sign in again.
export const RecordingProvider = ({
  children,
}: {
  children: React.ReactNode
}) => {
  const { session } = useSession()
  const [recording, setRecording] = useState<Option<Recording>>(none)
  const userId = session.status === 'signed-in' ? session.user.id : null

  // Nobody else may get it.
  useEffect(() => {
    if (userId === null) return
    setRecording(O.filter((current) => current.ownerId === userId))
  }, [userId])

  return (
    <RecordingContext.Provider value={[recording, setRecording]}>
      {children}
    </RecordingContext.Provider>
  )
}

export const useRecording = (): RecordingState => {
  const state = useContext(RecordingContext)
  if (!state) throw new Error('useRecording needs a RecordingProvider')
  return state
}
