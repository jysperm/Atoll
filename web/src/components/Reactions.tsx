import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Lock, SmilePlus } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { patchPost } from '../lib/cache'
import { cx, displayName, names } from '../lib/format'
import { t } from '../lib/i18n'
import type { Post, Reaction, Reactor } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { PersonAnchor } from './PersonAnchor'
import { Avatar, Dialog, Loading, PersonLine, Popover, useToast } from './ui'

const emojis = ['👍', '❤️', '😍', '😂', '😅', '🎉', '👏', '🔥', '💯', '💡', '🙏', '🤗', '🙋', '🤔', '👀', '😮', '😱', '😢', '😡', '👎']

// What the post looks like once the owner's reaction is next.
function withReaction(post: Post, next: Reaction | undefined): Post {
  const tally = new Map((post.counts?.reactions ?? []).map((r) => [r.emoji, r.count]))
  const add = (emoji: string, n: number) => tally.set(emoji, (tally.get(emoji) ?? 0) + n)
  if (post.my_reaction?.public) add(post.my_reaction.emoji, -1)
  if (next?.public) add(next.emoji, 1)
  const reactions = [...tally].filter(([, count]) => count > 0).map(([emoji, count]) => ({ emoji, count }))
  return { ...post, my_reaction: next, counts: { ...post.counts, replies: post.counts?.replies ?? 0, reactions } }
}

export function useReactors(post: Pick<Post, 'url'>, enabled: boolean) {
  const viewer = useViewer()
  return useQuery({
    queryKey: ['reactors', post.url, viewer.owner],
    queryFn: () => call<{ reactors: Reactor[] }>(viewer.owner ? 'reactions_list' : 'public_reactions', { url: post.url }),
    enabled,
    staleTime: 60_000,
    retry: false,
  })
}

const pill = 'inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 text-[13px] tabular-nums transition-colors'

export function Reactions({ post, focus }: { post: Post; focus?: boolean }) {
  const viewer = useViewer()
  const client = useQueryClient()
  const toast = useToast()
  const picker = useRef<HTMLButtonElement>(null)
  const [picking, setPicking] = useState(false)
  // The choices about a private reaction are offered right after reacting,
  // and later when its mark is pressed.
  const [choosing, setChoosing] = useState(false)
  const mine = post.my_reaction
  // Reacting to one's own post says nothing to anyone.
  const canReact = viewer.owner && !post.mine

  const react = async (emoji: string, makePublic = false) => {
    setPicking(false)
    const next = emoji ? { emoji, public: makePublic || !!mine?.public } : undefined
    setChoosing(!!next && !next.public)
    patchPost(client, post.url, (p) => withReaction(p, next))
    try {
      await call('react', { url: post.url, emoji, public: makePublic })
      client.invalidateQueries({ queryKey: ['reactors', post.url] })
    } catch (err) {
      patchPost(client, post.url, (p) => withReaction(p, mine))
      toast(errorMessage(err))
    }
  }

  return (
    <>
      {canReact && (
        <button
          ref={picker}
          type="button"
          aria-label={t.reactions.react}
          title={t.reactions.react}
          aria-haspopup="dialog"
          aria-expanded={picking}
          onClick={() => setPicking((v) => !v)}
          className={cx('inline-flex size-8 items-center justify-center rounded-full transition-colors hover:bg-accent-soft hover:text-accent', picking ? 'bg-accent-soft text-accent' : 'text-muted')}
        >
          <SmilePlus className="size-[18px]" />
        </button>
      )}
      {picking && picker.current && (
        <Popover anchor={picker.current} onClose={() => setPicking(false)} label={t.reactions.pick} className="grid grid-cols-5 gap-1 p-2">
          {emojis.map((emoji) => (
            <button
              key={emoji}
              type="button"
              aria-label={t.reactions.reactWith(emoji)}
              aria-pressed={mine?.emoji === emoji}
              onClick={() => react(mine?.emoji === emoji ? '' : emoji)}
              className={cx('flex size-10 items-center justify-center rounded-xl text-[22px] leading-none transition-colors hover:bg-sunken', mine?.emoji === emoji && 'bg-accent-soft')}
            >
              {emoji}
            </button>
          ))}
        </Popover>
      )}

      {(post.counts?.reactions ?? []).map((r) => (
        <Tally key={r.emoji} post={post} emoji={r.emoji} count={r.count} mine={!!mine?.public && mine.emoji === r.emoji} onPress={canReact ? () => react(mine?.emoji === r.emoji && mine.public ? '' : r.emoji) : undefined} />
      ))}

      {mine && !mine.public && (
        <button
          type="button"
          title={t.reactions.onlyAuthor}
          aria-label={t.reactions.yours(mine.emoji)}
          onClick={() => setChoosing((v) => !v)}
          className={cx(pill, 'border border-dashed border-muted/60 text-muted hover:bg-sunken')}
        >
          <span className="text-[15px] leading-none">{mine.emoji}</span>
          <Lock className="size-3" />
        </button>
      )}
      {mine && !mine.public && (choosing || focus) && (
        <span className="inline-flex items-center text-[13px]">
          <button
            type="button"
            title={t.reactions.makePublicHint}
            onClick={() => react(mine.emoji, true)}
            className="h-7 rounded-full px-2 font-medium text-accent hover:underline"
          >
            {t.reactions.makePublic}
          </button>
          <button type="button" onClick={() => react('')} className="h-7 rounded-full px-2 text-muted hover:text-ink hover:underline">
            {t.common.remove}
          </button>
        </span>
      )}

      {!!post.counts?.private && (
        <span className="inline-flex items-center gap-1.5 px-1 text-[13px] text-muted">
          <Lock className="size-3" /> {t.reactions.privateCount(post.counts.private)}
        </span>
      )}
    </>
  )
}

