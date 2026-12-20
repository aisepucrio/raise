import { api } from "../../api/apiClient";
import { endpoints } from "../../api/endpoints";
import { datasetService } from "../datasets/datasetService";
import type { RequestOptions } from "../shared";
import type {
  JiraProjectData,
  JiraProjectRef,
  JiraProjectRow,
  JiraSite,
} from "./jiraTypes";

export const jiraService = {
  // Sites and projects are listed through Jira's datasets.
  listSites: (options?: RequestOptions) =>
    datasetService.listAll<JiraSite>(
      "jira",
      "sites",
      { sort: "base_url" },
      options,
    ),

  listProjects: (options?: RequestOptions) =>
    datasetService.listAll<JiraProjectRow>(
      "jira",
      "projects",
      { sort: "key" },
      options,
    ),

  // How many users a site holds; they belong to the site, not a project.
  countSiteUsers: async (siteId: number, options?: RequestOptions) => {
    const page = await datasetService.getPreview(
      "jira",
      "users",
      { limit: 1, columns: { site_id: siteId } },
      options,
    );
    return page.count;
  },

  getProjectData: (
    { siteId, jiraId }: JiraProjectRef,
    options?: RequestOptions,
  ) =>
    api.get<JiraProjectData, JiraProjectData>(
      endpoints.jiraProjectData(siteId, jiraId),
      {
        signal: options?.signal,
      },
    ),

  // Admin only. Returns what remains. A 409 means Jira jobs of the site are
  // queued or running.
  removeProjectPart: ({ siteId, jiraId }: JiraProjectRef, key: string) =>
    api.delete<JiraProjectData, JiraProjectData>(
      endpoints.jiraProjectDataPart(siteId, jiraId, key),
    ),

  // Admin only. Deletes the project and everything mined for it.
  deleteProject: ({ siteId, jiraId }: JiraProjectRef) =>
    api.delete(endpoints.jiraProject(siteId, jiraId)),

  // Admin only. Deletes the site with its projects and users.
  deleteSite: (siteId: number) => api.delete(endpoints.jiraSite(siteId)),
};
