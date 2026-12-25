import { SelectionButton } from "@/components/selection-button";
import { forges, type ForgeId } from "../forges";
import type { ForgeCollectType } from "./forgeCollectParameters";

type CollectOption = {
  id: ForgeCollectType;
  label: string;
};

// Mined from a local clone: needs no token.
const REPOSITORY_OPTIONS: readonly CollectOption[] = [
  { id: "git_commits", label: "Commits (history, branches, tags)" },
  // Implies commits; the API mines diffs with them.
  { id: "git_diffs", label: "File diffs (with the commits; large)" },
];

export type ForgeCollectTypesSectionProps = {
  forge: ForgeId;
  selectedTypes: readonly ForgeCollectType[];
  onSelectedTypesChange: (types: ForgeCollectType[]) => void;
};

function OptionGroup({
  title,
  options,
  selectedTypes,
  onToggle,
}: {
  title: string;
  options: readonly CollectOption[];
  selectedTypes: readonly ForgeCollectType[];
  onToggle: (type: ForgeCollectType) => void;
}) {
  return (
    <div className="space-y-2">
      <h4 className="text-sm font-semibold text-(--color-secondary)">
        {title}
      </h4>
      <div className="grid gap-2 sm:grid-cols-2">
        {options.map(({ id, label }) => (
          <SelectionButton
            key={id}
            size="sm"
            pressed={selectedTypes.includes(id)}
            text={label}
            onPressedChange={() => onToggle(id)}
          />
        ))}
      </div>
    </div>
  );
}

// What to mine, grouped by where it comes from. Every option is optional; at
// least one must be picked. Only the options of the repositories' own forge are
// offered. The page warns when they lack a token.
export function ForgeCollectTypesSection({
  forge,
  selectedTypes,
  onSelectedTypesChange,
}: ForgeCollectTypesSectionProps) {
  // Fetched from the forge's API: needs its token under Credentials.
  const { label: forgeLabel, resources } = forges[forge];
  const allOptions: readonly CollectOption[] = [
    ...REPOSITORY_OPTIONS,
    ...resources,
  ];
  const allSelected = allOptions.every(({ id }) => selectedTypes.includes(id));

  function handleToggle(type: ForgeCollectType) {
    onSelectedTypesChange(
      selectedTypes.includes(type)
        ? selectedTypes.filter((current) => current !== type)
        : [...selectedTypes, type],
    );
  }

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="space-y-1">
          <h3 className="text-sm font-semibold text-(--color-secondary)">
            What to collect
          </h3>
          <p className="text-xs text-(--color-secondary-muted)">
            Pick at least one. Running a collection again only adds what's new.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <span className="inline-flex min-h-9 items-center rounded-md border border-(--color-secondary-soft) px-2.5 py-1 text-xs font-medium text-(--color-secondary-muted)">
            {selectedTypes.length} selected
          </span>
          <SelectionButton
            size="sm"
            fullWidth={false}
            pressed={allSelected}
            text={allSelected ? "Clear all" : "Select all"}
            onPressedChange={(nextPressed) =>
              onSelectedTypesChange(
                nextPressed ? allOptions.map(({ id }) => id) : [],
              )
            }
          />
        </div>
      </div>

      <div className="space-y-4 rounded-lg border border-(--color-secondary-soft) p-3">
        <OptionGroup
          title="From the git repository"
          options={REPOSITORY_OPTIONS}
          selectedTypes={selectedTypes}
          onToggle={handleToggle}
        />
        {/* Keyed by forge, so switching fades the new options in. */}
        <div
          key={forge}
          className="animate-in duration-300 fade-in motion-reduce:animate-none"
        >
          <OptionGroup
            title={`From ${forgeLabel}`}
            options={resources}
            selectedTypes={selectedTypes}
            onToggle={handleToggle}
          />
        </div>
      </div>
    </section>
  );
}
