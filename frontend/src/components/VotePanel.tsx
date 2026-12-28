import { useEffect, useId, useRef, useState } from 'react'
import { Check, LoaderCircle } from 'lucide-react'

import { answerOptions, FIELDS, isKnown, isSame } from '../lib/answers'
import { fetchVotes, LoginRequiredError, putVote } from '../lib/api'
import { LoginDialog } from './LoginDialog'
import { OtherAnswer } from './OtherAnswer'

import type { Field } from '../lib/answers'
import type { VoteCount, VoteResponse, VoteValues } from '../lib/api'
import type { CreationOptions, DerivedHold } from '../types/registry'
import type { Notice } from './Toast'

const NO_ANSWERS: VoteValues = { manufacturer: null, model: null, type: null, size: null }

interface VotePanelProps {
  hold: DerivedHold
  creationOptions: CreationOptions | null
  onNotice: (notice: Notice) => void
  /** Called after an answer was saved or removed. */
  onVoted: () => void
}

/** Render it with the hold's ID as key, so another hold starts with an empty panel. */
export function VotePanel({ hold, creationOptions, onNotice, onVoted }: VotePanelProps) {
  const [data, setData] = useState<VoteResponse | null>(null)
  const [answers, setAnswers] = useState<VoteValues>(NO_ANSWERS)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [isLoginOpen, setIsLoginOpen] = useState(false)
  const saved = useRef<VoteValues>(NO_ANSWERS)
  // The same as answers, but up to date at once: two quick clicks must not overwrite each other.
  const current = useRef<VoteValues>(NO_ANSWERS)

  function show(values: VoteValues) {
    current.current = values
    setAnswers(values)
  }

  useEffect(() => {
    const controller = new AbortController()
    fetchVotes(hold.id, controller.signal)
      .then((result) => {
        saved.current = result.mine ?? NO_ANSWERS
        show(saved.current)
        setData(result)
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) {
          setLoadError(error instanceof Error ? error.message : 'Could not load the votes.')
        }
      })
    return () => controller.abort()
  }, [hold.id])

  const options = answerOptions(creationOptions)

  async function answer(field: Field, value: string) {
    if (data?.votes_left === 0 && data.mine === null) {
      setIsLoginOpen(true)
      return
    }
    const next = {
      ...current.current,
      [field]: isSame(current.current[field], value) ? null : value,
    }
    show(next)
    try {
      const result = await putVote(hold.id, next)
      saved.current = result.mine ?? NO_ANSWERS
      setData(result)
      onNotice({ text: next[field] === null ? 'Answer removed' : 'Vote saved' })
      onVoted()
    } catch (error) {
      if (error instanceof LoginRequiredError) {
        setIsLoginOpen(true)
      } else {
        onNotice({
          text: error instanceof Error ? error.message : 'Your vote could not be saved.',
          isError: true,
        })
      }
    }
    // When a newer answer is on its way, do not show an older state in between.
    if (current.current === next) show(saved.current)
  }

  return (
    <section className="mt-6 rounded-3xl border border-slate-200/80 p-5 dark:border-slate-800">
      <h3 className="text-lg font-semibold text-slate-950 dark:text-white">Do you know this hold?</h3>
      <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">
        Click what you think is right. Your vote is saved at once, and you can change it at any time.
      </p>

      {!data && !loadError && (
        <p className="mt-4 flex items-center gap-2 text-sm text-slate-500 dark:text-slate-400">
          <LoaderCircle className="h-4 w-4 animate-spin" />
          Loading votes...
        </p>
      )}
      {loadError && (
        <p role="alert" className="mt-4 text-sm text-rose-700 dark:text-rose-300">
          {loadError}
        </p>
      )}

      {data && (
        <>
          <div className="mt-5 space-y-6">
            {FIELDS.map(({ field, label, allowsOther }) => (
              <Question
                key={field}
                label={label}
                known={isKnown(hold[field]) ? hold[field] : null}
                counts={data.results[field]}
                options={options[field]}
                allowsOther={allowsOther}
                answer={answers[field]}
                onAnswer={(value) => void answer(field, value)}
              />
            ))}
          </div>
          {data.votes_left !== null && (
            <p className="mt-6 text-sm text-slate-500 dark:text-slate-400">
              {data.votes_left === 0
                ? 'You have voted on 5 holds without an account.'
                : `Without an account you can vote on ${data.votes_left} more ${data.votes_left === 1 ? 'hold' : 'holds'}.`}
            </p>
          )}
        </>
      )}

      {isLoginOpen && <LoginDialog hold={hold.id} onClose={() => setIsLoginOpen(false)} />}
    </section>
  )
}

interface QuestionProps {
  label: string
  known: string | null | undefined
  counts: VoteCount[]
  options: string[]
  /** Offers a text field instead of a button for every option. */
  allowsOther: boolean
  answer: string | null
  onAnswer: (value: string) => void
}

function Question({ label, known, counts, options, allowsOther, answer, onAnswer }: QuestionProps) {
  const id = useId()
  // Fixed options keep their place, so a button does not move when it is clicked.
  const choices = allowsOther ? [] : options.map((value) => ({ value, votes: 0 }))
  for (const { value, votes } of [...counts, ...(answer ? [{ value: answer, votes: 0 }] : [])]) {
    const choice = choices.find((other) => isSame(other.value, value))
    if (choice) choice.votes += votes
    else choices.push({ value, votes })
  }

  return (
    <div role="group" aria-labelledby={id}>
      <p id={id} className="text-sm font-medium text-slate-900 dark:text-slate-100">
        {label}
        {known && (
          <span className="ml-2 font-normal text-slate-500 dark:text-slate-400">
            In the dataset: {known}
          </span>
        )}
      </p>
      <div className="mt-2 flex flex-wrap gap-2">
        {choices.map(({ value, votes }) => {
          const isMine = isSame(value, answer)
          return (
            <button
              key={value.toLowerCase()}
              type="button"
              aria-pressed={isMine}
              onClick={(event) => {
                // The second click of a double-click would remove the answer again.
                if (event.detail < 2) onAnswer(value)
              }}
              className={`inline-flex max-w-full items-center gap-2 rounded-full border px-4 py-2 text-sm transition ${
                isMine
                  ? 'border-sky-500 bg-sky-500/15 font-medium text-sky-800 dark:text-sky-200'
                  : 'border-slate-300/80 text-slate-700 hover:border-sky-400 dark:border-slate-700 dark:text-slate-200'
              }`}
            >
              {isMine && <Check className="h-4 w-4 shrink-0" />}
              <span className="min-w-0 break-words">{value}</span>
              {votes > 0 && (
                <span
                  aria-label={votes === 1 ? '1 vote' : `${votes} votes`}
                  className="shrink-0 rounded-full bg-slate-500/15 px-2 text-xs tabular-nums"
                >
                  {votes}
                </span>
              )}
            </button>
          )
        })}
        {allowsOther && (
          <OtherAnswer
            label={label}
            placeholder={`${choices.length > 0 ? 'Another' : 'Type a'} ${label.toLowerCase()}...`}
            options={options}
            answer={answer}
            onAnswer={onAnswer}
          />
        )}
      </div>
    </div>
  )
}
