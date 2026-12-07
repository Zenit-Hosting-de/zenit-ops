export type EventType =
  | 'chat'
  | 'task'
  | 'handoff'
  | 'tool_call'
  | 'stdout'
  | 'stderr'
  | 'error'
  | 'metric';

export interface BusEvent {
  id: string;
  timestamp: string;
  workspaceId: string;
  provider: string;
  agentName: string;
  runId?: string;
  spanId?: string;
  parentSpanId?: string;
  subagent?: string;
  type: EventType;
  message: string;
  data?: Record<string, unknown>;
}

export interface ModelOption {
  id: string;
  label: string;
  tier?: string;
  description?: string;
}

export interface ProviderStatus {
  id: string;
  name: string;
  binary: string;
  found: boolean;
  resolvedPath?: string;
  version?: string;
  flags: string[];
  models?: ModelOption[];
  helpExcerpt?: string;
  error?: string;
  checkedAt?: string;
}

export interface CustomProviderConfig {
  label: string;
  command: string;
  args: string[];
  nonInteractiveFlags: string[];
  env?: Record<string, string>;
}

export interface Job {
  id: string;
  workspaceId: string;
  workspacePath: string;
  provider: string;
  model?: string;
  effort?: string;
  agentName: string;
  subagent?: string;
  access?: string;
  layerId?: string;
  mode: string;
  prompt: string;
  timeoutSec?: number;
  runId?: string;
  spanId?: string;
  parentSpanId?: string;
  status: 'QUEUED' | 'RUNNING' | 'COMPLETED' | 'CANCELED' | 'FAILED';
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  output?: string;
  error?: string;
  rawPrompt?: string;
  totalTokens?: number;
  costUsd?: number;
  durationSec?: number;
}

export type AgentJob = Job;

export interface WorkspaceRuntimeState {
  workspaceId: string;
  status: 'IDLE' | 'RUNNING' | 'BLOCKED';
  blockReason?: string;
  activeJob?: Job;
  activeJobs?: Job[];
  queue: Job[];
}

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
  autoPrError?: string;
  autoMergeStatus?: 'pending' | 'merged' | 'failed' | 'skipped';
  autoMergeError?: string;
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

export interface Workspace {
  id: string;
  name: string;
  path: string;
  group: string;
  description?: string;
  tags?: string[];
  pinned?: boolean;
  archived?: boolean;
  defaultProvider: string;
  createdAt: string;
  updatedAt?: string;
  hasHarness: boolean;
  hasAgentDir?: boolean;
  needsAgentMigration?: boolean;
  hasClaudeDir: boolean;
  sshGroups?: string[];
  layers?: LayerConfig[];
  runtime: WorkspaceRuntimeState;
}

export interface AgentMigrationResult {
  workspacePath: string;
  targetDir: string;
  dryRun: boolean;
  changed: boolean;
  migrated: string[];
  merged: string[];
  claudeImported: string[];
  skipped: string[];
  removedLegacy: string[];
  summary: string;
}

export interface HarnessResult {
  workspacePath: string;
  created: string[];
  updated: string[];
  skipped: string[];
  claudeProtected: boolean;
}

export interface SubagentSpec {
  id: string;
  name?: string;
  title?: string;
  description?: string;
  category?: string;
  icon?: string;
  tags?: string[];
  defaultPrompt?: string;
  path?: string;
  tier?: string;
  access?: string;
  worktree?: boolean;
  provider?: string;
  model?: string;
  effort?: string;
  rules?: string[];
  allowedMcpTools?: string[];
  maxTokens?: number;
  timeoutSec?: number;
  escalateOnRetry?: boolean;
  builtin?: boolean;
  hasFrontmatter?: boolean;
  body?: string;
}

export interface SubagentTemplate {
  id: string;
  title: string;
  description: string;
  category: string;
  icon: string;
  tags: string[];
  recommended?: boolean;
  spec: SubagentSpec;
}

export interface AgentFile {
  name: string;
  path: string;
  content: string;
  spec?: SubagentSpec;
}

export interface SpawnSubagentRequest {
  subagent: string;
  prompt: string;
  layerId?: string;
  provider?: string;
  model?: string;
  effort?: string;
  access?: string;
  useWorktree?: boolean;
  timeoutSec?: number;
  parentRunId?: string;
  parentSpanId?: string;
  wait?: boolean;
}

export interface SubagentRun {
  id: string;
  jobId: string;
  workspaceId: string;
  parentRunId?: string;
  parentSpanId?: string;
  spanId: string;
  subagentId: string;
  subagentTitle?: string;
  tier?: string;
  access?: string;
  layerId?: string;
  repoPath: string;
  workDir: string;
  usingWorktree?: boolean;
  branch?: string;
  provider: string;
  model?: string;
  effort?: string;
  prompt: string;
  status: 'QUEUED' | 'RUNNING' | 'COMPLETED' | 'CANCELED' | 'FAILED';
  output?: string;
  summary?: string;
  changedFiles?: string[];
  reviewSafe?: boolean;
  reviewFindings?: DiffFinding[];
  error?: string;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  runtimeSec: number;
}

export interface CommitInfo {
  hash: string;
  short: string;
  subject: string;
  author: string;
  date: string;
}

export interface FileChange {
  status: string;
  path: string;
}

export interface RepoStatus {
  isGitRepo: boolean;
  branch: string;
  lastCommit?: CommitInfo;
  shortStatus: string;
  changedFiles: FileChange[];
  clean: boolean;
  remoteUrl?: string;
  error?: string;
}

export interface GitActionResult {
  action: string;
  success: boolean;
  output: string;
}

export interface UsageRecord {
  timestamp: string;
  workspaceId: string;
  provider: string;
  model?: string;
  purpose?: string;
  agentName?: string;
  layerId?: string;
  taskSummary?: string;
  jobId?: string;
  contextTokens?: number;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
  totalTokens: number;
  costUsd: number;
  estimated: boolean;
  source: string;
}

export interface PurposeUsage {
  purpose: string;
  label: string;
  runs: number;
  inputTokens: number;
  outputTokens: number;
  cacheTokens: number;
  totalTokens: number;
  costUsd: number;
  sharePct: number;
}

export interface AgentUsage {
  agentName: string;
  layerId?: string;
  runs: number;
  totalTokens: number;
  costUsd: number;
  sharePct: number;
}

export interface WorkspaceUsage {
  workspaceId: string;
  runs: number;
  totalTokens: number;
  costUsd: number;
  sharePct: number;
}

export interface ProviderAggregate {
  provider: string;
  dailyTokens: number;
  dailyInput: number;
  dailyOutput: number;
  dailyCache: number;
  dailyCostUsd: number;
  weeklyTokens: number;
  weeklyCostUsd: number;
  totalTokens: number;
  totalCostUsd: number;
  estimatedCount: number;
  exactCount: number;
}

export interface BudgetStatus {
  provider: string;
  dailyTokens: number;
  dailyCacheTokens?: number;
  dailyTokenLimit: number;
  dailyTokenPercent?: number;
  dailyCostUsd: number;
  dailyCostLimit: number;
  dailyCostPercent?: number;
  dailyPercent: number;
  weeklyTokens: number;
  weeklyCacheTokens?: number;
  weeklyTokenLimit: number;
  weeklyTokenPercent?: number;
  weeklyCostUsd: number;
  weeklyCostLimit: number;
  weeklyCostPercent?: number;
  weeklyPercent: number;
  maxPercent: number;
  warning: boolean;
  paused: boolean;
  autoPauseAt95: boolean;
  hardStopAt100?: boolean;
  hardStopped?: boolean;
  reason?: string;
}

