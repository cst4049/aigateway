import { useEffect, useRef } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CalendarClock, Megaphone } from 'lucide-react'
import { api } from '@/lib/api'
import { errorText } from '@/i18n'
import { formatDate } from '@/lib/format'
import type { Announcement, AnnouncementHistory } from '@/lib/types'
import { Card, EmptyState, PageHeader, Spinner } from '@/components/ui'
import { MarkdownText } from '@/components/markdown'

// SystemAnnouncementsPage is the read-only announcement center every account
// can open. The API returns only published notices; the page shows their date,
// title and content, newest first, and colors the title by message level.
export function SystemAnnouncementsPage(props: { embedded?: boolean }) {
  const { t, i18n } = useTranslation()
  const sentinel = useRef<HTMLDivElement>(null)
  const history = useInfiniteQuery({
    queryKey: ['announcements', 'history'],
    queryFn: ({ pageParam }) =>
      api<AnnouncementHistory>(`/announcements/history?page=${pageParam}&page_size=20`),
    initialPageParam: 1,
    getNextPageParam: (lastPage, _pages, lastPageParam) =>
      lastPage.has_more ? lastPageParam + 1 : undefined,
  })

  useEffect(() => {
    const node = sentinel.current
    if (!node || !history.hasNextPage || history.isFetchingNextPage) return
    const observer = new IntersectionObserver((entries) => {
      if (entries[0]?.isIntersecting) {
        void history.fetchNextPage()
      }
    }, { rootMargin: '240px' })
    observer.observe(node)
    return () => observer.disconnect()
  }, [history.hasNextPage, history.isFetchingNextPage, history.fetchNextPage])

  const items = history.data?.pages.flatMap((page) => page.items) ?? []
  const groups: { date: string; items: Announcement[] }[] = []
  for (const item of items) {
    const date = formatDate(item.published_at || item.created_at, i18n.language)
    const last = groups[groups.length - 1]
    if (last && last.date === date) {
      last.items.push(item)
    } else {
      groups.push({ date, items: [item] })
    }
  }

  return (
    <div>
      {props.embedded ? null : (
        <PageHeader
          title={t('System announcements')}
          description={t('Published platform notices, newest first. This page is read-only.')}
        />
      )}

      {history.isPending ? (
        <div className="flex justify-center py-20"><Spinner /></div>
      ) : history.isError ? (
        <Card>
          <EmptyState
            icon={<Megaphone className="size-6" />}
            title={t('Announcements are unavailable')}
            description={errorText(history.error)}
          />
        </Card>
      ) : items.length === 0 ? (
        <Card>
          <EmptyState
            icon={<Megaphone className="size-6" />}
            title={t('No announcements yet')}
            description={t('Platform announcements will appear here after the administrator publishes them.')}
          />
        </Card>
      ) : (
        <div className="space-y-8">
          {groups.map((group) => (
            <section key={group.date}>
              <div className="mb-3 flex items-center gap-2 text-xs font-semibold uppercase tracking-widest text-muted-foreground">
                <CalendarClock className="size-3.5" aria-hidden="true" />
                {group.date}
              </div>
              <div className="space-y-3">
                {group.items.map((item) => (
                  <AnnouncementEntry key={item.id} item={item} />
                ))}
              </div>
            </section>
          ))}
          <div ref={sentinel} className="flex justify-center py-4">
            {history.isFetchingNextPage ? (
              <Spinner />
            ) : history.hasNextPage ? (
              <span className="text-xs text-muted-foreground">{t('Scroll for older announcements')}</span>
            ) : (
              <span className="text-xs text-muted-foreground">{t('No more announcements')}</span>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

function AnnouncementEntry(props: { item: Announcement }) {
  const { item } = props
  const titleColor = item.level === 'critical'
    ? 'text-danger'
    : item.level === 'warning'
      ? 'text-warning'
      : ''
  return (
    <article className="rounded-xl border bg-card p-4 sm:p-5">
      <h2 className={`text-base font-semibold ${titleColor}`}>{item.title}</h2>
      <MarkdownText content={item.body} className="mt-2 text-foreground/90" />
    </article>
  )
}
