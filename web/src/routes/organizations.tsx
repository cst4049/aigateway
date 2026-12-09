import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { Building2, ClipboardList, Plus, Ticket } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys, useSession } from '@/lib/queries'
import { formatDate } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { Application, Membership } from '@/lib/types'
import {
  Badge,
  Button,
  Card,
  CardBody,
  CardHeader,
  EmptyState,
  Field,
  Input,
  PageHeader,
  Spinner,
  Textarea,
  statusTone,
} from '@/components/ui'
import { capitalize } from '@/lib/utils'

const joinSchema = z.object({ code: z.string().min(4, 'Enter invite code') })
type JoinValues = z.infer<typeof joinSchema>

const applicationSchema = z.object({
  proposed_name: z.string().min(2, 'Enter a name').max(64, 'Organization name must be 2-64 characters'),
  description: z.string().max(500, 'Enter a description').optional(),
})
type ApplicationValues = z.infer<typeof applicationSchema>

export function OrganizationsPage() {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const session = useSession()

  const myOrgs = useQuery({
    queryKey: queryKeys.memberships,
    queryFn: () => api<Membership[]>('/me/organizations'),
  })
  const applications = useQuery({
    queryKey: queryKeys.applications,
    queryFn: () => api<Application[]>('/me/applications'),
  })

  const joinForm = useForm<JoinValues>({ resolver: zodResolver(joinSchema), defaultValues: { code: '' } })
  const applicationForm = useForm<ApplicationValues>({
    resolver: zodResolver(applicationSchema),
    defaultValues: { proposed_name: '', description: '' },
  })

  const join = useMutation({
    mutationFn: (values: JoinValues) => api<Membership>('/me/join', { method: 'POST', body: values }),
    onSuccess: (membership) => {
      notifySuccess(t('You joined {{name}}', { name: membership.name }))
      joinForm.reset()
      void queryClient.invalidateQueries({ queryKey: queryKeys.session })
      void queryClient.invalidateQueries({ queryKey: queryKeys.memberships })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields?.code) joinForm.setError('code', { message: error.fields.code })
      notifyError(error)
    },
  })

  const apply = useMutation({
    mutationFn: (values: ApplicationValues) => api<Application>('/me/applications', { method: 'POST', body: values }),
    onSuccess: () => {
      notifySuccess(t('Application submitted'))
      applicationForm.reset()
      void queryClient.invalidateQueries({ queryKey: queryKeys.applications })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields?.proposed_name) {
        applicationForm.setError('proposed_name', { message: error.fields.proposed_name })
      }
      notifyError(error)
    },
  })

  const cancel = useMutation({
    mutationFn: (applicationId: number) => api<{ ok: boolean }>(`/me/applications/${applicationId}/cancel`, { method: 'POST' }),
    onSuccess: () => {
      notifySuccess(t('Application cancelled'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.applications })
    },
    onError: (error) => notifyError(error),
  })

  const list = myOrgs.data ?? []

  return (
    <div>
      <PageHeader
        title={t('My organizations')}
        description={t('Each account can join at most {{count}} organizations.', { count: session.data?.max_orgs ?? 3 })}
      />

      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader title={t('Join with an invite code')} description={t('Enter invite code')} />
          <CardBody>
            <form className="space-y-4" onSubmit={joinForm.handleSubmit((values) => join.mutate(values))} noValidate>
              <Field
                label={t('Invite code')}
                htmlFor="join-code"
                error={joinForm.formState.errors.code?.message ? t(joinForm.formState.errors.code.message) : undefined}
              >
                <Input id="join-code" placeholder="ORG-XXXXX-XXXXX" autoComplete="off" {...joinForm.register('code')} />
              </Field>
              <Button type="submit" loading={join.isPending}>
                <Ticket className="size-4" aria-hidden="true" />
                {t('Join')}
              </Button>
            </form>
          </CardBody>
        </Card>

        <Card>
          <CardHeader
            title={t('Apply to create an organization')}
            description={t('You can request a new organization. A platform administrator will review it and you will become its owner.')}
          />
          <CardBody>
            <form className="space-y-4" onSubmit={applicationForm.handleSubmit((values) => apply.mutate(values))} noValidate>
              <Field
                label={t('Proposed organization name')}
                htmlFor="apply-name"
                error={applicationForm.formState.errors.proposed_name?.message ? t(applicationForm.formState.errors.proposed_name.message) : undefined}
              >
                <Input id="apply-name" {...applicationForm.register('proposed_name')} />
              </Field>
              <Field
                label={t('Tell us about your organization')}
                htmlFor="apply-description"
                error={applicationForm.formState.errors.description?.message ? t(applicationForm.formState.errors.description.message) : undefined}
              >
                <Textarea id="apply-description" rows={3} {...applicationForm.register('description')} />
              </Field>
              <Button type="submit" loading={apply.isPending}>
                <Plus className="size-4" aria-hidden="true" />
                {t('Submit application')}
              </Button>
            </form>
          </CardBody>
        </Card>
      </div>

      <Card className="mt-6">
        <CardHeader title={t('Your organizations')} />
        {myOrgs.isPending ? (
          <div className="flex justify-center py-10"><Spinner /></div>
        ) : list.length === 0 ? (
          <EmptyState icon={<Building2 className="size-6" />} title={t('No organizations yet. Join one with an invite code or apply to create one.')} />
        ) : (
          <ul className="grid gap-3 p-5 sm:grid-cols-2">
            {list.map((membership) => (
              <li key={membership.organization_id} className="flex items-center gap-3 rounded-xl border p-4">
                <span className="flex size-10 items-center justify-center rounded-xl bg-accent font-semibold text-accent-foreground">
                  {membership.name.slice(0, 1).toUpperCase()}
                </span>
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{membership.name}</p>
                  <p className="text-xs text-muted-foreground">{t('Member since')} {formatDate(membership.joined_at, i18n.language)}</p>
                </div>
                <Badge tone={membership.role === 'owner' ? 'success' : membership.role === 'admin' ? 'accent' : 'neutral'}>
                  {t(capitalize(membership.role))}
                </Badge>
                <Button size="sm" variant="outline" onClick={() => void navigate({ to: '/orgs/$orgId', params: { orgId: String(membership.organization_id) } })}>
                  {t('Open')}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </Card>

      <Card className="mt-6">
        <CardHeader title={t('My applications')} />
        {applications.isPending ? (
          <div className="flex justify-center py-10"><Spinner /></div>
        ) : (applications.data?.length ?? 0) === 0 ? (
          <EmptyState icon={<ClipboardList className="size-6" />} title={t('No applications yet')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Proposed name')}</th>
                  <th className="px-5 py-3 font-medium">{t('Description')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 font-medium">{t('Applied on')}</th>
                  <th className="px-5 py-3 font-medium">{t('Review note')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {applications.data?.map((application) => (
                  <tr key={application.id}>
                    <td className="px-5 py-3 font-medium">{application.proposed_name}</td>
                    <td className="max-w-xs truncate px-5 py-3 text-muted-foreground">{application.description || '—'}</td>
                    <td className="px-5 py-3"><Badge tone={statusTone(application.status)}>{t(capitalize(application.status))}</Badge></td>
                    <td className="px-5 py-3 text-muted-foreground">{formatDate(application.created_at, i18n.language)}</td>
                    <td className="max-w-xs truncate px-5 py-3 text-muted-foreground">{application.review_note || '—'}</td>
                    <td className="px-5 py-3 text-right">
                      {application.status === 'pending' ? (
                        <Button
                          size="sm"
                          variant="ghost"
                          loading={cancel.isPending && cancel.variables === application.id}
                          onClick={() => cancel.mutate(application.id)}
                        >
                          {t('Cancel application')}
                        </Button>
                      ) : null}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  )
}
