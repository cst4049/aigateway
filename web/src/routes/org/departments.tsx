import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ChevronRight, FolderPlus, FolderTree, Pencil, Plus, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { Unit } from '@/lib/types'
import { Button, Card, EmptyState, Field, Input, Modal, Spinner } from '@/components/ui'
import { useOrg } from './layout'

interface UnitNode extends Unit {
  children: UnitNode[]
}

export function OrgDepartmentsPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const { org, canManage } = useOrg()
  const [createParent, setCreateParent] = useState<number | null | undefined>(undefined)
  const [renaming, setRenaming] = useState<Unit | null>(null)
  const [deleting, setDeleting] = useState<Unit | null>(null)
  const [name, setName] = useState('')
  const [nameError, setNameError] = useState<string | null>(null)

  const units = useQuery({
    queryKey: queryKeys.orgUnits(org.id),
    queryFn: () => api<Unit[]>(`/orgs/${org.id}/units`),
  })

  const tree = useMemo(() => buildTree(units.data ?? []), [units.data])

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: queryKeys.orgUnits(org.id) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.org(org.id) })
  }

  const create = useMutation({
    mutationFn: (input: { parentId: number; name: string }) =>
      api<Unit>(`/orgs/${org.id}/units`, { method: 'POST', body: { parent_id: input.parentId, name: input.name } }),
    onSuccess: () => {
      notifySuccess(t('Department created'))
      setCreateParent(undefined)
      setName('')
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const rename = useMutation({
    mutationFn: (input: { unitId: number; name: string }) =>
      api<Unit>(`/orgs/${org.id}/units/${input.unitId}`, { method: 'PATCH', body: { name: input.name } }),
    onSuccess: () => {
      notifySuccess(t('Department renamed'))
      setRenaming(null)
      setName('')
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const remove = useMutation({
    mutationFn: (unitId: number) => api<{ ok: boolean }>(`/orgs/${org.id}/units/${unitId}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Department deleted'))
      setDeleting(null)
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  function openCreate(parentId: number) {
    setCreateParent(parentId)
    setName('')
    setNameError(null)
  }

  function openRename(unit: Unit) {
    setRenaming(unit)
    setName(unit.name)
    setNameError(null)
  }

  function submitName(action: 'create' | 'rename') {
    const trimmed = name.trim()
    if (!trimmed) {
      setNameError(t('Enter a name'))
      return
    }
    if (trimmed.includes('/')) {
      setNameError(t('Department names cannot contain /'))
      return
    }
    if (action === 'create' && createParent !== undefined) {
      create.mutate({ parentId: createParent ?? 0, name: trimmed })
    } else if (action === 'rename' && renaming) {
      rename.mutate({ unitId: renaming.id, name: trimmed })
    }
  }

  return (
    <Card>
      <div className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-4">
        <div>
          <h2 className="text-base font-semibold">{t('Departments')}</h2>
          <p className="mt-1 text-sm text-muted-foreground">{t('Members are assigned to departments by organization admins.')}</p>
        </div>
        {canManage ? (
          <Button size="sm" onClick={() => openCreate(0)}>
            <Plus className="size-4" aria-hidden="true" />
            {t('Add department')}
          </Button>
        ) : null}
      </div>

      {units.isPending ? (
        <div className="flex justify-center py-12"><Spinner /></div>
      ) : tree.length === 0 ? (
        <EmptyState icon={<FolderTree className="size-6" />} title={t('No departments yet. Create departments to reflect your team structure.')} />
      ) : (
        <ul className="divide-y">
          {tree.map((node) => (
            <UnitRow
              key={node.id}
              node={node}
              depth={0}
              canManage={canManage}
              onCreate={openCreate}
              onRename={openRename}
              onDelete={setDeleting}
            />
          ))}
        </ul>
      )}

      <Modal
        open={createParent !== undefined}
        title={t('Add department')}
        description={createParent ? t('Create child department') : t('Top level')}
        onClose={() => setCreateParent(undefined)}
        footer={
          <>
            <Button variant="outline" onClick={() => setCreateParent(undefined)}>{t('Cancel')}</Button>
            <Button loading={create.isPending} onClick={() => submitName('create')}>{t('Create')}</Button>
          </>
        }
      >
        {createParent ? (
          <p className="mb-3 rounded-lg bg-muted px-3 py-2 text-xs text-muted-foreground">
            {t('Parent department')}: {findPath(units.data ?? [], createParent)}
          </p>
        ) : null}
        <Field label={t('Department name')} htmlFor="unit-name" error={nameError ?? undefined}>
          <Input id="unit-name" value={name} autoFocus onChange={(event) => setName(event.target.value)} />
        </Field>
      </Modal>

      <Modal
        open={Boolean(renaming)}
        title={t('Rename department')}
        onClose={() => setRenaming(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setRenaming(null)}>{t('Cancel')}</Button>
            <Button loading={rename.isPending} onClick={() => submitName('rename')}>{t('Save')}</Button>
          </>
        }
      >
        <Field label={t('Department name')} htmlFor="unit-rename" error={nameError ?? undefined}>
          <Input id="unit-rename" value={name} autoFocus onChange={(event) => setName(event.target.value)} />
        </Field>
      </Modal>

      <Modal
        open={Boolean(deleting)}
        title={t('Delete department')}
        description={deleting?.path}
        onClose={() => setDeleting(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setDeleting(null)}>{t('Cancel')}</Button>
            <Button variant="danger" loading={remove.isPending} onClick={() => deleting && remove.mutate(deleting.id)}>{t('Delete')}</Button>
          </>
        }
      >
        <p className="text-sm text-muted-foreground">{t('Members will be moved to the parent department.')}</p>
      </Modal>
    </Card>
  )
}

function UnitRow(props: {
  node: UnitNode
  depth: number
  canManage: boolean
  onCreate: (parentId: number) => void
  onRename: (unit: Unit) => void
  onDelete: (unit: Unit) => void
}) {
  const { t } = useTranslation()
  return (
    <li>
      <div className="flex flex-wrap items-center gap-2 px-5 py-3 hover:bg-muted/40" style={{ paddingLeft: `${20 + props.depth * 24}px` }}>
        {props.depth > 0 ? <ChevronRight className="size-3.5 text-muted-foreground" aria-hidden="true" /> : <FolderTree className="size-4 text-muted-foreground" aria-hidden="true" />}
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm font-medium">{props.node.name}</p>
          <p className="text-xs text-muted-foreground">
            {props.node.code ? <span className="mr-2 font-mono">{props.node.code}</span> : null}
            {props.node.path}
          </p>
        </div>
        {props.canManage ? (
          <div className="flex items-center gap-1">
            <Button variant="ghost" size="sm" onClick={() => props.onCreate(props.node.id)}>
              <FolderPlus className="size-4" aria-hidden="true" />
              <span className="hidden sm:inline">{t('Create child department')}</span>
            </Button>
            <Button variant="ghost" size="sm" onClick={() => props.onRename(props.node)} aria-label={t('Rename department')}>
              <Pencil className="size-4" aria-hidden="true" />
            </Button>
            <Button variant="ghost" size="sm" onClick={() => props.onDelete(props.node)} aria-label={t('Delete department')}>
              <Trash2 className="size-4 text-danger" aria-hidden="true" />
            </Button>
          </div>
        ) : null}
      </div>
      {props.node.children.length > 0 ? (
        <ul>
          {props.node.children.map((child) => (
            <UnitRow
              key={child.id}
              node={child}
              depth={props.depth + 1}
              canManage={props.canManage}
              onCreate={props.onCreate}
              onRename={props.onRename}
              onDelete={props.onDelete}
            />
          ))}
        </ul>
      ) : null}
    </li>
  )
}

function buildTree(units: Unit[]): UnitNode[] {
  const nodes = new Map<number, UnitNode>()
  for (const unit of units) nodes.set(unit.id, { ...unit, children: [] })
  const roots: UnitNode[] = []
  for (const node of nodes.values()) {
    const parent = node.parent_id ? nodes.get(node.parent_id) : undefined
    if (parent) parent.children.push(node)
    else roots.push(node)
  }
  return roots
}

function findPath(units: Unit[], id: number) {
  return units.find((unit) => unit.id === id)?.path ?? ''
}
