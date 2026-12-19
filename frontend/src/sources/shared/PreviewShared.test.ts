import { describe, expect, it } from "vitest";
import { resolvePreviewExportState } from "./PreviewShared";

const readyBase = {
  isCatalogueError: false,
  isCataloguePending: false,
  isDatasetMissing: false,
  isSearchPending: false,
  isPreviewPending: false,
  isPreviewFetching: false,
  isPlaceholderData: false,
  isPreviewError: false,
  rowCount: 42,
};

describe("resolvePreviewExportState", () => {
  it("allows export when query is settled with matching rows", () => {
    expect(resolvePreviewExportState(readyBase)).toEqual({
      canExport: true,
      blockedReason: null,
    });
  });

  it("blocks export while search debounce, initial load, fetch, or placeholder data is active", () => {
    for (const override of [
      { isCataloguePending: true },
      { isPreviewPending: true },
      { isSearchPending: true },
      { isPreviewFetching: true },
      { isPlaceholderData: true },
      { rowCount: undefined },
    ]) {
      const result = resolvePreviewExportState({ ...readyBase, ...override });
      expect(result.canExport).toBe(false);
      expect(result.blockedReason).toBeTruthy();
    }
  });

  it("blocks export on catalogue, missing dataset, or preview errors", () => {
    for (const override of [
      { isCatalogueError: true },
      { isPreviewError: true },
      { isDatasetMissing: true },
    ]) {
      const result = resolvePreviewExportState({ ...readyBase, ...override });
      expect(result.canExport).toBe(false);
      expect(result.blockedReason).toBeTruthy();
    }
  });

  it("blocks export consistently when there are zero matching rows", () => {
    const result = resolvePreviewExportState({ ...readyBase, rowCount: 0 });
    expect(result.canExport).toBe(false);
    expect(result.blockedReason).toMatch(/no matching rows/i);
  });
});
