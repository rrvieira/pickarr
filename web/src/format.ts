import { Film, Tv, type LucideIcon } from 'lucide-react'
import type { Kind } from './api'

export const KINDS: Record<Kind, { label: string; plural: string; library: string; icon: LucideIcon }> = {
  movie: { label: 'Movie', plural: 'Movies', library: 'Radarr', icon: Film },
  tv: { label: 'TV Show', plural: 'TV Shows', library: 'Sonarr', icon: Tv },
}

/** The order kinds are listed in. */
export const KIND_ORDER: Kind[] = ['movie', 'tv']

const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })

/** 251000 → "251K". */
export const formatVotes = (votes: number) => compact.format(votes)

export const formatRating = (rating: number) => rating.toFixed(1)

const languages = new Intl.DisplayNames(['en'], { type: 'language' })

/** The English name of an ISO 639-1 code, or the code itself if unknown. */
export function languageName(code: string): string {
  if (!code) return ''
  try {
    return languages.of(code) ?? code
  } catch {
    return code
  }
}

const regions = new Intl.DisplayNames(['en'], { type: 'region' })

/** The English name of an ISO 3166-1 code, or the code itself if unknown. */
export function regionName(code: string): string {
  try {
    return regions.of(code) ?? code
  } catch {
    return code
  }
}

const sameYear = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short' })
const otherYear = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })

/** "18 Nov", or "18 Nov 2025" when not this year. */
export function formatDate(iso: string): string {
  const date = new Date(iso)
  return (date.getFullYear() === new Date().getFullYear() ? sameYear : otherYear).format(date)
}

export function plural(count: number, word: string, pluralWord = `${word}s`): string {
  return `${count.toLocaleString('en')} ${count === 1 ? word : pluralWord}`
}

const timeOfDay = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' })

/** "today at 09:00", "yesterday at 21:00", "tomorrow at 09:00" or
 *  "18 Nov at 09:00". */
export function formatWhen(iso: string): string {
  const date = new Date(iso)
  const days = Math.round((startOfDay(date) - startOfDay(new Date())) / 86_400_000)
  const day = days === 0 ? 'today' : days === -1 ? 'yesterday' : days === 1 ? 'tomorrow' : formatDate(iso)
  return `${day} at ${timeOfDay.format(date)}`
}

function startOfDay(date: Date): number {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()
}
