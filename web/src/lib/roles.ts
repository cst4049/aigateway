import type { PlatformRole } from './types'

// Platform roles are enum members, not ranks: never compare them by order.
export function isStaffRole(role: PlatformRole): boolean {
  return role === 'admin' || role === 'ops_admin'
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
