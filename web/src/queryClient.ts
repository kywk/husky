import { QueryClient } from '@tanstack/react-query'

export function createQueryClient() {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0, networkMode: 'always' },
      mutations: { retry: false, gcTime: 0, networkMode: 'always' },
    },
  })
  client.setQueryDefaults(['flowDraft'], { gcTime: Infinity })
  return client
}
