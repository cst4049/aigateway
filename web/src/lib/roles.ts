import type { OrgRole, PlatformRole } from './types'

// Platform roles are enum members, not ranks: never compare them by order.
export function isStaffRole(role: PlatformRole): boolean {
  return role === 'admin' || role === 'ops_admin'
}

// Organization managers own the whole organization. A department
// administrator only reads its own department and is intentionally excluded.
export function isOrgManagerRole(role: OrgRole | string): boolean {
  return role === 'owner' || role === 'admin'
}

// Mirrors model.OrgRoleRank on the server.
export function orgRoleRank(role: OrgRole | string): number {
  switch (role) {
    case 'owner':
      return 4
    case 'admin':
      return 3
    case 'unit_admin':
      return 2
    case 'member':
      return 1
    default:
      return 0
  }
}

export function orgRoleLabel(role: OrgRole | string): string {
  switch (role) {
    case 'owner':
      return 'Owner'
    case 'admin':
      return 'Admin'
    case 'unit_admin':
      return 'Department administrator'
    case 'member':
      return 'Member'
    default:
      return role
  }
}

export function platformRoleLabel(role: PlatformRole): string {
  switch (role) {
    case 'admin':
      return 'Administrator'
    case 'ops_admin':
      return 'Operations admin'
    default:
      return 'Normal user'
  }
}

export function platformRoleTone(role: PlatformRole): 'accent' | 'warning' | 'neutral' {
  switch (role) {
    case 'admin':
      return 'accent'
    case 'ops_admin':
      return 'warning'
    default:
      return 'neutral'
  }
}

// Mirrors model.User.CanManageUser on the server: the administrator manages any
// other account, while an operations administrator manages normal users only.
export function canManageUser(actor: PlatformRole, target: PlatformRole, isSelf: boolean): boolean {
  if (isSelf) return false
  if (actor === 'admin') return true
  return actor === 'ops_admin' && target === 'normal'
}
