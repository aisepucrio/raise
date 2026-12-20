import { api } from "../../api/apiClient";
import { endpoints } from "../../api/endpoints";
import { datasetService } from "../datasets/datasetService";
import type { RequestOptions } from "../shared";
import type {
  StackOverflowTag,
  StackOverflowTagData,
} from "./stackoverflowTypes";

export const stackoverflowService = {
  // Tags are listed through Stack Overflow's `tags` dataset.
  listTags: (options?: RequestOptions) =>
    datasetService.listAll<StackOverflowTag>(
      "stackoverflow",
      "tags",
      { sort: "name" },
      options,
    ),

  getTagData: (tag: string, options?: RequestOptions) =>
    api.get<StackOverflowTagData, StackOverflowTagData>(
      endpoints.stackoverflowTagData(tag),
      { signal: options?.signal },
    ),

  // Admin only. Returns what remains. A 409 means jobs of the tag are
  // queued or running.
  removeTagPart: (tag: string, key: string) =>
    api.delete<StackOverflowTagData, StackOverflowTagData>(
      endpoints.stackoverflowTagDataPart(tag, key),
    ),

  // Admin only. Deletes the tag and everything mined for it.
  deleteTag: (tag: string) => api.delete(endpoints.stackoverflowTag(tag)),
};
