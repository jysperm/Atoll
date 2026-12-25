import { useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { urlAt } from '../lib/format'
import { t } from '../lib/i18n'
import { useViewer } from '../lib/viewer'
import { ThreadView, useThread } from '../components/ThreadView'
import { IconButton, PageHeader } from '../components/ui'

export function ThreadPage() {
  const viewer = useViewer()
  const navigate = useNavigate()
  const params = useParams()
  const url = urlAt(viewer.baseURL, 'posts', params.id ?? '', params.domain)
  const home = viewer.owner ? '/timeline' : viewer.profilePath
  const title = useThread(url, false).data?.post.title
  return (
    <>
      <PageHeader
        title={title || t.post.post}
        back={
          <IconButton label={t.common.back} className="-ml-2" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate(home))}>
            <ArrowLeft className="size-5" />
          </IconButton>
        }
      />
      <ThreadView key={url} url={url} onGone={() => navigate(home)} />
    </>
  )
}
