package stackoverflow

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

// questionJoin adds the question a row is under, so answers and comments
// can be filtered by its tags.
const questionJoin = " LEFT JOIN stackoverflow_questions q ON q.stackoverflow_id = t.question_stackoverflow_id"

func questionTags() platform.Column {
	return platform.TextArrayCol("tag_names").Expression("q.tag_names").Describe("The question's tags (from stackoverflow_questions)")
}

// Datasets are Stack Overflow's tables as previews and exports. raw_payload
// is left out: it is large, and is queried in PostgreSQL.
func (p *Platform) Datasets() []platform.Dataset {
	return []platform.Dataset{
		{
			Name: "questions",
			Doc:  "Questions; filter by tag with tag_names.",
			From: "stackoverflow_questions",
			Columns: cols([]platform.Column{
				platform.IntCol("stackoverflow_id"),
				platform.IntCol("owner_stackoverflow_id"),
				platform.TextCol("title").Searchable(),
				platform.LongTextCol("body_html"),
				platform.LongTextCol("body_markdown"),
				platform.TextCol("link"),
				platform.TextArrayCol("tag_names"),
				platform.IntCol("score"),
				platform.IntCol("up_vote_count"),
				platform.IntCol("down_vote_count"),
				platform.IntCol("view_count"),
				platform.IntCol("favorite_count"),
				platform.IntCol("answer_count"),
				platform.IntCol("comment_count"),
				platform.BoolCol("is_answered"),
				platform.IntCol("accepted_answer_stackoverflow_id"),
				platform.TextCol("closed_reason"),
				platform.TextCol("content_license"),
				platform.TimeCol("stackoverflow_created_at"),
				platform.TimeCol("stackoverflow_last_activity_at"),
				platform.TimeCol("stackoverflow_last_edited_at"),
				platform.TimeCol("stackoverflow_closed_at"),
			}, mined("")),
			TimeColumn: "stackoverflow_created_at",
			Key:        []string{"stackoverflow_id"},
		},
		{
			Name: "answers",
			Doc:  "Answers, with their question's tags.",
			From: "stackoverflow_answers t" + questionJoin,
			Columns: cols([]platform.Column{
				platform.IntCol("stackoverflow_id").Expression("t.stackoverflow_id"),
				platform.IntCol("question_stackoverflow_id").Expression("t.question_stackoverflow_id"),
				questionTags(),
				platform.IntCol("owner_stackoverflow_id").Expression("t.owner_stackoverflow_id"),
				platform.LongTextCol("body_html").Expression("t.body_html"),
				platform.LongTextCol("body_markdown").Expression("t.body_markdown"),
				platform.TextCol("link").Expression("t.link"),
				platform.IntCol("score").Expression("t.score"),
				platform.IntCol("up_vote_count").Expression("t.up_vote_count"),
				platform.IntCol("down_vote_count").Expression("t.down_vote_count"),
				platform.IntCol("comment_count").Expression("t.comment_count"),
				platform.BoolCol("is_accepted").Expression("t.is_accepted"),
				platform.TextCol("content_license").Expression("t.content_license"),
				platform.TimeCol("stackoverflow_created_at").Expression("t.stackoverflow_created_at"),
				platform.TimeCol("stackoverflow_last_activity_at").Expression("t.stackoverflow_last_activity_at"),
				platform.TimeCol("stackoverflow_last_edited_at").Expression("t.stackoverflow_last_edited_at"),
			}, mined("t.")),
			TimeColumn: "stackoverflow_created_at",
			Key:        []string{"stackoverflow_id"},
		},
		{
			Name: "comments",
			Doc:  "Comments on questions and answers, with the question they are under and its tags.",
			From: "stackoverflow_comments t" + questionJoin,
			Columns: cols([]platform.Column{
				platform.IntCol("stackoverflow_id").Expression("t.stackoverflow_id"),
				platform.IntCol("question_stackoverflow_id").Expression("t.question_stackoverflow_id"),
				questionTags(),
				platform.TextCol("post_type").Expression("t.post_type").Values("question", "answer"),
				platform.IntCol("post_stackoverflow_id").Expression("t.post_stackoverflow_id"),
				platform.IntCol("owner_stackoverflow_id").Expression("t.owner_stackoverflow_id"),
				platform.IntCol("reply_to_stackoverflow_id").Expression("t.reply_to_stackoverflow_id"),
				platform.LongTextCol("body_html").Expression("t.body_html"),
				platform.LongTextCol("body_markdown").Expression("t.body_markdown"),
				platform.IntCol("score").Expression("t.score"),
				platform.BoolCol("is_edited").Expression("t.is_edited"),
				platform.TextCol("content_license").Expression("t.content_license"),
				platform.TimeCol("stackoverflow_created_at").Expression("t.stackoverflow_created_at"),
			}, mined("t.")),
			TimeColumn: "stackoverflow_created_at",
			Key:        []string{"stackoverflow_id"},
		},
		{
			Name: "tags",
			Doc:  "The tags collections were run for.",
			From: "stackoverflow_tags",
			Columns: cols([]platform.Column{
				platform.TextCol("name").Searchable(),
				platform.IntCol("question_count"),
				platform.BoolCol("has_synonyms"),
				platform.BoolCol("is_moderator_only"),
				platform.BoolCol("is_required"),
				platform.TextArrayCol("synonym_names"),
				platform.TimeCol("stackoverflow_last_activity_at"),
			}, mined("")),
			Key: []string{"name"},
		},
		{
			Name: "users",
			Doc:  "Users the mined posts refer to. Without a fetched profile (stackoverflow_created_at is null) only the card fields are set.",
			From: "stackoverflow_users",
			Columns: cols([]platform.Column{
				platform.IntCol("stackoverflow_id"),
				platform.IntCol("network_account_id"),
				platform.TextCol("display_name").Searchable(),
				platform.TextCol("user_type"),
				platform.TextCol("location").Searchable(),
				platform.TextCol("website_url"),
				platform.TextCol("profile_url"),
				platform.LongTextCol("about_me"),
				platform.IntCol("reputation"),
				platform.IntCol("accept_rate"),
				platform.IntCol("question_count"),
				platform.IntCol("answer_count"),
				platform.IntCol("view_count"),
				platform.IntCol("up_vote_count"),
				platform.IntCol("down_vote_count"),
				platform.IntCol("gold_badge_count"),
				platform.IntCol("silver_badge_count"),
				platform.IntCol("bronze_badge_count"),
				platform.BoolCol("is_employee"),
				platform.TimeCol("stackoverflow_created_at"),
				platform.TimeCol("stackoverflow_last_accessed_at"),
				platform.TimeCol("stackoverflow_last_modified_at"),
			}, mined("")),
			TimeColumn: "stackoverflow_created_at",
			Key:        []string{"stackoverflow_id"},
		},
	}
}
