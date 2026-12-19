import type { PlatformId } from "../../api/endpoints";
import type { Repository } from "../collections/collectionTypes";
import type { DataPart } from "../shared";

// One kind of data mined for a repository (GET /api/repositories/{id}/data).
export type RepositoryDataPart = DataPart;

export type RepositoryRemote = {
  platform: PlatformId;
  owner: string;
  name: string;
};

export type RepositoryData = {
  repository: Repository & {
    remotes: RepositoryRemote[];
    mirror_last_synced_at?: string;
    created_at: string;
  };
  // Git's parts first, then each forge's that hosts the repository.
  parts: RepositoryDataPart[];
};