export interface BudgetLimitInput {
  dailyTokenLimit: number;
  weeklyTokenLimit: number;
  dailyCostUsd: number;
  weeklyCostUsd: number;
  autoPauseAt95: boolean;
}

export interface UsageSummary {
  todayTokens: number;
  todayCostUsd: number;
  weeklyTokens: number;
  weeklyCostUsd: number;
  byProvider: Record<string, ProviderAggregate>;
  byPurpose?: PurposeUsage[];
  byAgent?: AgentUsage[];
  byWorkspace?: WorkspaceUsage[];
  topRuns?: UsageRecord[];
  recentRecords: UsageRecord[];
  budgets: Record<string, BudgetStatus>;
}

export interface ActiveRunMetric {
  workspaceId: string;
  jobId: string;
  provider: string;
  agentName: string;
  mode: string;
  runtimeSec: number;
}

export interface SystemMetrics {
  timestamp: string;
  uptimeSeconds: number;
  activeProcesses: number;
  queueLength: number;
  goRoutines: number;
  numCpu: number;
  cpuPercent: number;
  processMemMb: number;
  hostMemUsedMb: number;
  hostMemTotalMb: number;
  hostMemPercent: number;
  activeRuns: ActiveRunMetric[];
}

export interface SystemInfo {
  name: string;
  version: string;
  port: number;
  localUrl: string;
  lanUrl: string;
  dataDir: string;
  tokenPath: string;
  defaultProvider: string;
  customProvider: CustomProviderConfig;
  localSession?: boolean;
  lanAccessToken?: string;
}

export interface AuthStatus {
  local: boolean;
  authenticated: boolean;
  tokenRequired: boolean;
}

export interface DaemonStatus {
  os: string;
  running: boolean;
  backgroundRunning?: boolean;
  mode?: string;
  pid?: number;
  startedAt?: string;
  logPath: string;
  pidPath: string;
  autostartEnabled: boolean;
  autostartMethod: string;
  autostartPath: string;
  port: number;
}

export interface DaemonLogsResponse {
  logs: string;
  lines: string[];
  tail: number;
  logPath: string;
}

export interface DirEntry {
  name: string;
  path: string;
  isGitRepo: boolean;
  hasHarness: boolean;
  hasAgentDir?: boolean;
  hasClaudeDir: boolean;
  techStack: string[];
  suggestedRole?: string;
  registered: boolean;
}

export interface DetectedSolutionGroup {
  name: string;
  parentPath: string;
  repos: DirEntry[];
  suggestedTopology: 'steuerer-hub' | 'direct' | string;
  alreadyRegistered: boolean;
}

export interface FSBrowseResult {
  currentPath: string;
  parentPath: string;
  current: DirEntry;
  directories: DirEntry[];
}

export interface ChecklistItem {
  id: string;
  label: string;
  done: boolean;
}

export interface ReleasePlan {
  workspaceId: string;
  workspaceName: string;
  latestTag: string;
  tags: string[];
  suggestedNext: string;
  commits: CommitInfo[];
  draftMarkdown: string;
  checklist: ChecklistItem[];
}

export interface K8sContextInfo {
  name: string;
  cluster: string;
  server?: string;
  user?: string;
  namespace?: string;
  current: boolean;
}

export interface K8sOverview {
  kubeconfigPath: string;
  kubeconfigFound: boolean;
  currentContext: string;
  contexts: K8sContextInfo[];
  kubectlAvailable: boolean;
  kubectlVersion?: string;
  transport?: 'local' | 'ssh' | string;
  sshHostId?: string;
  sshHostName?: string;
  error?: string;
}

export interface K8sPodInfo {
  name: string;
  namespace: string;
  phase: string;
  ready: string;
  restarts: number;
  node?: string;
  createdAt?: string;
}

export interface SSHHost {
  id: string;
  name: string;
  host: string;
  port: number;
  user: string;
  keyId?: string;
  keyPath: string;
  groupIds?: string[];
  description?: string;
  createdAt: string;
}

export interface SSHKey {
  id: string;
  name: string;
  algorithm: string;
  privateKeyPath: string;
  publicKey: string;
  fingerprint: string;
  managed: boolean;
  encrypted?: boolean;
  unlocked?: boolean;
  hasSavedPassphrase?: boolean;
  createdAt: string;
}

export interface DiscoveredSSHKey {
  name: string;
  privateKeyPath: string;
  algorithm: string;
  publicKey: string;
  fingerprint: string;
  encrypted: boolean;
}

export interface SSHGroup {
  id: string;
  name: string;
  description?: string;
  defaultKeyId?: string;
  hostIds: string[];
  accessMode: 'read-only' | 'read-write';
  allowedCommands?: string[];
  blockedCommands?: string[];
  createdAt: string;
}

export interface SSHExecResult {
  hostId: string;
  hostName: string;
  address: string;
  command: string;
  ok: boolean;
  output: string;
  latencyMs: number;
  error?: string;
}

export interface K8sPodLogs {
  context: string;
  namespace: string;
  pod: string;
  logs: string;
  events: string;
}

export interface GitHubIssue {
  number: number;
  title: string;
  state: string;
  url: string;
  author: string;
  labels: string[];
  updatedAt: string;
}

export interface GitHubRun {
  databaseId: number;
  displayTitle: string;
  workflowName: string;
  status: string;
  conclusion: string;
  headBranch: string;
  url: string;
  createdAt: string;
}

export interface WorkspaceMemory {
  workspaceId: string;
  path: string;
  content: string;
  exists: boolean;
}

export interface UpdateCheckResult {
  currentVersion: string;
  latestVersion: string;
  updateAvailable: boolean;
  assetName: string;
  downloadUrl?: string;
  checksumsUrl?: string;
  releaseUrl?: string;
  releaseNotes?: string;
  publishedAt?: string;
  error?: string;
}

export interface UpdateApplyResult {
  applied: boolean;
  previousVersion: string;
  installedVersion: string;
  binaryPath: string;
  sha256: string;
  restartRequired: boolean;
  message: string;
}

export interface RuleItem {
  id: string;
  title: string;
  category: string;
  severity: 'must' | 'should';
  enabled: boolean;
  instruction: string;
}

export interface PolicyConfig {
  protectClaudeFiles: boolean;
  enforceSpoc: boolean;
  responseLanguage: 'de' | 'en';
  commitStyle: 'conventional' | 'freeform';
  requireTestsBeforeDone: boolean;
  requireHandoffUpdate: boolean;
  allowDirectPush: boolean;
  protectedPaths: string[];
  blockedCommands: string[];
  customRules: RuleItem[];
}

export interface RuleFile {
  name: string;
  path: string;
  content: string;
  protected: boolean;
}

export type MemoryEntryType = 'adr' | 'convention' | 'gotcha' | 'api_contract' | 'infra' | 'snippet';

export interface MemoryEntry {
  id: string;
  workspaceId: string;
  type: MemoryEntryType;
  title: string;
  content: string;
  tags: string[];
  pinned: boolean;
  source?: string;
  createdAt: string;
  updatedAt: string;
}

export interface ProjectBlueprint {
  schemaVersion: string;
  exportedAt: string;
  workspace: {
    name: string;
    path: string;
    group: string;
    description?: string;
    tags?: string[];
    pinned?: boolean;
    defaultProvider: string;
    sshGroups?: string[];
    layers: LayerConfig[];
    policy?: PolicyConfig;
  };
  memoryEntries?: MemoryEntry[];
}

export type TaskStatus = 'backlog' | 'in_progress' | 'review' | 'done';
export type TaskPriority = 'low' | 'medium' | 'high' | 'critical';
export type TaskCategory = 'task' | 'bug' | 'incident' | 'feature' | 'chore' | 'support';
export type TaskTriageStatus = 'pending' | 'running' | 'done' | 'failed' | '';

