import { useQuery } from '@tanstack/react-query'
import { api } from '../api/client'

/** Every planned operation that one reads. Under `operations`: kept without network with the copy. */
export const usePlanned = (space: string) =>
  useQuery({
    queryKey: ['operations', space, 'planned'],
    queryFn: async () =>
      (await api.GET('/spaces/{space}/operations', { params: { path: { space }, query: { state: 'planned', limit: 500 } } })).data!,
  })
