import { useQuery } from '@tanstack/react-query'
import { call } from './api'
import type { DiscoveryState } from './types'

export function useDiscovery() {
  return useQuery({
    queryKey: ['discovery'],
    queryFn: () => call<DiscoveryState>('discovery_get'),
    refetchInterval: ({ state }) => (state.data?.enabled && !state.data.ready ? 5_000 : false),
  })
}
