'use client';

import { type QueryClient, useMutation, useQueryClient } from '@tanstack/react-query';
import type { AiKeyStatus } from '@/lib/api/contract';
import { recKeys } from '@/lib/api/endpoints/recommendations';
import { settingsApi, settingsKeys } from '@/lib/api/endpoints/settings';
import { systemKeys } from '@/lib/api/endpoints/system';

/**
 * Set and remove the Anthropic key (PLAN §6 "The Anthropic key"; #287). It
 * applies at once, so everything that says whether the AI features are on
 * follows: the usage, For You and the Ask entries, and /status. The mutation
 * stays pending until they have.
 */

const applyKey = (queryClient: QueryClient, status: AiKeyStatus) => {
  queryClient.setQueryData(settingsKeys.aiKey, status);
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: settingsKeys.aiUsage }),
    queryClient.invalidateQueries({ queryKey: recKeys.home }),
    queryClient.invalidateQueries({ queryKey: systemKeys.status }),
  ]);
};

/**
 * Its variable is a function that reads the field, not the key: TanStack
 * keeps a mutation's variables in its cache, and the key mustn't stay in
 * the page once it's sent. Clear the field when it's saved.
 */
export function useSaveAiKey() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (readKey: () => string) => settingsApi.putAiKey(readKey()),
    gcTime: 0,
    onSuccess: (status) => applyKey(queryClient, status),
    // No answer (a timeout) doesn't mean it wasn't saved
    onError: () => void queryClient.invalidateQueries({ queryKey: settingsKeys.aiKey }),
  });
}

/** Back to the key in the server's .env, if there is one. */
export function useRemoveAiKey() {
  const queryClient = useQueryClient();
  return useMutation({ mutationFn: settingsApi.deleteAiKey, onSuccess: (status) => applyKey(queryClient, status) });
}
