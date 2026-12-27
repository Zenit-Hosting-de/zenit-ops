import type { BusEvent, DiffFinding, FileChange, RepoStatus } from './models';

export interface DeployProfile {
  environment: string;
  mode: '' | 'none' | 'gitlab-ci' | 'ssh' | 'release-tag' | 'webhook';
  targetBranch?: string;
  target?: string;
  preCommand?: string;
  command?: string;
  healthCheckUrl?: string;
  rollbackCommand?: string;
  autoMerge?: boolean;
  waitForMerge?: boolean;
  autoTrigger?: boolean;
  requireApproval?: boolean;
}

export interface LayerConfig {
  id: string;
  name: string;
  role?: string;
  rolePrompt?: string;
  agentProfile?: string;
  access?: string;
  path: string;
  provider?: string;
  model?: string;
  effort?: string;
  retryModel?: string;
  postHook?: string;
  contractFile?: string;
  watchPatterns?: string[];
  triggerOnlyOnContractChange?: boolean;
  useWorktree?: boolean;
  sshGroups?: string[];
  triggers: string[];
  dependsOn?: string[];
  canRequest: string[];
  requireApproval: boolean;
  autoBranchPrefix?: string;
  targetBranch?: string;
  autoMergeWhenGreen?: boolean;
  deployMode?: '' | 'none' | 'gitlab-ci' | 'ssh' | 'release-tag' | 'webhook';
  deployEnvironment?: string;
  deployTarget?: string;
  deployPreCommand?: string;
  deployCommand?: string;
  deployHealthCheckUrl?: string;
  deployRollbackCommand?: string;
  deployAfterMerge?: boolean;
  autoDeploy?: boolean;
  autoCleanupAfterDeploy?: boolean;
  deployProfiles?: DeployProfile[];
  maxHops: number;
  timeoutSec?: number;
  maxTokens?: number;
}

export interface LayerRepoStatus {
  layer: LayerConfig;
  resolvedPath: string;
  hasHarness: boolean;
  hasClaudeDir: boolean;
  git: RepoStatus;
}

export type LayerState =
  | 'IDLE'
  | 'PLANNING'
  | 'QUEUED'
  | 'RUNNING'
  | 'HOOK_RUNNING'
  | 'WAITING_UPSTREAM'
  | 'AWAITING_APPROVAL'
  | 'NEEDS_REVIEW'
  | 'DONE'
  | 'FAILED'
  | 'FAILED_HOOK'
  | 'BLOCKED'
  | 'ABORTED'
  | 'SKIPPED';

export type RunStatus =
  | 'RUNNING'
  | 'AWAITING_APPROVAL'
  | 'BLOCKED'
  | 'DONE'
  | 'FAILED'
  | 'ABORTED';

export interface PlannedLayerTask {
  layerId: string;
  subagent?: string;
  subtaskPrompt?: string;
  acceptanceCriteria?: string[];
  focusFiles?: string[];
  affectedRoutes?: string[];
  affectedTests?: string[];
  dependsOn?: string[];
  riskLevel?: string;
  riskScore?: number;
  skip?: boolean;
  skipReason?: string;
}

export interface OrchestratorPlan {
  mode: string;
  rationale?: string;
  selectedLayers: string[];
  riskLevel?: string;
  riskScore?: number;
  tasks: Record<string, PlannedLayerTask>;
  generatedAt: string;
}

export interface SynthesisReport {
  verdict: 'PASS' | 'WARN' | 'CHANGES_REQUESTED' | 'FAILED' | string;
  summary: string;
  completedLayers: string[];
  skippedLayers?: string[];
  contractLayers?: string[];
  criticalFindings: number;
  warningFindings: number;
  verifierAgent?: string;
  verifierVerdict?: string;
  verifierOutput?: string;
  generatedAt: string;
}

export interface ApprovalRequest {
  id: string;
  fromLayer: string;
  targetLayer: string;
  request: string;
  targetBranch?: string;
  createdAt: string;
}

export interface HumanAnswerRecord {
  timestamp: string;
  layerId: string;
  question: string;
  answer: string;
}

