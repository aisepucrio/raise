import { useMemo } from "react";

import { usePlatformsQuery } from "@/data";
import { resolveForgeHosts } from "./forges";

// The hosts of each forge as the backend is configured (GITHUB_HOSTS,
// GITLAB_HOSTS), so self-managed instances are recognised too.
export function useForgeHosts() {
  const { data } = usePlatformsQuery();
  return useMemo(() => resolveForgeHosts(data), [data]);
}
