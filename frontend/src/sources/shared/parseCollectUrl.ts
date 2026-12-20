const ALLOWED_GITHUB_HOSTS = new Set(["github.com", "www.github.com"]);
const GITHUB_OWNER_RE = /^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$/;
const GITHUB_REPO_RE = /^[A-Za-z0-9._-]+$/;

function isValidGithubOwnerRepo(owner: string, repo: string): boolean {
  if (!owner || !repo) return false;
  if (repo === "." || repo === "..") return false;
  return GITHUB_OWNER_RE.test(owner) && GITHUB_REPO_RE.test(repo);
}

/**
 * Extracts "owner/repo" from any supported GitHub URL, including HTTPS/HTTP
 * repository URLs, issue/PR/tree/blob links, SSH/SCP clone URLs, and
 * protocol-less github.com URLs. Rejects unrelated domains and unsupported
 * subdomains (e.g. notgithub.com, gist.github.com).
 */
export function parseGithubUrl(input: string): string | null {
  const trimmed = input.trim();
  if (!trimmed) return null;

  // SCP-style SSH clone URL: git@github.com:owner/repo(.git)
  const scpMatch = trimmed.match(/^git@([^:/\s]+):(.+)$/i);
  if (scpMatch) {
    const host = scpMatch[1].toLowerCase();
    if (!ALLOWED_GITHUB_HOSTS.has(host)) return null;
    const parts = scpMatch[2].split("/").filter(Boolean);
    if (parts.length < 2) return null;
    const owner = parts[0];
    const repo = parts[1].replace(/\.git$/i, "");
    return isValidGithubOwnerRepo(owner, repo) ? `${owner}/${repo}` : null;
  }

  // Must either have a scheme or start with an explicit allowed GitHub host.
  const hasScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(trimmed);
  if (
    !hasScheme &&
    !/^(?:www\.)?github\.com\//i.test(trimmed)
  ) {
    return null;
  }

  try {
    const withProtocol = hasScheme ? trimmed : `https://${trimmed}`;
    const url = new URL(withProtocol);
    if (!["http:", "https:", "ssh:"].includes(url.protocol.toLowerCase())) {
      return null;
    }
    if (!ALLOWED_GITHUB_HOSTS.has(url.hostname.toLowerCase())) return null;

    const parts = url.pathname.split("/").filter(Boolean);
    if (parts.length < 2) return null;

    const owner = parts[0];
    const repo = parts[1].replace(/\.git$/i, "");
    return isValidGithubOwnerRepo(owner, repo) ? `${owner}/${repo}` : null;
  } catch {
    return null;
  }
}

/**
 * Parses user input from the GitHub Collect modal: accepts either a valid
 * GitHub URL (via `parseGithubUrl`) or a plain `owner/repo` shorthand.
 * Never falls back to manual `owner/repo` parsing for inputs that look like
 * URLs, SSH remotes, or hostnames (e.g. `https://notgithub.com/a/b` or
 * `notgithub.com/a`).
 */
export function parseGithubRepositoryInput(input: string): string | null {
  const trimmed = input.trim();
  if (!trimmed) return null;

  const fromUrl = parseGithubUrl(trimmed);
  if (fromUrl) return fromUrl;

  // Reject anything that looks like a URL, SSH spec, or domain/host path so
  // invalid URLs never fall back to manual owner/repo parsing.
  if (
    trimmed.includes("://") ||
    trimmed.includes("@") ||
    trimmed.includes(":") ||
    trimmed.startsWith("/")
  ) {
    return null;
  }

  const normalized = trimmed.replace(/\/+$/, "");
  const parts = normalized.split("/");
  if (parts.length !== 2) return null;

  const [owner, rawRepo] = parts;
  // A dot in the first segment indicates a hostname (e.g. notgithub.com/repo)
  // rather than a GitHub username/organization (which cannot contain dots).
  if (owner.includes(".")) return null;

  const repo = rawRepo.replace(/\.git$/i, "");
  return isValidGithubOwnerRepo(owner, repo) ? `${owner}/${repo}` : null;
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
