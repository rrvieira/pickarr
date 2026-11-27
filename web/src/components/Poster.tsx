import { useState } from 'react'
import type { Recommendation } from '../api'
import { KINDS } from '../format'

/** The poster of rec, or the icon of its kind when it has none or it fails to
 *  load. */
export function Poster({ rec, className }: { rec: Recommendation; className: string }) {
  const [failed, setFailed] = useState(false)
  const Icon = KINDS[rec.kind].icon
  if (!rec.posterUrl || failed) {
    return (
      <div className={`${className} poster-missing`} aria-hidden>
        <Icon size={28} />
      </div>
    )
  }
  return (
    <img
      className={className}
      src={rec.posterUrl}
      alt=""
      loading="lazy"
      referrerPolicy="no-referrer"
      onError={() => setFailed(true)}
    />
  )
}
