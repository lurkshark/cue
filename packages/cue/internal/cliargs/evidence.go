package cliargs

import "strconv"

const EvidenceFrom = "--evidence-from"

func IssuePlayback(ref string, startMS, endMS int64, projectID, root string) []string {
	return []string{"listen", ref, strconv.FormatInt(startMS, 10), strconv.FormatInt(endMS, 10),
		"--compact", EvidenceFrom, projectID, root}
}
