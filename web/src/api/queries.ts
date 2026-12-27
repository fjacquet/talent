import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useSyncExternalStore } from 'react'
import type { components } from './schema'
import { api } from './client'

export type Account = components['schemas']['Account']
export type Category = components['schemas']['Category']

// Without a space id in the key, another person's figures could show for a moment after a change of space.
export const accountsQuery = (space: string) => ({
  queryKey: ['accounts', space],
  queryFn: async () => (await api.GET('/spaces/{space}/accounts', { params: { path: { space } } })).data!,
})

export const categoriesQuery = (space: string) => ({
  queryKey: ['categories', space],
  queryFn: async () => (await api.GET('/spaces/{space}/categories', { params: { path: { space } } })).data!.categories,
})

export const membersQuery = (space: string) => ({
  queryKey: ['members', space],
  queryFn: async () => (await api.GET('/spaces/{space}/members', { params: { path: { space } } })).data!.members,
})

/** The accounts and categories that name what an operation shows, by id. */
export function useBooks(space: string) {
  const accounts = useQuery(accountsQuery(space))
  const categories = useQuery(categoriesQuery(space))
  return {
    queries: [accounts, categories],
    books: accounts.data &&
      categories.data && {
        accounts: new Map(accounts.data.accounts.map((a) => [a.id, a])),
        categories: new Map(categories.data.map((c) => [c.id, c])),
      },
  }
}

/** After a change: a change to one thing shows in many figures, so all are asked for again. */
export const useRefresh = () => {
  const queries = useQueryClient()
  return () => queries.invalidateQueries()
}

/** Whether something on screen could not be asked for again and so may be old, and how to try again. */
export function useStale() {
  const queries = useQueryClient()
  const stale = useSyncExternalStore(
    (changed) => queries.getQueryCache().subscribe(changed),
    () => queries.getQueryCache().findAll({ type: 'active' }).some((q) => q.state.data !== undefined && q.state.status === 'error'),
  )
  return { stale, retry: () => queries.refetchQueries({ type: 'active' }) }
}
