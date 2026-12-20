import type { ComponentType } from "react";

import type { SectionPreviewIdBySource } from "@/sources";
import {
  DatasetPreview,
  type DatasetEntityFilter,
} from "@/sources/shared/DatasetPreview";

type StackOverflowPreviewSection = {
  // Plural noun for the pagination footer and messages.
  itemsLabel: string;
  // The dashboard's date range covers the time column: it spans the
  // questions' creation times only.
  dateBounds?: true;
};

// Every Stack Overflow dataset (backend architecture.md §4.5, §9.2); the
// section ID is the dataset's name.
const sections: Record<
  SectionPreviewIdBySource["stackoverflow"],
  StackOverflowPreviewSection
> = {
  questions: { itemsLabel: "questions", dateBounds: true },
  answers: { itemsLabel: "answers" },
  comments: { itemsLabel: "comments" },
  tags: { itemsLabel: "tags" },
  users: { itemsLabel: "users" },
};

// Questions carry their tags in `tag_names`, and answers and comments their
// question's; the filter keeps the rows whose tags contain the chosen
// dashboard entity (a tag, by name).
const tagFilter: DatasetEntityFilter = {
  label: "Tag",
  allOptionLabel: "All tags",
  appliesTo: (columns) => columns.has("tag_names"),
  toColumns: (tag) => ({ tag_names: tag }),
};

function sectionComponent(
  id: string,
  { itemsLabel, dateBounds }: StackOverflowPreviewSection,
): ComponentType {
  // One component per section, so switching sections remounts the preview
  // with fresh filters, sort and cursors.
  function StackOverflowPreviewSection() {
    return (
      <DatasetPreview
        idPrefix={`stackoverflow-preview-${id}`}
        platform="stackoverflow"
        dataset={id}
        entityFilter={tagFilter}
        dateBoundsFromDashboard={dateBounds}
        itemsLabel={itemsLabel}
        emptyStateMessage={`No ${itemsLabel} found for the selected filters.`}
        loadErrorMessage={`Failed to load ${itemsLabel}.`}
      />
    );
  }
  StackOverflowPreviewSection.displayName = `StackOverflowPreview(${id})`;
  return StackOverflowPreviewSection;
}

export const stackoverflowPreviewModules = Object.fromEntries(
  Object.entries(sections).map(([id, section]) => [
    id,
    sectionComponent(id, section),
  ]),
) as Record<SectionPreviewIdBySource["stackoverflow"], ComponentType>;
