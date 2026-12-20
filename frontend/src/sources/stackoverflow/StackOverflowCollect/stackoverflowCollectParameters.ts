import {
  toApiSince,
  toApiUntil,
  type StackOverflowCollectionParameters,
} from "@/data";
import { parseStackOverflowTagUrl } from "@/sources/shared/parseCollectUrl";

// Stack Overflow tag names: lower-case letters, digits and + # . -, at most
// 35 characters (the API's check, platform/stackoverflow/platform.go).
const TAG_RE = /^[a-z0-9+#.-]{1,35}$/;

export function isStackOverflowTag(value: string) {
  return TAG_RE.test(value);
}

// The API's limit of tags per collection.
export const MAX_COLLECTION_TAGS = 100;

// Tags typed in the add dialog: a Stack Overflow tag URL, or one or more
// tags separated by commas or spaces, optionally in [brackets] as Stack
// Overflow writes them. Lower-cased and without duplicates. Returns the
// invalid entries in `invalid`.
export function parseStackOverflowTagsInput(input: string): {
  tags: string[];
  invalid: string[];
} {
  const fromUrl = parseStackOverflowTagUrl(input);
  const candidates =
    fromUrl ??
    input
      .split(/[\s,]+/)
      .map((raw) => raw.replace(/^\[(.*)\]$/, "$1").toLowerCase())
      .filter(Boolean);
  const tags: string[] = [];
  const invalid: string[] = [];
  for (const tag of candidates) {
    if (!isStackOverflowTag(tag)) invalid.push(tag);
    else if (!tags.includes(tag)) tags.push(tag);
  }
  return { tags, invalid };
}

export type StackOverflowCollectOptions = {
  users: boolean;
  // Inclusive `YYYY-MM-DD` days from date inputs; empty when unset.
  createdFrom: string;
  createdTo: string;
  updatedSince: string;
};

// Builds a `stackoverflow` collection's parameters. Optional fields are
// left out when unset.
export function buildStackOverflowCollectionParameters(
  tags: readonly string[],
  options: StackOverflowCollectOptions,
): StackOverflowCollectionParameters {
  const createdSince = toApiSince(options.createdFrom);
  const createdUntil = toApiUntil(options.createdTo);
  const since = toApiSince(options.updatedSince);
  return {
    tags: tags.map((tag) => tag.toLowerCase()),
    ...(createdSince ? { created_since: createdSince } : {}),
    ...(createdUntil ? { created_until: createdUntil } : {}),
    ...(since ? { since } : {}),
    ...(options.users ? { users: true } : {}),
  };
}
