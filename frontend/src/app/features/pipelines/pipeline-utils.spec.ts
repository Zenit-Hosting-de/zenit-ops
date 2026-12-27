import { describe, expect, it } from 'vitest';
import {
  BusEvent,
  DirEntry,
  LayerConfig,
  PipelineLiveSnapshot,
  PipelineReview,
  PipelineRun,
  SteuererHubView,
} from '../../core/models';
import {
  ParallelPipelineRun,
  blockedLayersList,
  computeLiveRunCost,
  computeLiveRunDurationSec,
  computeLiveRunTotalTokens,
  computeRunWorktreeChanges,
  connectorSymbol,
  deployDurationLabel,
  deployStatusLabel,
  eventBelongsToRun,
  eventLayerId,
  failedHookOutput,
  failedLayersCount,
  firstFailedHookLayer,
  firstResumableLayer,
  formatArtifactContent,
  formatBytes,
  formatCostUsd,
  formatDuration,
  formatModelEffort,
  formatTokens,
  hasFailedHook,
  hasMergeErrors,
  hasPartialSuccess,
  hubDirectEdges,
  hubDispatchStatus,
  hubEdgeBadgeStatus,
  hubMediationEdges,
  hubNodeBadgeStatus,
  hubNodeClass,
  hubRootNode,
  hubSpokeNodes,
  isLongSubtaskPrompt,
  isPrimaryApproval,
  isVerifierChangesRequested,
  layerBadgeStatus,
  liveEventBadgeStatus,
  liveEventLabel,
  modelBadgeStatus,
  nodeClass,
  pendingApprovalsList,
  phaseBadgeStatus,
  phaseLabel,
  prLinkLabel,
  resumeReason,
  runBadgeStatus,
  runLayerStats,
  runReviewFindings,
  splitCSV,
  verifierBadgeStatus,
} from './pipeline-format.util';
import {
  applyAutoDetectedPaths,
  buildAntigravityNeonHydrogenPreset,
  buildAntigravityWithBrowserQAPreset,
  buildDefaultMultiRepoPreset,
  buildDeployProfilePreset,
  buildQuickWorkerUpdate,
  buildSteuererHubPreset,
  computeCommonParentPath,
  resolvePresetPathsFromEntries,
} from './pipeline-presets.util';

function makeRun(overrides: Partial<ParallelPipelineRun> = {}): ParallelPipelineRun {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    startLayer: 'backend',
    ticket: 'Implement feature X',
    hopCount: 1,
    maxHops: 4,
    status: 'RUNNING',
    useWorktrees: true,
    autoRetry: true,
    layerOrder: ['backend', 'frontend', 'daemon'],
    layers: {
      backend: {
        layerId: 'backend',
        layerName: 'Backend',
        status: 'DONE',
        provider: 'antigravity',
        retryCount: 0,
        runtimeSec: 12,
        totalTokens: 1200,
        costUsd: 0.05,
        repoPath: '/repo/backend',
      },
      frontend: {
        layerId: 'frontend',
        layerName: 'Frontend',
        status: 'RUNNING',
        provider: 'antigravity',
        retryCount: 0,
        runtimeSec: 5,
        totalTokens: 800,
        costUsd: 0.02,
        repoPath: '/repo/frontend',
      },
      daemon: {
        layerId: 'daemon',
        layerName: 'Daemon',
        status: 'FAILED_HOOK',
        provider: 'antigravity',
        retryCount: 1,
        runtimeSec: 8,
        lastError: 'go test failed',
        hookStatus: 'FAILED',
        hookOutput: 'FAIL TestSync',
        repoPath: '/repo/daemon',
      },
    },
    history: [],
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T10:00:10Z',
    ...overrides,
  };
}

function makeLayer(overrides: Partial<LayerConfig>): LayerConfig {
  return {
    id: 'layer',
    name: 'Layer',
    path: '.',
    provider: '',
    model: '',
    postHook: '',
    contractFile: '',
    watchPatterns: [],
    useWorktree: true,
    triggers: [],
    canRequest: [],
    requireApproval: false,
    autoBranchPrefix: 'feat/agent-',
    maxHops: 2,
    ...overrides,
  };
}

