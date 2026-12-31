# Atoll Client API

This document describes the API between an instance and its clients, such as the web interface. How instances talk to each other is in `PROTOCOL.md`.

It lists every operation and field, with short explanations. For the finer points, see `internal/api/ops.go`, where the operations are defined.

## Overview

Nearly everything is an **operation**, called by name with a JSON object:

```
POST https://alice.example/api/post_create
Authorization: Bearer atoll_…
Content-Type: application/json

{ "content": "Hello from the reef" }
```

The answer is `200` with the result as JSON. An operation without input takes an empty body.

The same operations are offered to agents as MCP tools at `/mcp`, with the same names and input. The results differ in one way: over HTTP, posts and summaries also carry the HTML rendered from their Markdown.

Only signing in, managing credentials, uploading files and push have endpoints of their own.

### Conventions

- Posts and groups are identified by their full `url`, such as `https://alice.example/posts/q7w2k9x4m1bz` and `https://alice.example/groups/reef-divers`, and people by their `domain`. An `id` is for things that exist on this instance only, such as uploaded files, stacks and notifications.
- Times are RFC 3339, in UTC.
- In updates, a field left out stays as it is. A list that is given replaces the old one.
- Empty fields are usually left out of results. Clients should ignore fields they do not know.
- Lists are newest first and paged: pass the `next` of one page as `before` to get the following one. The last page has no `next`. `limit` is 30 by default and at most 100.

### Errors

An error has a matching status and a message that can be shown to the user:

```json
{ "error": "the group name must be between 1 and 100 characters" }
```

| Status | Meaning |
|---|---|
| 400 | The input is not valid |
| 401 | Not signed in |
| 403 | Not allowed |
| 404 | Does not exist, or may not be seen |
| 413 | The request is too large |
| 429 | Too many requests; wait for `Retry-After` seconds |
| 502 | Another instance could not be reached or did not answer properly |

## Signing In

An instance has one user, its owner. A request acts as the owner when it carries either of these:

- **A session cookie**, for browsers. It is set by signing in with a passkey and ends when it has not been used for 90 days: `GET /api/session` renews it. Cross-site requests are refused.
- **An access token**, for every other client, as `Authorization: Bearer {token}`. It can do everything the owner can. The owner creates one in Settings, valid until its agent is disconnected; or a client obtains one through OAuth, see below.

`GET /api/session` needs no sign-in. Clients call it first, to learn whose instance this is and whether they are signed in:

```json
{
  "owner": true,
  "setup": false,
  "no_auth": false,
  "domain": "alice.example",
  "base_url": "https://alice.example",
  "profile_path": "/",
  "profile": { "domain": "alice.example", "name": "Alice", "summary": "Climber, cook." },
  "unread": 3,
  "version": "0.1.0",
  "update": "0.2.0",
  "managed_by": "apt",
  "agents": { "connected": true, "proactive": true }
}
```

- `owner`: the request is signed in. Only then are the following present: `unread`, the number of unread notifications, `version`, that of the Atoll the instance runs, `update`, the version of a newer release if there is one, and `managed_by`, what updates this copy of Atoll: `apt`, `dnf` or `docker`, from `ATOLL_MANAGED_BY`, which the packages and the image set; absent when the owner updates it by hand; and `agents`: whether any is `connected`, and `proactive` as in `AgentSettings`.
- `profile_path`: where the owner's public profile page is served, `/` by default or another path such as `/profile` when configured on the command line.
- `profile`: a `Profile`, see below.
- `no_auth`: a test instance that lets anyone sign in with `POST /api/auth/debug-login`.
- `setup`: no passkey has been registered yet, so the instance is waiting for its owner to open the setup link.

| Endpoint | |
|---|---|
| `POST /api/auth/login/begin`, `…/finish` | Sign in with a passkey |
| `POST /api/auth/register/begin`, `…/finish` | Add a passkey, as the owner or with the `token` of a setup link |
| `POST /api/auth/logout` | End the session |
| `GET /api/auth/credentials` | `passkeys` and `agents`, each with `id`, `name`, `created_at` and `last_used?`; agents also with `via`, `token` or `oauth` |
| `POST /api/auth/tokens` | Connect an agent with an access token that does not expire, given a `name?`. Returns `token`, shown only this once, `name`, `mcp_url` and `api_url` |
| `DELETE /api/auth/agents/{id}`, `DELETE /api/auth/passkeys/{id}` | Remove one; a removed agent's tokens stop working |

The passkey endpoints follow WebAuthn. `begin` returns `options` for the authenticator and a `ceremony` id; `finish` takes the authenticator's response as its body and the id as `?ceremony=`. Both steps of adding a passkey also take the setup link's `token` in the query, and the last one a `label` for the passkey and, during setup, the owner's `name` and the `language` of the interface. See `web/src/lib/webauthn.ts`.

### OAuth

MCP clients that take only an address get a token through OAuth 2.1, as the MCP authorization spec describes. The instance is its own authorization server. There are no scopes: an approved client can do everything the owner can.

