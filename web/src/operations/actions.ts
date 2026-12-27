// The changes of state of one operation.
import { api, ApiError, type Operation } from '../api/client'
import { resolveConflict, type Wanted } from '../api/conflict'
import type { Account } from '../api/queries'

export const canEdit = (account?: Pick<Account, 'level' | 'closed'>) =>
  !!account && !account.closed && (account.level === 'edit' || account.level === 'holder')

export type Action = 'confirm' | 'clear' | 'unclear' | 'cancel' | 'restore'

const wanted: Record<Action, Wanted> = {
  confirm: { state: 'posted' },
  clear: { cleared: true },
  unclear: { cleared: false },
  cancel: { state: 'cancelled' },
  restore: { state: 'posted' },
}

/** On the version the person saw. Never forced on a newer one, unless that already holds what was asked. */
export async function transition(space: string, o: Operation, action: Action) {
  try {
    await api.POST('/spaces/{space}/operations/{id}/{action}', {
      params: { path: { space, id: o.id, action } },
      body: { version: o.version },
    })
  } catch (error) {
    if (!(error instanceof ApiError) || !error.current) throw error
    if (!resolveConflict(wanted[action], o, error.current).done) throw new ApiError(409, 'changed_meanwhile')
  }
}
