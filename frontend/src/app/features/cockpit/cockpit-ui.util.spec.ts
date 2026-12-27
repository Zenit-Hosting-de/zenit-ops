import { describe, expect, it } from 'vitest';
import type {
  AgentBriefReport,
  ContextPressure,
  DetectedSolutionGroup,
  DirEntry,
  DoctorReport,
  LayerConfig,
  PipelineRun,
  ProjectTask,
  ProviderStatus,
  QualityReport,
  Workspace,
  WorkspaceAuditReport,
} from '../../core/models';
import type { SelfDevStatus } from '../../core/selfdev.models';
import {
  CLI_COMMANDS,
  COMPACT_NAV_TILES,
  DAILY_LOOP_STEPS,
  QUICK_MODE_OPTIONS,
  SPECIALIST_AUDITS,
  blueprintDownloadFilename,
  buildExpressSolutionLayers,
  clampPercent,
  computeSetupGaps,
  defaultQuickLayerId,
  detectMCPTargetClients,
  diagnosticsBadgeStatus,
  diagnosticsCollapsedSummary,
  diagnosticsHeaderSummary,
  doctorIssueCount,
  doctorPillLabel,
  doctorPillStatus,
  filterActivePipelineRuns,
  formatAgentBriefSummary,
  formatCurrencyUsd,
  formatDurationSec,
  formatHeaderSubtitle,
  formatHours,
  formatNumber,
  formatPercent,
  formatPressureSub,
  formatReadinessAlertTitle,
  formatReadinessSub,
  formatTasksSub,
  formatTimestamp,
  isCockpitQuickMode,
  isOrchestratorLayer,
  isSelfDevStackRunning,
  needsSteuererHub,
  parseBlueprintBundleJson,
  parseQuickTaskInput,
  pressureAlertStatus,
  pressureBadgeStatus,
  pressureLevelLabel,
  qualityDisclosureSummary,
  quickComposerPlaceholder,
  quickSubmitIcon,
  quickSubmitLabel,
  quickTargetHint,
  readinessAlertStatus,
  readinessBadgeStatus,
  selfDevStackBadgeLabel,
  selfDevStackBadgeStatus,
  selfDevVersionBadge,
  slugifyFilename,
} from './cockpit-ui.util';

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'api',
    name: 'API Service',
    role: 'backend',
    path: '/repos/api',
    provider: 'antigravity',
    access: 'worktree-write',
    useWorktree: true,
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 4,
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  return {
    id: 'ws-1',
    name: 'Zenit Ops',
    group: 'Plattform',
    path: '/repos/zenit-ops',
    hasAgentDir: true,
    layers: [],
    runtime: {
      status: 'IDLE',
      activeJob: null,
      queue: [],
    },
    ...overrides,
  } as Workspace;
}

function makeAudit(overrides: Partial<WorkspaceAuditReport> = {}): WorkspaceAuditReport {
  return {
    averageScore: 84,
    grade: 'B',
    readyRepos: 2,
    totalRepos: 3,
    layers: [],
    ...overrides,
  } as WorkspaceAuditReport;
}

function makeQuality(overrides: Partial<QualityReport> = {}): QualityReport {
  return {
    passed: true,
    passedChecks: 6,
    failedChecks: 0,
    totalChecks: 6,
    durationSec: 12.4,
    createdAt: '2026-12-27T10:00:00Z',
    checks: [],
    ...overrides,
  } as QualityReport;
}

function makeDoctor(overrides: Partial<DoctorReport> = {}): DoctorReport {
  return {
    ok: true,
    summary: { pass: 5, warn: 0, fail: 0 },
    checks: [],
    ...overrides,
  } as DoctorReport;
}

function makeSelfDev(overrides: Partial<SelfDevStatus> = {}): SelfDevStatus {
  return {
    isZenitOpsRepo: true,
    gitBranch: 'main',
    currentVersion: '2.4.0',
    harnessReady: true,
    hasBackup: true,
    devStack: {
      backendRunning: true,
      frontendRunning: true,
      backendHealthy: true,
      frontendHealthy: true,
      backendUrl: 'http://127.0.0.1:3334',
      frontendUrl: 'http://127.0.0.1:4200',
    },
    ...overrides,
  } as SelfDevStatus;
}

