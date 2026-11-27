import type { ReactNode } from 'react'
import type { Recommendation } from '../api'
import { KIND_ORDER, KINDS } from '../format'

/** recs grouped by kind, movies first, each under a heading. Kinds without
 *  recommendations are left out. */
export function KindSections({ recs, render }: { recs: Recommendation[]; render: (rec: Recommendation) => ReactNode }) {
  return (
    <>
      {KIND_ORDER.map((kind) => {
        const ofKind = recs.filter((r) => r.kind === kind)
        if (ofKind.length === 0) return null
        const { plural, icon: Icon } = KINDS[kind]
        return (
          <section key={kind} className="kind-section" aria-labelledby={`kind-${kind}`}>
            <h2 id={`kind-${kind}`} className="section-title">
              <Icon size={18} aria-hidden className={`kind-${kind}`} /> {plural}
              <span className="count">{ofKind.length}</span>
            </h2>
            <div className="cards">{ofKind.map(render)}</div>
          </section>
        )
      })}
    </>
  )
}
