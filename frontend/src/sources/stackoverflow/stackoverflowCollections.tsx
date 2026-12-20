import type { Collection } from "@/data";
import {
  collectionDay,
  describeCreationWindow,
  type CollectionDescriber,
} from "@/sources/shared/CollectShared";

type StackOverflowParameters = {
  tags?: string[];
  created_since?: string;
  created_until?: string;
  since?: string;
  users?: boolean;
};

function StackOverflowCollectionTargets({
  collection,
}: {
  collection: Collection;
}) {
  const { tags } = collection.parameters as StackOverflowParameters;
  return <>{`tags: ${(tags ?? []).join(", ")}`}</>;
}

// A `stackoverflow` collection: its tags, and e.g. "questions bumped since
// 2025-06-01; user profiles".
export const stackoverflowCollectionDescriber: CollectionDescriber = {
  Targets: StackOverflowCollectionTargets,
  describeScope: (collection) => {
    const params = collection.parameters as StackOverflowParameters;
    let questions = describeCreationWindow("questions", params);
    if (params.since)
      questions += ` bumped since ${collectionDay(params.since)}`;
    return params.users ? `${questions}; user profiles` : questions;
  },
};
