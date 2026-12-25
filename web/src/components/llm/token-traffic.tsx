import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Gauge, Pencil, Plus, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import type { APIToken } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import { Badge, Button, Card, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, statusTone } from '@/components/ui'

interface TokenTrafficControlProps {
  apiBase: string
  // mineOnly asks the server for the caller's own organization keys even when
  // the caller manages the organization. Members are always limited to their
  // own keys.
  mineOnly?: boolean
  title: string
  description: string
  // personal keys inherit the personal default; organization keys inherit the
  // member limit assigned by the organization.
  context: 'personal' | 'org'
  // tokensPath is where the workspace creates API keys. A traffic rule always
  // targets an existing key, so the empty state and the create dialog point
  // there.
  tokensPath: string
}

// hasRule reports whether a key has an explicit traffic rule. Keys without one
// inherit the limit from the level above and are not listed here, so the list
// starts empty until a rule is created.
function hasRule(token: APIToken): boolean {
  return token.rpm !== null || token.tpm !== null
}

// TokenTrafficControl manages the traffic rules for API keys. A rule is the
// explicit RPM/TPM pair stored for one key; creating a rule for a key that has
// none and removing a rule both leave the key itself untouched.
export function TokenTrafficControl(props: TokenTrafficControlProps) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [editing, setEditing] = useState<APIToken | null>(null)
  const [rpm, setRpm] = useState('')
  const [tpm, setTpm] = useState('')
  const [deleting, setDeleting] = useState<APIToken | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [newTokenID, setNewTokenID] = useState('')
  const [newRpm, setNewRpm] = useState('')
  const [newTpm, setNewTpm] = useState('')
  const [formError, setFormError] = useState('')

  const listURL = props.mineOnly ? `${props.apiBase}/tokens?mine=1` : `${props.apiBase}/tokens`
  const tokens = useQuery({
    queryKey: queryKeys.tokens(listURL),
    queryFn: () => api<APIToken[]>(listURL),
  })

  const allTokens = tokens.data ?? []
  const rules = allTokens.filter(hasRule)
  // A revoked key cannot be limited; only active or disabled keys can receive a
  // new rule.
  const available = allTokens.filter((token) => !hasRule(token) && token.status !== 'revoked')

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['llm', 'tokens'] })

  const save = useMutation({
    mutationFn: (token: APIToken) =>
      api<APIToken>(`${props.apiBase}/tokens/${token.id}/traffic`, {
        method: 'PATCH',
        // An empty field removes that dimension so the key inherits the limit
        // above; an explicit zero blocks the key.
        body: { rpm: rpm === '' ? null : Number(rpm), tpm: tpm === '' ? null : Number(tpm) },
      }),
    onSuccess: () => {
      notifySuccess(t('Traffic limits updated'))
      setEditing(null)
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const create = useMutation({
    mutationFn: () =>
      api<APIToken>(`${props.apiBase}/tokens/${Number(newTokenID)}/traffic`, {
        method: 'PATCH',
        body: { rpm: newRpm === '' ? null : Number(newRpm), tpm: newTpm === '' ? null : Number(newTpm) },
      }),
    onSuccess: () => {
      notifySuccess(t('Traffic rule created'))
      setCreateOpen(false)
      setFormError('')
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const remove = useMutation({
    mutationFn: (token: APIToken) =>
      api<APIToken>(`${props.apiBase}/tokens/${token.id}/traffic`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Traffic rule deleted'))
      setDeleting(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setDeleting(null)
    },
  })

  function openCreate() {
    setFormError('')
    setNewTokenID(available[0] ? String(available[0].id) : '')
    setNewRpm('')
    setNewTpm('')
    setCreateOpen(true)
  }

  function openEdit(token: APIToken) {
    setFormError('')
    setEditing(token)
    setRpm(token.rpm == null ? '' : String(token.rpm))
    setTpm(token.tpm == null ? '' : String(token.tpm))
  }

  function submitCreate() {
    if (!newTokenID) {
      setFormError(t('Select an API key'))
      return
    }
    if (newRpm === '' && newTpm === '') {
      setFormError(t('Enter an RPM or TPM limit.'))
      return
    }
    setFormError('')
    create.mutate()
  }

  function submitEdit() {
    if (rpm === '' && tpm === '') {
      setFormError(t('Enter an RPM or TPM limit.'))
      return
    }
    setFormError('')
    if (editing) save.mutate(editing)
  }

  const number = (value: number) => value.toLocaleString(i18n.language)
  const inheritHint = t('Leave empty to inherit the limit above; zero blocks calls.')
  const newRuleAction = (
    <Button onClick={openCreate} disabled={!tokens.isPending && available.length === 0}>
      <Plus className="size-4" aria-hidden="true" />
      {t('New rule')}
    </Button>
  )

  return (
    <div>
      <PageHeader title={props.title} description={props.description} actions={available.length > 0 ? newRuleAction : undefined} />
      <Card>
        {tokens.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : allTokens.length === 0 ? (
          <EmptyState
            icon={<Gauge className="size-6" />}
            title={t('No API keys yet')}
            description={t('Create an API key first, then add a traffic rule for it.')}
            action={
              <Button asChild size="sm">
                <Link to={props.tokensPath as never}>{t('API keys')}</Link>
              </Button>
            }
          />
        ) : rules.length === 0 ? (
          <EmptyState
            icon={<Gauge className="size-6" />}
            title={t('No traffic rules yet')}
            description={t('Create a rule to limit how often an API key can be called. Keys without a rule inherit the limit from the level above.')}
            action={available.length > 0 ? (
              <Button size="sm" onClick={openCreate}>
                <Plus className="size-4" aria-hidden="true" />
                {t('New rule')}
              </Button>
            ) : undefined}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Token')}</th>
                  <th className="px-5 py-3 font-medium">{t('Effective limits')}</th>
                  <th className="px-5 py-3 font-medium">{t('Configured limits')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {rules.map((token) => {
                  const rpmCapped = token.rpm != null && token.rpm > 0 && token.effective_rpm > 0 && token.rpm > token.effective_rpm
                  const tpmCapped = token.tpm != null && token.tpm > 0 && token.effective_tpm > 0 && token.tpm > token.effective_tpm
                  // An effective value of zero means an explicit zero somewhere
                  // in the chain blocks the key.
                  const effectiveText = (value: number, unit: 'RPM' | 'TPM') =>
                    value > 0 ? t(`{{count}} ${unit}`, { count: number(value) }) : value === 0 ? t('Blocked') : t(unit === 'RPM' ? 'No rate limit' : 'No token limit')
                  const configuredText = (value: number | null, unit: 'RPM' | 'TPM') =>
                    value == null ? inheritHint : value === 0 ? t('Blocked') : t(`{{count}} ${unit}`, { count: number(value) })
                  return (
                    <tr key={token.id}>
                      <td className="px-5 py-3">
                        <p className="font-medium">{token.name}</p>
                        <p className="font-mono text-xs text-muted-foreground">{token.key_prefix}…</p>
                        {token.user_name ? (
                          <p className="mt-1 text-xs text-muted-foreground">@{token.user_name}</p>
                        ) : null}
                      </td>
                      <td className="px-5 py-3 text-xs">
                        <p className={rpmCapped ? 'font-medium text-danger' : undefined}>
                          {effectiveText(token.effective_rpm, 'RPM')}
                        </p>
                        <p className={tpmCapped ? 'font-medium text-danger' : undefined}>
                          {effectiveText(token.effective_tpm, 'TPM')}
                        </p>
                      </td>
                      <td className="px-5 py-3 text-xs text-muted-foreground">
                        <p>{configuredText(token.rpm, 'RPM')}</p>
                        <p>{configuredText(token.tpm, 'TPM')}</p>
                      </td>
                      <td className="px-5 py-3">
                        <Badge tone={statusTone(token.status)}>{t(token.status === 'disabled' ? 'Disabled' : token.status === 'revoked' ? 'Revoked' : 'Active')}</Badge>
                      </td>
                      <td className="px-5 py-3">
                        <div className="flex justify-end gap-1">
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={token.status === 'revoked'}
                            onClick={() => openEdit(token)}
                            aria-label={t('Edit traffic limits')}
                          >
                            <Pencil className="size-4" aria-hidden="true" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => setDeleting(token)}
                            aria-label={t('Delete traffic rule')}
                          >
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
        open={editing !== null}
        title={t('Edit traffic limits')}
        description={editing ? t('Limits apply to every request made with {{name}}.', { name: editing.name }) : undefined}
        onClose={() => setEditing(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setEditing(null)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} disabled={!editing} onClick={submitEdit}>
              {t('Save changes')}
            </Button>
          </>
        }
      >
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('Rate limit (RPM)')} htmlFor="traffic-rpm" hint={inheritHint}>
            <Input id="traffic-rpm" type="number" min={0} max={1000000} value={rpm} onChange={(event) => setRpm(event.target.value)} />
          </Field>
          <Field label={t('Token limit (TPM)')} htmlFor="traffic-tpm" hint={inheritHint}>
            <Input id="traffic-tpm" type="number" min={0} max={1000000000} value={tpm} onChange={(event) => setTpm(event.target.value)} />
          </Field>
        </div>
        {formError ? <p className="mt-3 text-sm text-danger">{formError}</p> : null}
        <p className="mt-3 text-xs text-muted-foreground">
          {t('The effective limit is the smaller of this key value and the limit inherited from the level above.')}
        </p>
      </Modal>

      <Modal
        open={createOpen}
        title={t('New traffic rule')}
        description={t('Pick an API key and set its request and token limits.')}
        onClose={() => setCreateOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>{t('Cancel')}</Button>
            <Button loading={create.isPending} onClick={submitCreate}>
              {t('Create')}
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <Field label={t('API key')} htmlFor="traffic-new-token">
            <Select id="traffic-new-token" value={newTokenID} onChange={(event) => setNewTokenID(event.target.value)}>
              {available.map((token) => (
                <option key={token.id} value={String(token.id)}>
                  {token.name} · {token.key_prefix}…
                </option>
              ))}
            </Select>
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Rate limit (RPM)')} htmlFor="traffic-new-rpm" hint={inheritHint}>
              <Input id="traffic-new-rpm" type="number" min={0} max={1000000} value={newRpm} onChange={(event) => setNewRpm(event.target.value)} />
            </Field>
            <Field label={t('Token limit (TPM)')} htmlFor="traffic-new-tpm" hint={inheritHint}>
              <Input id="traffic-new-tpm" type="number" min={0} max={1000000000} value={newTpm} onChange={(event) => setNewTpm(event.target.value)} />
            </Field>
          </div>
        </div>
        {formError ? <p className="mt-3 text-sm text-danger">{formError}</p> : null}
      </Modal>

      <ConfirmDialog
        open={deleting !== null}
        title={t('Delete traffic rule')}
        description={deleting ? t('Delete the traffic rule for {{name}}? The key keeps working and inherits the limit from the level above.', { name: deleting.name }) : undefined}
        confirmLabel={t('Delete')}
        destructive
        pending={remove.isPending}
        onClose={() => setDeleting(null)}
        onConfirm={() => { if (deleting) remove.mutate(deleting) }}
      />
    </div>
  )
}
