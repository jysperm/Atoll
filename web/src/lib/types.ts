// The shapes the instance's API returns. They mirror the Go types in internal/app.

import type { Language } from './languages'

export interface Person {
  domain: string
  name?: string
  avatar?: string
  summary?: string
  profile?: string
}

export interface Profile {
  domain: string
  name: string
  summary: string
  summary_html?: string
  avatar?: string
  moved_to?: string
  moved_from?: string[]
  show_following?: boolean
  show_groups?: boolean
}

// One of the owner's profile details, with who may see it.
export interface Detail {
  field: string
  label?: string
  value: string
  audience?: AudienceKind
  to?: string[]
  audience_group?: string
}

// A detail as the viewer is shown it.
export interface PersonDetail {
  field: string
  label?: string
  value: string
  restricted?: boolean
  verified?: boolean
}

export interface Media {
  id?: string
  url: string
  mime: string
  width?: number
  height?: number
  alt?: string
  // A smaller copy, when the image is large.
  thumbnail?: string
}

// A card for a quoted web page, from what its page says of itself.
export interface LinkPreview {
  url: string
  title: string
  description?: string
  image?: string
  site?: string
}

export interface QuotedPost {
  url: string
  author: Person
  mine: boolean
  type: string
  title?: string
  content: string
  html?: string
  warning?: string
  media?: Media[]
  visibility: 'public' | 'restricted'
  group?: GroupRef
  published_at: string
  deleted?: boolean
  translation?: Translation
}

export interface Quote {
  url: string
  post?: QuotedPost
  preview?: LinkPreview
  error?: string
}

export interface Ref {
  rel: string
  url: string
}

// By the owner's agent, into their first language.
export interface Translation {
  from: string
  title?: string
  content?: string
  html?: string
}

export interface Annotation {
  emphasis?: 'highlight' | 'fold' | ''
  reason?: string
  // The replies an agent chose to show under the post.
  replies?: string[]
  translation?: Translation
}

export interface Reaction {
  emoji: string
  public: boolean
}

export interface Counts {
  replies: number
  reactions?: { emoji: string; count: number }[]
  // Own posts only: reactions nobody else can see.
  private?: number
}

export interface Reactor {
  person: Person
  emoji: string
  private?: boolean
  unconfirmed?: boolean
  unverifiable?: boolean
}

export type AudienceKind = 'public' | 'following' | 'direct' | 'group' | 'self'

export interface Audience {
  kind: AudienceKind
  to?: string[]
  group?: string
}

export interface GroupRef {
  url: string
  name?: string
  // On notifications only.
  icon?: string
  // Only members can reply to what is posted in a group.
  member?: boolean
}

export interface DiscoveredPost extends Post {
  score: number
  match: 'close' | 'related' | 'loose'
}

export interface DiscoveryState {
  enabled: boolean
  // False while the model is being downloaded.
  ready: boolean
  // Of the download, from 0 to 1.
  progress: number
  // Why the last attempt to download failed; it is tried again every minute.
  problem?: string
  instances: number
  // More that take part, but with another version of the index.
  apart?: number
  // The versions of the index this instance takes part in, the newest first.
  networks?: { id: string; model: string; cells: number; trained: string }[]
  own: number
  kept: number
}

export interface PostLocation {
  label?: string
  latitude?: number
  longitude?: number
}

export interface Post {
  url: string
  author: Person
  mine: boolean
  type: string
  // The type is from a later version of Atoll than this instance runs.
  unsupported?: boolean
  title?: string
  // Markdown, and the HTML the instance rendered from it.
  content: string
  html?: string
  media?: Media[]
  quotes?: Quote[]
  refs?: Ref[]
  visibility: 'public' | 'restricted'
  audience?: Audience
  group?: GroupRef
  // Its author marked it as published with the help of AI or automation.
  assisted?: boolean
  assisted_by?: string
  // One of those the protocol defines, or the author's own words.
  warning?: string
  location?: PostLocation
  // Whether its author wants answers from agents. It holds for what follows below it.
  agents?: 'ask' | 'none'
  published_at: string
  modified_at?: string
  deleted?: boolean
  counts?: Counts
  my_reaction?: Reaction
  annotation?: Annotation
  // What the owner told their agent about the post, until it takes that in.
  feedback?: string
  // What lists show around the post.
  reply_to?: Post
  top_replies?: Post[]
  reacted_by?: Reactor[]
}

export interface PostList {
  posts: Post[]
  next?: string
}

export interface Stack {
  id: string
  title: string
  summary?: string
  posts: Post[]
  created_at: string
}

export interface TimelineEntry {
  kind: 'post' | 'stack'
  post?: Post
  stack?: Stack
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
  // The first replies to this reply, and how many more there are.
  replies?: Post[]
  more?: number
}

export interface Chat {
  url: string
  with: Person[]
  posts: Post[]
  earlier?: boolean
  drafts?: AgentDraft[]
}

export interface ChatSummary {
  url: string
  with: Person[]
  last: Post
  posts: number
  unread?: boolean
  draft?: boolean
}

export interface ChatList {
  conversations: ChatSummary[]
  next?: string
}

