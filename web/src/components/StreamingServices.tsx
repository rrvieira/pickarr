import { MonitorPlay, RotateCw } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import type { Streaming } from '../api'
import { formatWhen, regionName } from '../format'

interface Props {
  /** Unknown for titles recommended before streaming services were kept. */
  streaming?: Streaming
  /** Looks the services up again, when offered. */
  onRefresh?: () => Promise<void>
}

/** Where a title can be streamed. The data comes from JustWatch, which must
 *  be credited wherever it is shown. */
export function StreamingServices({ streaming, onRefresh }: Props) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const refresh = async () => {
    if (!onRefresh) return
    setBusy(true)
    setError(null)
    try {
      await onRefresh()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const refreshButton = onRefresh && (
    <button
      type="button"
      className="icon-btn small"
      disabled={busy}
      onClick={refresh}
      aria-label="Look up the streaming services again"
      title="Look up the streaming services again"
    >
      <RotateCw size={14} className={busy ? 'spin' : undefined} />
    </button>
  )

  let line: ReactNode
  let muted = true
  if (!streaming) {
    line = (
      <>
        <MonitorPlay size={14} aria-hidden /> <span>Streaming services unknown</span> {refreshButton}
      </>
    )
  } else {
    const country = regionName(streaming.region)
    const checked = streaming.checkedAt && <span className="muted">· checked {formatWhen(streaming.checkedAt)}</span>
    if (streaming.services.length === 0) {
      line = (
        <>
          <MonitorPlay size={14} aria-hidden /> <span>Not streaming in {country}</span> {checked} {refreshButton}
        </>
      )
    } else {
      muted = false
      line = (
        <>
          <MonitorPlay size={14} aria-hidden className="muted" />
          <span className="muted">Streaming in {country} on</span>
          {streaming.services.map((s) => (
            <span key={s.name} className={`service${s.logoUrl ? '' : ' no-logo'}`}>
              {s.logoUrl && <img src={s.logoUrl} alt="" loading="lazy" referrerPolicy="no-referrer" />}
              {s.name}
            </span>
          ))}
          {streaming.link && (
            <a className="via" href={streaming.link} target="_blank" rel="noreferrer">
              via JustWatch
            </a>
          )}
          {checked}
          {refreshButton}
        </>
      )
    }
  }

  return (
    <div className="streaming">
      <ScrollLine className={muted ? 'muted' : undefined}>{line}</ScrollLine>
      {error && (
        <p className="card-error" role="alert">
          {error}
        </p>
      )}
    </div>
  )
}

/** A line that scrolls sideways instead of wrapping, its edges faded where
 *  there is more to scroll to. */
function ScrollLine({ className, children }: { className?: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const [fade, setFade] = useState({ start: false, end: false })

  useEffect(() => {
    const el = ref.current
    if (!el) return
    const update = () => {
      // A pixel of slack, as scroll positions can be fractional.
      const start = el.scrollLeft > 1
      const end = el.scrollLeft + el.clientWidth < el.scrollWidth - 1
      setFade((f) => (f.start === start && f.end === end ? f : { start, end }))
    }
    update()
    const resize = new ResizeObserver(update)
    resize.observe(el)
    el.addEventListener('scroll', update, { passive: true })
    return () => {
      resize.disconnect()
      el.removeEventListener('scroll', update)
    }
  }, [children])

  const classes = ['streaming-line', className, fade.start && 'fade-start', fade.end && 'fade-end'].filter(Boolean)
  return (
    <div ref={ref} className={classes.join(' ')}>
      {children}
    </div>
  )
}