function makeDirEntry(overrides: Partial<DirEntry>): DirEntry {
  return {
    name: 'repo',
    path: '/repos/repo',
    isGitRepo: true,
    hasHarness: true,
    hasClaudeDir: false,
    techStack: [],
    registered: false,
    ...overrides,
  };
}

function makeTask(overrides: Partial<ProjectTask>): ProjectTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    title: 'Sample task',
    description: '',
    status: 'backlog',
    priority: 'medium',
    tags: [],
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

describe('cockpit-ui.util constants', () => {
  it('defines quick modes, specialists, nav tiles, daily loop and CLI commands', () => {
    expect(QUICK_MODE_OPTIONS.map((o) => o.value)).toEqual(['pipeline', 'prompt', 'task']);
    expect(SPECIALIST_AUDITS.length).toBe(5);
    expect(COMPACT_NAV_TILES.length).toBe(4);
    expect(DAILY_LOOP_STEPS.map((s) => s.step)).toEqual(['1', '2', '3', '4']);
    expect(CLI_COMMANDS.length).toBe(4);
  });
});

describe('quick launcher helpers', () => {
  it('validates quick modes strictly', () => {
    expect(isCockpitQuickMode('pipeline')).toBe(true);
    expect(isCockpitQuickMode('prompt')).toBe(true);
    expect(isCockpitQuickMode('task')).toBe(true);
    expect(isCockpitQuickMode('invalid')).toBe(false);
    expect(isCockpitQuickMode('')).toBe(false);
  });

  it('detects orchestrator layers by role or id', () => {
    expect(isOrchestratorLayer(makeLayer({ role: 'Orchestrator' }))).toBe(true);
    expect(isOrchestratorLayer(makeLayer({ role: 'hub' }))).toBe(true);
    expect(isOrchestratorLayer(makeLayer({ role: ' controller ' }))).toBe(true);
    expect(isOrchestratorLayer(makeLayer({ id: 'STEUERER', role: 'service' }))).toBe(true);
    expect(isOrchestratorLayer(makeLayer({ id: 'frontend', role: 'frontend' }))).toBe(false);
  });

  it('selects default quick layer prioritizing hub, then backend, then first', () => {
    expect(defaultQuickLayerId([])).toBe('');
    const fe = makeLayer({ id: 'fe', role: 'frontend' });
    const be = makeLayer({ id: 'be', role: 'backend' });
    const hub = makeLayer({ id: 'hub', role: 'orchestrator' });
    expect(defaultQuickLayerId([fe, be, hub])).toBe('hub');
    expect(defaultQuickLayerId([fe, be])).toBe('be');
    expect(defaultQuickLayerId([fe])).toBe('fe');
  });

  it('returns placeholders, labels, icons and target hints for each mode', () => {
    expect(quickComposerPlaceholder('pipeline', true)).toContain('Steuerer-Hub');
    expect(quickComposerPlaceholder('pipeline', false)).toContain('Pipeline');
    expect(quickComposerPlaceholder('prompt', false)).toContain('Anweisung');
    expect(quickComposerPlaceholder('task', false)).toContain('Sprint-Board');

    expect(quickSubmitLabel('task')).toBe('Anlegen');
    expect(quickSubmitLabel('pipeline')).toBe('Starten');
    expect(quickSubmitLabel('prompt')).toBe('Starten');

    expect(quickSubmitIcon('pipeline')).toBe('alt_route');
    expect(quickSubmitIcon('task')).toBe('add_task');
    expect(quickSubmitIcon('prompt')).toBe('play_arrow');

    const hub = makeLayer({ id: 'steuerer', name: 'Hub', role: 'orchestrator' });
    const api = makeLayer({ id: 'api', name: 'API', role: 'backend' });
    expect(quickTargetHint('task', api, 'Demo')).toBe('Task-Board · Layer API');
    expect(quickTargetHint('task', undefined, 'Demo')).toBe('Task-Board · Gesamt-Projekt');
    expect(quickTargetHint('pipeline', hub, 'Demo')).toContain('Steuerer-Hub (Hub)');
    expect(quickTargetHint('prompt', api, 'Demo')).toBe('Ziel: API');
    expect(quickTargetHint('prompt', undefined, '')).toBe('Master-Orchestrator (Workspace)');
  });

  it('parses quick task title and optional multi-line description', () => {
    expect(parseQuickTaskInput('  Fix login bug  ')).toEqual({
      title: 'Fix login bug',
      description: undefined,
    });
    expect(parseQuickTaskInput('Add audit\nLine 2\nLine 3\n')).toEqual({
      title: 'Add audit',
      description: 'Line 2\nLine 3',
    });
  });
});

