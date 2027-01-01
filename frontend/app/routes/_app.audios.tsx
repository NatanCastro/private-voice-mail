import type { MetaFunction } from '@remix-run/node'
import { AudioList } from '~/components/audio-list'

export const meta: MetaFunction = () => [{ title: 'My audios - Voice mail' }]

export default function Audios() {
  return <AudioList />
}