| Endpoint | |
|---|---|
| `GET /.well-known/oauth-protected-resource/mcp` | Resource metadata (RFC 9728), also at `/.well-known/oauth-protected-resource`. A request to `/mcp` without a valid token is answered `401` with its address in `WWW-Authenticate` |
| `GET /.well-known/oauth-authorization-server` | Authorization server metadata (RFC 8414) |
| `POST /oauth/register` | Dynamic client registration (RFC 7591). Clients are public unless they ask for `client_secret_post` or `client_secret_basic` |
| `GET /oauth/authorize` | The consent page, where the owner signs in and approves or denies |
| `POST /oauth/token` | `authorization_code` and `refresh_token` grants |

- A client can also identify itself with a client ID metadata document: an https URL as its `client_id`, which the instance reads.
- PKCE with `S256` is required. `resource`, if given, must be the instance's `/mcp`. The answer to the client carries `iss` (RFC 9207).
- Access tokens last 30 days, refresh tokens 180 days. A refresh token works once, and using it replaces the access token too.
- Each approval is a separate agent in Settings.
- The consent page uses `GET /api/oauth/request?{query}`, which checks the request and returns `name`, `redirect` (the host the browser goes back to), `local?` and `described_at?`, and `POST /api/oauth/authorize` with `query` and `approve`, which returns the `redirect` to send the browser to.

## Objects

These are the shapes operations return, in TypeScript notation. A `?` marks a field that is left out when it does not apply or is empty.

### Post

Everything people publish is a post: notes, articles, photos, replies.

```ts
interface Post {
  url: string
  author: Person
  mine: boolean           // written by the owner
  type: string            // note or article (has a title); one that starts with x-
                          // is somebody's own and is shown like a note
  unsupported?: boolean   // the type is from a later version of Atoll: show the post
                          // like a note, with a hint that updating helps
  title?: string
  content: string         // Markdown
  html?: string           // rendered from content and sanitized by the owner's instance
  media?: Media[]
  quotes?: Quote[]        // what the post quotes, in order: an Atoll post, a page card,
                          // or only the URL; visitors see only public quoted posts
  refs?: { rel: 'reply' | 'quote' | 'mention', url: string }[]
  visibility: 'public' | 'restricted'
  audience?: Audience     // who exactly can see it; the owner's own posts only
  group?: { url: string, name?: string, member?: boolean }   // the group it is posted in, and whether
                          // the owner is a member; only members can reply
  assisted?: boolean      // its author marked it as published with the help of AI or automation
  assisted_by?: string    // what helped, as the author named it
  warning?: string        // spoiler, nudity, violence, sensitive or the author's own words: show this
                          // instead of the content until the reader asks for it
  location?: { label?: string, latitude?: number, longitude?: number }  // at least a label or both coordinates
  agents?: 'ask' | 'none' // whether its author wants answers from agents. See "Agents" in PROTOCOL.md
  published_at: string
  modified_at?: string
  deleted?: boolean       // the post is gone and its content empty
  counts?: Counts
  my_reaction?: { emoji: string, public: boolean }
  annotation?: Annotation
  agent_note?: string     // what the owner's agents noted for themselves; not shown to the owner
  feedback?: string       // what the owner told their agent about it, not yet taken in

  // In lists, what is shown around the post:
  reply_to?: Post         // what it replies to
  top_replies?: Post[]    // a few replies to show under it
  reacted_by?: Reactor[]  // people whose public reaction brought it to the timeline
}

interface Audience {
  kind: 'public' | 'following' | 'direct' | 'group' | 'self'   // self: nobody but the owner
  to?: string[]           // domains, for direct
  group?: string          // the group's URL, for group
}

interface Counts {
  replies: number
  reactions?: { emoji: string, count: number }[]   // public reactions only
  private?: number        // own posts: further reactions only the owner can see
}

interface Reactor {
  person: Person
  emoji: string
  private?: boolean       // only the owner can see this reaction
  unconfirmed?: boolean   // verification failed: the person's own instance does not have it
  unverifiable?: boolean  // their instance could not be reached
}

// What the owner's agent made of a post. Only the owner gets this.
interface Annotation {
  emphasis?: 'highlight' | 'fold'
  reason?: string
  replies?: string[]      // URLs of the replies it chose to show under the post
  translation?: Translation
}

// Into the owner's first language. The post itself has the original.
interface Translation {
  from: string            // language tag
  title?: string
  content?: string        // left out over MCP, like html
  html?: string
}

interface Media {
  id?: string             // the owner's own files only
  url: string
  mime: string
  width?: number
  height?: number
  alt?: string
  thumbnail?: string      // a smaller copy, about 1200 pixels, when the image is larger
}

interface Quote {
  url: string
  post?: QuotedPost       // when the URL is an Atoll post this instance holds (public only for visitors)
  preview?: { url: string, title: string, description?: string, image?: string, site?: string }
                          // when the URL is a web page that gave preview metadata; image stays on its site
  error?: string          // quote_preview only: why no card could be loaded, such as "404 Not Found"
}

interface QuotedPost {
  url: string
  author: Person
  mine: boolean
  type: string
  title?: string
  content: string
  html?: string
  warning?: string        // as in Post
  media?: Media[]
  visibility: 'public' | 'restricted'
  group?: { url: string, name?: string, member?: boolean }
  published_at: string
  deleted?: boolean
  translation?: Translation // owner only
}
```

