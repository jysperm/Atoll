import { useCallback, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query'
import { ArrowLeft, BetweenHorizontalStart, GalleryHorizontalEnd, Link2, Plus, Settings, X } from 'lucide-react'
import { ApiError, call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName, headlineText, pictureOf, timeAgo, urlAt } from '../lib/format'
import { t } from '../lib/i18n'
import type { Collection, CollectionOrder, CollectionPage as Page, Post, PostList } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Arrange } from '../components/Arrange'
import { CollectionPosts } from '../components/CollectionPosts'
import { CollectionForm, Tick } from '../components/Collections'
import { LoadMore } from '../components/Layout'
import { PersonAnchor } from '../components/PersonAnchor'
import { Summary } from '../components/Summary'
import { Avatar, Button, Confirm, Dialog, Empty, ErrorNote, IconButton, Loading, PageHeader, Segmented, useToast } from '../components/ui'

export function CollectionPage() {
  const viewer = useViewer()
  const params = useParams()
  const url = urlAt(viewer.baseURL, 'collections', params.id ?? '', params.domain)
  return <CollectionView key={url} url={url} id={params.id ?? ''} />
}

function CollectionView({ url, id }: { url: string; id: string }) {
  const viewer = useViewer()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const toast = useToast()
  const [editing, setEditing] = useState(false)
  const [adding, setAdding] = useState(false)
  // Its posts while they are being arranged, which nothing is saved of until the end.
  const [draft, setDraft] = useState<Draft>()
  const arranged = useRef<Draft>({ posts: [], order: 'manual' })
  // To go back to when a drag is given up.
  const undragged = useRef<Draft>(undefined)
  // The order by hand, while the draft is sorted by time.
  const byHand = useRef<Post[]>(undefined)
  const [busy, setBusy] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const pages = useInfiniteQuery({
    queryKey: ['collections', 'page', url],
    queryFn: ({ pageParam }) => {
      const after = pageParam || undefined
      return viewer.owner ? call<Page>('collection_get', { url, after }) : call<Page>('public_collection', { id, after })
    },
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    retry: false,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = pages
  const client = useQueryClient()
  const arrange = async () => {
    setBusy(true)
    try {
      const all = await client.fetchQuery({ ...allPosts(url), staleTime: 0 })
      if (!draft) {
        arranged.current = { posts: all, order: pages.data?.pages[0]?.collection.order ?? 'manual' }
        byHand.current = undefined
        setDraft(arranged.current)
        return
      }
      const { posts, order } = draft
      const was = arranged.current
      const kept = new Set(posts.map((p) => p.url))
      const removed = was.posts.filter((p) => !kept.has(p.url)).map((p) => p.url)
      const sorted = order !== was.order
      const moved = order === 'manual' && (sorted || movedIn(was.posts, posts))
      if (moved) {
        // An agent may have changed the collection in the meantime.
        const now = new Set(all.map((p) => p.url))
        const known = new Set(was.posts.map((p) => p.url))
        const next = [...all.filter((p) => !known.has(p.url)), ...posts.filter((p) => now.has(p.url))]
        await call('collection_update', { url, order, posts: next.map((p) => p.url) })
      } else {
        if (removed.length) await call('collection_remove', { url, posts: removed })
        if (sorted) await call('collection_update', { url, order })
      }
      if (moved || sorted || removed.length) {
        // What was arranged is shown until it is loaded again.
        client.setQueryData<InfiniteData<Page, string>>(['collections', 'page', url], (old) => {
          const first = old?.pages[0]
          if (!first) return old
          return { pages: [{ collection: { ...first.collection, order, count: posts.length }, posts }], pageParams: [''] }
        })
        void refresh('collections')
      }
      setDraft(undefined)
    } catch (err) {
      toast(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  const sort = (order: CollectionOrder) => {
    if (!draft || order === draft.order) return
    if (draft.order === 'manual') byHand.current = draft.posts
    const kept = new Set(draft.posts.map((p) => p.url))
    const posts = order === 'manual' ? (byHand.current?.filter((p) => kept.has(p.url)) ?? draft.posts) : sortedByTime(draft.posts, order)
    setDraft({ posts, order })
  }
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])

  const back = draft ? (
    <IconButton label={t.common.cancel} className="-ml-2" disabled={busy} onClick={() => setDraft(undefined)}>
      <X className="size-5" />
    </IconButton>
  ) : (
    <IconButton label={t.common.back} className="-ml-2" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate(viewer.profilePath))}>
      <ArrowLeft className="size-5" />
    </IconButton>
  )
  const collection = pages.data?.pages[0]?.collection
  if (!collection) {
    const missing = pages.error instanceof ApiError && pages.error.status === 404
    return (
      <>
        <PageHeader title={t.collections.collection} back={back} />
        {pages.isLoading ? (
          <Loading />
        ) : missing ? (
          <Empty title={t.collections.missing} icon={<GalleryHorizontalEnd className="size-5" />}>
            {t.collections.missingText}
          </Empty>
        ) : (
          <ErrorNote className="m-4">{errorMessage(pages.error)}</ErrorNote>
        )}
      </>
    )
  }

  const own = viewer.owner && collection.mine
  // Pages can overlap when the collection changed in between.
  const posts = [...new Map(pages.data!.pages.flatMap((page) => page.posts).map((post) => [post.url, post])).values()]
  // What is done often comes first and in words; deleting is among the settings.
  const actions = draft ? (
    <Button size="sm" variant="primary" busy={busy} onClick={arrange}>
      {t.common.done}
    </Button>
  ) : (
    <>
      {own && (
        <>
          <Button size="sm" className="mr-1" onClick={() => setAdding(true)}>
            <Plus className="-ml-1 size-4" /> {t.collections.addChosen(0)}
          </Button>
          {posts.length > 0 && (
            <IconButton label={t.collections.arrange} disabled={busy} onClick={arrange}>
              <BetweenHorizontalStart className="size-4.5" />
            </IconButton>
          )}
          <IconButton label={t.collections.settings} onClick={() => setEditing(true)}>
            <Settings className="size-4.5" />
          </IconButton>
        </>
      )}
      <IconButton
        label={t.post.copyLink}
        onClick={async () => {
          await navigator.clipboard?.writeText(collection.url)
          toast(t.post.linkCopied)
        }}
      >
        <Link2 className="size-4.5" />
      </IconButton>
    </>
  )
  // Full posts fill a phone's screen one at a time, which leaves nowhere to drag them.
  const compact = draft && collection.layout === 'timeline' && !window.matchMedia('(min-width: 40rem)').matches
  const shown = <CollectionPosts posts={draft?.posts ?? posts} layout={compact ? 'list' : collection.layout} />
  return (
    <>
      <PageHeader title={collection.name} back={back} wrap>
        {/* On a phone they are below, where they leave the name its room. */}
        <div className={cx('items-center', own && !draft ? 'hidden sm:flex' : 'flex')}>{actions}</div>
      </PageHeader>

      {draft ? (
        // Dragging a post in one sorted by time switches this to by hand, so it stays in view.
        <div className="sticky top-13 z-[15] flex items-center gap-3 border-b border-line bg-surface px-4 py-2 text-[13px] text-muted">
          <div role="group" aria-label={t.collections.order} className="-mx-1 min-w-0 overflow-x-auto [scrollbar-width:none] max-sm:[&_button]:px-2.5 [&_button]:whitespace-nowrap">
            <Segmented<CollectionOrder> value={draft.order} onChange={sort} options={(['manual', 'newest', 'oldest'] as const).map((value) => ({ value, label: t.collections.orders[value] }))} />
          </div>
          <span className="ml-auto hidden shrink-0 sm:block">{t.collections.posts(draft.posts.length)}</span>
        </div>
      ) : (
        <div className="border-b border-line bg-surface px-4 py-3.5">
          <Summary of={collection} className="mb-2" />
          <div className="flex min-w-0 items-center gap-1.5 text-[13px] text-muted">
            <PersonAnchor person={collection.owner} className={cx('min-w-0 items-center gap-1.5 font-medium text-soft hover:underline', own ? 'hidden sm:flex' : 'flex')}>
              <Avatar person={collection.owner} size={20} />
              <span className="truncate">{displayName(collection.owner)}</span>
            </PersonAnchor>
            <span className="shrink-0">
              <span className={cx(own && 'max-sm:hidden')}>· </span>
              {t.collections.posts(collection.count)}
            </span>
            {own && <div className="-my-1.5 -mr-2 ml-auto flex shrink-0 items-center sm:hidden">{actions}</div>}
          </div>
        </div>
      )}
      {posts.length === 0 ? (
        <Empty title={t.collections.empty} icon={<GalleryHorizontalEnd className="size-5" />}>
          <p>{t.collections.emptyText}</p>
          {own && (
            <Button className="mt-4" onClick={() => setAdding(true)}>
              <Plus className="size-4" /> {t.collections.addPosts}
            </Button>
          )}
        </Empty>
      ) : own ? (
        <Arrange
          posts={draft?.posts}
          onStart={() => (undragged.current = draft)}
          onCancel={() => setDraft(undragged.current)}
          // Moving a post makes the order one by hand; taking one out does not.
          onChange={(next) => draft && setDraft({ posts: next, order: movedIn(draft.posts, next) ? 'manual' : draft.order })}
        >
          {shown}
        </Arrange>
      ) : (
        shown
      )}
      {!draft && <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />}

      {editing && (
        <CollectionForm
          collection={collection}
          onClose={() => setEditing(false)}
          onDelete={() => {
            setEditing(false)
            setDeleting(true)
          }}
        />
      )}
      {adding && <AddPosts collection={collection} onClose={() => setAdding(false)} />}
      <Confirm
        open={deleting}
        onClose={() => setDeleting(false)}
        title={t.collections.deleteTitle(collection.name)}
        action={t.post.delete}
        onConfirm={async () => {
          await call('collection_delete', { url })
          navigate(viewer.profilePath, { replace: true })
          await refresh('collections')
        }}
      >
        {t.collections.deleteText}
      </Confirm>
    </>
  )
}

interface Draft {
  posts: Post[]
  order: CollectionOrder
}

// Whether the posts still there are in another order.
function movedIn(from: Post[], to: Post[]): boolean {
  const kept = new Set(to.map((p) => p.url))
  return from.filter((p) => kept.has(p.url)).some((p, i) => p.url !== to[i].url)
}

function sortedByTime(posts: Post[], order: 'newest' | 'oldest'): Post[] {
  const by = order === 'newest' ? -1 : 1
  return posts.toSorted((a, b) => by * (Date.parse(a.published_at) - Date.parse(b.published_at)))
}

// All posts of one of the owner's collections, for changing it.
const allPosts = (url: string) => ({
  queryKey: ['collections', 'all', url],
  queryFn: async () => {
    const posts: Post[] = []
    let after: string | undefined
    do {
      const page: Page = await call<Page>('collection_get', { url, after, limit: 100 })
      posts.push(...page.posts)
      after = page.next
    } while (after)
    return posts
  },
})

function AddPosts({ collection, onClose }: { collection: Collection; onClose: () => void }) {
  const refresh = useRefresh()
  const [chosen, setChosen] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const inside = useQuery(allPosts(collection.url))
  const posts = useInfiniteQuery({
    queryKey: ['posts', 'to-collect'],
    queryFn: ({ pageParam }) => call<PostList>('post_list', { only: 'posts', before: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = posts
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])
  const already = new Set(inside.data?.map((p) => p.url))
  const list = (posts.data?.pages.flatMap((page) => page.posts) ?? []).filter((p) => !already.has(p.url))

  const add = async () => {
    setBusy(true)
    setError('')
    try {
      // Newest first, as they are listed, whatever order they were picked in.
      await call('collection_add', { url: collection.url, posts: list.filter((p) => chosen.includes(p.url)).map((p) => p.url) })
      onClose()
      void refresh('collections')
    } catch (err) {
      setError(errorMessage(err))
      setBusy(false)
    }
  }

  return (
    <Dialog open onClose={onClose} title={t.collections.addPosts} wide>
      {posts.isLoading || inside.isLoading ? (
        <Loading />
      ) : posts.isError || inside.isError ? (
        <ErrorNote>{errorMessage(posts.error ?? inside.error)}</ErrorNote>
      ) : list.length === 0 && !hasNextPage ? (
        <Empty title={t.people.nothingToShow} />
      ) : (
        <div className="-mx-2">
          {list.map((post) => {
            const on = chosen.includes(post.url)
            const picture = pictureOf(post)
            return (
              <button
                key={post.url}
                type="button"
                role="checkbox"
                aria-checked={on}
                onClick={() => setChosen((urls) => (on ? urls.filter((u) => u !== post.url) : [...urls, post.url]))}
                className="flex min-h-14 w-full items-center gap-3 rounded-xl px-2 py-1.5 text-left transition-colors hover:bg-sunken"
              >
                <Tick on={on} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[15px]">{headlineText(post)}</span>
                  <span className="block text-[13px] text-muted">{timeAgo(post.published_at)}</span>
                </span>
                {/* On the right, so that posts without one leave no gap. */}
                {picture && <img src={picture} alt="" loading="lazy" referrerPolicy="no-referrer" className="size-11 shrink-0 rounded-lg bg-sunken object-cover" />}
              </button>
            )
          })}
          <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
        </div>
      )}
      <div className="sticky -bottom-5 -mx-5 -mb-5 flex items-center justify-end gap-2 border-t border-line bg-surface px-5 py-3">
        <ErrorNote className="mr-auto">{error}</ErrorNote>
        <Button onClick={onClose}>{t.common.cancel}</Button>
        <Button variant="primary" busy={busy} disabled={chosen.length === 0} onClick={add}>
          {t.collections.addChosen(chosen.length)}
        </Button>
      </div>
    </Dialog>
  )
}
