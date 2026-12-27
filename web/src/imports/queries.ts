import { queryOptions, useInfiniteQuery } from '@tanstack/react-query'
import { api, ApiError } from '../api/client'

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