describe('pipeline-format.util', () => {
  it('formats durations, tokens, costs, bytes, and artifact contents', () => {
    expect(formatDuration(0)).toBe('0s');
    expect(formatDuration(65)).toBe('1m 05s');
    expect(formatDuration(3661)).toBe('1:01:01');
    expect(formatTokens(1500)).toContain('1.500');
    expect(formatCostUsd(0.12345)).toBe('$0.1235');
    expect(formatCostUsd(-1)).toBe('$0.0000');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(2048)).toBe('2.0 KB');
    expect(formatBytes(2 * 1024 * 1024)).toBe('2.0 MB');
    expect(formatArtifactContent(null)).toBe('(leer)');
    expect(formatArtifactContent('plain')).toBe('plain');
    expect(formatArtifactContent({ ok: true })).toContain('"ok": true');
  });

  it('splits CSV values and formats model/effort labels and badges', () => {
    expect(splitCSV(' backend , , frontend,daemon ')).toEqual(['backend', 'frontend', 'daemon']);
    expect(modelBadgeStatus('gemini-4-hydrogen')).toBe('success');
    expect(modelBadgeStatus('gemini-4-neon')).toBe('info');
    expect(modelBadgeStatus('other')).toBe('neutral');
    expect(formatModelEffort('gemini-4-neon', 'high')).toBe('gemini-4-neon · high');
    expect(formatModelEffort('', 'low')).toBe('Auto · low');
    expect(formatModelEffort('', '')).toBe('');
  });

  it('maps layer, run, phase, and hub statuses to expected CSS classes and badge states', () => {
    expect(nodeClass('RUNNING')).toBe('ops-pipe-node--running');
    expect(nodeClass('AWAITING_APPROVAL')).toBe('ops-pipe-node--approval');
    expect(nodeClass('DONE')).toBe('ops-pipe-node--done');
    expect(nodeClass('FAILED_HOOK')).toBe('ops-pipe-node--failed');
    expect(layerBadgeStatus('DONE')).toBe('success');
    expect(layerBadgeStatus('FAILED')).toBe('danger');
    expect(runBadgeStatus('RUNNING')).toBe('info');
    expect(runBadgeStatus('BLOCKED')).toBe('warning');
    expect(phaseLabel('post_hook')).toBe('Phase: postHook');
    expect(phaseBadgeStatus('diff_gate')).toBe('success');
    expect(hubNodeClass('FAILED_HOOK')).toBe('pipe-hub-node--failed');
    expect(hubNodeBadgeStatus('SKIPPED')).toBe('neutral');
    expect(hubEdgeBadgeStatus('dispatched')).toBe('info');
    expect(hubEdgeBadgeStatus('passed')).toBe('success');
  });

  it('queries Steuerer-Hub topology nodes and edges', () => {
    const hubView: SteuererHubView = {
      hubLayerId: 'steuerer',
      nodes: [
        { id: 'steuerer', name: 'Hub', role: 'orchestrator', status: 'DONE' },
        { id: 'backend', name: 'Backend', role: 'backend', status: 'RUNNING' },
        { id: 'frontend', name: 'Frontend', role: 'frontend', status: 'SKIPPED' },
      ],
      edges: [
        { from: 'steuerer', to: 'backend', kind: 'dispatch', status: 'running' },
        { from: 'frontend', to: 'ui-lib', kind: 'direct', status: 'allowed' },
        { from: 'backend', to: 'steuerer', kind: 'mediation', status: 'queued' },
      ],
    };
    expect(hubRootNode(hubView)?.id).toBe('steuerer');
    expect(hubSpokeNodes(hubView).map((n) => n.id)).toEqual(['backend', 'frontend']);
    expect(hubDirectEdges(hubView)).toHaveLength(1);
    expect(hubMediationEdges(hubView)).toHaveLength(1);
    expect(hubDispatchStatus(hubView, 'backend')).toBe('running');
    expect(hubDispatchStatus(hubView, 'missing')).toBe('');
  });

  it('computes layer stats, partial success, resume helpers, and findings', () => {
    const run = makeRun({
      synthesis: {
        verdict: 'WARN',
        verifierVerdict: 'CHANGES_REQUESTED',
        summary: 'Needs fix',
        completedLayers: ['backend'],
        criticalFindings: 1,
        warningFindings: 0,
        generatedAt: '2026-12-27T10:01:00Z',
      },
    });
    run.layers!['backend'].reviewFindings = [
      {
        severity: 'critical',
        category: 'quality',
        repo: 'backend',
        file: 'api.go',
        line: 42,
        message: 'Missing check',
      },
      {
        severity: 'critical',
        category: 'quality',
        repo: 'backend',
        file: 'api.go',
        line: 42,
        message: 'Missing check',
      },
    ];

    const stats = runLayerStats(run);
    expect(stats.total).toBe(3);
    expect(stats.done).toBe(1);
    expect(stats.running).toBe(1);
    expect(stats.failed).toBe(1);
    expect(stats.failedHook).toBe(1);
    expect(hasPartialSuccess(run)).toBe(true);
    expect(firstResumableLayer(run)).toBe('daemon');
    expect(firstFailedHookLayer(run)).toBe('daemon');
    expect(failedLayersCount(run)).toBe(1);
    expect(hasFailedHook(run)).toBe(true);
    expect(failedHookOutput(run)).toBe('FAIL TestSync');
    expect(resumeReason(run)).toBe('go test failed');
    expect(isVerifierChangesRequested(run)).toBe(true);
    expect(verifierBadgeStatus(run.synthesis!)).toBe('danger');
    expect(runReviewFindings(run)).toHaveLength(1);
  });

  it('collects parallel approvals and blocked HITL layers in layerOrder', () => {
    const run = makeRun({
      status: 'BLOCKED',
      blockedLayer: 'frontend',
      blockedReason: 'Which endpoint?',
      pendingApproval: {
        id: 'ap-1',
        fromLayer: 'frontend',
        targetLayer: 'ui-lib',
        request: 'Need badge variant',
        createdAt: '2026-12-27T10:00:05Z',
      },
      pendingApprovals: {
        daemon: {
          id: 'ap-2',
          fromLayer: 'daemon',
          targetLayer: 'daemon',
          request: 'Need RPC schema',
          createdAt: '2026-12-27T10:00:06Z',
        },
      },
      blockedLayers: {
        backend: 'Clarify field name',
      },
    });

    const approvals = pendingApprovalsList(run);
    expect(approvals.map((a) => a.targetLayer)).toEqual(['daemon', 'ui-lib']);
    expect(isPrimaryApproval(run, approvals[1], 1)).toBe(true);
    expect(isPrimaryApproval(run, approvals[0], 0)).toBe(false);

    const blocked = blockedLayersList(run);
    expect(blocked.map((b) => b.layerId)).toEqual(['backend', 'frontend']);
  });

  it('evaluates live metrics, events, deploy labels, and worktree change summaries', () => {
    const run = makeRun();
    const snap: PipelineLiveSnapshot = {
      runId: 'run-1',
      workspaceId: 'ws-1',
      status: 'RUNNING',
      durationSec: 42,
      totalTokens: 2500,
      runCostUsd: 0.12,
      updatedAt: '2026-12-27T10:00:42Z',
      layers: [],
      recentEvents: [],
    };
    const now = new Date('2026-12-27T10:00:30Z').getTime();
    expect(computeLiveRunDurationSec(snap, run, now)).toBe(42);
    expect(computeLiveRunTotalTokens(snap, run)).toBe(2500);
    expect(computeLiveRunCost(snap, run)).toBe(0.12);

    const ev: BusEvent = {
      id: 'ev-1',
      workspaceId: 'ws-1',
      provider: 'antigravity',
      type: 'tool_call',
      message: 'read_file',
      timestamp: '2026-12-27T10:00:10Z',
      agentName: 'pipeline:backend',
      data: { pipelineRunId: 'run-1', toolName: 'read_file' },
    };
    expect(eventBelongsToRun(ev, 'run-1')).toBe(true);
    expect(eventBelongsToRun(ev, 'run-2')).toBe(false);
    expect(eventLayerId(ev)).toBe('backend');
    expect(liveEventLabel(ev)).toBe('TOOL: read_file');
    expect(liveEventBadgeStatus(ev)).toBe('info');

    const review: PipelineReview = {
      runId: 'run-1',
      workspaceId: 'ws-1',
      ticket: 'Implement feature X',
      changedRepos: 1,
      layers: [
        {
          layerId: 'backend',
          layerName: 'Backend',
          repoPath: '/repo/backend',
          workDir: '/wt/backend',
          branch: 'feat/agent-run-1',
          usingWorktree: true,
          hasChanges: true,
          changedFiles: [
            { status: 'M', path: 'a.go' },
            { status: 'A', path: 'b.go' },
          ],
          commitCount: 1,
        },
      ],
    };
    expect(computeRunWorktreeChanges(run, review, 'run-1', [])).toEqual({
      hasChanges: true,
      changedRepos: 1,
      changedFiles: 2,
      commitCount: 1,
      source: 'review',
    });

    expect(prLinkLabel('https://gitlab.example.com/org/repo/-/merge_requests/1')).toBe(
      'MR auf GitLab ↗',
    );
    expect(prLinkLabel('https://github.com/org/repo/pull/1')).toBe('PR auf GitHub ↗');
    expect(prLinkLabel('https://enterprise.github.com/org/repo/pull/2')).toBe('PR auf GitHub ↗');
    expect(prLinkLabel('https://evil.example/github.com/org/repo/pull/3')).toBe(
      'MR auf GitLab ↗',
    );
    expect(prLinkLabel('')).toBe('PR auf GitHub ↗');
    expect(
      deployStatusLabel({
        layerId: 'daemon',
        layerName: 'Daemon',
        mode: 'ssh',
        status: 'running',
        phase: 'health_check',
      }),
    ).toBe('Health-Check');
    expect(
      deployDurationLabel({
        layerId: 'daemon',
        layerName: 'Daemon',
        mode: 'ssh',
        status: 'deployed',
        startedAt: '2026-12-27T10:00:00Z',
        finishedAt: '2026-12-27T10:00:02.5Z',
      }),
    ).toBe('2.5 s');
    expect(
      hasMergeErrors({
        runId: 'run-1',
        results: [
          {
            layerId: 'backend',
            layerName: 'Backend',
            repoPath: '/repo/backend',
            sourceBranch: 'feat/agent-run-1',
            merged: false,
            error: 'conflict',
          },
        ],
      }),
    ).toBe(true);

    const a = makeLayer({ id: 'a', triggers: ['b'] });
    const b = makeLayer({ id: 'b', canRequest: ['a'] });
    expect(connectorSymbol(a, b)).toBe('↔');
    expect(connectorSymbol(a, makeLayer({ id: 'c' }))).toBe('·');
    expect(isLongSubtaskPrompt('x'.repeat(221))).toBe(true);
    expect(isLongSubtaskPrompt('short')).toBe(false);
  });
});

