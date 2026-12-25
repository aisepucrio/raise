/**
 * Extracts the site and project key from a Jira Cloud URL: a board, backlog,
 * roadmap or issue link, e.g.
 * https://your-org.atlassian.net/browse/PROJ-123 →
 * { site: "https://your-org.atlassian.net", key: "PROJ" }.
 * Returns null if the input is not a Jira URL with a recognisable key.
 */
export function parseJiraUrl(
  input: string,
): { site: string; key: string } | null {
  const trimmed = input.trim();
  if (!/^https?:\/\//i.test(trimmed)) return null;

  try {
    const url = new URL(trimmed);
    const site = `https://${url.hostname.toLowerCase()}`;
    // /projects/KEY/… (boards, backlogs, roadmaps) or /browse/KEY(-123).
    const match =
      url.pathname.match(/\/projects\/([A-Z][A-Z0-9_]*)(?:\/|$)/i) ??
      url.pathname.match(/\/browse\/([A-Z][A-Z0-9_]*)(?:-\d+)?(?:\/|$)/i);
    return match ? { site, key: match[1].toUpperCase() } : null;
  } catch {
    return null;
  }
}

const ALLOWED_STACKOVERFLOW_HOSTS = new Set([
  "stackoverflow.com",
  "www.stackoverflow.com",
]);

/**
 * Extracts the tags of a Stack Overflow tag URL, lower-cased:
 * https://stackoverflow.com/questions/tagged/go+rust → ["go", "rust"], or
 * https://stackoverflow.com/tags/c%2b%2b/info → ["c++"]. Tags in a path are
 * joined by "+" or a space, and a "+" inside a tag is percent-encoded.
 * Returns null for anything else.
 */
export function parseStackOverflowTagUrl(input: string): string[] | null {
  const trimmed = input.trim();
  const hasScheme = /^https?:\/\//i.test(trimmed);
  if (!hasScheme && !/^(?:www\.)?stackoverflow\.com\//i.test(trimmed)) {
    return null;
  }
  try {
    const url = new URL(hasScheme ? trimmed : `https://${trimmed}`);
    if (!ALLOWED_STACKOVERFLOW_HOSTS.has(url.hostname.toLowerCase())) {
      return null;
    }
    const match =
      url.pathname.match(/^\/questions\/tagged\/([^/]+)/i) ??
      url.pathname.match(/^\/tags\/([^/]+)/i);
    if (!match) return null;
    const tags = match[1]
      .split(/\+|%20/i)
      .map((tag) => decodeURIComponent(tag).trim().toLowerCase())
      .filter(Boolean);
    return tags.length > 0 ? tags : null;
  } catch {
    return null;
  }
}
