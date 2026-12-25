import { createContext, useContext } from 'react'
import type { Profile } from './types'

// Who is looking at the page: the instance's owner, signed in, or a visitor.
export interface Viewer {
  owner: boolean
  // Signing in without a passkey is allowed (--debug-no-auth).
  noAuth: boolean
  // No passkey has been registered yet, so the owner cannot sign in until
  // they set one up with a link from the server.
  setup: boolean
  domain: string
  baseURL: string
  profilePath: string
  profile: Profile
  unread: number
  version?: string
  // The version of a newer release, if there is one.
  update?: string
  // What updates this copy of Atoll, such as apt or docker, or hosted when
  // someone else runs it for the owner; none when the owner does it by hand.
  managedBy?: string
}

// Each release says what changed in it.
export const releasesURL = 'https://github.com/jysperm/Atoll/releases'

export const ViewerContext = createContext<Viewer>({
  owner: false,
  noAuth: false,
  setup: false,
  domain: '',
  baseURL: '',
  profilePath: '/',
  profile: { domain: '', name: '', summary: '' },
  unread: 0,
})

export function useViewer(): Viewer {
  return useContext(ViewerContext)
}
