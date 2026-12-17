import { CircleAlert, PlugZap, Plus, Undo2, X } from 'lucide-react'
import { useEffect, useId, useState, type FormEvent, type ReactNode } from 'react'
import {
  ApiError,
  fetchQualityProfiles,
  fetchSettings,
  saveSettings,
  type Library,
  type LibraryName,
  type Problems,
  type Requirements,
  type Settings,
  type SettingsState,
} from '../api'
import { KINDS, languageName, plural, regionName } from '../format'

/** The settings as typed: numbers and the language blacklist stay text until
 *  saved. */
interface Draft extends Omit<Settings, 'movies' | 'tvShows' | 'languageBlacklist'> {
  movies: RequirementsDraft
  tvShows: RequirementsDraft
  /** Comma-separated. */
  languageBlacklist: string
}

type RequirementsDraft = Record<keyof Requirements, string>

/** The parts of a draft made of fields, each named after its path, as
 *  problems name them. */
type Section = 'movies' | 'tvShows' | 'radarr' | 'sonarr' | 'tmdb' | 'telegram'

const KIND_OF = { movies: 'movie', tvShows: 'tv' } as const

const LIBRARIES: { name: LibraryName; label: string }[] = [
  { name: 'radarr', label: 'Radarr' },
  { name: 'sonarr', label: 'Sonarr' },
]

const requirementsDraft = (r: Requirements): RequirementsDraft => ({
  minYear: String(r.minYear),
  minVotes: String(r.minVotes),
  minRating: String(r.minRating),
  delayVotes: String(r.delayVotes),
})

const toDraft = (s: Settings): Draft => ({
  ...s,
  movies: requirementsDraft(s.movies),
  tvShows: requirementsDraft(s.tvShows),
  languageBlacklist: s.languageBlacklist.join(', '),
})

/** "hi, ta te" → ["hi", "ta", "te"]. */
const splitCodes = (text: string) => text.split(/[\s,]+/).filter(Boolean)

/** The settings d stands for, and what keeps them from being sent, if
 *  anything. The server checks the rest. */
function fromDraft(d: Draft): { settings: Settings; problems: Problems } {
  const problems: Problems = {}
  const number = (field: string, text: string, whole: boolean) => {
    const n = Number(text)
    if (text.trim() === '' || !Number.isFinite(n)) problems[field] = 'Enter a number'
    else if (whole && !Number.isInteger(n)) problems[field] = 'Enter a whole number'
    return n
  }
  const requirements = (kind: 'movies' | 'tvShows'): Requirements => ({
    minYear: number(`${kind}.minYear`, d[kind].minYear, true),
    minVotes: number(`${kind}.minVotes`, d[kind].minVotes, true),
    minRating: number(`${kind}.minRating`, d[kind].minRating, false),
    delayVotes: number(`${kind}.delayVotes`, d[kind].delayVotes, true),
  })
  const settings = {
    ...d,
    movies: requirements('movies'),
    tvShows: requirements('tvShows'),
    languageBlacklist: splitCodes(d.languageBlacklist),
  }
  return { settings, problems }
}

/** A time 12 hours after the last of times, to start a new one from. */
function laterTime(times: string[]): string {
  const [h, m] = (times.at(-1) ?? '').split(':').map(Number)
  if (!Number.isInteger(h) || !Number.isInteger(m)) return '21:00'
  return `${String((h + 12) % 24).padStart(2, '0')}:${String(m).padStart(2, '0')}`
}

const sameURL = (a: string, b: string) => a.trim().replace(/\/+$/, '') === b

interface Props {
  /** Called once the settings are saved. */
  onSaved: () => void
  /** Called with whether there are changes not saved yet. */
  onDirtyChange: (dirty: boolean) => void
}

/** The settings, which apply to the checks of the charts from the next one
 *  on. */
