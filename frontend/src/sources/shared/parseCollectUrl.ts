/**
 * Extracts "owner/repo" from any github.com URL, including sub-path URLs
 * like issues, pull requests, or tree links.
 * Returns null if the input is not a recognisable GitHub URL.
 */
export function parseGithubUrl(input: string): string | null {
  const trimmed = input.trim();
  if (!trimmed.toLowerCase().includes("github.com")) return null;

  try {
    const withProtocol = /^https?:\/\//i.test(trimmed)
      ? trimmed
      : `https://${trimmed}`;
    const url = new URL(withProtocol);
    if (!url.hostname.toLowerCase().endsWith("github.com")) return null;

    const parts = url.pathname.split("/").filter(Boolean);
    if (parts.length < 2) return null;

    const repo = parts[1].replace(/\.git$/i, "");
    return `${parts[0]}/${repo}`;
  } catch {
    return null;
  }
}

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
