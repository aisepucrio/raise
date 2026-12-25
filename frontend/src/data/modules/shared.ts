// Types and helpers shared across modules (services and queries).

import type { PlatformId } from "../api/endpoints";

export type RequestOptions = {
  signal?: AbortSignal;
};

export type DashboardGraphInterval = "day" | "week" | "month" | "year";

export type DashboardEntity = {
  id: string;
  name: string;
};

// Lightweight option used by query hooks to enable/disable calls.
// One kind of mined data that an admin can review and remove on its own: a
// part of a repository, a Jira project or a Stack Overflow tag
// (platform.DataPart).
export type DataPart = {
  platform: PlatformId;
  // Unique within the platform; names the part in the remove request.
  key: string;
  label: string;
  // What it holds, and what removing it also removes.
  description: string;
  item_count: number;
  // Items other repositories (forks), projects or tags also contain;
  // removing the part keeps them for those.
  shared_count: number;
  last_mined_at: string | null;
};

export type HookQueryOptions = {
  enabled?: boolean;
};

// Date-input bounds (`YYYY-MM-DD`) for the date filters.
export type DateBounds = {
  minDate?: string;
  maxDate?: string;
};

// ==> API contracts shared by every platform (backend architecture.md §9).

// huma's error body (RFC 9457 problem details).
export type ApiErrorBody = {
  title?: string;
  status?: number;
  detail?: string;
  errors?: { message?: string; location?: string; value?: unknown }[];
};

// Dashboard filters: `entity` is a repository ID for git, github and gitlab
// (git also takes a forge's ID, for the repositories it hosts); `since` is
// inclusive and `until` exclusive (RFC 3339).
export type DashboardFilter = {
  entity?: string;
  since?: string;
  until?: string;
};

export type DashboardGraphFilter = DashboardFilter & {
  interval: DashboardGraphInterval;
};

export type DashboardCard = {
  key: string;
  label: string;
  type: "integer" | "number" | "timestamp" | "text";
  value: number | string | null;
  windowed: boolean;
};

export type Dashboard = {
  platform: string;
  entity: DashboardEntity | null;
  entities: DashboardEntity[];
  cards: DashboardCard[];
  last_mined_at: string | null;
};

export type DashboardSeries = {
  key: string;
  label: string;
  values: number[];
};

export type DashboardGraph = {
  key: string;
  label: string;
  cumulative: boolean;
  series: DashboardSeries[];
};

export type DashboardGraphs = {
  platform: string;
  entity: DashboardEntity | null;
  interval: DashboardGraphInterval;
  buckets: string[];
  graphs: DashboardGraph[];
};

export type DashboardDateRange = {
  platform: string;
  entity: DashboardEntity | null;
  first_at: string | null;
  last_at: string | null;
};

// Converts `<input type="date">` values (YYYY-MM-DD, inclusive on both ends
// in the UI) to the API's window: since at the start of the first day, until
// at the start of the day after the last (exclusive), both in UTC.
export function toApiSince(date: string): string | undefined {
  return date ? `${date}T00:00:00Z` : undefined;
}

export function toApiUntil(date: string): string | undefined {
  if (!date) return undefined;
  const next = new Date(`${date}T00:00:00Z`);
  if (Number.isNaN(next.getTime())) return undefined;
  next.setUTCDate(next.getUTCDate() + 1);
  return next.toISOString().replace(".000Z", "Z");
}

// UTC calendar date of an RFC 3339 timestamp, for date inputs.
function toUtcDate(value: string | null | undefined): string | undefined {
  if (!value) return undefined;
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime())
    ? undefined
    : parsed.toISOString().slice(0, 10);
}

// Merges the date ranges of several platforms into date-input bounds.
export function mergeDateRanges(
  ranges: readonly (DashboardDateRange | undefined)[],
): DateBounds {
  const firsts = ranges
    .map((r) => toUtcDate(r?.first_at))
    .filter(Boolean) as string[];
  const lasts = ranges
    .map((r) => toUtcDate(r?.last_at))
    .filter(Boolean) as string[];
  return {
    minDate: firsts.length ? firsts.sort()[0] : undefined,
    maxDate: lasts.length ? lasts.sort()[lasts.length - 1] : undefined,
  };
}
