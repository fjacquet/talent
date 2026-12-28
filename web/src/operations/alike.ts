// What a quiet line under the amount says of an entry. Nothing here stops the saving.
import type { Operation } from '../api/client'
import { D, type Money } from '../money/money'

/** The operation that the entry may repeat, one done before one planned. */
export function alike(entry: Money, operations: Operation[], except: (string | undefined)[]) {
  const same = operations.filter(
    (o) => o.state !== 'cancelled' && !except.includes(o.id) && o.amount.currency === entry.currency && new D(o.amount.amount).eq(entry.amount),
  )
  return same.find((o) => o.state === 'posted') ?? same[0]
}

/** The usual expense of the payee, when the entry is more than three times as much. */
export const unusual = (entry: Money, usual: Money[] = []) =>
  usual.find((u) => u.currency === entry.currency && new D(entry.amount).neg().gt(new D(u.amount).times(3)))
