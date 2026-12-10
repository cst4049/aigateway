import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Megaphone, Pencil, Pin, PinOff, Plus, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { formatDateTime } from '@/lib/format'
import { announcementDismissRuleLabelKey, announcementState } from '@/lib/announcements'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { Announcement, AnnouncementDismissRule, AnnouncementStatus } from '@/lib/types'
import { Badge, Button, Card, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, Textarea } from '@/components/ui'

type PublishMode = 'now' | 'scheduled'

interface AnnouncementDraft {
  title: string
  body: string
  level: Announcement['level']
  dismiss_rule: AnnouncementDismissRule
  pinned: boolean
  schedule_at: string
}

const emptyDraft: AnnouncementDraft = {
  title: '',
  body: '',
  level: 'info',
  dismiss_rule: 'never',
  pinned: false,
  schedule_at: '',
}

// datetime-local inputs use the browser's local time, while the API stores
// RFC3339. These helpers convert in both directions without losing the zone.
function toLocalInput(value: string | null) {
  if (!value) return ''
  const date = new Date(value)
  const local = new Date(date.getTime() - date.getTimezoneOffset() * 60_000)
  return local.toISOString().slice(0, 16)
}

function toISOString(value: string) {
  return value ? new Date(value).toISOString() : null
}

function draftPayload(draft: AnnouncementDraft, editing: Announcement | null, mode: PublishMode) {
  // Publishing now keeps the original publish time when the notice is already
  // live; otherwise it starts at the current moment. Scheduling stores a pending
  // notice whose publish time publishes it without a background job.
  const publishAt = mode === 'scheduled'
    ? toISOString(draft.schedule_at)
    : editing?.published_at && new Date(editing.published_at).getTime() <= Date.now()
      ? editing.published_at
      : new Date().toISOString()
  return {
    title: draft.title,
    body: draft.body,
    level: draft.level,
    dismiss_rule: draft.dismiss_rule,
    pinned: draft.pinned,
    publish_at: publishAt,
    status: mode === 'scheduled' ? 'pending' : 'published',
  }
}