export interface ProjectTask {
  id: string;
  workspaceId: string;
  title: string;
  description: string;
  category?: TaskCategory | string;
  source?: string;
  status: TaskStatus;
  priority: TaskPriority;
  targetLayer?: string;
  tags: string[];
  githubIssue?: number;
  pipelineRunId?: string;
  jobId?: string;
  subagentRunId?: string;
  branch?: string;
  worktreePath?: string;
  forgeIssueUrl?: string;
  forgeProvider?: string;
  prUrls?: string[];
  goalId?: string;
  dependsOn?: string[];
  autoRetryCount?: number;
  lastError?: string;
  releaseTag?: string;
  autoTriage?: boolean;
  triageStatus?: TaskTriageStatus;
  triageSummary?: string;
  triageRootCause?: string;
  triageFixPlan?: string;
  triageAffectedFiles?: string[];
  triageUpdatedAt?: string;
  triageError?: string;
  createdAt: string;
  updatedAt: string;
}

export interface TaskAssistDraft {
  title: string;
  description: string;
  category: string;
  priority: TaskPriority;
  targetLayer?: string;
  tags?: string[];
  autoTriage: boolean;
  affectedFiles?: string[];
  hints?: string[];
}

export interface CodeSearchMatch {
  layerId: string;
  layerName: string;
  repoPath: string;
  file: string;
  line: number;
  text: string;
}

export interface CodeTodoItem {
  layerId: string;
  layerName: string;
  file: string;
  line: number;
  kind: 'TODO' | 'FIXME' | 'HACK' | 'BUG';
  text: string;
}

export interface CodeFilePreview {
  layerId: string;
  file: string;
  content: string;
  lines: number;
  truncated: boolean;
}

// --- Code Knowledge Graph (Graphify-inspired) & Repo Optimizer ---

export interface GraphSymbolDef {
  name: string;
  kind: string;
  file: string;
  line: number;
  receiver?: string;
  exported: boolean;
  complexity?: number;
  signature?: string;
}

export interface GraphBuildStats {
  durationMs: number;
  incremental: boolean;
  cacheHits: number;
  cacheMisses: number;
  cacheHitRate: number;
  workersUsed: number;
  gitIntelMs?: number;
  analyticsMs?: number;
  engineVersion: string;
}

export interface GraphNode {
  id: string;
  label: string;
  kind: 'file' | 'package' | 'symbol' | 'route' | 'doc' | 'schema';
  language?: string;
  file?: string;
  line?: number;
  subsystem: string;
  inDegree: number;
  outDegree: number;
  degree: number;
  pageRank?: number;
  commitCount?: number;
  authorCount?: number;
  byteSize?: number;
  complexity?: number;
  symbols?: string[];
  symbolDefs?: GraphSymbolDef[];
}

export interface GraphEdge {
  from: string;
  to: string;
  relation:
    | 'IMPORTS'
    | 'DEFINES'
    | 'CALLS'
    | 'ROUTES_TO'
    | 'DOCUMENTS'
    | 'REFERENCES'
    | 'TESTS'
    | 'INJECTS'
    | 'USES_TYPE'
    | 'CO_CHANGES_WITH';
  confidence: 'EXTRACTED' | 'INFERRED';
  weight?: number;
}

export interface GraphSubsystem {
  name: string;
  nodeCount: number;
  edgeCount: number;
  topNodes: string[];
}

export interface CodeGraphSummary {
  rootPath: string;
  layerId?: string;
  layerName?: string;
  generatedAt: string;
  fileCount: number;
  nodeCount: number;
  edgeCount: number;
  subsystemCount: number;
  languages: Record<string, number>;
  subsystems: GraphSubsystem[];
  godNodes: GraphNode[];
  nodes: GraphNode[];
  edges: GraphEdge[];
  reportPath?: string;
  graphPath?: string;
  estimatedTokenSavings: string;
  buildStats?: GraphBuildStats;
  analytics?: GraphAnalytics;
}

export interface GraphQueryResult {
  query: string;
  matchedNodes: GraphNode[];
  relatedEdges: GraphEdge[];
  contextSnippet: string;
}

export interface GraphPathResult {
  from: string;
  to: string;
  found: boolean;
  hops: number;
  nodes: GraphNode[];
  edges: GraphEdge[];
}

export interface GraphNodeExplain {
  node: GraphNode;
  incoming: GraphEdge[];
  outgoing: GraphEdge[];
  neighbors: GraphNode[];
}

export interface RepoReadinessCheck {
  id: string;
  title: string;
  category: 'graph' | 'handoff' | 'ignore' | 'contracts' | 'hooks';
  passed: boolean;
  weight: number;
  detail: string;
  filePath?: string;
}

export interface RepoAuditResult {
  workspaceId: string;
  layerId?: string;
  repoPath: string;
  score: number;
  grade: string;
  checks: RepoReadinessCheck[];
  graphifyInstalled: boolean;
  graphExists: boolean;
  graphAgeHours?: number;
  recommendations: string[];
}

export interface RepoOptimizeResult {
  repoPath: string;
  created: string[];
  updated: string[];
  skipped: string[];
  graph?: CodeGraphSummary;
  audit: RepoAuditResult;
  message: string;
}

// --- Context-Guard & Handoff / Handout System ---

export interface ContextPressure {
  workspaceId: string;
  model: string;
  contextWindow: number;
  estimatedTokens: number;
  percentUsed: number;
  level: 'healthy' | 'warning' | 'critical';
  recommendHandoff: boolean;
  message: string;
  recentJobCount: number;
  lastHandoffAt?: string;
}

export interface HandoffRecord {
  id: string;
  workspaceId: string;
  layerId?: string;
  title: string;
  trigger: 'manual' | 'context_threshold' | 'pipeline_checkpoint';
  branch?: string;
  summary: string;
  changedFiles: string[];
  openTasks: string[];
  keyDecisions: string[];
  graphHighlights: string[];
  nextSteps: string[];
  resumePrompt: string;
  markdown: string;
  tokenEstimate: number;
  savedTokensEstimate: number;
  createdAt: string;
}

// --- v0.9.0: Daily Usability — Context Preview, Multi-Repo Optimization & Playbooks ---

export interface ContextOptions {
  includePolicies?: boolean;
  includeMemory?: boolean;
  includeGraph?: boolean;
  includeSSH?: boolean;
}

export interface ContextSection {
  id: string;
  label: string;
  enabled: boolean;
  tokens: number;
  chars: number;
  preview?: string;
}

export interface ContextBreakdown {
  workspaceId: string;
  layerId?: string;
  policyTokens: number;
  memoryTokens: number;
  graphTokens: number;
  sshTokens: number;
  promptTokens: number;
  totalTokens: number;
  sections: ContextSection[];
}

export interface LayerAuditEntry {
  layerId: string;
  layerName: string;
  role?: string;
  repoPath: string;
  audit: RepoAuditResult;
}

export interface WorkspaceAuditReport {
  workspaceId: string;
  workspaceName: string;
  averageScore: number;
  grade: string;
  totalRepos: number;
  readyRepos: number;
  layers: LayerAuditEntry[];
}

export interface WorkspaceOptimizeReport {
  workspaceId: string;
  workspaceName: string;
  averageScoreBefore: number;
  averageScoreAfter: number;
  gradeAfter: string;
  totalCreated: number;
  totalUpdated: number;
  totalNodes: number;
  totalEdges: number;
  results: RepoOptimizeResult[];
  message: string;
}

export interface WorkflowTemplate {
  id: string;
  title: string;
  category: 'feature' | 'debug' | 'review' | 'refactor' | 'architecture' | 'handoff';
  mode: string;
  recommendedModel?: string;
  recommendedEffort?: string;
  description: string;
  prompt: string;
}

