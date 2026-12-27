import { describe, expect, it } from 'vitest';
import { Workspace } from '../../core/models';
import {
  SelfDevBrowserSummary,
  SelfDevRun,
  SelfDevStatus,
  SelfDevStep,
} from '../../core/selfdev.models';
import {
  MAX_AGENT_STREAM_CHARS,
  MAX_ITERATION_CHOICES,
  TASK_PRESETS,
  VIEW_TAB_OPTIONS,
  appendBoundedStream,
  browserAvgScoreLabel,
  changedFilesCount,
  clampMaxIterations,
  devBackendUrl,
  devFrontendUrl,
  devStackBadgeStatus,
  devStackMetricSub,
  devStackMetricValue,
  effectiveAgentOutput,
  formatDuration,
  formatLogTail,
  formatStepRatio,
  formatTimestamp,
  formatVersion,
  gitMetricSub,
  gradeBadgeStatus,
  isAgentStepRunning,
  isDevStackAnyRunning,
  isSelfDevRun,
  isSelfDevTab,
  lastRunMetricSub,
  lastRunMetricValue,
  lineCountLabel,
  logTailLineCount,
  matchesZenitOpsWorkspace,
  parsePromotePort,
  phaseBadgeStatus,
  phaseLabel,
  preferRicherRun,
  prodBadgeLabel,
  prodBadgeStatus,
  prodMetricSub,
  runKindLabel,
  runPanelTitle,
  runStatusBadge,
  runStatusLabel,
  serviceBadgeLabel,
  serviceBadgeStatus,
  shortId,
  shouldShowAgentStream,
  sortAndMergeRuns,
  stepStatusIcon,
  stepStatusIconClass,
  stepTrackKey,
} from './self-dev-ui.util';

function makeStatus(overrides: Partial<SelfDevStatus> = {}): SelfDevStatus {
  return {
    isZenitOpsRepo: true,
    repoPath: '/repos/zenit-ops',
    currentVersion: '1.2.3',
    gitBranch: 'main',
    gitCommit: 'abcdef1234567890',
    gitDirty: false,
    changedFiles: [],
    hasBackup: false,
    harnessReady: true,
    toolchain: {
      goFound: true,
      nodeFound: true,
      npmFound: true,
      hasNodeModules: true,
      hasChrome: true,
    },
    devStack: {
      backendRunning: false,
      backendHealthy: false,
      backendUrl: '',
      frontendRunning: false,
      frontendHealthy: false,
      frontendUrl: '',
    },
    prod: {
      running: true,
      healthy: true,
      port: 3333,
    },
    ...overrides,
  };
}

