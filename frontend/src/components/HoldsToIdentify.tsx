import { pickHoldsToIdentify } from '../lib/registry'
import { HoldCard } from './HoldCard'

import type { DerivedHold } from '../types/registry'

interface HoldsToIdentifyProps {
  holds: DerivedHold[]
  onSelect: (hold: DerivedHold) => void
}

/** The holds where help is needed most. */
export function HoldsToIdentify({ holds, onSelect }: HoldsToIdentifyProps) {
  const picked = pickHoldsToIdentify(holds, 4)
  const isIncomplete = picked[0].status === 'needs_attention'

  return (
    <section className="mt-10">
      <h2 className="text-2xl font-semibold text-slate-950 dark:text-white">Do you know these holds?</h2>
      <p className="mt-2 text-slate-600 dark:text-slate-300">
        {isIncomplete
          ? 'Something about them is still unknown. Click a hold and tell us what you know.'
          : 'They have the fewest votes so far. Click a hold and tell us if the answers are right.'}
      </p>
      <div className="mt-5 grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {picked.map((hold) => (
          <HoldCard key={hold.hold_id} hold={hold} onSelect={onSelect} />
        ))}
      </div>
    </section>
  )
}
