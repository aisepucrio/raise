import type { QueryClient } from "@tanstack/react-query";
import { queryKeys } from "./keys";

// Reloads collection queries after actions that start/cancel collections.
export function invalidateCollectionQueries(queryClient: QueryClient) {
  return queryClient.invalidateQueries({ queryKey: queryKeys.collections.all });
}

// Reloads mined data after a collection starts or settles or data is
// removed, so dashboards, previews and every platform's lists show it.
export function invalidateMinedDataQueries(queryClient: QueryClient) {
  return queryClient.invalidateQueries({ queryKey: queryKeys.mined.all });
}