export function AdminAnnouncementsPage() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Announcement | null>(null)
  const [draft, setDraft] = useState<AnnouncementDraft>(emptyDraft)
  const [showSchedule, setShowSchedule] = useState(false)
  const [formError, setFormError] = useState('')
  const [deleting, setDeleting] = useState<Announcement | null>(null)

  const announcements = useQuery({
    queryKey: ['admin', 'announcements'],
    queryFn: () => api<Announcement[]>('/admin/announcements'),
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['admin', 'announcements'] })
    void queryClient.invalidateQueries({ queryKey: ['announcements'] })
  }

  const save = useMutation({
    mutationFn: (values: { draft: AnnouncementDraft; mode: PublishMode }) => {
      const body = draftPayload(values.draft, editing, values.mode)
      if (editing) {
        return api<Announcement>(`/admin/announcements/${editing.id}`, { method: 'PATCH', body })
      }
      return api<Announcement>('/admin/announcements', { method: 'POST', body })
    },
    onSuccess: () => {
      notifySuccess(editing ? t('Announcement updated') : t('Announcement created'))
      setFormOpen(false)
      setEditing(null)
      setDraft(emptyDraft)
      setShowSchedule(false)
      setFormError('')
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const setStatus = useMutation({
    mutationFn: (values: { item: Announcement; status: AnnouncementStatus }) =>
      api<Announcement>(`/admin/announcements/${values.item.id}/status`, {
        method: 'PATCH',
        body: { status: values.status },
      }),
    onSuccess: () => {
      notifySuccess(t('Announcement updated'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const setPinned = useMutation({
    mutationFn: (values: { item: Announcement; pinned: boolean }) =>
      api<Announcement>(`/admin/announcements/${values.item.id}/pin`, {
        method: 'PATCH',
        body: { pinned: values.pinned },
      }),
    onSuccess: (_result, values) => {
      notifySuccess(values.pinned ? t('Announcement pinned') : t('Announcement unpinned'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const remove = useMutation({
    mutationFn: (item: Announcement) => api<{ ok: boolean }>(`/admin/announcements/${item.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Announcement deleted'))
      setDeleting(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setDeleting(null)
    },
  })

  function openCreate() {
    setEditing(null)
    setDraft(emptyDraft)
    setShowSchedule(false)
    setFormError('')
    setFormOpen(true)
  }

  function openEdit(item: Announcement) {
    setEditing(item)
    const scheduled = item.status === 'pending' && item.published_at !== null
    setDraft({
      title: item.title,
      body: item.body,
      level: item.level,
      dismiss_rule: item.dismiss_rule,
      pinned: item.pinned,
      schedule_at: scheduled ? toLocalInput(item.published_at) : '',
    })
    setShowSchedule(scheduled)
    setFormError('')
    setFormOpen(true)
  }

  function submit(mode: PublishMode) {
    if (!draft.title.trim()) {
      setFormError(t('Enter a title'))
      return
    }
    if (!draft.body.trim()) {
      setFormError(t('Enter a message'))
      return
    }
    if (mode === 'scheduled') {
      if (!draft.schedule_at) {
        setShowSchedule(true)
        setFormError(t('Choose a scheduled publish time'))
        return
      }
      if (new Date(draft.schedule_at).getTime() <= Date.now()) {
        setShowSchedule(true)
        setFormError(t('Choose a publish time in the future'))
        return
      }
    }
    setFormError('')
    save.mutate({ draft, mode })
  }

  return (
    <div>
      <PageHeader
        title={t('Announcements')}
        description={t('Publish notices immediately or schedule them for later. A pinned notice scrolls above the top bar once it is published.')}
        actions={
          <Button onClick={openCreate}>
            <Plus className="size-4" aria-hidden="true" />
            {t('New announcement')}
          </Button>
        }
      />

      <Card>
        {announcements.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (announcements.data?.length ?? 0) === 0 ? (
          <EmptyState icon={<Megaphone className="size-6" />} title={t('No announcements yet')} description={t('Publish a notice to reach every user.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Title')}</th>
                  <th className="px-5 py-3 font-medium">{t('Level')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 font-medium">{t('Publish time')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {announcements.data?.map((item) => {
                  const state = announcementState(item)
                  const stateLabel = state === 'pending'
                    ? t('Pending publish')
                    : state === 'hidden'
                      ? t('Hidden')
                      : t('Published')
                  return (
                    <tr key={item.id}>
                      <td className="max-w-md px-5 py-3">
                        <div className="flex flex-wrap items-center gap-2">
                          <p className="font-medium">{item.title}</p>
                          {item.pinned ? <Badge tone="accent">{t('Pinned')}</Badge> : null}
                        </div>
                        <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">{item.body}</p>
                      </td>
                      <td className="px-5 py-3">
                        <Badge tone={item.level === 'critical' ? 'danger' : item.level === 'warning' ? 'warning' : 'neutral'}>
                          {t(capitalize(item.level))}
                        </Badge>
                      </td>
                      <td className="px-5 py-3">
                        <Badge tone={state === 'published' ? 'success' : state === 'pending' ? 'warning' : 'neutral'}>
                          {stateLabel}
                        </Badge>
                      </td>
                      <td className="px-5 py-3 text-xs text-muted-foreground">
                        <p>{item.published_at ? formatDateTime(item.published_at, i18n.language) : '—'}</p>
                      </td>
                      <td className="px-5 py-3">
                        <div className="flex flex-wrap items-center justify-end gap-1">
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={setPinned.isPending}
                            onClick={() => setPinned.mutate({ item, pinned: !item.pinned })}
                          >
                            {item.pinned
                              ? <PinOff className="size-4" aria-hidden="true" />
                              : <Pin className="size-4" aria-hidden="true" />}
                            {item.pinned ? t('Unpin') : t('Pin to the top')}
                          </Button>
                          {state !== 'published' ? (
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={setStatus.isPending}
                              onClick={() => setStatus.mutate({ item, status: 'published' })}
                            >
                              {t('Publish')}
                            </Button>
                          ) : (
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={setStatus.isPending}
                              onClick={() => setStatus.mutate({ item, status: 'pending' })}
                            >
                              {t('Withdraw')}
                            </Button>
                          )}
                          {state !== 'hidden' ? (
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={setStatus.isPending}
                              onClick={() => setStatus.mutate({ item, status: 'hidden' })}
                            >
                              {t('Hide')}
                            </Button>
                          ) : null}
                          <Button variant="ghost" size="sm" onClick={() => openEdit(item)} aria-label={t('Edit')}>
                            <Pencil className="size-4" aria-hidden="true" />
                          </Button>
                          <Button variant="ghost" size="sm" onClick={() => setDeleting(item)} aria-label={t('Delete')}>
                            <Trash2 className="size-4 text-danger" aria-hidden="true" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Modal
        open={formOpen}
        wide
        title={editing ? t('Edit announcement') : t('New announcement')}
        onClose={() => setFormOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setFormOpen(false)}>{t('Cancel')}</Button>
            <Button
              variant="outline"
              loading={save.isPending && save.variables?.mode === 'scheduled'}
              onClick={() => submit('scheduled')}
            >
              {t('Schedule publish')}
            </Button>
            <Button
              loading={save.isPending && save.variables?.mode === 'now'}
              onClick={() => submit('now')}
            >
              {t('Publish')}
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <Field label={t('Title')} htmlFor="announcement-title">
            <Input id="announcement-title" maxLength={120} value={draft.title} onChange={(event) => setDraft({ ...draft, title: event.target.value })} />
          </Field>
          <Field label={t('Message')} htmlFor="announcement-body" hint={t('Markdown is supported: headings, lists, quotes, code and links.')}>
            <Textarea id="announcement-body" maxLength={4000} rows={8} value={draft.body} onChange={(event) => setDraft({ ...draft, body: event.target.value })} />
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Level')} htmlFor="announcement-level">
              <Select id="announcement-level" value={draft.level} onChange={(event) => setDraft({ ...draft, level: event.target.value as Announcement['level'] })}>
                <option value="info">{t('Info')}</option>
                <option value="warning">{t('Warning')}</option>
                <option value="critical">{t('Critical')}</option>
              </Select>
            </Field>
            <Field label={t('Dismissal rule')} htmlFor="announcement-dismiss" hint={t('Controls how a notice behaves after a user closes it.')}>
              <Select
                id="announcement-dismiss"
                value={draft.dismiss_rule}
                onChange={(event) => setDraft({ ...draft, dismiss_rule: event.target.value as AnnouncementDismissRule })}
              >
                <option value="never">{t(announcementDismissRuleLabelKey.never)}</option>
                <option value="daily">{t(announcementDismissRuleLabelKey.daily)}</option>
              </Select>
            </Field>
          </div>
          <div className="rounded-xl border p-4">
            <label className="flex items-center gap-2 text-sm font-medium">
              <input
                type="checkbox"
                className="size-4 rounded border"
                checked={draft.pinned}
                onChange={(event) => setDraft({ ...draft, pinned: event.target.checked })}
              />
              {t('Pin to the top')}
            </label>
            <p className="mt-1 text-xs text-muted-foreground">{t('Pinned notices scroll above the top bar once they are published.')}</p>
          </div>
          {showSchedule ? (
            <Field label={t('Scheduled publish time')} htmlFor="announcement-publish-at" hint={t('The notice publishes automatically at this time.')}>
              <Input
                id="announcement-publish-at"
                type="datetime-local"
                value={draft.schedule_at}
                onChange={(event) => setDraft({ ...draft, schedule_at: event.target.value })}
              />
            </Field>
          ) : null}
          {formError ? <p className="text-sm text-danger">{formError}</p> : null}
        </div>
      </Modal>

      <ConfirmDialog
        open={deleting !== null}
        title={t('Delete announcement')}
        description={deleting ? t('Delete “{{title}}”? Users will stop seeing it immediately.', { title: deleting.title }) : undefined}
        confirmLabel={t('Delete')}
        destructive
        pending={remove.isPending}
        onClose={() => setDeleting(null)}
        onConfirm={() => { if (deleting) remove.mutate(deleting) }}
      />
    </div>
  )
}

function capitalize(value: string): string {
  return value ? value[0].toUpperCase() + value.slice(1) : value
}
