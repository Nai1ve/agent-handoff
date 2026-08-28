package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"agent-handoff/internal/adapter"
	"agent-handoff/internal/capture"
	"agent-handoff/internal/claude"
	"agent-handoff/internal/codex"
	"agent-handoff/internal/doctor"
	"agent-handoff/internal/grok"
	"agent-handoff/internal/model"
	"agent-handoff/internal/registry"
	"agent-handoff/internal/repository"
	"agent-handoff/internal/restore"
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
		runDiscover(os.Args[2:])
	case "export":
		runExport(os.Args[2:])
	case "inject":
		runInject(os.Args[2:])
	case "import-grok":
		runImportGrok(os.Args[2:])
	case "import-codex":
		runImportCodex(os.Args[2:])
	case "import-claude":
		runImportClaude(os.Args[2:])
	case "capture-codex":
		runCaptureCodex(os.Args[2:])
	case "capture":
		runCapture(os.Args[2:])
	case "redact":
		runRedact(os.Args[2:])
	case "restore":
		runRestore(os.Args[2:])
	case "capabilities":
		runCapabilities(os.Args[2:])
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
	title := flags.String("title", "", "title for the restored target session")
	continuePrompt := flags.String("continue-prompt", defaultRestorePrompt, "prompt for the first real turn after importing")
	noContinue := flags.Bool("no-continue", false, "only inject items; do not start a model turn")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff import-grok [--cwd DIR] GROK_SESSION_DIR")
		os.Exit(2)
	}

	sourceAdapter := grok.Adapter{}
	source, normalized, err := sourceAdapter.Load(context.Background(), flags.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "load Grok session: %v\n", err)
		os.Exit(1)
	}
	if *cwd == "" {
		*cwd = source.CWD
	}
	if *cwd == "" {
		fmt.Fprintln(os.Stderr, "source session has no working directory; pass --cwd DIR")
		os.Exit(2)
	}
	client, err := codex.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	target := model.TargetSession{
		SchemaVersion: "1",
		Harness:       codex.Adapter{}.AgentHarness(),
		ProjectPath:   *cwd,
		Machine:       model.CurrentMachineSnapshot(),
		Title:         *title,
		Adapter:       fmt.Sprintf("%s-to-%s", source.Harness, codex.Adapter{}.AgentHarness()),
	}
	prompt := *continuePrompt
	if *noContinue {
		prompt = ""
	}
	targetAdapter := codex.Adapter{Client: client}
	prepared, err := targetAdapter.Prepare(context.Background(), target, normalized, model.RestoreOptions{
		Mode:   model.RestoreModeNative,
		Prompt: prompt,
		Title:  *title,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "prepare converted Grok session: %v\n", err)
		os.Exit(1)
	}
	target, err = targetAdapter.Restore(context.Background(), prepared)
	if err != nil {
		fmt.Fprintf(os.Stderr, "restore converted Grok session: %v\n", err)
		os.Exit(1)
	}
	manifest := model.HandoffManifest{
		SchemaVersion: "1",
		HandoffID:     fmt.Sprintf("%s-%d", source.ID, time.Now().UnixNano()),
		Status:        target.Status,
		Source:        source,
		Target:        target,
		Stats: model.HandoffStats{
			SourceRecords:   source.RecordCount,
			NormalizedItems: len(normalized),
			InjectedItems:   target.InjectedItems,
			SkippedRecords:  source.RecordCount - len(normalized),
		},
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	conversion := grok.ImportStats{
		SourceRecords:  source.RecordCount,
		ConvertedItems: len(normalized),
		SkippedRecords: source.RecordCount - len(normalized),
	}
	result := map[string]any{"manifest": manifest, "conversion": conversion}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode import result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func runImportCodex(args []string) {
	flags := flag.NewFlagSet("import-codex", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	cwd := flags.String("cwd", "", "working directory for the new Codex thread")
	title := flags.String("title", "", "title for the restored target session")
	continuePrompt := flags.String("continue-prompt", defaultRestorePrompt, "prompt for the first real turn after importing")
	noContinue := flags.Bool("no-continue", false, "only inject items; do not start a model turn")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff import-codex [--cwd DIR] CODEX_ROLLOUT_OR_BUNDLE")
		os.Exit(2)
	}

	sourceAdapter := codex.Adapter{}
	source, normalized, err := sourceAdapter.Load(context.Background(), flags.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "load Codex session: %v\n", err)
		os.Exit(1)
	}
	if *cwd == "" {
		*cwd = source.CWD
	}
	if *cwd == "" {
		fmt.Fprintln(os.Stderr, "source session has no working directory; pass --cwd DIR")
		os.Exit(2)
	}
	client, err := codex.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	target := model.TargetSession{
		SchemaVersion: "1",
		Harness:       codex.Adapter{}.AgentHarness(),
		ProjectPath:   *cwd,
		Machine:       model.CurrentMachineSnapshot(),
		Title:         *title,
		Adapter:       fmt.Sprintf("%s-to-%s", source.Harness, codex.Adapter{}.AgentHarness()),
	}
	prompt := *continuePrompt
	if *noContinue {
		prompt = ""
	}
	targetAdapter := codex.Adapter{Client: client}
	prepared, err := targetAdapter.Prepare(context.Background(), target, normalized, model.RestoreOptions{
		Mode:   model.RestoreModeNative,
		Prompt: prompt,
		Title:  *title,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "prepare Codex session: %v\n", err)
		os.Exit(1)
	}
	target, err = targetAdapter.Restore(context.Background(), prepared)
	if err != nil {
		fmt.Fprintf(os.Stderr, "restore Codex session: %v\n", err)
		os.Exit(1)
	}
	now := time.Now().UTC()
	manifest := model.HandoffManifest{
		SchemaVersion: "1",
		HandoffID:     fmt.Sprintf("%s-%d", source.ID, now.UnixNano()),
		Status:        target.Status,
		Source:        source,
		Target:        target,
		Stats: model.HandoffStats{
			SourceRecords:   source.RecordCount,
			NormalizedItems: len(normalized),
			InjectedItems:   target.InjectedItems,
			SkippedRecords:  source.RecordCount - len(normalized),
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	data, err := json.MarshalIndent(map[string]any{"manifest": manifest}, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode import result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func runImportClaude(args []string) {
	flags := flag.NewFlagSet("import-claude", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	cwd := flags.String("cwd", "", "working directory for the new Codex thread")
	title := flags.String("title", "", "title for the restored target session")
	continuePrompt := flags.String("continue-prompt", defaultRestorePrompt, "prompt for the first real turn after importing")
	noContinue := flags.Bool("no-continue", false, "only inject items; do not start a model turn")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff import-claude [--cwd DIR] CLAUDE_SESSION_JSONL")
		os.Exit(2)
	}

	source, normalized, err := (claude.Adapter{}).Load(context.Background(), flags.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "load Claude Code session: %v\n", err)
		os.Exit(1)
	}
	if *cwd == "" {
		*cwd = source.CWD
	}
	if *cwd == "" {
		fmt.Fprintln(os.Stderr, "source session has no working directory; pass --cwd DIR")
		os.Exit(2)
	}
	client, err := codex.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	target := model.TargetSession{
		SchemaVersion: "1",
		Harness:       codex.Adapter{}.AgentHarness(),
		ProjectPath:   *cwd,
		Machine:       model.CurrentMachineSnapshot(),
		Title:         *title,
		Adapter:       fmt.Sprintf("%s-to-%s", source.Harness, codex.Adapter{}.AgentHarness()),
	}
	prompt := *continuePrompt
	if *noContinue {
		prompt = ""
	}
	targetAdapter := codex.Adapter{Client: client}
	prepared, err := targetAdapter.Prepare(context.Background(), target, normalized, model.RestoreOptions{
		Mode:   model.RestoreModeNative,
		Prompt: prompt,
		Title:  *title,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "prepare Claude Code session: %v\n", err)
		os.Exit(1)
	}
	target, err = targetAdapter.Restore(context.Background(), prepared)
	if err != nil {
		fmt.Fprintf(os.Stderr, "restore Claude Code session: %v\n", err)
		os.Exit(1)
	}
	now := time.Now().UTC()
	manifest := model.HandoffManifest{
		SchemaVersion: "1",
		HandoffID:     fmt.Sprintf("%s-%d", source.ID, now.UnixNano()),
		Status:        target.Status,
		Source:        source,
		Target:        target,
		Stats: model.HandoffStats{
			SourceRecords:   source.RecordCount,
			NormalizedItems: len(normalized),
			InjectedItems:   target.InjectedItems,
			SkippedRecords:  source.RecordCount - len(normalized),
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	data, err := json.MarshalIndent(map[string]any{"manifest": manifest}, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode import result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func runCaptureCodex(args []string) {
	flags := flag.NewFlagSet("capture-codex", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	output := flags.String("output", "", "portable bundle output directory")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff capture-codex [--output DIR] CODEX_ROLLOUT_OR_BUNDLE")
		os.Exit(2)
	}

	source, normalized, err := (codex.Adapter{}).Load(context.Background(), flags.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "load Codex session: %v\n", err)
		os.Exit(1)
	}
	if *output == "" {
		now := time.Now().UTC().Format("20060102T150405Z")
		*output = filepath.Join(".handoff", "sessions", source.ID, now)
	}
	items, err := (codex.Adapter{}).Render(normalized)
	if err != nil {
		fmt.Fprintf(os.Stderr, "render Codex session: %v\n", err)
		os.Exit(1)
	}
	manifest, err := capture.WriteBundle(*output, source, items)
	if err != nil {
		fmt.Fprintf(os.Stderr, "write Codex bundle: %v\n", err)
		os.Exit(1)
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode capture result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func runCapture(args []string) {
	flags := flag.NewFlagSet("capture", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	sourceName := flags.String("source", "", "source harness: codex, grok, or claude")
	output := flags.String("output", "", "portable bundle output directory")
	includeRaw := flags.Bool("include-raw", false, "include raw source files as optional evidence")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if *sourceName == "" || flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff capture --source codex|grok|claude [--output DIR] [--include-raw] INPUT")
		os.Exit(2)
	}
	sourceHarness, err := registry.ParseHarness(*sourceName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse source harness: %v\n", err)
		os.Exit(2)
	}
	sourceAdapter, err := registry.Source(sourceHarness)
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve source adapter: %v\n", err)
		os.Exit(1)
	}
	source, items, err := sourceAdapter.Load(context.Background(), flags.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "capture source session: %v\n", err)
		os.Exit(1)
	}
	if snapshot, snapshotErr := repository.Snapshot(context.Background(), source.CWD); snapshotErr == nil {
		source.Repository = snapshot
	}
	if *output == "" {
		now := time.Now().UTC().Format("20060102T150405Z")
		*output = filepath.Join(".handoff", "bundles", source.ID, now)
	}
	manifest, err := capture.WritePortableBundle(*output, source, items, flags.Arg(0), *includeRaw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "write portable bundle: %v\n", err)
		os.Exit(1)
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode capture result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func runRedact(args []string) {
	flags := flag.NewFlagSet("redact", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	bundlePath := flags.String("bundle", "", "source Portable Bundle v2 directory")
	output := flags.String("output", "", "redacted bundle output directory")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if *bundlePath == "" || *output == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff redact --bundle DIR --output DIR")
		os.Exit(2)
	}
	sourceRoot, err := filepath.Abs(*bundlePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve source bundle: %v\n", err)
		os.Exit(1)
	}
	outputRoot, err := filepath.Abs(*output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve output bundle: %v\n", err)
		os.Exit(1)
	}
	if sourceRoot == outputRoot {
		fmt.Fprintln(os.Stderr, "redacted output must be different from source bundle")
		os.Exit(2)
	}
	bundle, err := capture.LoadAndVerifyBundle(sourceRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "verify source bundle: %v\n", err)
		os.Exit(1)
	}
	items, redactions, err := capture.RedactItems(bundle.Items)
	if err != nil {
		fmt.Fprintf(os.Stderr, "redact bundle items: %v\n", err)
		os.Exit(1)
	}
	manifest, err := capture.WritePortableBundle(outputRoot, bundle.Manifest.Source, items, "", false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "write redacted bundle: %v\n", err)
		os.Exit(1)
	}
	data, err := json.MarshalIndent(map[string]any{"manifest": manifest, "redactions": redactions}, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode redaction result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func runExport(args []string) {
	flags := flag.NewFlagSet("export", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	sourceName := flags.String("source", "codex", "source harness; currently only codex is discoverable")
	sessionID := flags.String("session-id", "", "Codex thread ID or session ID")
	sessionName := flags.String("session-name", "", "exact Codex thread name; must be unique")
	cwd := flags.String("cwd", "", "working directory used to search Codex threads")
	limit := flags.Int("limit", 100, "maximum number of Codex threads to inspect")
	output := flags.String("output", "", "portable bundle output directory")
	includeRaw := flags.Bool("include-raw", false, "include the raw Codex rollout as optional evidence")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 0 || (*sessionID == "" && *sessionName == "") || (*sessionID != "" && *sessionName != "") {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff export --source codex (--session-id ID | --session-name NAME) [--cwd DIR] [--limit N] [--output DIR] [--include-raw]")
		os.Exit(2)
	}
	sourceHarness, err := registry.ParseHarness(*sourceName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse source harness: %v\n", err)
		os.Exit(2)
	}
	if sourceHarness != model.AgentHarnessCodexDesktop {
		fmt.Fprintln(os.Stderr, "export currently supports only Codex Desktop; use capture for a known Grok or Claude file")
		os.Exit(2)
	}
	client, err := codex.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve Codex client: %v\n", err)
		os.Exit(1)
	}
	threads, err := client.ListThreads(context.Background(), *cwd, *limit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "discover Codex sessions: %v\n", err)
		os.Exit(1)
	}
	var thread codex.Thread
	if *sessionName != "" {
		thread, err = codex.FindThreadByName(threads, *sessionName)
	} else {
		thread, err = codex.FindThread(threads, *sessionID)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	selector := *sessionID
	if selector == "" {
		selector = *sessionName
	}
	if thread.Path == "" {
		fmt.Fprintf(os.Stderr, "Codex session %q has no rollout path; export the session file with capture instead\n", selector)
		os.Exit(1)
	}
	sourceAdapter, err := registry.Source(model.AgentHarnessCodexDesktop)
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve Codex source adapter: %v\n", err)
		os.Exit(1)
	}
	source, items, err := sourceAdapter.Load(context.Background(), thread.Path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read Codex session: %v\n", err)
		os.Exit(1)
	}
	if source.ID == "" {
		source.ID = thread.SessionID
		if source.ID == "" {
			source.ID = thread.ID
		}
	}
	if source.Name == "" {
		source.Name = thread.Name
	}
	if source.CWD == "" {
		source.CWD = thread.CWD
	}
	if snapshot, snapshotErr := repository.Snapshot(context.Background(), source.CWD); snapshotErr == nil {
		source.Repository = snapshot
	}
	if *output == "" {
		now := time.Now().UTC().Format("20060102T150405Z")
		*output = filepath.Join(".handoff", "bundles", source.ID, now)
	}
	manifest, err := capture.WritePortableBundle(*output, source, items, thread.Path, *includeRaw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "write portable bundle: %v\n", err)
		os.Exit(1)
	}
	data, err := json.MarshalIndent(map[string]any{"manifest": manifest, "thread": thread}, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode export result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func runRestore(args []string) {
	flags := flag.NewFlagSet("restore", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	bundlePath := flags.String("bundle", "", "portable bundle directory")
	targetName := flags.String("target", "", "target harness")
	cwd := flags.String("cwd", "", "target project working directory")
	mode := flags.String("mode", "auto", "restore mode: auto, native, prompt-file, or manual")
	prompt := flags.String("continue-prompt", "", "optional prompt for a real target turn")
	title := flags.String("title", "", "title for the restored target session")
	outputDir := flags.String("output-dir", "", "prompt-file output directory")
	dryRun := flags.Bool("dry-run", false, "validate and plan without writing state")
	force := flags.Bool("force", false, "override a successful journal or existing lock")
	allowMismatch := flags.Bool("allow-repository-mismatch", false, "allow different source and target remotes")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if *bundlePath == "" || *targetName == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff restore --bundle DIR --target HARNESS --cwd DIR [options]")
		os.Exit(2)
	}
	if *cwd == "" {
		fmt.Fprintln(os.Stderr, "restore requires --cwd DIR")
		os.Exit(2)
	}
	bundle, err := capture.LoadAndVerifyBundle(*bundlePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "verify bundle: %v\n", err)
		os.Exit(1)
	}
	targetHarness, err := registry.ParseHarness(*targetName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse target harness: %v\n", err)
		os.Exit(2)
	}
	var targetAdapter adapter.TargetAdapter
	if *dryRun && targetHarness == model.AgentHarnessCodexDesktop {
		targetAdapter = codex.Adapter{}
	} else {
		targetAdapter, err = registry.Target(context.Background(), targetHarness)
		if err != nil {
			fmt.Fprintf(os.Stderr, "resolve target adapter: %v\n", err)
			os.Exit(1)
		}
	}
	result, err := restore.Execute(context.Background(), bundle, targetAdapter, restore.Options{
		TargetHarness:           targetHarness,
		ProjectPath:             *cwd,
		Mode:                    parseRestoreMode(*mode),
		Prompt:                  *prompt,
		Title:                   *title,
		OutputDir:               *outputDir,
		DryRun:                  *dryRun,
		Force:                   *force,
		AllowRepositoryMismatch: *allowMismatch,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "restore bundle: %v\n", err)
		os.Exit(1)
	}
	output := map[string]any{"manifest": result.Manifest, "reused": result.Reused}
	if result.Prepared.Mode != "" {
		output["mode"] = result.Prepared.Mode
		output["artifacts"] = result.Prepared.Artifacts
	}
	data, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode restore result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func parseRestoreMode(value string) model.RestoreMode {
	if value == "auto" {
		return model.RestoreMode("")
	}
	return model.RestoreMode(value)
}

func runCapabilities(args []string) {
	flags := flag.NewFlagSet("capabilities", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	sourceName := flags.String("source", "", "filter by source harness")
	targetName := flags.String("target", "", "filter by target harness")
	format := flags.String("format", "json", "output format: json or markdown")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff capabilities [--source HARNESS] [--target HARNESS] [--format json|markdown]")
		os.Exit(2)
	}
	source, err := registry.ParseHarnessOptional(*sourceName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse source harness: %v\n", err)
		os.Exit(2)
	}
	target, err := registry.ParseHarnessOptional(*targetName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse target harness: %v\n", err)
		os.Exit(2)
	}
	switch *format {
	case "json":
		data, err := registry.JSON(source, target)
		if err != nil {
			fmt.Fprintf(os.Stderr, "encode capabilities: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(string(data))
	case "markdown":
		fmt.Print(registry.Markdown(source, target))
	default:
		fmt.Fprintf(os.Stderr, "unsupported capabilities format %q\n", *format)
		os.Exit(2)
	}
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

func runDiscover(args []string) {
	flags := flag.NewFlagSet("discover", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	cwd := flags.String("cwd", "", "working directory used to search Codex threads")
	limit := flags.Int("limit", 20, "maximum number of Codex threads to list")
	format := flags.String("format", "json", "output format: json or table")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: agent-handoff discover [--cwd DIR] [--limit N] [--format json|table]")
		os.Exit(2)
	}
	client, err := codex.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	var discoverer session.Discoverer = client
	sessions, err := discoverer.Discover(context.Background(), *cwd, *limit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "discover sessions: %v\n", err)
		os.Exit(1)
	}
	switch *format {
	case "json":
		data, err := json.MarshalIndent(sessions, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "encode threads: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(string(data))
	case "table":
		writer := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(writer, "NAME\tTHREAD_ID\tCWD\tUPDATED_AT")
		for _, item := range sessions {
			name := item.Name
			if name == "" {
				name = "<unnamed>"
			}
			fmt.Fprintf(writer, "%s\t%s\t%s\t%s\n", name, item.ID, item.CWD, item.UpdatedAt.Format(time.RFC3339))
		}
		if err := writer.Flush(); err != nil {
			fmt.Fprintf(os.Stderr, "write session mapping: %v\n", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unsupported discover format %q\n", *format)
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Println("agent-handoff - cross-machine coding-agent handoff")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  agent-handoff doctor")
	fmt.Println("  agent-handoff discover [--cwd DIR] [--limit N] [--format json|table]")
	fmt.Println("  agent-handoff export --source codex (--session-id ID | --session-name NAME) [--cwd DIR] [--output DIR] [--include-raw]")
	fmt.Println("  agent-handoff inject [--cwd DIR] ITEMS_FILE_OR_BUNDLE")
	fmt.Println("  agent-handoff import-grok [--cwd DIR] GROK_SESSION_DIR")
	fmt.Println("  agent-handoff import-codex [--cwd DIR] CODEX_ROLLOUT_OR_BUNDLE")
	fmt.Println("  agent-handoff import-claude [--cwd DIR] CLAUDE_SESSION_JSONL")
	fmt.Println("  agent-handoff capture-codex [--output DIR] CODEX_ROLLOUT_OR_BUNDLE")
	fmt.Println("  agent-handoff capture --source codex|grok|claude [--output DIR] [--include-raw] INPUT")
	fmt.Println("  agent-handoff redact --bundle DIR --output DIR")
	fmt.Println("  agent-handoff restore --bundle DIR --target HARNESS --cwd DIR [options]")
	fmt.Println("  agent-handoff capabilities [--source HARNESS] [--target HARNESS] [--format json|markdown]")
	fmt.Println("  agent-handoff register-project --cwd DIR --thread-id THREAD_ID")
}
