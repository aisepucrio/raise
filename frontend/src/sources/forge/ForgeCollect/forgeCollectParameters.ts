import {
  toApiSince,
  toApiUntil,
  type Credential,
  type EnrichRequest,
  type ForgeResource,
  type GitCollectionParameters,
} from "@/data";
import { forges, type ForgeId, type ForgeResourceOption } from "../forges";
import { repositoryUrl, type RepositoryRef } from "../parseRepositoryInput";

// What a collection of a forge's repositories can mine. `git_commits` and
// `git_diffs` come from the repository itself (cloned locally, no token
// needed); the rest are the forge's resources, which need its credential
// (backend README, Mining repositories).
export type ForgeCollectType = "git_commits" | "git_diffs" | ForgeResource;

export type ForgeCollectDates = {
  // Inclusive `YYYY-MM-DD` days from date inputs; empty when unset.
  createdFrom: string;
  createdTo: string;
  updatedSince: string;
};

// The forge's resources among the selected types, in the order it lists them.
export function selectedResources(
  forge: ForgeId,
  types: readonly ForgeCollectType[],
): ForgeResourceOption[] {
  return forges[forge].resources.filter(({ id }) => types.includes(id));
}

// Builds a `git` collection, enriched by the forge only when one of its
// resources is selected, so a commits-only collection needs no token.
// Repositories are sent as URLs; the API registers unknown ones and matches
// known ones. Diffs are mined with the commits, so they send `commits` too.
// Every repository must be on `forge`: the API rejects mixed collections.
export function buildForgeCollectionParameters(
  forge: ForgeId,
  repositories: readonly RepositoryRef[],
  types: readonly ForgeCollectType[],
  dates: ForgeCollectDates,
): GitCollectionParameters {
  const resources = selectedResources(forge, types);
  const isDated = resources.some((r) => r.dated);
  const isUpdatable = resources.some((r) => r.updatable);
  const createdSince = isDated ? toApiSince(dates.createdFrom) : undefined;
  const createdUntil = isDated ? toApiUntil(dates.createdTo) : undefined;
  const since = isUpdatable ? toApiSince(dates.updatedSince) : undefined;
  const request: EnrichRequest = {
    resources: resources.map(({ id }) => id),
    ...(createdSince ? { created_since: createdSince } : {}),
    ...(createdUntil ? { created_until: createdUntil } : {}),
    ...(since ? { since } : {}),
  };

  return {
    urls: repositories.map(repositoryUrl),
    ...(types.includes("git_commits") || types.includes("git_diffs")
      ? { commits: true }
      : {}),
    ...(types.includes("git_diffs") ? { diffs: true } : {}),
    ...(resources.length > 0 ? { enrich: { [forge]: request } } : {}),
  };
}

// The hosts among `hosts` that no credential works for. A GitLab token only
// works on its own instance (`base_url`, gitlab.com by default).
export function hostsWithoutCredential(
  forge: ForgeId,
  hosts: readonly string[],
  credentials: readonly Pick<Credential, "public">[],
): string[] {
  if (forge !== "gitlab") return credentials.length > 0 ? [] : [...hosts];
  const covered = new Set(
    credentials.map(({ public: fields }) =>
      (fields?.base_url || "https://gitlab.com")
        .trim()
        .toLowerCase()
        .replace(/^https:\/\//, "")
        .replace(/\/+$/, ""),
    ),
  );
  return hosts.filter((host) => !covered.has(host));
}
