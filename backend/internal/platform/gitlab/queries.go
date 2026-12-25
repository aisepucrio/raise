package gitlab

import "fmt"

// GraphQL documents. Every query selects what store.go maps, plus a few
// unmodelled fields worth keeping in raw_payload.
//
// GitLab scores a query before running it, by its fields and page sizes, and
// rejects those above the instance's limit (250 when authenticated, by
// default). The batch sizes keep every query under 200. A batch that is
// still too large for an instance, or times out, is split in two.
const (
	listPageSize          = 100
	issueBatchSize        = 20
	mergeRequestBatchSize = 10
	// First page of each nested connection fetched with its parent; the rest
	// is fetched by FetchConnection jobs.
	nestedPageSize = 100
	// Accounts per FetchUsers query: the API's maximum page.
	userBatchSize = 100
)

const queryCurrentUser = `{ currentUser { username } }`

const queryProject = `query($path: ID!) {
  project(fullPath: $path) {
    id fullPath name description webUrl visibility archived
    isForked forkedFrom { fullPath }
    topics languages { name share }
    repository { rootRef empty }
    starCount forksCount openIssuesCount openMergeRequestsCount
    issuesEnabled mergeRequestsEnabled
    createdAt updatedAt lastActivityAt
  }
}`

// listQuery lists one page of numbers in creation order, so cursors stay
// stable while new items arrive. Both creation bounds are inclusive.
func listQuery(connection string) string {
	return fmt.Sprintf(`query($path: ID!, $cursor: String, $updatedAfter: Time, $createdAfter: Time, $createdBefore: Time) {
  project(fullPath: $path) {
    items: %s(first: %d, after: $cursor, sort: CREATED_ASC, updatedAfter: $updatedAfter, createdAfter: $createdAfter, createdBefore: $createdBefore) {
      pageInfo { hasNextPage endCursor }
      nodes { iid createdAt }
    }
  }
}`, connection, listPageSize)
}

var (
	queryListIssues        = listQuery("issues")
	queryListMergeRequests = listQuery("mergeRequests")
)

const noteFields = `
  id system internal body url createdAt updatedAt lastEditedAt
  author { username }
  systemNoteMetadata { action }
  discussion { id }
  resolvable resolved
  position { filePath oldLine newLine }`

// Fields issues and merge requests share.
const itemFields = `
  id iid title description state webUrl discussionLocked
  author { username }
  assignees(first: 20) { nodes { username } }
  labels(first: 100) { nodes { title } }
  milestone { title }
  userNotesCount upvotes downvotes
  createdAt updatedAt closedAt`

func notesConnection(after string) string {
	return fmt.Sprintf(`notes(first: %d%s) { pageInfo { hasNextPage endCursor } nodes {%s } }`, nestedPageSize, after, noteFields)
}

func commitsConnection(after string) string {
	return fmt.Sprintf(`commits(first: %d%s) { pageInfo { hasNextPage endCursor } nodes { sha } }`, nestedPageSize, after)
}

// The batch queries take the page size as $first, the number of items asked
// for: GitLab scores complexity by it, so splitting a batch must lower it.
var queryFetchIssues = fmt.Sprintf(`query($path: ID!, $iids: [String!], $first: Int!) {
  project(fullPath: $path) {
    items: issues(iids: $iids, first: $first) {
      nodes {%s
        type confidential mergeRequestsCount dueDate weight timeEstimate totalTimeSpent
        %s
      }
    }
  }
}`, itemFields, notesConnection(""))

var queryFetchMergeRequests = fmt.Sprintf(`query($path: ID!, $iids: [String!], $first: Int!) {
  project(fullPath: $path) {
    items: mergeRequests(iids: $iids, first: $first) {
      nodes {%s
        draft mergedAt mergeUser { username }
        reviewers(first: 20) { nodes { username } }
        approvedBy(first: 20) { nodes { username } }
        sourceBranch targetBranch sourceProject { fullPath }
        diffHeadSha mergeCommitSha squash
        commitCount diffStatsSummary { additions deletions fileCount }
        %s
        %s
      }
    }
  }
}`, itemFields, commitsConnection(""), notesConnection(""))

// connectionQueries fetch the page after $cursor of one nested connection.
var connectionQueries = map[string]string{
	ConnIssueNotes:          connectionQuery("issues", notesConnection(", after: $cursor")),
	ConnMergeRequestNotes:   connectionQuery("mergeRequests", notesConnection(", after: $cursor")),
	ConnMergeRequestCommits: connectionQuery("mergeRequests", commitsConnection(", after: $cursor")),
}

func connectionQuery(parent, connection string) string {
	return fmt.Sprintf(`query($path: ID!, $iids: [String!], $cursor: String) {
  project(fullPath: $path) {
    items: %s(iids: $iids, first: 1) { nodes { %s } }
  }
}`, parent, connection)
}

var queryFetchUsers = fmt.Sprintf(`query($usernames: [String!]) {
  users(usernames: $usernames, first: %d) {
    nodes { id username name state bot publicEmail location organization jobTitle webUrl createdAt }
  }
}`, userBatchSize)