describe('pipeline, setup & MCP helpers', () => {
  it('merges live pipeline runs over fetched runs and filters active statuses', () => {
    const fetched = [
      { id: 'r1', status: 'RUNNING' },
      { id: 'r2', status: 'COMPLETED' },
      { id: 'r3', status: 'QUEUED' },
    ] as PipelineRun[];
    const live = [
      { id: 'r1', status: 'FAILED' },
      { id: 'r4', status: 'AWAITING_APPROVAL' },
    ] as PipelineRun[];
    const active = filterActivePipelineRuns(fetched, live);
    expect(active.map((r) => r.id)).toEqual(['r3', 'r4']);
  });

  it('detects when multi-repo workspace lacks a Steuerer-Hub', () => {
    expect(needsSteuererHub(null)).toBe(false);
    expect(needsSteuererHub(makeWorkspace({ layers: [makeLayer({ id: 'one' })] }))).toBe(false);
    expect(
      needsSteuererHub(makeWorkspace({ layers: [makeLayer({ id: 'a' }), makeLayer({ id: 'b' })] })),
    ).toBe(true);
    expect(
      needsSteuererHub(
        makeWorkspace({
          layers: [makeLayer({ id: 'a' }), makeLayer({ id: 'steuerer', role: 'orchestrator' })],
        }),
      ),
    ).toBe(false);
  });

  it('computes setup gaps accurately', () => {
    expect(computeSetupGaps(null, null, false)).toEqual([]);
    expect(
      computeSetupGaps(
        makeWorkspace({ hasAgentDir: false }),
        makeAudit({ averageScore: 60 }),
        true,
      ).map((g) => g.id),
    ).toEqual(['agent-dir', 'readiness', 'hub']);
    expect(
      computeSetupGaps(makeWorkspace({ hasAgentDir: true }), makeAudit({ averageScore: 80 }), false),
    ).toEqual([]);
  });

  it('detects MCP target clients from found providers without duplicates', () => {
    const providers = [
      { id: 'antigravity', found: true },
      { id: 'gemini-cli', found: false },
      { id: 'codex', found: true },
      { id: 'antigravity', found: true },
    ] as ProviderStatus[];
    expect(detectMCPTargetClients(providers)).toEqual(['agents', 'cursor', 'antigravity', 'codex']);
  });

  it('builds express solution layers with deduplicated ids, hub routing and hooks', () => {
    const group: DetectedSolutionGroup = {
      name: 'Acme Suite',
      parentPath: '/repos/acme',
      suggestedTopology: 'steuerer-hub',
      alreadyRegistered: false,
      repos: [
        makeDirEntry({
          name: 'acme-daemon',
          path: '/repos/acme/daemon',
          suggestedRole: 'daemon',
          techStack: ['Go'],
        }),
        makeDirEntry({
          name: 'acme-ui',
          path: '/repos/acme/ui',
          suggestedRole: 'ui-lib',
          techStack: ['TypeScript'],
        }),
        makeDirEntry({
          name: 'acme-web',
          path: '/repos/acme/web',
          suggestedRole: 'frontend',
          techStack: ['Angular'],
        }),
        makeDirEntry({
          name: 'acme-web',
          path: '/repos/acme/web-2',
          suggestedRole: 'frontend',
          techStack: ['Angular'],
        }),
      ],
    };
    const layers = buildExpressSolutionLayers(group, 'antigravity');
    expect(layers).toHaveLength(5);
    expect(layers[0].id).toBe('steuerer');
    expect(layers[0].triggers).toEqual(['daemon', 'acme-ui', 'acme-web', 'acme-web-2']);
    expect(layers[1].postHook).toBe('go test ./...');
    expect(layers[2].postHook).toBe('npm run build:lib');
    expect(layers[2].requireApproval).toBe(true);
    expect(layers[3].canRequest).toEqual(['acme-ui', 'steuerer']);
    expect(layers[3].model).toBe('gemini-4-hydrogen');
    expect(layers[4].id).toBe('acme-web-2');

    const nonAgyLayers = buildExpressSolutionLayers(group, 'claude');
    expect(nonAgyLayers[0].model).toBe('');
    expect(nonAgyLayers[1].effort).toBe('');
  });
});