// --- v0.10.0: Cross-Repo Quality Gate & Native MCP Server ---

export interface QualityCheckResult {
  id: string;
  layerId: string;
  layerName: string;
  repoPath: string;
  stack: string;
  name: string;
  command: string;
  passed: boolean;
  exitCode: number;
  durationSec: number;
  output: string;
}

export interface QualityReport {
  id: string;
  workspaceId: string;
  workspaceName: string;
  passed: boolean;
  totalChecks: number;
  passedChecks: number;
  failedChecks: number;
  durationSec: number;
  createdAt: string;
  checks: QualityCheckResult[];
}

export interface MCPToolInfo {
  name: string;
  category: string;
  description: string;
}

export interface MCPInfo {
  command: string;
  args: string[];
  workspacePath: string;
  tools: MCPToolInfo[];
  snippets: Record<string, string>;
}

// --- v0.11.0: Scheduled Automations, Pre-Commit Diff Reviewer & Project Script Runner ---

export type AutomationKind =
  | 'graph_refresh'
  | 'quality_gate'
  | 'repo_audit'
  | 'safety_handoff'
  | 'custom_prompt'
  | 'pipeline'
  | 'script';

export interface AutomationRunLog {
  timestamp: string;
  ok: boolean;
  summary: string;
  durationSec: number;
}

export interface ScheduledTask {
  id: string;
  workspaceId: string;
  name: string;
  kind: AutomationKind;
  intervalMinutes: number;
  cronExpr?: string;
  timeoutMinutes?: number;
  enabled: boolean;
  layerId?: string;
  prompt?: string;
  scriptId?: string;
  subagent?: string;
  provider?: string;
  model?: string;
  effort?: string;
  triggerEvent?: '' | 'pipeline.completed' | 'deploy.succeeded' | 'deploy.failed';
  onSuccessTaskId?: string;
  onFailureTaskId?: string;
  notifyWebhookUrl?: string;
  notifyOn?: '' | 'error' | 'success' | 'always';
  lastRunAt?: string;
  nextRunAt?: string;
  lastStatus?: 'ok' | 'error' | 'running';
  lastSummary?: string;
  runCount: number;
  history?: AutomationRunLog[];
  createdAt: string;
}

export type AutomationSchedule = ScheduledTask;

export interface WebhookConfig {
  enabled: boolean;
  secret?: string;
  hasSecret: boolean;
  autoCreateTaskOnIssue: boolean;
  issueLabelFilter: string;
  autoReviewOnPR: boolean;
  autoAlertOnCIFailure: boolean;
  updatedAt?: string;
}

export interface WebhookDelivery {
  id: string;
  workspaceId: string;
  provider: string;
  eventType: string;
  summary: string;
  actionTaken?: string;
  status: 'processed' | 'ignored' | 'rejected';
  taskId?: string;
  receivedAt: string;
  count?: number;
}

export interface DiffFinding {
  severity: 'critical' | 'warning' | 'info';
  category: 'secret' | 'debug' | 'large_file' | 'protection' | 'quality';
  repo: string;
  file: string;
  line?: number;
  message: string;
  snippet?: string;
}

export interface DiffReviewReport {
  workspaceId: string;
  layerId?: string;
  scannedRepos: number;
  changedFiles: number;
  additions: number;
  deletions: number;
  criticalCount: number;
  warningCount: number;
  infoCount: number;
  safeToCommit: boolean;
  suggestedCommit: string;
  findings: DiffFinding[];
  scannedAt: string;
}

export interface ProjectScript {
  id: string;
  layerId: string;
  layerName: string;
  repoPath: string;
  source: 'npm' | 'make' | 'go' | 'cargo' | 'python' | 'docker' | 'hook';
  name: string;
  command: string;
  description?: string;
}

export interface ScriptRunResult {
  scriptId: string;
  name: string;
  command: string;
  repoPath: string;
  ok: boolean;
  exitCode: number;
  durationSec: number;
  output: string;
}

// --- Built-in CDP Browser Automation, MCP Browser Tools & QA Test-Agent ---

export interface BrowserConsoleEntry {
  level: string;
  text: string;
  url?: string;
  line?: number;
  timestamp: string;
}

export interface BrowserNetworkError {
  url: string;
  method?: string;
  status?: number;
  errorText?: string;
  resourceType?: string;
  timestamp: string;
}

export interface BrowserInteractiveElement {
  tag: string;
  role?: string;
  text?: string;
  selector: string;
  type?: string;
  name?: string;
  href?: string;
  placeholder?: string;
  ariaLabel?: string;
}

export interface BrowserDOMSnapshot {
  url: string;
  title: string;
  headings: string[];
  elements: BrowserInteractiveElement[];
  textPreview: string;
  elementCount: number;
}

export interface BrowserStatusInfo {
  available: boolean;
  binaryPath?: string;
  running: boolean;
  currentUrl?: string;
  title?: string;
  viewportWidth: number;
  viewportHeight: number;
  consoleCount: number;
  consoleErrors: number;
  networkErrors: number;
  lastScreenshot?: string;
}

export interface BrowserNavigateResult {
  url: string;
  title: string;
  status: number;
  consoleErrors: number;
  networkErrors: number;
  durationMs: number;
  screenshot?: string;
}

export interface BrowserTestStep {
  action:
    | 'navigate'
    | 'wait'
    | 'click'
    | 'type'
    | 'assert_text'
    | 'assert_selector'
    | 'assert_no_console_errors'
    | 'assert_no_network_errors'
    | 'screenshot'
    | 'eval'
    | 'viewport';
  target?: string;
  value?: string;
  timeoutMs?: number;
}

export interface BrowserTestScenario {
  id: string;
  name: string;
  description?: string;
  baseUrl: string;
  viewportWidth?: number;
  viewportHeight?: number;
  steps: BrowserTestStep[];
}

export interface BrowserStepResult {
  index: number;
  action: string;
  target?: string;
  value?: string;
  passed: boolean;
  message: string;
  durationMs: number;
  screenshotDataUrl?: string;
}

export interface BrowserTestRunResult {
  id: string;
  workspaceId: string;
  scenarioName: string;
  baseUrl: string;
  passed: boolean;
  totalSteps: number;
  passedSteps: number;
  failedSteps: number;
  durationSec: number;
  steps: BrowserStepResult[];
  consoleErrors: BrowserConsoleEntry[];
  networkErrors: BrowserNetworkError[];
  finalScreenshot?: string;
  createdAt: string;
}

// --- v1.1.0: Autonomous AI Environment Architect & Smart MCP Provisioner ---

export interface EnvStackPreset {
  id: string;
  label: string;
  category: string;
  description: string;
  frameworks: string[];
  languages: string[];
  defaultDevUrl?: string;
  defaultBuild?: string;
  defaultTest?: string;
  recommendedMcp: string[];
}

export interface DetectedTech {
  id: string;
  name: string;
  category: string;
  version?: string;
  confidence: 'high' | 'medium' | 'user_override';
  evidence?: string;
}

export interface LayerProfile {
  layerId: string;
  layerName: string;
  role?: string;
  repoPath: string;
  primaryStack: string;
  languages: string[];
  frameworks: string[];
  databases: string[];
  devops: string[];
  testing: string[];
  packageManager?: string;
  devServerUrl?: string;
  buildCommand?: string;
  testCommand?: string;
  techs: DetectedTech[];
}

export interface ProjectProfile {
  workspaceId: string;
  workspaceName: string;
  rootPath: string;
  summary: string;
  projectType: string;
  userDescription?: string;
  selectedStacks: string[];
  languages: string[];
  frameworks: string[];
  databases: string[];
  devops: string[];
  testing: string[];
  hasFrontend: boolean;
  hasBackend: boolean;
  hasGitHub: boolean;
  hasDocker: boolean;
  hasKubernetes: boolean;
  devServerUrl?: string;
  techs: DetectedTech[];
  layers: LayerProfile[];
  detectedAt: string;
}

