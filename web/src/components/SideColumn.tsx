import { Link, useLocation } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Maximize2, Sparkle, X } from 'lucide-react'
import { call } from '../lib/api'
import { displayName, fullTime, groupPath, itemPath, plainText, timeAgo } from '../lib/format'
import { PostLink, useSidePost } from '../lib/side'
import type { Group, Post, PostList, Topics } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { GroupIcon } from './GroupIcon'
import { ThreadView } from './ThreadView'
import { Avatar, IconButton } from './ui'

// SideColumn shows the open post, or else what goes with the page beside it.
export function SideColumn() {
  const viewer = useViewer()
  const { pathname } = useLocation()
  const { id, open } = useSidePost()
  if (id) {
    return (
      <div className="min-h-full bg-surface">
        <header className="sticky top-0 z-20 flex h-13 items-center gap-1 border-b border-line bg-surface/85 px-4 backdrop-blur-md">
          <h2 className="min-w-0 flex-1 truncate text-[17px] font-semibold">Post</h2>
          <Link
            to={itemPath(id, viewer.baseURL)}
            aria-label="Open as a page"
            title="Open as a page"
            className="inline-flex size-8.5 items-center justify-center rounded-full text-muted transition-colors hover:bg-sunken hover:text-ink"
          >
            <Maximize2 className="size-4" />
          </Link>
          <IconButton label="Close" onClick={() => open(null)} className="-mr-2">
            <X className="size-4.5" />
          </IconButton>
        </header>
        <ThreadView key={id} id={id} onGone={() => open(null)} />
      </div>
    )
  }
  return <div className="px-6 py-4.5">{pathname.startsWith('/group') || pathname.startsWith('/g/') ? <YourGroups /> : <TopicList />}</div>
}

function TopicList() {
  const query = useQuery({ queryKey: ['topics'], queryFn: () => call<Topics>('curation_topics_get'), staleTime: 60_000 })
  const topics = query.data?.topics ?? []
  if (topics.length === 0) return null
  return (
    <section>
      <h2 className="flex items-center gap-2 font-semibold">
        <Sparkle className="size-4 text-accent" aria-label="From your agent" /> What people are talking about
      </h2>
      {topics.map((topic) => (
        <div key={topic.summary} className="mt-3 mb-6">
          <p className="leading-[22px]">{topic.summary}</p>
          <ul className="mt-2.5 space-y-2.5">
            {topic.posts.map((post) => (
              <li key={post.id}>
                <Excerpt post={post} />
              </li>
            ))}
          </ul>
        </div>
      ))}
      {query.data?.updated_at && (
        <p className="text-xs text-muted" title={fullTime(query.data.updated_at)}>
          Last updated {updated(query.data.updated_at)}
        </p>
      )}
    </section>
  )
}

function updated(iso: string): string {
  const ago = timeAgo(iso)
  return ago === 'now' ? 'just now' : /\d[mhd]$/.test(ago) ? `${ago} ago` : `on ${ago}`
}

function Excerpt({ post }: { post: Post }) {
  return (
    <PostLink id={post.id} className="group flex gap-2.5 text-[14px] leading-5">
      <Avatar person={post.author} size={20} />
      <span className="line-clamp-2 text-muted">
        <b className="font-semibold text-ink group-hover:underline">{displayName(post.author)}</b> {post.title || plainText(post)}
      </span>
    </PostLink>
  )
}

function YourGroups() {
  const viewer = useViewer()
  const groups = useQuery({ queryKey: ['group', 'list'], queryFn: () => call<{ groups: Group[] }>('group_list') })
  const posts = useQuery({ queryKey: ['timeline', 'groups', 'latest'], queryFn: () => call<PostList>('group_posts', { limit: 100 }) })
  const latest = new Map<string, Post>()
  for (const post of posts.data?.posts.flatMap((p) => [p, ...(p.top_replies ?? [])]) ?? []) {
    const url = post.group?.url
    if (url && (latest.get(url)?.published_at ?? '') < post.published_at) latest.set(url, post)
  }
  const joined = (groups.data?.groups ?? [])
    .filter((g) => g.mine || g.status === 'active')
    .sort((a, b) => (latest.get(b.url)?.published_at ?? '').localeCompare(latest.get(a.url)?.published_at ?? ''))
  if (!groups.data) return null
  return (
    <section>
      <h2 className="font-semibold">Your groups</h2>
      <ul className="mt-2 mb-2 space-y-1">
        {joined.map((group) => {
          const post = latest.get(group.url)
          return (
            <li key={group.url}>
              <Link to={groupPath(group.url, viewer.baseURL)} className="-mx-2 flex items-center gap-3 rounded-xl px-2 py-2 transition-colors hover:bg-sunken">
                <GroupIcon group={group} size={36} />
                <span className="min-w-0 flex-1 leading-5">
                  <span className="flex items-baseline gap-2">
                    <span className="min-w-0 flex-1 truncate font-semibold">{group.name}</span>
                    {post && <span className="text-[13px] text-muted">{timeAgo(post.published_at)}</span>}
                  </span>
                  <span className="block truncate text-[13px] text-muted">
                    {post ? `${displayName(post.author)}: ${post.title || plainText(post)}` : group.summary || 'Nothing posted yet'}
                  </span>
                </span>
              </Link>
            </li>
          )
        })}
      </ul>
      <Link to="/groups/manage" className="text-sm font-medium text-accent hover:underline">
        Manage groups
      </Link>
    </section>
  )
}
