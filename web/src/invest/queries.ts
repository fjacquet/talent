import { api } from '../api/client'
import type { components } from '../api/schema'

export type Position = components['schemas']['Position']
export type Holding = components['schemas']['HoldingDetail']
export type Trade = components['schemas']['Trade']
export type Kind = components['schemas']['TradeInput']['kind']

export const portfolioQuery = (space: string, id: string) => ({
  queryKey: ['portfolio', space, id],
  queryFn: async () => (await api.GET('/spaces/{space}/accounts/{id}/portfolio', { params: { path: { space, id } } })).data!.positions,
})

export const allPositionsQuery = (space: string) => ({
  queryKey: ['portfolio', space],
  queryFn: async () => (await api.GET('/spaces/{space}/portfolio', { params: { path: { space } } })).data!,
})

export const holdingQuery = (space: string, id: string) => ({
  queryKey: ['holding', space, id],
  queryFn: async () => (await api.GET('/spaces/{space}/holdings/{id}', { params: { path: { space, id } } })).data!,
})