export interface MCPServerSpec {
  id: string;
  name: string;
  category: string;
  description: string;
  reason?: string;
  transport: 'stdio' | 'http';
  command: string;
  args: string[];
  env?: Record<string, string>;
  requiredEnv?: string[];
  url?: string;
  triggers?: string[];
  selectedByDefault: boolean;
  requiresNode?: boolean;
  installedLocally?: boolean;
}

export interface MCPClientTarget {
  id: string;
  label: string;
  scope: 'workspace' | 'user';
  configPath: string;
  format: 'json' | 'toml';
  exists: boolean;
  safeDefault: boolean;
  description: string;
}

export interface PlannedFile {
  path: string;
  action: 'create' | 'merge' | 'update' | 'skip';
  category: string;
  summary: string;
  preview?: string;
  protected?: boolean;
}

export interface EnvArchAnalyzeResult {
  profile: ProjectProfile;
  recommendedMcps: MCPServerSpec[];
  availableClients: MCPClientTarget[];
  plannedFiles: PlannedFile[];
  recommendedRules: string[];
  recommendedAgents: string[];
  recommendedLayers?: LayerConfig[];
  stackPresets: EnvStackPreset[];
  claudeProtectedMsg: string;
}

export interface EnvArchApplyRequest {
  projectHint?: string;
  selectedStacks?: string[];
  devServerUrl?: string;
  selectedMcpIds?: string[];
  customMcps?: MCPServerSpec[];
  targetClients?: string[];
  buildCodeGraph?: boolean;
  installGitHook?: boolean;
  seedMemory?: boolean;
  applyPolicyPreset?: boolean;
  dryRun?: boolean;
}

export interface EnvArchApplyResult {
  workspaceId: string;
  profile: ProjectProfile;
  dryRun: boolean;
  appliedMcps: MCPServerSpec[];
  writtenClients: string[];
  files: PlannedFile[];
  createdCount: number;
  updatedCount: number;
  skippedCount: number;
  memorySeededCount: number;
  graphNodes: number;
  graphEdges: number;
  readinessScore: number;
  readinessGrade: string;
  message: string;
}

export interface EnvArchCatalog {
  stacks: EnvStackPreset[];
  mcpServers: MCPServerSpec[];
}

// --- v1.2.0: Closed-Loop DevStack, Docker Quick-Ops, Git Worktrees, EnvVault & Live MCP Prober ---

export interface ServiceSpec {
  id: string;
  workspaceId: string;
  name: string;
  category: 'frontend' | 'backend' | 'database' | 'worker' | 'custom' | string;
  command: string;
  workingDir: string;
  layerId?: string;
  port?: number;
  healthUrl?: string;
  env?: Record<string, string>;
  autoDiscovered: boolean;
  evidence?: string;
}

export interface ServiceLogLine {
  timestamp: string;
  stream: 'stdout' | 'stderr' | 'system' | string;
  text: string;
  level: 'info' | 'warn' | 'error' | string;
}

export interface ServiceRuntime {
  spec: ServiceSpec;
  status: 'stopped' | 'starting' | 'running' | 'healthy' | 'crashed' | string;
  pid?: number;
  startedAt?: string;
  stoppedAt?: string;
  exitCode?: number;
  lastError?: string;
  healthOk: boolean;
  healthLatencyMs?: number;
  portInUse: boolean;
  portConflict: boolean;
  errorCount: number;
  warnCount: number;
  logCount: number;
}

export interface PortInfo {
  port: number;
  serviceId?: string;
  serviceName?: string;
  inUse: boolean;
  managed: boolean;
}

export interface WorkspaceServicesSnapshot {
  workspaceId: string;
  services: ServiceRuntime[];
  ports: PortInfo[];
  runningCount: number;
  healthyCount: number;
  errorCount: number;
}

export interface CreateServiceRequest {
  id?: string;
  name: string;
  category?: string;
  command: string;
  workingDir?: string;
  port?: number;
  healthUrl?: string;
  env?: Record<string, string>;
}

export interface DockerStatus {
  available: boolean;
  composeV2: boolean;
  clientVersion?: string;
  serverVersion?: string;
  runningCount: number;
  totalCount: number;
  message?: string;
}

export interface DockerContainerInfo {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  ports: string;
  project?: string;
  service?: string;
}

export interface ComposeStackInfo {
  id: string;
  name: string;
  filePath: string;
  workingDir: string;
  layerName?: string;
  services: string[];
  runningHint: number;
}

export interface DockerOverview {
  status: DockerStatus;
  containers: DockerContainerInfo[];
  stacks: ComposeStackInfo[];
}

export interface DockerActionResult {
  ok: boolean;
  action: string;
  target: string;
  output: string;
  message?: string;
}

export interface WorktreeInfo {
  id: string;
  path: string;
  branch: string;
  headSha: string;
  isMain: boolean;
  isManaged: boolean;
  isDetached: boolean;
  locked: boolean;
  prunable: boolean;
  dirtyCount: number;
  untracked: number;
  ahead: number;
  behind: number;
  lastCommitMsg?: string;
  updatedAt?: string;
}

export interface WorktreeListResponse {
  repoPath: string;
  worktrees: WorktreeInfo[];
  managedCount: number;
  dirtyCount: number;
}

export interface WorktreeCreateRequest {
  name: string;
  branch?: string;
  baseRef?: string;
  existing?: boolean;
  layerId?: string;
}

export interface WorktreeDiffSummary {
  path: string;
  branch: string;
  changedFiles: string[];
  stat: string;
  diff: string;
  truncated: boolean;
}

export interface WorktreeMergeResult {
  merged: boolean;
  sourceBranch: string;
  targetBranch: string;
  commitSha?: string;
  output: string;
  message: string;
}

export interface EnvVarEntry {
  key: string;
  status: 'present' | 'missing' | 'empty' | 'process_only' | 'extra' | string;
  maskedValue?: string;
  isSecret: boolean;
  sources: string[];
  definedIn: string[];
  defaultHint?: string;
  repoPath: string;
  layerName?: string;
}

export interface EnvFileSummary {
  relPath: string;
  repoPath: string;
  exists: boolean;
  isExample: boolean;
  isGitIgnored: boolean;
  isTracked: boolean;
  keyCount: number;
}

export interface EnvSecretFinding {
  file: string;
  line: number;
  rule: string;
  severity: 'high' | 'medium' | string;
  snippet: string;
}

export interface EnvVaultReport {
  workspaceId: string;
  repoPath: string;
  files: EnvFileSummary[];
  variables: EnvVarEntry[];
  secretFindings: EnvSecretFinding[];
  gitIgnoreSafe: boolean;
  missingCount: number;
  emptyCount: number;
  presentCount: number;
  healthScore: number;
  recommendations: string[];
  claudeProtected: boolean;
}

export interface EnvVaultSyncResult {
  targetFile: string;
  addedKeys: string[];
  skippedKeys: string[];
  gitIgnoreUpdated: boolean;
  message: string;
}

export interface MCPProbeResult {
  id: string;
  name: string;
  command: string;
  args: string[];
  ok: boolean;
  latencyMs: number;
  serverName?: string;
  serverVersion?: string;
  protocolVersion?: string;
  toolCount: number;
  tools: string[];
  error?: string;
}

export interface MCPToolCallResult {
  tool: string;
  ok: boolean;
  durationMs: number;
  output: unknown;
  error?: string;
}