### Timeline and Conversation

```ts
interface PostList {
  posts: Post[]
  next?: string
}

interface Timeline {
  entries: ({ kind: 'post', post: Post } | { kind: 'stack', stack: Stack })[]
  next?: string
}

// Posts an agent gathered under a title. The first is shown, the others are
// folded under it.
interface Stack {
  id: string
  title: string
  summary?: string
  posts: Post[]
  created_at: string
}

interface Thread {
  post: Post
  ancestors?: Post[]      // what it replies to, outermost first
  replies: ThreadReply[]
  private_conversation?: boolean   // it belongs to one
}

interface ThreadReply {
  rel: 'reply' | 'quote' | 'mention'
  post?: Post             // absent when it could not be loaded or is not from Atoll
  url?: string            // given instead of post
  title?: string
  outside?: boolean       // comes from a page outside Atoll
  replies?: Post[]        // the first replies to this reply
  more?: number           // how many further ones; post_get on this reply returns them
  mention_id?: number     // own posts: for mention_moderate
  status?: 'visible' | 'hidden' | 'pending'   // own posts
}

// The whole conversation that a post belongs to.
interface Conversation {
  url: string             // its first post
  with: Person[]          // the others in it
  posts: Post[]           // oldest first; the reply ref of each says what it answers
  earlier?: boolean       // only the latest 500 are given
  drafts?: AgentDraft[]   // see Agents
  reviewed?: {            // earlier answers by an agent that the owner did not send as they were
    url: string           // the post it was to answer
    proposed: string
    outcome: 'changed' | 'discarded'
  }[]
}

interface ConversationSummary {
  url: string
  with: Person[]
  last: Post
  posts: number
  unread?: boolean
  draft?: boolean         // an agent's answer in it waits for review
}
```

### Person

```ts
interface Person {
  domain: string
  name?: string
  avatar?: string
  summary?: string        // Markdown, as every summary of a person, group or collection
  profile?: string        // the person's profile page URL, when it is not at /
}

// A person and how they relate to the owner.
interface Connection extends Person {
  summary_html?: string   // in person_lookup: rendered from summary, with simple formatting only
  atoll: boolean          // the domain runs Atoll
  self?: boolean          // this is the owner
  following: boolean
  silent?: boolean        // followed without telling anyone
  follows_you: boolean
  moved_to?: string       // the domain they say they have moved to
  last_error?: string     // why their feed could not be pulled last time
}

// The owner.
interface Profile {
  domain: string
  name: string
  summary: string
  summary_html?: string   // in public_profile and the session
  avatar?: string
  moved_to?: string
  moved_from?: string[]
  show_following?: boolean // everyone can see whom they follow
  show_groups?: boolean    // everyone can see which public groups they are in
}

// One of the owner's profile details. See "Profile" in PROTOCOL.md for the fields.
interface Detail {
  field: string            // such as location, or x-favourite-crag for one of the owner's own
  label?: string           // the name shown for a field of the owner's own
  value: string
  audience?: 'public' | 'following' | 'direct' | 'group'
  to?: string[]            // when audience is direct
  audience_group?: string  // when audience is group
}

// A detail as the viewer is shown it.
interface PersonDetail {
  field: string
  label?: string
  value: string
  restricted?: boolean     // not everyone may see it
  verified?: boolean       // a link whose page links back to the person's domain with rel="me"
}

// What everyone can know of who follows whom. Silent follows are not in it.
interface FollowCounts {
  following: number
  followers: number
  show_following: boolean  // whom they follow can be listed
  groups: number           // groups they show that they are in; private ones only if the owner is too
}

// A group someone shows that they are in.
interface ListedGroup extends Group {
  unconfirmed?: boolean    // verification failed: the group's list of members does not have them
  unverifiable?: boolean   // the list is not public or could not be had
}

interface FollowList {
  total: number
  people: (Person & {
    unconfirmed?: boolean  // verification failed: their own instance does not say that they follow
    unverifiable?: boolean // their instance could not be reached
  })[]
  next?: string
}
```

### Group

```ts
interface Group {
  url: string
  owner: Person
  mine: boolean           // the owner runs this group
  name: string
  summary?: string
  summary_html?: string   // in group_list and group_get
  icon?: string
  visibility: 'public' | 'private'   // private: only members and invited people
                                     // can see that it exists
  join: 'invite' | 'request'         // request: people can also ask to join;
                                     // public groups only
  members_public: boolean            // non-members can see the member list;
                                     // public groups only
  status?: 'invited' | 'requested' | 'active' | 'left' | 'removed'   // where the owner stands
  members?: (Person & { status: 'active' | 'invited' | 'requested' })[]
  member_count?: number   // in group_list
}
```

`members` is present when the owner may see the list. Only in the owner's own groups does it include people who are invited or have asked to join.

