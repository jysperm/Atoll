import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { closestCenter, DndContext, KeyboardSensor, PointerSensor, useSensor, useSensors, type DragEndEvent } from '@dnd-kit/core'
import { restrictToParentElement, restrictToVerticalAxis } from '@dnd-kit/modifiers'
import { arrayMove, SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { AtSign, Bot, Camera, Check, ChevronDown, Copy, GripVertical, KeyRound, Plus, Trash2, Users, X } from 'lucide-react'
import { ApiError, call, errorMessage, request, upload } from '../lib/api'
import { commonLanguages, definedFields, fieldName, languageName, timeZones } from '../lib/details'
import { clearDrafts } from '../lib/draft'
import { cx, dateTag, fullTime, monthNames, timeSince } from '../lib/format'
import { t } from '../lib/i18n'
import { useDiscovery } from '../lib/discovery'
import { forgetPush, pushSupport, turnOffPush, turnOnPush, usePushHere, type PushChoice, type PushSettings } from '../lib/push'
import type { Agent, AgentAudience, AgentSettings, AudienceKind, CheckIn, Credential, Credentials, Detail, DiscoveryState, Group, Memory, Profile } from '../lib/types'
import { releasesURL, useViewer } from '../lib/viewer'
import { passkeysSupported, registerPasskey } from '../lib/webauthn'
import { DomainInput, parseDomains } from '../components/DomainInput'
import { DownloadProgress } from '../components/DownloadProgress'
import { AudienceIcon } from '../components/Composer'
import { ReadingLanguages } from '../components/Language'
import { UpdateDialog } from '../components/Update'
import { Avatar, Button, Confirm, Dialog, ErrorNote, ExpBadge, Field, IconButton, Input, Loading, Menu, PageHeader, Section, Select, Switch, Textarea, Tile, useToast } from '../components/ui'

export function SettingsPage() {
  useEffect(() => {
    const section = location.hash && document.getElementById(location.hash.slice(1))
    if (!section) return
    // The sections above it grow as they load, so it is kept in place until the owner does something.
    const observer = new ResizeObserver(() => section.scrollIntoView())
    observer.observe(section.parentElement!)
    const events = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const
    const stop = () => {
      observer.disconnect()
      events.forEach((name) => window.removeEventListener(name, stop))
    }
    events.forEach((name) => window.addEventListener(name, stop, { passive: true }))
    return stop
  }, [])
  return (
    <>
      <PageHeader title={t.nav.settings} />
      <ProfileSection />
      <DetailsSection />
      <NotificationsSection />
      <DiscoverySection />
      <AgentsSection />
      <AskSection />
      <PasskeysSection />
      <MoveSection />
      <LanguageSection />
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
  const [showGroups, setShowGroups] = useState(!!viewer.profile.show_groups)
  const [avatar, setAvatar] = useState<{ id: string; url: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState('')

  const changed = name !== viewer.profile.name || summary !== viewer.profile.summary || showFollowing !== !!viewer.profile.show_following || showGroups !== !!viewer.profile.show_groups || avatar !== null
  const save = async () => {
    setBusy(true)
    setError('')
    try {
      await call<Profile>('profile_update', { name: name.trim(), summary: summary.trim(), show_following: showFollowing, show_groups: showGroups, ...(avatar ? { avatar: avatar.id } : {}) })
      setAvatar(null)
      await Promise.all([client.invalidateQueries({ queryKey: ['session'] }), client.invalidateQueries({ queryKey: ['public'] })])
      toast(t.settings.profileSaved)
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
    <Section title={t.settings.profile} description={t.settings.profileText}>
      <div className="flex items-start gap-5">
        <button type="button" onClick={() => fileInput.current?.click()} className="group relative shrink-0 rounded-full" aria-label={t.settings.changeAvatar} disabled={uploading}>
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
          <Field label={t.settings.name}>
            <Input value={name} onChange={(event) => setName(event.target.value)} maxLength={100} />
          </Field>
          <Field label={t.settings.aboutYou}>
            <Textarea value={summary} onChange={(event) => setSummary(event.target.value)} rows={3} maxLength={500} />
          </Field>
          <label className="flex cursor-pointer items-start gap-3">
            <input type="checkbox" className="mt-1 accent-(--color-accent)" checked={showFollowing} onChange={(event) => setShowFollowing(event.target.checked)} />
            <span>
              <span className="block text-sm font-medium">{t.settings.showFollowing}</span>
              <span className="block text-[13px] text-muted">{t.settings.showFollowingHint}</span>
            </span>
          </label>
          <label className="flex cursor-pointer items-start gap-3">
            <input type="checkbox" className="mt-1 accent-(--color-accent)" checked={showGroups} onChange={(event) => setShowGroups(event.target.checked)} />
            <span>
              <span className="block text-sm font-medium">{t.settings.showGroups}</span>
              <span className="block text-[13px] text-muted">{t.settings.showGroupsHint}</span>
            </span>
          </label>
          <ErrorNote>{error}</ErrorNote>
          <Button variant="primary" busy={busy || uploading} disabled={!changed || !name.trim()} onClick={save}>
            {t.settings.saveProfile}
          </Button>
        </div>
      </div>
    </Section>
  )
}

const audiences: Exclude<AudienceKind, 'self'>[] = ['public', 'following', 'direct', 'group']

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
    <Section title={t.settings.details} description={t.settings.detailsText}>
      {saved.isLoading ? <Loading /> : saved.isError ? <ErrorNote>{errorMessage(saved.error)}</ErrorNote> : <DetailsEditor initial={saved.data!.details} />}
    </Section>
  )
}

function DetailsEditor({ initial }: { initial: Detail[] }) {
  const client = useQueryClient()
  const toast = useToast()
  const nextKey = useRef(1)
  const toRows = (details: Detail[]) => details.map((d) => ({ ...d, key: nextKey.current++, custom: !definedFields.includes(d.field) }))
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
      toast(t.settings.detailsSaved)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const suggestions = definedFields.filter((field) => !rows.some((r) => r.field === field))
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
        {suggestions.map((field) => (
          <button
            key={field}
            type="button"
            onClick={() => add(field)}
            className="inline-flex h-8 items-center gap-1 rounded-full border border-dashed border-line px-3 text-[13px] text-soft transition-colors hover:border-solid hover:bg-sunken hover:text-ink"
          >
            <Plus className="size-3.5" aria-hidden />
            {fieldName(field)}
          </button>
        ))}
        <Button size="sm" variant="ghost" onClick={() => add('')}>
          <Plus className="size-3.5" aria-hidden /> {t.settings.custom}
        </Button>
        {/* Any of Atoll's fields, also one already given. */}
        <Menu label={t.settings.addDetail} text align="start" items={definedFields.map((field) => ({ label: fieldName(field), onSelect: () => add(field) }))}>
          {t.common.more} <ChevronDown className="size-3.5" aria-hidden />
        </Menu>
      </div>
      <ErrorNote>{error}</ErrorNote>
      <Button variant="primary" busy={busy} disabled={!changed} onClick={save}>
        {t.settings.saveDetails}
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
  // As typed: joining the domains again would take away a comma just typed.
  const [to, setTo] = useState((row.to ?? []).join(', '))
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
        aria-label={t.settings.move(row.custom ? row.label : fieldName(row.field))}
        title={t.settings.dragToMove}
        className={cx(
          'row-span-2 -ml-1.5 flex h-8.5 w-6 touch-none items-center justify-center rounded-md text-muted hover:text-ink sm:row-span-1',
          isDragging ? 'cursor-grabbing' : 'cursor-grab',
        )}
      >
        <GripVertical className="size-4" />
      </button>
      {row.custom ? (
        <Input
          aria-label={t.settings.name}
          placeholder={t.settings.name}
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
        label={t.settings.whoCanSee(t.audience[audience])}
        items={audiences.map((kind) => ({
          label: t.audience[kind],
          icon: <AudienceIcon kind={kind} />,
          checked: kind === audience,
          onSelect: () => onChange({ audience: kind }),
        }))}
      >
        <AudienceIcon kind={audience} className="size-4" />
      </Menu>
      <IconButton label={t.common.remove} className="-ml-1.5" onClick={onRemove}>
        <X className="size-4" />
      </IconButton>
      {audience === 'direct' && (
        <div className="col-start-2 flex items-start gap-2 sm:col-start-3">
          <AtSign className="mt-3 size-4 shrink-0 text-muted" aria-hidden />
          <DomainInput
            label={t.settings.domainsLabel}
            hideLabel
            placeholder={t.settings.domainsPlaceholder}
            several
            value={to}
            onChange={(value) => {
              setTo(value)
              onChange({ to: parseDomains(value) })
            }}
          />
        </div>
      )}
      {audience === 'group' && (
        <div className="col-start-2 flex items-center gap-2 sm:col-start-3">
          <Users className="size-4 shrink-0 text-muted" aria-hidden />
          <Select
            aria-label={t.settings.groupLabel}
            className="flex-1"
            value={row.audience_group ?? ''}
            onChange={(event) => onChange({ audience_group: event.target.value })}
          >
            <option value="">{t.audience.chooseGroup}</option>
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
  const placeholder = t.details.placeholders[row.field]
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
          <Select aria-label={fieldName(row.field)} autoFocus={autoFocus} value={choice} onChange={(event) => choose(event.target.value)}>
            <option value="">{t.settings.choose}</option>
            <option value="female">{t.details.female}</option>
            <option value="male">{t.details.male}</option>
            <option value="other">{t.settings.ownWords}</option>
          </Select>
          {other && (
            <Input aria-label={t.settings.genderOwnWords} className="min-w-24 flex-1" value={row.value.trim()} onChange={(event) => onChange(event.target.value || ' ')} />
          )}
        </div>
      )
    }
    case 'timezone':
      return (
        <>
          <Input
            aria-label={fieldName(row.field)}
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
          <Input aria-label={fieldName(row.field)} list="languages" autoFocus={autoFocus} placeholder="en, pt-BR…" value={row.value} onChange={(event) => onChange(event.target.value)} />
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
          aria-label={row.custom ? t.settings.value : fieldName(row.field)}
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
    <div className="flex gap-1.5 sm:gap-2">
      <Select compact aria-label={t.settings.month} autoFocus={autoFocus} className="min-w-0 flex-[4]" value={month} onChange={(event) => set(year, event.target.value, day || (event.target.value ? '01' : ''))}>
        <option value="">{t.settings.month}</option>
        {monthNames().map((name, i) => (
          <option key={name} value={String(i + 1).padStart(2, '0')}>
            {name}
          </option>
        ))}
      </Select>
      <Select compact aria-label={t.settings.day} className="min-w-0 flex-[3]" value={day} onChange={(event) => set(year, month || (event.target.value ? '01' : ''), event.target.value)}>
        <option value="">{t.settings.day}</option>
        {Array.from({ length: 31 }, (_, i) => String(i + 1).padStart(2, '0')).map((d) => (
          <option key={d} value={d}>
            {Number(d)}
          </option>
        ))}
      </Select>
      <Input
        aria-label={t.settings.year}
        className="min-w-0 flex-[3] pr-2 pl-2.5 sm:pl-3.5"
        inputMode="numeric"
        placeholder={t.settings.year}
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
      toast(t.settings.saved)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Section
      title={t.settings.movingTitle}
      description={t.settings.movingText}
    >
      <div className="space-y-4">
        <Field label={t.settings.movedTo} hint={t.settings.movedToHint}>
          <Input value={to} onChange={(event) => setTo(event.target.value)} placeholder="new.example" autoCapitalize="none" spellCheck={false} inputMode="url" />
        </Field>
        <Field label={t.settings.movedFrom} hint={t.settings.movedFromHint}>
          <Input value={from} onChange={(event) => setFrom(event.target.value)} placeholder="old.example" autoCapitalize="none" spellCheck={false} inputMode="url" />
        </Field>
        <ErrorNote>{error}</ErrorNote>
        <Button variant="primary" busy={busy} disabled={to.trim() === savedTo && from.trim() === savedFrom} onClick={save}>
          {t.common.save}
        </Button>
      </div>
    </Section>
  )
}

const useCheckIn = () => useQuery({ queryKey: ['check-in'], queryFn: () => call<CheckIn>('check_in') })

// How far agents have got with the timeline, and what they know about the owner.
function AgentWork() {
  const checkIn = useCheckIn()
  if (!checkIn.data) return checkIn.isError ? <ErrorNote className="mt-6">{errorMessage(checkIn.error)}</ErrorNote> : null
  const { timeline, feedback, memory } = checkIn.data
  return (
    <>
      <div className="mt-5">
        <h3 className="text-sm font-semibold">{t.nav.timeline}</h3>
        <p className="mt-1 text-sm text-muted">
          {timeline.reviewed_until
            ? t.settings.reviewed(<span title={fullTime(timeline.reviewed_until)}>{timeSince(timeline.reviewed_until)}</span>, timeline.new)
            : t.settings.neverReviewed}
          {feedback.length > 0 && t.common.sentenceGap + t.settings.feedbackWaiting(feedback.length)}
        </p>
      </div>
      <AgentMemory saved={memory} />
    </>
  )
}

function AgentMemory({ saved }: { saved: Memory }) {
  const client = useQueryClient()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  // What is being changed, and the version it is based on: an agent may write meanwhile.
  const [edit, setEdit] = useState<Memory | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const save = async () => {
    setBusy(true)
    setError('')
    try {
      await call('memory_set', edit!)
      await client.invalidateQueries({ queryKey: ['check-in'] })
      setEdit(null)
      toast(t.settings.saved)
    } catch (err) {
      setError(err instanceof ApiError && err.status === 409 ? t.settings.memoryChanged : errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="mt-5">
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="flex w-full items-center gap-1.5 text-left text-sm font-semibold">
        <ChevronDown className={cx('size-4 text-muted transition-transform', !open && '-rotate-90')} aria-hidden />
        {t.settings.memory}
      </button>
      {open && (
        <>
          <p className="mt-1 text-sm text-muted">{t.settings.memoryText}</p>
          <Textarea
            className="mt-3"
            aria-label={t.settings.memory}
            value={edit?.text ?? saved.text}
            onChange={(event) => setEdit({ version: edit?.version ?? saved.version, text: event.target.value })}
            rows={8}
            placeholder={t.settings.memoryPlaceholder}
          />
          <ErrorNote className="mt-3">{error}</ErrorNote>
          <div className="mt-3 flex gap-2">
            <Button variant="primary" busy={busy} disabled={!edit || edit.text === saved.text} onClick={save}>
              {t.common.save}
            </Button>
            {edit && (
              <Button
                variant="ghost"
                onClick={() => {
                  setEdit(null)
                  setError('')
                  void client.invalidateQueries({ queryKey: ['check-in'] })
                }}
              >
                {t.common.cancel}
              </Button>
            )}
          </div>
        </>
      )}
    </div>
  )
}

function NotificationsSection() {
  const client = useQueryClient()
  const settings = useQuery({ queryKey: ['push', 'settings'], queryFn: () => request<PushSettings>('GET', '/api/push') })
  const [error, setError] = useState('')
  const choose = async (category: string, choice: PushChoice) => {
    const before = settings.data!
    client.setQueryData(['push', 'settings'], { ...before, filter: { ...before.filter, [category]: choice } })
    setError('')
    try {
      client.setQueryData(['push', 'settings'], await request<PushSettings>('PUT', '/api/push', { filter: { [category]: choice } }))
    } catch (err) {
      client.setQueryData(['push', 'settings'], before)
      setError(errorMessage(err))
    }
  }
  return (
    <Section title={t.settings.pushTitle}>
      {!settings.data ? (
        settings.isError ? <ErrorNote>{errorMessage(settings.error)}</ErrorNote> : <Loading />
      ) : (
        <>
          <PushHere publicKey={settings.data.public_key} />
          <h3 className="mt-6 text-sm font-semibold">{t.settings.pushFilter}</h3>
          <p className="mt-1 text-sm text-muted">{t.settings.pushFilterText}</p>
          <div className="mt-3 space-y-2">
            {['replies', 'reactions', 'follows', 'groups', 'outside'].map((category) => (
              <label key={category} className="flex items-center justify-between gap-4 text-sm">
                {t.settings.pushCategories[category]}
                <Select compact className="w-44 shrink-0" value={settings.data.filter[category]} onChange={(event) => choose(category, event.target.value as PushChoice)}>
                  <option value="everyone">{category === 'outside' ? t.settings.pushOn : t.settings.pushEveryone}</option>
                  {category !== 'outside' && <option value="following">{t.settings.pushFollowing}</option>}
                  <option value="off">{t.settings.pushOff}</option>
                </Select>
              </label>
            ))}
          </div>
          <ErrorNote className="mt-3">{error}</ErrorNote>
        </>
      )}
    </Section>
  )
}

function PushHere({ publicKey }: { publicKey: string }) {
  const client = useQueryClient()
  const here = usePushHere()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const support = pushSupport()
  if (support !== 'yes') {
    return <p className="rounded-xl bg-sunken px-3.5 py-2.5 text-sm text-soft">{support === 'home-screen' ? t.settings.pushHomeScreen : t.settings.pushUnsupported}</p>
  }
  const turn = async (on: boolean) => {
    setBusy(true)
    setError('')
    try {
      if (on) await turnOnPush(publicKey)
      else await turnOffPush()
      client.setQueryData(['push', 'here'], on && Notification.permission === 'granted')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  const blocked = Notification.permission === 'denied'
  return (
    <>
      <Switch label={t.settings.pushHere} checked={!!here.data} busy={busy || here.isLoading} disabled={blocked} onChange={turn} />
      <p className="mt-2 text-[13px] text-muted">{blocked ? t.settings.pushBlocked : t.settings.pushText}</p>
      <ErrorNote className="mt-3">{error || (here.isError && errorMessage(here.error))}</ErrorNote>
    </>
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
    <Section title={t.settings.discovery} description={t.settings.discoveryText}>
      {!state ? (
        discovery.isError ? <ErrorNote>{errorMessage(discovery.error)}</ErrorNote> : <Loading />
      ) : state.enabled ? (
        <>
          <p className="text-[13px] text-muted">
            {state.ready ? t.settings.discoveryState(state.own, state.kept, state.instances) : t.settings.discoveryPreparing}
          </p>
          {!state.ready && <DownloadProgress state={state} />}
          {state.networks?.map((n) => (
            <p key={n.id} className="mt-1 text-[13px] break-words text-muted">
              {t.settings.discoveryIndex(n)}
            </p>
          ))}
          <Button className="mt-3" onClick={() => setLeaving(true)}>
            {t.settings.turnOff}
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
            {t.settings.turnOn}
          </Button>
          <p className="mt-3 text-[13px] text-muted">{t.settings.discoveryNeeds}</p>
          <ErrorNote className="mt-3">{error}</ErrorNote>
        </>
      )}
      <Confirm open={leaving} onClose={() => setLeaving(false)} title={t.settings.turnOffTitle} action={t.settings.turnOff} onConfirm={() => set(false)}>
        {t.settings.turnOffText}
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
      {copied ? t.common.copied : t.common.copy}
    </Button>
  )
}

function CredentialRow({ item, icon, onDelete }: { item: Credential; icon: React.ReactNode; onDelete?: () => void }) {
  return (
    <div className="flex items-center gap-3 py-2.5">
      <Tile size={36} className="bg-sunken text-soft">
        {icon}
      </Tile>
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-medium">{item.name}</div>
        <div className="text-[13px] text-muted">{t.settings.credential(timeSince(item.created_at), item.last_used && timeSince(item.last_used))}</div>
      </div>
      {onDelete && (
        <Button size="sm" variant="ghost" onClick={onDelete} aria-label={t.settings.removeCredential(item.name)}>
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
      await Promise.all(['credentials', 'session'].map((key) => client.invalidateQueries({ queryKey: [key] })))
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
  const text = created ? t.settings.agentText({ domain: viewer.domain, mcp: created.mcp_url, api: created.api_url, header: `Authorization: Bearer ${created.token}` }) : ''
  return (
    <section id="agents" className="scroll-mt-14 border-b border-line px-4 py-6 sm:px-6">
      <div className="flex items-center justify-between gap-3">
        <h2 className="flex items-center gap-2 text-[15px] font-semibold">
          <Bot className="size-4.5 text-accent" /> {t.settings.agents} <ExpBadge />
        </h2>
        <Button size="sm" onClick={() => setConnecting(true)}>
          {t.settings.connect}
        </Button>
      </div>
      <p className="mt-1 text-sm text-muted">{t.settings.agentsText}</p>
      {!data ? (
        <Loading />
      ) : data.agents.length === 0 ? (
        <p className="mt-4 text-[13px] text-muted">{t.settings.noAgents}</p>
      ) : (
        <div className="mt-3 divide-y divide-line">
          {data.agents.map((agent) => (
            <CredentialRow key={agent.id} item={agent} icon={<Bot className="size-4" />} onDelete={() => setRemoving(agent)} />
          ))}
        </div>
      )}

      <Proactive />

      <Dialog open={connecting} onClose={close} title={created ? t.settings.pasteTitle : t.settings.connect} wide={!!created}>
        {created ? (
          <>
            <p className="mb-3 text-sm text-soft">{t.settings.pasteText}</p>
            <pre className="max-h-72 overflow-auto rounded-xl border border-line bg-sunken px-3.5 py-3 font-mono text-[12.5px] leading-relaxed whitespace-pre-wrap break-all">{text}</pre>
            <div className="mt-5 flex justify-end gap-2">
              <CopyButton value={text} />
              <Button variant="primary" onClick={close}>
                {t.common.done}
              </Button>
            </div>
          </>
        ) : (
          <>
            <p className="text-sm text-soft">{t.settings.connectText}</p>
            <div className="mt-3 flex items-center gap-2">
              <code className="min-w-0 flex-1 truncate rounded-xl border border-line bg-sunken px-3 py-2 font-mono text-[13px]">{mcpURL}</code>
              <CopyButton value={mcpURL} />
            </div>
            <p className="mt-4 mb-2 text-[13px] text-muted">{t.settings.inClaudeCode}</p>
            <div className="flex items-center gap-2">
              <code className="min-w-0 flex-1 truncate rounded-xl border border-line bg-sunken px-3 py-2 font-mono text-[13px]">{claudeCodeCommand}</code>
              <CopyButton value={claudeCodeCommand} />
            </div>

            {withKey ? (
              <div className="mt-6 border-t border-line pt-5">
                <p className="mb-3 text-sm text-soft">{t.settings.withKeyText}</p>
                <Field label={t.settings.whichAgent} hint={t.settings.whichAgentHint}>
                  <Input value={name} onChange={(event) => setName(event.target.value)} placeholder={t.settings.whichAgentPlaceholder} maxLength={100} autoFocus onKeyDown={(event) => event.key === 'Enter' && name.trim() && create()} />
                </Field>
              </div>
            ) : (
              <button type="button" className="mt-5 text-[13px] text-accent hover:underline" onClick={() => setWithKey(true)}>
                {t.settings.withKey}
              </button>
            )}
            <ErrorNote className="mt-3">{error}</ErrorNote>
            <div className="mt-5 flex justify-end gap-2">
              {withKey ? (
                <>
                  <Button onClick={close}>{t.common.cancel}</Button>
                  <Button variant="primary" busy={busy} disabled={!name.trim()} onClick={create}>
                    {t.settings.continue}
                  </Button>
                </>
              ) : (
                <Button variant="primary" onClick={close}>
                  {t.common.done}
                </Button>
              )}
            </div>
          </>
        )}
      </Dialog>
      <Confirm
        open={!!removing}
        onClose={() => setRemoving(null)}
        title={t.settings.disconnectTitle(removing?.name ?? '')}
        action={t.settings.disconnect}
        onConfirm={async () => {
          await request('DELETE', '/api/auth/agents/' + encodeURIComponent(removing!.id))
          await Promise.all(['credentials', 'session'].map((key) => client.invalidateQueries({ queryKey: [key] })))
        }}
      >
        {removing?.via === 'oauth' ? t.settings.disconnectOAuth : t.settings.disconnectKey}
      </Confirm>
    </section>
  )
}

const useAgentSettings = () => useQuery({ queryKey: ['agent-settings'], queryFn: () => call<AgentSettings>('agent_settings_get') })

// Proactive is the switch for what agents do on their own, and below it what they have done.
function Proactive() {
  const client = useQueryClient()
  const saved = useAgentSettings()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const turn = async (proactive: boolean) => {
    setBusy(true)
    setError('')
    try {
      client.setQueryData(['agent-settings'], await call<AgentSettings>('agent_settings_set', { proactive }))
      await client.invalidateQueries({ queryKey: ['session'] })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  if (!saved.data) return saved.isError ? <ErrorNote className="mt-6">{errorMessage(saved.error)}</ErrorNote> : null
  return (
    <>
      <div className="mt-6 border-t border-line pt-5">
        <Switch label={<span className="font-semibold">{t.settings.proactive}</span>} checked={saved.data.proactive} busy={busy} onChange={turn} />
        <p className="mt-1 text-sm text-muted">{t.settings.proactiveText}</p>
        <ErrorNote className="mt-3">{error}</ErrorNote>
      </div>
      {saved.data.proactive && <AgentWork />}
    </>
  )
}

function AskSection() {
  const saved = useAgentSettings()
  if (!saved.data?.proactive) return null
  return (
    <Section id="ask" title={t.ask.mine} description={t.ask.settingsText}>
      <AskSettings saved={saved.data} />
    </Section>
  )
}

function AskSettings({ saved }: { saved: AgentSettings }) {
  const client = useQueryClient()
  const toast = useToast()
  const [settings, setSettings] = useState(saved)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const save = async () => {
    setBusy(true)
    setError('')
    try {
      const { answers, unreviewed, note = '' } = settings
      const next = await call<AgentSettings>('agent_settings_set', { answers, unreviewed, note })
      client.setQueryData(['agent-settings'], next)
      setSettings(next)
      toast(t.settings.saved)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  const change = (patch: Partial<AgentSettings>) => setSettings((s) => ({ ...s, ...patch }))
  return (
    <div className="space-y-4">
      <AudienceField label={t.ask.answers} value={settings.answers} onChange={(answers) => change({ answers })} />
      {settings.answers.kind !== 'nobody' && (
        <>
          <AudienceField label={t.ask.unreviewed} value={settings.unreviewed} onChange={(unreviewed) => change({ unreviewed })} />
          <Field label={t.ask.note} hint={t.ask.noteHint}>
            <Input value={settings.note ?? ''} onChange={(event) => change({ note: event.target.value })} placeholder={t.ask.notePlaceholder} maxLength={200} />
          </Field>
        </>
      )}
      <ErrorNote>{error}</ErrorNote>
      <Button variant="primary" busy={busy} disabled={JSON.stringify(settings) === JSON.stringify(saved)} onClick={save}>
        {t.common.save}
      </Button>
    </div>
  )
}

function AudienceField({ label, value, onChange }: { label: string; value: AgentAudience; onChange: (value: AgentAudience) => void }) {
  const [to, setTo] = useState((value.to ?? []).join(', '))
  const groups = useQuery({ queryKey: ['group', 'list'], queryFn: () => call<{ groups: Group[] }>('group_list'), enabled: value.kind === 'group' })
  const joined = (groups.data?.groups ?? []).filter((g) => g.mine || g.status === 'active')
  return (
    <div className="space-y-2">
      <Field label={label}>
        <Select className="w-full" value={value.kind} onChange={(event) => onChange({ kind: event.target.value as AgentAudience['kind'] })}>
          <option value="nobody">{t.ask.nobody}</option>
          {audiences.map((kind) => (
            <option key={kind} value={kind}>
              {t.audience[kind]}
            </option>
          ))}
        </Select>
      </Field>
      {value.kind === 'direct' && (
        <DomainInput
          label={t.audience.domains}
          hideLabel
          placeholder="alice.example, bob.example"
          several
          value={to}
          onChange={(text) => {
            setTo(text)
            onChange({ kind: 'direct', to: parseDomains(text) })
          }}
        />
      )}
      {value.kind === 'group' && (
        <Select aria-label={t.audience.groupField} className="w-full" value={value.group ?? ''} onChange={(event) => onChange({ kind: 'group', group: event.target.value })}>
          <option value="">{t.audience.chooseGroup}</option>
          {joined.map((g) => (
            <option key={g.url} value={g.url}>
              {g.name}
            </option>
          ))}
        </Select>
      )}
    </div>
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
      await registerPasskey({ label: t.settings.passkeyName(new Date().toLocaleDateString(dateTag(), { month: 'short', day: 'numeric', year: 'numeric' })) })
      await client.invalidateQueries({ queryKey: ['credentials'] })
      toast(t.settings.passkeyAdded)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Section title={t.settings.passkeys} description={t.settings.passkeysText}>
      {!credentials.data ? (
        <Loading />
      ) : (
        <>
          {passkeys.length === 0 ? (
            <p className="text-sm text-muted">{t.settings.noPasskeys}</p>
          ) : (
            <div className="divide-y divide-line">
              {passkeys.map((passkey) => (
                <CredentialRow key={passkey.id} item={passkey} icon={<KeyRound className="size-4" />} onDelete={passkeys.length > 1 ? () => setRemoving(passkey) : undefined} />
              ))}
            </div>
          )}
          <ErrorNote className="mt-3">{error}</ErrorNote>
          <Button className="mt-3" busy={busy} disabled={!passkeysSupported()} onClick={add}>
            {t.settings.addPasskey}
          </Button>
        </>
      )}
      <Confirm
        open={!!removing}
        onClose={() => setRemoving(null)}
        title={t.settings.removePasskeyTitle}
        action={t.settings.removePasskey}
        onConfirm={async () => {
          await request('DELETE', '/api/auth/passkeys/' + encodeURIComponent(removing!.id))
          await client.invalidateQueries({ queryKey: ['credentials'] })
        }}
      >
        {t.settings.removePasskeyText}
      </Confirm>
    </Section>
  )
}

function VersionNote() {
  const { version, update } = useViewer()
  const [updating, setUpdating] = useState(false)
  return (
    <p className="px-4 py-5 text-[13px] text-muted sm:px-6">
      Atoll {version} ·{' '}
      {update ? (
        <button type="button" onClick={() => setUpdating(true)} className="font-medium text-accent hover:underline">
          {t.update.versionAvailable(update)}
        </button>
      ) : (
        <a href={releasesURL} target="_blank" rel="noopener noreferrer" className="hover:text-ink hover:underline">
          {t.update.whatsNew}
        </a>
      )}
      <UpdateDialog open={updating} onClose={() => setUpdating(false)} />
    </p>
  )
}

function LanguageSection() {
  const checkIn = useCheckIn()
  return (
    <Section title={t.settings.language} description={t.settings.languageText}>
      {checkIn.data ? <ReadingLanguages saved={checkIn.data.languages} /> : checkIn.isError ? <ErrorNote>{errorMessage(checkIn.error)}</ErrorNote> : <Loading />}
    </Section>
  )
}

function SessionSection() {
  const [busy, setBusy] = useState(false)
  const signOut = async () => {
    setBusy(true)
    try {
      await forgetPush().catch(() => {})
      await request('POST', '/api/auth/logout')
      clearDrafts()
    } finally {
      // A full load drops everything the interface held about the owner.
      window.location.href = '/'
    }
  }
  return (
    <Section title={t.settings.session}>
      <Button busy={busy} onClick={signOut}>
        {t.settings.signOut}
      </Button>
    </Section>
  )
}