describe('self-dev & doctor/diagnostics helpers', () => {
  it('formats self-dev version and stack badges', () => {
    expect(selfDevVersionBadge(makeSelfDev())).toBe('main · v2.4.0');
    expect(selfDevVersionBadge(makeSelfDev({ gitBranch: '', currentVersion: 'v3.0.0' }))).toBe(
      'v3.0.0',
    );
    expect(selfDevVersionBadge(makeSelfDev({ gitBranch: ' ', currentVersion: 'dev' }))).toBe('dev');
    expect(selfDevVersionBadge(makeSelfDev({ gitBranch: '', currentVersion: '' }))).toBe(
      'zenit-ops',
    );

    expect(isSelfDevStackRunning(makeSelfDev())).toBe(true);
    expect(selfDevStackBadgeStatus(makeSelfDev())).toBe('success');
    expect(selfDevStackBadgeLabel(makeSelfDev())).toBe('bereit');

    const starting = makeSelfDev({
      devStack: {
        backendRunning: true,
        frontendRunning: false,
        backendHealthy: false,
        frontendHealthy: false,
        backendUrl: 'http://127.0.0.1:3334',
        frontendUrl: 'http://127.0.0.1:4200',
      },
    });
    expect(isSelfDevStackRunning(starting)).toBe(false);
    expect(selfDevStackBadgeStatus(starting)).toBe('warning');
    expect(selfDevStackBadgeLabel(starting)).toBe('startet');

    const idle = makeSelfDev({
      devStack: {
        backendRunning: false,
        frontendRunning: false,
        backendHealthy: false,
        frontendHealthy: false,
        backendUrl: 'http://127.0.0.1:3334',
        frontendUrl: 'http://127.0.0.1:4200',
      },
    });
    expect(selfDevStackBadgeStatus(idle)).toBe('neutral');
    expect(selfDevStackBadgeLabel(idle)).toBe('inaktiv');
  });

  it('summarizes doctor and quality diagnostics state', () => {
    expect(doctorIssueCount(null)).toBe(0);
    expect(doctorPillStatus(null)).toBe('neutral');
    expect(doctorPillLabel(null)).toBe('System');

    const docOk = makeDoctor();
    expect(doctorPillStatus(docOk)).toBe('success');
    expect(doctorPillLabel(docOk)).toBe('System OK');

    const docWarn = makeDoctor({ ok: false, summary: { pass: 3, warn: 1, fail: 0 } });
    expect(doctorIssueCount(docWarn)).toBe(1);
    expect(doctorPillStatus(docWarn)).toBe('warning');
    expect(doctorPillLabel(docWarn)).toBe('1 System-Hinweis');

    const docFail = makeDoctor({ ok: false, summary: { pass: 2, warn: 1, fail: 2 } });
    expect(doctorIssueCount(docFail)).toBe(3);
    expect(doctorPillStatus(docFail)).toBe('danger');
    expect(doctorPillLabel(docFail)).toBe('3 System-Hinweise');

    const qrPass = makeQuality();
    const qrFail = makeQuality({ passed: false, passedChecks: 4, failedChecks: 2 });
    expect(diagnosticsBadgeStatus(qrPass, docFail)).toBe('success');
    expect(diagnosticsBadgeStatus(qrFail, docOk)).toBe('danger');
    expect(diagnosticsBadgeStatus(null, docWarn)).toBe('warning');
    expect(diagnosticsBadgeStatus(null, null)).toBe('neutral');

    expect(diagnosticsHeaderSummary(qrPass, docWarn)).toBe('Diagnose: 6/6 OK · 1 Hinweise');
    expect(diagnosticsHeaderSummary(null, docWarn)).toBe('Diagnose: 3/4 OK · 1 Hinweise');
    expect(diagnosticsHeaderSummary(null, null)).toBe('Diagnose: Bereit');

    expect(qualityDisclosureSummary(null)).toContain('Knopfdruck');
    expect(qualityDisclosureSummary(qrFail)).toContain('Fehlgeschlagen · 4/6 Checks');
    expect(diagnosticsCollapsedSummary(null)).toContain('eingeklappt');
    expect(diagnosticsCollapsedSummary(qrPass)).toContain('Team-Blueprint');
  });
});

