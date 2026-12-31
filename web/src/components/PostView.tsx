import { useState } from 'react'
import { MessageCircle, MessagesSquare } from 'lucide-react'
import { useChat } from '../lib/chat'
import { names } from '../lib/format'
import { t } from '../lib/i18n'
import { useViewer } from '../lib/viewer'
import { ChatView } from './ChatView'
import { ThreadView, useThread } from './ThreadView'
import { IconButton } from './ui'

export type PostViewName = 'chat' | 'post'

// How a post is shown: with the replies to it, or as part of a chat, which is
// where private conversations open.
export function usePostView(url: string, preset?: PostViewName) {
  const viewer = useViewer()
  const [chosen, choose] = useState(preset)
  const thread = useThread(url, viewer.owner)
  const view: PostViewName = !viewer.owner ? 'post' : (chosen ?? (thread.data?.private_conversation ? 'chat' : 'post'))
  const chat = useChat(url, view === 'chat')
  const title = view === 'post' ? thread.data?.post.title : thread.data?.private_conversation && chat.data?.with.length ? names(chat.data.with) : undefined
  return { view, choose, chosen, title: title || t.post.post, ready: viewer.owner && !!thread.data }
}

export function PostViewButton({ view, onChange }: { view: PostViewName; onChange: (view: PostViewName) => void }) {
  return view === 'chat' ? (
    <IconButton label={t.chat.asPost} onClick={() => onChange('post')}>
      <MessageCircle className="size-4.5" />
    </IconButton>
  ) : (
    <IconButton label={t.chat.asChat} onClick={() => onChange('chat')}>
      <MessagesSquare className="size-4.5" />
    </IconButton>
  )
}

export function PostView({ url, view, onGone }: { url: string; view: PostViewName; onGone: () => void }) {
  return view === 'chat' ? <ChatView url={url} /> : <ThreadView url={url} onGone={onGone} />
}