// --- v1.3.0: API Endpoint Studio, Browser A11y/Perf Audit & Secret-Free Team Blueprints ---

export interface DiscoveredRoute {
  id: string;
  method: string;
  path: string;
  framework: string;
  handler?: string;
  file: string;
  line: number;
  layerName?: string;
  description?: string;
}

export interface APIAssertionSpec {
  type: 'status_eq' | 'status_2xx' | 'body_contains' | 'json_field_eq' | 'latency_lt_ms' | 'header_exists' | string;
  target?: string;
  expected?: string;
}

export interface APIAssertionResult {
  spec: APIAssertionSpec;
  passed: boolean;
  actual: string;
  message: string;
}

export interface APIExecuteRequest {
  name?: string;
  method: string;
  url: string;
  headers?: Record<string, string>;
  body?: string;
  timeoutMs?: number;
  assertions?: APIAssertionSpec[];
  saveToHistory?: boolean;
}

export interface APIExecuteResponse {
  id: string;
  timestamp: string;
  method: string;
  url: string;
  statusCode: number;
  statusText: string;
  latencyMs: number;
  sizeBytes: number;
  headers: Record<string, string>;
  body: string;
  bodyTruncated: boolean;
  isJson: boolean;
  assertions: APIAssertionResult[];
  allPassed: boolean;
  error?: string;
}

export interface SavedAPIRequest {
  id: string;
  name: string;
  group?: string;
  method: string;
  url: string;
  headers?: Record<string, string>;
  body?: string;
  assertions?: APIAssertionSpec[];
  updatedAt: string;
}

export interface APIHistoryEntry {
  id: string;
  timestamp: string;
  method: string;
  url: string;
  statusCode: number;
  latencyMs: number;
  allPassed: boolean;
  error?: string;
}

export interface APIStudioState {
  workspaceId: string;
  baseUrlHint: string;
  routes: DiscoveredRoute[];
  saved: SavedAPIRequest[];
  history: APIHistoryEntry[];
}

export interface BrowserAuditFinding {
  id: string;
  category: 'a11y' | 'performance' | 'seo' | 'hygiene' | string;
  severity: 'critical' | 'warning' | 'info' | string;
  title: string;
  detail: string;
  selector?: string;
  count?: number;
}

export interface BrowserAuditMetrics {
  ttfbMs: number;
  domContentLoadedMs: number;
  loadTimeMs: number;
  domNodeCount: number;
  resourceCount: number;
  imageCount: number;
  missingAltImages: number;
  unlabeledControls: number;
  duplicateIdCount: number;
  headingCount: number;
  h1Count: number;
  consoleErrors: number;
  networkErrors: number;
}

export interface BrowserPageAuditReport {
  url: string;
  title: string;
  lang: string;
  hasViewport: boolean;
  auditedAt: string;
  durationMs: number;
  overallScore: number;
  a11yScore: number;
  perfScore: number;
  hygieneScore: number;
  grade: string;
  metrics: BrowserAuditMetrics;
  findings: BrowserAuditFinding[];
  summary: string;
}

export interface PortableLayer {
  id: string;
  name: string;
  role: string;
  relativePath: string;
  provider?: string;
  model?: string;
  effort?: string;
  defaultBranch?: string;
}

export interface WorkspaceBundle {
  schemaVersion: string;
  exportedAt: string;
  sourceVersion: string;
  workspaceName: string;
  group?: string;
  description?: string;
  defaultProvider?: string;
  policy: PolicyConfig;
  layers: PortableLayer[];
  pinnedMemory: MemoryEntry[];
  customServices: CreateServiceRequest[];
  savedRequests: SavedAPIRequest[];
  redactedNotes: string[];
}

export interface WorkspaceBundleImportResult {
  dryRun: boolean;
  policyUpdated: boolean;
  memoryImported: number;
  memorySkipped: number;
  servicesAdded: number;
  requestsAdded: number;
  warnings: string[];
  message: string;
}

// --- v1.4.0: Next-Gen Code Knowledge Graph Engine v2 (Analytics, Impact, Context Packer, Watcher, Federated) ---

export interface DependencyCycle {
  id: string;
  length: number;
  severity: 'high' | 'medium' | string;
  nodes: string[];
  summary: string;
}

export interface SubsystemMetric {
  name: string;
  nodeCount: number;
  internalEdges: number;
  afferentCoupling: number;
  efferentCoupling: number;
  instability: number;
  cohesion: number;
  avgPageRank: number;
  topHub?: string;
}

export interface OrphanCandidate {
  nodeId: string;
  file: string;
  language: string;
  subsystem: string;
  outDegree: number;
  reason: string;
}

export interface GitHotspot {
  nodeId: string;
  file: string;
  subsystem: string;
  commitCount: number;
  authorCount: number;
  pageRank: number;
  degree: number;
  hotspotScore: number;
  riskLevel: 'critical' | 'high' | 'medium' | string;
  lastChanged?: string;
}

export interface CoChangePair {
  fileA: string;
  fileB: string;
  coCommits: number;
  confidence: number;
  hasCodeEdge: boolean;
}

export interface ArchitectureFinding {
  severity: 'critical' | 'warning' | 'info' | string;
  category: 'cycle' | 'hotspot' | 'coupling' | 'orphan' | 'god_node' | string;
  title: string;
  detail: string;
  nodes?: string[];
}

export interface GraphAnalytics {
  healthScore: number;
  healthGrade: string;
  cycleCount: number;
  cycles: DependencyCycle[];
  subsystems: SubsystemMetric[];
  orphans: OrphanCandidate[];
  topPageRank: GraphNode[];
  hotspots: GitHotspot[];
  coChanges: CoChangePair[];
  findings: ArchitectureFinding[];
  testCoverageHint: number;
  computedAt: string;
}

export interface ImpactedNode {
  node: GraphNode;
  distance: number;
  via: string;
  impactKind: 'direct' | 'transitive' | 'test' | 'route' | 'co_change' | string;
  score: number;
}

export interface GraphImpactReport {
  targets: string[];
  resolvedSeeds: GraphNode[];
  maxHops: number;
  riskLevel: 'low' | 'medium' | 'high' | 'critical' | string;
  riskScore: number;
  directCount: number;
  transitiveCount: number;
  affectedNodes: ImpactedNode[];
  affectedRoutes: GraphNode[];
  affectedTests: GraphNode[];
  coChangeFiles: string[];
  affectedSubsystems: string[];
  summary: string;
  recommendedCommands: string[];
}

export interface GraphContextPackRequest {
  task: string;
  focusFiles?: string[];
  maxTokens?: number;
  maxFiles?: number;
  includeSnippets?: boolean;
  includeTests?: boolean;
  layer?: string;
}

export interface PackedFileExcerpt {
  nodeId: string;
  file: string;
  kind: string;
  subsystem: string;
  relevanceScore: number;
  reason: string;
  estimatedTokens: number;
  symbols?: string[];
  excerpt?: string;
}

export interface GraphContextPackResult {
  task: string;
  tokenBudget: number;
  estimatedTokens: number;
  fullRepoTokens: number;
  savingsPercent: number;
  files: PackedFileExcerpt[];
  relatedRoutes: string[];
  relatedTests: string[];
  coChangeWarnings: string[];
  promptMarkdown: string;
}

export interface GraphSymbolLookupResult {
  query: string;
  found: boolean;
  matches: GraphSymbolDef[];
  ownerNodes: GraphNode[];
  callers: GraphNode[];
  callees: GraphNode[];
  tests: GraphNode[];
}

export interface GraphWatcherStatus {
  running: boolean;
  enabled: boolean;
  watchedRepos: number;
  pollIntervalSec: number;
  totalAutoBuilds: number;
  lastCheckAt?: string;
  lastRebuildAt?: string;
  lastRebuildMs?: number;
  lastChangedCount?: number;
  lastError?: string;
  cacheHitRate: number;
}