export function SettingsPage({ onSaved, onDirtyChange }: Props) {
  const [saved, setSaved] = useState<SettingsState | null>(null)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [problems, setProblems] = useState<Problems>({})
  const [loadError, setLoadError] = useState<string | null>(null)
  const [loads, setLoads] = useState(0)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  // Bumped to bring the first invalid field into view.
  const [showProblem, setShowProblem] = useState(0)

  useEffect(() => {
    const ctrl = new AbortController()
    fetchSettings(ctrl.signal)
      .then((state) => {
        setSaved(state)
        setDraft(toDraft(state.settings))
        setProblems(state.problems)
        setLoadError(null)
      })
      .catch((err: Error) => {
        if (!ctrl.signal.aborted) setLoadError(err.message)
      })
    return () => ctrl.abort()
  }, [loads])

  const dirty = saved !== null && draft !== null && JSON.stringify(draft) !== JSON.stringify(toDraft(saved.settings))
  useEffect(() => onDirtyChange(dirty), [dirty, onDirtyChange])
  useEffect(() => () => onDirtyChange(false), [onDirtyChange])
  useEffect(() => {
    if (!dirty) return
    const onBeforeUnload = (ev: BeforeUnloadEvent) => ev.preventDefault()
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [dirty])

  useEffect(() => {
    if (!showProblem) return
    const field = document.querySelector<HTMLElement>('.settings [aria-invalid="true"]')
    field?.scrollIntoView({ block: 'center' })
    field?.focus({ preventScroll: true })
  }, [showProblem])

  if (!saved || !draft) {
    return loadError ? (
      <div className="state">
        <CircleAlert size={40} />
        <h2>Couldn't load the settings</h2>
        <p>{loadError}</p>
        <div className="state-actions">
          <button type="button" className="btn" onClick={() => setLoads((n) => n + 1)}>
            Retry
          </button>
        </div>
      </div>
    ) : null
  }

  const forget = (field: string) =>
    setProblems((p) => {
      if (!(field in p)) return p
      const rest = { ...p }
      delete rest[field]
      return rest
    })

  const change = <S extends Section>(section: S, key: keyof Draft[S] & string, value: string) => {
    setDraft((d) => d && { ...d, [section]: { ...d[section], [key]: value } })
    forget(`${section}.${key}`)
  }

  /** The props of the text field of a setting. */
  const field = <S extends Section>(section: S, key: keyof Draft[S] & string) => ({
    value: draft[section][key] as string,
    problem: problems[`${section}.${key}`],
    onChange: (value: string) => change(section, key, value),
  })

  const save = async (ev: FormEvent) => {
    ev.preventDefault()
    setSaveError(null)
    const { settings, problems: invalid } = fromDraft(draft)
    if (Object.keys(invalid).length > 0) {
      setProblems((p) => ({ ...p, ...invalid }))
      setSaveError('Some settings are invalid.')
      setShowProblem((n) => n + 1)
      return
    }
    setSaving(true)
    try {
      const state = await saveSettings(settings)
      setSaved(state)
      setDraft(toDraft(state.settings))
      setProblems(state.problems)
      onSaved()
    } catch (err) {
      const e = err as ApiError
      if (e.problems) {
        setProblems(e.problems)
        setSaveError(`${e.message}.`)
        setShowProblem((n) => n + 1)
      } else {
        setSaveError(`Couldn't save: ${e.message}`)
      }
    } finally {
      setSaving(false)
    }
  }

  const discard = () => {
    setDraft(toDraft(saved.settings))
    setProblems(saved.problems)
    setSaveError(null)
  }

  const languages = splitCodes(draft.languageBlacklist).map(languageName).join(', ')
  const code = draft.tmdb.watchRegion.trim().toUpperCase()
  const region = /^[A-Z]{2}$/.test(code) ? regionName(code) : ''
  const origin = window.location.origin

  return (
    <form className="settings" onSubmit={save} noValidate>
      {Object.keys(saved.problems).length > 0 && (
        <div className="notice error" role="status">
          <span>Pickarr checks nothing until the settings marked below are complete.</span>
        </div>
      )}
      <p className="settings-intro">
        Changes apply from the next check on. The recommendations made already, and the history, stay as they are.
      </p>

      <section className="settings-section" aria-labelledby="settings-requirements">
        <h2 id="settings-requirements">Requirements</h2>
        <p className="section-hint">A title is recommended when it meets them all.</p>
        <div className="columns">
          {(['movies', 'tvShows'] as const).map((kind) => {
            const { plural: label, icon: Icon } = KINDS[KIND_OF[kind]]
            return (
              <fieldset key={kind} className="group">
                <legend>
                  <Icon size={16} aria-hidden className={`kind-${KIND_OF[kind]}`} /> {label}
                </legend>
                <TextField label="Released in or after" inputMode="numeric" {...field(kind, 'minYear')} />
                <TextField label="Minimum IMDb votes" inputMode="numeric" {...field(kind, 'minVotes')} />
                <TextField
                  label="Minimum IMDb rating"
                  inputMode="decimal"
                  hint="From 0 to 10"
                  {...field(kind, 'minRating')}
                />
                <TextField
                  label="Votes to come back"
                  inputMode="numeric"
                  hint="How many more votes a title left for later needs, at least a week later. Half as many as it had are enough, if fewer"
                  {...field(kind, 'delayVotes')}
                />
              </fieldset>
            )
          })}
        </div>
        <div className="fields">
          <TextField
            label="Language blacklist"
            placeholder="hi, ta, te"
            hint={
              <>
                Original languages never to recommend, as two-letter codes. Such titles go to the history as blocked
                {languages && `: ${languages}`}.
              </>
            }
            value={draft.languageBlacklist}
            problem={problems.languageBlacklist}
            onChange={(value) => {
              setDraft({ ...draft, languageBlacklist: value })
              forget('languageBlacklist')
            }}
          />
        </div>
      </section>

      <section className="settings-section" aria-labelledby="settings-checks">
        <h2 id="settings-checks">Checks</h2>
        <p className="section-hint">
          IMDb is checked when Pickarr starts, and every day at these times, in the time zone of its server.
        </p>
        <TimesField
          times={draft.refreshTimes}
          problem={problems.refreshTimes}
          onChange={(times) => {
            setDraft({ ...draft, refreshTimes: times })
            forget('refreshTimes')
          }}
        />
      </section>

      <section className="settings-section" aria-labelledby="settings-libraries">
        <h2 id="settings-libraries">Radarr and Sonarr</h2>
        <p className="section-hint">
          Their API keys are in <i>Settings → General</i>. Titles are added monitored, and searched for right away.
        </p>
        <div className="columns">
          {LIBRARIES.map(({ name, label }) => (
            <LibraryFields
              key={name}
              name={name}
              label={label}
              lib={draft[name]}
              saved={saved.settings[name]}
              keySaved={saved.secrets[`${name}.apiKey`]}
              field={(key) => field(name, key)}
            />
          ))}
        </div>
        <div className="fields">
          <TextField
            label="Tag"
            hint="Given to the titles added, and created if missing."
            value={draft.tag}
            problem={problems.tag}
            onChange={(value) => {
              setDraft({ ...draft, tag: value })
              forget('tag')
            }}
          />
        </div>
      </section>

      <section className="settings-section" aria-labelledby="settings-streaming">
        <h2 id="settings-streaming">Streaming services</h2>
        <p className="section-hint">
          They come from JustWatch, through{' '}
          <a href="https://www.themoviedb.org/settings/api" target="_blank" rel="noreferrer">
            TMDb
          </a>, whose free API
          key also gives the language and cast of titles.
        </p>
        <div className="fields">
          <SecretField label="TMDb API key" saved={saved.secrets['tmdb.apiKey']} {...field('tmdb', 'apiKey')} />
          <TextField
            label="Country"
            placeholder="PT"
            hint={`Where to look for streaming services, as a two-letter code${region ? `: ${region}` : ''}.`}
            className="short"
            {...field('tmdb', 'watchRegion')}
          />
        </div>
      </section>

      <section className="settings-section" aria-labelledby="settings-telegram">
        <h2 id="settings-telegram">Telegram</h2>
        <p className="section-hint">
          Each check that finds something new sends a summary, and failures are reported too.{' '}
          <a href="https://t.me/BotFather" target="_blank" rel="noreferrer">
            @BotFather
          </a> creates the bot and gives its token.
        </p>
        <div className="fields">
          <SecretField label="Bot token" saved={saved.secrets['telegram.token']} {...field('telegram', 'token')} />
          <TextField
            label="Chat ID"
            hint={
              <>
                Numeric. Send the bot a message, then look for <code>"chat":{'{"id":…}'}</code> at{' '}
                <code>https://api.telegram.org/bot&lt;token&gt;/getUpdates</code>.
              </>
            }
            {...field('telegram', 'chatId')}
          />
          <TextField
            label="Address of this page"
            type="url"
            placeholder={origin}
            hint="Where the summaries link to, so it must work where you read them."
            action={
              !sameURL(draft.telegram.pageUrl, origin) && (
                <button type="button" className="link-btn" onClick={() => change('telegram', 'pageUrl', origin)}>
                  Use {origin}
                </button>
              )
            }
            {...field('telegram', 'pageUrl')}
          />
        </div>
      </section>

      <div className="save-bar">
        <span className={`save-status${saveError ? ' failed' : ''}`} role="status">
          {saveError ?? (dirty ? 'Unsaved changes' : '')}
        </span>
        <button type="button" className="btn" disabled={!dirty || saving} onClick={discard}>
          <Undo2 size={16} aria-hidden /> Discard
        </button>
        <button type="submit" className="btn primary" disabled={!dirty || saving}>
          {saving ? 'Saving…' : 'Save'}
        </button>
      </div>
    </form>
  )
}

interface LibraryFieldsProps {
  name: LibraryName
  label: string
  lib: Library
  saved: Library
  keySaved: boolean
  field: (key: keyof Library) => { value: string; problem?: string; onChange: (value: string) => void }
}

/** How to reach a library, and the quality profile titles are added with,
 *  picked among those of the library once Pickarr reached it. */
function LibraryFields({ name, label, lib, saved, keySaved, field }: LibraryFieldsProps) {
  const [profiles, setProfiles] = useState<string[] | null>(null)
  // How the last attempt to reach the library at url, with apiKey, went.
  const [connection, setConnection] = useState<{ ok: boolean; text: string; url: string; apiKey: string } | null>(
    null,
  )
  const [testing, setTesting] = useState(false)

  // The profiles of the saved library are listed right away.
  useEffect(() => {
    if (!saved.url || !keySaved) return
    const ctrl = new AbortController()
    fetchQualityProfiles(name, { url: saved.url, apiKey: '' }, ctrl.signal)
      .then(setProfiles)
      .catch((err: Error) => {
        if (!ctrl.signal.aborted) {
          setConnection({ ok: false, text: `Couldn't reach ${label}: ${err.message}`, url: saved.url, apiKey: '' })
        }
      })
    return () => ctrl.abort()
  }, [name, label, saved.url, keySaved])

  const test = async () => {
    const { url, apiKey } = lib
    setTesting(true)
    setConnection(null)
    try {
      const found = await fetchQualityProfiles(name, { url, apiKey })
      setProfiles(found)
      setConnection({ ok: true, text: `Connected: ${plural(found.length, 'quality profile')}`, url, apiKey })
    } catch (err) {
      const e = err as ApiError
      const text = e.problems ? Object.values(e.problems).join(' ') : `Couldn't reach ${label}: ${e.message}`
      setConnection({ ok: false, text, url, apiKey })
    } finally {
      setTesting(false)
    }
  }

  const moved = keySaved && !lib.apiKey && lib.url.trim() !== '' && !sameURL(lib.url, saved.url)
  const profile = field('qualityProfile')
  // A change of address or key makes the last attempt moot.
  const tested = connection?.url === lib.url && connection.apiKey === lib.apiKey ? connection : null

  return (
    <fieldset className="group">
      <legend>{label}</legend>
      <TextField
        label="Address"
        type="url"
        placeholder={`http://192.168.1.10:${name === 'radarr' ? 7878 : 8989}`}
        {...field('url')}
      />
      <SecretField
        label="API key"
        saved={keySaved}
        hint={moved ? 'Enter it again for the new address.' : undefined}
        {...field('apiKey')}
      />
      <div className="connection">
        <button type="button" className="btn small" disabled={testing} onClick={test}>
          <PlugZap size={14} aria-hidden /> {testing ? 'Connecting…' : 'Test connection'}
        </button>
        {tested && (
          <span className={tested.ok ? 'connection-ok' : 'connection-failed'} role="status">
            {tested.text}
          </span>
        )}
      </div>
      {profiles ? (
        <SelectField label="Quality profile" options={profiles} missing={`not in ${label}`} {...profile} />
      ) : (
        <TextField label="Quality profile" hint={`Exactly as named in ${label}.`} {...profile} />
      )}
    </fieldset>
  )
}

interface FieldProps {
  label: string
  value: string
  onChange: (value: string) => void
  problem?: string
  hint?: ReactNode
}

interface TextFieldProps extends FieldProps {
  type?: 'text' | 'password' | 'url'
  inputMode?: 'numeric' | 'decimal'
  placeholder?: string
  autoComplete?: string
  className?: string
  /** Shown below the field, problem or not. */
  action?: ReactNode
}

function TextField(props: TextFieldProps) {
  const { label, value, onChange, problem, hint, type = 'text', className, action, ...input } = props
  const id = useId()
  return (
    <div className={`field${problem ? ' invalid' : ''}${className ? ` ${className}` : ''}`}>
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        type={type}
        value={value}
        onChange={(ev) => onChange(ev.target.value)}
        spellCheck={false}
        autoCapitalize="off"
        aria-invalid={problem ? true : undefined}
        aria-describedby={problem || hint ? `${id}-note` : undefined}
        {...input}
      />
      <FieldNote id={`${id}-note`} problem={problem} hint={hint} />
      {action && <p className="field-note">{action}</p>}
    </div>
  )
}

/** A credential, which the server never sends back: left empty, the saved one
 *  is kept. */
function SecretField({ saved, hint, ...props }: FieldProps & { saved: boolean }) {
  return (
    <TextField
      type="password"
      // Keeps browsers from filling in a password of theirs.
      autoComplete="new-password"
      placeholder={saved ? '••••••••' : undefined}
      hint={hint ?? (saved ? 'Saved. Leave it empty to keep it.' : undefined)}
      {...props}
    />
  )
}

interface SelectFieldProps extends FieldProps {
  options: string[]
  /** Says why the value is not an option. */
  missing: string
}

function SelectField({ label, value, onChange, problem, hint, options, missing }: SelectFieldProps) {
  const id = useId()
  return (
    <div className={`field${problem ? ' invalid' : ''}`}>
      <label htmlFor={id}>{label}</label>
      <select
        id={id}
        value={value}
        onChange={(ev) => onChange(ev.target.value)}
        aria-invalid={problem ? true : undefined}
        aria-describedby={problem || hint ? `${id}-note` : undefined}
      >
        {!value && <option value="">Choose one</option>}
        {value && !options.includes(value) && <option value={value}>{`${value} (${missing})`}</option>}
        {options.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </select>
      <FieldNote id={`${id}-note`} problem={problem} hint={hint} />
    </div>
  )
}

interface TimesFieldProps {
  times: string[]
  problem?: string
  onChange: (times: string[]) => void
}

function TimesField({ times, problem, onChange }: TimesFieldProps) {
  const id = useId()
  return (
    <fieldset className={`field${problem ? ' invalid' : ''}`} aria-describedby={problem ? `${id}-note` : undefined}>
      <legend>Times of day</legend>
      <div className="times">
        {times.map((time, i) => (
          <span key={i} className="time">
            <input
              type="time"
              value={time}
              aria-label={`Time ${i + 1}`}
              aria-invalid={problem && i === 0 ? true : undefined}
              onChange={(ev) => onChange(times.map((t, j) => (j === i ? ev.target.value : t)))}
            />
            <button
              type="button"
              className="icon-btn small"
              aria-label={`Remove ${time}`}
              disabled={times.length === 1}
              onClick={() => onChange(times.filter((_, j) => j !== i))}
            >
              <X size={14} />
            </button>
          </span>
        ))}
        <button type="button" className="btn small" onClick={() => onChange([...times, laterTime(times)])}>
          <Plus size={14} aria-hidden /> Add a time
        </button>
      </div>
      <FieldNote id={`${id}-note`} problem={problem} />
    </fieldset>
  )
}

function FieldNote({ id, problem, hint }: { id: string; problem?: string; hint?: ReactNode }) {
  if (problem) {
    return (
      <p id={id} className="field-note problem">
        {problem}
      </p>
    )
  }
  return hint ? (
    <p id={id} className="field-note">
      {hint}
    </p>
  ) : null
}
