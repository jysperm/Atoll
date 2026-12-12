// The shapes the instance's API returns. They mirror the Go types in internal/app.

export interface Person {
  domain: string
  name?: string
  avatar?: string
  summary?: string
}

export interface Profile {
  domain: string
  name: string
  summary: string
  avatar?: string
}

export interface Media {
  id?: string
  url: string
  mime: string
  width?: number
  height?: number
  alt?: string
}

export interface Ref {
  rel: string
  url: string
}

export interface Annotation {
  emphasis?: 'highlight' | 'fold' | ''
  tags?: string[]
  reason?: string
}

export type AudienceKind = 'public' | 'following' | 'direct' | 'group'

export interface Audience {
  kind: AudienceKind
  to?: string[]
  group?: string
}

export interface GroupRef {
  url: string
  name?: string
}

export interface Post {
  id: string
  url: string
  author: Person
  mine: boolean
  type: string
  title?: string
  html?: string
  text: string
  source?: string
  media?: Media[]
  refs?: Ref[]
  visibility: 'public' | 'restricted'
  audience?: Audience
  group?: GroupRef
  published_at: string
  modified_at?: string
  deleted?: boolean
  counts?: { replies: number; likes: number; reposts: number }
  liked?: boolean
  reposted?: boolean
  annotation?: Annotation
}

export interface PostList {
  posts: Post[]
  next?: string
}

export interface Card {
  id: string
  style: 'stack' | 'duplicates' | 'digest'
  title?: string
  summary?: string
  posts: Post[]
  created_at: string
}

export interface TimelineEntry {
  kind: 'post' | 'card'
  post?: Post
  card?: Card
}

export interface Timeline {
  entries: TimelineEntry[]
  next?: string
}

export interface ThreadReply {
  rel: string
  post?: Post
  url?: string
  title?: string
  mention_id?: number
  status?: 'visible' | 'hidden' | 'pending'
  outside?: boolean
}

export interface Thread {
  post: Post
  ancestors?: Post[]
  replies: ThreadReply[]
}

export interface GroupMember extends Person {
  status: 'active' | 'invited' | 'requested'
}

export interface Group {
  url: string
  owner: Person
  mine: boolean
  name: string
  summary?: string
  icon?: string
  visibility: 'public' | 'private'
  join: 'invite' | 'request'
  members_public: boolean
  status?: 'invited' | 'requested' | 'active' | 'left' | 'removed' | ''
  members?: GroupMember[]
}

export interface Connection extends Person {
  atoll: boolean
  self?: boolean
  following: boolean
  silent?: boolean
  follows_you: boolean
  last_error?: string
}

export interface Notification {
  id: number
  kind: string
  actor: Person
  post?: Post
  target?: Post
  url?: string
  group?: GroupRef
  created_at: string
  read: boolean
}

export interface NotificationList {
  notifications: Notification[]
  unread: number
  next?: number
}

export interface Feedback {
  id: number
  kind: 'more' | 'less'
  note?: string
  post?: Post
  created_at: string
}

export interface CurationState {
  instructions: string
  feedback: Feedback[]
  reviewed_until?: string
  unreviewed: number
}

export interface Session {
  owner: boolean
  setup: boolean
  dev: boolean
  domain: string
  base_url: string
  profile: Profile
  unread?: number
}

export interface Credential {
  id: string
  name: string
  kind?: string
  created_at: string
  last_used?: string
}

export interface Credentials {
  passkeys: Credential[]
  tokens: Credential[]
  mcp_url: string
}

export interface PublicProfile {
  profile: Profile
  following: number
  followers: number
  feed_url: string
}
