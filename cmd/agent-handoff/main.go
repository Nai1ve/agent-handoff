package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"agent-handoff/internal/capture"
	"agent-handoff/internal/codex"
	"agent-handoff/internal/doctor"
	"agent-handoff/internal/grok"
	"agent-handoff/internal/session"
)

const defaultRestorePrompt = "已恢复一段外部 Agent 会话上下文。请确认你已读取这些上下文，并简要总结当前项目状态。不要修改文件。"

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
	case "inject":
		runInject(os.Args[2:])
	case "import-grok":
		runImportGrok(os.Args[2:])
	case "register-project":
		runRegisterProject(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		printUsage()
		os.Exit(2)
	}
}

func runRegisterProject(args []string) {
	flags := flag.NewFlagSet("register-project", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	cwd := flags.String("cwd", "", "project working directory")
	threadID := flags.String("thread-id", "", "Codex thread to assign to the project")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if *cwd == "" || *threadID == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff register-project --cwd DIR --thread-id THREAD_ID")
		os.Exit(2)
	}
	registration, err := codex.RegisterProjectForThread(*cwd, *threadID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "register Desktop project: %v\n", err)
		os.Exit(1)
	}
	data, err := json.MarshalIndent(registration, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode registration result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func runImportGrok(args []string) {
	flags := flag.NewFlagSet("import-grok", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	cwd := flags.String("cwd", "", "working directory for the new Codex thread")
	continuePrompt := flags.String("continue-prompt", defaultRestorePrompt, "prompt for the first real turn after importing")
	noContinue := flags.Bool("no-continue", false, "only inject items; do not start a model turn")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff import-grok [--cwd DIR] GROK_SESSION_DIR")
		os.Exit(2)
	}

	summary, history, err := grok.LoadSession(flags.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "load Grok session: %v\n", err)
		os.Exit(1)
	}
	items, stats, err := grok.ConvertChatHistory(history)
	if err != nil {
		fmt.Fprintf(os.Stderr, "convert Grok session: %v\n", err)
		os.Exit(1)
	}
	if *cwd == "" {
		*cwd = summary.Info.CWD
	}
	if *cwd == "" {
		fmt.Fprintln(os.Stderr, "Grok session has no working directory; pass --cwd DIR")
		os.Exit(2)
	}
	client, err := codex.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	var thread codex.Thread
	if *noContinue {
		thread, err = client.StartAndInject(context.Background(), *cwd, items)
	} else {
		thread, err = client.StartAndInjectAndTurn(context.Background(), *cwd, items, *continuePrompt)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "restore converted Grok session: %v\n", err)
		os.Exit(1)
	}
	result := map[string]any{
		"source_agent":      "grok",
		"source_session_id": summary.Info.ID,
		"target_agent":      "codex",
		"thread_id":         thread.ID,
		"cwd":               thread.CWD,
		"turn_created":      !*noContinue,
		"conversion":        stats,
	}
	registration, registrationErr := codex.RegisterProjectForThread(thread.CWD, thread.ID)
	result["project_registered"] = registration.Registered
	result["project_id"] = registration.ID
	if registrationErr != nil {
		result["project_error"] = registrationErr.Error()
		fmt.Fprintf(os.Stderr, "warning: register Desktop project: %v\n", registrationErr)
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode import result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func runInject(args []string) {
	flags := flag.NewFlagSet("inject", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	cwd := flags.String("cwd", "", "working directory for the new Codex thread")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff inject [--cwd DIR] ITEMS_FILE_OR_BUNDLE")
		os.Exit(2)
	}

	itemsPath, err := resolveItemsPath(flags.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve items: %v\n", err)
		os.Exit(1)
	}
	items, err := capture.LoadItems(itemsPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load items: %v\n", err)
		os.Exit(1)
	}
	client, err := codex.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	thread, err := client.StartAndInject(context.Background(), *cwd, items)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	result := map[string]any{
		"thread_id": thread.ID,
		"items":     len(items),
		"cwd":       thread.CWD,
	}
	registration, registrationErr := codex.RegisterProjectForThread(thread.CWD, thread.ID)
	result["project_registered"] = registration.Registered
	result["project_id"] = registration.ID
	if registrationErr != nil {
		result["project_error"] = registrationErr.Error()
		fmt.Fprintf(os.Stderr, "warning: register Desktop project: %v\n", registrationErr)
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode injection result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func resolveItemsPath(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return path, nil
	}
	itemsPath := filepath.Join(path, "response-items.jsonl")
	if _, err := os.Stat(itemsPath); err != nil {
		return "", fmt.Errorf("bundle has no response-items.jsonl: %w", err)
	}
	return itemsPath, nil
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
	fmt.Println("  agent-handoff inject [--cwd DIR] ITEMS_FILE_OR_BUNDLE")
	fmt.Println("  agent-handoff import-grok [--cwd DIR] GROK_SESSION_DIR")
	fmt.Println("  agent-handoff register-project --cwd DIR --thread-id THREAD_ID")
}
