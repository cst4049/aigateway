import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ClipboardList, Search } from 'lucide-react'
import { apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import type { UsageEntry } from '@/lib/types'
import { Button, Card, CardHeader, EmptyState, Input, PageHeader, Pagination, Spinner } from '@/components/ui'
import { UsageTable } from '@/components/llm/usage-table'
import { useOrg } from './layout'

const PAGE_SIZE = 20

// OrgMemberUsagePage is the caller's own call log in this organization. It is
// isolated from the manager view even when the caller manages the organization.
export function OrgMemberUsagePage() {
  const { t } = useTranslation()
  const { org } = useOrg()
  const [model, setModel] = useState('')
  const [appliedModel, setAppliedModel] = useState('')
  const [page, setPage] = useState(1)

  const usage = useQuery({
    queryKey: queryKeys.orgMemberUsage(org.id, appliedModel, page),
    queryFn: () => apiList<UsageEntry>(`/orgs/${org.id}/me/usage${buildQuery({ model: appliedModel, page, page_size: PAGE_SIZE })}`),
  })

  return (
    <div>
      <PageHeader
        title={t('Call log')}
        description={t('Your own requests billed to this organization. Other members’ calls are not shown here.')}
      />

      <Card>
        <CardHeader
          title={t('Usage history')}
          description={t('What each request cost, which model served it and who paid for it.')}
          actions={
            <form
              className="flex items-center gap-2"
              onSubmit={(event) => {
                event.preventDefault()
                setAppliedModel(model.trim())
                setPage(1)
              }}
            >
              <div className="relative">
                <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
                <Input
                  className="w-56 pl-9"
                  value={model}
                  onChange={(event) => setModel(event.target.value)}
                  placeholder={t('Filter by model name')}
                  aria-label={t('Filter by model name')}
                />
              </div>
              <Button type="submit" variant="outline" size="sm">{t('Search')}</Button>
            </form>
          }
        />
        {usage.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (usage.data?.data.length ?? 0) === 0 ? (
          <EmptyState
            icon={<ClipboardList className="size-6" />}
            title={t('No usage yet')}
            description={t('Usage appears here after you send your first request in this organization.')}
          />
        ) : (
          <UsageTable entries={usage.data?.data ?? []} showDepartment />
        )}
        <Pagination page={page} pageSize={PAGE_SIZE} total={usage.data?.meta.total ?? 0} onPage={setPage} />
      </Card>
    </div>
  )
}
