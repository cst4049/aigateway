import type { Announcement, AnnouncementDismissRule } from './types'

// Dismissals are stored per user and per notice so two accounts in one browser
// never hide each other's notices. The rule configured on the notice decides
// how long a dismissal lasts:
// - never: the notice stays dismissed permanently.
// - daily: it reappears after the local calendar day ends.
const prefix = 'announcement-dismissed'

function keyFor(rule: AnnouncementDismissRule, userID: number, announcementID: number) {
  return `${prefix}:${rule}:${userID}:${announcementID}`
}

function today() {
  const date = new Date()
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

// Accessing window.localStorage itself can throw when a browser blocks site
// data, so the storage is resolved defensively.
function local(): Storage | undefined {
  try {
    return window.localStorage
  } catch {
    return undefined
  }
}

function read(storage: Storage | undefined, key: string) {
  try {
    return storage?.getItem(key) ?? null
  } catch {
    return null
  }
}

function write(storage: Storage | undefined, key: string, value: string) {
  try {
    storage?.setItem(key, value)
  } catch {
    // A browser that blocks storage still shows the notice; dismissal then
    // lasts for the current render only.
  }
}

export function isAnnouncementDismissed(userID: number, item: Announcement) {
  const key = keyFor(item.dismiss_rule, userID, item.id)
  return read(local(), key) === (item.dismiss_rule === 'daily' ? today() : '1')
}

export function dismissAnnouncement(userID: number, item: Announcement) {
  const key = keyFor(item.dismiss_rule, userID, item.id)
  write(local(), key, item.dismiss_rule === 'daily' ? today() : '1')
}
