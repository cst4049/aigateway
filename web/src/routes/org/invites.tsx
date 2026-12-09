import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { KeyRound, Plus, Ticket, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatDateTime } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { Invite, Unit } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, CopyButton, EmptyState, Field, Input, Modal, Select, Spinner, statusTone } from '@/components/ui'
import { capitalize } from '@/lib/utils'
import { useOrg } from './layout'

const inviteSchema = z.object({
  unit_id: z.string(),
  max_uses: z.number().int().min(1, 'Required').max(1000, 'Required'),
  expires_hours: z.number().int().min(1, 'Required').max(2160, 'Required'),
})
type InviteValues = z.infer<typeof inviteSchema>

export function OrgInvitesPage() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const { org, canManage } = useOrg()
  const [createOpen, setCreateOpen] = useState(false)
  const [createdCode, setCreatedCode] = useState<string | null>(null)
  const [revoking, setRevoking] = useState<Invite | null>(null)

  const invites = useQuery({
    queryKey: queryKeys.orgInvites(org.id),
    queryFn: () => api<Invite[]>(`/orgs/${org.id}/invites`),
    enabled: canManage,
  })
  const units = useQuery({
    queryKey: queryKeys.orgUnits(org.id),
    queryFn: () => api<Unit[]>(`/orgs/${org.id}/units`),
    enabled: canManage,
  })

  const form = useForm<InviteValues>({
    resolver: zodResolver(inviteSchema),
    defaultValues: { unit_id: '', max_uses: 1, expires_hours: 168 },
  })

  const create = useMutation({
    mutationFn: (values: InviteValues) =>
      api<{ invite: Invite; code: string }>(`/orgs/${org.id}/invites`, {
        method: 'POST',
        body: {
          unit_id: values.unit_id ? Number(values.unit_id) : null,
          max_uses: values.max_uses,
          expires_hours: values.expires_hours,
        },
      }),
    onSuccess: (result) => {
      setCreateOpen(false)
      setCreatedCode(result.code)
      form.reset({ unit_id: '', max_uses: 1, expires_hours: 168 })
      notifySuccess(t('Invite code created'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.orgInvites(org.id) })
    },
    onError: (error) => notifyError(error),
  })

  const revoke = useMutation({
    mutationFn: (inviteId: number) => api<{ ok: boolean }>(`/orgs/${org.id}/invites/${inviteId}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Invite revoked'))
      setRevoking(null)
      void queryClient.invalidateQueries({ queryKey: queryKeys.orgInvites(org.id) })
    },
    onError: (error) => notifyError(error),
  })

  if (!canManage) {
    return <EmptyState icon={<KeyRound className="size-6" />} title={t('Only organization owners and admins can manage these settings.')} />
  }

  return (
    <div className="space-y-6">
      {createdCode ? (
        <Card className="border-primary/30 bg-accent/50">
          <CardBody className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <p className="text-sm font-medium">{t('Invite code created')}</p>
              <p className="mt-1 text-xs text-muted-foreground">{t('Share this code with the person you want to invite. It is shown only once.')}</p>
              <p className="mt-3 font-mono text-lg font-semibold tracking-wider">{createdCode}</p>
            </div>
            <div className="flex gap-2">
              <CopyButton value={createdCode} label={t('Copy code')} />
              <Button variant="outline" size="sm" onClick={() => setCreatedCode(null)}>{t('Dismiss')}</Button>
            </div>
          </CardBody>
        </Card>
      ) : null}

      <Card>
        <CardHeader
          title={t('Invites')}
          description={t('Share this code with the person you want to invite. It is shown only once.')}
          actions={
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <Plus className="size-4" aria-hidden="true" />
              {t('Create invite')}
            </Button>
          }
        />
        {invites.isPending ? (
          <div className="flex justify-center py-10"><Spinner /></div>
        ) : (invites.data?.length ?? 0) === 0 ? (
          <EmptyState icon={<Ticket className="size-6" />} title={t('No invites yet')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Code prefix')}</th>
                  <th className="px-5 py-3 font-medium">{t('Department')}</th>
                  <th className="px-5 py-3 font-medium">{t('Used')}</th>
                  <th className="px-5 py-3 font-medium">{t('Expires')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {invites.data?.map((invite) => (
                  <tr key={invite.id}>
                    <td className="px-5 py-3 font-mono font-medium">{invite.code_prefix}…</td>
                    <td className="px-5 py-3 text-muted-foreground">
                      {units.data?.find((unit) => unit.id === invite.unit_id)?.path ?? t('Unassigned')}
                    </td>
                    <td className="px-5 py-3 tabular-nums">{invite.used_count} / {invite.max_uses}</td>
                    <td className="px-5 py-3 text-muted-foreground">{formatDateTime(invite.expires_at, i18n.language)}</td>
                    <td className="px-5 py-3"><Badge tone={statusTone(invite.status)}>{t(capitalize(invite.status))}</Badge></td>
                    <td className="px-5 py-3 text-right">
                      {invite.status === 'active' && invite.used_count < invite.max_uses ? (
                        <Button variant="ghost" size="sm" onClick={() => setRevoking(invite)}>
                          <Trash2 className="size-4 text-danger" aria-hidden="true" />
                          {t('Revoke')}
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

      <Modal
        open={createOpen}
        title={t('Create invite')}
        description={t('Invite members')}
        onClose={() => setCreateOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>{t('Cancel')}</Button>
            <Button loading={create.isPending} onClick={form.handleSubmit((values) => create.mutate(values))}>{t('Create')}</Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={form.handleSubmit((values) => create.mutate(values))} noValidate>
          <Field label={t('Department')} htmlFor="invite-unit">
            <Select id="invite-unit" {...form.register('unit_id')}>
              <option value="">{t('Unassigned')}</option>
              {units.data?.map((unit) => (
                <option key={unit.id} value={unit.id}>{unit.path}</option>
              ))}
            </Select>
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label={t('Max uses')} htmlFor="invite-max" error={form.formState.errors.max_uses?.message ? t(form.formState.errors.max_uses.message) : undefined}>
              <Input id="invite-max" type="number" min={1} max={1000} {...form.register('max_uses', { valueAsNumber: true })} />
            </Field>
            <Field label={t('Expires in (hours)')} htmlFor="invite-expiry" error={form.formState.errors.expires_hours?.message ? t(form.formState.errors.expires_hours.message) : undefined}>
              <Input id="invite-expiry" type="number" min={1} max={2160} {...form.register('expires_hours', { valueAsNumber: true })} />
            </Field>
          </div>
        </form>
      </Modal>

      <Modal
        open={Boolean(revoking)}
        title={t('Revoke invite')}
        description={revoking ? `${revoking.code_prefix}…` : undefined}
        onClose={() => setRevoking(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setRevoking(null)}>{t('Cancel')}</Button>
            <Button variant="danger" loading={revoke.isPending} onClick={() => revoking && revoke.mutate(revoking.id)}>{t('Revoke')}</Button>
          </>
        }
      >
        <p className="text-sm text-muted-foreground">{t('This action cannot be undone.')}</p>
      </Modal>
    </div>
  )
}