describe('pipeline-presets.util', () => {
  const samplePaths = {
    hub: '/work/zenit',
    backend: '/work/zenit/zenit-backend',
    frontend: '/work/zenit/zenit-frontend',
    daemon: '/work/zenit/zenit-daemon',
    uiLib: '/work/zenit/zenit-ui-lib',
  };

  it('computes common parent path and resolves paths from directory entries', () => {
    expect(
      computeCommonParentPath([
        '/work/zenit/zenit-backend',
        '/work/zenit/zenit-frontend',
      ]),
    ).toBe('/work/zenit');
    expect(computeCommonParentPath(['relative/a', 'relative/b'])).toBe('');

    const dirEntries: DirEntry[] = [
      {
        name: 'zenit-backend',
        path: '/work/zenit/zenit-backend',
        isGitRepo: true,
        hasHarness: false,
        hasClaudeDir: false,
        techStack: ['Go'],
        registered: false,
      },
      {
        name: 'zenit-frontend',
        path: '/work/zenit/zenit-frontend',
        isGitRepo: true,
        hasHarness: false,
        hasClaudeDir: false,
        techStack: ['Angular'],
        registered: false,
      },
      {
        name: 'zenit-daemon',
        path: '/work/zenit/zenit-daemon',
        isGitRepo: true,
        hasHarness: false,
        hasClaudeDir: false,
        techStack: ['Go'],
        registered: false,
      },
      {
        name: 'zenit-ui-lib',
        path: '/work/zenit/zenit-ui-lib',
        isGitRepo: true,
        hasHarness: false,
        hasClaudeDir: false,
        techStack: ['Angular'],
        registered: false,
      },
    ];

    const resolved = resolvePresetPathsFromEntries(
      { path: '/work/zenit/zenit-backend' },
      [],
      dirEntries,
    );
    expect(resolved).toEqual(samplePaths);

    const detected = applyAutoDetectedPaths(
      [
        makeLayer({ id: 'backend', role: 'backend', path: '.' }),
        makeLayer({ id: 'frontend', role: 'frontend', path: '../frontend' }),
      ],
      resolved,
    );
    expect(detected.updatedCount).toBe(2);
    expect(detected.layers[0].path).toBe('/work/zenit/zenit-backend');
    expect(detected.layers[1].path).toBe('/work/zenit/zenit-frontend');
  });

  it('builds all four topology presets with expected isolation and wiring', () => {
    const hub = buildSteuererHubPreset(samplePaths);
    expect(hub.map((l) => l.id)).toEqual(['steuerer', 'backend', 'frontend', 'daemon', 'ui-lib']);
    expect(hub[0].access).toBe('read-only');
    expect(hub[0].useWorktree).toBe(false);
    expect(hub[1].canRequest).toEqual(['steuerer']);
    expect(hub[2].canRequest).toEqual(['ui-lib', 'steuerer']);
    expect(hub[4].requireApproval).toBe(true);

    const ag4 = buildAntigravityNeonHydrogenPreset(samplePaths);
    expect(ag4).toHaveLength(4);
    expect(ag4[0].triggers).toEqual(['frontend', 'daemon']);
    expect(ag4[2].requireApproval).toBe(true);

    const agQa = buildAntigravityWithBrowserQAPreset(samplePaths);
    expect(agQa.map((l) => l.id)).toContain('qa-browser');
    expect(agQa.find((l) => l.id === 'frontend')?.triggers).toEqual(['qa-browser']);

    const def = buildDefaultMultiRepoPreset(samplePaths);
    expect(def).toHaveLength(4);
    expect(def.every((l) => l.provider === '')).toBe(true);
  });

  it('wires new quick workers into hub or backend and increments worker IDs', () => {
    const hubPreset = buildSteuererHubPreset(samplePaths);
    const first = buildQuickWorkerUpdate(hubPreset, hubPreset[0]);
    expect(first.worker.id).toBe('worker-1');
    expect(first.worker.maxHops).toBe(6);
    expect(first.worker.canRequest).toEqual(['steuerer']);
    expect(first.layers.find((l) => l.id === 'steuerer')?.triggers).toContain('worker-1');
    expect(first.layers.find((l) => l.id === 'steuerer')?.canRequest).toContain('worker-1');

    const second = buildQuickWorkerUpdate(first.layers, hubPreset[0]);
    expect(second.worker.id).toBe('worker-2');

    const defPreset = buildDefaultMultiRepoPreset(samplePaths);
    const noHub = buildQuickWorkerUpdate(defPreset, null);
    expect(noHub.worker.id).toBe('worker-1');
    expect(noHub.worker.maxHops).toBe(2);
    expect(noHub.layers.find((l) => l.id === 'backend')?.triggers).toContain('worker-1');
  });

  it('builds deploy profile presets for prod-ci, prod-tag, and webhook', () => {
    expect(buildDeployProfilePreset('prod-ci')).toMatchObject({
      environment: 'prod',
      mode: 'gitlab-ci',
      requireApproval: true,
    });
    expect(buildDeployProfilePreset('prod-tag')).toMatchObject({
      environment: 'prod',
      mode: 'release-tag',
      autoMerge: true,
    });
    expect(buildDeployProfilePreset('webhook')).toMatchObject({
      environment: 'prod',
      mode: 'webhook',
      requireApproval: false,
    });
  });
});
