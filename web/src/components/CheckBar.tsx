import { RotateCw, SettingsIcon } from 'lucide-react'
import type { TrackerStatus } from '../api'
import { formatWhen, plural } from '../format'

interface Props {
  status: TrackerStatus | null
  /** A check is running, started here or on schedule. */
  checking: boolean
  onCheck: () => void
  /** Opens the settings, while they are incomplete, unless they are shown. */
  onSetUp?: () => void
}

/** When the charts were last checked, when they will be next, and a way to
 *  check them now. */
export function CheckBar({ status, checking, onCheck, onSetUp }: Props) {
  if (status && !status.configured) {
    return (
      <div className="checkbar">
        <span className="check-status">IMDb isn't checked until the settings are complete</span>
        {onSetUp && (
          <button type="button" className="btn" onClick={onSetUp}>
            <SettingsIcon size={16} aria-hidden /> Settings
          </button>
        )}
      </div>
    )
  }

  let text = ''
  const last = status?.last
  if (checking) {
    text = 'Checking IMDb for new recommendations…'
  } else if (last?.error) {
    text = `The check ${formatWhen(last.endedAt)} failed`
  } else if (last) {
    text = `Checked ${formatWhen(last.endedAt)} · ${last.new ? plural(last.new, 'new recommendation') : 'nothing new'}`
  } else if (status) {
    text = 'Not checked yet'
  }
  if (!checking && status?.next) text += ` · next ${formatWhen(status.next)}`

  return (
    <div className="checkbar">
      <span className={`check-status${!checking && last?.error ? ' failed' : ''}`} title={last?.error}>
        {text}
      </span>
      <button type="button" className="btn" disabled={checking || !status} onClick={onCheck}>
        <RotateCw size={16} aria-hidden className={checking ? 'spin' : undefined} />
        {checking ? 'Checking…' : 'Check now'}
      </button>
    </div>
  )
}