### Collection

```ts
// Posts that someone chose to show together on their page.
interface Collection {
  url: string
  owner: Person
  mine: boolean
  name: string
  summary?: string
  summary_html?: string   // in collection_get
  layout: 'photos' | 'cards' | 'list' | 'timeline'
  order?: 'manual' | 'newest' | 'oldest'   // the owner's own only
  count: number           // posts in it that the owner may see
  images?: string[]       // for a cover: the first pictures in it,
  titles?: string[]       // and the titles or opening words of its first posts
  contains?: boolean      // in collection_list with post: whether that post is in it
}

interface CollectionPage {
  collection: Collection
  posts: Post[]
  next?: string           // pass as after for the next page
}
```

### Notification

```ts
interface Notification {
  id: number
  kind: string
  actor: Person           // who caused it
  reactors?: Reactor[]    // for reaction
  post?: Post             // what the actor wrote
  agents?: 'ask' | 'none' // for reply and mention: it asks the owner's agent, or wants the owner to answer in person
  target?: Post           // the owner's post it is about
  url?: string            // for outside_mention
  group?: { url: string, name?: string, icon?: string }
  moved_to?: string       // for moved
  created_at: string
  read: boolean
}
```

| `kind` | |
|---|---|
| `reply`, `quote`, `mention` | Someone wrote a post that refers to the owner or their post |
| `reaction` | All reactions to one post together |
| `follow` | A new follower |
| `invite`, `group_joined` | The owner was invited to a group, or let into one |
| `join_request`, `member_joined`, `member_left` | Something changed in a group the owner runs |
| `moved` | Someone the owner follows now publishes from another domain |
| `outside_mention` | A page outside Atoll mentions the owner's post and waits for approval |
| `agent_draft` | What an agent would answer to `post` waits for the owner's review. See Agents |

### Insights

```ts
// Requests from other instances.
interface Reach {
  visitors?: number       // different people, by the domain that signed
  non_followers?: number  // those of them who did not follow publicly
  requests: number        // all requests, also anonymous and repeated ones
}

interface Interactions {
  replies: number
  quotes: number
  reactions: number       // public and private ones
}

interface Insights {
  from: string            // the first day, such as 2026-12-01
  to: string
  since: string           // the first day there is anything about
  today: string
  time_zone: string       // the server's offset from UTC
  subscribers?: number    // people whose instance pulled the feed in the last 7 days
  followers: number       // at the end of the period
  followers_gained: number
  followers_lost: number
  feed?: Reach            // requests for the feed, without those for groups
  posts?: Reach           // requests for single posts
  interactions: Interactions
  days: InsightDay[]      // every day, oldest first
  top_posts: { post: Post, reach: Reach, interactions: Interactions }[]   // at most 50
}

// The same for one day. subscribers, feed and posts are missing for days
// before the instance began to count.
interface InsightDay {
  day: string
  subscribers?: number
  feed?: Reach
  posts?: Reach
  followers: number
  followers_gained: number
  followers_lost: number
  interactions: Interactions
}

interface PostInsights {
  reach: Reach
  interactions: Interactions
  days: { day: string, reach: Reach, interactions: Interactions }[]   // only days with anything
  today: string
  time_zone: string
}
```

## Operations

In the tables, `?` marks optional input. Operations without a result answer `{ "ok": true }`.

### Reading

| Operation | Input | Result |
|---|---|---|
| `timeline_get` | `view?`, `scope?`, `group?`, `since?`, `new?`, `before?`, `limit?` | `Timeline` |
| `timeline_refresh` | | |
| `post_get` | `url` | `Thread` |
| `conversation_get` | `url` of any post in it | `Conversation` |
| `conversation_list` | `before?`, `limit?` | `conversations`: `ConversationSummary[]`, the last active first, `next?` |
| `search` | `query`, `scope?`, `from?`, `since?`, `before?`, `limit?` | `PostList` |
| `post_list` | `only?`, `before?`, `limit?` | `PostList` of the owner's own posts |
| `person_posts` | `domain`, `groups?`, `before?`, `limit?` | `PostList` |
| `group_posts` | `url?`, `before?`, `limit?` | `PostList`; of all groups the owner is in without `url` |

- `view`: `curated`, the default, applies what the owner's agent arranged and shows replies under what they reply to. `chronological` is every post by itself, in time order.
- `scope`: `all`, the default, `following` (nothing from groups) or `groups`.
- `group`: only posts in the group with this URL.
- `since`: only posts published after this time.
- `new`: only posts by others that came in or changed since an agent last went through the timeline.
- `only`: `posts` (no replies) or `replies`, both outside groups, or `groups` for everything posted in groups. All of them without it.
- `search` finds posts that contain all words of `query`, including as parts of longer words, among all posts the instance holds. `scope` is `all`, the default, or `own`; `from` is a domain.
- `conversation_get` marks what is in the conversation as read, unless an agent calls it. `conversation_list` has the private conversations: those that started with a post by the owner for certain people, or with a restricted one of someone else that mentions the owner or that they replied to.
- `groups`: `true` lists what the person posted in the groups the owner is in too, instead of what they posted outside groups.

