import type { GlobalIndex, HoldRecord } from '../types/registry'

/** A hold as the public API returns it, see docs/api.md. Only what the website uses. */
interface ApiHold extends VoteValues {
  id: number
  hold_id: string
  missing: (keyof VoteValues)[]
  votes: VoteResults
  color_of_scan: string | null
  available_colors: string[]
  labels: string[]
  created_at: string | null
  updated_at: string | null
}

/** Load the holds from the backend and turn them into the index that the website uses. */
export async function fetchCatalogue(signal?: AbortSignal): Promise<GlobalIndex> {
  const [{ holds }, { manufacturers }, { types }] = await Promise.all([
    publicRequest<{ holds: ApiHold[] }>('holds', signal),
    publicRequest<{ manufacturers: string[] }>('manufacturers', signal),
    publicRequest<{ types: string[] }>('types', signal),
  ])
  const missing = (field: keyof VoteValues) =>
    holds.filter((hold) => hold.missing.includes(field)).map((hold) => hold.hold_id)

  return {
    project: 'climbing-holds',
    allowed_references: { manufacturers, hold_types: types },
    stats: {
      total_holds: holds.length,
      to_identify: holds.filter((hold) => hold.missing.length > 0).length,
    },
    needs_attention: {
      unknown_manufacturer: missing('manufacturer'),
      unknown_hold_type: missing('type'),
      unknown_size: missing('size'),
      unknown_model: missing('model'),
    },
    holds: holds.map(toHoldRecord),
  }
}

function toHoldRecord({ votes, created_at, updated_at, ...hold }: ApiHold): HoldRecord {
  return {
    ...hold,
    created_at: unixSeconds(created_at),
    last_update: unixSeconds(updated_at),
    vote_count: Object.values(votes)
      .flat()
      .reduce((sum, answer: VoteCount) => sum + answer.votes, 0),
  }
}

function unixSeconds(time: string | null): number | undefined {
  return time ? Date.parse(time) / 1000 : undefined
}

async function publicRequest<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(`/api/v1/${path}`, { signal }).catch((error: unknown) => {
    if (signal?.aborted) throw error
    throw new Error('The server did not answer. Please check your connection and try again.')
  })
  if (response.status === 503) {
    throw new Error('The catalogue is not ready yet. Please try again in a moment.')
  }
  if (!response.ok) {
    throw new Error(`The catalogue did not answer (${response.status}).`)
  }
  return (await response.json()) as T
}

export interface VoteCount {
  value: string
  votes: number
  /** Only maintainers get hidden answers. */
  hidden?: boolean
}

export interface VoteResults {
  manufacturer: VoteCount[]
  model: VoteCount[]
  type: VoteCount[]
  size: VoteCount[]
}

export interface VoteResponse {
  results: VoteResults
  mine: VoteValues | null
  /** null means no limit (the voter has an account). */
  votes_left: number | null
}

/** The values of a vote. null means no opinion. */
export interface VoteValues {
  manufacturer: string | null
  model: string | null
  type: string | null
  size: string | null
}

export interface MeResponse {
  account: { name: string; is_maintainer: boolean } | null
  logins: string[]
}

/** The visitor has used all votes that are possible without an account. */
export class LoginRequiredError extends Error {}

async function voteRequest(url: string, init?: RequestInit): Promise<VoteResponse> {
  const response = await fetch(url, init).catch((error: unknown) => {
    if (error instanceof DOMException && error.name === 'AbortError') throw error
    throw new Error('The server did not answer. Please check your connection and try again.')
  })
  if (!response.ok) {
    const code = (await response
      .json()
      .then((body: unknown) => (body as { error?: string }).error)
      .catch(() => undefined)) as string | undefined
    if (code === 'login_required') throw new LoginRequiredError()
    throw new Error(voteErrorMessage(response.status, code))
  }
  return (await response.json()) as VoteResponse
}

