import { describe, expect, it } from "vitest";

import type { RepositoryRef } from "../parseRepositoryInput";
import {
  buildForgeCollectionParameters,
  hostsWithoutCredential,
} from "./forgeCollectParameters";

const cobra: RepositoryRef = {
  forge: "github",
  host: "github.com",
  path: "spf13/cobra",
};
const cli: RepositoryRef = {
  forge: "gitlab",
  host: "gitlab.com",
  path: "gitlab-org/cli",
};

const noDates = { createdFrom: "", createdTo: "", updatedSince: "" };

describe("buildForgeCollectionParameters", () => {
  it("sends no GitHub enrichment for a commits-only collection", () => {
    expect(
      buildForgeCollectionParameters(
        "github",
        [cobra],
        ["git_commits"],
        noDates,
      ),
    ).toEqual({ urls: ["https://github.com/spf13/cobra"], commits: true });
  });

  it("sends commits with diffs, since diffs are mined with them", () => {
    expect(
      buildForgeCollectionParameters("github", [cobra], ["git_diffs"], noDates),
    ).toEqual({
      urls: ["https://github.com/spf13/cobra"],
      commits: true,
      diffs: true,
    });
  });

  it("sends only the selected GitHub resources, metadata included only if picked", () => {
    expect(
      buildForgeCollectionParameters("github", [cobra], ["issues"], noDates),
    ).toEqual({
      urls: ["https://github.com/spf13/cobra"],
      enrich: { github: { resources: ["issues"] } },
    });
  });

  it("maps the dates to the creation window and updated-since", () => {
    expect(
      buildForgeCollectionParameters(
        "github",
        [cobra],
        ["git_commits", "issues", "releases"],
        {
          createdFrom: "2024-01-01",
          createdTo: "2024-12-31",
          updatedSince: "2025-06-01",
        },
      ),
    ).toEqual({
      urls: ["https://github.com/spf13/cobra"],
      commits: true,
      enrich: {
        github: {
          resources: ["issues", "releases"],
          created_since: "2024-01-01T00:00:00Z",
          created_until: "2025-01-01T00:00:00Z",
          since: "2025-06-01T00:00:00Z",
        },
      },
    });
  });

  it("drops dates that don't apply to the selected resources", () => {
    // Releases can't be filtered by update time; metadata by neither.
    expect(
      buildForgeCollectionParameters(
        "github",
        [cobra],
        ["metadata", "releases"],
        {
          createdFrom: "",
          createdTo: "",
          updatedSince: "2025-06-01",
        },
      ).enrich?.github,
    ).toEqual({ resources: ["metadata", "releases"] });
    expect(
      buildForgeCollectionParameters("github", [cobra], ["metadata"], {
        createdFrom: "2024-01-01",
        createdTo: "",
        updatedSince: "",
      }).enrich?.github,
    ).toEqual({ resources: ["metadata"] });
  });

  it("enriches GitLab repositories from GitLab, with its own resources only", () => {
    expect(
      buildForgeCollectionParameters(
        "gitlab",
        [cli],
        // GitHub-only types can't reach a GitLab collection.
        ["git_commits", "merge_requests", "pull_requests", "releases"],
        {
          createdFrom: "2024-01-01",
          createdTo: "",
          updatedSince: "2025-06-01",
        },
      ),
    ).toEqual({
      urls: ["https://gitlab.com/gitlab-org/cli"],
      commits: true,
      enrich: {
        gitlab: {
          resources: ["merge_requests"],
          created_since: "2024-01-01T00:00:00Z",
          since: "2025-06-01T00:00:00Z",
        },
      },
    });
  });
});

describe("hostsWithoutCredential", () => {
  it("matches GitLab tokens to their own instance", () => {
    const hosts = ["gitlab.com", "gitlab.example.edu"];
    expect(hostsWithoutCredential("gitlab", hosts, [])).toEqual(hosts);
    expect(hostsWithoutCredential("gitlab", hosts, [{ public: {} }])).toEqual([
      "gitlab.example.edu",
    ]);
    expect(
      hostsWithoutCredential("gitlab", hosts, [
        { public: { base_url: "https://GitLab.example.edu/" } },
      ]),
    ).toEqual(["gitlab.com"]);
  });

  it("takes any GitHub token for GitHub", () => {
    expect(hostsWithoutCredential("github", ["github.com"], [])).toEqual([
      "github.com",
    ]);
    expect(
      hostsWithoutCredential("github", ["github.com"], [{ public: {} }]),
    ).toEqual([]);
  });
});