`timeline_refresh` pulls all followed feeds and groups now. Apart from that, the instance updates by itself what is being looked at, waiting at most a moment or finishing in the background, so a later call can return newer content.

### Publishing

| Operation | Input | Result |
|---|---|---|
| `post_create` | `content?`, `type?`, `title?`, `media?`, `alts?`, `refs?`, `audience?`, `to?`, `audience_group?`, `group?`, `published_at?`, `assisted?`, `assisted_by?`, `location?`, `warning?`, `agents?`, `collections?` | `Post` |
| `post_update` | `url`, `content?`, `type?`, `title?`, `media?`, `alts?`, `quotes?`, `audience?`, `to?`, `audience_group?`, `assisted?`, `assisted_by?`, `location?`, `warning?`, `agents?` | `Post` |
| `quote_preview` | `url` | `Quote`, resolving an Atoll post or web page card before publishing |
| `post_delete` | `url` | |
| `react` | `url`, `emoji`, `public?` | `reaction?`: `emoji`, `public` |
| `reactions_list` | `url` | `reactors`: `Reactor[]` |

- `content`: Markdown. `@domain` mentions someone.
- `media`: ids of uploaded files, in order.
- `alts`: descriptions of the attached files, as an object from id to text; `""` removes one, and files left out keep theirs. A description belongs to the file, so it changes in every post that has it.
- `quotes` (on `post_update`): the full new list of quoted URLs, in order; `[]` removes all quotes. Omitted, existing quotes stay.
- `collections`: URLs of the owner's collections to add the post to.
- `published_at`: when it was originally written, for importing old content.
- `assisted`: marks the post as published with the help of AI or automation. `assisted_by` names the tool or model, plain text of at most 64 characters, and adds the mark by itself. In an update, `assisted: false` removes the mark and the name.
- `location`: where the post is from or about: a `label` of at most 100 characters, a pair of `latitude` and `longitude`, or both. In an update it replaces the whole location, and `{}` removes it.
- `warning`: `spoiler`, `nudity`, `violence`, `sensitive` or other plain text of at most 100 characters. In an update, `""` removes it.
- `agents`: `ask`, which needs someone the post mentions or replies to, or `none`. In an update, `""` removes it.
- `audience`: who can see the post:
  - `public`, the default
  - `following`: the people the owner follows
  - `direct`: the domains in `to`
  - `group`: the members of the group whose URL is in `audience_group`, without posting in the group
  - `self`: nobody but the owner
- `group`: URL of a group to post in. Whoever can read the group can then see the post, and `audience` is ignored.

**Replies** are posts with a ref:

```json
{ "content": "Where was that?", "refs": [{ "rel": "reply", "url": "https://bob.example/posts/x3n8v5t2r6yc" }] }
```

Without an audience of its own, a reply goes to the same circle as the post it replies to. In a group only members can reply.

**Reactions**: the owner has one reaction per post, so a new one replaces the old one and an empty `emoji` takes it back. Only the post's author sees who reacted, unless `public` is set; a public reaction also brings the post to the owner's followers.

### Media

Upload a file first, then use its `id` in `media` of a post, as the `avatar` of the profile or as the `icon` of a group.

`POST /api/upload` takes a multipart form with the `file` and optionally `alt`, its description, and returns `Media`. Files can be up to 64 MB: JPEG, PNG, GIF and WebP images, MP4 and WebM video, MP3, WAV and Ogg audio.

| Operation | Input | Result |
|---|---|---|
| `media_import` | `url?` or `data?`, `alt?` | `Media` |

It stores a file from the web address in `url`, or a small one given in `data` as base64.

### Discovery

| Operation | Input | Result |
|---|---|---|
| `discover` | `query` or `random`, `since?`, `limit?` | `posts`: `Post`s with `score` and `match`, the closest first |
| `discovery_get` | | `DiscoveryState` |
| `discovery_set` | `enabled` | `DiscoveryState` |

`discover` finds public posts by anyone, matched by what they mean rather than by words. There are no further pages: ask for up to 50. `since` leaves out what entered the index earlier, for following a topic. There is always a closest post, so `match` says how well each fits: `close`, `related` or `loose`. `score` is the cosine of the two vectors. With `random: true` instead of a query, it finds posts on a few topics picked at random, those of the last two weeks first, without `score` or `match` and without `since`; they differ each time.

