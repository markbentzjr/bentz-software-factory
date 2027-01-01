import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { addModelAgent, fetchConfig, removeModelAgent, updateModelAssignment } from "./api";
import type {
  ConfigDefaults,
  ModelAssignmentStatus,
  ModelAssignmentUpdate,
  ModelRole,
} from "./types";

const CONFIG_KEY = ["config"] as const;

export function useConfig() {
  return useQuery<ConfigDefaults>({
    queryKey: CONFIG_KEY,
    queryFn: fetchConfig,
    staleTime: 60_000,
    refetchInterval: 5000,
  });
}

function applyAssignments(assignments: ModelAssignmentStatus[]) {
  return (current: ConfigDefaults | undefined) =>
    current
      ? {
          ...current,
          model_assignments: assignments,
        }
      : undefined;
}

export function useUpdateModelAssignment() {
  const queryClient = useQueryClient();
  return useMutation<
    ModelAssignmentStatus[],
    Error,
    { role: ModelRole; update: ModelAssignmentUpdate }
  >({
    mutationFn: ({ role, update }) => updateModelAssignment(role, update),
    onSuccess: (assignments) => {
      queryClient.setQueryData<ConfigDefaults>(CONFIG_KEY, applyAssignments(assignments));
    },
  });
}

export function useAddModelAgent() {
  const queryClient = useQueryClient();
  return useMutation<ModelAssignmentStatus[], Error, void>({
    mutationFn: () => addModelAgent(),
    onSuccess: (assignments) => {
      queryClient.setQueryData<ConfigDefaults>(CONFIG_KEY, applyAssignments(assignments));
    },
  });
}

export function useRemoveModelAgent() {
  const queryClient = useQueryClient();
  return useMutation<ModelAssignmentStatus[], Error, { role: ModelRole }>({
    mutationFn: ({ role }) => removeModelAgent(role),
    onSuccess: (assignments) => {
      queryClient.setQueryData<ConfigDefaults>(CONFIG_KEY, applyAssignments(assignments));
    },
  });
}
