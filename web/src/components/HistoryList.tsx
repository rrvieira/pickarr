import { Download, ExternalLink, Repeat, Search } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import type { Kind, Recommendation, Status } from '../api'
import { formatDate, formatRating, formatVotes, KIND_ORDER, KINDS, languageName } from '../format'
import { Poster } from './Poster'

/** How each status reads as the answer given to a recommendation. */
const ANSWERS: Record<Status, string> = {
  sent: 'Awaiting answer',
  delayed: 'Later',
  added: 'Added',
  dismissed: 'Not interested',
  blocked: 'Blocked',
}

const FILTERS: { status: Status | null; label: string }[] = [
  { status: null, label: 'Any answer' },
  { status: 'added', label: 'Added' },
  { status: 'dismissed', label: 'Not interested' },
  { status: 'delayed', label: 'Later' },
  { status: 'sent', label: 'Awaiting answer' },
  { status: 'blocked', label: 'Blocked' },
]

/** Lowercased and without accents or punctuation, so that "amelie" finds
 *  "Amélie" and "dune part two" finds "Dune: Part Two". */
const fold = (text: string) =>
  text
    .normalize('NFD')
    .replace(/[^\p{L}\p{N}\s]/gu, '')
    .toLowerCase()

/** Whether the title has every word of the search, in any order. */
const matches = (rec: Recommendation, words: string[]) => {
  const title = fold(rec.title)
  return words.every((word) => title.includes(word))
}

interface Props {
  recs: Recommendation[]
  /** Adds a title that was turned down or blocked after all. */
  onAdd: (rec: Recommendation) => Promise<void>
}

/** Every recommendation, most recent first, with the answer it got. */
export function HistoryList({ recs, onAdd }: Props) {
  const [query, setQuery] = useState('')
  const [kind, setKind] = useState<Kind | null>(null)
  const [answer, setAnswer] = useState<Status | null>(null)
  const words = fold(query).split(/\s+/).filter(Boolean)
  const found = words.length > 0 ? recs.filter((r) => matches(r, words)) : recs
  const ofKind = kind ? found.filter((r) => r.kind === kind) : found
  const shown = answer ? ofKind.filter((r) => r.status === answer) : ofKind

  return (
    <>
      <div className="search">
        <Search size={16} aria-hidden />
        <input
          type="search"
          placeholder="Search titles"
          aria-label="Search titles"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
      </div>
      <div className="filters" role="group" aria-label="Filter by kind">
        <Chip active={kind === null} count={found.length} onClick={() => setKind(null)}>
          All titles
        </Chip>
        {KIND_ORDER.map((k) => {
          const count = found.filter((r) => r.kind === k).length
          // Like an answer below, a kind the search left out stays if picked.
          if (count === 0 && kind !== k) return null
          const { plural, icon: Icon } = KINDS[k]
          return (
            <Chip key={k} active={kind === k} count={count} onClick={() => setKind(k)}>
              <Icon size={14} aria-hidden /> {plural}
            </Chip>
          )
        })}
      </div>
      <div className="filters" role="group" aria-label="Filter by answer">
        {FILTERS.map(({ status, label }) => {
          const count = status ? ofKind.filter((r) => r.status === status).length : ofKind.length
          // An answer no title got is left out, unless it is the one picked.
          if (status && count === 0 && answer !== status) return null
          return (
            <Chip key={label} active={answer === status} count={count} onClick={() => setAnswer(status)}>
              {label}
            </Chip>
          )
        })}
      </div>
      {shown.length === 0 ? (
        <p className="empty-filter">No recommendation matches these filters.</p>
      ) : (
        <ul className="history">
          {shown.map((rec) => (
            <HistoryRow key={rec.imdbId} rec={rec} onAdd={onAdd} />
          ))}
        </ul>
      )}
    </>
  )
}

function Chip({ active, count, onClick, children }: { active: boolean; count: number; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" className={`chip${active ? ' active' : ''}`} aria-pressed={active} onClick={onClick}>
      {children} <span className="count">{count}</span>
    </button>
  )
}

function HistoryRow({ rec, onAdd }: { rec: Recommendation; onAdd: Props['onAdd'] }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const kind = KINDS[rec.kind]
  const KindIcon = kind.icon

  const add = async () => {
    setBusy(true)
    setError(null)
    try {
      await onAdd(rec)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  // The answer of a title awaiting one has no date; a blocked one says why.
  let answer = ANSWERS[rec.status]
  if (rec.status === 'blocked') answer += ` · ${languageName(rec.language)}`
  else if (rec.status !== 'sent') answer += ` · ${formatDate(rec.updatedAt)}`

  return (
    <li className="history-row">
      <Poster rec={rec} className="thumb" />
      <div className="history-text">
        <a className="history-title" href={rec.imdbUrl} target="_blank" rel="noreferrer">
          {rec.title} {rec.year > 0 && <span className="year">({rec.year})</span>}
        </a>
        <span className="muted">
          <KindIcon size={13} aria-hidden className="inline-icon" /> {kind.label}
          {rec.from && ` by ${rec.from}`} ·{' '}
          {rec.status === 'blocked' ? 'found' : 'recommended'} {formatDate(rec.recommendedAt)} ·{' '}
          {formatRating(rec.rating)} ({formatVotes(rec.votes)} votes)
        </span>
        {rec.previous && (
          <span className="muted">
            <Repeat size={13} aria-hidden className="inline-icon" /> First recommended{' '}
            {formatDate(rec.previous.recommendedAt)} and put off for later
          </span>
        )}
        {error && (
          <span className="card-error" role="alert">
            {error}
          </span>
        )}
      </div>
      <div className="history-answer">
        <span className={`answer answer-${rec.status}`}>{answer}</span>
        {rec.status === 'added' && rec.libraryUrl && (
          <a className="btn small link" href={rec.libraryUrl} target="_blank" rel="noreferrer">
            Open in {kind.library} <ExternalLink size={13} aria-hidden />
          </a>
        )}
        {(rec.status === 'dismissed' || rec.status === 'blocked') && (
          <button type="button" className="btn small" disabled={busy} onClick={add}>
            <Download size={14} aria-hidden /> {busy ? 'Adding…' : `Add to ${kind.library}`}
          </button>
        )}
      </div>
    </li>
  )
}
