import { describe, expect, it } from "vitest";
import type { DataPart } from "@/data";
import {
  buildRemovePartMessage,
  resolveDestructiveBlockReason,
} from "./DataManagement";

describe("resolveDestructiveBlockReason", () => {
  it("blocks when data failed to load or is refreshing", () => {
    expect(
      resolveDestructiveBlockReason({
        isError: true,
        isFetching: false,
        hasData: true,
      }),
    ).toMatch(/couldn't be loaded/i);

    expect(
      resolveDestructiveBlockReason({
        isError: false,
        isFetching: true,
        hasData: true,
      }),
    ).toMatch(/refreshing/i);

    expect(
      resolveDestructiveBlockReason({
        isError: false,
        isFetching: false,
        hasData: false,
      }),
    ).toMatch(/refreshing/i);
  });

  it("allows destructive actions when data is loaded and idle", () => {
    expect(
      resolveDestructiveBlockReason({
        isError: false,
        isFetching: false,
        hasData: true,
      }),
    ).toBeNull();
  });
});

describe("buildRemovePartMessage", () => {
  it.each([
    ["metadata", "Stars, forks and languages."],
    ["issues", "Issues with comments and timeline events."],
    [
      "pull_requests",
      "Pull requests with commits, reviews and review comments.",
    ],
    ["commits", "Commit authors and pull request links."],
    ["releases", "Releases with their assets."],
  ])("shows the API description for GitHub %s", (key, description) => {
    const part: DataPart = {
      platform: "github",
      key,
      label: key,
      description,
      item_count: 1,
      shared_count: 0,
      last_mined_at: null,
    };
    expect(
      buildRemovePartMessage(part, "github.com/org/repo", "forks"),
    ).toContain(description);
  });

  it("includes platform, host/path, cascade note, and retained shared count", () => {
    const part: DataPart = {
      platform: "git",
      key: "commits",
      label: "Commits",
      description: "Mined history",
      item_count: 1200,
      shared_count: 35,
      last_mined_at: null,
    };

    const message = buildRemovePartMessage(
      part,
      "github.com/spf13/cobra",
      "other repositories",
      "Removing Git commits also removes their changed files, file diffs, branches, tags, and any forge commit data for this repository.",
    );

    expect(message).toContain('Git "Commits" (1,200)');
    expect(message).toContain("github.com/spf13/cobra");
    expect(message).toContain("also removes their changed files");
    expect(message).toContain(
      "35 that other repositories also contain will be kept",
    );
  });
});
