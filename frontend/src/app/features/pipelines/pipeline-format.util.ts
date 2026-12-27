import { ZBadgeStatus } from 'zenit-ui';
import {
  ApprovalRequest,
  BusEvent,
  DiffFinding,
  LayerConfig,
  LayerExecution,
  LayerState,
  LiveLayerSnapshot,
  ModelOption,
  PipelineArtifactItem,
  PipelineDeployLayerResult,
  PipelineLiveSnapshot,
  PipelineMergeResponse,
  PipelineReview,
  PipelineRun,
  RunCostSummary,
  SSHGroup,
  SteuererHubEdge,
  SteuererHubNode,
  SteuererHubView,
  SynthesisReport,
} from '../../core/models';

export type ParallelPipelineRun = PipelineRun & {
  pendingApprovals?: Record<string, ApprovalRequest>;
  blockedLayers?: Record<string, string>;
};

export interface BlockedLayerItem {
  layerId: string;
  layerName: string;
  reason: string;
  isVerifierReview: boolean;
}

export interface LayerReviewFindingItem {
  layerId: string;
  layerName: string;
  finding: DiffFinding;
}

export interface RunLayerStats {
  total: number;
  done: number;
  failed: number;
  failedHook: number;
  awaitingApproval: number;
  running: number;
  skipped: number;
  blocked: number;
  doneLayerIds: string[];
  failedLayerIds: string[];
}

export interface RunWorktreeChangesSummary {
  hasChanges: boolean;
  changedRepos: number;
  changedFiles: number;
  commitCount: number;
  source: 'review' | 'live' | 'none';
}

export type LiveEventTypeFilter = 'all' | 'tools' | 'output' | 'files' | 'errors' | 'metrics';

export type DeployModeOption = '' | 'none' | 'gitlab-ci' | 'ssh' | 'release-tag' | 'webhook';

export function splitCSV(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

export function formatSec(s: number): string {
  return new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 1,
    maximumFractionDigits: 1,
  }).format(s);
}

export function formatTime(ts: string): string {
  try {
    return new Date(ts).toLocaleTimeString('de-DE');
  } catch {
    return ts;
  }
}

export function formatDuration(sec: number): string {
  const s = Math.max(0, Math.floor(sec || 0));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const r = s % 60;
  if (h > 0) {
    return `${h}:${String(m).padStart(2, '0')}:${String(r).padStart(2, '0')}`;
  }
  if (m > 0) {
    return `${m}m ${String(r).padStart(2, '0')}s`;
  }
  return `${r}s`;
}

export function formatTokens(tokens: number): string {
  return `${new Intl.NumberFormat('de-DE').format(Math.max(0, Math.round(tokens || 0)))}\u00a0Tok`;
}

export function formatCostUsd(usd: number): string {
  return `$${Math.max(0, usd || 0).toFixed(4)}`;
}

