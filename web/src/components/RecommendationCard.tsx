import { Ban, Clock, Download, ExternalLink, Repeat, Star, TrendingUp } from 'lucide-react'
import { useState } from 'react'
import type { Recommendation } from '../api'
import { formatDate, formatRating, formatVotes, KINDS, languageName } from '../format'
import { Poster } from './Poster'
import { StreamingServices } from './StreamingServices'

export type Decision = 'add' | 'delay' | 'dismiss'

interface Props {
  rec: Recommendation
  /** The decisions offered. */
  decisions: Decision[]
  /** Shown above the actions. */
  note?: string
  onDecide: (rec: Recommendation, decision: Decision) => Promise<void>
  /** Looks up again where rec can be streamed. */
  onRefreshStreaming: (rec: Recommendation) => Promise<void>
}

const CAST_SHOWN = 4

/** A recommendation awaiting a decision, or delayed, with what it takes to
 *  decide. */
export function RecommendationCard({ rec, decisions, note, onDecide, onRefreshStreaming }: Props) {
  const [busy, setBusy] = useState<Decision | null>(null)
  const [error, setError] = useState<string | null>(null)
  const kind = KINDS[rec.kind]

  const decide = async (decision: Decision) => {
    setBusy(decision)
    setError(null)
    try {
      await onDecide(rec, decision)
    } catch (err) {
      setError((err as Error).message)
      setBusy(null)
    }
  }

  const details = [languageName(rec.language), rec.genres.join(', ')].filter(Boolean)

  return (
    <article className="card">
      <a href={rec.imdbUrl} target="_blank" rel="noreferrer" className="card-poster" tabIndex={-1} aria-hidden>
        <Poster rec={rec} className="poster" />
      </a>
      <div className="card-body">
        <h2 className="card-title">
          <a href={rec.imdbUrl} target="_blank" rel="noreferrer">
            {rec.title}
          </a>{' '}
          {rec.year > 0 && <span className="year">({rec.year})</span>}
        </h2>

        {rec.from && (
          <p className="by">
            by <strong>{rec.from}</strong>
          </p>
        )}

        {details.length > 0 && <p className="details">{details.join(' · ')}</p>}

        <p className="stats">
          <span title={`${rec.votes.toLocaleString('en')} votes`}>
            <Star size={14} aria-hidden className="star" /> <strong>{formatRating(rec.rating)}</strong>{' '}
            <span className="muted">({formatVotes(rec.votes)} votes)</span>
          </span>
          {rec.rank > 0 ? (
            <span title="Position in the IMDb popularity chart">
              <TrendingUp size={14} aria-hidden /> #{rec.rank}
            </span>
          ) : (
            <span className="muted" title="It came back on its votes, out of the IMDb popularity chart">
              Out of the chart
            </span>
          )}
        </p>

        <StreamingServices streaming={rec.streaming} onRefresh={() => onRefreshStreaming(rec)} />

        {rec.previous && (
          <p className="again">
            <Repeat size={14} aria-hidden /> Back with more votes: it was {formatRating(rec.previous.rating)} with{' '}
            {formatVotes(rec.previous.votes)} votes on {formatDate(rec.previous.recommendedAt)}.
          </p>
        )}

        {rec.overview && <p className="overview">{rec.overview}</p>}

        {rec.cast.length > 0 && (
          <p className="cast">
            <span className="muted">With</span> {rec.cast.slice(0, CAST_SHOWN).join(', ')}
          </p>
        )}

        {note && <p className="note">{note}</p>}

        <footer className="card-actions">
          {decisions.includes('add') && (
            <button type="button" className="btn primary" disabled={busy !== null} onClick={() => decide('add')}>
              <Download size={16} aria-hidden /> {busy === 'add' ? 'Adding…' : `Add to ${kind.library}`}
            </button>
          )}
          {decisions.includes('delay') && (
            <button
              type="button"
              className="btn"
              disabled={busy !== null}
              onClick={() => decide('delay')}
              title="Recommend it again once it has more votes"
            >
              <Clock size={16} aria-hidden /> Later
            </button>
          )}
          {decisions.includes('dismiss') && (
            <button type="button" className="btn" disabled={busy !== null} onClick={() => decide('dismiss')}>
              <Ban size={16} aria-hidden /> Not interested
            </button>
          )}
          <a className="btn link" href={rec.imdbUrl} target="_blank" rel="noreferrer">
            IMDb <ExternalLink size={14} aria-hidden />
          </a>
        </footer>
        {error && (
          <p className="card-error" role="alert">
            {error}
          </p>
        )}
      </div>
    </article>
  )
}
