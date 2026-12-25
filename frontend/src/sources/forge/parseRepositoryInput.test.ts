import { describe, expect, it } from "vitest";

import { forgeOfHost, resolveForgeHosts } from "./forges";
import {
  isSameRepository,
  parseRepositoryInput,
  parseRepositoryUrl,
  repositoryLabel,
  repositoryUrl,
} from "./parseRepositoryInput";

const hosts = {
  github: ["github.com"],
  gitlab: ["gitlab.com", "gitlab.example.edu"],
};

const parse = (input: string) => parseRepositoryUrl(input, hosts);
const github = (path: string) => ({
  forge: "github",
  host: "github.com",
  path,
});
const gitlab = (path: string, host = "gitlab.com") => ({
  forge: "gitlab",
  host,
  path,
});

describe("parseRepositoryUrl", () => {
  it.each([
    "https://github.com/facebook/react",
    "http://www.github.com/facebook/react/",
    "  https://github.com/facebook/react.git  ",
    "https://github.com/facebook/react/issues/123",
    "https://github.com/facebook/react/pull/456",
    "https://github.com/facebook/react/tree/main",
    "https://github.com/facebook/react/releases/tag/v1.0.0",
    "github.com/facebook/react/issues/1",
    "www.github.com/facebook/react",
    "git@github.com:facebook/react.git",
    "ssh://git@github.com/facebook/react.git",
  ])("reads %s as a GitHub repository", (input) => {
    expect(parse(input)).toEqual(github("facebook/react"));
  });

  it.each([
    "https://gitlab.com/gitlab-org/api/client-go",
    "https://gitlab.com/gitlab-org/api/client-go.git",
    "https://gitlab.com/gitlab-org/api/client-go/-/issues/12",
    "https://gitlab.com/gitlab-org/api/client-go/-/merge_requests/3/diffs",
    "https://gitlab.com/gitlab-org/api/client-go/-/tree/main/examples?ref=x",
    "gitlab.com/gitlab-org/api/client-go",
    "git@gitlab.com:gitlab-org/api/client-go.git",
    "ssh://git@gitlab.com/gitlab-org/api/client-go.git",
  ])("reads %s as a GitLab repository, with its subgroups", (input) => {
    expect(parse(input)).toEqual(gitlab("gitlab-org/api/client-go"));
  });

  it("recognises self-managed GitLab hosts", () => {
    expect(parse("https://GitLab.Example.edu/lab/tool/-/issues")).toEqual(
      gitlab("lab/tool", "gitlab.example.edu"),
    );
  });

  it.each([
    "",
    "facebook/react",
    "https://github.com/owner",
    "https://gitlab.com/group",
    "https://gitlab.com/groups/gitlab-org/api",
    "https://gitlab.com/explore/projects",
    "https://notgithub.com/owner/repo",
    "https://github.com.evil.com/owner/repo",
    "https://gist.github.com/owner/repo",
    "https://gitlab.other.org/owner/repo",
    "git@notgithub.com:owner/repo.git",
    "ftp://github.com/owner/repo",
  ])("rejects %j", (input) => {
    expect(parse(input)).toBeNull();
  });
});

describe("parseRepositoryInput", () => {
  it("reads a bare path as a repository of the current forge", () => {
    expect(parseRepositoryInput("owner/my.repo_1", "github", hosts)).toEqual(
      github("owner/my.repo_1"),
    );
    expect(parseRepositoryInput("group/sub/project", "gitlab", hosts)).toEqual(
      gitlab("group/sub/project"),
    );
  });

  it("lets a URL's host decide the forge, whatever the current one", () => {
    expect(
      parseRepositoryInput("https://gitlab.com/a/b", "github", hosts),
    ).toEqual(gitlab("a/b"));
    expect(
      parseRepositoryInput("https://github.com/a/b", "gitlab", hosts),
    ).toEqual(github("a/b"));
  });

  it("never falls back to a path for invalid URLs or domains", () => {
    for (const forge of ["github", "gitlab"] as const) {
      for (const input of [
        "https://notgithub.com/owner/repo",
        "notgithub.com/owner/repo",
        "notgithub.com/repo",
        "https://gist.github.com/a/b",
        "git@bitbucket.org:a/b.git",
        "owner/..",
        "owner//repo",
        "/owner/repo",
        "owner",
        " ",
      ]) {
        expect(parseRepositoryInput(input, forge, hosts)).toBeNull();
      }
    }
    expect(parseRepositoryInput("a/b/c", "github", hosts)).toBeNull();
  });
});

describe("repository references", () => {
  const ref = parse("https://gitlab.example.edu/Lab/tool")!;

  it("name the host only when it isn't the forge's default", () => {
    expect(repositoryLabel(ref, hosts)).toBe("gitlab.example.edu/Lab/tool");
    expect(repositoryLabel(parse("https://gitlab.com/a/b")!, hosts)).toBe(
      "a/b",
    );
    expect(repositoryUrl(ref)).toBe("https://gitlab.example.edu/Lab/tool");
  });

  it("compare ignoring case, per host", () => {
    expect(isSameRepository(ref, { ...ref, path: "lab/Tool" })).toBe(true);
    expect(isSameRepository(ref, { ...ref, host: "gitlab.com" })).toBe(false);
  });
});

describe("forge hosts", () => {
  it("come from the API, or the public instances until it answers", () => {
    expect(resolveForgeHosts(undefined)).toEqual({
      github: ["github.com"],
      gitlab: ["gitlab.com"],
    });
    expect(
      resolveForgeHosts([
        { id: "gitlab", hosts: ["gitlab.example.edu"] },
        { id: "jira", hosts: [] },
      ]).gitlab,
    ).toEqual(["gitlab.example.edu"]);
  });

  it("list repositories of unknown hosts under GitHub", () => {
    expect(forgeOfHost("gitlab.example.edu", hosts)).toBe("gitlab");
    expect(forgeOfHost("bitbucket.org", hosts)).toBe("github");
  });
});
