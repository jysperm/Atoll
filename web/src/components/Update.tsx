import { useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { releasesURL, useViewer } from '../lib/viewer'
import { Dialog, IconButton } from './ui'

// How to update, by what manages this copy of Atoll (ATOLL_MANAGED_BY, set by
// the packages and the image). Atoll never updates itself: on a server that is
// the package manager's job, or the owner's.
function updateWay(managedBy: string | undefined, update: string | undefined): { text: string; command?: string } | undefined {
  switch (managedBy) {
    case 'apt':
      return { text: 'Atoll was installed with apt. To update it, run this on the server:', command: 'sudo apt update && sudo apt upgrade' }
    case 'dnf':
      return { text: 'Atoll was installed with dnf. To update it, run this on the server:', command: 'sudo dnf upgrade' }
    case 'docker':
      return { text: 'Atoll runs in Docker. With Docker Compose, run this where its compose.yaml is:', command: 'docker compose pull && docker compose up -d' }
    case 'railway':
      return { text: 'Atoll runs on Railway. Open your service in Railway and click Redeploy to pull the latest image.' }
    case 'fly':
      return {
        text: 'Atoll runs on Fly.io. To update it, run this where its fly.toml is:',
        command: `fly deploy --image jysperm/atoll:${update || 'latest'}`,
      }
    case 'hosted':
      return { text: 'Your Atoll is hosted for you. Your host takes care of updates.' }
  }
}

const link = 'text-[14px] font-medium text-accent hover:underline'

export function UpdateDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { update, managedBy } = useViewer()
  const way = updateWay(managedBy, update)
  return (
    <Dialog open={open} onClose={onClose} title={update ? `Atoll ${update} is available` : 'Update Atoll'}>
      {way ? (
        <>
          <p className="text-[14px] text-soft">{way.text}</p>
          {way.command && <Command value={way.command} />}
        </>
      ) : (
        <p className="text-[14px] text-soft">Replace the binary with the one from the new release and restart Atoll.</p>
      )}
      <div className="mt-4 flex justify-between gap-4">
        <a href={update ? `${releasesURL}/tag/v${update}` : releasesURL} target="_blank" rel="noopener noreferrer" className={link}>
          What’s new
        </a>
        {!way && (
          <a href="https://atoll.land/docs/getting-started#update" target="_blank" rel="noopener noreferrer" className={link}>
            How to update
          </a>
        )}
      </div>
    </Dialog>
  )
}

// A command with a copy button inside its box, level with its first line.
function Command({ value }: { value: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="mt-3 flex items-start gap-1 rounded-xl border border-line bg-sunken py-1 pr-1 pl-3">
      <code className="min-w-0 flex-1 py-1.5 font-mono text-[13px] leading-5 break-words">{value}</code>
      <IconButton
        label={copied ? 'Copied' : 'Copy'}
        onClick={async () => {
          await navigator.clipboard?.writeText(value)
          setCopied(true)
          setTimeout(() => setCopied(false), 1600)
        }}
        className="size-8 rounded-lg hover:bg-line/60"
      >
        {copied ? <Check className="size-4 text-accent" /> : <Copy className="size-4" />}
      </IconButton>
    </div>
  )
}

// "Update Atoll", where something needs a later version: opens the dialog.
export function UpdateLink() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" onClick={() => setOpen(true)} className="font-medium text-accent hover:underline">
        Update Atoll
      </button>
      <UpdateDialog open={open} onClose={() => setOpen(false)} />
    </>
  )
}
