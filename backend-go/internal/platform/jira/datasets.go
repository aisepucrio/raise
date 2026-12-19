package jira

import "raise/internal/platform"

var _ platform.DatasetProvider = (*Platform)(nil)

// mined are the mining timestamps; prefix qualifies them in joins.
func mined(prefix string) []platform.Column {
	return []platform.Column{
		platform.TimeCol("first_mined_at").Expression(prefix + "first_mined_at"),
		platform.TimeCol("last_mined_at").Expression(prefix + "last_mined_at"),
	}
}

func cols(groups ...[]platform.Column) []platform.Column {
	var out []platform.Column
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

// issueJoin adds the project of the issue a row belongs to, so child rows
// can be filtered by project.
const issueJoin = " LEFT JOIN jira_issues i ON i.site_id = t.site_id AND i.jira_id = t.issue_jira_id"

func projectOfIssue() platform.Column {
	return platform.TextCol("project_jira_id").Expression("i.project_jira_id").Describe("The issue's project (from jira_issues)")
}

// Datasets are Jira's tables as previews and exports. raw_payload and the
// ADF columns are left out: they are large, and are queried in PostgreSQL.
func (p *Platform) Datasets() []platform.Dataset {
	return []platform.Dataset{
		{
			Name: "sites",
			Doc:  "Jira sites, which scope every other dataset by site_id.",
			From: "jira_sites",
			Columns: []platform.Column{
				platform.IntCol("id"),
				platform.TextCol("base_url").Searchable(),
				platform.TimeCol("created_at"),
			},
			TimeColumn: "created_at",
			Key:        []string{"id"},
		},
		{
			Name: "projects",
			Doc:  "Projects, one row per mined project.",
			From: "jira_projects",
			Columns: cols([]platform.Column{
				platform.IntCol("site_id"),
				platform.TextCol("jira_id"),
				platform.TextCol("key").Searchable(),
				platform.TextCol("name").Searchable(),
				platform.LongTextCol("description"),
				platform.TextCol("project_type"),
				platform.BoolCol("is_team_managed"),
				platform.TextCol("lead_account_id"),
			}, mined("")),
			Key: []string{"site_id", "jira_id"},
		},
		{
			Name: "issues",
			Doc:  "Issues, with their description as plain text.",
			From: "jira_issues",
			Columns: cols([]platform.Column{
				platform.IntCol("site_id"),
				platform.TextCol("jira_id"),
				platform.TextCol("key").Searchable(),
				platform.TextCol("project_jira_id"),
				platform.TextCol("issue_type_name"),
				platform.BoolCol("is_subtask"),
				platform.TextCol("parent_jira_id"),
				platform.LongTextCol("summary"),
				platform.LongTextCol("description_text"),
				platform.TextCol("status_name"),
				platform.TextCol("status_category").Values("new", "indeterminate", "done"),
				platform.TextCol("priority_name"),
				platform.TextCol("resolution_name"),
				platform.TextCol("creator_account_id"),
				platform.TextCol("reporter_account_id"),
				platform.TextCol("assignee_account_id"),
				platform.TextArrayCol("label_names"),
				platform.TextArrayCol("component_names"),
				platform.TextArrayCol("fix_version_names"),
				platform.TimeCol("due_date").Expression("due_date::timestamptz").Describe("A date; as a timestamp at midnight UTC"),
				platform.IntCol("original_estimate_seconds"),
				platform.IntCol("remaining_estimate_seconds"),
				platform.IntCol("time_spent_seconds"),
				platform.IntCol("comment_count"),
				platform.IntCol("vote_count"),
				platform.IntCol("watch_count"),
				platform.TimeCol("jira_created_at"),
				platform.TimeCol("jira_updated_at"),
				platform.TimeCol("jira_resolved_at"),
			}, mined("")),
			TimeColumn: "jira_created_at",
			Key:        []string{"site_id", "jira_id"},
		},
		{
			Name: "comments",
			Doc:  "Issue comments, with their body as plain text.",
			From: "jira_issue_comments t" + issueJoin,
			Columns: cols([]platform.Column{
				platform.IntCol("site_id").Expression("t.site_id"),
				platform.TextCol("jira_id").Expression("t.jira_id"),
				platform.TextCol("issue_jira_id").Expression("t.issue_jira_id"),
				projectOfIssue(),
				platform.TextCol("author_account_id").Expression("t.author_account_id"),
				platform.TextCol("update_author_account_id").Expression("t.update_author_account_id"),
				platform.LongTextCol("body_text").Expression("t.body_text"),
				platform.TimeCol("jira_created_at").Expression("t.jira_created_at"),
				platform.TimeCol("jira_updated_at").Expression("t.jira_updated_at"),
			}, mined("t.")),
			TimeColumn: "jira_created_at",
			Key:        []string{"site_id", "jira_id"},
		},
		{
			Name: "changelog",
			Doc:  "The issues' changelogs: one row per field changed, with the change it belongs to.",
			From: "jira_issue_change_items ci JOIN jira_issue_changes t ON t.site_id = ci.site_id AND t.jira_id = ci.change_jira_id" + issueJoin,
			Columns: []platform.Column{
				platform.IntCol("site_id").Expression("ci.site_id"),
				platform.TextCol("change_jira_id").Expression("ci.change_jira_id"),
				platform.IntCol("position").Expression("ci.position"),
				platform.TextCol("issue_jira_id").Expression("t.issue_jira_id"),
				projectOfIssue(),
				platform.TextCol("author_account_id").Expression("t.author_account_id"),
				platform.TimeCol("jira_created_at").Expression("t.jira_created_at"),
				platform.TextCol("field_name").Expression("ci.field_name"),
				platform.TextCol("field_id").Expression("ci.field_id"),
				platform.TextCol("field_type").Expression("ci.field_type"),
				platform.LongTextCol("from_value").Expression("ci.from_value"),
				platform.LongTextCol("to_value").Expression("ci.to_value"),
				platform.LongTextCol("from_display").Expression("ci.from_display"),
				platform.LongTextCol("to_display").Expression("ci.to_display"),
				platform.TimeCol("first_mined_at").Expression("t.first_mined_at"),
			},
			TimeColumn: "jira_created_at",
			Key:        []string{"site_id", "change_jira_id", "position"},
		},
		{
			Name: "worklogs",
			Doc:  "Time logged on issues.",
			From: "jira_worklogs t" + issueJoin,
			Columns: cols([]platform.Column{
				platform.IntCol("site_id").Expression("t.site_id"),
				platform.TextCol("jira_id").Expression("t.jira_id"),
				platform.TextCol("issue_jira_id").Expression("t.issue_jira_id"),
				projectOfIssue(),
				platform.TextCol("author_account_id").Expression("t.author_account_id"),
				platform.IntCol("time_spent_seconds").Expression("t.time_spent_seconds"),
				platform.LongTextCol("comment_text").Expression("t.comment_text"),
				platform.TimeCol("jira_started_at").Expression("t.jira_started_at"),
				platform.TimeCol("jira_created_at").Expression("t.jira_created_at"),
				platform.TimeCol("jira_updated_at").Expression("t.jira_updated_at"),
			}, mined("t.")),
			TimeColumn: "jira_started_at",
			Key:        []string{"site_id", "jira_id"},
		},
		{
			Name: "links",
			Doc:  "Links between issues: the outward issue e.g. blocks the inward one.",
			From: "jira_issue_links",
			Columns: cols([]platform.Column{
				platform.IntCol("site_id"),
				platform.TextCol("jira_id"),
				platform.TextCol("link_type_name"),
				platform.TextCol("outward_issue_jira_id"),
				platform.TextCol("inward_issue_jira_id"),
			}, mined("")),
			Key: []string{"site_id", "jira_id"},
		},
		{
			Name: "sprints",
			Doc:  "Sprints that mined issues are or were in.",
			From: "jira_sprints",
			Columns: cols([]platform.Column{
				platform.IntCol("site_id"),
				platform.TextCol("jira_id"),
				platform.TextCol("board_jira_id"),
				platform.TextCol("name").Searchable(),
				platform.LongTextCol("goal"),
				platform.TextCol("state").Values("future", "active", "closed"),
				platform.TimeCol("jira_starts_at"),
				platform.TimeCol("jira_ends_at"),
				platform.TimeCol("jira_completed_at"),
			}, mined("")),
			TimeColumn: "jira_starts_at",
			Key:        []string{"site_id", "jira_id"},
		},
		{
			Name: "issue-sprints",
			Doc:  "Which sprints each issue is or was in.",
			From: "jira_issue_sprints t" + issueJoin,
			Columns: []platform.Column{
				platform.IntCol("site_id").Expression("t.site_id"),
				platform.TextCol("issue_jira_id").Expression("t.issue_jira_id"),
				projectOfIssue(),
				platform.TextCol("sprint_jira_id").Expression("t.sprint_jira_id"),
				platform.TimeCol("first_mined_at").Expression("t.first_mined_at"),
			},
			Key: []string{"site_id", "issue_jira_id", "sprint_jira_id"},
		},
		{
			Name: "issue-commits",
			Doc:  "Commits linked to issues through the development panel.",
			From: "jira_issue_commits t" + issueJoin + " LEFT JOIN repositories r ON r.url = t.repository_url",
			Columns: []platform.Column{
				platform.IntCol("site_id").Expression("t.site_id"),
				platform.TextCol("issue_jira_id").Expression("t.issue_jira_id"),
				projectOfIssue(),
				platform.TextCol("sha").Expression("t.sha"),
				platform.TextCol("repository_url").Expression("t.repository_url"),
				platform.IntCol("repository_id").Expression("r.id").
					Describe("Computed: the repository registered in Raise with this URL, or null"),
				platform.TimeCol("first_mined_at").Expression("t.first_mined_at"),
			},
			Key: []string{"site_id", "issue_jira_id", "sha", "repository_url"},
		},
		{
			Name: "users",
			Doc:  "Accounts the mined data refers to, as embedded in it.",
			From: "jira_users",
			Columns: cols([]platform.Column{
				platform.IntCol("site_id"),
				platform.TextCol("account_id"),
				platform.TextCol("display_name").Searchable(),
				platform.TextCol("email_address").Searchable(),
				platform.TextCol("account_type"),
				platform.TextCol("time_zone"),
				platform.BoolCol("is_active"),
			}, mined("")),
			Key: []string{"site_id", "account_id"},
		},
	}
}
