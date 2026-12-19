import type { DataPart } from "../shared";

// A row of Jira's `sites` dataset: every site a collection named.
export type JiraSite = {
  id: number;
  // `https://<host>`, lower-case, without a path.
  base_url: string;
  created_at: string;
};

// A row of Jira's `projects` dataset.
export type JiraProjectRow = {
  site_id: number;
  jira_id: string;
  key: string;
  name: string;
  description?: string | null;
  project_type?: string | null;
  is_team_managed: boolean;
  lead_account_id?: string | null;
  first_mined_at: string;
  last_mined_at: string;
};

// What was mined for a project, part by part
// (GET /api/jira/sites/{site_id}/projects/{jira_id}/data).
export type JiraProjectData = {
  project: {
    site_id: number;
    base_url: string;
    jira_id: string;
    key: string;
    name: string;
    first_mined_at: string;
    last_mined_at: string;
  };
  // Issues first: removing them removes every other part.
  parts: DataPart[];
};

// A project, as the API's routes and the Jira dashboard's entity IDs
// (`<site_id>:<jira_id>`) identify it.
export type JiraProjectRef = {
  siteId: number;
  jiraId: string;
};

// Parameters of a `jira` collection (backend-go architecture.md §4.4): the
// issues of one or more projects of one site.
export type JiraCollectionParameters = {
  site: string;
  projects: string[];
  // Only issues of these types; all types when absent.
  issue_types?: string[];
  // Creation window (RFC 3339, until exclusive).
  created_since?: string;
  created_until?: string;
  // Re-mine only the issues updated since then (RFC 3339).
  since?: string;
  // Also mine the commits linked through the development panel (costs one
  // or more requests per issue that has any).
  commits?: boolean;
};
