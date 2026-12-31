import { useState } from 'react'
import { Bot, Trash2 } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName } from '../lib/format'
import { t } from '../lib/i18n'
import { useContentLinks } from '../lib/side'
import type { AgentDraft } from '../lib/types'
import { Button, ErrorNote, IconButton, Spinner, Textarea, useToast } from './ui'

// DraftReview is an answer by the owner's agent, for them to send as it is,
// change first, or drop.
export function DraftReview({ draft, className }: { draft: AgentDraft; className?: string }) {
  const refresh = useRefresh()
  const toast = useToast()
  const onContentClick = useContentLinks()
  const [text, setText] = useState<string | null>(null)
  const [busy, setBusy] = useState<'send' | 'discard'>()
  const [error, setError] = useState('')
  const run = async (what: 'send' | 'discard') => {
    setBusy(what)
    setError('')
    try {
      if (what === 'send') await call('agent_draft_send', { url: draft.post.url, content: text ?? undefined })
      else await call('agent_draft_discard', { url: draft.post.url })
      if (what === 'send') toast(t.post.replyPosted)
      await refresh()
    } catch (err) {
      setError(errorMessage(err))
      setBusy(undefined)
    }
  }
  return (
    <div className={cx('rounded-2xl border border-dashed border-accent/50 bg-surface px-3.5 py-2.5', className)}>
      <p className="mb-1.5 flex items-start gap-1.5 text-[13px] font-medium text-accent">
        <Bot className="mt-0.5 size-3.5 shrink-0" aria-hidden /> {t.ask.draft(displayName(draft.post.author))}
      </p>
      {text === null ? (
        <div className="content" onClick={onContentClick} dangerouslySetInnerHTML={{ __html: draft.html ?? '' }} />
      ) : (
        <Textarea value={text} onChange={(event) => setText(event.target.value)} autoFocus aria-label={t.post.edit} className="field-sizing-content max-h-80 min-h-20 resize-none!" />
      )}
      <ErrorNote className="mt-2">{error}</ErrorNote>
      <div className="mt-2.5 flex items-center gap-2">
        <Button size="sm" variant="primary" busy={busy === 'send'} disabled={!!busy || text?.trim() === ''} onClick={() => run('send')}>
          {t.chat.send}
        </Button>
        <Button size="sm" disabled={!!busy} onClick={() => setText(text === null ? draft.content : null)}>
          {text === null ? t.post.edit : t.common.cancel}
        </Button>
        <IconButton label={t.ask.discard} disabled={!!busy} onClick={() => run('discard')} className="ml-auto size-8">
          {busy === 'discard' ? <Spinner className="size-4" /> : <Trash2 className="size-4" />}
        </IconButton>
      </div>
    </div>
  )
}
