import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Check, ClipboardList, X } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import { formatDateTime } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { Application } from '@/lib/types'
import { Badge, Button, Card, EmptyState, Field, Modal, PageHeader, Pagination, Select, Spinner, statusTone, Textarea } from '@/components/ui'
import { capitalize } from '@/lib/utils'

const STATUSES = ['pending', 'approved', 'rejected', 'cancelled', 'all'] as const

export function AdminApplicationsPage(props: { embedded?: boolean }) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [status, setStatus] = useState<string>('pending')
  const [page, setPage] = useState(1)
  const [reviewing, setReviewing] = useState<Application | null>(null)
  const [note, setNote] = useState('')

  const applications = useQuery({
    queryKey: queryKeys.adminApplications(status, page),
    queryFn: () => apiList<Application>(`/admin/applications${buildQuery({ status, page, page_size: 20 })}`),
  })

  const review = useMutation({
    mutationFn: (input: { applicationId: number; approve: boolean; note: string }) =>
      api<Application>(`/admin/applications/${input.applicationId}/review`, {
        method: 'POST',
        body: { approve: input.approve, note: input.note },
      }),
    onSuccess: (result) => {
      notifySuccess(t(result.status === 'approved' ? 'Application approved' : 'Application rejected'))
      setReviewing(null)
      setNote('')
      void queryClient.invalidateQueries({ queryKey: ['admin', 'applications'] })
      void queryClient.invalidateQueries({ queryKey: ['admin', 'orgs'] })
    },
    onError: (error) => notifyError(error),
  })

  return (
    <div>
      {props.embedded ? null : (
        <PageHeader title={t('Applications')} description={t('Review requests to create new organizations.')} />
      )}

      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-4">
          <Select
            className="w-44"
            aria-label={t('Status')}
            value={status}
            onChange={(event) => {
              setStatus(event.target.value)
              setPage(1)
            }}
          >
            {STATUSES.map((value) => (
              <option key={value} value={value}>{t(capitalize(value))}</option>
            ))}
          </Select>
          <span className="text-sm text-muted-foreground">{t('{{count}} total', { count: applications.data?.meta.total ?? 0 })}</span>
        </div>

        {applications.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (applications.data?.data.length ?? 0) === 0 ? (
          <EmptyState icon={<ClipboardList className="size-6" />} title={t('No applications found')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Applicant')}</th>
                  <th className="px-5 py-3 font-medium">{t('Proposed name')}</th>
                  <th className="px-5 py-3 font-medium">{t('Description')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 font-medium">{t('Submitted')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {applications.data?.data.map((application) => (
                  <tr key={application.id}>
                    <td className="px-5 py-3">
                      <p className="font-medium">{application.applicant_name || `#${application.applicant_user_id}`}</p>
                      <p className="text-xs text-muted-foreground">#{application.applicant_user_id}</p>
                    </td>
                    <td className="px-5 py-3 font-medium">{application.proposed_name}</td>
                    <td className="px-5 py-3">
                      <p className="max-w-sm truncate text-muted-foreground" title={application.description}>{application.description || '—'}</p>
                      {application.review_note ? (
                        <p className="mt-1 max-w-sm truncate text-xs text-muted-foreground">{t('Note')}: {application.review_note}</p>
                      ) : null}
                    </td>
                    <td className="px-5 py-3"><Badge tone={statusTone(application.status)}>{t(capitalize(application.status))}</Badge></td>
                    <td className="px-5 py-3 text-muted-foreground">{formatDateTime(application.created_at, i18n.language)}</td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        {application.status === 'pending' ? (
                          <Button variant="ghost" size="sm" onClick={() => { setReviewing(application); setNote('') }}>
                            {t('Review')}
                          </Button>
                        ) : null}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pagination page={page} pageSize={20} total={applications.data?.meta.total ?? 0} onPage={setPage} />
      </Card>

      <Modal
        open={Boolean(reviewing)}
        title={t('Review application')}
        description={reviewing?.proposed_name}
        onClose={() => setReviewing(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setReviewing(null)}>{t('Cancel')}</Button>
            <Button
              variant="danger"
              loading={review.isPending}
              onClick={() => reviewing && review.mutate({ applicationId: reviewing.id, approve: false, note })}
            >
              <X className="size-4" aria-hidden="true" />
              {t('Reject')}
            </Button>
            <Button
              loading={review.isPending}
              onClick={() => reviewing && review.mutate({ applicationId: reviewing.id, approve: true, note })}
            >
              <Check className="size-4" aria-hidden="true" />
              {t('Approve')}
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <div className="rounded-lg border px-3 py-2 text-sm">
            <p className="text-xs text-muted-foreground">{t('Applicant')}</p>
            <p className="font-medium">{reviewing?.applicant_name || `#${reviewing?.applicant_user_id}`}</p>
          </div>
          {reviewing?.description ? <p className="text-sm text-muted-foreground">{reviewing.description}</p> : null}
          <Field label={t('Review note')} htmlFor="review-note" hint={t('Optional. Visible to the applicant.')}>
            <Textarea id="review-note" rows={3} maxLength={500} value={note} onChange={(event) => setNote(event.target.value)} />
          </Field>
          <p className="text-xs text-muted-foreground">{t('Approving creates the organization and makes the applicant its owner.')}</p>
        </div>
      </Modal>
    </div>
  )
}