export interface TransitionRecord {
  timestamp: string;
  layerId: string;
  state: LayerState;
  message: string;
}

export interface LayerExecution {
  layerId: string;
  layerName: string;
  role?: string;
  agentProfile?: string;
  access?: string;
  spanId?: string;
  repoPath?: string;
  workDir?: string;
  worktreeRoot?: string;
  usingWorktree?: boolean;
  baseBranch?: string;
  status: LayerState;
  provider: string;
  model?: string;
  effort?: string;
  routingReason?: string;
  branch?: string;
  dirtyWarning?: boolean;
  timeoutSec?: number;
  dependsOn?: string[];
  subtaskPrompt?: string;
  acceptanceCriteria?: string[];
  startedAt?: string;
  finishedAt?: string;
  runtimeSec: number;
  hookStatus?: string;
  hookOutput?: string;
  summary?: string;
  lastError?: string;
  retryCount: number;
  upstreamRequest?: string;
  contractChanged?: boolean;
  changedApiFiles?: string[];
  contractSnippet?: string;
  reviewSafe?: boolean;
  reviewFindings?: DiffFinding[];
  missingOutcomeMarker?: boolean;
  prUrl?: string;
  lastActivityAt?: string;
  lastActivityMsg?: string;
  eventCount?: number;
  toolCallCount?: number;
  liveChangedFiles?: string[];
  inputTokens?: number;
  outputTokens?: number;
  cacheTokens?: number;
  totalTokens?: number;
  costUsd?: number;
  currentPhase?: string;
  durationSec?: number;
  hookRuntimeSec?: number;
  layerOnly?: boolean;
}

export interface LiveFileChange {
  status: string;
  path: string;
}

export interface LiveLayerSnapshot {
  layerId: string;
  layerName: string;
  status: LayerState;
  provider: string;
  model?: string;
  effort?: string;
  branch?: string;
  workDir?: string;
  elapsedSec: number;
  idleSec: number;
  timeoutSec?: number;
  eventCount: number;
  toolCallCount: number;
  lastActivityAt?: string;
  lastActivityMsg?: string;
  changedFiles: LiveFileChange[];
  recentCommits: string[];
  outputTail: string[];
  inputTokens?: number;
  outputTokens?: number;
  cacheTokens?: number;
  totalTokens?: number;
  costUsd?: number;
  currentPhase?: string;
  durationSec?: number;
  hookRuntimeSec?: number;
}

export interface PipelineLiveSnapshot {
  runId: string;
  workspaceId: string;
  status: RunStatus;
  runCostUsd: number;
  updatedAt: string;
  layers: LiveLayerSnapshot[];
  recentEvents: BusEvent[];
  inputTokens?: number;
  outputTokens?: number;
  cacheTokens?: number;
  totalTokens?: number;
  costUsd?: number;
  currentPhase?: string;
  durationSec?: number;
  costSummary?: RunCostSummary;
  hubView?: SteuererHubView;
}

export interface PipelineRun {
  id: string;
  workspaceId: string;
  ticket: string;
  startLayer: string;
  status: RunStatus;
  useWorktrees: boolean;
  autoPlan?: boolean;
  enableVerifier?: boolean;
  verifierAgent?: string;
  strictOutcome?: boolean;
  autoCreatePRs?: boolean;
  autoPRDraft?: boolean;
  autoMergeToDevelop?: boolean;
  autoMergeTargetBranch?: string;
  protectedBranches?: string[];
  maxVerifierFixLoops?: number;
  verifierFixCount?: number;
  maxCostUsd?: number;
  runCostUsd?: number;
  timeoutSec?: number;
  activeLayers?: string[];
  hopCount: number;
  maxHops: number;
  autoRetry: boolean;
  createdAt: string;
  updatedAt: string;
  finishedAt?: string;
  layerOrder: string[];
  layers: Record<string, LayerExecution>;
  plan?: OrchestratorPlan;
  synthesis?: SynthesisReport;
  pendingApproval?: ApprovalRequest;
  pendingApprovals?: Record<string, ApprovalRequest>;
  blockedLayer?: string;
  blockedReason?: string;
  blockedLayers?: Record<string, string>;
  humanAnswers?: HumanAnswerRecord[];
  abortReason?: string;
  history: TransitionRecord[];
  inputTokens?: number;
  outputTokens?: number;
  cacheTokens?: number;
  totalTokens?: number;
  costUsd?: number;
  currentPhase?: string;
  durationSec?: number;
  costSummary?: RunCostSummary;
  hubView?: SteuererHubView;
}

