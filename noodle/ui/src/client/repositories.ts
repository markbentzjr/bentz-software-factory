import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { fetchRepositories, rescanRepositoryIssues, setRepositorySelection } from "./api";
import type {
  RepositoryRescanResult,
  RepositorySelectionChange,
  RepositorySettings,
} from "./types";

const REPOSITORIES_KEY: readonly ["repositories"] = ["repositories"];

export function useRepositories() {
  return useQuery<RepositorySettings>({
    queryKey: REPOSITORIES_KEY,
    queryFn: fetchRepositories,
    staleTime: 5000,
    refetchInterval: 10_000,
  });
}

export function useSetRepositorySelection() {
  const queryClient = useQueryClient();
  return useMutation<RepositorySettings, Error, RepositorySelectionChange>({
    mutationFn: setRepositorySelection,
    onSuccess: (settings) => {
      queryClient.setQueryData(REPOSITORIES_KEY, settings);
    },
  });
}

export function useRescanRepositoryIssues() {
  return useMutation<RepositoryRescanResult, Error, string>({
    mutationFn: rescanRepositoryIssues,
  });
}