export function roundPct(v: number): number {
  return Math.round(v || 0);
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function artifactKey(art: PipelineArtifactItem): string {
  return `${art.layerId ?? ''}:${art.path ?? art.name}`;
}

export function formatArtifactContent(content: unknown): string {
  if (content === undefined || content === null) {
    return '(leer)';
  }
  if (typeof content === 'string') {
    return content;
  }
  try {
    return JSON.stringify(content, null, 2);
  } catch {
    return String(content);
  }
}

export function getFallbackModelsForProvider(providerId: string): ModelOption[] {
  if (providerId === 'antigravity') {
    return [
      {
        id: 'gemini-4-neon',
        label: 'Gemini 4 Neon',
        tier: 'planner',
        description: 'Architektur, Backend & Contracts',
      },
      {
        id: 'gemini-4-neon-xhigh',
        label: 'Gemini 4 Neon (xhigh)',
        tier: 'deep',
        description: 'Deep Reasoning & Eskalation',
      },
      {
        id: 'gemini-4-hydrogen',
        label: 'Gemini 4 Hydrogen',
        tier: 'fast',
        description: 'Schnell & ~4x Quota für Frontend/Daemon/Worker',
      },
    ];
  }
  return [];
}

export function modelBadgeStatus(model?: string): ZBadgeStatus {
  const m = (model ?? '').toLowerCase();
  if (m.includes('hydrogen')) return 'success';
  if (m.includes('neon')) return 'info';
  return 'neutral';
}

export function formatModelEffort(model?: string, effort?: string): string {
  if (model && effort) return `${model} · ${effort}`;
  if (model) return model;
  if (effort) return `Auto · ${effort}`;
  return '';
}

export function sshGroupNames(ids: string[], groups: SSHGroup[]): string {
  return ids.map((id) => groups.find((g) => g.id === id)?.name ?? id).join(', ');
}

export function nodeClass(status: LayerState): string {
  switch (status) {
    case 'PLANNING':
    case 'RUNNING':
    case 'HOOK_RUNNING':
    case 'QUEUED':
      return 'ops-pipe-node--running';
    case 'AWAITING_APPROVAL':
    case 'WAITING_UPSTREAM':
    case 'NEEDS_REVIEW':
    case 'BLOCKED':
      return 'ops-pipe-node--approval';
    case 'DONE':
      return 'ops-pipe-node--done';
    case 'FAILED':
    case 'FAILED_HOOK':
    case 'ABORTED':
      return 'ops-pipe-node--failed';
    case 'SKIPPED':
    default:
      return '';
  }
}

export function layerBadgeStatus(status: LayerState): ZBadgeStatus {
  switch (status) {
    case 'DONE':
      return 'success';
    case 'PLANNING':
    case 'RUNNING':
    case 'HOOK_RUNNING':
    case 'QUEUED':
      return 'info';
    case 'AWAITING_APPROVAL':
    case 'WAITING_UPSTREAM':
    case 'NEEDS_REVIEW':
    case 'BLOCKED':
      return 'warning';
    case 'FAILED':
    case 'FAILED_HOOK':
    case 'ABORTED':
      return 'danger';
    case 'SKIPPED':
    default:
      return 'neutral';
  }
}

export function runBadgeStatus(status: PipelineRun['status']): ZBadgeStatus {
  switch (status) {
    case 'DONE':
      return 'success';
    case 'RUNNING':
      return 'info';
    case 'AWAITING_APPROVAL':
    case 'BLOCKED':
      return 'warning';
    default:
      return 'danger';
  }
}

export function phaseLabel(phase: string): string {
  switch (phase.toLowerCase()) {
    case 'worktree':
      return 'Phase: Worktree';
    case 'context':
      return 'Phase: Context';
    case 'agent':
      return 'Phase: Agent';
    case 'post_hook':
      return 'Phase: postHook';
    case 'diff_gate':
      return 'Phase: Diff-Gate';
    case 'verifier':
      return 'Phase: Verifier';
    default:
      return `Phase: ${phase}`;
  }
}

export function phaseBadgeStatus(phase: string): ZBadgeStatus {
  switch (phase.toLowerCase()) {
    case 'agent':
      return 'info';
    case 'post_hook':
    case 'verifier':
      return 'warning';
    case 'diff_gate':
      return 'success';
    default:
      return 'neutral';
  }
}

export function hubRootNode(hubView: SteuererHubView): SteuererHubNode | null {
  return (
    (hubView.nodes ?? []).find((n) => n.id === hubView.hubLayerId) ??
    (hubView.nodes ?? []).find((n) => (n.role ?? '').toLowerCase() === 'orchestrator') ??
    null
  );
}

export function hubSpokeNodes(hubView: SteuererHubView): SteuererHubNode[] {
  return (hubView.nodes ?? []).filter((n) => n.id !== hubView.hubLayerId);
}

export function hubDirectEdges(hubView: SteuererHubView): SteuererHubEdge[] {
  return (hubView.edges ?? []).filter((e) => e.kind === 'direct');
}

export function hubMediationEdges(hubView: SteuererHubView): SteuererHubEdge[] {
  return (hubView.edges ?? []).filter((e) => e.kind === 'mediation');
}

export function hubDispatchStatus(hubView: SteuererHubView, nodeId: string): string {
  const edge = (hubView.edges ?? []).find((e) => e.kind === 'dispatch' && e.to === nodeId);
  return edge?.status ?? '';
}

export function isLayerActiveStatus(status: string): boolean {
  const s = (status || '').toUpperCase();
  return s === 'RUNNING' || s === 'HOOK_RUNNING' || s === 'PLANNING' || s === 'QUEUED';
}

export function hubNodeBadgeStatus(status: string): ZBadgeStatus {
  return layerBadgeStatus((status || 'IDLE') as LayerState);
}

export function hubNodeClass(status: string): string {
  switch ((status || '').toUpperCase()) {
    case 'PLANNING':
    case 'RUNNING':
    case 'HOOK_RUNNING':
    case 'QUEUED':
      return 'pipe-hub-node--running';
    case 'DONE':
      return 'pipe-hub-node--done';
    case 'AWAITING_APPROVAL':
    case 'WAITING_UPSTREAM':
    case 'NEEDS_REVIEW':
    case 'BLOCKED':
      return 'pipe-hub-node--warning';
    case 'FAILED':
    case 'FAILED_HOOK':
    case 'ABORTED':
      return 'pipe-hub-node--failed';
    case 'SKIPPED':
      return 'pipe-hub-node--skipped';
    default:
      return '';
  }
}

export function hubEdgeBadgeStatus(status: string): ZBadgeStatus {
  switch ((status || '').toLowerCase()) {
    case 'done':
    case 'completed':
    case 'passed':
      return 'success';
    case 'active':
    case 'running':
    case 'dispatched':
    case 'allowed':
      return 'info';
    case 'queued':
    case 'awaiting_approval':
    case 'blocked':
    case 'waiting':
      return 'warning';
    case 'failed':
    case 'aborted':
      return 'danger';
    default:
      return 'neutral';
  }
}

export function eventBelongsToRun(ev: BusEvent, runId: string): boolean {
  if (ev.runId === runId) return true;
  const d = ev.data;
  if (!d) return false;
  if (d['pipelineRunId'] === runId) return true;
  const pr = d['pipelineRun'] as { id?: string } | undefined;
  return pr?.id === runId;
}

export function eventLayerId(ev: BusEvent): string {
  const fromData = ev.data?.['layerId'];
  if (typeof fromData === 'string' && fromData.trim()) return fromData;
  if (ev.agentName?.startsWith('pipeline:')) return ev.agentName.slice('pipeline:'.length);
  return '';
}

export function liveEventLabel(ev: BusEvent): string {
  if (ev.data?.['liveFiles']) return 'DATEIEN';
  if (ev.data?.['liveHeartbeat']) return 'HEARTBEAT';
  if (ev.type === 'tool_call' || ev.data?.['toolName']) {
    const tn = ev.data?.['toolName'];
    return typeof tn === 'string' && tn ? `TOOL: ${tn}` : 'TOOL';
  }
  switch (ev.type) {
    case 'chat':
      return 'AGENT';
    case 'stdout':
      return 'STDOUT';
    case 'stderr':
      return 'STDERR';
    case 'error':
      return 'FEHLER';
    case 'metric':
      return 'METRIK';
    case 'task':
      return 'STATUS';
    default:
      return (ev.type || 'EVENT').toUpperCase();
  }
}

export function liveEventBadgeStatus(ev: BusEvent): ZBadgeStatus {
  if (ev.data?.['liveFiles']) return 'success';
  if (ev.data?.['liveHeartbeat']) return 'neutral';
  if (ev.type === 'error' || ev.type === 'stderr') return 'danger';
  if (ev.type === 'tool_call' || ev.data?.['toolName']) return 'info';
  if (ev.type === 'chat') return 'success';
  if (ev.type === 'metric') return 'neutral';
  return 'info';
}

export function findLiveLayer(
  snap: PipelineLiveSnapshot | null,
  runId: string,
  layerId: string,
): LiveLayerSnapshot | undefined {
  if (!snap || snap.runId !== runId) return undefined;
  return snap.layers?.find((x) => x.layerId === layerId);
}

export function computeLiveElapsedSec(
  snap: PipelineLiveSnapshot | null,
  nowTick: number,
  layerId: string,
  exec?: LayerExecution | null,
): number {
  if (
    exec?.startedAt &&
    !exec.finishedAt &&
    (exec.status === 'RUNNING' || exec.status === 'HOOK_RUNNING' || exec.status === 'PLANNING')
  ) {
    const diff = (nowTick - new Date(exec.startedAt).getTime()) / 1000;
    if (diff >= 0) return diff;
  }
  const ll = snap?.layers?.find((x) => x.layerId === layerId);
  if (ll && ll.elapsedSec > 0) return ll.elapsedSec;
  return exec?.runtimeSec ?? 0;
}

export function computeLiveIdleSec(
  snap: PipelineLiveSnapshot | null,
  nowTick: number,
  layerId: string,
  exec?: LayerExecution | null,
): number {
  const ll = snap?.layers?.find((x) => x.layerId === layerId);
  const refTs = exec?.lastActivityAt || ll?.lastActivityAt || exec?.startedAt;
  if (refTs && exec?.status === 'RUNNING') {
    const diff = (nowTick - new Date(refTs).getTime()) / 1000;
    if (diff >= 0) return diff;
  }
  return ll?.idleSec ?? 0;
}

export function computeLiveLayerEventCount(
  snap: PipelineLiveSnapshot | null,
  layerId: string,
  exec?: LayerExecution | null,
): number {
  const ll = snap?.layers?.find((x) => x.layerId === layerId);
  return Math.max(exec?.eventCount ?? 0, ll?.eventCount ?? 0);
}

export function computeLiveLayerToolCount(
  snap: PipelineLiveSnapshot | null,
  layerId: string,
  exec?: LayerExecution | null,
): number {
  const ll = snap?.layers?.find((x) => x.layerId === layerId);
  return Math.max(exec?.toolCallCount ?? 0, ll?.toolCallCount ?? 0);
}

export function computeLiveLayerChangedCount(
  snap: PipelineLiveSnapshot | null,
  layerId: string,
  exec?: LayerExecution | null,
): number {
  const ll = snap?.layers?.find((x) => x.layerId === layerId);
  return Math.max(exec?.liveChangedFiles?.length ?? 0, ll?.changedFiles?.length ?? 0);
}

export function computeLiveLayerActivityMsg(
  snap: PipelineLiveSnapshot | null,
  layerId: string,
  exec?: LayerExecution | null,
): string {
  const ll = snap?.layers?.find((x) => x.layerId === layerId);
  return exec?.lastActivityMsg || ll?.lastActivityMsg || '';
}

export function computeLiveLayerPhase(
  snap: PipelineLiveSnapshot | null,
  runId: string,
  layerId: string,
  exec?: LayerExecution | null,
): string {
  const ll = findLiveLayer(snap, runId, layerId);
  return (exec?.currentPhase || ll?.currentPhase || '').trim();
}

export function computeLiveLayerTokens(
  snap: PipelineLiveSnapshot | null,
  runId: string,
  layerId: string,
  exec?: LayerExecution | null,
): number {
  const ll = findLiveLayer(snap, runId, layerId);
  const execSum = (exec?.inputTokens ?? 0) + (exec?.outputTokens ?? 0) + (exec?.cacheTokens ?? 0);
  const snapSum = (ll?.inputTokens ?? 0) + (ll?.outputTokens ?? 0) + (ll?.cacheTokens ?? 0);
  return Math.max(exec?.totalTokens ?? 0, ll?.totalTokens ?? 0, execSum, snapSum);
}

export function computeLayerTokensTooltip(
  snap: PipelineLiveSnapshot | null,
  runId: string,
  layerId: string,
  exec?: LayerExecution | null,
): string {
  const ll = findLiveLayer(snap, runId, layerId);
  const inp = Math.max(exec?.inputTokens ?? 0, ll?.inputTokens ?? 0);
  const out = Math.max(exec?.outputTokens ?? 0, ll?.outputTokens ?? 0);
  const cache = Math.max(exec?.cacheTokens ?? 0, ll?.cacheTokens ?? 0);
  const parts: string[] = [];
  if (inp > 0) parts.push(`In: ${new Intl.NumberFormat('de-DE').format(inp)}`);
  if (out > 0) parts.push(`Out: ${new Intl.NumberFormat('de-DE').format(out)}`);
  if (cache > 0) parts.push(`Cache: ${new Intl.NumberFormat('de-DE').format(cache)}`);
  return parts.join(' · ');
}

export function computeLiveLayerCost(
  snap: PipelineLiveSnapshot | null,
  runId: string,
  layerId: string,
  exec?: LayerExecution | null,
): number {
  const ll = findLiveLayer(snap, runId, layerId);
  return Math.max(exec?.costUsd ?? 0, ll?.costUsd ?? 0);
}

export function computeTotalRunElapsedSec(run: PipelineRun, nowTick: number): number {
  const start = run.createdAt ? new Date(run.createdAt).getTime() : nowTick;
  const end = run.finishedAt ? new Date(run.finishedAt).getTime() : nowTick;
  return Math.max(0, (end - start) / 1000);
}

export function computeLiveRunDurationSec(
  snap: PipelineLiveSnapshot | null,
  run: PipelineRun,
  nowTick: number,
): number {
  const snapMatch = snap && snap.runId === run.id ? snap : null;
  if (run.status === 'RUNNING') {
    return Math.max(computeTotalRunElapsedSec(run, nowTick), snapMatch?.durationSec ?? 0);
  }
  if ((run.durationSec ?? 0) > 0) return run.durationSec!;
  if ((snapMatch?.durationSec ?? 0) > 0) return snapMatch!.durationSec!;
  return computeTotalRunElapsedSec(run, nowTick);
}

export function computeLiveRunTotalTokens(
  snap: PipelineLiveSnapshot | null,
  run: PipelineRun,
): number {
  const snapMatch = snap && snap.runId === run.id ? snap : null;
  let layerSum = 0;
  for (const lid of run.layerOrder ?? []) {
    layerSum += computeLiveLayerTokens(snap, run.id, lid, run.layers?.[lid]);
  }
  const snapCostSummaryTokens =
    (snapMatch?.costSummary?.totalTokensIn ?? 0) + (snapMatch?.costSummary?.totalTokensOut ?? 0);
  const runCostSummaryTokens =
    (run.costSummary?.totalTokensIn ?? 0) + (run.costSummary?.totalTokensOut ?? 0);
  return Math.max(
    snapMatch?.totalTokens ?? 0,
    snapCostSummaryTokens,
    run.totalTokens ?? 0,
    runCostSummaryTokens,
    layerSum,
  );
}

export function computeLiveRunCostSummary(
  snap: PipelineLiveSnapshot | null,
  run: PipelineRun,
): RunCostSummary | null {
  if (snap && snap.runId === run.id && snap.costSummary) {
    return snap.costSummary;
  }
  return run.costSummary ?? null;
}

export function computeTotalRunToolCalls(
  snap: PipelineLiveSnapshot | null,
  run: PipelineRun,
): number {
  let total = 0;
  for (const lid of run.layerOrder ?? []) {
    total += computeLiveLayerToolCount(snap, lid, run.layers?.[lid]);
  }
  return total;
}

export function computeLiveRunCost(snap: PipelineLiveSnapshot | null, run: PipelineRun): number {
  const snapMatch = snap && snap.runId === run.id ? snap : null;
  let layerSum = 0;
  for (const lid of run.layerOrder ?? []) {
    layerSum += computeLiveLayerCost(snap, run.id, lid, run.layers?.[lid]);
  }
  return Math.max(
    snapMatch?.runCostUsd ?? 0,
    snapMatch?.costUsd ?? 0,
    snapMatch?.costSummary?.totalCostUsd ?? 0,
    run.runCostUsd ?? 0,
    run.costUsd ?? 0,
    run.costSummary?.totalCostUsd ?? 0,
    layerSum,
  );
}

export function runAutoMergeTarget(run: PipelineRun): string {
  return (run as PipelineRun & { autoMergeTargetBranch?: string }).autoMergeTargetBranch || 'develop';
}

export function isLongSubtaskPrompt(prompt: string | undefined): boolean {
  if (!prompt) return false;
  return prompt.length > 220 || prompt.split('\n').length > 3;
}

export function connectorSymbol(curr: LayerConfig, next: LayerConfig): string {
  const bidir = curr.canRequest.includes(next.id) || next.canRequest.includes(curr.id);
  if (bidir) return '↔';
  if (curr.triggers.includes(next.id)) return '→';
  return '·';
}

export function isRunActive(run: PipelineRun): boolean {
  return run.status === 'RUNNING' || run.status === 'AWAITING_APPROVAL' || run.status === 'BLOCKED';
}

export function canResumeRun(run: PipelineRun | null | undefined): boolean {
  if (!run) return false;
  return run.status === 'FAILED' || run.status === 'ABORTED' || run.status === 'BLOCKED';
}

export function runLayerStats(run: PipelineRun, fallbackLayers: LayerConfig[] = []): RunLayerStats {
  const layersMap = run.layers ?? {};
  const idSet = new Set<string>();
  const orderedIds: string[] = [];
  for (const id of run.layerOrder ?? []) {
    if (id && !idSet.has(id)) {
      idSet.add(id);
      orderedIds.push(id);
    }
  }
  for (const id of Object.keys(layersMap)) {
    if (id && !idSet.has(id)) {
      idSet.add(id);
      orderedIds.push(id);
    }
  }
  if (orderedIds.length === 0) {
    for (const cfg of fallbackLayers) {
      if (cfg.id && !idSet.has(cfg.id)) {
        idSet.add(cfg.id);
        orderedIds.push(cfg.id);
      }
    }
  }

  let done = 0;
  let failed = 0;
  let failedHook = 0;
  let awaitingApproval = 0;
  let running = 0;
  let skipped = 0;
  let blocked = 0;
  const doneLayerIds: string[] = [];
  const failedLayerIds: string[] = [];

  for (const id of orderedIds) {
    const st = layersMap[id]?.status ?? 'IDLE';
    switch (st) {
      case 'DONE':
        done++;
        doneLayerIds.push(id);
        break;
      case 'FAILED_HOOK':
        failed++;
        failedHook++;
        failedLayerIds.push(id);
        break;
      case 'FAILED':
      case 'ABORTED':
        failed++;
        failedLayerIds.push(id);
        break;
      case 'AWAITING_APPROVAL':
        awaitingApproval++;
        break;
      case 'PLANNING':
      case 'RUNNING':
      case 'HOOK_RUNNING':
      case 'QUEUED':
        running++;
        break;
      case 'SKIPPED':
        skipped++;
        break;
      case 'BLOCKED':
      case 'NEEDS_REVIEW':
        blocked++;
        break;
      default:
        break;
    }
  }

  return {
    total: orderedIds.length,
    done,
    failed,
    failedHook,
    awaitingApproval,
    running,
    skipped,
    blocked,
    doneLayerIds,
    failedLayerIds,
  };
}

export function hasPartialSuccess(run: PipelineRun, fallbackLayers: LayerConfig[] = []): boolean {
  const stats = runLayerStats(run, fallbackLayers);
  return stats.done > 0 && (stats.failed > 0 || stats.blocked > 0 || stats.awaitingApproval > 0);
}

export function computeRunWorktreeChanges(
  run: PipelineRun,
  reviewData: PipelineReview | null,
  activeRunId: string | null,
  liveLayers: LiveLayerSnapshot[],
): RunWorktreeChangesSummary {
  if (reviewData && reviewData.runId === run.id) {
    let changedRepos = 0;
    let changedFiles = 0;
    let commitCount = 0;
    for (const lr of reviewData.layers ?? []) {
      if (lr.hasChanges) {
        changedRepos++;
        changedFiles += lr.changedFiles?.length ?? 0;
        commitCount += lr.commitCount ?? 0;
      }
    }
    return {
      hasChanges: changedRepos > 0 || reviewData.changedRepos > 0,
      changedRepos: Math.max(changedRepos, reviewData.changedRepos ?? 0),
      changedFiles,
      commitCount,
      source: 'review',
    };
  }

  if (activeRunId && activeRunId === run.id) {
    let changedRepos = 0;
    let changedFiles = 0;
    let commitCount = 0;
    for (const ll of liveLayers) {
      if (ll.status === 'SKIPPED') continue;
      const fc = ll.changedFiles?.length ?? 0;
      const cc = ll.recentCommits?.length ?? 0;
      if (fc > 0 || cc > 0) {
        changedRepos++;
        changedFiles += fc;
        commitCount += cc;
      }
    }
    if (changedRepos > 0) {
      return {
        hasChanges: true,
        changedRepos,
        changedFiles,
        commitCount,
        source: 'live',
      };
    }
  }

  let fallbackRepos = 0;
  let fallbackFiles = 0;
  for (const le of Object.values(run.layers ?? {})) {
    if (!le) continue;
    const fc = Math.max(le.liveChangedFiles?.length ?? 0, le.changedApiFiles?.length ?? 0);
    if (fc > 0) {
      fallbackRepos++;
      fallbackFiles += fc;
    }
  }
  return {
    hasChanges: fallbackRepos > 0,
    changedRepos: fallbackRepos,
    changedFiles: fallbackFiles,
    commitCount: 0,
    source: fallbackRepos > 0 ? 'live' : 'none',
  };
}

export function pendingApprovalsList(run: PipelineRun): ApprovalRequest[] {
  const ext = run as ParallelPipelineRun;
  const byTarget = new Map<string, ApprovalRequest>();
  if (ext.pendingApprovals) {
    for (const [key, ap] of Object.entries(ext.pendingApprovals)) {
      if (ap) {
        byTarget.set(ap.targetLayer || key, ap);
      }
    }
  }
  if (run.pendingApproval) {
    const key = run.pendingApproval.targetLayer || run.pendingApproval.id;
    if (!byTarget.has(key)) {
      byTarget.set(key, run.pendingApproval);
    }
  }
  if (byTarget.size === 0) return [];

  const ordered: ApprovalRequest[] = [];
  const seen = new Set<string>();
  for (const lid of run.layerOrder ?? []) {
    const ap = byTarget.get(lid);
    if (ap) {
      ordered.push(ap);
      seen.add(lid);
    }
  }
  for (const key of Array.from(byTarget.keys()).sort()) {
    if (!seen.has(key)) {
      ordered.push(byTarget.get(key)!);
    }
  }
  return ordered;
}

export function isPrimaryApproval(run: PipelineRun, ap: ApprovalRequest, idx: number): boolean {
  if (run.pendingApproval) {
    return ap.targetLayer === run.pendingApproval.targetLayer && ap.id === run.pendingApproval.id;
  }
  return idx === 0;
}

export function isVerifierChangesRequested(run: PipelineRun): boolean {
  const syn = run.synthesis;
  if (!syn) return false;
  const v = (syn.verdict ?? '').toUpperCase();
  const vv = (syn.verifierVerdict ?? '').toUpperCase();
  return (
    v === 'CHANGES_REQUESTED' || vv === 'CHANGES_REQUESTED' || v === 'FAILED' || vv === 'FAILED'
  );
}

export function verifierBadgeStatus(syn: SynthesisReport): ZBadgeStatus {
  const vv = (syn.verifierVerdict || syn.verdict || '').toUpperCase();
  if (vv === 'CHANGES_REQUESTED' || vv === 'FAILED' || vv === 'FAIL') return 'danger';
  if (vv === 'WARN') return 'warning';
  if (vv === 'PASS' || vv === 'OK') return 'success';
  return 'info';
}

export function runReviewFindings(run: PipelineRun): LayerReviewFindingItem[] {
  const out: LayerReviewFindingItem[] = [];
  const layers = run.layers ?? {};
  const order = run.layerOrder?.length ? run.layerOrder : Object.keys(layers);
  const seen = new Set<string>();
  for (const lid of order) {
    const exec = layers[lid];
    if (!exec?.reviewFindings?.length) continue;
    for (const finding of exec.reviewFindings) {
      const key = `${lid}|${finding.severity}|${finding.file}|${finding.line ?? 0}|${finding.message}`;
      if (seen.has(key)) continue;
      seen.add(key);
      out.push({
        layerId: lid,
        layerName: exec.layerName || lid,
        finding,
      });
    }
  }
  return out;
}

export function firstResumableLayer(run: PipelineRun): string {
  const order = run.layerOrder ?? [];
  for (const id of order) {
    const st = run.layers?.[id]?.status;
    if (
      st === 'FAILED' ||
      st === 'FAILED_HOOK' ||
      st === 'ABORTED' ||
      st === 'BLOCKED' ||
      st === 'NEEDS_REVIEW'
    ) {
      return id;
    }
  }
  return run.blockedLayer || run.startLayer || order[0] || '';
}

export function firstFailedHookLayer(run: PipelineRun): string {
  const order = run.layerOrder ?? [];
  for (const id of order) {
    if (run.layers?.[id]?.status === 'FAILED_HOOK') {
      return id;
    }
  }
  return firstResumableLayer(run);
}

export function failedLayersCount(run: PipelineRun): number {
  let count = 0;
  for (const le of Object.values(run.layers ?? {})) {
    if (le && (le.status === 'FAILED' || le.status === 'FAILED_HOOK')) {
      count++;
    }
  }
  return count;
}

export function resumeReason(run: PipelineRun): string {
  const lid = firstResumableLayer(run);
  const le = lid ? run.layers?.[lid] : undefined;
  return le?.lastError || run.blockedReason || run.abortReason || '';
}

export function hasFailedHook(run: PipelineRun): boolean {
  const lid = firstResumableLayer(run);
  if (lid && run.layers?.[lid]?.status === 'FAILED_HOOK') return true;
  return Object.values(run.layers ?? {}).some((le) => le?.status === 'FAILED_HOOK');
}

export function failedHookOutput(run: PipelineRun): string {
  const lid = firstResumableLayer(run);
  const le = lid ? run.layers?.[lid] : undefined;
  const out = le?.hookStatus === 'FAILED' ? (le?.hookOutput?.trim() ?? '') : '';
  if (!out) return '';
  return out.length > 1400 ? out.slice(-1400) : out;
}

export function blockedLayersList(run: PipelineRun): BlockedLayerItem[] {
  const ext = run as ParallelPipelineRun;
  const map = new Map<string, string>();
  if (ext.blockedLayers) {
    for (const [lid, reason] of Object.entries(ext.blockedLayers)) {
      const trimmed = (reason ?? '').trim();
      if (lid && trimmed) {
        map.set(lid, trimmed);
      }
    }
  }
  if (run.status === 'BLOCKED' && run.blockedReason?.trim()) {
    const key = run.blockedLayer || firstResumableLayer(run) || 'agent';
    if (!map.has(key)) {
      map.set(key, run.blockedReason.trim());
    }
  }
  if (map.size === 0) return [];

  const keys: string[] = [];
  const seen = new Set<string>();
  for (const lid of run.layerOrder ?? []) {
    if (map.has(lid)) {
      keys.push(lid);
      seen.add(lid);
    }
  }
  for (const lid of Array.from(map.keys()).sort()) {
    if (!seen.has(lid)) {
      keys.push(lid);
    }
  }

  const changesRequested = isVerifierChangesRequested(run);
  return keys.map((layerId) => {
    const exec = run.layers?.[layerId];
    return {
      layerId,
      layerName: exec?.layerName || layerId,
      reason: map.get(layerId) ?? '',
      isVerifierReview:
        exec?.status === 'NEEDS_REVIEW' || (changesRequested && layerId === run.blockedLayer),
    };
  });
}

export function prLinkLabel(url?: string): string {
  const trimmed = (url ?? '').trim();
  if (!trimmed) {
    return 'PR auf GitHub ↗';
  }
  try {
    const parsed = new URL(trimmed);
    const host = parsed.hostname.toLowerCase();
    if (host === 'github.com' || host.endsWith('.github.com')) {
      return 'PR auf GitHub ↗';
    }
    return 'MR auf GitLab ↗';
  } catch {
    const lower = trimmed.toLowerCase();
    if (lower.includes('merge_requests') || lower.includes('gitlab')) {
      return 'MR auf GitLab ↗';
    }
    return 'PR auf GitHub ↗';
  }
}

export function deployStatusLabel(dRes: PipelineDeployLayerResult): string {
  if (dRes.status === 'running') {
    switch (dRes.phase) {
      case 'waiting_for_mr':
        return 'Warte auf MR';
      case 'waiting_for_ci':
        return 'Warte auf CI-Build';
      case 'pre_command':
        return 'Pre-Command';
      case 'deploying_ssh':
        return 'SSH-Deploy';
      case 'health_check':
        return 'Health-Check';
      case 'rolling_back':
        return 'Auto-Rollback';
      default:
        return 'Läuft...';
    }
  }
  if (dRes.status === 'rolled_back') return 'Rollback OK';
  return dRes.status;
}

export function deployDurationLabel(dRes: PipelineDeployLayerResult): string {
  if (!dRes.startedAt || !dRes.finishedAt) return '';
  const ms = new Date(dRes.finishedAt).getTime() - new Date(dRes.startedAt).getTime();
  if (!Number.isFinite(ms) || ms <= 0) return '';
  if (ms < 1000) return `${Math.round(ms)} ms`;
  return `${(ms / 1000).toFixed(1)} s`;
}

export function hasMergeErrors(res: PipelineMergeResponse): boolean {
  return (res.results ?? []).some((r) => Boolean(r.error));
}

export function filterConfiguredDeployLayers(layers: LayerConfig[]): LayerConfig[] {
  return layers.filter(
    (l) =>
      l.deployMode === 'ssh' ||
      l.deployMode === 'gitlab-ci' ||
      l.deployMode === 'release-tag' ||
      l.deployMode === 'webhook' ||
      (l.deployProfiles ?? []).some((p) => p.mode && p.mode !== 'none'),
  );
}

export function buildLiveLayersList(
  snap: PipelineLiveSnapshot | null,
  run: PipelineRun | null,
  nowTick: number,
): LiveLayerSnapshot[] {
  if (!run) return [];
  if (snap && snap.runId === run.id && snap.layers?.length) {
    return snap.layers;
  }
  return (run.layerOrder ?? [])
    .map((id) => run.layers?.[id])
    .filter((le): le is LayerExecution => !!le)
    .map((le) => ({
      layerId: le.layerId,
      layerName: le.layerName,
      status: le.status,
      provider: le.provider,
      model: le.model,
      effort: le.effort,
      branch: le.branch,
      workDir: le.workDir,
      elapsedSec: computeLiveElapsedSec(snap, nowTick, le.layerId, le),
      idleSec: computeLiveIdleSec(snap, nowTick, le.layerId, le),
      timeoutSec: le.timeoutSec,
      eventCount: le.eventCount ?? 0,
      toolCallCount: le.toolCallCount ?? 0,
      lastActivityAt: le.lastActivityAt,
      lastActivityMsg: le.lastActivityMsg,
      inputTokens: le.inputTokens,
      outputTokens: le.outputTokens,
      cacheTokens: le.cacheTokens,
      totalTokens: le.totalTokens,
      costUsd: le.costUsd,
      currentPhase: le.currentPhase,
      durationSec: le.durationSec,
      hookRuntimeSec: le.hookRuntimeSec,
      changedFiles: (le.liveChangedFiles ?? []).map((entry) => {
        const m = /^\[([^\]]+)\]\s*(.+)$/.exec(entry);
        return m ? { status: m[1], path: m[2] } : { status: 'M', path: entry };
      }),
      recentCommits: [],
      outputTail: [],
    }));
}
