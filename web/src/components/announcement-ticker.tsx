import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Megaphone, X } from 'lucide-react'
import { api } from '@/lib/api'
import { dismissAnnouncement, isAnnouncementDismissed } from '@/lib/announcement-dismiss'
import { isAnnouncementPinned } from '@/lib/announcements'
import type { Announcement } from '@/lib/types'

// AnnouncementTicker scrolls pinned notices above the top bar. Expired notices
// are already filtered by the API, and dismissed notices follow the rule saved
// on the notice.
export function AnnouncementTicker(props: { userID: number }) {
  const { t } = useTranslation()
  // Dismissals live in browser storage, so a revision counter re-reads them
  // after the user dismisses a pinned notice.
  const [, setRevision] = useState(0)
  const announcements = useQuery({
    queryKey: ['announcements'],
    queryFn: () => api<Announcement[]>('/announcements'),
    staleTime: 60_000,
  })
  const pinned = (announcements.data ?? []).filter(
    (item) => isAnnouncementPinned(item) && !isAnnouncementDismissed(props.userID, item),
  )
  if (pinned.length === 0) {
    return null
  }

  const dismiss = (item: Announcement) => {
    dismissAnnouncement(props.userID, item)
    setRevision((current) => current + 1)
  }

  const copy = (copyKey: string, hidden: boolean) => (
    <div
      key={copyKey}
      aria-hidden={hidden || undefined}
      className="flex min-w-[100vw] shrink-0 items-center gap-10 pr-10"
    >
      {pinned.map((item) => (
        <span key={`${copyKey}-${item.id}`} className="inline-flex min-w-0 items-center gap-2">
          <Link
            to="/system-announcements"
            title={item.title}
            tabIndex={hidden ? -1 : undefined}
            className="inline-flex min-w-0 items-center gap-2 text-xs"
          >
            <Megaphone className="size-3.5 shrink-0 text-primary" aria-hidden="true" />
            <span className="shrink-0 font-medium text-foreground">{item.title}</span>
            <span className="max-w-[70ch] truncate text-muted-foreground">{item.body.split('\n')[0]}</span>
          </Link>
          <button
            type="button"
            aria-label={t('Dismiss')}
            title={t('Dismiss')}
            tabIndex={hidden ? -1 : undefined}
            className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
            onClick={() => dismiss(item)}
          >
            <X className="size-3" aria-hidden="true" />
          </button>
        </span>
      ))}
    </div>
  )

  return (
    <div
      role="status"
      aria-label={t('Pinned announcements')}
      className="announcement-ticker relative flex h-9 items-center overflow-hidden border-b bg-muted/50 text-foreground"
    >
      <div className="announcement-marquee flex shrink-0 items-center hover:[animation-play-state:paused] focus-within:[animation-play-state:paused]">
        {copy('first', false)}
        {copy('second', true)}
      </div>
    </div>
  )
}
