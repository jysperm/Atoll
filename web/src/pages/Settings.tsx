import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { closestCenter, DndContext, KeyboardSensor, PointerSensor, useSensor, useSensors, type DragEndEvent } from '@dnd-kit/core'
import { restrictToParentElement, restrictToVerticalAxis } from '@dnd-kit/modifiers'
import { arrayMove, SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { AtSign, Bot, Camera, Check, ChevronDown, Copy, GripVertical, KeyRound, Plus, Trash2, Users, X } from 'lucide-react'
import { call, errorMessage, request, upload } from '../lib/api'
import { commonLanguages, definedFields, fieldName, languageName, timeZones } from '../lib/details'
import { cx, fullTime, plural, timeAgo } from '../lib/format'
import { useDiscovery } from '../lib/discovery'
import type { Agent, AudienceKind, Credential, Credentials, CurationState, Detail, DiscoveryState, Group, Profile } from '../lib/types'
import { releasesURL, useViewer } from '../lib/viewer'
import { passkeysSupported, registerPasskey } from '../lib/webauthn'
import { DownloadProgress } from '../components/DownloadProgress'
import { AudienceIcon } from '../components/Composer'
import { UpdateDialog } from '../components/Update'
import { Avatar, Button, Confirm, Dialog, ErrorNote, ExpBadge, Field, IconButton, Input, Loading, Menu, PageHeader, Section, Select, Textarea, useToast } from '../components/ui'

export function SettingsPage() {
  useEffect(() => {
    if (location.hash) document.getElementById(location.hash.slice(1))?.scrollIntoView()
  }, [])
  return (
    <>
      <PageHeader title="Settings" />
      <ProfileSection />
      <DetailsSection />
      <DiscoverySection />
      <AgentsSection />
      <PasskeysSection />
      <MoveSection />
      <SessionSection />
      <VersionNote />
    </>
  )
}

function ProfileSection() {
  const viewer = useViewer()
  const client = useQueryClient()
  const toast = useToast()
  const fileInput = useRef<HTMLInputElement>(null)
  const [name, setName] = useState(viewer.profile.name)
  const [summary, setSummary] = useState(viewer.profile.summary)
  const [showFollowing, setShowFollowing] = useState(!!viewer.profile.show_following)
  const [avatar, setAvatar] = useState<{ id: string; url: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState('')

  const changed = name !== viewer.profile.name || summary !== viewer.profile.summary || showFollowing !== !!viewer.profile.show_following || avatar !== null
  const save = async () => {
    setBusy(true)
    setError('')
    try {
      await call<Profile>('profile_update', { name: name.trim(), summary: summary.trim(), show_following: showFollowing, ...(avatar ? { avatar: avatar.id } : {}) })
      setAvatar(null)
      await Promise.all([client.invalidateQueries({ queryKey: ['session'] }), client.invalidateQueries({ queryKey: ['public'] })])
      toast('Profile saved')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  const pick = async (file: File) => {
    setUploading(true)
    setError('')
    try {
      const media = await upload(file)
      setAvatar({ id: media.id!, url: media.url })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setUploading(false)
    }
  }

  return (
    <Section title="Profile" description="Shown on your site and to everyone who follows you.">
      <div className="flex items-start gap-5">
        <button type="button" onClick={() => fileInput.current?.click()} className="group relative shrink-0 rounded-full" aria-label="Change avatar" disabled={uploading}>
          <Avatar person={{ ...viewer.profile, avatar: avatar?.url ?? viewer.profile.avatar }} size={80} />
          <span className="absolute inset-0 flex items-center justify-center rounded-full bg-black/45 text-white opacity-0 transition-opacity group-hover:opacity-100">
            <Camera className="size-5" />
          </span>
        </button>
        <input
          ref={fileInput}
          type="file"
          hidden
          accept="image/jpeg,image/png,image/gif,image/webp"
          onChange={(event) => {
            if (event.target.files?.[0]) pick(event.target.files[0])
            event.target.value = ''
          }}
        />
        <div className="min-w-0 flex-1 space-y-4">
          <Field label="Name">
            <Input value={name} onChange={(event) => setName(event.target.value)} maxLength={100} />
          </Field>
          <Field label="About you">
            <Textarea value={summary} onChange={(event) => setSummary(event.target.value)} rows={3} maxLength={500} />
          </Field>
          <label className="flex cursor-pointer items-start gap-3">
            <input type="checkbox" className="mt-1 accent-(--color-accent)" checked={showFollowing} onChange={(event) => setShowFollowing(event.target.checked)} />
            <span>
              <span className="block text-sm font-medium">Show who I follow</span>
              <span className="block text-[13px] text-muted">Otherwise others only see how many. People you follow quietly are never shown or counted.</span>
            </span>
          </label>
          <ErrorNote>{error}</ErrorNote>
          <Button variant="primary" busy={busy || uploading} disabled={!changed || !name.trim()} onClick={save}>
            Save profile
          </Button>
        </div>
      </div>
    </Section>
  )
}

const audienceNames: Record<AudienceKind, string> = {
  public: 'Everyone',
  following: 'People I follow',
  direct: 'Specific people',
  group: 'A group’s members',
}

// A field of the owner's own is named after its label where that can be
// written in the letters a field allows, and is otherwise made up.
function customField(label: string): string {
  const slug = label
    .normalize('NFKD')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 38)
  return 'x-' + (slug || Math.random().toString(36).slice(2, 8))
}

interface Row extends Detail {
  key: number
  custom: boolean
}

function DetailsSection() {
  const saved = useQuery({ queryKey: ['details', 'edit'], queryFn: () => call<{ details: Detail[] }>('profile_details_get') })
  return (
    <Section title="Details" description="Facts such as where you live or work, shown on your profile in this order. You choose who can see each one.">
      {saved.isLoading ? <Loading /> : saved.isError ? <ErrorNote>{errorMessage(saved.error)}</ErrorNote> : <DetailsEditor initial={saved.data!.details} />}
    </Section>
  )
}

function DetailsEditor({ initial }: { initial: Detail[] }) {
  const client = useQueryClient()
  const toast = useToast()
  const nextKey = useRef(1)
  const toRows = (details: Detail[]) => details.map((d) => ({ ...d, key: nextKey.current++, custom: !definedFields.some((f) => f.field === d.field) }))
  const [rows, setRows] = useState<Row[]>(() => toRows(initial))
  const [focus, setFocus] = useState(0)
  const [changed, setChanged] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const needGroups = rows.some((r) => r.audience === 'group')
  const groups = useQuery({ queryKey: ['group', 'list'], queryFn: () => call<{ groups: Group[] }>('group_list'), enabled: needGroups })
  const joined = (groups.data?.groups ?? []).filter((g) => g.mine || g.status === 'active')

  const edit = (change: (current: Row[]) => Row[]) => {
    setRows(change)
    setChanged(true)
  }
  const update = (key: number, patch: Partial<Row>) => edit((current) => current.map((r) => (r.key === key ? { ...r, ...patch } : r)))
  const sensors = useSensors(
    // A few pixels of movement first, so that a click on the handle is not a drag.
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )
  const drop = ({ active, over }: DragEndEvent) => {
    document.body.classList.remove('dragging')
    if (!over || active.id === over.id) return
    edit((current) => arrayMove(current, current.findIndex((r) => r.key === active.id), current.findIndex((r) => r.key === over.id)))
  }
  const add = (field: string) => {
    const key = nextKey.current++
    edit((current) => [...current, { key, field, label: '', value: '', custom: field === '' }])
    setFocus(key)
  }
  const save = async () => {
    setBusy(true)
    setError('')
    try {
      const details = rows
        .filter((r) => r.value.trim())
        .map(({ field, label, value, audience, to, audience_group, custom }) => ({
          field: custom && !field.startsWith('x-') ? customField(label ?? '') : field,
          label: custom ? label : undefined,
          value: value.trim(),
          audience,
          to: audience === 'direct' ? to : undefined,
          audience_group: audience === 'group' ? audience_group : undefined,
        }))
      const result = await call<{ details: Detail[] }>('profile_details_set', { details })
      setRows(toRows(result.details))
      setChanged(false)
      await Promise.all([client.invalidateQueries({ queryKey: ['details'] }), client.invalidateQueries({ queryKey: ['public'] })])
      toast('Details saved')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const suggestions = definedFields.filter((f) => !rows.some((r) => r.field === f.field))
  return (
    <div className="space-y-4">
      {rows.length > 0 && (
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          modifiers={[restrictToVerticalAxis, restrictToParentElement]}
          onDragStart={() => document.body.classList.add('dragging')}
          onDragCancel={() => document.body.classList.remove('dragging')}
          onDragEnd={drop}
        >
          <SortableContext items={rows.map((r) => r.key)} strategy={verticalListSortingStrategy}>
            <div className="space-y-2">
              {rows.map((row) => (
                <DetailRow
                  key={row.key}
                  row={row}
                  focus={row.key === focus}
                  groups={joined}
                  onChange={(patch) => update(row.key, patch)}
                  onRemove={() => edit((current) => current.filter((r) => r.key !== row.key))}
                />
              ))}
            </div>
          </SortableContext>
        </DndContext>
      )}
      <div className="flex flex-wrap items-center gap-1.5">
        {suggestions.map((f) => (
          <button
            key={f.field}
            type="button"
            onClick={() => add(f.field)}
            className="inline-flex h-8 items-center gap-1 rounded-full border border-dashed border-line px-3 text-[13px] text-soft transition-colors hover:border-solid hover:bg-sunken hover:text-ink"
          >
            <Plus className="size-3.5" aria-hidden />
            {f.name}
          </button>
        ))}
        <Button size="sm" variant="ghost" onClick={() => add('')}>
          <Plus className="size-3.5" aria-hidden /> Custom
        </Button>
        {/* Any of Atoll's fields, also one already given. */}
        <Menu label="Add a detail" text align="start" items={definedFields.map((f) => ({ label: f.name, onSelect: () => add(f.field) }))}>
          More <ChevronDown className="size-3.5" aria-hidden />
        </Menu>
      </div>
      <ErrorNote>{error}</ErrorNote>
      <Button variant="primary" busy={busy} disabled={!changed} onClick={save}>
        Save details
      </Button>
    </div>
  )
}

function DetailRow(props: {
  row: Row
  focus: boolean
  groups: Group[]
  onChange: (patch: Partial<Row>) => void
  onRemove: () => void
}) {
  const { row, focus, groups, onChange, onRemove } = props
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({ id: row.key })
  const audience = row.audience ?? (row.field === 'birthday' ? 'following' : 'public')
  return (
    <div
      ref={setNodeRef}
      style={{ transform: CSS.Translate.toString(transform), transition }}
      className={cx(
        // On narrow screens the name takes a line of its own.
        'grid grid-cols-[auto_minmax(0,1fr)_auto_auto] items-center gap-x-2 gap-y-1 rounded-xl bg-surface sm:grid-cols-[auto_10rem_minmax(0,1fr)_auto_auto]',
        isDragging && 'relative z-10 shadow-lg ring-1 ring-line',
      )}
    >
      <button
        ref={setActivatorNodeRef}
        type="button"
        {...attributes}
        {...listeners}
        aria-label={`Move ${row.custom ? row.label || 'this detail' : fieldName(row.field)}`}
        title="Drag to move"
        className={cx(
          'row-span-2 -ml-1.5 flex h-8.5 w-6 touch-none items-center justify-center rounded-md text-muted hover:text-ink sm:row-span-1',
          isDragging ? 'cursor-grabbing' : 'cursor-grab',
        )}
      >
        <GripVertical className="size-4" />
      </button>
      {row.custom ? (
        <Input
          aria-label="Name"
          placeholder="Name"
          className="col-span-3 sm:col-span-1"
          value={row.label ?? ''}
          maxLength={50}
          autoFocus={focus}
          onChange={(event) => onChange({ label: event.target.value })}
        />
      ) : (
        <span className="col-span-3 text-sm text-soft sm:col-span-1">{fieldName(row.field)}</span>
      )}
      <div className="min-w-0">
        <DetailValue row={row} autoFocus={focus && !row.custom} onChange={(value) => onChange({ value })} />
      </div>
      <Menu
        label={`Who can see it: ${audienceNames[audience]}`}
        items={(Object.keys(audienceNames) as AudienceKind[]).map((kind) => ({
          label: audienceNames[kind],
          icon: <AudienceIcon kind={kind} />,
          checked: kind === audience,
          onSelect: () => onChange({ audience: kind }),
        }))}
      >
        <AudienceIcon kind={audience} className="size-4" />
      </Menu>
      <IconButton label="Remove" className="-ml-1.5" onClick={onRemove}>
        <X className="size-4" />
      </IconButton>
      {audience === 'direct' && (
        <div className="col-start-2 flex items-center gap-2 sm:col-start-3">
          <AtSign className="size-4 shrink-0 text-muted" aria-hidden />
          <Input
            aria-label="Domains that can see it"
            placeholder="Who can see it: alice.example, bob.example"
            value={(row.to ?? []).join(', ')}
            onChange={(event) => onChange({ to: event.target.value.split(/[\s,]+/).filter(Boolean) })}
          />
        </div>
      )}
      {audience === 'group' && (
        <div className="col-start-2 flex items-center gap-2 sm:col-start-3">
          <Users className="size-4 shrink-0 text-muted" aria-hidden />
          <Select
            aria-label="Group whose members can see it"
            className="flex-1"
            value={row.audience_group ?? ''}
            onChange={(event) => onChange({ audience_group: event.target.value })}
          >
            <option value="">Choose a group…</option>
            {groups.map((g) => (
              <option key={g.url} value={g.url}>
                {g.name}
              </option>
            ))}
          </Select>
        </div>
      )}
    </div>
  )
}

function DetailValue({ row, autoFocus, onChange }: { row: Row; autoFocus?: boolean; onChange: (value: string) => void }) {
  const placeholder = definedFields.find((f) => f.field === row.field)?.placeholder
  switch (row.field) {
    case 'birthday':
      return <BirthdayInput value={row.value} autoFocus={autoFocus} onChange={onChange} />
    case 'gender': {
      const other = row.value !== 'male' && row.value !== 'female' && row.value !== ''
      // A space stands for words not written yet, and is not saved.
      const choice = other ? 'other' : row.value
      const choose = (v: string) => onChange(v === 'other' ? ' ' : v)
      return (
        <div className="flex gap-2">
          <Select aria-label="Gender" autoFocus={autoFocus} value={choice} onChange={(event) => choose(event.target.value)}>
            <option value="">Choose…</option>
            <option value="female">Female</option>
            <option value="male">Male</option>
            <option value="other">In my own words</option>
          </Select>
          {other && (
            <Input aria-label="Gender, in your own words" className="min-w-0 flex-1" value={row.value.trim()} onChange={(event) => onChange(event.target.value || ' ')} />
          )}
        </div>
      )
    }
    case 'timezone':
      return (
        <>
          <Input
            aria-label="Time zone"
            list="time-zones"
            autoFocus={autoFocus}
            placeholder={Intl.DateTimeFormat().resolvedOptions().timeZone}
            value={row.value}
            onChange={(event) => onChange(event.target.value)}
          />
          <datalist id="time-zones">
            {timeZones().map((zone) => (
              <option key={zone} value={zone} />
            ))}
          </datalist>
        </>
      )
    case 'language':
      return (
        <>
          <Input aria-label="Language" list="languages" autoFocus={autoFocus} placeholder="en, pt-BR…" value={row.value} onChange={(event) => onChange(event.target.value)} />
          <datalist id="languages">
            {commonLanguages.map((tag) => (
              <option key={tag} value={tag}>
                {languageName(tag)}
              </option>
            ))}
          </datalist>
        </>
      )
    default:
      return (
        <Input
          aria-label={row.custom ? 'Value' : fieldName(row.field)}
          type={row.field === 'link' ? 'url' : 'text'}
          autoFocus={autoFocus}
          placeholder={placeholder}
          value={row.value}
          maxLength={300}
          onChange={(event) => onChange(event.target.value)}
        />
      )
  }
}

const monthNames = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']

// A birthday is a year, a month and day, or both: 1990, --05-14 or 1990-05-14.
function BirthdayInput({ value, autoFocus, onChange }: { value: string; autoFocus?: boolean; onChange: (value: string) => void }) {
  // A year being typed has fewer than four digits; saving tells if it is still short.
  const m = /^(\d{1,4})?(?:-?-(\d{2})-(\d{2}))?$/.exec(value)
  const [year, month, day] = [m?.[1] ?? '', m?.[2] ?? '', m?.[3] ?? '']
  const set = (y: string, mo: string, d: string) => {
    const date = mo && d ? `${mo}-${d}` : ''
    onChange(y && date ? `${y}-${date}` : date ? `--${date}` : y)
  }
  return (
    <div className="flex gap-2">
      <Select aria-label="Month" autoFocus={autoFocus} className="min-w-0 flex-[3]" value={month} onChange={(event) => set(year, event.target.value, day || (event.target.value ? '01' : ''))}>
        <option value="">Month</option>
        {monthNames.map((name, i) => (
          <option key={name} value={String(i + 1).padStart(2, '0')}>
            {name}
          </option>
        ))}
      </Select>
      <Select aria-label="Day" className="min-w-0 flex-[2]" value={day} onChange={(event) => set(year, month || (event.target.value ? '01' : ''), event.target.value)}>
        <option value="">Day</option>
        {Array.from({ length: 31 }, (_, i) => String(i + 1).padStart(2, '0')).map((d) => (
          <option key={d} value={d}>
            {Number(d)}
          </option>
        ))}
      </Select>
      <Input
        aria-label="Year"
        className="min-w-0 flex-[2]"
        inputMode="numeric"
        placeholder="Year"
        maxLength={4}
        value={year}
        onChange={(event) => set(event.target.value.replace(/\D/g, ''), month, day)}
      />
    </div>
  )
}

function MoveSection() {
  const viewer = useViewer()
  const client = useQueryClient()
  const toast = useToast()
  const savedTo = viewer.profile.moved_to ?? ''
  const savedFrom = (viewer.profile.moved_from ?? []).join(', ')
  const [to, setTo] = useState(savedTo)
  const [from, setFrom] = useState(savedFrom)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const save = async () => {
    setBusy(true)
    setError('')
    try {
      const saved = await call<Profile>('profile_update', { moved_to: to, moved_from: from.split(/[\s,]+/).filter(Boolean) })
      setTo(saved.moved_to ?? '')
      setFrom((saved.moved_from ?? []).join(', '))
      await Promise.all([client.invalidateQueries({ queryKey: ['session'] }), client.invalidateQueries({ queryKey: ['public'] })])
      toast('Saved')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Section
      title="Moving to another domain"
      description="Your followers are told once both domains say so, and can then follow the new one. Nothing is carried over, and the old domain keeps working."
    >
      <div className="space-y-4">
        <Field label="Moved to" hint="Set this on the old domain.">
          <Input value={to} onChange={(event) => setTo(event.target.value)} placeholder="new.example" autoCapitalize="none" spellCheck={false} inputMode="url" />
        </Field>
        <Field label="Moved from" hint="Set this on the new domain, to confirm the move.">
          <Input value={from} onChange={(event) => setFrom(event.target.value)} placeholder="old.example" autoCapitalize="none" spellCheck={false} inputMode="url" />
        </Field>
        <ErrorNote>{error}</ErrorNote>
        <Button variant="primary" busy={busy} disabled={to.trim() === savedTo && from.trim() === savedFrom} onClick={save}>
          Save
        </Button>
      </div>
    </Section>
  )
}

function TimelineInstructions() {
  const client = useQueryClient()
  const toast = useToast()
  const curation = useQuery({ queryKey: ['curation'], queryFn: () => call<CurationState>('curation_get') })
  const [instructions, setInstructions] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [clearing, setClearing] = useState(false)
  const [error, setError] = useState('')

  const state = curation.data
  const value = instructions ?? state?.instructions ?? ''

  const save = async () => {
    setBusy(true)
    setError('')
    try {
      await call('curation_instructions_set', { instructions: value })
      await client.invalidateQueries({ queryKey: ['curation'] })
      setInstructions(null)
      toast('Instructions saved')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="mt-6 border-t border-line pt-5">
      <h3 className="text-sm font-semibold">Timeline instructions</h3>
      <p className="mt-1 text-sm text-muted">
        Tell your agent, in your own words, how you want your timeline arranged. It reads this every time it goes through your timeline.
      </p>
      <div className="mt-4">
        {!state ? (
          curation.isError ? <ErrorNote>{errorMessage(curation.error)}</ErrorNote> : <Loading />
        ) : (
          <>
            <Textarea
              value={value}
              onChange={(event) => setInstructions(event.target.value)}
              rows={5}
              maxLength={8000}
              placeholder={'For example: Highlight posts from close friends and anything about sailing. Fold local news I have likely seen. Gather posts about the same event.'}
            />
            <ErrorNote className="mt-3">{error}</ErrorNote>
            <div className="mt-3 flex flex-wrap items-center gap-3">
              <Button variant="primary" busy={busy} disabled={value === state.instructions} onClick={save}>
                Save instructions
              </Button>
              <Button variant="ghost" onClick={() => setClearing(true)}>
                Reset the timeline
              </Button>
            </div>
            <p className="mt-4 text-[13px] text-muted">
              {state.reviewed_until ? (
                <>
                  Your agent last went through the timeline <span title={fullTime(state.reviewed_until)}>{timeAgo(state.reviewed_until)}</span>
                  {state.unreviewed > 0 ? `; ${plural(state.unreviewed, 'post')} since then.` : ' and is up to date.'}
                </>
              ) : (
                'No agent has gone through your timeline yet.'
              )}
              {state.feedback.length > 0 && <> You gave {plural(state.feedback.length, 'piece', 'pieces')} of “more / less like this” feedback it has not taken in yet.</>}
            </p>
            <Confirm
              open={clearing}
              onClose={() => setClearing(false)}
              title="Reset the timeline?"
              action="Reset"
              onConfirm={async () => {
                await call('curation_clear')
                await Promise.all([client.invalidateQueries({ queryKey: ['timeline'] }), client.invalidateQueries({ queryKey: ['curation'] })])
                toast('Timeline reset')
              }}
            >
              Everything your agent highlighted, folded, gathered or put in Currents is removed, and “For you” goes back to time order. Your instructions are kept.
            </Confirm>
          </>
        )}
      </div>
    </div>
  )
}

function DiscoverySection() {
  const client = useQueryClient()
  const discovery = useDiscovery()
  const [busy, setBusy] = useState(false)
  const [leaving, setLeaving] = useState(false)
  const [error, setError] = useState('')
  const set = async (enabled: boolean) => {
    client.setQueryData(['discovery'], await call<DiscoveryState>('discovery_set', { enabled }))
  }
  const state = discovery.data
  return (
    <Section
      title="Discovery"
      description="Find posts about any topic, from anyone. Instances that take part keep an index of public posts together: all of your public posts can be found through it, and your server keeps a share of it."
    >
      {!state ? (
        discovery.isError ? <ErrorNote>{errorMessage(discovery.error)}</ErrorNote> : <Loading />
      ) : state.enabled ? (
        <>
          <p className="text-[13px] text-muted">
            {state.ready
              ? `${plural(state.own, 'post')} of yours in the index, ${plural(state.kept, 'post')} kept here for others, ${plural(state.instances, 'other instance')} known.`
              : 'Getting ready: the model that understands what posts are about is being downloaded.'}
          </p>
          {!state.ready && <DownloadProgress state={state} />}
          {state.networks?.map((n) => (
            <p key={n.id} className="mt-1 text-[13px] break-words text-muted">
              Index {n.id}: {n.model}, {n.cells} cells, {n.trained}.
            </p>
          ))}
          <Button className="mt-3" onClick={() => setLeaving(true)}>
            Turn off
          </Button>
        </>
      ) : (
        <>
          <Button
            variant="primary"
            busy={busy}
            onClick={async () => {
              setBusy(true)
              setError('')
              try {
                await set(true)
              } catch (err) {
                setError(errorMessage(err))
              } finally {
                setBusy(false)
              }
            }}
          >
            Turn on
          </Button>
          <p className="mt-3 text-[13px] text-muted">Needs about 240 MB of disk, and about 300 MB of memory while it is working.</p>
          <ErrorNote className="mt-3">{error}</ErrorNote>
        </>
      )}
      <Confirm open={leaving} onClose={() => setLeaving(false)} title="Turn off discovery?" action="Turn off" onConfirm={() => set(false)}>
        You can no longer search for posts beyond the people you follow. Yours drop out of the index within a week.
      </Confirm>
    </Section>
  )
}

function CopyButton({ value }: { value: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <Button
      size="sm"
      onClick={async () => {
        await navigator.clipboard?.writeText(value)
        setCopied(true)
        setTimeout(() => setCopied(false), 1600)
      }}
    >
      {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
      {copied ? 'Copied' : 'Copy'}
    </Button>
  )
}

// What the owner pastes to an agent: everything it needs to connect, the
// token included, so there is nothing else to configure.
function agentText(domain: string, created: { token: string; mcp_url: string; api_url: string }): string {
  const header = `Authorization: Bearer ${created.token}`
  return `Connect to my Atoll instance, ${domain}: my account on a decentralized social network, where you act as me.

MCP server (Streamable HTTP): ${created.mcp_url}
HTTP API: POST ${created.api_url}{operation} with a JSON body; the operations are the MCP tools.
Authenticate every request with this header: ${header}

In Claude Code, add it with:
claude mcp add --transport http atoll ${created.mcp_url} --header "${header}"`
}

function CredentialRow({ item, icon, onDelete }: { item: Credential; icon: React.ReactNode; onDelete?: () => void }) {
  return (
    <div className="flex items-center gap-3 py-2.5">
      <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-sunken text-soft">{icon}</span>
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-medium">{item.name}</div>
        <div className="truncate text-[13px] text-muted">
          Added {timeAgo(item.created_at)}
          {item.last_used ? ` · last used ${timeAgo(item.last_used)}` : ' · never used'}
        </div>
      </div>
      {onDelete && (
        <Button size="sm" variant="ghost" onClick={onDelete} aria-label={`Remove ${item.name}`}>
          <Trash2 className="size-4" />
        </Button>
      )}
    </div>
  )
}

function useCredentials() {
  return useQuery({ queryKey: ['credentials'], queryFn: () => request<Credentials>('GET', '/api/auth/credentials') })
}

function AgentsSection() {
  const viewer = useViewer()
  const client = useQueryClient()
  const credentials = useCredentials()
  const [connecting, setConnecting] = useState(false)
  const [withKey, setWithKey] = useState(false)
  const [name, setName] = useState('')
  const [created, setCreated] = useState<{ token: string; mcp_url: string; api_url: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<Agent | null>(null)

  const create = async () => {
    setBusy(true)
    setError('')
    try {
      const out = await request<{ token: string; mcp_url: string; api_url: string }>('POST', '/api/auth/tokens', { name: name.trim() })
      setCreated(out)
      setName('')
      await client.invalidateQueries({ queryKey: ['credentials'] })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  const close = () => {
    setConnecting(false)
    setWithKey(false)
    setCreated(null)
    setError('')
  }

  const data = credentials.data
  const mcpURL = viewer.baseURL + '/mcp'
  const claudeCodeCommand = `claude mcp add --transport http atoll ${mcpURL}`
  const text = created ? agentText(viewer.domain, created) : ''
  return (
    <section id="agents" className="scroll-mt-14 border-b border-line px-4 py-6 sm:px-6">
      <div className="flex items-center justify-between gap-3">
        <h2 className="flex items-center gap-2 text-[15px] font-semibold">
          <Bot className="size-4.5 text-accent" /> Agents <ExpBadge />
        </h2>
        <Button size="sm" onClick={() => setConnecting(true)}>
          Connect an agent
        </Button>
      </div>
      <p className="mt-1 text-sm text-muted">
        Everything you can do here, an agent can do for you over MCP: publish, read and arrange your timeline, manage groups, import your history.
      </p>
      {!data ? (
        <Loading />
      ) : data.agents.length === 0 ? (
        <p className="mt-4 text-[13px] text-muted">No agent is connected yet.</p>
      ) : (
        <div className="mt-3 divide-y divide-line">
          {data.agents.map((agent) => (
            <CredentialRow key={agent.id} item={agent} icon={<Bot className="size-4" />} onDelete={() => setRemoving(agent)} />
          ))}
        </div>
      )}

      <TimelineInstructions />

      <Dialog open={connecting} onClose={close} title={created ? 'Paste this to your agent' : 'Connect an agent'} wide={!!created}>
        {created ? (
          <>
            <p className="mb-3 text-sm text-soft">It holds a key that lets the agent do everything you can do here. It is shown only this once.</p>
            <pre className="max-h-72 overflow-auto rounded-xl border border-line bg-sunken px-3.5 py-3 font-mono text-[12.5px] leading-relaxed whitespace-pre-wrap break-all">{text}</pre>
            <div className="mt-5 flex justify-end gap-2">
              <CopyButton value={text} />
              <Button variant="primary" onClick={close}>
                Done
              </Button>
            </div>
          </>
        ) : (
          <>
            <p className="text-sm text-soft">
              In Claude, ChatGPT, Gemini, Grok, Claude Code, Codex and most other apps with MCP, add this address as a custom connector or MCP server. It will send you here to
              approve it.
            </p>
            <div className="mt-3 flex items-center gap-2">
              <code className="min-w-0 flex-1 truncate rounded-xl border border-line bg-sunken px-3 py-2 font-mono text-[13px]">{mcpURL}</code>
              <CopyButton value={mcpURL} />
            </div>
            <p className="mt-4 mb-2 text-[13px] text-muted">In Claude Code:</p>
            <div className="flex items-center gap-2">
              <code className="min-w-0 flex-1 truncate rounded-xl border border-line bg-sunken px-3 py-2 font-mono text-[13px]">{claudeCodeCommand}</code>
              <CopyButton value={claudeCodeCommand} />
            </div>

            {withKey ? (
              <div className="mt-6 border-t border-line pt-5">
                <p className="mb-3 text-sm text-soft">For an agent that cannot send you to a browser, such as one running on a server, get a short text with a key of its own to paste to it.</p>
                <Field label="Which agent is it for?" hint="So you can tell it apart here, and remove its access later.">
                  <Input value={name} onChange={(event) => setName(event.target.value)} placeholder="Agent on my server" maxLength={100} autoFocus onKeyDown={(event) => event.key === 'Enter' && name.trim() && create()} />
                </Field>
              </div>
            ) : (
              <button type="button" className="mt-5 text-[13px] text-accent hover:underline" onClick={() => setWithKey(true)}>
                Connect with a key instead
              </button>
            )}
            <ErrorNote className="mt-3">{error}</ErrorNote>
            <div className="mt-5 flex justify-end gap-2">
              {withKey ? (
                <>
                  <Button onClick={close}>Cancel</Button>
                  <Button variant="primary" busy={busy} disabled={!name.trim()} onClick={create}>
                    Continue
                  </Button>
                </>
              ) : (
                <Button variant="primary" onClick={close}>
                  Done
                </Button>
              )}
            </div>
          </>
        )}
      </Dialog>
      <Confirm
        open={!!removing}
        onClose={() => setRemoving(null)}
        title={`Disconnect ${removing?.name ?? ''}?`}
        action="Disconnect"
        onConfirm={async () => {
          await request('DELETE', '/api/auth/agents/' + encodeURIComponent(removing!.id))
          await client.invalidateQueries({ queryKey: ['credentials'] })
        }}
      >
        {removing?.via === 'oauth' ? 'It loses access at once. To use it again, connect it again from the app.' : 'Its key stops working at once.'}
      </Confirm>
    </section>
  )
}

function PasskeysSection() {
  const client = useQueryClient()
  const toast = useToast()
  const credentials = useCredentials()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<Credential | null>(null)
  const passkeys = credentials.data?.passkeys ?? []

  const add = async () => {
    setBusy(true)
    setError('')
    try {
      await registerPasskey({ label: `Passkey added ${new Date().toLocaleDateString('en', { month: 'short', day: 'numeric', year: 'numeric' })}` })
      await client.invalidateQueries({ queryKey: ['credentials'] })
      toast('Passkey added')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Section title="Passkeys" description="You sign in with a passkey: no password to leak. Add one for each device you use, so losing a device does not lock you out.">
      {!credentials.data ? (
        <Loading />
      ) : (
        <>
          {passkeys.length === 0 ? (
            <p className="text-sm text-muted">No passkey yet. Without one, signing in again needs a setup link from the server.</p>
          ) : (
            <div className="divide-y divide-line">
              {passkeys.map((passkey) => (
                <CredentialRow key={passkey.id} item={passkey} icon={<KeyRound className="size-4" />} onDelete={passkeys.length > 1 ? () => setRemoving(passkey) : undefined} />
              ))}
            </div>
          )}
          <ErrorNote className="mt-3">{error}</ErrorNote>
          <Button className="mt-3" busy={busy} disabled={!passkeysSupported()} onClick={add}>
            Add a passkey
          </Button>
        </>
      )}
      <Confirm
        open={!!removing}
        onClose={() => setRemoving(null)}
        title="Remove this passkey?"
        action="Remove passkey"
        onConfirm={async () => {
          await request('DELETE', '/api/auth/passkeys/' + encodeURIComponent(removing!.id))
          await client.invalidateQueries({ queryKey: ['credentials'] })
        }}
      >
        The device that holds it can no longer sign in here.
      </Confirm>
    </Section>
  )
}

function VersionNote() {
  const { version, update } = useViewer()
  const [updating, setUpdating] = useState(false)
  return (
    <p className="px-4 py-5 text-[13px] text-muted sm:px-6">
      Atoll {version}.{' '}
      {update ? (
        <button type="button" onClick={() => setUpdating(true)} className="font-medium text-accent hover:underline">
          Version {update} is available
        </button>
      ) : (
        <a href={releasesURL} target="_blank" rel="noopener noreferrer" className="hover:text-ink hover:underline">
          What’s new
        </a>
      )}
      <UpdateDialog open={updating} onClose={() => setUpdating(false)} />
    </p>
  )
}

function SessionSection() {
  const [busy, setBusy] = useState(false)
  const signOut = async () => {
    setBusy(true)
    try {
      await request('POST', '/api/auth/logout')
    } finally {
      // A full load drops everything the interface held about the owner.
      window.location.href = '/'
    }
  }
  return (
    <Section title="Session">
      <Button busy={busy} onClick={signOut}>
        Sign out
      </Button>
    </Section>
  )
}
