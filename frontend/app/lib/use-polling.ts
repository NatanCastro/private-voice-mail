import { useEffect, useRef } from 'react'

const INTERVAL_MS = 5000

// Calls poll again and again while active, except when the tab is hidden.
export const usePolling = (poll: () => Promise<void>, active: boolean) => {
  const latestPoll = useRef(poll)
  useEffect(() => {
    latestPoll.current = poll
  })

  useEffect(() => {
    if (!active) return

    let timer: ReturnType<typeof setTimeout>
    let stopped = false
    let running = false

    const schedule = () => {
      clearTimeout(timer)
      if (!stopped && !document.hidden) timer = setTimeout(tick, INTERVAL_MS)
    }
    const tick = async () => {
      running = true
      await latestPoll.current()
      running = false
      schedule()
    }
    const handleVisibility = () => {
      clearTimeout(timer)
      if (!document.hidden && !running) tick()
    }

    schedule()
    document.addEventListener('visibilitychange', handleVisibility)
    return () => {
      stopped = true
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', handleVisibility)
    }
  }, [active])
}
