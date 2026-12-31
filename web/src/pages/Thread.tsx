import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { cx, urlAt } from '../lib/format'
import { t } from '../lib/i18n'
import { useViewer } from '../lib/viewer'
import { PostView, PostViewButton, usePostView, type PostViewName } from '../components/PostView'
import { IconButton, PageHeader, useKeyboard } from '../components/ui'

export function ThreadPage() {
  const viewer = useViewer()
  const params = useParams()
  const url = urlAt(viewer.baseURL, 'posts', params.id ?? '', params.domain)
  return <PostPage key={url} url={url} />
}

function PostPage({ url }: { url: string }) {
  const viewer = useViewer()
  const navigate = useNavigate()
  const typing = useKeyboard()
  const [search, setSearch] = useSearchParams()
  const asked = search.get('view')
  const { view, choose, title, ready } = usePostView(url, asked === 'chat' || asked === 'post' ? asked : undefined)
  const home = viewer.owner ? '/timeline' : viewer.profilePath
  const change = (next: PostViewName) => {
    choose(next)
    setSearch({ view: next }, { replace: true })
  }
  return (
    // A chat is as high as the window, with the input at its bottom: above the
    // bar on phones, which is not there while typing.
    <div className={cx(view === 'chat' && '-mb-20 flex min-h-dvh flex-col md:-mb-10 md:pb-0', view === 'chat' && !typing && 'pb-[calc(3.25rem+env(safe-area-inset-bottom))]')}>
      <PageHeader
        title={title}
        back={
          <IconButton label={t.common.back} className="-ml-2" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate(home))}>
            <ArrowLeft className="size-5" />
          </IconButton>
        }
      >
        {ready && <PostViewButton view={view} onChange={change} />}
      </PageHeader>
      <PostView url={url} view={view} onGone={() => navigate(home)} />
    </div>
  )
}
