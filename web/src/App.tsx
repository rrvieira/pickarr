import {
  CircleCheck,
  Clock,
  History,
  Inbox,
  Popcorn,
  RotateCw,
  SettingsIcon,
  X,
  type LucideIcon,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import {
  addTitle,
  delayTitle,
  dismissTitle,
  fetchRecommendations,
  fetchStatus,
  refresh,
  updateStreaming,
  type Recommendation,
  type TrackerStatus,
} from './api'
import { CheckBar } from './components/CheckBar'
import { HistoryList } from './components/HistoryList'
import { KindSections } from './components/KindSections'
import { RecommendationCard, type Decision } from './components/RecommendationCard'
import { SettingsPage } from './components/SettingsPage'
import { formatDate, KINDS, plural } from './format'

type Tab = 'pending' | 'later' | 'history' | 'settings'

/** The browser URL is the tab shown; Telegram links to the pending one. */
const TABS: { tab: Tab; path: string; label: string; icon: LucideIcon }[] = [
  { tab: 'pending', path: '/', label: 'Pending', icon: Inbox },
  { tab: 'later', path: '/later', label: 'Later', icon: Clock },
  { tab: 'history', path: '/history', label: 'History', icon: History },
  { tab: 'settings', path: '/settings', label: 'Settings', icon: SettingsIcon },
]

function readTab(): Tab {
  const path = window.location.pathname.replace(/\/+$/, '') || '/'
  return TABS.find((t) => t.path === path)?.tab ?? 'pending'
}

interface Notice {
  text: string
  href?: string
  linkLabel?: string
  failed?: boolean
}

const NOTICE_MS = 8000

/** How often to look again while a scheduled check runs. */
const POLL_MS = 3000

/** Titles out of the chart, whose rank is 0, come after those in it. */
const chartOrder = (r: Recommendation) => r.rank || Number.MAX_SAFE_INTEGER

const byRecommended = (a: Recommendation, b: Recommendation) =>
  Date.parse(b.recommendedAt) - Date.parse(a.recommendedAt) || chartOrder(a) - chartOrder(b)

const byUpdated = (a: Recommendation, b: Recommendation) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt)

/** True for a click the app should handle itself, rather than letting the
 *  browser open the link in a new tab or window. */
const isPlainClick = (ev: MouseEvent) => ev.button === 0 && !ev.metaKey && !ev.ctrlKey && !ev.shiftKey && !ev.altKey

