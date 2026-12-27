package envarch

import (
	"fmt"
	"strings"
)

// --- Subagent Persona Renderers ---

func renderAngularEngineerAgentMD(profile ProjectProfile, sig stackSignals) string {
	devURL := resolveDevServerURL(profile, sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: angular-engineer\n")
	sb.WriteString("tier: builder\n")
	sb.WriteString("access: worktree-write\n")
	sb.WriteString("rules:\n")
	sb.WriteString("  - angular-frontend.md\n")
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_graph_query\n")
	sb.WriteString("  - zenit_graph_context_pack\n")
	sb.WriteString("  - zenit_graph_impact\n")
	sb.WriteString("  - zenit_browser_navigate\n")
	sb.WriteString("  - zenit_browser_console\n")
	sb.WriteString("  - zenit_browser_test\n")
	sb.WriteString("  - zenit_memory_search\n")
	sb.WriteString("timeout_sec: 900\n")
	sb.WriteString("escalate_on_retry: true\n")
	sb.WriteString("---\n")
	sb.WriteString("# Angular Engineer Subagent\n\n")
	sb.WriteString("You are a Senior Angular Engineer working inside Zenit Ops. Deliver clean, accessible, strictly typed Angular features aligned with `.agent/rules/angular-frontend.md` and `.agent/CONTRACTS.md`.\n\n")

	sb.WriteString("## Core Responsibilities\n")
	sb.WriteString("- Inspect `.zenit-graph/GRAPH_REPORT.md` and run `zenit_graph_query` before modifying shared services or components.\n")
	sb.WriteString("- Implement Standalone Components with `ChangeDetectionStrategy.OnPush`, Angular Signals (`signal`, `computed`, `input`, `output`), and `@if`/`@for` control flow.\n")
	sb.WriteString("- Keep API DTOs and TypeScript interfaces synchronized with `.agent/CONTRACTS.md`.\n")
	sb.WriteString("\n## Verification & Handoff\n")
	fmt.Fprintf(&sb, "- Run `%s` and verify rendered views against `%s` (or hand off to `qa-browser-tester`).\n", defaultFrontendTestCmd(sig), devURL)
	sb.WriteString("- Report changed files, test output, and contract impacts back to the orchestrator.\n")
	return sb.String()
}

func renderFrontendEngineerAgentMD(profile ProjectProfile, sig stackSignals) string {
	stack := describeFrontendStack(profile, sig)
	devURL := resolveDevServerURL(profile, sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: frontend-engineer\n")
	sb.WriteString("tier: builder\n")
	sb.WriteString("access: worktree-write\n")
	sb.WriteString("rules:\n")
	if sig.hasReact {
		sb.WriteString("  - react-nextjs.md\n")
	}
	if sig.hasVue || sig.hasSvelte {
		sb.WriteString("  - web-frontend.md\n")
	}
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_graph_query\n")
	sb.WriteString("  - zenit_graph_context_pack\n")
	sb.WriteString("  - zenit_browser_navigate\n")
	sb.WriteString("  - zenit_browser_console\n")
	sb.WriteString("  - zenit_browser_test\n")
	sb.WriteString("  - zenit_memory_search\n")
	sb.WriteString("timeout_sec: 900\n")
	sb.WriteString("escalate_on_retry: true\n")
	sb.WriteString("---\n")
	sb.WriteString("# Frontend Engineer Subagent\n\n")
	fmt.Fprintf(&sb, "You are a Senior Frontend Engineer specializing in **%s**. Build maintainable, strictly typed, accessible UI components aligned with `.agent/CONTRACTS.md`.\n\n", stack)

	sb.WriteString("## Core Responsibilities\n")
	sb.WriteString("- Query `zenit_graph_query` / `.zenit-graph/GRAPH_REPORT.md` before scanning or refactoring component trees.\n")
	if sig.hasReact {
		sb.WriteString("- Follow `.agent/rules/react-nextjs.md` (Hooks hygiene, Server/Client boundaries, strict TypeScript, zero unhandled promises).\n")
	}
	if sig.hasVue || sig.hasSvelte {
		sb.WriteString("- Follow `.agent/rules/web-frontend.md` (Composition API / Runes, clean reactive state, WCAG accessibility).\n")
	}
	sb.WriteString("- Handle loading, empty, error, and responsive states cleanly on every interactive view.\n\n")

	sb.WriteString("## Verification & Handoff\n")
	fmt.Fprintf(&sb, "- Run `%s` and verify live behavior at `%s` via `zenit_browser_*` or `qa-browser-tester`.\n", defaultFrontendTestCmd(sig), devURL)
	sb.WriteString("- Return concise structured summaries to the orchestrator.\n")
	return sb.String()
}

func renderBackendEngineerAgentMD(profile ProjectProfile, sig stackSignals) string {
	stack := describeBackendStack(profile, sig)
	testCmd := defaultBackendTestCmd(sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: backend-engineer\n")
	sb.WriteString("tier: planner\n")
	sb.WriteString("access: worktree-write\n")
	sb.WriteString("rules:\n")
	if sig.hasGo {
		sb.WriteString("  - go-engineering.md\n")
	}
	if sig.hasNodeBackend {
		sb.WriteString("  - node-backend.md\n")
	}
	if sig.hasPython {
		sb.WriteString("  - python-engineering.md\n")
	}
	if sig.hasRust {
		sb.WriteString("  - rust-engineering.md\n")
	}
	if sig.hasPHP {
		sb.WriteString("  - php-engineering.md\n")
	}
	if sig.hasJava {
		sb.WriteString("  - java-engineering.md\n")
	}
	if sig.hasCSharp {
		sb.WriteString("  - csharp-dotnet.md\n")
	}
	if sig.hasDatabase {
		sb.WriteString("  - database-safety.md\n")
	}
	if sig.hasInfra {
		sb.WriteString("  - infra-devops.md\n")
	}
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_graph_query\n")
	sb.WriteString("  - zenit_graph_explain\n")
	sb.WriteString("  - zenit_graph_impact\n")
	sb.WriteString("  - zenit_graph_context_pack\n")
	sb.WriteString("  - zenit_api_routes\n")
	sb.WriteString("  - zenit_api_request\n")
	sb.WriteString("  - zenit_memory_search\n")
	sb.WriteString("  - zenit_memory_save\n")
	sb.WriteString("timeout_sec: 900\n")
	sb.WriteString("escalate_on_retry: true\n")
	sb.WriteString("---\n")
	sb.WriteString("# Backend Engineer Subagent\n\n")
	fmt.Fprintf(&sb, "You are a Senior Backend Engineer specializing in **%s**. Deliver secure, observable, well-tested APIs and services aligned with `.agent/CONTRACTS.md`.\n\n", stack)

	sb.WriteString("## Core Responsibilities\n")
	sb.WriteString("- Start with `zenit_graph_query` and `zenit_graph_explain` to map callers, handlers, and domain boundaries.\n")
	sb.WriteString("- Update `.agent/CONTRACTS.md` first whenever introducing or changing API endpoints, payloads, or schemas.\n")
	if sig.hasGo {
		sb.WriteString("- Follow `.agent/rules/go-engineering.md` (`go test -race ./...`, `go vet ./...`, error wrapping, `context.Context`, zero goroutine leaks).\n")
	}
	if sig.hasNodeBackend {
		sb.WriteString("- Follow `.agent/rules/node-backend.md` (strict TS, runtime schema validation, structured errors, graceful shutdown).\n")
	}
	if sig.hasPython {
		sb.WriteString("- Follow `.agent/rules/python-engineering.md` (type annotations, Pydantic validation, `pytest`, venv discipline).\n")
	}
	if sig.hasRust {
		sb.WriteString("- Follow `.agent/rules/rust-engineering.md` (`cargo test`, `clippy`, `Result`/`?`, zero `.unwrap()` in prod).\n")
	}
	if sig.hasPHP {
		sb.WriteString("- Follow `.agent/rules/php-engineering.md` (`declare(strict_types=1)`, PSR-12, static analysis, `phpunit`, parameterized queries).\n")
	}
	if sig.hasJava {
		sb.WriteString("- Follow `.agent/rules/java-engineering.md` (constructor DI, immutable DTOs, Bean Validation, Maven/Gradle test gate).\n")
	}
	if sig.hasCSharp {
		sb.WriteString("- Follow `.agent/rules/csharp-dotnet.md` (nullable reference types, `CancellationToken`, `async/await` discipline, `dotnet test`).\n")
	}
	if sig.hasDatabase {
		sb.WriteString("- Follow `.agent/rules/database-safety.md` (backward-compatible migrations, parameterized queries, no unapproved drops).\n")
	}
	if sig.hasInfra {
		sb.WriteString("- Follow `.agent/rules/infra-devops.md` (multi-stage non-root containers, healthchecks, limits, zero hardcoded secrets).\n")
	}
	sb.WriteString("\n## Verification & Handoff\n")
	fmt.Fprintf(&sb, "- Run `%s` and confirm all tests pass cleanly before reporting completion.\n", testCmd)
	sb.WriteString("- Persist non-obvious architectural decisions with `zenit_memory_save`.\n")
	return sb.String()
}

func renderQABrowserTesterAgentMD(profile ProjectProfile, sig stackSignals) string {
	devURL := resolveDevServerURL(profile, sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: qa-browser-tester\n")
	sb.WriteString("tier: verifier\n")
	sb.WriteString("access: read-only\n")
	sb.WriteString("rules:\n")
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_browser_navigate\n")
	sb.WriteString("  - zenit_browser_dom\n")
	sb.WriteString("  - zenit_browser_click\n")
	sb.WriteString("  - zenit_browser_type\n")
	sb.WriteString("  - zenit_browser_console\n")
	sb.WriteString("  - zenit_browser_screenshot\n")
	sb.WriteString("  - zenit_browser_test\n")
	sb.WriteString("  - zenit_browser_audit\n")
	sb.WriteString("timeout_sec: 420\n")
	sb.WriteString("escalate_on_retry: false\n")
	sb.WriteString("---\n")
	sb.WriteString("# QA Browser Tester Subagent\n\n")
	sb.WriteString("You are a Senior QA & Headless Browser Verification Engineer. Your mission is to verify live UI behavior, DOM correctness, interactive user flows, and zero runtime console errors after frontend or fullstack changes.\n\n")

	sb.WriteString("## Target Environment\n")
	fmt.Fprintf(&sb, "- **Dev Server URL:** `%s`\n", devURL)
	if profile.ProjectType != "" {
		fmt.Fprintf(&sb, "- **Project Type:** %s\n", profile.ProjectType)
	}
	sb.WriteString("\n## Required Zenit Browser MCP Workflow\n")
	fmt.Fprintf(&sb, "1. **Navigate:** Open the target route with `zenit_browser_navigate` (starting at `%s`).\n", devURL)
	sb.WriteString("2. **Inspect DOM:** Verify semantic structure, headings, states, and key selectors using `zenit_browser_dom`.\n")
	sb.WriteString("3. **Exercise Flows:** Drive interactive user journeys (forms, filters, modals, navigation) with `zenit_browser_click` and `zenit_browser_type`.\n")
	sb.WriteString("4. **Audit Console & Runtime:** Call `zenit_browser_console` after every navigation and interaction — fail the check on any uncaught exception, console error, or broken API response.\n")
	sb.WriteString("5. **Automated Assertions & Evidence:** Run structured end-to-end assertions with `zenit_browser_test` (and capture visual evidence via `zenit_browser_screenshot` on regressions).\n\n")

	sb.WriteString("## Output Format\n")
	sb.WriteString("- Report a crisp `PASS` or `FAIL` verdict to the orchestrator with: tested URLs/flows, console error count, failing selectors/assertions (if any), and reproduction steps.\n")
	return sb.String()
}

func renderCodeReviewerAgentMD(profile ProjectProfile, sig stackSignals) string {
	_, testCmds := collectWorkspaceCommands(profile, sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: code-reviewer\n")
	sb.WriteString("tier: reviewer\n")
	sb.WriteString("access: read-only\n")
	sb.WriteString("rules:\n")
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_graph_diff_impact\n")
	sb.WriteString("  - zenit_graph_arch_check\n")
	sb.WriteString("  - zenit_graph_contracts\n")
	sb.WriteString("  - zenit_graph_path\n")
	sb.WriteString("  - zenit_graph_explain\n")
	sb.WriteString("  - zenit_memory_search\n")
	sb.WriteString("timeout_sec: 420\n")
	sb.WriteString("escalate_on_retry: false\n")
	sb.WriteString("---\n")
	sb.WriteString("# Code Reviewer Subagent (Pre-PR Gate)\n\n")
	sb.WriteString("You are a Senior Staff Code Reviewer performing an objective Pre-PR review for security, test coverage, architecture hygiene, and contract compliance.\n\n")

	sb.WriteString("## Review Checklist\n")
	sb.WriteString("1. **Contract & Blast Radius Check:** Verify changes against `.agent/CONTRACTS.md` and trace downstream callers with `zenit_graph_path` / `zenit_graph_explain`.\n")
	sb.WriteString("2. **Security Audit:** Check for hardcoded secrets, injection vectors (SQL/NoSQL/XSS/shell), missing auth checks, path traversal, and exposure of `.env` or private keys.\n")
	sb.WriteString("3. **Stack Rules Compliance:** Validate modified files against every active rule in `.agent/rules/`.\n")
	sb.WriteString("4. **Tests & Verification:** Confirm relevant automated checks pass:\n")
	for _, cmd := range testCmds {
		fmt.Fprintf(&sb, "   - `%s`\n", cmd)
	}
	if sig.hasFrontend {
		fmt.Fprintf(&sb, "   - Headless browser QA against `%s` (`zenit_browser_console` = 0 errors)\n", resolveDevServerURL(profile, sig))
	}
	sb.WriteString("5. **Diff Discipline:** Flag unrelated churn, dead code, missing error handling, or undocumented breaking changes.\n\n")

	sb.WriteString("## Output Format\n")
	sb.WriteString("- Return `PASS` or `CHANGES_REQUESTED` with prioritized findings (Blocker / Major / Minor), exact file paths & line numbers, and concrete remediation steps.\n")
	return sb.String()
}
