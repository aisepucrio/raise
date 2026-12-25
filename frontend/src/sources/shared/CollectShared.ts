import type { ComponentType } from "react";
import type { NavigateFunction } from "react-router-dom";

import { toast } from "@/components/toast";
import { getQueryErrorMessage, type Collection } from "@/data";
import { sourceLabels, type SourceId } from "@/sources";

export type RunCollectWithFeedbackParams = {
  execute: () => Promise<unknown>;
  successDescription?: string;
  errorFallbackMessage?: string;
  source: SourceId;
  navigate: NavigateFunction;
  // What to do once started, instead of going to the Jobs page.
  onStarted?: () => void;
};

// Checks whether a string exists in the list, ignoring case, to avoid visual duplicates.
export function containsItemIgnoreCase(
  list: readonly string[],
  value: string,
): boolean {
  const normalizedValue = value.toLowerCase();

  for (const currentItem of list) {
    const normalizedCurrentItem = currentItem.toLowerCase();

    if (normalizedCurrentItem === normalizedValue) {
      return true;
    }
  }

  return false;
}

// Executes collection with default success/error feedback.
export async function runCollectWithFeedback({
  execute,
  successDescription,
  errorFallbackMessage,
  source,
  navigate,
  onStarted,
}: RunCollectWithFeedbackParams): Promise<void> {
  const sourceLabel = sourceLabels[source];

  try {
    await execute();

    toast.success(undefined, {
      description:
        successDescription ?? `${sourceLabel} collection started successfully.`,
    });
    if (onStarted) onStarted();
    else navigate(`/jobs?source=${source}`);
  } catch (error) {
    const message = getQueryErrorMessage(
      error,
      errorFallbackMessage ?? `Failed to start ${sourceLabel} collection.`,
    );
    toast.error(undefined, { description: message });
  }
}

// How a source describes the collections it starts, on the Jobs page.
export type CollectionDescriber = {
  // What a collection covers (repositories, a site's projects, tags). A
  // component, so it can load names the parameters only refer to by ID.
  Targets: ComponentType<{ collection: Collection }>;
  // What it mines, in words, e.g. "issues created from 2024-01-01; linked
  // commits".
  describeScope: (collection: Collection) => string;
};

// Day of an RFC 3339 timestamp, for scope descriptions.
export const collectionDay = (value: string) => value.slice(0, 10);

// "questions created from 2024-01-01 created before 2025-01-01" for a
// collection's creation window (created_until is exclusive).
export function describeCreationWindow(
  noun: string,
  {
    created_since,
    created_until,
  }: { created_since?: string; created_until?: string },
) {
  let out = noun;
  if (created_since) out += ` created from ${collectionDay(created_since)}`;
  if (created_until) out += ` created before ${collectionDay(created_until)}`;
  return out;
}
