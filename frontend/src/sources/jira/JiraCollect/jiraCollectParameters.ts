import { toApiSince, toApiUntil, type JiraCollectionParameters } from "@/data";

// Jira project keys: a letter, then letters, digits or underscores (the
// API's check, platform/jira/platform.go).
const PROJECT_KEY_RE = /^[A-Za-z][A-Za-z0-9_]*$/;

export function isJiraProjectKey(value: string) {
  return PROJECT_KEY_RE.test(value);
}

// A Jira Cloud site as the API takes it, `https://<host>` in lower case,
// from a host, a URL, or an Atlassian site name ("your-org" →
// https://your-org.atlassian.net). Returns null for anything else. The API
// checks the host against JIRA_HOSTS.
export function normalizeJiraSite(input: string): string | null {
  let value = input.trim();
  if (!value) return null;
  if (/^[a-z0-9][a-z0-9-]*$/i.test(value)) value = `${value}.atlassian.net`;
  if (!/^https?:\/\//i.test(value)) value = `https://${value}`;
  try {
    const url = new URL(value);
    if (!url.hostname.includes(".")) return null;
    return `https://${url.hostname.toLowerCase()}`;
  } catch {
    return null;
  }
}

// "Bug, Story ,, Task" → ["Bug", "Story", "Task"], without duplicates.
export function parseIssueTypes(input: string): string[] {
  const types: string[] = [];
  for (const raw of input.split(",")) {
    const type = raw.trim();
    if (type && !types.includes(type)) types.push(type);
  }
  return types;
}

export type JiraCollectOptions = {
  // Comma-separated issue types; empty for every type.
  issueTypes: string;
  commits: boolean;
  // Inclusive `YYYY-MM-DD` days from date inputs; empty when unset.
  createdFrom: string;
  createdTo: string;
  updatedSince: string;
};

// Builds a `jira` collection's parameters. Optional fields are left out
// when unset.
export function buildJiraCollectionParameters(
  site: string,
  projects: readonly string[],
  options: JiraCollectOptions,
): JiraCollectionParameters {
  const issueTypes = parseIssueTypes(options.issueTypes);
  const createdSince = toApiSince(options.createdFrom);
  const createdUntil = toApiUntil(options.createdTo);
  const since = toApiSince(options.updatedSince);
  return {
    site: normalizeJiraSite(site) ?? site.trim(),
    projects: projects.map((key) => key.toUpperCase()),
    ...(issueTypes.length > 0 ? { issue_types: issueTypes } : {}),
    ...(createdSince ? { created_since: createdSince } : {}),
    ...(createdUntil ? { created_until: createdUntil } : {}),
    ...(since ? { since } : {}),
    ...(options.commits ? { commits: true } : {}),
  };
}
