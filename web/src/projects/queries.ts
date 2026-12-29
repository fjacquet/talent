import { api } from '../api/client'
import type { components } from '../api/schema'
import { D } from '../money/money'

export type Project = components['schemas']['Project']

export const projectsQuery = (space: string) => ({
  queryKey: ['projects', space],
  queryFn: async () => (await api.GET('/spaces/{space}/projects', { params: { path: { space } } })).data!.projects,
})

/** What is left once the planned is paid too, and how much of the amount is spent; nothing without figures. */
export function standing({ amount, spent, planned }: Pick<Project, 'amount' | 'spent' | 'planned'>) {
  if (!spent || !planned) return undefined
  const left = new D(amount.amount).minus(spent.amount).minus(planned.amount)
  return { left, share: Math.max(new D(spent.amount).div(amount.amount).toNumber(), 0) }
}
