export type Kind = 'movie' | 'tv'

/** Mirrors media.Status in the Go code. */
export type Status = 'sent' | 'blocked' | 'delayed' | 'dismissed' | 'added'

export interface Recommendation {
  imdbId: string
  kind: Kind
  status: Status
  title: string
  year: number
  overview: string
  posterUrl: string
  genres: string[]
  /** The studio of a movie or the network of a TV show. */
  from: string
  imdbUrl: string
  rating: number
  votes: number
  /** The position in the IMDb popularity chart, 0 when out of it. */
  rank: number
  /** ISO 639-1 code of the original language. */
  language: string
  /** Most popular first. */
  cast: string[]
  /** Where the title could be streamed when recommended, if known. */
  streaming?: Streaming
  /** How the title stood when recommended before being delayed. */
  previous?: { rating: number; votes: number; recommendedAt: string }
  /** The page of the title in Radarr or Sonarr, once added. */
  libraryUrl?: string
  recommendedAt: string
  updatedAt: string
}

export interface Streaming {
  /** ISO 3166-1 code of the country. */
  region: string
  /** Empty when the title can't be streamed there. Most prominent first. */
  services: { name: string; logoUrl: string }[]
  /** TMDb's page of every way to watch the title there, from JustWatch. */
  link: string
  /** When the services were looked up, if known. */
  checkedAt?: string
}

/** How a check of the charts went. */
export interface RunStatus {
  startedAt: string
  endedAt: string
  /** The recommendations it found and sent. */
  new: number
  error?: string
}

/** What the tracker is up to. */
export interface TrackerStatus {
  /** False until the settings are complete: nothing is checked until then. */
  configured: boolean
  running: boolean
  /** The latest check that ended, if any. */
  last?: RunStatus
  /** When the next scheduled check starts. */
  next?: string
}

export interface Requirements {
  minYear: number
  minVotes: number
  minRating: number
  /** Votes a title left for later must gain to be recommended again. */
  delayVotes: number
}

export interface Library {
  url: string
  /** Always empty as received. Left empty, the saved key is kept, unless the
   *  URL changed. */
  apiKey: string
  /** Its exact name in Radarr or Sonarr. */
  qualityProfile: string
}

export type LibraryName = 'radarr' | 'sonarr'

/** Mirrors settings.Settings in the Go code. */
export interface Settings {
  movies: Requirements
  tvShows: Requirements
  /** ISO 639-1 codes. */
  languageBlacklist: string[]
  /** Times of day as HH:MM, in order. */
  refreshTimes: string[]
  radarr: Library
  sonarr: Library
  /** Given in Radarr and Sonarr to the titles added. */
  tag: string
  /** apiKey is like a library's. watchRegion is an ISO 3166-1 code. */
  tmdb: { apiKey: string; watchRegion: string }
  /** token is like a library's apiKey. pageUrl is where summaries link to. */
  telegram: { token: string; chatId: string; pageUrl: string }
}

/** The settings holding credentials, which are never sent back. */
export type Secret = 'radarr.apiKey' | 'sonarr.apiKey' | 'tmdb.apiKey' | 'telegram.token'

/** What is missing or invalid, by field: its path in Settings, e.g.
 *  "radarr.url". */
export type Problems = Record<string, string>

export interface SettingsState {
  /** Without credentials. */
  settings: Settings
  /** Which credentials are saved. */
  secrets: Record<Secret, boolean>
  /** What keeps the saved settings from being used. */
  problems: Problems
}

export class ApiError extends Error {
  status: number
  /** What is wrong with the settings sent, if that is why. */
  problems?: Problems

  constructor(status: number, message: string, problems?: Problems) {
    super(message)
    this.status = status
    this.problems = problems
  }
}

interface RequestOptions {
  signal?: AbortSignal
  /** Sent as JSON. */
  body?: unknown
}

async function request<T>(method: string, url: string, { signal, body }: RequestOptions = {}): Promise<T> {
  const init: RequestInit = { method, signal }
  if (body !== undefined) {
    init.headers = { 'Content-Type': 'application/json' }
    init.body = JSON.stringify(body)
  }
  const res = await fetch(url, init)
  if (!res.ok) {
    const text = await res.text()
    let message = text.trim() || res.statusText
    let problems: Problems | undefined
    try {
      const data = JSON.parse(text) as { error?: string; problems?: Problems }
      message = data.error ?? message
      problems = data.problems
    } catch {
      // Not a JSON error, e.g. from a proxy: keep the text.
    }
    throw new ApiError(res.status, message, problems)
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

export const fetchRecommendations = (signal: AbortSignal) =>
  request<{ recommendations: Recommendation[] }>('GET', '/api/recommendations', { signal }).then(
    (r) => r.recommendations,
  )

const action = (imdbId: string, name: string) => `/api/recommendations/${encodeURIComponent(imdbId)}/${name}`

export const addTitle = (imdbId: string) => request<{ libraryUrl: string }>('POST', action(imdbId, 'add'))
export const delayTitle = (imdbId: string) => request<void>('POST', action(imdbId, 'delay'))
export const dismissTitle = (imdbId: string) => request<void>('POST', action(imdbId, 'dismiss'))

/** Looks up again where a title can be streamed, and returns its
 *  recommendation as updated. */
export const updateStreaming = (imdbId: string) => request<Recommendation>('POST', action(imdbId, 'streaming'))

export const fetchStatus = (signal?: AbortSignal) => request<TrackerStatus>('GET', '/api/status', { signal })

/** Checks the charts now, and resolves once done. */
export const refresh = () => request<TrackerStatus>('POST', '/api/refresh')

export const fetchSettings = (signal?: AbortSignal) => request<SettingsState>('GET', '/api/settings', { signal })

/** Saves the settings, which apply from the next check on. Fails with
 *  problems when some are missing or invalid. */
export const saveSettings = (settings: Settings) => request<SettingsState>('PUT', '/api/settings', { body: settings })

/** Lists the quality profiles of the library at url, which tells whether
 *  Pickarr can reach it. An empty apiKey stands for the saved one. */
export const fetchQualityProfiles = (name: LibraryName, lib: Pick<Library, 'url' | 'apiKey'>, signal?: AbortSignal) =>
  request<{ profiles: string[] }>('POST', `/api/settings/${name}/profiles`, { body: lib, signal }).then(
    (r) => r.profiles,
  )