function makeRun(overrides: Partial<SelfDevRun> = {}): SelfDevRun {
  return {
    id: 'run-1234567890abcdef',
    workspaceId: 'ws-1',
    kind: 'verify',
    status: 'PASSED',
    steps: [],
    startedAt: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

function makeStep(overrides: Partial<SelfDevStep> = {}): SelfDevStep {
  return {
    id: 'step-1',
    name: 'CSS Audit',
    phase: 'verify',
    status: 'passed',
    ...overrides,
  };
}

describe('self-dev-ui.util', () => {
  it('exposes expected studio constants', () => {
    expect(VIEW_TAB_OPTIONS.map((o) => o.value)).toEqual(['loop', 'controls', 'history']);
    expect(TASK_PRESETS.length).toBeGreaterThanOrEqual(4);
    expect(MAX_ITERATION_CHOICES.map((c) => c.value)).toEqual([1, 2, 3, 4, 5]);
    expect(MAX_AGENT_STREAM_CHARS).toBe(200_000);
  });

  it('validates tab identifiers and run objects', () => {
    expect(isSelfDevTab('loop')).toBe(true);
    expect(isSelfDevTab('controls')).toBe(true);
    expect(isSelfDevTab('history')).toBe(true);
    expect(isSelfDevTab('other')).toBe(false);

    expect(isSelfDevRun(null)).toBe(false);
    expect(isSelfDevRun({})).toBe(false);
    expect(isSelfDevRun({ id: '' })).toBe(false);
    expect(isSelfDevRun({ id: 'abc' })).toBe(true);
  });

  it('clamps max iterations and parses promote ports safely', () => {
    expect(clampMaxIterations(0)).toBe(1);
    expect(clampMaxIterations(99)).toBe(5);
    expect(clampMaxIterations('4')).toBe(4);
    expect(clampMaxIterations(undefined)).toBe(3);
    expect(clampMaxIterations('invalid')).toBeNull();

    expect(parsePromotePort('4444', 3333)).toBe(4444);
    expect(parsePromotePort('0', 3333)).toBe(3333);
    expect(parsePromotePort('99999', 3334)).toBe(3334);
    expect(parsePromotePort('abc')).toBe(3333);
  });

  it('matches zenit-ops workspaces by name, path, or layers', () => {
    const base: Workspace = {
      id: 'ws-a',
      name: 'Demo',
      path: '/srv/demo',
      group: 'default',
      defaultProvider: 'claude',
      createdAt: '2026-01-01T00:00:00Z',
      hasHarness: true,
      hasClaudeDir: false,
      runtime: {
        workspaceId: 'ws-a',
        status: 'IDLE',
        queue: [],
      },
    };
    expect(matchesZenitOpsWorkspace(base)).toBe(false);
    expect(matchesZenitOpsWorkspace({ ...base, name: 'Zenit-Ops Main' })).toBe(true);
    expect(matchesZenitOpsWorkspace({ ...base, path: '/home/dev/zenit-ops' })).toBe(true);
    expect(
      matchesZenitOpsWorkspace({
        ...base,
        layers: [
          {
            id: 'l1',
            name: 'Ops',
            path: '/opt/Zenit-Ops',
            role: 'fullstack',
            triggers: [],
            canRequest: [],
            requireApproval: false,
            maxHops: 2,
          },
        ],
      }),
    ).toBe(true);
  });

  it('bounds live agent stream output', () => {
    expect(appendBoundedStream('abc', 'def', 10)).toBe('abcdef');
    expect(appendBoundedStream('123456', '7890', 6)).toBe('567890');
  });

  it('prefers richer run snapshots and sorts merged runs newest-first', () => {
    const running = makeRun({ id: 'r1', status: 'RUNNING', steps: [makeStep()] });
    const finished = makeRun({ id: 'r1', status: 'PASSED', steps: [] });
    expect(preferRicherRun(running, finished)).toBe(finished);
    expect(preferRicherRun(finished, running)).toBe(finished);
    expect(preferRicherRun(undefined, finished)).toBe(finished);
    expect(preferRicherRun(finished, undefined)).toBe(finished);

    const fewerSteps = makeRun({ id: 'r2', steps: [makeStep()] });
    const moreSteps = makeRun({ id: 'r2', steps: [makeStep(), makeStep({ id: 's2' })] });
    expect(preferRicherRun(fewerSteps, moreSteps)).toBe(moreSteps);
    expect(preferRicherRun(moreSteps, fewerSteps)).toBe(moreSteps);

    const sparseOut = makeRun({ id: 'r3', steps: [makeStep({ output: 'ok' })] });
    const richOut = makeRun({ id: 'r3', steps: [makeStep({ output: 'longer output' })] });
    expect(preferRicherRun(sparseOut, richOut)).toBe(richOut);

    const older = makeRun({
      id: 'older',
      startedAt: '2026-12-27T09:00:00Z',
      steps: [],
    });
    const newer = makeRun({
      id: 'newer',
      startedAt: '2026-12-27T10:30:00Z',
      steps: [],
    });
    const status = makeStatus({
      activeRun: null,
      lastRun: older,
      recentRuns: [older, newer],
    });
    const detailed: Record<string, SelfDevRun> = {
      older: makeRun({ id: 'older', startedAt: '2026-12-27T09:00:00Z', steps: [makeStep()] }),
    };

    const merged = sortAndMergeRuns(status, detailed);
    expect(sortAndMergeRuns(null, detailed)).toEqual([]);
    expect(merged.map((r) => r.id)).toEqual(['newer', 'older']);
    expect(merged[1].steps.length).toBe(1);
  });

  it('formats version, git, dev-stack, and prod metrics', () => {
    expect(formatVersion('')).toBe('–');
    expect(formatVersion('2.0.0')).toBe('v2.0.0');
    expect(formatVersion('v2.1.0')).toBe('v2.1.0');

    const clean = makeStatus({ changedFiles: [] });
    expect(changedFilesCount(clean)).toBe(0);
    expect(gitMetricSub(clean)).toBe('main (abcdef1) · sauber');

    const singleDirty = makeStatus({ gitDirty: true, changedFiles: ['a.ts'], gitBranch: '', gitCommit: '' });
    expect(changedFilesCount(singleDirty)).toBe(1);
    expect(gitMetricSub(singleDirty)).toBe('detached · 1 Datei geändert');

    const numericDirty = makeStatus({ gitDirty: true, changedFiles: 3 });
    expect(changedFilesCount(numericDirty)).toBe(3);
    expect(gitMetricSub(numericDirty)).toBe('main (abcdef1) · 3 Dateien geändert');

    expect(isDevStackAnyRunning(clean)).toBe(false);
    expect(devBackendUrl(clean)).toBe('http://127.0.0.1:3334');
    expect(devFrontendUrl(clean)).toBe('http://127.0.0.1:4200');
    expect(devStackBadgeStatus(clean)).toBe('neutral');
    expect(devStackMetricValue(clean)).toBe('Gestoppt');
    expect(devStackMetricSub(clean)).toBe(':3334 aus · :4200 aus');

    const partial = makeStatus({
      devStack: {
        backendRunning: true,
        backendHealthy: true,
        backendUrl: 'http://localhost:3334',
        frontendRunning: false,
        frontendHealthy: false,
        frontendUrl: 'http://localhost:4200',
      },
    });
    expect(isDevStackAnyRunning(partial)).toBe(true);
    expect(devBackendUrl(partial)).toBe('http://localhost:3334');
    expect(devFrontendUrl(partial)).toBe('http://localhost:4200');
    expect(devStackBadgeStatus(partial)).toBe('warning');
    expect(devStackMetricValue(partial)).toBe('Teilweise (1/2)');
    expect(devStackMetricSub(partial)).toBe(':3334 gesund · :4200 aus');

    const starting = makeStatus({
      devStack: {
        backendRunning: true,
        backendHealthy: false,
        backendUrl: '',
        frontendRunning: true,
        frontendHealthy: false,
        frontendUrl: '',
      },
    });
    expect(devStackMetricValue(starting)).toBe('Startet (2/2)');
    expect(devStackMetricSub(starting)).toBe(':3334 läuft · :4200 läuft');

    const healthyStack = makeStatus({
      devStack: {
        backendRunning: true,
        backendHealthy: true,
        backendUrl: '',
        frontendRunning: true,
        frontendHealthy: true,
        frontendUrl: '',
      },
    });
    expect(devStackBadgeStatus(healthyStack)).toBe('success');
    expect(devStackMetricValue(healthyStack)).toBe('Online (2/2)');

    expect(prodMetricSub(clean)).toBe(':3333 gesund · noch kein *.prev');
    expect(prodBadgeStatus(clean)).toBe('success');
    expect(prodBadgeLabel(clean)).toBe(':3333 gesund');

    const backupProd = makeStatus({
      hasBackup: true,
      prod: { running: true, healthy: false, port: 4000 },
    });
    expect(prodMetricSub(backupProd)).toBe(':4000 läuft · *.prev vorhanden');
    expect(prodBadgeStatus(backupProd)).toBe('warning');
    expect(prodBadgeLabel(backupProd)).toBe(':4000 läuft');

    const stoppedProd = makeStatus({ prod: { running: false, healthy: false, port: 0 } });
    expect(prodBadgeStatus(stoppedProd)).toBe('neutral');
    expect(prodBadgeLabel(stoppedProd)).toBe(':3333 inaktiv');
  });

  it('formats last run metrics and badge/icon mappings', () => {
    expect(lastRunMetricValue(null)).toBe('Ausstehend');
    expect(lastRunMetricSub(null)).toBe('Noch keine Verifikation ausgeführt');

    const runWithSteps = makeRun({
      kind: 'auto-loop',
      status: 'READY_TO_PROMOTE',
      durationSec: 12.4,
      steps: [makeStep(), makeStep({ id: 's2', status: 'failed' })],
    });
    expect(lastRunMetricValue(runWithSteps)).toBe('1/2 Gates');
    expect(lastRunMetricSub(runWithSteps)).toBe('Autonomer Loop · Bereit für Promote · 12 s');

    const runNoSteps = makeRun({ kind: 'promote', status: 'RUNNING', steps: [] });
    expect(lastRunMetricValue(runNoSteps)).toBe('Läuft');
    expect(runPanelTitle(runNoSteps)).toBe('Live-Lauf: Self-Promote');
    expect(runPanelTitle(runWithSteps)).toBe('Lauf-Details: Autonomer Loop');

    expect(serviceBadgeStatus(false, false)).toBe('neutral');
    expect(serviceBadgeStatus(true, false)).toBe('warning');
    expect(serviceBadgeStatus(true, true)).toBe('success');
    expect(serviceBadgeLabel(false, false)).toBe('Gestoppt');
    expect(serviceBadgeLabel(true, false)).toBe('Läuft');
    expect(serviceBadgeLabel(true, true)).toBe('Gesund');

    expect(runKindLabel('auto-loop')).toBe('Autonomer Loop');
    expect(runKindLabel('verify')).toBe('Verifikation');
    expect(runKindLabel('promote')).toBe('Self-Promote');
    expect(runKindLabel('rollback')).toBe('Rollback');

    expect(runStatusLabel('RUNNING')).toBe('Läuft');
    expect(runStatusLabel('PASSED')).toBe('Bestanden');
    expect(runStatusLabel('READY_TO_PROMOTE')).toBe('Bereit für Promote');
    expect(runStatusLabel('FAILED')).toBe('Fehlgeschlagen');
    expect(runStatusLabel('CANCELED')).toBe('Abgebrochen');

    expect(runStatusBadge('RUNNING')).toBe('info');
    expect(runStatusBadge('PASSED')).toBe('success');
    expect(runStatusBadge('READY_TO_PROMOTE')).toBe('success');
    expect(runStatusBadge('FAILED')).toBe('danger');
    expect(runStatusBadge('CANCELED')).toBe('warning');

    expect(phaseLabel('agent')).toBe('Agent');
    expect(phaseLabel('verify')).toBe('Verify');
    expect(phaseLabel('browser')).toBe('Browser');
    expect(phaseLabel('promote')).toBe('Promote');
    expect(phaseLabel('rollback')).toBe('Rollback');

    expect(phaseBadgeStatus('agent')).toBe('info');
    expect(phaseBadgeStatus('browser')).toBe('info');
    expect(phaseBadgeStatus('promote')).toBe('success');
    expect(phaseBadgeStatus('rollback')).toBe('warning');
    expect(phaseBadgeStatus('verify')).toBe('neutral');

    expect(stepStatusIcon('passed')).toBe('check_circle');
    expect(stepStatusIcon('failed')).toBe('cancel');
    expect(stepStatusIcon('skipped')).toBe('skip_next');
    expect(stepStatusIcon('pending')).toBe('schedule');

    expect(stepStatusIconClass('passed')).toBe('sd-icon--success');
    expect(stepStatusIconClass('failed')).toBe('sd-icon--danger');
    expect(stepStatusIconClass('pending')).toBe('sd-icon--muted');

    expect(stepTrackKey(makeStep({ id: 'abc', iteration: 2 }), 3)).toBe('abc:2:3');
    expect(stepTrackKey(makeStep({ id: '' }), 4)).toBe('step:4');
  });

  it('computes agent stream visibility, step ratios, and browser summaries', () => {
    const run = makeRun({
      id: 'run-x',
      status: 'RUNNING',
      agentOutput: 'short',
      steps: [
        makeStep({ id: 'a1', phase: 'agent', status: 'running' }),
        makeStep({ id: 'v1', phase: 'verify', status: 'passed' }),
      ],
    });
    expect(formatStepRatio(makeRun({ steps: [] }))).toBe('0/0');
    expect(formatStepRatio(run)).toBe('1/2');
    expect(effectiveAgentOutput(run, { 'run-x': 'longer live output' })).toBe('longer live output');
    expect(effectiveAgentOutput(run, { 'run-x': 'no' })).toBe('short');
    expect(isAgentStepRunning(run)).toBe(true);
    expect(isAgentStepRunning({ ...run, status: 'PASSED' })).toBe(false);
    expect(shouldShowAgentStream(run, {})).toBe(true);
    expect(shouldShowAgentStream(makeRun({ status: 'PASSED', agentOutput: '  ' }), {})).toBe(false);

    expect(gradeBadgeStatus('A+', true)).toBe('success');
    expect(gradeBadgeStatus('B', true)).toBe('success');
    expect(gradeBadgeStatus('C', true)).toBe('warning');
    expect(gradeBadgeStatus('D', true)).toBe('danger');
    expect(gradeBadgeStatus('A', false)).toBe('danger');

    const browserResults: SelfDevBrowserSummary[] = [
      {
        route: '/',
        url: 'http://127.0.0.1:4200/',
        passed: true,
        score: 96,
        grade: 'A',
        consoleErrors: 0,
        networkErrors: 0,
      },
      {
        route: '/self-dev',
        url: 'http://127.0.0.1:4200/self-dev',
        passed: false,
        score: 64,
        grade: 'C',
        consoleErrors: 1,
        networkErrors: 0,
      },
    ];
    expect(browserAvgScoreLabel([])).toBe('–');
    expect(browserAvgScoreLabel(browserResults)).toBe('Ø 80/100 (1/2 grün)');
  });

  it('formats durations, line counts, short IDs, log tails, and timestamps', () => {
    expect(lineCountLabel('one')).toBe('1 Zeile');
    expect(lineCountLabel('one\ntwo\nthree')).toBe('3 Zeilen');

    expect(shortId('')).toBe('–');
    expect(shortId('short')).toBe('short');
    expect(shortId('1234567890abcdef')).toBe('1234567890abcd');

    expect(formatDuration(undefined)).toBe('–');
    expect(formatDuration(0)).toBe('–');
    expect(formatDuration(Number.NaN)).toBe('–');
    expect(formatDuration(3.46)).toBe('3,5 s');
    expect(formatDuration(42.2)).toBe('42 s');
    expect(formatDuration(125)).toBe('2 m 5 s');

    expect(formatLogTail(null)).toBe('');
    expect(formatLogTail(['a', 'b'])).toBe('a\nb');
    expect(formatLogTail('x\ny')).toBe('x\ny');
    expect(logTailLineCount(null)).toBe(0);
    expect(logTailLineCount(['a', 'b'])).toBe(2);
    expect(logTailLineCount('   ')).toBe(0);
    expect(logTailLineCount('x\ny\nz')).toBe(3);

    expect(formatTimestamp(undefined)).toBe('–');
    expect(formatTimestamp('not-a-date')).toBe('not-a-date');
    expect(formatTimestamp('2026-12-27T10:00:00Z')).toMatch(/\d{2}\.\d{2}\./);
  });
});