// What became of checking a reaction with the person's own instance, unless it was confirmed.
const doubt = (r: Reactor) => (r.unconfirmed ? t.common.verificationFailed : r.unverifiable ? t.common.notVerifiable : undefined)

function Tally({ post, emoji, count, mine, onPress }: { post: Post; emoji: string; count: number; mine: boolean; onPress?: () => void }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const timer = useRef(0)
  const reactors = useReactors(post, !!anchor)
  useEffect(() => () => window.clearTimeout(timer.current), [])
  const who = (reactors.data?.reactors ?? []).filter((r) => r.emoji === emoji && !r.private)
  const confirmed = who.filter((r) => !doubt(r)).map((r) => r.person)
  const doubted = [t.common.verificationFailed, t.common.notVerifiable].map((label) => [label, who.filter((r) => doubt(r) === label).map((r) => r.person)] as const)
  const show = (event: React.SyntheticEvent<HTMLElement>, delay: number) => {
    const el = event.currentTarget
    timer.current = window.setTimeout(() => setAnchor(el), delay)
  }
  const hide = () => {
    window.clearTimeout(timer.current)
    setAnchor(null)
  }
  const shape = cx(pill, 'border', mine ? 'border-accent bg-accent-soft text-accent' : 'border-transparent bg-ink/5 text-soft', onPress && !mine && 'hover:bg-ink/10')
  const inner = (
    <>
      <span className="text-[15px] leading-none">{emoji}</span>
      {count}
      {anchor && who.length > 0 && (
        <Popover anchor={anchor} align="center" className="max-w-64 px-3 py-1.5 text-[13px] text-ink">
          {confirmed.length > 0 && <div>{names(confirmed, 8)}</div>}
          {doubted.map(
            ([label, people]) =>
              people.length > 0 && (
                <div key={label} className="text-muted">
                  {t.reactions.marked(label, names(people, 8))}
                </div>
              ),
          )}
        </Popover>
      )}
    </>
  )
  // A touch also reports entering; there the names are on the post's page.
  const hover = {
    onPointerEnter: (event: React.PointerEvent<HTMLElement>) => event.pointerType === 'mouse' && show(event, 250),
    onPointerLeave: hide,
  }
  if (!onPress) {
    return (
      <span className={shape} {...hover}>
        {inner}
      </span>
    )
  }
  return (
    <button type="button" aria-label={`${emoji} ${count}`} aria-pressed={mine} onClick={onPress} className={shape} {...hover}>
      {inner}
    </button>
  )
}

// People with what they reacted with; those only the owner can see come last.
export function ReactorLine({ reactors, size = 30, limit = 5 }: { reactors: Reactor[]; size?: number; limit?: number }) {
  const open = reactors.filter((r) => !r.private)
  const hidden = reactors.filter((r) => r.private)
  // A single "+1" would take the place of the person it stands for.
  const cut = (list: Reactor[], max: number) => (list.length > max + 1 ? list.slice(0, max) : list)
  const faces = (list: Reactor[]) => {
    const shown = cut(list, limit)
    return (
      <>
        {shown.map((r) => (
          <span key={r.person.domain} className={cx('relative shrink-0', doubt(r) && 'opacity-40')} title={doubt(r) ? t.reactions.markedName(displayName(r.person), doubt(r)!) : displayName(r.person)}>
            <Avatar person={r.person} size={size} />
            <span className="absolute -right-2 -bottom-1 text-[14px] leading-none">{r.emoji}</span>
          </span>
        ))}
        {list.length > shown.length && <span className="text-[13px] text-muted">+{list.length - shown.length}</span>}
      </>
    )
  }
  return (
    <span className="flex flex-wrap items-center gap-x-3.5 gap-y-2">
      {faces(open)}
      {hidden.length > 0 && (
        <span className="inline-flex items-center gap-1.5 text-[13px] text-muted">
          <Lock className="size-3" /> {t.common.onlyYou}
        </span>
      )}
      {faces(hidden)}
    </span>
  )
}

// Who reacted, on the post's own page, where there may be no pointer to hover with.
export function ReactorSummary({ post }: { post: Post }) {
  const [open, setOpen] = useState(false)
  const any = !!post.counts && ((post.counts.reactions?.length ?? 0) > 0 || !!post.counts.private)
  const query = useReactors(post, any)
  const reactors = query.data?.reactors ?? []
  if (!any || reactors.length === 0) return null
  return (
    <>
      <button type="button" onClick={() => setOpen(true)} className="flex w-full flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-line px-4 py-3 text-left transition-colors hover:bg-sunken/50">
        <ReactorLine reactors={reactors} size={24} />
        <span className="text-[13px] text-muted">{t.post.reacted(names(reactors.map((r) => r.person)))}</span>
      </button>
      <Dialog open={open} onClose={() => setOpen(false)} title={t.reactions.title} half>
        {query.isLoading ? (
          <Loading />
        ) : (
          <ul className="space-y-3">
            {reactors.map((r) => (
              <li key={r.person.domain}>
                <PersonAnchor person={r.person}>
                  <PersonLine
                    person={r.person}
                    trailing={
                      <span className="inline-flex items-center gap-2 text-[13px] text-muted">
                        {r.private && (
                          <>
                            <Lock className="size-3" /> {t.common.onlyYou}
                          </>
                        )}
                        {doubt(r) && <span title={r.unconfirmed ? t.reactions.unconfirmedHint : t.common.unreachableHint}>{doubt(r)}</span>}
                        <span className="text-xl leading-none">{r.emoji}</span>
                      </span>
                    }
                  />
                </PersonAnchor>
              </li>
            ))}
          </ul>
        )}
      </Dialog>
    </>
  )
}