describe('status, blueprint, and formatting helpers', () => {
  it('maps readiness and context pressure levels to statuses and labels', () => {
    expect(readinessBadgeStatus(80)).toBe('success');
    expect(readinessBadgeStatus(65)).toBe('info');
    expect(readinessBadgeStatus(45)).toBe('warning');
    expect(readinessBadgeStatus(20)).toBe('danger');
    expect(readinessAlertStatus(59)).toBe('warning');
    expect(readinessAlertStatus(60)).toBe('info');

    expect(pressureBadgeStatus('healthy')).toBe('success');
    expect(pressureBadgeStatus('warning')).toBe('warning');
    expect(pressureBadgeStatus('critical')).toBe('danger');
    expect(pressureAlertStatus('critical')).toBe('danger');
    expect(pressureAlertStatus('warning')).toBe('warning');
    expect(pressureLevelLabel('healthy')).toBe('Gesund');
    expect(pressureLevelLabel('warning')).toBe('Erhöht');
    expect(pressureLevelLabel('critical')).toBe('Kritisch');
  });

  it('slugifies blueprint filenames and parses blueprint JSON safely', () => {
    expect(slugifyFilename('Zenit Ops / Core!')).toBe('zenit-ops-core');
    expect(slugifyFilename('***')).toBe('workspace');
    expect(blueprintDownloadFilename('My App')).toBe('my-app-blueprint.json');
    expect(blueprintDownloadFilename(undefined)).toBe('workspace-blueprint.json');

    expect(parseBlueprintBundleJson('   ')).toEqual({
      error: 'Bitte lade eine Blueprint-JSON-Datei oder füge JSON ein.',
    });
    expect(parseBlueprintBundleJson('[1,2,3]')).toEqual({
      error: 'JSON konnte nicht geparst werden: Ungültiges JSON-Objekt.',
    });
    const invalid = parseBlueprintBundleJson('{bad');
    expect('error' in invalid && invalid.error.startsWith('JSON konnte nicht geparst werden:')).toBe(
      true,
    );
    const valid = parseBlueprintBundleJson('{"schemaVersion":"zenit-ops-blueprint/v1"}');
    expect('bundle' in valid && valid.bundle.schemaVersion).toBe('zenit-ops-blueprint/v1');
  });

  it('formats German numbers, durations, timestamps, and subtitles cleanly', () => {
    expect(formatNumber(undefined)).toBe('0');
    expect(formatNumber(Number.NaN)).toBe('0');
    expect(formatNumber(1234.6)).toBe('1.235');

    expect(formatPercent(undefined)).toBe('0');
    expect(formatPercent(72.34)).toBe('72,3');
    expect(formatCurrencyUsd(3.5)).toBe('3,50');
    expect(formatCurrencyUsd(null)).toBe('0,00');

    expect(formatHours(0.001)).toBe('1\u00a0Min.');
    expect(formatHours(0.5)).toBe('30\u00a0Min.');
    expect(formatHours(2.25)).toBe('2,3\u00a0Std.');

    expect(formatDurationSec(-1)).toBe('0\u00a0s');
    expect(formatDurationSec(Number.NaN)).toBe('0\u00a0s');
    expect(formatDurationSec(12.4)).toBe('12,4\u00a0s');
    expect(formatDurationSec(120)).toBe('2\u00a0m');
    expect(formatDurationSec(125)).toBe('2\u00a0m\u00a05\u00a0s');

    expect(formatTimestamp(undefined)).toBe('—');
    expect(formatTimestamp('not-a-date')).toBe('not-a-date');
    expect(formatTimestamp('2026-12-27T10:15:30Z')).toMatch(/\d{2}\.\d{2}/);

    expect(clampPercent(-10)).toBe(0);
    expect(clampPercent(150)).toBe(100);
    expect(clampPercent(Number.NaN)).toBe(0);
    expect(clampPercent(42)).toBe(42);

    expect(formatHeaderSubtitle(null, null)).toContain('Startpunkt');
    expect(
      formatHeaderSubtitle(makeWorkspace({ group: '' }), makeAudit({ totalRepos: 1 })),
    ).toBe('Zenit Ops · Standard · 1 Repository');
    expect(
      formatHeaderSubtitle(makeWorkspace(), makeAudit({ totalRepos: 3 })),
    ).toBe('Zenit Ops · Plattform · 3 Repositories');

    expect(formatAgentBriefSummary(null, true)).toContain('geladen');
    expect(formatAgentBriefSummary(null, false)).toContain('Code-Graph-Brief');
    const brief = {
      totalFiles: 120,
      totalNodes: 850,
      cycleCount: 2,
      contractCoverage: 91,
    } as AgentBriefReport;
    expect(formatAgentBriefSummary(brief, false)).toBe(
      '120 Dateien · 850 Knoten · 2 Zyklen · API-Coverage 91\u00a0%',
    );

    expect(formatReadinessSub(null, true)).toBe('Prüfe Repositories…');
    expect(formatReadinessSub(null, false)).toBe('Noch nicht geprüft');
    expect(formatReadinessSub(makeAudit(), false)).toBe('Note B · 2/3 Repos optimal');
    expect(formatReadinessAlertTitle(makeAudit({ readyRepos: 2, totalRepos: 3 }))).toContain(
      '1 Repo',
    );
    expect(formatReadinessAlertTitle(makeAudit({ readyRepos: 1, totalRepos: 3 }))).toContain(
      '2 Repos',
    );

    expect(formatPressureSub(null, true)).toBe('Prüfe Kontext-Druck…');
    expect(formatPressureSub(null, false)).toBe('Keine aktive Session');
    const pWarn = {
      level: 'warning',
      recommendHandoff: true,
      estimatedTokens: 50000,
      contextWindow: 100000,
    } as ContextPressure;
    expect(formatPressureSub(pWarn, false)).toBe('Erhöht · Handoff empfohlen');
    const pOk = { ...pWarn, level: 'healthy', recommendHandoff: false } as ContextPressure;
    expect(formatPressureSub(pOk, false)).toBe('Gesund · 50.000 / 100.000 Tok');

    expect(formatTasksSub([])).toBe('Keine Aufgaben im Kanban-Board');
    expect(formatTasksSub([makeTask({ status: 'done' })])).toBe('Alle 1 Aufgaben erledigt');
    expect(
      formatTasksSub([makeTask({ id: 't1', status: 'in_progress' }), makeTask({ id: 't2', status: 'backlog' })]),
    ).toBe('1 in Arbeit · 2 gesamt');
    expect(formatTasksSub([makeTask({ status: 'backlog' })])).toBe('1 Aufgaben gesamt');
  });
});