`DiscoveryState`: `enabled`, `ready` (false while the model is being downloaded after turning on), `progress` (of that download, 0 to 1), `problem` (why it last failed, if it did; it is tried again every minute), `instances` (others known to take part), `apart?` (more that use another version of the index and cannot be searched; if there are only these, suggest updating), `own` (the owner's posts in the index), `kept` (posts kept here for others) and `networks` (the versions of the index the instance takes part in, each with its `id`, `model`, number of `cells` and the month they were `trained`). `discover` answers `409` while discovery is off and `503` while it is not ready.

### People

| Operation | Input | Result |
|---|---|---|
| `profile_get` | | `Profile` |
| `profile_update` | `name?`, `summary?`, `avatar?`, `moved_to?`, `moved_from?`, `show_following?`, `show_groups?` | `Profile` |
| `profile_details_get` | | `details`: `Detail[]` |
| `profile_details_set` | `details`: `Detail[]` | `details`: `Detail[]` |
| `person_lookup` | `domain` | `Connection` |
| `person_details` | `domain` | `details`: `PersonDetail[]`, `agent_answers`: whether their agent answers the owner, `agent_note?` |
| `follow` | `domain`, `silent?` | `Connection` |
| `unfollow` | `domain` | |
| `following_list` | | `people`: `Connection[]` |
| `followers_list` | | `people`: `Connection[]` |
| `person_counts` | `domain` | `FollowCounts` |
| `person_followers` | `domain`, `before?` | `FollowList` |
| `person_following` | `domain`, `before?` | `FollowList`, empty unless they show it |
| `person_groups` | `domain` | `groups`: `ListedGroup[]`, the public groups they are in, and the private ones the owner is in too; empty unless they show it |

- `silent`: follow without telling anyone. Otherwise the person is told and everyone can see it. For someone already followed, `true` or `false` changes between the two, and leaving it out changes nothing.
- `following_list` and `followers_list` are about the owner and include silent follows of their own; the `person_` operations tell what is public about anyone.
- `moved_to` is the domain the owner has moved to, `moved_from` the list of their earlier domains. See "Pointing to Another Domain" in `PROTOCOL.md`.
- An empty `avatar` or `moved_to` removes it.
- `profile_details_set` replaces all details, in the order given; nothing is published. Without an `audience`, a detail is public, except `birthday`, which is for the people the owner follows.

A domain can redirect to another one, so `person_lookup` and `follow` may answer with a different `domain`. Use that one from there on.

### Groups

| Operation | Input | Result |
|---|---|---|
| `group_list` | | `groups`: `Group[]` the owner runs, is in, asked to join or is invited to |
| `group_get` | `url` | `Group`, also a public one the owner has no relation to |
| `group_create` | `slug`, `name`, `summary?`, `icon?`, `visibility?`, `join?`, `members_public?` | `Group` |
| `group_update` | `url`, `name?`, `summary?`, `icon?`, `visibility?`, `join?`, `members_public?` | `Group` |
| `group_delete` | `url` | |
| `group_invite` | `url`, `domain` | |
| `group_member_set` | `url`, `domain`, `action` | |
| `group_join` | `url` | `Group` |
| `group_leave` | `url` | |

- `slug`: the last part of the group's URL, of lowercase letters, digits and hyphens. It can never be changed.
- `visibility` is `private` and `join` is `invite` by default. Only a public group can have `join` set to `request` or `members_public` set. Making a group private resets both and drops pending requests.
- `action`: `approve` or `reject` a request to join, or `remove` a member or an invitation.

`group_join` and `group_leave` are for other people's groups; the other changes only work on groups the owner runs. `group_join` accepts an invitation or asks to join, and `status` in its result tells whether the owner is in (`active`) or waiting (`requested`). `group_leave` also declines an invitation or withdraws a request.

### Collections

| Operation | Input | Result |
|---|---|---|
| `collection_list` | `post?` | `collections`: `Collection[]` of the owner |
| `collection_get` | `url`, `after?`, `limit?` | `CollectionPage`, also of other people's |
| `collection_create` | `name`, `summary?`, `layout?`, `order?`, `posts?` | `Collection` |
| `collection_update` | `url`, `name?`, `summary?`, `layout?`, `order?`, `posts?` | `Collection` |
| `collection_delete` | `url` | |
| `collection_add` | `url`, `posts` | `Collection` |
| `collection_remove` | `url`, `posts` | `Collection` |
| `collection_arrange` | `collections` | `collections`: `Collection[]` |
| `person_collections` | `domain` | `collections`: `Collection[]` |

- `posts`: URLs of the owner's own posts, replies and posts in groups included. In `collection_create` and `collection_update` it is the full list, in order; `collection_add` puts new ones on top.
- `layout` is `list` by default: `photos` is a wall of the pictures, `cards` two columns of cards of equal height, `list` a title, a few lines and a picture for each, `timeline` the posts in full.
- `order`: `manual`, the default, keeps the order of `posts`. `newest` and `oldest` go by time. Changing back to `manual` without `posts` keeps the order shown until then.
- `collection_arrange` sets the order of the collections on the owner's page. Those left out of `collections` follow.

A collection has no audience: everyone sees the posts in it that they may see anyway, and it does not exist for someone who may see none. Deleting one leaves the posts as they are.

### Notifications

| Operation | Input | Result |
|---|---|---|
| `notifications_list` | `before?`, `limit?` | `notifications`: `Notification[]`, `unread`, `next?` |
| `notifications_read` | | |
| `mention_moderate` | `mention_id`, `action` | |

`notifications_read` marks all as read. New ones can be pushed, see "Push"; `unread` of the session has their number.

`mention_moderate` decides whether a reply is shown under one of the owner's posts: `action` is `approve` (one from outside Atoll that is pending), `hide` or `show`.

### Push

The instance pushes notifications with Web Push (RFC 8030, 8291 and 8292) to whatever endpoint a client brings: that of a browser's push service, or any other that speaks the same protocol. These are plain endpoints, not operations, and not offered over MCP.

| Endpoint | |
|---|---|
| `GET /api/push` | `public_key`, the `applicationServerKey` to subscribe with, and `filter` |
| `PUT /api/push` | Change the `filter`; categories left out stay as they are. Returns the same as `GET` |
| `POST /api/push/subscriptions` | Add a subscription: `{ endpoint, keys: { p256dh, auth } }`, as `PushSubscription.toJSON()` gives it. Returns its `id`, the same one when the endpoint is known already |
| `DELETE /api/push/subscriptions/{id}` | Remove one |

A subscription goes with the session or agent that added it and ends with it, or when the push service says it is gone. Clients should send theirs again whenever they start.

`filter` is one for the whole instance. It decides only what is pushed; `notifications_list` has everything.

| Category | `kind` | Default |
|---|---|---|
| `replies` | `reply`, `quote`, `mention`, `agent_draft` | `everyone` |
| `reactions` | `reaction` | `following` |
| `follows` | `follow`, `moved` | `everyone` |
| `groups` | `invite`, `join_request`, `member_joined`, `member_left`, `group_joined` | `everyone` |
| `outside` | `outside_mention` | `everyone` |

The values are `everyone`, `following` (only what people the owner follows do; not for `outside`) and `off`. Every reply, quote and mention is a notification of its own and is pushed. One that comes back, such as for another reaction to the same post, is pushed again only after the owner has read it.

The message, once decrypted, is JSON of at most 2800 bytes. It has no text to show: the client words it, and shows something general for a `kind` it does not know.

```ts
interface PushMessage {
  id: number              // of the notification; a later message with the same id replaces the earlier one
  kind: string            // as in Notification
  language: string        // of the interface, such as en or zh-CN
  actor: { domain: string, name?: string }
  icon?: string           // URL of a PNG on the instance, cut to shape: the actor's avatar as a circle, or the group's icon for group_joined with rounded corners; without one, the client shows its own, or for a group its initial
  emoji?: string          // for reaction
  post?: string           // URL of what the actor wrote
  target?: string         // URL of the owner's post it is about
  url?: string            // for outside_mention
  group?: { url: string, name?: string }
  moved_to?: string       // for moved
  excerpt?: string        // of post, of the answer for agent_draft, or else of target; plain text
  agents?: 'ask' | 'none' // what the post says about agents; ask only when it asks the owner's
  warning?: string        // instead of the excerpt, when that post has a warning and no title
  unread: number          // for the badge
}
```

### Agents

An agent comes by when its owner or its own schedule makes it. `check_in` tells it what there is to do, and `check_in_done` what it has taken care of. Clients show and change what is kept there for the agents.

| Operation | Input | Result |
|---|---|---|
| `check_in` | | `CheckIn` |
| `check_in_done` | `as_of?`, `timeline?`, `feedback?`, `left?` | |
| `memory_set` | `text`, `version` | `Memory` |
| `languages_set` | `languages` | `ReadLanguages` |

```ts
interface CheckIn {
  now: string
  languages: ReadLanguages
  memory: Memory
  feedback: Feedback[]
  timeline: {
    new: number             // what timeline_get returns with new
    reviewed_until?: string
    owner_seen?: string     // when the owner last looked at the timeline
  }
  for_you: (Post & {        // only for agents: posts that wait for them, the oldest first
    why: 'asked' | 'answered'   // its author asked the owner's agent, or answers what an agent wrote
  })[]
}

interface ReadLanguages {
  languages: string[]       // the first is that of the interface and of translations
  confirmed: boolean        // false until languages_set: only the interface's is known
}

// What the owner's agents keep about them, in Markdown.
interface Memory {
  text: string
  version: number
  updated_at?: string
}

interface Feedback {
  id: number
  note: string
  post?: Post
  created_at: string
}
```

- `as_of`: the `now` of the `check_in`, so that anything newer is not marked as handled. `timeline` is `true` when the agent went through what was new; `feedback` are ids of handled feedback, `left` URLs of posts in `for_you` that need no answer.
- `memory_set` replaces the whole text. With a `version` other than the current one it answers `409`.
- `languages_set` takes the languages of the interface: `en`, `zh-CN`, `zh-TW`, `ja`, `ko`, `th`, `es`, `pt-BR`, `fr`, `de`, `it` and `ru`.

**Answers by agents.** Automatic answers by an agent are sent with `agent_reply`. Posts written by the owner, or by an agent on the owner's instruction, are sent with `post_create`.

| Operation | Input | Result |
|---|---|---|
| `agent_reply` | `url`, `content`, `assisted_by?`, `review?` | `status`: `sent` or `review`, `post?` |
| `agent_draft_list` | | `drafts`: `AgentDraft[]`, the oldest first |
| `agent_draft_send` | `url`, `content?` | `Post` |
| `agent_draft_discard` | `url` | |
| `agent_settings_get` | | `AgentSettings` |
| `agent_settings_set` | `proactive?`, `answers?`, `unreviewed?`, `note?` | `AgentSettings` |

```ts
// An answer that waits for the owner's review.
interface AgentDraft {
  post: Post                // what it answers
  content: string
  html?: string
  assisted_by?: string
  created_at: string
}

// The audiences are as in Post, or of the kind nobody, the default; not self.
interface AgentSettings {
  proactive: boolean        // whether agents act without being told to each time; true by default
  answers: Audience         // who can ask; agents answer nobody else by themselves
  unreviewed: Audience      // out of those, whose questions are answered without review
  note?: string             // about the agent, shown to people who ask
}
```

- `agent_reply` sends the answer when the author of the post is in both `answers` and `unreviewed`. Otherwise, and always with `review: true`, the answer waits for review. The response is `403` when the author is not in `answers`, unless the owner's side asked an agent in the same conversation; `403` when someone in the conversation wants answers from people only; and `409` when the owner has replied already. A new answer replaces a pending one to the same post.
- `url` in the draft operations is that of the post it answers. `content` is the text to send instead. A reply by the owner to that post drops the draft.
- While `proactive` is `false`, nobody can ask the owner's agents, whatever `answers` contains; `agent_reply` answers `403`; and `for_you` in `check_in` is empty. Over MCP, the operations in "Agents" and "Curation" are not offered, except `languages_set`, `agent_settings_get` and `agent_settings_set`. Over HTTP they remain available, so that clients can show and change what is stored. Stored data, such as annotations, stacks, topics, feedback, memory, drafts and the other settings, is kept.

### Curation

How the timeline is arranged is normally decided by the owner's agent over MCP. Clients mostly show the result and pass on what the owner thinks of it:

| Operation | Input | Result |
|---|---|---|
| `curation_feedback_set` | `url`, `note` | |
| `curation_topics_get` | | `topics`: `{ summary, posts: Post[] }[]`, `updated_at?` |
| `curation_stack_delete` | `id` | |
| `curation_clear` | | |

- `curation_feedback_set` records what the owner says about a post, in place of what they said before. It shows on the post as `feedback` until an agent has taken it in. An empty `note` takes it back. It is `more-like-this` or `less-like-this`, which clients offer ready-made and show in the reader's language, or the owner's own words, or one of the two followed by their words.
- `topics`: what people are talking about, shown in Currents beside the timeline.
- `curation_stack_delete` lets the posts of a stack appear on their own again, `curation_clear` removes everything the agent arranged, translations included. Its notes stay.

The agent arranges the timeline with these:

| Operation | Input | Result |
|---|---|---|
| `curation_annotate` | `items`: `{ url, emphasis?, reason?, replies?, translation?, note? }[]` | |
| `curation_stack_save` | `id?`, `title`, `summary?`, `items` | `Stack` |
| `curation_stack_list` | | `stacks`: `Stack[]` |
| `curation_topics_set` | `topics`: `{ summary, items }[]` | Same as `curation_topics_get` |

- What `curation_annotate` leaves out stays as it is.
- `translation`: `{ from, title?, content? }`, in Markdown. It is refused for the owner's own posts, for languages the owner reads, and until those are confirmed. It ends when the author changes the post.
- `note` becomes the post's `agent_note`, and `""` removes it.
- In stacks and topics, `items` are post URLs. `curation_stack_save` with an `id` replaces that stack.

### Insights

| Operation | Input | Result |
|---|---|---|
| `insights_get` | `days?`, `until?`, `sort?` | `Insights` |
| `insights_post_get` | `url` | `PostInsights` of one of the owner's posts, over all time |

- `days`: length of the period, 28 by default and at most 366. `until`: its last day, such as `2026-12-31`; today by default.
- `sort`: what `top_posts` is sorted by, `visitors` (the default) or `interactions`.

Days follow the server's time zone. For a period that starts more than 90 days ago, the totals have no `visitors` and `non_followers`: those of single days cannot be added up, since the same person can come on several.

## Without Signing In

These operations serve visitors of the owner's website. They return only public content and are not offered over MCP.

| Operation | Input | Result |
|---|---|---|
| `public_profile` | | `profile`: `Profile`, `details?`: `PersonDetail[]` (the public ones), `feed_url`, `agent_answers` and `agent_note?` as in `person_details`, for everyone, and the members of `FollowCounts` |
| `public_followers`, `public_following` | `before?` | `FollowList` |
| `public_groups` | | `groups`: `Group[]` the owner shows |
| `public_timeline` | `only?`, `before?`, `limit?` | `PostList`, without what is posted in groups |
| `public_thread` | `url` | `Thread` of one of the owner's posts |
| `public_reactions` | `url` | `reactors`: `Reactor[]` |
| `public_group` | `slug`, `before?` | `group`: `Group`, `posts`: `Post[]`, `next?`; public groups only |
| `public_collections` | | `collections`: `Collection[]` with a public post in them |
| `public_collection` | `id`, `after?` | `CollectionPage` |
