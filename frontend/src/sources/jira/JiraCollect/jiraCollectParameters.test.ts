import { describe, expect, it } from "vitest";

import {
  buildJiraCollectionParameters,
  isJiraProjectKey,
  normalizeJiraSite,
  parseIssueTypes,
} from "./jiraCollectParameters";

const none = {
  issueTypes: "",
  commits: false,
  createdFrom: "",
  createdTo: "",
  updatedSince: "",
};

describe("normalizeJiraSite", () => {
  it("expands an Atlassian site name", () => {
    expect(normalizeJiraSite("your-org")).toBe(
      "https://your-org.atlassian.net",
    );
  });
  it("accepts a host or URL, keeping only the lower-case host", () => {
    expect(normalizeJiraSite("Your-Org.atlassian.net")).toBe(
      "https://your-org.atlassian.net",
    );
    expect(
      normalizeJiraSite("https://your-org.atlassian.net/browse/PROJ-1"),
    ).toBe("https://your-org.atlassian.net");
  });
  it("rejects empty or invalid input", () => {
    expect(normalizeJiraSite("  ")).toBeNull();
    expect(normalizeJiraSite("not a site")).toBeNull();
  });
});

describe("parseIssueTypes and isJiraProjectKey", () => {
  it("splits, trims and deduplicates issue types", () => {
    expect(parseIssueTypes("Bug, Story ,, Bug,Task")).toEqual([
      "Bug",
      "Story",
      "Task",
    ]);
  });
  it("checks project keys like the API", () => {
    expect(isJiraProjectKey("PROJ_2")).toBe(true);
    expect(isJiraProjectKey("2PROJ")).toBe(false);
    expect(isJiraProjectKey("PR-1")).toBe(false);
  });
});

describe("buildJiraCollectionParameters", () => {
  it("sends only the site and projects by default", () => {
    expect(
      buildJiraCollectionParameters("your-org", ["proj", "OPS"], none),
    ).toEqual({
      site: "https://your-org.atlassian.net",
      projects: ["PROJ", "OPS"],
    });
  });

  it("sends issue types, the creation window (until exclusive), since and commits", () => {
    expect(
      buildJiraCollectionParameters(
        "https://your-org.atlassian.net",
        ["PROJ"],
        {
          issueTypes: "Bug, Story",
          commits: true,
          createdFrom: "2024-01-01",
          createdTo: "2024-12-31",
          updatedSince: "2025-06-01",
        },
      ),
    ).toEqual({
      site: "https://your-org.atlassian.net",
      projects: ["PROJ"],
      issue_types: ["Bug", "Story"],
      created_since: "2024-01-01T00:00:00Z",
      created_until: "2025-01-01T00:00:00Z",
      since: "2025-06-01T00:00:00Z",
      commits: true,
    });
  });
});
