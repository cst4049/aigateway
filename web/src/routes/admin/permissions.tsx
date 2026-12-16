import { useEffect, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Lock, Save, ShieldCheck } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { notifyError, notifySuccess } from '@/lib/notify'
import { adminMenuSections, orgMenuSections, personalMenuSections } from '@/lib/menus'
import { Badge, Button, Card, CardBody, CardHeader, PageHeader, Spinner } from '@/components/ui'

type EditableRole = 'normal' | 'org_admin' | 'ops_admin'
type PermissionDraft = Record<EditableRole, string[]>

interface MenuPermissionMatrix {
  roles: Record<string, string[]>
}

const emptyDraft: PermissionDraft = { normal: [], org_admin: [], ops_admin: [] }

function toDraft(roles: Record<string, string[]> | undefined): PermissionDraft {
  return {
    normal: roles?.normal ?? [],
    org_admin: roles?.org_admin ?? [],
    ops_admin: roles?.ops_admin ?? [],
  }
}

type PermissionsTab = 'console' | 'organization' | 'personal'

const permissionTabs: { id: PermissionsTab; label: string }[] = [
  { id: 'console', label: 'Console menus' },
  { id: 'organization', label: 'Organization workspace menus' },
  { id: 'personal', label: 'Personal workspace menus' },
]

