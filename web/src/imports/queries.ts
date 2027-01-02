import { queryOptions, useInfiniteQuery, type QueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../api/client'
import type { Outcome, Preview, Reason } from './model'

/** The preview that waits, or null. It is only asked anew on purpose: its digest names what is shown. */
export const previewQuery = (space: string) =>
  queryOptions({
    queryKey: ['import', space, 'preview'],
    queryFn: async () => {
      try {
        return (await api.GET('/spaces/{space}/imports/preview', { params: { path: { space } } })).data!
      } catch (error) {
        if (error instanceof ApiError && error.status === 404) return null
        throw error
      }
    },
    staleTime: Infinity,
    refetchOnMount: 'always',
    refetchOnWindowFocus: false,
  })

export const importsQuery = (space: string) =>
  queryOptions({
    queryKey: ['imports', space],
    queryFn: async () => (await api.GET('/spaces/{space}/imports', { params: { path: { space } } })).data!.imports,
  })

/** The rows of the preview, the latest day first, a hundred at a time. */
export const useRows = (space: string, preview: string, decision?: 'new' | 'link' | 'check' | 'known' | 'ignored' | 'rejected' | 'doubt') =>
  useInfiniteQuery({
    queryKey: ['import', space, 'rows', preview, decision ?? 'all'],
    initialPageParam: '',
    queryFn: async ({ pageParam }) => {
      const query = { order: 'date' as const, ...(decision && { decision }), ...(pageParam && { cursor: pageParam }) }
      return (await api.GET('/spaces/{space}/imports/preview/rows', { params: { path: { space }, query } })).data!
    },
    getNextPageParam: (last) => last.next_cursor,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })

export const historyQuery = (space: string) =>
  queryOptions({
    queryKey: ['history', space],
    queryFn: async () => (await api.GET('/spaces/{space}/history', { params: { path: { space } } })).data!.accounts,
    refetchOnMount: 'always',
  })

/** Writes the preview as shown. A lost answer says nothing: the list of imports does. */
export async function commitImport(queries: QueryClient, space: string, preview: Preview, compared = false): Promise<Outcome> {
  const params = { path: { space } }
  // Said after the import with its reason: what the bank did not book, or had no amount.
  const reasons: Partial<Record<Reason, number>> = {}
  let cursor: string | undefined
  if (preview.counts?.ignored) {
    do {
      const query = { decision: 'ignored' as const, ...(cursor && { cursor }) }
      const page = (await api.GET('/spaces/{space}/imports/preview/rows', { params: { ...params, query } })).data!
      for (const r of page.rows) if (r.reason) reasons[r.reason] = (reasons[r.reason] ?? 0) + 1
      cursor = page.next_cursor
    } while (cursor)
  }
  try {
    const { data } = await api.POST('/spaces/{space}/imports/preview/commit', { params, body: { digest: preview.digest!, compared } })
    return { result: data!, taken: { ...data!, file_name: preview.file_name! }, reasons }
  } catch (failure) {
    if (failure instanceof ApiError && failure.code === 'preview_changed') throw failure
    const list = await queries.fetchQuery({ ...importsQuery(space), staleTime: 0 }).catch(() => undefined)
    const found = list?.find((i) => i.id === preview.id)
    if (!found) throw failure
    return { taken: found, reasons }
  }
}
