import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useSyncExternalStore } from 'react'
import type { components } from './schema'
import i18n from 'i18next'
import { short, type ShortLanguage } from '../i18n'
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
  select: naming[short(i18n.language)],
})

/** The names to settle, and how many the known names lack. */
export const learntQuery = (space: string) => ({
  queryKey: ['learnt', space],
  queryFn: async () => (await api.GET('/spaces/{space}/learnt-names', { params: { path: { space } } })).data!,
})

/** The starting categories in one language; what the family renamed stays as it is. */
export const named = (language: ShortLanguage) => (list: Category[]): Category[] =>
  list.map((c) => ({ ...c, name: c.names?.[language] ?? c.name }))
// One function per language: a query selects again only when the function is another.
const naming = { fr: named('fr'), en: named('en'), de: named('de'), it: named('it') }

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

/** A write that is refused, perhaps as changed meanwhile: what is shown is read again. */
export function useRenewing() {
  const refresh = useRefresh()
  return <T>(asked: Promise<T>) =>
    asked.catch((error: unknown) => {
      void refresh()
      throw error
    })
}

/** After a change: a change to one thing shows in many figures, so all are asked for again. */
export const useRefresh = () => {
  const queries = useQueryClient()
  return async () => {
    const before = document.activeElement
    await queries.invalidateQueries()
    // Once the screen is redrawn: the focus of what has gone falls on the page, and the place with it.
    requestAnimationFrame(() => {
      if (before && !before.isConnected && document.activeElement === document.body) {
        document.querySelector<HTMLElement>('main h1')?.focus({ preventScroll: true })
      }
    })
  }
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