export default function App() {
  const [tab, setTab] = useState(readTab)
  const [recs, setRecs] = useState<Recommendation[] | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const [reloads, setReloads] = useState(0)
  // While a request is in flight, the previous result stays on show.
  const [loaded, setLoaded] = useState(-1)
  const loading = loaded !== reloads
  const [notice, setNotice] = useState<Notice | null>(null)
  const [status, setStatus] = useState<TrackerStatus | null>(null)
  const [refreshing, setRefreshing] = useState(false)
  const checking = refreshing || Boolean(status?.running)
  // Whether the settings shown have changes not saved yet.
  const settingsDirty = useRef(false)
  const onSettingsDirty = useCallback((dirty: boolean) => {
    settingsDirty.current = dirty
  }, [])

  const open = useCallback((next: Tab) => {
    if (next !== 'settings' && settingsDirty.current && !window.confirm('Discard the changes to the settings?')) return
    const path = TABS.find((t) => t.tab === next)!.path
    if (window.location.pathname !== path) history.pushState(null, '', path)
    setTab(next)
    window.scrollTo(0, 0)
  }, [])

  useEffect(() => {
    const onPopState = () => setTab(readTab())
    // Recommendations arrive while the page sits in a tab: catch up on return.
    const onVisible = () => {
      if (document.visibilityState === 'visible') setReloads((n) => n + 1)
    }
    window.addEventListener('popstate', onPopState)
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      window.removeEventListener('popstate', onPopState)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [])

  useEffect(() => {
    const ctrl = new AbortController()
    fetchStatus(ctrl.signal)
      .then(setStatus)
      .catch(() => {
        // The recommendations failing too says what went wrong.
      })
    fetchRecommendations(ctrl.signal)
      .then((data) => {
        setRecs(data)
        setError(null)
      })
      .catch((err: Error) => {
        if (!ctrl.signal.aborted) setError(err)
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoaded(reloads)
      })
    return () => ctrl.abort()
  }, [reloads])

  // While a scheduled check runs, look again until it ends, then reload what
  // it found.
  const scheduledRun = Boolean(status?.running) && !refreshing
  useEffect(() => {
    if (!scheduledRun) return
    const ctrl = new AbortController()
    const timer = setTimeout(() => {
      fetchStatus(ctrl.signal)
        .then((next) => {
          setStatus(next)
          if (!next.running) setReloads((n) => n + 1)
        })
        .catch(() => {})
    }, POLL_MS)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [scheduledRun, status])

  const check = async () => {
    setRefreshing(true)
    try {
      const next = await refresh()
      setStatus(next)
      const last = next.last
      if (last?.error) setNotice({ text: `The check failed: ${last.error}`, failed: true })
      else if (last?.new) setNotice({ text: `Found ${plural(last.new, 'new recommendation')}.` })
      else setNotice({ text: 'Nothing new.' })
    } catch (err) {
      setNotice({ text: `The check failed: ${(err as Error).message}`, failed: true })
    } finally {
      setRefreshing(false)
      setReloads((n) => n + 1)
    }
  }

  useEffect(() => {
    if (!notice) return
    const timer = setTimeout(() => setNotice(null), NOTICE_MS)
    return () => clearTimeout(timer)
  }, [notice])

  const pending = (recs ?? []).filter((r) => r.status === 'sent').sort(byRecommended)
  const later = (recs ?? []).filter((r) => r.status === 'delayed').sort(byUpdated)
  const all = [...(recs ?? [])].sort(byRecommended)
  const counts: Record<Tab, number> = { pending: pending.length, later: later.length, history: all.length, settings: 0 }
  const notSetUp = status?.configured === false

  useEffect(() => {
    document.title = pending.length > 0 ? `(${pending.length}) Pickarr` : 'Pickarr'
  }, [pending.length])

  const update = (imdbId: string, change: Partial<Recommendation>) =>
    setRecs((current) =>
      current?.map((r) => (r.imdbId === imdbId ? { ...r, ...change, updatedAt: new Date().toISOString() } : r)) ??
      null,
    )

  const decide = async (rec: Recommendation, decision: Decision) => {
    const { library } = KINDS[rec.kind]
    if (decision === 'add') {
      const { libraryUrl } = await addTitle(rec.imdbId)
      update(rec.imdbId, { status: 'added', libraryUrl })
      setNotice({ text: `Added “${rec.title}” to ${library}.`, href: libraryUrl, linkLabel: `Open in ${library}` })
    } else if (decision === 'delay') {
      await delayTitle(rec.imdbId)
      update(rec.imdbId, { status: 'delayed' })
      setNotice({ text: `“${rec.title}” will be recommended again once it has more votes.` })
    } else {
      await dismissTitle(rec.imdbId)
      update(rec.imdbId, { status: 'dismissed' })
      setNotice({ text: `“${rec.title}” won't be recommended again.` })
    }
  }

  const refreshStreaming = async (rec: Recommendation) => {
    const updated = await updateStreaming(rec.imdbId)
    setRecs((current) => current?.map((r) => (r.imdbId === rec.imdbId ? updated : r)) ?? null)
  }

  const settingsSaved = () => {
    setNotice({ text: 'Settings saved. They apply from the next check on.' })
    // The schedule may have changed, or the first check started.
    setReloads((n) => n + 1)
  }

  let content: ReactNode = null
  if (tab === 'settings') {
    content = <SettingsPage onSaved={settingsSaved} onDirtyChange={onSettingsDirty} />
  } else if (!recs && error) {
    content = (
      <State icon={<Inbox size={40} />} title="Couldn't load the recommendations">
        <p>{error.message}</p>
        <div className="state-actions">
          <button type="button" className="btn" onClick={() => setReloads((n) => n + 1)}>
            <RotateCw size={16} aria-hidden /> Retry
          </button>
        </div>
      </State>
    )
  } else if (recs && tab === 'pending') {
    content =
      pending.length === 0 && notSetUp ? (
        <State icon={<SettingsIcon size={40} />} title="Pickarr isn't set up yet">
          <p>It needs a few settings, such as how to reach Radarr and Sonarr, before it checks IMDb.</p>
          <div className="state-actions">
            <button type="button" className="btn primary" onClick={() => open('settings')}>
              Open the settings
            </button>
          </div>
        </State>
      ) : pending.length === 0 ? (
        <State icon={<CircleCheck size={40} />} title="All caught up">
          <p>New recommendations arrive with the next check of the IMDb charts.</p>
        </State>
      ) : (
        <KindSections
          recs={pending}
          render={(rec) => (
            <RecommendationCard
              key={rec.imdbId}
              rec={rec}
              decisions={['add', 'delay', 'dismiss']}
              onDecide={decide}
              onRefreshStreaming={refreshStreaming}
            />
          )}
        />
      )
  } else if (recs && tab === 'later') {
    content =
      later.length === 0 ? (
        <State icon={<Clock size={40} />} title="Nothing put off for later">
          <p>Titles you put off come back once they have more votes, and are listed here until then.</p>
        </State>
      ) : (
        <KindSections
          recs={later}
          render={(rec) => (
            <RecommendationCard
              key={rec.imdbId}
              rec={rec}
              decisions={['add', 'dismiss']}
              note={`Put off on ${formatDate(rec.updatedAt)}. It comes back once it has more votes.`}
              onDecide={decide}
              onRefreshStreaming={refreshStreaming}
            />
          )}
        />
      )
  } else if (recs && tab === 'history') {
    content =
      all.length === 0 ? (
        <State icon={<History size={40} />} title="No recommendations yet">
          <p>Every recommendation is listed here, along with the answer it got.</p>
        </State>
      ) : (
        <HistoryList recs={all} onAdd={(rec) => decide(rec, 'add')} />
      )
  }

  return (
    <div className="app">
      <header className="topbar">
        <a
          className="brand"
          href="/"
          onClick={(ev) => {
            if (isPlainClick(ev)) {
              ev.preventDefault()
              open('pending')
            }
          }}
        >
          <Popcorn size={22} aria-hidden />
          <span>Pickarr</span>
        </a>
        <nav className="tabs" aria-label="Recommendations">
          {TABS.map(({ tab: t, path, label, icon: Icon }) => (
            <a
              key={t}
              href={path}
              className="tab"
              aria-current={tab === t ? 'page' : undefined}
              // The label of the settings is hidden first on narrow screens.
              aria-label={t === 'settings' ? label : undefined}
              onClick={(ev) => {
                if (isPlainClick(ev)) {
                  ev.preventDefault()
                  open(t)
                }
              }}
            >
              <Icon size={16} aria-hidden />
              <span className={t === 'settings' ? 'tab-label secondary' : 'tab-label'}>{label}</span>
              {recs && counts[t] > 0 && <span className="count">{counts[t]}</span>}
            </a>
          ))}
        </nav>
      </header>

      <div className={`progress${loading || checking ? ' active' : ''}`} aria-hidden />

      <CheckBar
        status={status}
        checking={checking}
        onCheck={check}
        onSetUp={tab === 'settings' ? undefined : () => open('settings')}
      />

      {(notice || (recs && error && tab !== 'settings')) && (
        <div className={`notice${!notice || notice.failed ? ' error' : ''}`} role="status">
          <span>
            {notice ? notice.text : `Couldn't refresh: ${error?.message}`}{' '}
            {notice?.href && (
              <a href={notice.href} target="_blank" rel="noreferrer">
                {notice.linkLabel}
              </a>
            )}
          </span>
          {notice && (
            <button type="button" className="icon-btn" aria-label="Dismiss" onClick={() => setNotice(null)}>
              <X size={16} />
            </button>
          )}
        </div>
      )}

      <main>{content}</main>
    </div>
  )
}

function State({ icon, title, children }: { icon: ReactNode; title: string; children?: ReactNode }) {
  return (
    <div className="state">
      {icon}
      <h2>{title}</h2>
      {children}
    </div>
  )
}
