import { api } from '../api/client'

export const claimsQuery = (space: string, all = false) => ({
  queryKey: ['claims', space, all],
  queryFn: async () =>
    (await api.GET('/spaces/{space}/claims', { params: { path: { space }, query: all ? { all: 'true' as const } : {} } })).data!,
})

export const operationClaimsQuery = (space: string, id: string) => ({
  queryKey: ['claims', space, 'operation', id],
  queryFn: async () => (await api.GET('/spaces/{space}/operations/{id}/claims', { params: { path: { space, id } } })).data!,
})
