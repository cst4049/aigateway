import type { Announcement, AnnouncementDismissRule } from './types'

export type AnnouncementState = 'pending' | 'published' | 'hidden'

export const announcementDismissRuleLabelKey: Record<AnnouncementDismissRule, string> = {
  never: 'Never show again',
  daily: 'Hide for the rest of the day',
}

// announcementState derives the visible state. A pending notice whose scheduled
// publish time has arrived counts as published, so scheduled publishing needs
// no background job. Hiding is manual and wins over a due publish time.
export function announcementState(item: Announcement, now = Date.now()): AnnouncementState {
  const status: string = item.status
  if (status === 'hidden' || status === 'disabled') {
    return 'hidden'
  }
  if (status === 'pending') {
    return item.published_at && new Date(item.published_at).getTime() <= now ? 'published' : 'pending'
  }
  return 'published'
}

// isAnnouncementPinned reports whether the notice belongs in the ticker. Only a
// published notice is shown there, even if the pin was set while it was pending
// or hidden.
export function isAnnouncementPinned(item: Announcement, now = Date.now()) {
  return item.pinned && announcementState(item, now) === 'published'
}