// An answer by the owner's agent that waits for them.
export interface AgentDraft {
  post: Post
  content: string
  html?: string
  assisted_by?: string
  created_at: string
}

export interface AgentAudience {
  kind: 'nobody' | Exclude<AudienceKind, 'self'>
  to?: string[]
  group?: string
}

export interface AgentSettings {
  // They take care of the timeline and answer others without being told to.
  proactive: boolean
  answers: AgentAudience
  unreviewed: AgentAudience
  note?: string
}

export interface PersonProfile {
  details: PersonDetail[]
  // Their agent answers the owner.
  agent_answers: boolean
  agent_note?: string
}

export interface Topics {
  topics: { summary: string; posts: Post[] }[]
  updated_at?: string
}

export interface Thread {
  post: Post
  private_conversation?: boolean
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
  summary_html?: string
  icon?: string
  visibility: 'public' | 'private'
  join: 'invite' | 'request'
  members_public: boolean
  status?: 'invited' | 'requested' | 'active' | 'left' | 'removed' | ''
  members?: GroupMember[]
  member_count?: number
}

// A group that someone shows they are in: whether its list of members bears
// that out, or cannot be had.
export type ListedGroup = Group & { unconfirmed?: boolean; unverifiable?: boolean }

export type CollectionLayout = 'photos' | 'cards' | 'list' | 'timeline'

export type CollectionOrder = 'manual' | 'newest' | 'oldest'

export interface Collection {
  url: string
  owner: Person
  mine: boolean
  name: string
  summary?: string
  summary_html?: string
  layout: CollectionLayout
  // The owner's own only.
  order?: CollectionOrder
  count: number
  // For a cover: its first pictures, and the titles or opening words of its first posts.
  images?: string[]
  titles?: string[]
  // Whether the post asked about is in it.
  contains?: boolean
}

export interface CollectionPage {
  collection: Collection
  posts: Post[]
  next?: string
}

export interface Connection extends Person {
  summary_html?: string
  atoll: boolean
  self?: boolean
  following: boolean
  silent?: boolean
  follows_you: boolean
  moved_to?: string
  last_error?: string
}

export interface Notification {
  id: number
  kind: string
  actor: Person
  moved_to?: string
  reactors?: Reactor[]
  post?: Post
  // What a reply or mention says about agents, as far as it concerns the owner.
  agents?: 'ask' | 'none'
  target?: Post
  url?: string
  group?: GroupRef
  created_at: string
  read: boolean
}

export interface NotificationList {
  notifications: Notification[]
  unread: number
  next?: string
}

export interface Feedback {
  id: number
  note: string
  post?: Post
  created_at: string
}

// The parts of it used here; the rest is for agents.
export interface CheckIn {
  languages: ReadLanguages
  memory: Memory
  feedback: Feedback[]
  timeline: { new: number; reviewed_until?: string }
}

export interface ReadLanguages {
  languages: Language[]
  // The owner has said so, rather than only chosen the language of the interface.
  confirmed: boolean
}

export interface Memory {
  text: string
  version: number
}

export interface Session {
  owner: boolean
  setup: boolean
  no_auth: boolean
  domain: string
  base_url: string
  profile_path: string
  profile: Profile
  unread?: number
  version?: string
  // The version of a newer release, if there is one.
  update?: string
  managed_by?: string
  agents?: { connected: boolean; proactive: boolean }
}

export interface Credential {
  id: string
  name: string
  created_at: string
  last_used?: string
}

export interface Agent extends Credential {
  // How it connected: with a key copied from Settings, or approved through OAuth.
  via: 'token' | 'oauth'
}

export interface Credentials {
  passkeys: Credential[]
  agents: Agent[]
}

export interface FollowCounts {
  following: number
  followers: number
  show_following: boolean
  groups: number
}

export interface FollowList {
  total: number
  people: (Person & { unconfirmed?: boolean; unverifiable?: boolean })[]
  next?: string
}

export interface PublicProfile extends FollowCounts {
  profile: Profile
  details?: PersonDetail[]
  feed_url: string
  agent_answers: boolean
  agent_note?: string
}

// Visitors are counted only where each person can be counted once.
export interface Reach {
  visitors?: number
  non_followers?: number
  requests: number
}

export interface Interactions {
  replies: number
  quotes: number
  reactions: number
}

export interface InsightDay {
  day: string
  // Absent for days before the instance began to count.
  subscribers?: number
  feed?: Reach
  posts?: Reach
  followers: number
  followers_gained: number
  followers_lost: number
  interactions: Interactions
}

export interface Insights {
  from: string
  to: string
  since: string
  today: string
  time_zone: string
  subscribers?: number
  followers: number
  followers_gained: number
  followers_lost: number
  feed?: Reach
  posts?: Reach
  interactions: Interactions
  days: InsightDay[]
  top_posts: { post: Post; reach: Reach; interactions: Interactions }[]
}

export interface PostInsights {
  reach: Reach
  interactions: Interactions
  days: { day: string; reach: Reach; interactions: Interactions }[]
  today: string
  time_zone: string
}
