// Platforms of the API (`GET /api/platforms`). A frontend source can read
// several: the GitHub and GitLab screens combine `git` (commits) and their own.
export type PlatformId = "git" | "github" | "gitlab" | "jira" | "stackoverflow";

export const endpoints = {
  // ==> AUTH
  login: () => "/api/auth/login",
  logout: () => "/api/auth/logout",
  me: () => "/api/auth/me",
  changePassword: () => "/api/auth/password",
  users: () => "/api/users",
  user: (id: number) => `/api/users/${id}`,

  // ==> PLATFORMS AND CREDENTIALS
  platforms: () => "/api/platforms",
  credentials: () => "/api/credentials",
  credential: (id: number) => `/api/credentials/${id}`,
  testCredential: (id: number) => `/api/credentials/${id}/test`,

  // ==> REPOSITORIES (listed through git's `repositories` dataset)
  repository: (id: number) => `/api/repositories/${id}`,
  repositoryData: (id: number) => `/api/repositories/${id}/data`,
  repositoryDataPart: (id: number, platform: PlatformId, key: string) =>
    `/api/repositories/${id}/data/${platform}/${encodeURIComponent(key)}`,

  // ==> JIRA SITES AND PROJECTS (listed through Jira's datasets)
  jiraSite: (siteId: number) => `/api/jira/sites/${siteId}`,
  jiraProject: (siteId: number, jiraId: string) =>
    `/api/jira/sites/${siteId}/projects/${encodeURIComponent(jiraId)}`,
  jiraProjectData: (siteId: number, jiraId: string) =>
    `/api/jira/sites/${siteId}/projects/${encodeURIComponent(jiraId)}/data`,
  jiraProjectDataPart: (siteId: number, jiraId: string, key: string) =>
    `/api/jira/sites/${siteId}/projects/${encodeURIComponent(jiraId)}/data/${encodeURIComponent(key)}`,

  // ==> STACK OVERFLOW TAGS (listed through Stack Overflow's `tags` dataset)
  stackoverflowTag: (tag: string) =>
    `/api/stackoverflow/tags/${encodeURIComponent(tag)}`,
  stackoverflowTagData: (tag: string) =>
    `/api/stackoverflow/tags/${encodeURIComponent(tag)}/data`,
  stackoverflowTagDataPart: (tag: string, key: string) =>
    `/api/stackoverflow/tags/${encodeURIComponent(tag)}/data/${encodeURIComponent(key)}`,

  // ==> DASHBOARDS (every platform with `has_dashboard`)
  dashboard: (platform: PlatformId) => `/api/${platform}/dashboard`,
  dashboardGraph: (platform: PlatformId) => `/api/${platform}/dashboard/graph`,
  dashboardDateRange: (platform: PlatformId) =>
    `/api/${platform}/dashboard/date-range`,

  // ==> DATASETS (preview and export)
  datasets: (platform: PlatformId) => `/api/${platform}/preview`,
  datasetPreview: (platform: PlatformId, dataset: string) =>
    `/api/${platform}/preview/${dataset}`,
  datasetExport: (platform: PlatformId, dataset: string) =>
    `/api/${platform}/export/${dataset}`,

  // ==> COLLECTIONS
  collections: () => "/api/collections",
  cancelCollection: (id: number) => `/api/collections/${id}/cancel`,
  collectionErrors: (id: number) => `/api/collections/${id}/errors`,

  // ==> DOCS
  apiDocs: () => "/api/docs",
} as const;