export interface CrossLayerLink {
  fromLayer: string;
  fromNode: string;
  toLayer: string;
  toNode: string;
  relation: string;
  route?: string;
}

export interface FederatedGraphSummary {
  workspaceId: string;
  workspaceName: string;
  generatedAt: string;
  layerCount: number;
  totalFiles: number;
  totalNodes: number;
  totalEdges: number;
  crossLayerLinks: CrossLayerLink[];
  layers: CodeGraphSummary[];
  unified?: CodeGraphSummary;
}

// --- v1.5.0: Graph Engine v3 — Communities, Arch Guardrails, History/Drift, K-Hop Subgraph & Mermaid/DOT Export ---

export interface GraphCommunity {
  id: string;
  label: string;
  dominantSubsystem: string;
  nodeCount: number;
  internalEdges: number;
  externalEdges: number;
  cohesion: number;
  topNodes: string[];
  bridgeNodes: string[];
  subsystems: string[];
}

export interface MisplacedFile {
  nodeId: string;
  file: string;
  currentSubsystem: string;
  suggestedSubsystem: string;
  communityId: string;
  externalAffinity: number;
  reason: string;
}

export interface GraphCommunityReport {
  modularity: number;
  communityCount: number;
  communities: GraphCommunity[];
  bridgeNodes: GraphNode[];
  misplacedFiles: MisplacedFile[];
  summary: string;
}

export interface ArchRule {
  id: string;
  name: string;
  description?: string;
  kind: 'forbid_edge' | 'max_cycles' | 'max_fan_out' | 'max_complexity' | 'require_tests' | string;
  severity: 'critical' | 'warning' | 'info' | string;
  fromPattern?: string;
  toPattern?: string;
  relations?: string[];
  threshold?: number;
  enabled: boolean;
}

export interface ArchViolation {
  ruleId: string;
  ruleName: string;
  severity: string;
  from: string;
  to?: string;
  relation?: string;
  message: string;
  suggestion?: string;
}

export interface ArchGuardReport {
  source: 'project_file' | 'smart_defaults' | string;
  configPath: string;
  complianceScore: number;
  grade: string;
  passed: boolean;
  totalRules: number;
  passedRules: number;
  failedRules: number;
  criticalCount: number;
  warningCount: number;
  rules: ArchRule[];
  violations: ArchViolation[];
  summary: string;
  checkedAt: string;
}

export interface GraphHistoryPoint {
  timestamp: string;
  headSha?: string;
  branch?: string;
  fileCount: number;
  nodeCount: number;
  edgeCount: number;
  subsystemCount: number;
  healthScore: number;
  healthGrade: string;
  cycleCount: number;
  orphanCount: number;
  hotspotCount: number;
  testCoverageHint: number;
  modularity?: number;
  violationCount?: number;
  buildMs?: number;
  cacheHitRate?: number;
  topHubIds?: string[];
}

export interface GraphHistoryDelta {
  hasBaseline: boolean;
  fromSha?: string;
  toSha?: string;
  filesDelta: number;
  nodesDelta: number;
  edgesDelta: number;
  healthDelta: number;
  cyclesDelta: number;
  orphansDelta: number;
  violationsDelta: number;
  newHubs: string[];
  trend: 'improving' | 'stable' | 'degrading' | string;
  summary: string;
}

export interface GraphHistoryReport {
  points: GraphHistoryPoint[];
  latest?: GraphHistoryPoint;
  delta: GraphHistoryDelta;
}

export interface GraphSubgraphResult {
  seeds: GraphNode[];
  direction: string;
  maxHops: number;
  nodes: GraphNode[];
  edges: GraphEdge[];
  entryPoints: string[];
  leafNodes: string[];
  mermaid: string;
  summary: string;
}

export interface GraphExportResult {
  format: string;
  nodeCount: number;
  edgeCount: number;
  content: string;
  truncated: boolean;
}

// --- v1.6.0: Graph Engine v4 — GQL-Lite, API Contract Drift, Graph Task Planner, Call-Chain & Background Intel ---

export interface GQLPreset {
  id: string;
  name: string;
  query: string;
  description: string;
  category: string;
}

export interface GQLResult {
  query: string;
  parsedTerms: string[];
  sortBy: string;
  totalMatch: number;
  durationUs: number;
  nodes: GraphNode[];
  edges: GraphEdge[];
  summary: string;
  error?: string;
}

export interface ContractLink {
  status: 'matched' | 'broken_frontend_call' | 'unused_backend_route' | string;
  method?: string;
  route: string;
  frontendFile?: string;
  backendRoute?: string;
  backendFile?: string;
  backendLine?: number;
  handler?: string;
  detail?: string;
}

export interface ContractDriftReport {
  totalBackendRoutes: number;
  totalFrontendCalls: number;
  matchedCount: number;
  brokenCallCount: number;
  unusedRouteCount: number;
  coveragePercent: number;
  healthGrade: string;
  brokenCalls: ContractLink[];
  unusedRoutes: ContractLink[];
  matchedContracts: ContractLink[];
  summary: string;
}

export interface TaskPlanStep {
  order: number;
  phase: string;
  nodeId: string;
  file: string;
  subsystem: string;
  action: string;
  reason: string;
  risk: string;
  keySymbols?: string[];
}

export interface TaskExecutionPlan {
  task: string;
  riskLevel: string;
  riskScore: number;
  estimatedFiles: number;
  steps: TaskPlanStep[];
  affectedRoutes: string[];
  affectedTests: string[];
  coChangeChecklist: string[];
  recommendedCommands: string[];
  planMarkdown: string;
  summary: string;
}

export interface CallChainPath {
  hops: number;
  directed: boolean;
  nodes: GraphNode[];
  edges: GraphEdge[];
  summary: string;
}

export interface CallChainReport {
  from: string;
  to: string;
  fromNode?: GraphNode;
  toNode?: GraphNode;
  found: boolean;
  pathCount: number;
  paths: CallChainPath[];
  mermaid?: string;
  summary: string;
}

export interface BackgroundAlert {
  id: string;
  severity: 'critical' | 'warning' | 'info' | string;
  category: string;
  title: string;
  detail: string;
  nodes?: string[];
  detectedAt: string;
}

export interface BackgroundIntelReport {
  rootPath: string;
  updatedAt: string;
  sweepDurationMs: number;
  totalSweeps: number;
  healthScore: number;
  healthGrade: string;
  modularity: number;
  guardCompliance: number;
  contractCoverage: number;
  untestedHotspots: GraphNode[];
  alerts: BackgroundAlert[];
  summary: string;
}

// --- v1.7.0: Graph Engine v5 — Semantic Similarity/Clones, Git-Ref Arch Diff, Symbol Refactor Preview, Memory Sync & Benchmarks ---

export interface SimilarFileMatch {
  file: string;
  subsystem: string;
  language: string;
  similarity: number;
  similarityPct: number;
  sharedTokens: string[];
  sharedShingles: number;
  lineCount: number;
  reason: string;
}

export interface SimilarityReport {
  targetFile: string;
  analyzedFiles: number;
  durationMs: number;
  matches: SimilarFileMatch[];
  summary: string;
}

export interface DuplicatePair {
  fileA: string;
  fileB: string;
  subsystemA: string;
  subsystemB: string;
  similarity: number;
  similarityPct: number;
  sharedShingles: number;
  sharedTokens: string[];
  severity: 'high' | 'medium' | 'low' | string;
  suggestion: string;
}

export interface DuplicateReport {
  minSimilarity: number;
  analyzedFiles: number;
  duplicateCount: number;
  durationMs: number;
  pairs: DuplicatePair[];
  summary: string;
}

