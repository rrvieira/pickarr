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
  running: boolean
  /** The latest check that ended, if any. */
  last?: RunStatus
  /** When the next scheduled check starts. */
  next?: string
}

export class ApiError extends Error {
  status: number

  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T>(method: string, url: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(url, { method, signal })
  if (!res.ok) {
    const text = await res.text()
    let message = text.trim() || res.statusText
    try {
      message = (JSON.parse(text) as { error?: string }).error ?? message
    } catch {
      // Not a JSON error, e.g. from a proxy: keep the text.
    }
    throw new ApiError(res.status, message)
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

export const fetchRecommendations = (signal: AbortSignal) =>
  request<{ recommendations: Recommendation[] }>('GET', '/api/recommendations', signal).then((r) => r.recommendations)

const action = (imdbId: string, name: string) => `/api/recommendations/${encodeURIComponent(imdbId)}/${name}`

export const addTitle = (imdbId: string) => request<{ libraryUrl: string }>('POST', action(imdbId, 'add'))
export const delayTitle = (imdbId: string) => request<void>('POST', action(imdbId, 'delay'))
export const dismissTitle = (imdbId: string) => request<void>('POST', action(imdbId, 'dismiss'))

/** Looks up again where a title can be streamed, and returns its
 *  recommendation as updated. */
export const updateStreaming = (imdbId: string) => request<Recommendation>('POST', action(imdbId, 'streaming'))

export const fetchStatus = (signal?: AbortSignal) => request<TrackerStatus>('GET', '/api/status', signal)

/** Checks the charts now, and resolves once done. */
export const refresh = () => request<TrackerStatus>('POST', '/api/refresh')
