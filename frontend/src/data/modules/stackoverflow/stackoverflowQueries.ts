import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { invalidateMinedDataQueries } from "../../query/invalidation";
import { queryKeys } from "../../query/keys";
import type { HookQueryOptions } from "../shared";
import { stackoverflowService } from "./stackoverflowService";

export function useStackOverflowTagsQuery(options?: HookQueryOptions) {
  return useQuery({
    queryKey: queryKeys.stackoverflow.tags(),
    enabled: options?.enabled,
    queryFn: ({ signal }) => stackoverflowService.listTags({ signal }),
  });
}

export function useStackOverflowTagDataQuery(tag: string | null) {
  return useQuery({
    queryKey: queryKeys.stackoverflow.tagData(tag ?? ""),
    enabled: tag !== null,
    queryFn: ({ signal }) =>
      stackoverflowService.getTagData(tag ?? "", { signal }),
  });
}

// Removing data changes every dashboard, preview and tag list.
export function useRemoveStackOverflowTagDataMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ tag, key }: { tag: string; key: string }) =>
      stackoverflowService.removeTagPart(tag, key),
    onSuccess: (data, { tag }) => {
      queryClient.setQueryData(queryKeys.stackoverflow.tagData(tag), data);
      return invalidateMinedDataQueries(queryClient);
    },
  });
}

export function useDeleteStackOverflowTagMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (tag: string) => stackoverflowService.deleteTag(tag),
    onSuccess: (_, tag) => {
      queryClient.removeQueries({
        queryKey: queryKeys.stackoverflow.tagData(tag),
      });
      return invalidateMinedDataQueries(queryClient);
    },
  });
}
