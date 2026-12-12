import { createContext, useContext } from 'react'
import type { Profile } from './types'

// Who is looking at the page: the instance's owner, signed in, or a visitor.
export interface Viewer {
  owner: boolean
  // Signing in without a passkey is allowed (--debug-no-auth).
  noAuth: boolean
  domain: string
  baseURL: string
  profile: Profile
  unread: number
}

export const ViewerContext = createContext<Viewer>({
  owner: false,
  noAuth: false,
  domain: '',
  baseURL: '',
  profile: { domain: '', name: '', summary: '' },
  unread: 0,
})

export function useViewer(): Viewer {
  return useContext(ViewerContext)
}
