import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Megaphone, Pencil, Plus, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { formatDateTime } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { Announcement } from '@/lib/types'
import { Badge, Button, Card, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, Textarea, statusTone } from '@/components/ui'

interface AnnouncementDraft {
  title: string
  body: string
  level: Announcement['level']
  status: Announcement['status']
  pinned: boolean
}

const emptyDraft: AnnouncementDraft = {
  title: '',
  body: '',
  level: 'info',
  status: 'active',
  pinned: false,
}

export function AdminAnnouncementsPage() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Announcement | null>(null)
  const [draft, setDraft] = useState<AnnouncementDraft>(emptyDraft)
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
    mutationFn: (values: AnnouncementDraft) => {
      if (editing) {
        return api<Announcement>(`/admin/announcements/${editing.id}`, { method: 'PATCH', body: values })
      }
      return api<Announcement>('/admin/announcements', { method: 'POST', body: values })
    },
    onSuccess: () => {
      notifySuccess(editing ? t('Announcement updated') : t('Announcement published'))
      setFormOpen(false)
      setEditing(null)
      setDraft(emptyDraft)
      setFormError('')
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
    setFormError('')
    setFormOpen(true)
  }

  function openEdit(item: Announcement) {
    setEditing(item)
    setDraft({ title: item.title, body: item.body, level: item.level, status: item.status, pinned: item.pinned })
    setFormError('')
    setFormOpen(true)
  }

  function submit() {
    if (!draft.title.trim()) {
      setFormError(t('Enter a title'))
      return
    }
    if (!draft.body.trim()) {
      setFormError(t('Enter a message'))
      return
    }
    setFormError('')
    save.mutate(draft)
  }

  return (
    <div>
      <PageHeader
        title={t('Announcements')}
        description={t('Publish notices for every signed-in user. Pinned notices stay at the top.')}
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
                  <th className="px-5 py-3 font-medium">{t('Published')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {announcements.data?.map((item) => (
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
                      <Badge tone={statusTone(item.status)}>{t(item.status === 'active' ? 'Published' : 'Hidden')}</Badge>
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">
                      {item.published_at ? formatDateTime(item.published_at, i18n.language) : '—'}
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="sm" onClick={() => openEdit(item)} aria-label={t('Edit')}>
                          <Pencil className="size-4" aria-hidden="true" />
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => setDeleting(item)} aria-label={t('Delete')}>
                          <Trash2 className="size-4 text-danger" aria-hidden="true" />
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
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
            <Button loading={save.isPending} onClick={submit}>{editing ? t('Save changes') : t('Publish')}</Button>
          </>
        }
      >
        <div className="space-y-4">
          <Field label={t('Title')} htmlFor="announcement-title">
            <Input id="announcement-title" maxLength={120} value={draft.title} onChange={(event) => setDraft({ ...draft, title: event.target.value })} />
          </Field>
          <Field label={t('Message')} htmlFor="announcement-body">
            <Textarea id="announcement-body" maxLength={2000} rows={6} value={draft.body} onChange={(event) => setDraft({ ...draft, body: event.target.value })} />
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Level')} htmlFor="announcement-level">
              <Select id="announcement-level" value={draft.level} onChange={(event) => setDraft({ ...draft, level: event.target.value as Announcement['level'] })}>
                <option value="info">{t('Info')}</option>
                <option value="warning">{t('Warning')}</option>
                <option value="critical">{t('Critical')}</option>
              </Select>
            </Field>
            <Field label={t('Status')} htmlFor="announcement-status">
              <Select id="announcement-status" value={draft.status} onChange={(event) => setDraft({ ...draft, status: event.target.value as Announcement['status'] })}>
                <option value="active">{t('Published')}</option>
                <option value="disabled">{t('Hidden')}</option>
              </Select>
            </Field>
          </div>
          <label className="flex items-center gap-2 text-sm font-medium">
            <input type="checkbox" className="size-4 rounded border" checked={draft.pinned} onChange={(event) => setDraft({ ...draft, pinned: event.target.checked })} />
            {t('Pin to the top')}
          </label>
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
