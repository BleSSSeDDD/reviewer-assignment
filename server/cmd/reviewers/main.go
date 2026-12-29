package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/BleSSSeDDD/reviewer-assignment/server/internal/github"
)

func main() {
	if os.Getenv("GITHUB_EVENT_NAME") != "pull_request_target" {
		log.Fatal("expected pull_request_target")
	}
	client, err := github.NewClient(os.Getenv("GITHUB_TOKEN"), os.Getenv("GITHUB_REPOSITORY"), os.Getenv("REVIEWERS_JSON"))
	if err != nil {
		log.Fatal(err)
	}
	body, err := os.ReadFile(os.Getenv("GITHUB_EVENT_PATH"))
	if err != nil {
		log.Fatal(err)
	}
	e, err := client.ParseEvent(body)
	if err != nil {
		log.Fatal(err)
	}
	if e == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dryRun := os.Getenv("DRY_RUN") != "false"
	result, err := client.Process(ctx, e, dryRun)
	if err != nil {
		log.Fatal(err)
	}

	line := fmt.Sprintf("PR #%d · ", e.Number)
	switch {
	case result.MergeSeconds != nil:
		line += fmt.Sprintf("merge in %s", time.Duration(*result.MergeSeconds)*time.Second)
		if result.FirstReviewSeconds != nil {
			line += fmt.Sprintf(" · first review in %s", time.Duration(*result.FirstReviewSeconds)*time.Second)
		} else {
			line += " · no human review"
		}
	case len(result.Reviewers) == 0:
		line += "no new reviewers"
	case dryRun:
		line += "dry run · " + strings.Join(result.Reviewers, ", ")
	default:
		line += "requested " + strings.Join(result.Reviewers, ", ")
	}
	fmt.Println(line)
	if path := os.Getenv("GITHUB_STEP_SUMMARY"); path != "" {
		if err := os.WriteFile(path, []byte(line+"\n"), 0600); err != nil {
			log.Fatal(err)
		}
	}
}
