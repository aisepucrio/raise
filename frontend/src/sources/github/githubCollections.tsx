import { useRepositoriesQuery, type Collection } from "@/data";
import type { CollectionDescriber } from "@/sources/shared/CollectShared";

type GitParameters = {
  url?: string;
  urls?: string[];
  repository_id?: number;
  repository_ids?: number[];
  commits?: boolean;
  diffs?: boolean;
  enrich?: Record<string, { resources?: string[] }>;
};

// A `git` collection's repositories: URLs as given, IDs by name once git's
// `repositories` dataset has loaded.
function GitCollectionTargets({ collection }: { collection: Collection }) {
  const repositoriesQuery = useRepositoriesQuery();
  const { url, urls, repository_id, repository_ids } =
    collection.parameters as GitParameters;
  const names = new Set<string>();
  for (const value of [url, ...(urls ?? [])]) {
    if (value) names.add(value.replace(/^https?:\/\//, ""));
  }
  for (const id of [repository_id, ...(repository_ids ?? [])]) {
    if (id === undefined) continue;
    const repository = repositoriesQuery.data?.find((r) => r.id === id);
    names.add(repository ? `${repository.host}/${repository.path}` : `#${id}`);
  }
  return <>{[...names].join(", ")}</>;
}

// GitHub data is an enrichment of git repositories, so the GitHub source
// starts `git` collections: "commits with diffs; github: metadata, issues".
export const gitCollectionDescriber: CollectionDescriber = {
  Targets: GitCollectionTargets,
  describeScope: (collection) => {
    const { commits, diffs, enrich } = collection.parameters as GitParameters;
    const parts: string[] = [];
    if (commits) parts.push(diffs ? "commits with diffs" : "commits");
    for (const [platform, request] of Object.entries(enrich ?? {})) {
      parts.push(`${platform}: ${(request.resources ?? []).join(", ")}`);
    }
    return parts.join("; ");
  },
};
