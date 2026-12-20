import { describe, expect, it } from "vitest";

import {
  buildStackOverflowCollectionParameters,
  isStackOverflowTag,
  parseStackOverflowTagsInput,
} from "./stackoverflowCollectParameters";

const none = { users: false, createdFrom: "", createdTo: "", updatedSince: "" };

describe("isStackOverflowTag", () => {
  it("accepts tag names", () => {
    expect(isStackOverflowTag("go")).toBe(true);
    expect(isStackOverflowTag("c++")).toBe(true);
    expect(isStackOverflowTag("c#")).toBe(true);
    expect(isStackOverflowTag("asp.net-core")).toBe(true);
  });
  it("rejects upper case, spaces, other characters and long names", () => {
    expect(isStackOverflowTag("Go")).toBe(false);
    expect(isStackOverflowTag("go lang")).toBe(false);
    expect(isStackOverflowTag("go_lang")).toBe(false);
    expect(isStackOverflowTag("a".repeat(36))).toBe(false);
    expect(isStackOverflowTag("")).toBe(false);
  });
});

describe("parseStackOverflowTagsInput", () => {
  it("splits on commas and spaces, lower-cases and drops duplicates", () => {
    expect(parseStackOverflowTagsInput(" Go, rust  go,[c++]")).toEqual({
      tags: ["go", "rust", "c++"],
      invalid: [],
    });
  });
  it("reads a tag URL", () => {
    expect(
      parseStackOverflowTagsInput(
        "https://stackoverflow.com/questions/tagged/go+rust",
      ),
    ).toEqual({ tags: ["go", "rust"], invalid: [] });
  });
  it("reports invalid entries", () => {
    expect(parseStackOverflowTagsInput("go, go_lang")).toEqual({
      tags: ["go"],
      invalid: ["go_lang"],
    });
  });
});

describe("buildStackOverflowCollectionParameters", () => {
  it("sends only the tags when nothing else is set", () => {
    expect(
      buildStackOverflowCollectionParameters(["go", "Rust"], none),
    ).toEqual({
      tags: ["go", "rust"],
    });
  });
  it("converts inclusive days to the API's window and adds users", () => {
    expect(
      buildStackOverflowCollectionParameters(["go"], {
        users: true,
        createdFrom: "2024-01-01",
        createdTo: "2024-12-31",
        updatedSince: "2025-06-01",
      }),
    ).toEqual({
      tags: ["go"],
      created_since: "2024-01-01T00:00:00Z",
      created_until: "2025-01-01T00:00:00Z",
      since: "2025-06-01T00:00:00Z",
      users: true,
    });
  });
});
