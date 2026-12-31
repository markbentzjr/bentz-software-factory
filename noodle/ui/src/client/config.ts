import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { fetchConfig, setDefaultModel } from "./api";
import type { ConfigDefaults, ModelSelectionResult } from "./types";

const CONFIG_KEY = ["config"] as const;

export function useConfig() {
  return useQuery<ConfigDefaults>({
    queryKey: CONFIG_KEY,
    queryFn: fetchConfig,
    staleTime: 60_000,
    refetchInterval: 5000,
  });
}

export function useSetDefaultModel() {
  const queryClient = useQueryClient();
  return useMutation<ModelSelectionResult, Error, string>({
    mutationFn: setDefaultModel,
    onSuccess: (result) => {
      queryClient.setQueryData<ConfigDefaults>(CONFIG_KEY, (current) =>
        current
          ? {
              ...current,
              model: result.model,
              fallbacks: result.fallbacks,
              temporary_override: result.temporary_override,
            }
          : undefined,
      );
    },
  });
}
