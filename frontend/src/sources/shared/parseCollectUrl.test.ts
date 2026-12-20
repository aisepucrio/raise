import { describe, expect, it } from "vitest";
import {
  parseGithubRepositoryInput,
  parseGithubUrl,
  parseJiraUrl,
  parseStackOverflowTagUrl,
} from "./parseCollectUrl";

// ── parseGithubUrl ────────────────────────────────────────────────────────────

describe("parseGithubUrl", () => {
  it("returns owner/repo from a plain repo URL", () => {
    expect(parseGithubUrl("https://github.com/facebook/react")).toBe(
      "facebook/react",
    );
  });
  it("supports www.github.com and HTTP URLs", () => {
    expect(parseGithubUrl("https://www.github.com/facebook/react")).toBe(
      "facebook/react",
    );
    expect(parseGithubUrl("http://github.com/facebook/react")).toBe(
      "facebook/react",
    );
  });
  it("returns owner/repo from an issues URL", () => {
    expect(parseGithubUrl("https://github.com/facebook/react/issues/123")).toBe(
      "facebook/react",
    );
  });
  it("returns owner/repo from a pull request URL", () => {
    expect(parseGithubUrl("https://github.com/facebook/react/pull/456")).toBe(
      "facebook/react",
    );
  });
  it("returns owner/repo from a tree URL", () => {
    expect(parseGithubUrl("https://github.com/facebook/react/tree/main")).toBe(
      "facebook/react",
    );
  });
  it("returns owner/repo from a protocol-less github.com URL", () => {
    expect(parseGithubUrl("github.com/facebook/react/issues/1")).toBe(
      "facebook/react",
    );
    expect(parseGithubUrl("www.github.com/facebook/react")).toBe(
      "facebook/react",
    );
  });
  it("returns null for plain owner/repo text", () => {
    expect(parseGithubUrl("facebook/react")).toBeNull();
  });
  it("returns null for non-GitHub URLs and lookalike domains", () => {
    expect(parseGithubUrl("https://gitlab.com/facebook/react")).toBeNull();
    expect(parseGithubUrl("https://notgithub.com/owner/repo")).toBeNull();
    expect(parseGithubUrl("notgithub.com/owner/repo")).toBeNull();
    expect(parseGithubUrl("https://evil-github.com/owner/repo")).toBeNull();
    expect(parseGithubUrl("https://github.com.evil.com/owner/repo")).toBeNull();
  });
  it("returns null for unsupported GitHub subdomains", () => {
    expect(parseGithubUrl("https://gist.github.com/owner/repo")).toBeNull();
    expect(
      parseGithubUrl("https://api.github.com/repos/owner/repo"),
    ).toBeNull();
    expect(
      parseGithubUrl("https://raw.githubusercontent.com/owner/repo/main/a"),
    ).toBeNull();
  });
  it("returns null for empty string", () => {
    expect(parseGithubUrl("")).toBeNull();
  });
  it("strips .git suffix from HTTPS and SSH clone URLs", () => {
    expect(parseGithubUrl("https://github.com/owner/repo.git")).toBe(
      "owner/repo",
    );
    expect(parseGithubUrl("git@github.com:owner/repo.git")).toBe("owner/repo");
    expect(parseGithubUrl("ssh://git@github.com/owner/repo.git")).toBe(
      "owner/repo",
    );
  });
  it("rejects SSH clone URLs for unrelated hosts", () => {
    expect(parseGithubUrl("git@notgithub.com:owner/repo.git")).toBeNull();
    expect(parseGithubUrl("ssh://git@notgithub.com/owner/repo.git")).toBeNull();
  });
  it("returns null for owner-only URL (no repo segment)", () => {
    expect(parseGithubUrl("https://github.com/owner")).toBeNull();
  });
  it("handles trailing slash on repo URL", () => {
    expect(parseGithubUrl("https://github.com/owner/repo/")).toBe("owner/repo");
  });
  it("returns owner/repo from a releases URL", () => {
    expect(
      parseGithubUrl("https://github.com/owner/repo/releases/tag/v1.0.0"),
    ).toBe("owner/repo");
  });
  it("trims surrounding whitespace", () => {
    expect(parseGithubUrl("  https://github.com/owner/repo  ")).toBe(
      "owner/repo",
    );
  });
});

