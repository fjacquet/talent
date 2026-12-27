import { api } from '../api/client'
import type { components } from '../api/schema'

export type Budget = components['schemas']['Budget']
export type BudgetLine = components['schemas']['BudgetLine']
export type Goal = components['schemas']['Goal']

export const budgetsQuery = (space: string, date: string) => ({
  queryKey: ['budgets', space, date],
  queryFn: async () => (await api.GET('/spaces/{space}/budgets', { params: { path: { space }, query: { date } } })).data!.budgets,
})

export const goalsQuery = (space: string) => ({
  queryKey: ['goals', space],
  queryFn: async () => (await api.GET('/spaces/{space}/goals', { params: { path: { space } } })).data!.goals,
})
