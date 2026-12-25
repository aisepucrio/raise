import type { SourceUiModuleSet } from "@/sources/registry";
import ForgeCollect from "./ForgeCollect";
import { ForgeOverview } from "./ForgeOverview";
import { ForgeRepositories } from "./ForgeRepositories";
import type { ForgeId } from "./forges";
import { gitCollectionDescriber } from "./gitCollections";

// A forge's screens. Overview and Repositories are one component per forge,
// so switching forges starts them with fresh filters. Collect is the same
// component for all, so it keeps what was entered for each.
export function forgeUiModules(forge: ForgeId): SourceUiModuleSet {
  function Overview() {
    return <ForgeOverview forge={forge} />;
  }
  function Entities() {
    return <ForgeRepositories forge={forge} />;
  }
  return {
    collect: ForgeCollect,
    overview: Overview,
    entities: Entities,
    collections: { git: gitCollectionDescriber },
  };
}