export function AdminPermissionsPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [tab, setTab] = useState<PermissionsTab>('console')
  const [draft, setDraft] = useState<PermissionDraft>(emptyDraft)
  const [dirty, setDirty] = useState(false)

  const permissions = useQuery({
    queryKey: queryKeys.menuPermissions,
    queryFn: () => api<MenuPermissionMatrix>('/admin/permissions'),
    staleTime: 30_000,
  })

  useEffect(() => {
    if (!permissions.data) return
    setDraft(toDraft(permissions.data.roles))
    setDirty(false)
  }, [permissions.data])

  function toggle(role: EditableRole, menu: string) {
    setDraft((current) => {
      const keys = current[role]
      return {
        ...current,
        [role]: keys.includes(menu) ? keys.filter((key) => key !== menu) : [...keys, menu],
      }
    })
    setDirty(true)
  }

  const save = useMutation({
    mutationFn: () =>
      api<MenuPermissionMatrix>('/admin/permissions', {
        method: 'PATCH',
        body: { roles: draft },
      }),
    onSuccess: (result) => {
      queryClient.setQueryData(queryKeys.menuPermissions, result)
      setDraft(toDraft(result.roles))
      setDirty(false)
      // Refresh the session so the sidebar immediately reflects an edit to the
      // signed-in administrator's own role.
      void queryClient.invalidateQueries({ queryKey: queryKeys.session })
      notifySuccess(t('Menu permissions saved'))
    },
    onError: (error) => notifyError(error),
  })

  if (permissions.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (permissions.isError || !permissions.data) {
    return <PageHeader title={t('Permission management')} description={t('Could not load the menu permissions.')} />
  }

  return (
    <div>
      <PageHeader
        title={t('Permission management')}
        description={t('Choose which menus each role can open. Changes apply the next time affected users load the console.')}
        actions={
          <Button type="button" onClick={() => save.mutate()} loading={save.isPending} disabled={!dirty}>
            <Save className="size-4" aria-hidden="true" />
            {t('Save changes')}
          </Button>
        }
      />

      <div className="mb-6 flex gap-1 overflow-x-auto border-b" role="tablist" aria-label={t('Permission management')}>
        {permissionTabs.map((item) => (
          <button
            key={item.id}
            id={`permissions-tab-${item.id}`}
            type="button"
            role="tab"
            aria-selected={tab === item.id}
            aria-controls={`permissions-panel-${item.id}`}
            onClick={() => setTab(item.id)}
            className={`-mb-px whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors ${
              tab === item.id ? 'border-primary font-medium text-primary' : 'border-transparent text-muted-foreground hover:text-foreground'
            }`}
          >
            {t(item.label)}
          </button>
        ))}
      </div>

      <div role="tabpanel" id={`permissions-panel-${tab}`} aria-labelledby={`permissions-tab-${tab}`}>
        {tab === 'console' ? (
          <Card>
            <CardHeader
              title={t('Console menus')}
              description={t('Menus available in the platform console.')}
              actions={<Badge tone="accent" className="gap-1"><ShieldCheck className="size-3.5" aria-hidden="true" />{t('Admin console')}</Badge>}
            />
            <CardBody className="overflow-x-auto">
              <table className="w-full min-w-[520px] text-sm">
                <thead>
                  <tr className="border-b text-xs uppercase tracking-wide text-muted-foreground">
                    <th scope="col" className="px-3 py-2 text-left font-medium">{t('Menu')}</th>
                    <th scope="col" className="w-28 px-3 py-2 text-center font-medium">{t('Operations admin')}</th>
                    <th scope="col" className="w-28 px-3 py-2 text-center font-medium">
                      <span className="inline-flex items-center gap-1"><Lock className="size-3" aria-hidden="true" />{t('Administrator')}</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {adminMenuSections.map((section) => (
                    <SectionRows
                      key={section.title}
                      title={t(section.title)}
                      columns={3}
                      items={section.items.map((item) => ({ key: item.key, label: t(item.label) }))}
                    >
                      {(item) => (
                        <>
                          <Cell>
                            <Checkbox
                              checked={draft.ops_admin.includes(item.key)}
                              onChange={() => toggle('ops_admin', item.key)}
                              label={t('{{role}} can open {{menu}}', { role: t('Operations admin'), menu: item.label })}
                            />
                          </Cell>
                          <Cell>
                            <Checkbox checked disabled label={t('The administrator always has access to {{menu}}', { menu: item.label })} />
                          </Cell>
                        </>
                      )}
                    </SectionRows>
                  ))}
                </tbody>
              </table>
            </CardBody>
          </Card>
        ) : null}

        {tab === 'organization' ? (
          <Card>
            <CardHeader
              title={t('Organization workspace menus')}
              description={t('Menus available to organization owners and admins.')}
            />
            <CardBody className="overflow-x-auto">
              <table className="w-full min-w-[360px] text-sm">
                <thead>
                  <tr className="border-b text-xs uppercase tracking-wide text-muted-foreground">
                    <th scope="col" className="px-3 py-2 text-left font-medium">{t('Menu')}</th>
                    <th scope="col" className="w-56 px-3 py-2 text-center font-medium">{t('Organization administrator')}</th>
                  </tr>
                </thead>
                <tbody>
                  {orgMenuSections.map((section) => (
                    <SectionRows
                      key={section.title}
                      title={t(section.title)}
                      columns={2}
                      items={section.items.map((item) => ({ key: item.key, label: t(item.label) }))}
                    >
                      {(item) => (
                        <Cell>
                          <Checkbox
                            checked={draft.org_admin.includes(item.key)}
                            onChange={() => toggle('org_admin', item.key)}
                            label={t('{{role}} can open {{menu}}', { role: t('Organization administrator'), menu: item.label })}
                          />
                        </Cell>
                      )}
                    </SectionRows>
                  ))}
                </tbody>
              </table>
            </CardBody>
          </Card>
        ) : null}

        {tab === 'personal' ? (
          <Card>
            <CardHeader
              title={t('Personal workspace menus')}
              description={t('Menus available to regular accounts and organization members.')}
            />
            <CardBody className="overflow-x-auto">
              <table className="w-full min-w-[360px] text-sm">
                <thead>
                  <tr className="border-b text-xs uppercase tracking-wide text-muted-foreground">
                    <th scope="col" className="px-3 py-2 text-left font-medium">{t('Menu')}</th>
                    <th scope="col" className="w-24 px-3 py-2 text-center font-medium">{t('Normal user')}</th>
                  </tr>
                </thead>
                <tbody>
                  {personalMenuSections.map((section) => (
                    <SectionRows
                      key={section.title}
                      title={t(section.title)}
                      columns={2}
                      items={section.items.map((item) => ({ key: item.key, label: t(item.label) }))}
                    >
                      {(item) => (
                        <Cell>
                          <Checkbox
                            checked={draft.normal.includes(item.key)}
                            onChange={() => toggle('normal', item.key)}
                            label={t('{{role}} can open {{menu}}', { role: t('Normal user'), menu: item.label })}
                          />
                        </Cell>
                      )}
                    </SectionRows>
                  ))}
                </tbody>
              </table>
            </CardBody>
          </Card>
        ) : null}
      </div>

      <div className="mt-6">
        <p className="flex items-start gap-2 text-xs text-muted-foreground">
          <Lock className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
          {t('The platform administrator always has access to every menu and cannot be limited.')}
        </p>
      </div>
    </div>
  )
}

function SectionRows(props: {
  title: string
  columns?: number
  items: { key: string; label: string }[]
  children: (item: { key: string; label: string }) => ReactNode
}) {
  return (
    <>
      <tr>
        <td colSpan={props.columns ?? 4} className="bg-muted/40 px-3 py-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
          {props.title}
        </td>
      </tr>
      {props.items.map((item) => (
        <tr key={item.key} className="border-b last:border-0">
          <th scope="row" className="px-3 py-2 text-left font-normal">{item.label}</th>
          {props.children(item)}
        </tr>
      ))}
    </>
  )
}

function Cell(props: { children: ReactNode }) {
  return <td className="px-3 py-2 text-center">{props.children}</td>
}

function Checkbox(props: { checked: boolean; disabled?: boolean; onChange?: () => void; label: string }) {
  return (
    <input
      type="checkbox"
      className="size-4 cursor-pointer accent-primary disabled:cursor-not-allowed disabled:opacity-50"
      checked={props.checked}
      disabled={props.disabled}
      onChange={props.onChange}
      aria-label={props.label}
      title={props.label}
    />
  )
}