function voteErrorMessage(status: number, code: string | undefined): string {
  switch (code) {
    case 'invalid_vote':
      return 'This vote is not valid. Please choose a value again.'
    case 'not_found':
      return 'This hold does not exist.'
    case 'too_many_visitors':
      return 'Too many votes from this connection. Please try again later.'
    case 'cross_origin':
      return 'The request was refused. Please reload the page and try again.'
    default:
      return `The server did not answer (${status}).`
  }
}

// Votes are saved one after the other: each request holds all answers for a hold, and the first one
// creates the visitor that the next ones need.
let saving: Promise<unknown> = Promise.resolve()

/** The results, the own vote and the votes left of a hold, including votes that are still being saved. */
export function fetchVotes(holdId: number, signal?: AbortSignal): Promise<VoteResponse> {
  return saving.then(() => voteRequest(`/api/holds/${holdId}/votes`, { signal }))
}

/** Save, change or (without any value) remove the own vote of a hold and return the state after it. */
export function putVote(holdId: number, values: VoteValues): Promise<VoteResponse> {
  const result = saving.then(() =>
    voteRequest(`/api/holds/${holdId}/vote`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(values),
      signal: AbortSignal.timeout(15_000), // the next votes wait for this one
    }),
  )
  saving = result.catch(() => undefined)
  return result
}

/** The account of the current session and the login providers on offer. */
export async function fetchMe(signal?: AbortSignal): Promise<MeResponse> {
  const response = await fetch('/api/me', { signal }).catch((error: unknown) => {
    if (signal?.aborted) throw error
    throw new Error('The server did not answer. Please check your connection and try again.')
  })
  if (!response.ok) {
    throw new Error(`The server did not answer (${response.status}).`)
  }
  return (await response.json()) as MeResponse
}

/** Log out: delete the session and the cookie. */
export async function logout(): Promise<void> {
  const response = await fetch('/api/logout', { method: 'POST' }).catch(() => {
    throw new Error('The server did not answer. Please check your connection and try again.')
  })
  if (!response.ok && response.status !== 204) {
    throw new Error(`The server did not answer (${response.status}).`)
  }
}

/** Start the login flow with a provider. hold is the optional hold to return to. */
export function loginUrl(provider: string, hold?: number): string {
  const params = hold ? `?hold=${hold}` : ''
  return `/api/login/${provider}${params}`
}

/** A hold as maintainers see it. */
export interface ReviewHold {
  id: number
  /** The confirmed values, or else those of the dataset. null means unknown. */
  values: VoteValues
  results: VoteResults
  has_new_answers: boolean
  is_confirmed: boolean
  is_published: boolean
}

async function maintainerRequest(path: string, init: RequestInit): Promise<Response> {
  const response = await fetch(`/api/maintainer/${path}`, init).catch((error: unknown) => {
    if (error instanceof DOMException && error.name === 'AbortError') throw error
    throw new Error('The server did not answer. Please check your connection and try again.')
  })
  if (response.status === 403) {
    throw new Error('You are not logged in as a maintainer any more. Please log in again.')
  }
  if (!response.ok) throw new Error(`This did not work (${response.status}). Please try again.`)
  return response
}

function put(body: unknown): RequestInit {
  return {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(15_000),
  }
}

export async function fetchReviewHolds(signal: AbortSignal): Promise<ReviewHold[]> {
  const response = await maintainerRequest('holds', { signal })
  return ((await response.json()) as { holds: ReviewHold[] }).holds
}

/** Save what a hold is: all four values at once. */
export async function confirmHold(holdId: number, values: VoteValues): Promise<ReviewHold> {
  const response = await maintainerRequest(`holds/${holdId}`, put(values))
  return (await response.json()) as ReviewHold
}

/** Hide an answer on all holds, or show it again. */
export async function setAnswerHidden(field: keyof VoteValues, value: string, hidden: boolean) {
  await maintainerRequest('hidden-answers', put({ field, value, hidden }))
}
