import { describe, expect, it } from "vitest";
import { parseJiraUrl, parseStackOverflowTagUrl } from "./parseCollectUrl";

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
