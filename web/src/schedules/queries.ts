import { useQuery } from '@tanstack/react-query'
import { api } from '../api/client'

type Page<T> = { operations: T[]; next_cursor?: string }

/** All pages of a list: the newest come first, so what was cut would be what is most late. */
export async function everyPage<T>(read: (cursor?: string) => Promise<Page<T>>) {
  const operations: T[] = []
  let cursor: string | undefined
  do {
    const page: Page<T> = await read(cursor)
    operations.push(...page.operations)
    cursor = page.next_cursor
  } while (cursor)
  return { operations }
}

/** Every planned operation that one reads. Under `operations`: kept without network with the copy. */
export const usePlanned = (space: string) =>
  useQuery({
    queryKey: ['operations', space, 'planned'],
    queryFn: () =>
      everyPage(
        async (cursor) =>
          (
            await api.GET('/spaces/{space}/operations', {
              params: { path: { space }, query: { state: 'planned', limit: 500, ...(cursor && { cursor }) } },
            })
          ).data!,
      ),
  })

export const useRegulars = (space: string) =>
  useQuery({
    queryKey: ['regulars', space],
    queryFn: async () => (await api.GET('/spaces/{space}/regulars', { params: { path: { space } } })).data!,
  })