export interface ArchDiffFileDelta {
  file: string;
  status: 'added' | 'modified' | 'deleted' | string;
  subsystem: string;
  complexityBefore: number;
  complexityAfter: number;
  complexityDelta: number;
  addedSymbols: string[];
  removedSymbols: string[];
  addedImports: string[];
  removedImports: string[];
  pageRank: number;
}

export interface GitArchDiffReport {
  baseRef: string;
  headRef: string;
  baseCommit?: string;
  headCommit?: string;
  changedFiles: number;
  addedFiles: number;
  modifiedFiles: number;
  deletedFiles: number;
  addedSymbols: number;
  removedSymbols: number;
  addedEdges: number;
  removedEdges: number;
  complexityDelta: number;
  newCycles: number;
  resolvedCycles: number;
  newRoutes: string[];
  removedRoutes: string[];
  riskLevel: 'low' | 'medium' | 'high' | string;
  riskScore: number;
  fileDeltas: ArchDiffFileDelta[];
  summary: string;
}

export interface SymbolOccurrence {
  file: string;
  line: number;
  column: number;
  snippet: string;
  isDefinition: boolean;
  isTest: boolean;
  previewLine?: string;
}

export interface SymbolRefactorPreview {
  symbol: string;
  newName?: string;
  kind: string;
  definedIn: string;
  definedLine: number;
  subsystem: string;
  totalReferences: number;
  affectedFiles: number;
  affectedTestFiles: number;
  riskLevel: 'low' | 'medium' | 'high' | string;
  riskScore: number;
  nameConflict: boolean;
  conflictDetail?: string;
  occurrences: SymbolOccurrence[];
  blastRadiusFiles: string[];
  recommendedTests: string[];
  summary: string;
}

export interface MemorySyncItem {
  type: string;
  title: string;
  action: 'created' | 'updated' | 'unchanged' | string;
  tags: string[];
}

export interface MemorySyncReport {
  workspaceId: string;
  syncedAt: string;
  created: number;
  updated: number;
  unchanged: number;
  items: MemorySyncItem[];
  summary: string;
}

export interface GraphBenchmarkReport {
  rootPath: string;
  measuredAt: string;
  totalFiles: number;
  totalNodes: number;
  totalEdges: number;
  coldBuildMs: number;
  warmBuildMs: number;
  speedupFactor: number;
  cacheHitRate: number;
  indexBuildUs: number;
  bm25SearchUs: number;
  gqlQueryUs: number;
  impactBFSUs: number;
  contextPackUs: number;
  similarityMs: number;
  memoryAllocKB: number;
  grade: string;
  summary: string;
}

// --- v1.8.0: Autonomous Agent Brief ---

export interface AgentBriefReport {
  rootPath: string;
  generatedAt: string;
  totalFiles: number;
  totalNodes: number;
  totalEdges: number;
  healthScore: number;
  healthGrade: string;
  modularity: number;
  contractCoverage: number;
  cycleCount: number;
  estimatedTokens: number;
  writtenPath?: string;
  topGodNodes: string[];
  keySubsystems: string[];
  activeWarnings: string[];
  briefMarkdown: string;
  summary: string;
}

// --- v1.15.0: Global Search, System Doctor, Templates, Favorites/Recents, Steuerer-Hub & Pipeline Controls ---

export type GlobalSearchKind =
  | 'workspace'
  | 'task'
  | 'pipeline'
  | 'subagent'
  | 'symbol'
  | 'file'
  | 'route'
  | 'template'
  | 'memory'
  | 'service'
  | string;

export interface GlobalSearchHit {
  id: string;
  kind: GlobalSearchKind;
  title: string;
  subtitle?: string;
  snippet?: string;
  workspaceId?: string;
  workspaceName?: string;
  route: string;
  queryParams?: Record<string, string>;
  badge?: string;
  icon?: string;
  score?: number;
  meta?: Record<string, unknown>;
}

export interface GlobalSearchResponse {
  query: string;
  workspaceId?: string;
  total?: number;
  durationMs?: number;
  hits: GlobalSearchHit[];
  results?: GlobalSearchHit[];
  countsByKind?: Record<string, number>;
}

export type DoctorCheckStatus = 'pass' | 'warn' | 'fail' | string;

export interface DoctorCheck {
  id: string;
  category: string;
  name: string;
  status: DoctorCheckStatus;
  detail: string;
  fixHint?: string;
  version?: string;
}

export interface DoctorSummary {
  pass: number;
  warn: number;
  fail: number;
}

export interface DoctorReport {
  ok: boolean;
  checkedAt: string;
  summary: DoctorSummary;
  checks: DoctorCheck[];
}

export type SavedTemplateKind = 'prompt' | 'snippet' | 'pipeline_preset' | string;

export interface TemplatePipelineConfig {
  startLayer?: string;
  autoPlan?: boolean;
  verifyAfterRun?: boolean;
  maxCostUsd?: number;
}

export interface SavedTemplate {
  id: string;
  kind: SavedTemplateKind;
  title: string;
  description?: string;
  category?: string;
  prompt: string;
  workspaceId?: string;
  builtin?: boolean;
  createdAt?: string;
  pipelineConfig?: TemplatePipelineConfig;
}

export interface UserFavorite {
  id: string;
  kind: 'workspace' | 'route' | 'template' | 'pipeline' | 'agent' | string;
  workspaceId?: string;
  refId?: string;
  label: string;
  subtitle?: string;
  route?: string;
  icon?: string;
  createdAt?: string;
}

export interface UserRecent {
  id: string;
  kind: string;
  workspaceId?: string;
  refId?: string;
  label: string;
  subtitle?: string;
  route?: string;
  icon?: string;
  visitedAt?: string;
}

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

// --- v1.16.0: Multi-Repo Chats ---

export interface RepoChatToolCall {
  name: string;
  detail?: string;
  status?: string;
  timestamp: string;
}

// --- v1.17.0: Interactive Repo-Chat Questions & Answers ---

export interface RepoChatQuestionOption {
  id: string;
  label: string;
  description?: string;
  recommended?: boolean;
}

export interface RepoChatQuestion {
  id: string;
  header?: string;
  question: string;
  multiSelect?: boolean;
  source: 'tool' | 'markdown' | string;
  options: RepoChatQuestionOption[];
  answered?: boolean;
  answerText?: string;
}

export interface RepoChatQuestionAnswer {
  questionId: string;
  question?: string;
  selectedLabels?: string[];
  customText?: string;
}

export interface RepoChatMessage {
  id: string;
  role: 'user' | 'assistant' | 'system';
  content: string;
  toolCalls?: RepoChatToolCall[];
  questions?: RepoChatQuestion[];
  provider?: string;
  model?: string;
  tokens?: number;
  costUsd?: number;
  durationSec?: number;
  error?: string;
  createdAt: string;
}

export interface RepoChatSession {
  id: string;
  workspaceId: string;
  layerId: string;
  repoName: string;
  repoPath: string;
  role: string;
  readOnly?: boolean;
  provider: string;
  model?: string;
  effort?: string;
  providerSessionId?: string;
  status: 'IDLE' | 'RUNNING' | 'ERROR';
  activeMessageId?: string;
  lastError?: string;
  messages: RepoChatMessage[];
  pendingQuestions?: RepoChatQuestion[];
  totalTokens?: number;
  totalCostUsd?: number;
  resumeCommand: string;
  updatedAt: string;
  createdAt: string;
}

export interface RepoChatTerminalResult {
  layerId: string;
  repoName: string;
  repoPath: string;
  provider: string;
  providerSessionId?: string;
  command: string;
  launched: boolean;
  terminal?: string;
  error?: string;
}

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