export interface LayerReviewDiff {
  layerId: string;
  layerName: string;
  role?: string;
  repoPath: string;
  workDir: string;
  usingWorktree: boolean;
  branch: string;
  baseBranch?: string;
  commitCount: number;
  changedFiles: FileChange[];
  diffStat?: string;
  diff?: string;
  hasChanges: boolean;
  prUrl?: string;
  error?: string;
}

export interface PipelineReview {
  runId: string;
  workspaceId: string;
  ticket: string;
  layers: LayerReviewDiff[];
  changedRepos: number;
}

export interface PRResult {
  layerId: string;
  repoPath: string;
  branch: string;
  title?: string;
  url?: string;
  created: boolean;
  skipped?: boolean;
  message?: string;
  error?: string;
}

export interface PRPreviewItem {
  layerId: string;
  layerName: string;
  role?: string;
  repoPath: string;
  branch: string;
  baseBranch?: string;
  title: string;
  body: string;
  commitMsg?: string;
  draft?: boolean;
  changedFiles?: string[];
  commitCount?: number;
  diffStat?: string;
}

export interface LinkedPRsResult {
  runId: string;
  dryRun?: boolean;
  results: PRResult[];
  preview?: PRPreviewItem[];
}

// --- Pipeline Cost, Steuerer-Hub, Merge, Deploy & Artifacts ---

export interface LayerModelSummary {
  layerId: string;
  layerName: string;
  role?: string;
  provider: string;
  model: string;
  effort?: string;
  routingReason?: string;
  retries: number;
  runtimeSec: number;
  quotaWeight: number;
}

export interface RunCostSummary {
  runId: string;
  totalLayers: number;
  hydrogenLayers: number;
  neonLayers: number;
  otherLayers: number;
  estimatedQuotaSavedPct: number;
  layers: LayerModelSummary[];
  inputTokens?: number;
  outputTokens?: number;
  cacheTokens?: number;
  totalTokens?: number;
  totalCostUsd?: number;
}

export interface SteuererHubNode {
  id: string;
  name: string;
  role: string;
  status: LayerState | string;
  access?: string;
  skippedReason?: string;
}

export interface SteuererHubEdge {
  from: string;
  to: string;
  kind: 'dispatch' | 'direct' | 'mediation' | string;
  status?: string;
}

export interface QueuedMediation {
  fromLayerId: string;
  targetLayerId: string;
  request: string;
}

export interface SteuererHubView {
  hubLayerId: string;
  planRationale?: string;
  parseWarning?: string;
  nodes: SteuererHubNode[];
  edges: SteuererHubEdge[];
  queuedMediations?: QueuedMediation[];
}

export interface PipelineMergeLayerResult {
  layerId: string;
  layerName: string;
  repoPath: string;
  sourceBranch: string;
  targetBranch?: string;
  strategy?: string;
  merged: boolean;
  skipped?: boolean;
  commitSha?: string;
  worktreeDeleted?: boolean;
  branchDeleted?: boolean;
  message?: string;
  error?: string;
}

export interface PipelineMergeResponse {
  runId: string;
  workspaceId?: string;
  strategy?: string;
  cleanupAfterMerge?: boolean;
  mergedCount?: number;
  skippedCount?: number;
  failedCount?: number;
  results: PipelineMergeLayerResult[];
  summary?: string;
}

