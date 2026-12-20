import { useRef, useState } from "react";

import { CollectFormModal } from "@/components/collect";
import { FormInput } from "@/components/form";
import { InlineErrorAlert } from "@/components/inline-error-alert";
import { SelectionButton } from "@/components/selection-button";
import { containsItemIgnoreCase } from "@/sources/shared/CollectShared";
import { parseJiraUrl } from "@/sources/shared/parseCollectUrl";
import { isJiraProjectKey, normalizeJiraSite } from "./jiraCollectParameters";

type JiraCollectModalProps = {
  open: boolean;
  // The form's site, if one is chosen; a URL of another site is refused.
  site: string;
  projects: readonly string[];
  // Keys of the site's projects Raise already has, to pick without typing.
  knownProjects: readonly string[];
  isKnownProjectsLoading?: boolean;
  knownProjectsError?: string | null;
  isRetryingKnownProjects?: boolean;
  onRetryKnownProjects?: () => void;
  onClose: () => void;
  // `site` is set when the project was given as a URL and the form has no
  // site yet.
  onAddProject: (key: string, site?: string) => void;
};

// Adds a project by key, or by any Jira URL of it (board, backlog, issue),
// which also sets the form's site.
export default function JiraCollectModal({
  open,
  site,
  projects,
  knownProjects,
  isKnownProjectsLoading = false,
  knownProjectsError = null,
  isRetryingKnownProjects = false,
  onRetryKnownProjects,
  onClose,
  onAddProject,
}: JiraCollectModalProps) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [input, setInput] = useState("");
  const [error, setError] = useState<string | null>(null);
  const currentSite = normalizeJiraSite(site);
  const pickable = knownProjects.filter(
    (key) => !containsItemIgnoreCase(projects, key),
  );

  // Clears the draft when the modal closes (adjusting state during render,
  // not in an effect, avoids an extra render with the stale draft).
  const [wasOpen, setWasOpen] = useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (!open) {
      setInput("");
      setError(null);
    }
  }

  function add(key: string, fromSite?: string) {
    if (containsItemIgnoreCase(projects, key)) {
      setError("Project already added.");
      return;
    }
    onAddProject(key.toUpperCase(), fromSite);
    setError(null);
    onClose();
  }

  function handleConfirm() {
    const value = input.trim();
    const parsed = parseJiraUrl(value);
    if (parsed) {
      if (currentSite && parsed.site !== currentSite) {
        setError(
          `That project is on ${parsed.site.replace("https://", "")}, and a collection covers one site (${currentSite.replace("https://", "")}). Collect it separately.`,
        );
        return;
      }
      add(parsed.key, currentSite ? undefined : parsed.site);
      return;
    }
    if (!isJiraProjectKey(value)) {
      setError(
        "Type a project key (e.g. PROJ) or paste a Jira URL of the project.",
      );
      return;
    }
    add(value);
  }

  return (
    <CollectFormModal
      open={open}
      onClose={onClose}
      title="Add project"
      subtitle="Type its key, or paste any Jira URL of it: a board, backlog or issue."
      initialFocusRef={inputRef}
      onConfirm={handleConfirm}
    >
      <FormInput
        id="jira-collect-project-input"
        ref={inputRef}
        label="Project"
        value={input}
        onChange={(event) => {
          setInput(event.target.value);
          if (error) setError(null);
        }}
        placeholder="PROJ or https://your-org.atlassian.net/browse/PROJ-123"
        error={error ?? undefined}
      />

      {currentSite || knownProjectsError || isKnownProjectsLoading ? (
        <div className="mt-4 space-y-2">
          <p className="text-xs font-semibold text-(--color-secondary)">
            Or pick one of this site's projects already in Raise
          </p>

          {isKnownProjectsLoading ? (
            <p
              role="status"
              aria-live="polite"
              className="text-xs text-(--color-secondary-muted)"
            >
              Loading known projects…
            </p>
          ) : knownProjectsError ? (
            <InlineErrorAlert
              variant="compact"
              message={`${knownProjectsError} You can still type a project key or paste a URL above.`}
              onRetry={onRetryKnownProjects}
              isRetrying={isRetryingKnownProjects}
            />
          ) : knownProjects.length === 0 ? (
            <p className="text-xs text-(--color-secondary-muted)">
              No projects from this site in Raise yet.
            </p>
          ) : pickable.length === 0 ? (
            <p className="text-xs text-(--color-secondary-muted)">
              All projects from this site already in Raise have been added.
            </p>
          ) : (
            <div className="flex max-h-40 flex-wrap gap-2 overflow-auto">
              {pickable.map((key) => (
                <SelectionButton
                  key={key}
                  size="sm"
                  fullWidth={false}
                  pressed={false}
                  text={key}
                  onPressedChange={() => add(key)}
                />
              ))}
            </div>
          )}
        </div>
      ) : null}
    </CollectFormModal>
  );
}
