// Parameters of a `stackoverflow` collection (backend architecture.md
// §4.5): the questions of one or more tags, with their answers and comments.
import type { DataPart } from "../shared";

export type StackOverflowCollectionParameters = {
  // Lower-case tag names, e.g. ["go", "rust"].
  tags: string[];
  // Creation window of the questions (RFC 3339, until exclusive).
  created_since?: string;
  created_until?: string;
  // Only questions Stack Overflow bumped since then (RFC 3339): new answers
  // and edits. Misses new comments, votes, deleted or accepted answers.
  since?: string;
  // Also fetch the full profile of every user the mined posts refer to.
  users?: boolean;
};

// A row of Stack Overflow's `tags` dataset: every tag a collection named.
export type StackOverflowTag = {
  name: string;
  question_count?: number | null;
  has_synonyms?: boolean | null;
  synonym_names?: string[] | null;
  first_mined_at: string;
  last_mined_at: string;
};

// What was mined for a tag, part by part
// (GET /api/stackoverflow/tags/{tag}/data).
export type StackOverflowTagData = {
  tag: {
    name: string;
    // Questions Stack Overflow had with the tag when it was last mined.
    question_count: number;
    first_mined_at: string;
    last_mined_at: string;
  };
  // Questions first: removing them removes their answers and comments.
  parts: DataPart[];
};