export interface PipelineDeployLayerResult {
  layerId: string;
  layerName: string;
  mode: string;
  environment?: string;
  target?: string;
  targetBranch?: string;
  preCommand?: string;
  command?: string;
  healthCheckUrl?: string;
  rollbackCommand?: string;
  dryRun?: boolean;
  phase?: 'waiting_for_mr' | 'waiting_for_ci' | 'pre_command' | 'deploying_ssh' | 'health_check' | 'rolling_back' | 'done';
  status: 'running' | 'deployed' | 'rolled_back' | 'ci_triggered' | 'dry_run' | 'skipped' | 'failed';
  host?: string;
  exitCode?: number;
  preCommandOutput?: string;
  stdout?: string;
  stderr?: string;
  healthCheckStatus?: 'passed' | 'failed' | 'skipped';
  healthCheckOutput?: string;
  rollbackStatus?: 'rolled_back' | 'rollback_failed';
  rollbackOutput?: string;
  cleanupDone?: boolean;
  prUrl?: string;
  message?: string;
  error?: string;
  startedAt?: string;
  finishedAt?: string;
}

export interface PipelineDeployResponse {
  runId: string;
  dryRun?: boolean;
  async?: boolean;
  accepted?: boolean;
  allOk: boolean;
  results: PipelineDeployLayerResult[];
}

export interface PipelineArtifactItem {
  name: string;
  path?: string;
  layerId?: string;
  kind?: string;
  sizeBytes?: number;
  updatedAt?: string;
  content?: unknown;
  summary?: string;
}

export interface PipelineArtifactsResponse {
  runId: string;
  workspaceId?: string;
  artifacts: PipelineArtifactItem[];
  plan?: OrchestratorPlan;
  synthesis?: SynthesisReport;
}

// --- Automated PR Review ---

export interface PRReviewPolicy {
  autoReviewPipelinePrs: boolean;
  autoReviewExternalPrs: boolean;
  provider?: string;
  model?: string;
  effort?: string;
  postComment: boolean;
  autoApproveIfClean?: boolean;
  extraInstructions?: string;
}

export interface WorkspacePRReviewConfigResponse {
  global: PRReviewPolicy;
  override?: PRReviewPolicy | null;
  hasOverride: boolean;
  effective: PRReviewPolicy;
}

export interface PRReviewFinding {
  severity: 'critical' | 'warning' | 'info';
  file?: string;
  line?: number;
  title?: string;
  message: string;
  suggestion?: string;
}

export interface PRReviewReport {
  id: string;
  workspaceId: string;
  layerId?: string;
  layerName?: string;
  forgeProvider: 'gitlab' | 'github' | string;
  instanceId?: string;
  repoFullPath: string;
  prNumber: number;
  prTitle: string;
  prUrl: string;
  author?: string;
  sourceBranch?: string;
  targetBranch?: string;
  headSha?: string;
  source: 'pipeline' | 'external' | string;
  pipelineRunId?: string;
  reviewProvider: string;
  reviewModel?: string;
  reviewEffort?: string;
  verdict: 'PASS' | 'CHANGES_REQUESTED' | 'COMMENT' | string;
  summary: string;
  findings: PRReviewFinding[];
  criticalCount: number;
  warningCount: number;
  postedToForge: boolean;
  forgeReviewState?: string;
  postError?: string;
  durationSec: number;
  costUsd?: number;
  reviewedAt: string;
}

export interface WorkspaceOpenPR {
  number: number;
  title: string;
  body?: string;
  state: string;
  draft: boolean;
  author?: string;
  sourceBranch: string;
  targetBranch: string;
  url: string;
  mergeable?: string;
  labels?: string[];
  provider: 'gitlab' | 'github' | string;
  additions?: number;
  deletions?: number;
  changedFiles?: number;
  headSha?: string;
  createdAt?: string;
  updatedAt?: string;
  layerId?: string;
  layerName?: string;
  repoPath?: string;
  instanceId?: string;
  repoFullPath: string;
  isPipelinePr: boolean;
  isExternal: boolean;
  lastReview?: PRReviewReport | null;
  needsReReview: boolean;
}

export interface BatchPRReviewResult {
  reviewed: number;
  skipped: number;
  failed: number;
  reports: PRReviewReport[];
  errors?: string[];
}
