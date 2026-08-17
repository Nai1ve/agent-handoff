package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"agent-handoff/internal/codex"
	"agent-handoff/internal/doctor"
	"agent-handoff/internal/session"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] == "--help" || os.Args[1] == "-h" {
		printUsage()
		return
	}

	switch os.Args[1] {
	case "doctor":
		runDoctor()
	case "discover":
		runDiscover()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		printUsage()
		os.Exit(2)
	}
}

func runDoctor() {
	report := doctor.Collect(context.Background(), "")
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode report: %v\n", err)
		os.Exit(1)
	}

	fmt.Println(string(data))
}

func runDiscover() {
	client, err := codex.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	var discoverer session.Discoverer = client
	sessions, err := discoverer.Discover(context.Background(), "", 20)
	if err != nil {
		fmt.Fprintf(os.Stderr, "discover sessions: %v\n", err)
		os.Exit(1)
	}
	data, err := json.MarshalIndent(sessions, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode threads: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func printUsage() {
	fmt.Println("agent-handoff - cross-machine coding-agent handoff")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  agent-handoff doctor")
	fmt.Println("  agent-handoff discover")
}
