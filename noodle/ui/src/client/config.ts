import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { fetchConfig, setModelAssignment } from "./api";
import type { ConfigDefaults, ModelAssignmentStatus, ModelRole } from "./types";

const CONFIG_KEY = ["config"] as const;

export function useConfig() {
  return useQuery<ConfigDefaults>({
    queryKey: CONFIG_KEY,
    queryFn: fetchConfig,
    staleTime: 60_000,
    refetchInterval: 5000,
  });
}

export function useSetModelAssignment() {
  const queryClient = useQueryClient();
  return useMutation<ModelAssignmentStatus[], Error, { role: ModelRole; model: string }>({
    mutationFn: ({ role, model }) => setModelAssignment(role, model),
    onSuccess: (assignments) => {
      queryClient.setQueryData<ConfigDefaults>(CONFIG_KEY, (current) =>
        current
          ? {
              ...current,
              model_assignments: assignments,
            }
          : undefined,
      );
    },
  });
}
