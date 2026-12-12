import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { useViewer } from '../lib/viewer'
import { ThreadView, useThread } from '../components/ThreadView'
import { IconButton, PageHeader } from '../components/ui'

export function ThreadPage() {
  const viewer = useViewer()
  const navigate = useNavigate()
  const params = useParams()
  const [search] = useSearchParams()
  const id = params.id ? `${viewer.baseURL}/p/${params.id}` : (search.get('id') ?? '')
  const home = viewer.owner ? '/home' : '/'
  const title = useThread(id, false).data?.post.title
  return (
    <>
      <PageHeader
        title={title || 'Post'}
        back={
          <IconButton label="Back" className="-ml-2" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate(home))}>
            <ArrowLeft className="size-5" />
          </IconButton>
        }
      />
      <ThreadView key={id} id={id} onGone={() => navigate(home)} />
    </>
  )
}
