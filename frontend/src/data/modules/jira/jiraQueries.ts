import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { invalidateMinedDataQueries } from "../../query/invalidation";
import { queryKeys } from "../../query/keys";
import type { HookQueryOptions } from "../shared";
import { jiraService } from "./jiraService";
import type { JiraProjectRef } from "./jiraTypes";

export function useJiraSitesQuery(options?: HookQueryOptions) {
  return useQuery({
    queryKey: queryKeys.jira.sites(),
    enabled: options?.enabled,
    queryFn: ({ signal }) => jiraService.listSites({ signal }),
  });
}

export function useJiraProjectsQuery(options?: HookQueryOptions) {
  return useQuery({
    queryKey: queryKeys.jira.projects(),
    enabled: options?.enabled,
    queryFn: ({ signal }) => jiraService.listProjects({ signal }),
  });
}

export function useJiraSiteUserCountQuery(
  siteId: number | null,
  options?: HookQueryOptions,
) {
  return useQuery({
    queryKey: queryKeys.jira.siteUsers(siteId ?? 0),
    enabled: siteId !== null && (options?.enabled ?? true),
    queryFn: ({ signal }) =>
      jiraService.countSiteUsers(siteId ?? 0, { signal }),
  });
}

export function useJiraProjectDataQuery(project: JiraProjectRef | null) {
  return useQuery({
    queryKey: queryKeys.jira.projectData(
      project?.siteId ?? 0,
      project?.jiraId ?? "",
    ),
    enabled: project !== null,
    queryFn: ({ signal }) =>
      jiraService.getProjectData(project ?? { siteId: 0, jiraId: "" }, {
        signal,
      }),
  });
}

// Removing data changes every dashboard, preview and project list.
export function useRemoveJiraProjectDataMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ project, key }: { project: JiraProjectRef; key: string }) =>
      jiraService.removeProjectPart(project, key),
    onSuccess: (data, { project }) => {
      queryClient.setQueryData(
        queryKeys.jira.projectData(project.siteId, project.jiraId),
        data,
      );
      return invalidateMinedDataQueries(queryClient);
    },
  });
}

export function useDeleteJiraProjectMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (project: JiraProjectRef) => jiraService.deleteProject(project),
    onSuccess: (_, project) => {
      queryClient.removeQueries({
        queryKey: queryKeys.jira.projectData(project.siteId, project.jiraId),
      });
      return invalidateMinedDataQueries(queryClient);
    },
  });
}

export function useDeleteJiraSiteMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (siteId: number) => jiraService.deleteSite(siteId),
    onSuccess: () => invalidateMinedDataQueries(queryClient),
  });
}
