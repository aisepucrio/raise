import type { Collection } from "@/data";
import {
  collectionDay,
  describeCreationWindow,
  type CollectionDescriber,
} from "@/sources/shared/CollectShared";

type JiraParameters = {
  site?: string;
  projects?: string[];
  issue_types?: string[];
  created_since?: string;
  created_until?: string;
  since?: string;
  commits?: boolean;
};

function JiraCollectionTargets({ collection }: { collection: Collection }) {
  const { site, projects } = collection.parameters as JiraParameters;
  const host = (site ?? "").replace(/^https?:\/\//, "");
  return <>{`${host}: ${(projects ?? []).join(", ")}`}</>;
}

// A `jira` collection: its site and project keys, and e.g. "issues (Bug)
// created from 2024-01-01; linked commits".
export const jiraCollectionDescriber: CollectionDescriber = {
  Targets: JiraCollectionTargets,
  describeScope: (collection) => {
    const params = collection.parameters as JiraParameters;
    const { issue_types, since, commits } = params;
    let issues = describeCreationWindow(
      issue_types?.length ? `issues (${issue_types.join(", ")})` : "issues",
      params,
    );
    if (since) issues += ` updated since ${collectionDay(since)}`;
    return commits ? `${issues}; linked commits` : issues;
  },
};
