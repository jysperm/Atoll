import { StrictMode, useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import './index.css'
import { ApiError, errorMessage, useSession } from './lib/api'
import { followInstance, loadLanguage, t } from './lib/i18n'
import { onWorker, showBadge, usePushHere } from './lib/push'
import { SideProvider } from './lib/side'
import { countInTab } from './lib/title'
import { ViewerContext, type Viewer } from './lib/viewer'
import { OwnerOnly, Panel, SiteLayout } from './components/Layout'
import { Button, ErrorNote, Spinner, ToastProvider } from './components/ui'
import { ConsentPage, LoginPage, SetupPage } from './pages/Auth'
import { CollectionPage } from './pages/Collection'
import { DiscoverPage } from './pages/Discover'
import { GroupPage } from './pages/Group'
import { GroupsPage, ManageGroupsPage } from './pages/Groups'
import { TimelinePage } from './pages/Timeline'
import { InsightsPage } from './pages/Insights'
import { NotificationsPage } from './pages/Notifications'
import { PeoplePage, PersonPage } from './pages/People'
import { ProfilePage } from './pages/Profile'
import { SettingsPage } from './pages/Settings'
import { ThreadPage } from './pages/Thread'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 20_000,
      // What the browser takes for being offline says nothing about reaching an
      // instance on the same computer or network, and would hold requests back.
      networkMode: 'always',
      refetchOnReconnect: true,
      // Asking again does not help when the answer was "no".
      retry: (count, error) => !(error instanceof ApiError && error.status >= 400 && error.status < 500) && count < 2,
    },
  },
})

// Lets the owner put the interface on the home screen as an app. Visitors have
// no use for one that opens the timeline.
function offerApp() {
  if (document.querySelector('link[rel=manifest]')) return
  const link = document.createElement('link')
  link.rel = 'manifest'
  link.href = '/assets/manifest.webmanifest'
  document.head.append(link)
}

// The page of a visitor has the owner's avatar here, and signing in does not load another.
function showMark() {
  document.querySelector('link[rel=icon]')?.setAttribute('href', '/icon-64.png')
  document.querySelector('link[rel=apple-touch-icon]')?.setAttribute('href', '/icon-192.png')
}

function App() {
  const session = useSession()
  const owner = session.data?.owner
  useEffect(() => {
    if (!owner) return
    followInstance()
    showMark()
    offerApp()
  }, [owner])
  usePushHere(!!owner)
  const unread = session.data?.unread
  useEffect(() => {
    if (unread !== undefined) showBadge(unread)
    countInTab(unread ?? 0)
  }, [unread])
  // Only the number: a list open in the background would mark what the owner has not seen as read.
  useEffect(() => onWorker('pushed', () => void queryClient.invalidateQueries({ queryKey: ['session'] })), [])

  if (session.isLoading) {
    return (
      <div className="flex min-h-dvh items-center justify-center">
        <Spinner />
      </div>
    )
  }
  if (!session.data) {
    return (
      <Panel title={t.errors.notAnswering}>
        <ErrorNote>{errorMessage(session.error)}</ErrorNote>
        <Button className="mt-4 w-full" onClick={() => session.refetch()}>
          {t.errors.tryAgain}
        </Button>
      </Panel>
    )
  }

  const data = session.data
  const viewer: Viewer = {
    owner: data.owner,
    noAuth: data.no_auth,
    setup: data.setup && !data.no_auth,
    domain: data.domain,
    baseURL: data.base_url,
    profilePath: data.profile_path || '/',
    profile: data.profile,
    unread: data.unread ?? 0,
    version: data.version,
    // An owner whose instance someone else hosts cannot act on a new release.
    update: data.managed_by === 'hosted' ? undefined : data.update,
    managedBy: data.managed_by,
    agentsProactive: !!data.agents?.proactive,
    agentsListen: !!data.agents?.proactive && data.agents.connected,
  }
  return (
    <ViewerContext.Provider value={viewer}>
      <SideProvider>
        <Routes>
          <Route path="/setup" element={<SetupPage />} />
          <Route path="/login" element={<LoginPage />} />
          <Route path="/oauth/authorize" element={<ConsentPage />} />

          <Route element={<SiteLayout />}>
            <Route path={viewer.profilePath} element={<ProfilePage />} />
            <Route path="/posts/:id" element={<ThreadPage />} />
            <Route path="/groups/:slug" element={<GroupPage />} />
            <Route path="/groups/:slug/about" element={<GroupPage about />} />
            <Route path="/collections/:id" element={<CollectionPage />} />
          </Route>

          <Route element={<OwnerOnly />}>
            <Route path="/timeline" element={<TimelinePage />} />
            <Route path="/discover" element={<DiscoverPage />} />
            <Route path="/notifications" element={<NotificationsPage />} />
            <Route path="/groups" element={<GroupsPage />} />
            <Route path="/manage-groups" element={<ManageGroupsPage />} />
            <Route path="/people" element={<PeoplePage />} />
            <Route path="/people/:domain" element={<PersonPage />} />
            <Route path="/people/:domain/posts/:id" element={<ThreadPage />} />
            <Route path="/people/:domain/groups/:slug" element={<GroupPage />} />
            <Route path="/people/:domain/groups/:slug/about" element={<GroupPage about />} />
            <Route path="/people/:domain/collections/:id" element={<CollectionPage />} />
            <Route path="/insights" element={<InsightsPage />} />
            <Route path="/settings" element={<SettingsPage />} />
          </Route>

          <Route path="*" element={<Navigate to={viewer.profilePath} replace />} />
        </Routes>
      </SideProvider>
    </ViewerContext.Provider>
  )
}

await loadLanguage()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <ToastProvider>
          <App />
        </ToastProvider>
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
)
