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

/** The value of the securities alone, day by day, per currency. */
export const securitiesQuery = (space: string, query: { step: 'day' | 'auto'; from?: string }) => {
  const asked = { ...query, securities: 'true' as const }
  return {
    queryKey: ['net-worth', space, asked],
    queryFn: async () => (await api.GET('/spaces/{space}/reports/net-worth', { params: { path: { space }, query: asked } })).data!,
  }
}

export const holdingQuery = (space: string, id: string) => ({
  queryKey: ['holding', space, id],
  queryFn: async () => (await api.GET('/spaces/{space}/holdings/{id}', { params: { path: { space, id } } })).data!,
})
