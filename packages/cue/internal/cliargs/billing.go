package cliargs

import "github.com/lurkshark/cue/packages/cue/internal/project"

type BillingJob struct {
	project.SpendAttempt
	NextArgs []string `json:"next_args,omitempty"`
}

func BillingNextArgs(root string, job project.SpendAttempt) []string {
	if job.Archived || job.ChargeMicros != nil {
		return nil
	}
	var args []string
	if root != "" {
		args = []string{"--project", root}
	}
	if job.BillingGenerationID() != "" && !job.NoUsableCost {
		return append(args, "sync-cost", job.Ref)
	}
	return append(args, "charge", job.Ref, "<micros>", "--reason", "<verification reason>")
}

func BillingJobs(root string, attempts []project.SpendAttempt) []BillingJob {
	jobs := make([]BillingJob, 0, len(attempts))
	for _, attempt := range attempts {
		jobs = append(jobs, BillingJob{attempt, BillingNextArgs(root, attempt)})
	}
	return jobs
}
