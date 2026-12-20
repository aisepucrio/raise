import type { ComponentType } from "react";
import type { PlatformId } from "@/data";
import type { SectionPreviewIdBySource, SourceId } from "./index";
import type { CollectionDescriber } from "./shared/CollectShared";
import GithubCollect from "./github/GithubCollect";
import GithubOverview from "./github/GithubOverview";
import GithubRepositories from "./github/GithubRepositories";
import { gitCollectionDescriber } from "./github/githubCollections";
import { githubPreviewModules } from "./github/GithubPreview/index";
import JiraCollect from "./jira/JiraCollect";
import JiraOverview from "./jira/JiraOverview";
import JiraProjects from "./jira/JiraProjects";
import { jiraCollectionDescriber } from "./jira/jiraCollections";
import { jiraPreviewModules } from "./jira/JiraPreview";
import StackOverflowCollect from "./stackoverflow/StackOverflowCollect";
import StackOverflowOverview from "./stackoverflow/StackOverflowOverview";
import StackOverflowTags from "./stackoverflow/StackOverflowTags";
import { stackoverflowCollectionDescriber } from "./stackoverflow/stackoverflowCollections";
import { stackoverflowPreviewModules } from "./stackoverflow/StackOverflowPreview";

// maps each sourceId for modules of UI of overview, Collect and the entities
// page (what the source mines from: repositories, projects, tags; titled by
// sourceEntityLabels). `collections` describes, on the Jobs page,
// the collections the source starts, by backend platform (GitHub starts `git`
// collections).
type SourceUiModuleSet = {
  collect: ComponentType;
  overview: ComponentType;
  entities: ComponentType;
  collections: Partial<Record<PlatformId, CollectionDescriber>>;
};

export const sourceUiModules: Record<SourceId, SourceUiModuleSet> = {
  github: {
    collect: GithubCollect,
    overview: GithubOverview,
    entities: GithubRepositories,
    collections: { git: gitCollectionDescriber },
  },
  jira: {
    collect: JiraCollect,
    overview: JiraOverview,
    entities: JiraProjects,
    collections: { jira: jiraCollectionDescriber },
  },
  stackoverflow: {
    collect: StackOverflowCollect,
    overview: StackOverflowOverview,
    entities: StackOverflowTags,
    collections: { stackoverflow: stackoverflowCollectionDescriber },
  },
};

// Every source's collection describers, by the platform of the collection.
export const collectionDescribers: Partial<
  Record<PlatformId, CollectionDescriber>
> = Object.assign(
  {},
  ...Object.values(sourceUiModules).map((m) => m.collections),
);

// maps each sourceId for modules of preview for sectionPreview.
type SourcePreviewUiModuleSet = {
  [S in SourceId]: Record<SectionPreviewIdBySource[S], ComponentType>;
};

export const sourceSectionPreviewUiModules: SourcePreviewUiModuleSet = {
  github: githubPreviewModules,
  jira: jiraPreviewModules,
  stackoverflow: stackoverflowPreviewModules,
};