// ── parseGithubRepositoryInput ────────────────────────────────────────────────

describe("parseGithubRepositoryInput", () => {
  it("accepts plain owner/repo and valid GitHub URLs", () => {
    expect(parseGithubRepositoryInput("facebook/react")).toBe("facebook/react");
    expect(parseGithubRepositoryInput("owner/my.repo_1")).toBe(
      "owner/my.repo_1",
    );
    expect(parseGithubRepositoryInput("https://github.com/spf13/cobra")).toBe(
      "spf13/cobra",
    );
    expect(parseGithubRepositoryInput("git@github.com:spf13/cobra.git")).toBe(
      "spf13/cobra",
    );
  });

  it("never falls back to manual owner/repo for invalid URLs or domains", () => {
    expect(
      parseGithubRepositoryInput("https://notgithub.com/owner/repo"),
    ).toBeNull();
    expect(parseGithubRepositoryInput("notgithub.com/owner/repo")).toBeNull();
    expect(parseGithubRepositoryInput("notgithub.com/repo")).toBeNull();
    expect(
      parseGithubRepositoryInput("https://gist.github.com/a/b"),
    ).toBeNull();
    expect(parseGithubRepositoryInput("git@gitlab.com:a/b.git")).toBeNull();
    expect(parseGithubRepositoryInput("owner/..")).toBeNull();
  });
});

// ── parseJiraUrl ──────────────────────────────────────────────────────────────

describe("parseJiraUrl", () => {
  const site = "https://your-org.atlassian.net";
  it("extracts site and key from a board URL", () => {
    expect(
      parseJiraUrl(
        "https://your-org.atlassian.net/jira/software/c/projects/PROJ/boards/3?selectedIssue=PROJ-7",
      ),
    ).toEqual({ site, key: "PROJ" });
  });
  it("extracts site and key from a backlog URL", () => {
    expect(
      parseJiraUrl(
        "https://your-org.atlassian.net/jira/software/projects/PROJ/backlogs",
      ),
    ).toEqual({ site, key: "PROJ" });
  });
  it("extracts site and key from an issue URL, upper-casing the key", () => {
    expect(
      parseJiraUrl("https://Your-Org.atlassian.net/browse/proj-42"),
    ).toEqual({
      site,
      key: "PROJ",
    });
  });
  it("extracts from a browse URL without an issue number", () => {
    expect(parseJiraUrl("https://your-org.atlassian.net/browse/PROJ")).toEqual({
      site,
      key: "PROJ",
    });
  });
  it("returns null without a protocol, a key, or any input", () => {
    expect(parseJiraUrl("your-org.atlassian.net/browse/PROJ-1")).toBeNull();
    expect(
      parseJiraUrl("https://your-org.atlassian.net/jira/dashboards"),
    ).toBeNull();
    expect(parseJiraUrl("")).toBeNull();
  });
});

describe("parseStackOverflowTagUrl", () => {
  it("extracts the tags of a tagged-questions URL", () => {
    expect(
      parseStackOverflowTagUrl(
        "https://stackoverflow.com/questions/tagged/go+rust?tab=Newest",
      ),
    ).toEqual(["go", "rust"]);
    expect(
      parseStackOverflowTagUrl("stackoverflow.com/questions/tagged/Go%20Rust"),
    ).toEqual(["go", "rust"]);
  });
  it("decodes a percent-encoded plus inside a tag", () => {
    expect(
      parseStackOverflowTagUrl(
        "https://www.stackoverflow.com/tags/c%2b%2b/info",
      ),
    ).toEqual(["c++"]);
  });
  it("returns null for other sites, paths or plain tags", () => {
    expect(
      parseStackOverflowTagUrl("https://superuser.com/questions/tagged/linux"),
    ).toBeNull();
    expect(
      parseStackOverflowTagUrl("https://stackoverflow.com/questions/123/title"),
    ).toBeNull();
    expect(parseStackOverflowTagUrl("go")).toBeNull();
    expect(parseStackOverflowTagUrl("")).toBeNull();
  });
});
