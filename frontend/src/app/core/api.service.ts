import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  AgentBriefReport,
  AgentFile,
  BatchPRReviewResult,
  PRReviewPolicy,
  PRReviewReport,
  WorkspaceOpenPR,
  WorkspacePRReviewConfigResponse,
  AgentMigrationResult,
  APIExecuteRequest,
  APIExecuteResponse,
  APIStudioState,
  ArchGuardReport,
  ArchRule,
  AutomationKind,
  BackgroundIntelReport,
  BrowserConsoleEntry,
  BrowserDOMSnapshot,
  BrowserNavigateResult,
  BrowserNetworkError,
  BrowserPageAuditReport,
  BrowserStatusInfo,
  BrowserTestRunResult,
  BrowserTestScenario,
  BudgetLimitInput,
  BudgetStatus,
  BusEvent,
  CallChainReport,
  ChecklistItem,
  CodeFilePreview,
  CodeGraphSummary,
  CodeSearchMatch,
  CodeTodoItem,
  ContextBreakdown,
  ContextOptions,
  ContextPressure,
  ContractDriftReport,
  CreateServiceRequest,
  CustomProviderConfig,
  DaemonLogsResponse,
  DaemonStatus,
  DetectedSolutionGroup,
  DiffReviewReport,
  DirEntry,
  DiscoveredSSHKey,
  DockerActionResult,
  DockerOverview,
  DoctorReport,
  DuplicateReport,
  EnvArchAnalyzeResult,
  EnvArchApplyRequest,
  EnvArchApplyResult,
  EnvArchCatalog,
  EnvVaultReport,
  EnvVaultSyncResult,
  FederatedGraphSummary,
  FSBrowseResult,
  GitActionResult,
  GitArchDiffReport,
  GitHubIssue,
  GitHubRun,
  GlobalSearchResponse,
  GQLPreset,
  GQLResult,
  GraphAnalytics,
  GraphBenchmarkReport,
  GraphCommunityReport,
  GraphContextPackRequest,
  GraphContextPackResult,
  GraphExportResult,
  GraphHistoryReport,
  GraphImpactReport,
  OrchestratorPlan,
  SpawnSubagentRequest,
  SubagentRun,
  SubagentSpec,
  SubagentTemplate,
  GraphNodeExplain,
  GraphPathResult,
  GraphQueryResult,
  GraphSubgraphResult,
  GraphSymbolLookupResult,
  GraphWatcherStatus,
  HandoffRecord,
  HarnessResult,
  Job,
  K8sOverview,
  K8sPodInfo,
  K8sPodLogs,
  LayerConfig,
  LayerRepoStatus,
  LinkedPRsResult,
  MCPInfo,
  MCPProbeResult,
  MCPServerSpec,
  MCPToolCallResult,
  MemoryEntry,
  MemoryEntryType,
  MemorySyncReport,
  PipelineArtifactsResponse,
  PipelineLiveSnapshot,
  PipelineDeployResponse,
  PipelineMergeResponse,
  PipelineReview,
  PipelineRun,
  PlannedFile,
  PolicyConfig,
  ProjectBlueprint,
  ProjectScript,
  ProjectTask,
  ProviderStatus,
  QualityReport,
  ReleasePlan,
  RepoAuditResult,
  RepoChatQuestionAnswer,
  RepoChatSession,
  RepoChatTerminalResult,
  RepoOptimizeResult,
  RepoStatus,
  RuleFile,
  RuleItem,
  SavedAPIRequest,
  SavedTemplate,
  ScheduledTask,
  ScriptRunResult,
  ServiceLogLine,
  ServiceRuntime,
  SimilarityReport,
  SSHExecResult,
  SSHGroup,
  SSHHost,
  SSHKey,
  SymbolRefactorPreview,
  SystemInfo,
  SystemMetrics,
  TaskAssistDraft,
  TaskExecutionPlan,
  TaskPriority,
  TaskStatus,
  UpdateApplyResult,
  UpdateCheckResult,
  UsageSummary,
  UserFavorite,
  UserRecent,
  WorkflowTemplate,
  Workspace,
  WorkspaceAuditReport,
  WorkspaceBundle,
  WorkspaceBundleImportResult,
  WorkspaceMemory,
  WorkspaceOptimizeReport,
  WorkspaceRuntimeState,
  WorkspaceServicesSnapshot,
  WorktreeCreateRequest,
  WorktreeDiffSummary,
  WorktreeInfo,
  WorktreeListResponse,
  WorktreeMergeResult,
} from './models';

@Injectable({ providedIn: 'root' })
export class ApiService {
  private readonly http = inject(HttpClient);

  getSystemInfo(): Promise<SystemInfo> {
    return firstValueFrom(this.http.get<SystemInfo>('/api/system/info'));
  }

  getDaemonStatus(): Promise<DaemonStatus> {
    return firstValueFrom(this.http.get<DaemonStatus>('/api/system/daemon'));
  }

  getDaemonLogs(tail = 200): Promise<DaemonLogsResponse> {
    const params = new URLSearchParams();
    if (tail > 0) params.set('tail', String(tail));
    const q = params.toString() ? `?${params.toString()}` : '';
    return firstValueFrom(this.http.get<DaemonLogsResponse>(`/api/system/daemon/logs${q}`));
  }

  enableAutostart(): Promise<{ status: DaemonStatus; path: string; message: string }> {
    return firstValueFrom(
      this.http.post<{ status: DaemonStatus; path: string; message: string }>('/api/system/autostart/enable', {}),
    );
  }

  disableAutostart(): Promise<{ status: DaemonStatus; message: string }> {
    return firstValueFrom(
      this.http.post<{ status: DaemonStatus; message: string }>('/api/system/autostart/disable', {}),
    );
  }

  browseDirectory(path = ''): Promise<FSBrowseResult> {
    const q = path ? `?path=${encodeURIComponent(path)}` : '';
    return firstValueFrom(this.http.get<FSBrowseResult>(`/api/fs/browse${q}`));
  }

  scanLocalRepos(): Promise<{ repos: DirEntry[]; solutionGroups?: DetectedSolutionGroup[] }> {
    return firstValueFrom(
      this.http.get<{ repos: DirEntry[]; solutionGroups?: DetectedSolutionGroup[] }>('/api/fs/scan-repos'),
    );
  }

  checkUpdate(): Promise<UpdateCheckResult> {
    return firstValueFrom(this.http.get<UpdateCheckResult>('/api/system/update'));
  }

  applyUpdate(): Promise<UpdateApplyResult> {
    return firstValueFrom(this.http.post<UpdateApplyResult>('/api/system/update/apply', {}));
  }

  getProviders(): Promise<{
    providers: ProviderStatus[];
    defaultProvider: string;
    customProvider: CustomProviderConfig;
  }> {
    return firstValueFrom(
      this.http.get<{
        providers: ProviderStatus[];
        defaultProvider: string;
        customProvider: CustomProviderConfig;
      }>('/api/providers'),
    );
  }

  discoverProviders(): Promise<{ providers: ProviderStatus[] }> {
    return firstValueFrom(this.http.post<{ providers: ProviderStatus[] }>('/api/providers/discover', {}));
  }

  setDefaultProvider(provider: string): Promise<{ defaultProvider: string }> {
    return firstValueFrom(this.http.put<{ defaultProvider: string }>('/api/providers/default', { provider }));
  }

  setCustomProvider(cfg: CustomProviderConfig): Promise<{ customProvider: CustomProviderConfig; providers: ProviderStatus[] }> {
    return firstValueFrom(
      this.http.put<{ customProvider: CustomProviderConfig; providers: ProviderStatus[] }>('/api/providers/custom', cfg),
    );
  }

  listWorkspaces(): Promise<{ workspaces: Workspace[] }> {
    return firstValueFrom(this.http.get<{ workspaces: Workspace[] }>('/api/workspaces'));
  }

  addWorkspace(payload: { name: string; path: string; group: string; defaultProvider?: string }): Promise<Workspace> {
    return firstValueFrom(this.http.post<Workspace>('/api/workspaces', payload));
  }

  deleteWorkspace(id: string): Promise<{ deleted: string }> {
    return firstValueFrom(this.http.delete<{ deleted: string }>(`/api/workspaces/${id}`));
  }

  setupHarness(id: string): Promise<HarnessResult> {
    return firstValueFrom(this.http.post<HarnessResult>(`/api/workspaces/${id}/harness`, {}));
  }

  migrateWorkspaceAgentDir(
    workspaceId: string,
    payload: { dryRun?: boolean; includeClaude?: boolean; removeEmptyLegacy?: boolean } = {},
  ): Promise<AgentMigrationResult> {
    return firstValueFrom(
      this.http.post<AgentMigrationResult>(`/api/workspaces/${workspaceId}/agent/migrate`, payload),
    );
  }

  readDoc(workspaceId: string, name: 'HANDOFF.md' | 'CONTRACTS.md' | 'AGENTS.md'): Promise<{ name: string; content: string }> {
    return firstValueFrom(this.http.get<{ name: string; content: string }>(`/api/workspaces/${workspaceId}/docs/${name}`));
  }

  writeDoc(workspaceId: string, name: 'HANDOFF.md' | 'CONTRACTS.md' | 'AGENTS.md', content: string): Promise<{ saved: boolean }> {
    return firstValueFrom(this.http.put<{ saved: boolean }>(`/api/workspaces/${workspaceId}/docs/${name}`, { content }));
  }

  listSubagents(workspaceId: string): Promise<{ agents: AgentFile[] }> {
    return firstValueFrom(this.http.get<{ agents: AgentFile[] }>(`/api/workspaces/${workspaceId}/agents`));
  }

  getSubagentCatalog(): Promise<{ templates: SubagentTemplate[]; categories: string[] }> {
    return firstValueFrom(
      this.http.get<{ templates: SubagentTemplate[]; categories: string[] }>('/api/subagents/catalog'),
    );
  }

  installSubagentTemplates(
    workspaceId: string,
    payload: { templateId?: string; templateIds?: string[]; overwrite?: boolean; layerId?: string },
  ): Promise<{ installed: SubagentSpec[]; count?: number }> {
    return firstValueFrom(
      this.http.post<{ installed: SubagentSpec[]; count?: number }>(
        `/api/workspaces/${workspaceId}/agents/install`,
        payload,
      ),
    );
  }

  saveSubagent(workspaceId: string, name: string, content: string): Promise<{ saved: boolean }> {
    return firstValueFrom(
      this.http.put<{ saved: boolean }>(`/api/workspaces/${workspaceId}/agents/${encodeURIComponent(name)}`, { content }),
    );
  }

  spawnSubagent(
    workspaceId: string,
    payload: SpawnSubagentRequest,
  ): Promise<{ run: SubagentRun; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ run: SubagentRun; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/subagents/spawn`,
        payload,
      ),
    );
  }

  listSubagentRuns(workspaceId: string): Promise<{ runs: SubagentRun[]; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.get<{ runs: SubagentRun[]; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/subagents/runs`,
      ),
    );
  }

  getSubagentRun(workspaceId: string, runId: string): Promise<{ run: SubagentRun }> {
    return firstValueFrom(
      this.http.get<{ run: SubagentRun }>(`/api/workspaces/${workspaceId}/subagents/runs/${runId}`),
    );
  }

  cancelSubagentRun(workspaceId: string, runId: string): Promise<{ run: SubagentRun; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ run: SubagentRun; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/subagents/runs/${runId}/cancel`,
        {},
      ),
    );
  }

  runJob(
    workspaceId: string,
    payload: {
      provider?: string;
      model?: string;
      effort?: string;
      mode: string;
      prompt: string;
      agentName?: string;
      subagent?: string;
      access?: string;
      timeoutSec?: number;
      context?: ContextOptions;
    },
  ): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>(`/api/workspaces/${workspaceId}/run`, payload),
    );
  }

  runPrompt(
    workspaceId: string,
    payload: {
      prompt: string;
      provider?: string;
      model?: string;
      effort?: string;
      mode?: string;
      agentName?: string;
      subagent?: string;
      access?: string;
      timeoutSec?: number;
      context?: ContextOptions;
    },
  ): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return this.runJob(workspaceId, {
      ...payload,
      mode: payload.mode ?? 'master',
    });
  }

  rerunJob(workspaceId: string, jobId: string): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/jobs/${encodeURIComponent(jobId)}/rerun`,
        {},
      ),
    );
  }

  stopWorkspace(workspaceId: string, clearQueue = false): Promise<{ stoppedActive: boolean; clearedQueue: number; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ stoppedActive: boolean; clearedQueue: number; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/stop`,
        { clearQueue },
      ),
    );
  }

  cancelQueuedJob(workspaceId: string, jobId: string): Promise<{ canceled: string; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.delete<{ canceled: string; runtime: WorkspaceRuntimeState }>(`/api/workspaces/${workspaceId}/queue/${jobId}`),
    );
  }

  getWorkspaceEvents(workspaceId: string, limit = 200): Promise<{ events: BusEvent[] }> {
    return firstValueFrom(this.http.get<{ events: BusEvent[] }>(`/api/workspaces/${workspaceId}/events?limit=${limit}`));
  }

  getGitStatus(workspaceId: string): Promise<RepoStatus> {
    return firstValueFrom(this.http.get<RepoStatus>(`/api/workspaces/${workspaceId}/git/status`));
  }

  getGitDiff(workspaceId: string, file = ''): Promise<{ diff: string; file: string }> {
    const q = file ? `?file=${encodeURIComponent(file)}` : '';
    return firstValueFrom(this.http.get<{ diff: string; file: string }>(`/api/workspaces/${workspaceId}/git/diff${q}`));
  }

  gitWipCommit(workspaceId: string, message = ''): Promise<GitActionResult> {
    return firstValueFrom(this.http.post<GitActionResult>(`/api/workspaces/${workspaceId}/git/wip`, { message }));
  }

  gitPull(workspaceId: string): Promise<GitActionResult> {
    return firstValueFrom(this.http.post<GitActionResult>(`/api/workspaces/${workspaceId}/git/pull`, {}));
  }

  gitPush(workspaceId: string): Promise<GitActionResult> {
    return firstValueFrom(this.http.post<GitActionResult>(`/api/workspaces/${workspaceId}/git/push`, {}));
  }

  getTelemetrySummary(): Promise<UsageSummary> {
    return firstValueFrom(this.http.get<UsageSummary>('/api/telemetry/summary'));
  }

  getSystemMetrics(): Promise<SystemMetrics> {
    return firstValueFrom(this.http.get<SystemMetrics>('/api/telemetry/metrics'));
  }

  updateBudget(provider: string, limit: BudgetLimitInput): Promise<BudgetStatus> {
    return firstValueFrom(this.http.put<BudgetStatus>(`/api/telemetry/budgets/${encodeURIComponent(provider)}`, limit));
  }

  getReleasePlan(workspaceId: string, layerId = ''): Promise<ReleasePlan> {
    const q = layerId ? `?layerId=${encodeURIComponent(layerId)}` : '';
    return firstValueFrom(this.http.get<ReleasePlan>(`/api/releases/${workspaceId}${q}`));
  }

  updateReleaseChecklist(
    workspaceId: string,
    checklist: ChecklistItem[],
    layerId = '',
  ): Promise<{ checklist: ChecklistItem[] }> {
    const body: { checklist: ChecklistItem[]; layerId?: string } = { checklist };
    if (layerId) body.layerId = layerId;
    return firstValueFrom(
      this.http.put<{ checklist: ChecklistItem[] }>(`/api/releases/${workspaceId}/checklist`, body),
    );
  }

  refineReleaseNotes(workspaceId: string, provider?: string, layerId = ''): Promise<{ job: Job }> {
    const body: { provider?: string; layerId?: string } = { provider };
    if (layerId) body.layerId = layerId;
    return firstValueFrom(this.http.post<{ job: Job }>(`/api/releases/${workspaceId}/refine`, body));
  }

  getK8sOverview(): Promise<K8sOverview> {
    return firstValueFrom(this.http.get<K8sOverview>('/api/k8s/overview'));
  }

  getK8sNamespaces(context: string): Promise<{ namespaces: string[] }> {
    return firstValueFrom(
      this.http.get<{ namespaces: string[] }>(`/api/k8s/namespaces?context=${encodeURIComponent(context)}`),
    );
  }

  getK8sPods(context: string, namespace: string): Promise<{ pods: K8sPodInfo[] }> {
    return firstValueFrom(
      this.http.get<{ pods: K8sPodInfo[] }>(
        `/api/k8s/pods?context=${encodeURIComponent(context)}&namespace=${encodeURIComponent(namespace)}`,
      ),
    );
  }

  listSSHHosts(): Promise<{ hosts: SSHHost[] }> {
    return firstValueFrom(this.http.get<{ hosts: SSHHost[] }>('/api/ssh/hosts'));
  }

  addSSHHost(payload: {
    name: string;
    host: string;
    port: number;
    user: string;
    keyId?: string;
    keyPath: string;
    groupIds?: string[];
    description?: string;
  }): Promise<SSHHost> {
    return firstValueFrom(this.http.post<SSHHost>('/api/ssh/hosts', payload));
  }

  updateSSHHost(
    hostId: string,
    payload: Partial<{
      name: string;
      host: string;
      port: number;
      user: string;
      keyId: string;
      keyPath: string;
      groupIds: string[];
      description: string;
    }>,
  ): Promise<SSHHost> {
    return firstValueFrom(this.http.put<SSHHost>(`/api/ssh/hosts/${encodeURIComponent(hostId)}`, payload));
  }

  deleteSSHHost(hostId: string): Promise<{ deleted: string }> {
    return firstValueFrom(this.http.delete<{ deleted: string }>(`/api/ssh/hosts/${hostId}`));
  }

  testSSHHost(hostId: string): Promise<SSHExecResult> {
    return firstValueFrom(this.http.post<SSHExecResult>(`/api/ssh/hosts/${encodeURIComponent(hostId)}/test`, {}));
  }

  execSSHHost(hostId: string, command: string): Promise<SSHExecResult> {
    return firstValueFrom(
      this.http.post<SSHExecResult>(`/api/ssh/hosts/${encodeURIComponent(hostId)}/exec`, { command }),
    );
  }

  listSSHKeys(): Promise<{ keys: SSHKey[] }> {
    return firstValueFrom(this.http.get<{ keys: SSHKey[] }>('/api/ssh/keys'));
  }

  discoverSSHKeys(): Promise<{ keys: DiscoveredSSHKey[] }> {
    return firstValueFrom(this.http.get<{ keys: DiscoveredSSHKey[] }>('/api/ssh/keys/discover'));
  }

  generateSSHKey(
    name: string,
    comment = '',
    passphrase = '',
    savePassphrase = false,
  ): Promise<SSHKey> {
    return firstValueFrom(
      this.http.post<SSHKey>('/api/ssh/keys/generate', {
        name,
        comment,
        passphrase: passphrase || undefined,
        savePassphrase: passphrase ? savePassphrase : false,
      }),
    );
  }

  importSSHKey(payload: {
    name: string;
    privateKey?: string;
    privateKeyPath?: string;
    passphrase?: string;
    savePassphrase?: boolean;
  }): Promise<SSHKey> {
    return firstValueFrom(this.http.post<SSHKey>('/api/ssh/keys/import', payload));
  }

  assignSSHKeyToHosts(
    keyId: string,
    hostIds: string[],
  ): Promise<{ keyId: string; updated: SSHHost[]; count: number }> {
    return firstValueFrom(
      this.http.post<{ keyId: string; updated: SSHHost[]; count: number }>(
        `/api/ssh/keys/${encodeURIComponent(keyId)}/assign`,
        { hostIds },
      ),
    );
  }

  unlockSSHKey(
    keyId: string,
    passphrase: string,
    remember = false,
  ): Promise<{ keyId: string; unlocked: boolean; hasSavedPassphrase?: boolean }> {
    return firstValueFrom(
      this.http.post<{ keyId: string; unlocked: boolean; hasSavedPassphrase?: boolean }>(
        `/api/ssh/keys/${encodeURIComponent(keyId)}/unlock`,
        { passphrase, remember },
      ),
    );
  }

  lockSSHKey(
    keyId: string,
    forgetPassphrase = false,
  ): Promise<{ keyId: string; unlocked: boolean; hasSavedPassphrase?: boolean }> {
    return firstValueFrom(
      this.http.post<{ keyId: string; unlocked: boolean; hasSavedPassphrase?: boolean }>(
        `/api/ssh/keys/${encodeURIComponent(keyId)}/lock`,
        { forgetPassphrase },
      ),
    );
  }

  deleteSSHKeyPassphrase(
    keyId: string,
  ): Promise<{ keyId: string; unlocked: boolean; hasSavedPassphrase: boolean }> {
    return firstValueFrom(
      this.http.delete<{ keyId: string; unlocked: boolean; hasSavedPassphrase: boolean }>(
        `/api/ssh/keys/${encodeURIComponent(keyId)}/passphrase`,
      ),
    );
  }

  deleteSSHKey(keyId: string): Promise<{ deleted: string }> {
    return firstValueFrom(this.http.delete<{ deleted: string }>(`/api/ssh/keys/${encodeURIComponent(keyId)}`));
  }

  listSSHGroups(): Promise<{ groups: SSHGroup[] }> {
    return firstValueFrom(this.http.get<{ groups: SSHGroup[] }>('/api/ssh/groups'));
  }

  saveSSHGroup(payload: {
    id?: string;
    name: string;
    description?: string;
    defaultKeyId?: string;
    hostIds: string[];
    accessMode: 'read-only' | 'read-write';
    allowedCommands?: string[];
    blockedCommands?: string[];
  }): Promise<SSHGroup> {
    if (payload.id) {
      return firstValueFrom(
        this.http.put<SSHGroup>(`/api/ssh/groups/${encodeURIComponent(payload.id)}`, payload),
      );
    }
    return firstValueFrom(this.http.post<SSHGroup>('/api/ssh/groups', payload));
  }

  deleteSSHGroup(groupId: string): Promise<{ deleted: string }> {
    return firstValueFrom(this.http.delete<{ deleted: string }>(`/api/ssh/groups/${encodeURIComponent(groupId)}`));
  }

  execSSHGroup(groupId: string, command: string, hostId = ''): Promise<{ results: SSHExecResult[] }> {
    return firstValueFrom(
      this.http.post<{ results: SSHExecResult[] }>(`/api/ssh/groups/${encodeURIComponent(groupId)}/exec`, {
        command,
        hostId,
      }),
    );
  }

  getLayers(workspaceId: string): Promise<{ layers: LayerConfig[] }> {
    return firstValueFrom(this.http.get<{ layers: LayerConfig[] }>(`/api/workspaces/${workspaceId}/layers`));
  }

  setLayers(workspaceId: string, layers: LayerConfig[]): Promise<{ layers: LayerConfig[] }> {
    return firstValueFrom(
      this.http.put<{ layers: LayerConfig[] }>(`/api/workspaces/${workspaceId}/layers`, { layers }),
    );
  }

  listPipelineRuns(workspaceId: string): Promise<{ runs: PipelineRun[] }> {
    return firstValueFrom(this.http.get<{ runs: PipelineRun[] }>(`/api/workspaces/${workspaceId}/pipeline/runs`));
  }

  prePlanPipeline(workspaceId: string, ticket: string): Promise<{ plan: OrchestratorPlan }> {
    return firstValueFrom(
      this.http.post<{ plan: OrchestratorPlan }>(`/api/workspaces/${workspaceId}/pipeline/preplan`, { ticket }),
    );
  }

  startPipeline(
    workspaceId: string,
    payload: {
      startLayer: string;
      ticket: string;
      autoRetry: boolean;
      useWorktrees?: boolean;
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
      maxCostUsd?: number;
      timeoutSec?: number;
    },
  ): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`/api/workspaces/${workspaceId}/pipeline/start`, payload),
    );
  }

  approvePipeline(
    workspaceId: string,
    runId: string,
    approved: boolean,
    reason = '',
    layerId = '',
  ): Promise<{ run: PipelineRun }> {
    const body: { approved: boolean; reason: string; layerId?: string } = {
      approved,
      reason,
    };
    if (layerId.trim()) {
      body.layerId = layerId.trim();
    }
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`/api/workspaces/${workspaceId}/pipeline/${runId}/approve`, body),
    );
  }

  respondPipeline(
    workspaceId: string,
    runId: string,
    layerId: string,
    answer: string,
  ): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`/api/workspaces/${workspaceId}/pipeline/${runId}/respond`, {
        layerId,
        answer,
      }),
    );
  }

  retryPipeline(
    workspaceId: string,
    runId: string,
    layerId = '',
    note = '',
    opts?: {
      layerOnly?: boolean;
      allFailed?: boolean;
      provider?: string;
      model?: string;
      effort?: string;
    },
  ): Promise<{ run: PipelineRun }> {
    const body: {
      layerId: string;
      note?: string;
      layerOnly?: boolean;
      allFailed?: boolean;
      provider?: string;
      model?: string;
      effort?: string;
    } = { layerId };
    if (note.trim()) {
      body.note = note.trim();
    }
    if (opts?.layerOnly !== undefined) body.layerOnly = opts.layerOnly;
    if (opts?.allFailed !== undefined) body.allFailed = opts.allFailed;
    if (opts?.provider?.trim()) body.provider = opts.provider.trim();
    if (opts?.model?.trim()) body.model = opts.model.trim();
    if (opts?.effort?.trim()) body.effort = opts.effort.trim();
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`/api/workspaces/${workspaceId}/pipeline/${runId}/retry`, body),
    );
  }

  retryPipelineHook(workspaceId: string, runId: string, layerId = ''): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`/api/workspaces/${workspaceId}/pipeline/${runId}/retry-hook`, {
        layerId,
      }),
    );
  }

  skipPipelineHook(workspaceId: string, runId: string, layerId = ''): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`/api/workspaces/${workspaceId}/pipeline/${runId}/skip-hook`, { layerId }),
    );
  }

  clonePipeline(
    workspaceId: string,
    runId: string,
    overrides?: {
      ticket?: string;
      startLayer?: string;
      autoRetry?: boolean;
      useWorktrees?: boolean;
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
      maxCostUsd?: number;
      timeoutSec?: number;
    },
  ): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(
        `/api/workspaces/${workspaceId}/pipeline/${runId}/clone`,
        overrides ?? {},
      ),
    );
  }

  deletePipelineRun(workspaceId: string, runId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(`/api/workspaces/${workspaceId}/pipeline/${runId}`),
    );
  }

  mergePipelineWorktrees(
    workspaceId: string,
    runId: string,
    strategy = 'merge',
    cleanupAfterMerge = false,
  ): Promise<PipelineMergeResponse> {
    return firstValueFrom(
      this.http.post<PipelineMergeResponse>(`/api/workspaces/${workspaceId}/pipeline/${runId}/merge`, {
        strategy,
        cleanupAfterMerge,
      }),
    );
  }

  getPipelineArtifacts(workspaceId: string, runId: string): Promise<PipelineArtifactsResponse> {
    return firstValueFrom(
      this.http.get<PipelineArtifactsResponse>(`/api/workspaces/${workspaceId}/pipeline/${runId}/artifacts`),
    );
  }

  getPipelineLive(workspaceId: string, runId: string): Promise<PipelineLiveSnapshot> {
    return firstValueFrom(
      this.http.get<PipelineLiveSnapshot>(`/api/workspaces/${workspaceId}/pipeline/${runId}/live`),
    );
  }

  abortPipeline(workspaceId: string, runId: string): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`/api/workspaces/${workspaceId}/pipeline/${runId}/abort`, {}),
    );
  }

  getPipelineReview(workspaceId: string, runId: string): Promise<PipelineReview> {
    return firstValueFrom(
      this.http.get<PipelineReview>(`/api/workspaces/${workspaceId}/pipeline/${runId}/review`),
    );
  }

  createLinkedPRs(
    workspaceId: string,
    runId: string,
    payload: {
      titlePrefix?: string;
      draft?: boolean;
      layerIds?: string[];
      dryRun?: boolean;
      autoMergeWhenGreen?: boolean;
    } = {},
  ): Promise<LinkedPRsResult> {
    return firstValueFrom(
      this.http.post<LinkedPRsResult>(`/api/workspaces/${workspaceId}/pipeline/${runId}/prs`, payload),
    );
  }

  deployPipelineRun(
    workspaceId: string,
    runId: string,
    opts: {
      layerIds?: string[];
      environment?: string;
      releaseTag?: string;
      dryRun?: boolean;
      skipWaitForMerge?: boolean;
      async?: boolean;
    } = {},
  ): Promise<PipelineDeployResponse> {
    return firstValueFrom(
      this.http.post<PipelineDeployResponse>(`/api/workspaces/${workspaceId}/pipeline/${runId}/deploy`, opts),
    );
  }

  cleanupPipelineWorktrees(workspaceId: string, runId: string): Promise<{ removed: number }> {
    return firstValueFrom(
      this.http.post<{ removed: number }>(`/api/workspaces/${workspaceId}/pipeline/${runId}/cleanup`, {}),
    );
  }

  getRulePresets(): Promise<{ presets: RuleItem[] }> {
    return firstValueFrom(this.http.get<{ presets: RuleItem[] }>('/api/rules/presets'));
  }

  getPolicies(workspaceId: string): Promise<{ policy: PolicyConfig; promptPreview: string }> {
    return firstValueFrom(
      this.http.get<{ policy: PolicyConfig; promptPreview: string }>(`/api/workspaces/${workspaceId}/policies`),
    );
  }

  setPolicies(workspaceId: string, policy: PolicyConfig): Promise<{ policy: PolicyConfig; promptPreview: string }> {
    return firstValueFrom(
      this.http.put<{ policy: PolicyConfig; promptPreview: string }>(`/api/workspaces/${workspaceId}/policies`, policy),
    );
  }

  listRuleFiles(workspaceId: string): Promise<{ rules: RuleFile[] }> {
    return firstValueFrom(this.http.get<{ rules: RuleFile[] }>(`/api/workspaces/${workspaceId}/rules`));
  }

  saveRuleFile(workspaceId: string, name: string, content: string): Promise<{ saved: boolean }> {
    return firstValueFrom(
      this.http.put<{ saved: boolean }>(`/api/workspaces/${workspaceId}/rules/${encodeURIComponent(name)}`, { content }),
    );
  }

  deleteRuleFile(workspaceId: string, name: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(`/api/workspaces/${workspaceId}/rules/${encodeURIComponent(name)}`),
    );
  }

  createSolution(payload: {
    name: string;
    group: string;
    defaultProvider: string;
    setupHarnessAll: boolean;
    installRecommendedSubagents?: boolean;
    layers: LayerConfig[];
  }): Promise<{ workspace: Workspace; installedSubagents?: number }> {
    return firstValueFrom(
      this.http.post<{ workspace: Workspace; installedSubagents?: number }>('/api/workspaces/solution', payload),
    );
  }

  getMultiGitStatus(workspaceId: string): Promise<{ repos: LayerRepoStatus[] }> {
    return firstValueFrom(
      this.http.get<{ repos: LayerRepoStatus[] }>(`/api/workspaces/${workspaceId}/multi-git`),
    );
  }

  setupLayerHarness(workspaceId: string, layerId: string): Promise<HarnessResult> {
    return firstValueFrom(
      this.http.post<HarnessResult>(`/api/workspaces/${workspaceId}/layers/${encodeURIComponent(layerId)}/harness`, {}),
    );
  }

  runLayerJob(
    workspaceId: string,
    layerId: string,
    payload: { provider?: string; model?: string; effort?: string; mode: string; prompt: string; context?: ContextOptions },
  ): Promise<{ job: Job; layer: LayerConfig; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; layer: LayerConfig; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/layers/${encodeURIComponent(layerId)}/run`,
        payload,
      ),
    );
  }

  setWorkspaceSSHGroups(workspaceId: string, sshGroups: string[]): Promise<{ sshGroups: string[] }> {
    return firstValueFrom(
      this.http.put<{ sshGroups: string[] }>(`/api/workspaces/${workspaceId}/ssh-groups`, { sshGroups }),
    );
  }

  getK8sPodLogs(context: string, namespace: string, pod: string, tail = 150): Promise<K8sPodLogs> {
    const q = new URLSearchParams({
      context,
      namespace,
      pod,
      tail: String(tail),
    });
    return firstValueFrom(this.http.get<K8sPodLogs>(`/api/k8s/logs?${q.toString()}`));
  }

  debugK8sPod(payload: {
    context: string;
    namespace: string;
    pod: string;
    workspaceId: string;
    layerId?: string;
    tail?: number;
  }): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>('/api/k8s/debug', payload),
    );
  }

  listGitHubIssues(workspaceId: string, limit = 20): Promise<{ issues: GitHubIssue[]; error?: string }> {
    return firstValueFrom(
      this.http.get<{ issues: GitHubIssue[]; error?: string }>(
        `/api/workspaces/${workspaceId}/github/issues?limit=${limit}`,
      ),
    );
  }

  listGitHubRuns(workspaceId: string, limit = 15): Promise<{ runs: GitHubRun[]; error?: string }> {
    return firstValueFrom(
      this.http.get<{ runs: GitHubRun[]; error?: string }>(
        `/api/workspaces/${workspaceId}/github/runs?limit=${limit}`,
      ),
    );
  }

  debugGitHubRun(
    workspaceId: string,
    runId: string,
    payload: { layerId?: string; usePipeline?: boolean } = {},
  ): Promise<{ job?: Job; run?: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ job?: Job; run?: PipelineRun }>(
        `/api/workspaces/${workspaceId}/github/runs/${encodeURIComponent(runId)}/debug`,
        payload,
      ),
    );
  }

  getWorkspaceMemory(workspaceId: string): Promise<WorkspaceMemory> {
    return firstValueFrom(this.http.get<WorkspaceMemory>(`/api/workspaces/${workspaceId}/memory`));
  }

  saveWorkspaceMemory(workspaceId: string, content: string): Promise<WorkspaceMemory> {
    return firstValueFrom(
      this.http.put<WorkspaceMemory>(`/api/workspaces/${workspaceId}/memory`, { content }),
    );
  }

  appendWorkspaceMemory(workspaceId: string, category: string, entry: string): Promise<WorkspaceMemory> {
    return firstValueFrom(
      this.http.post<WorkspaceMemory>(`/api/workspaces/${workspaceId}/memory/append`, { category, entry }),
    );
  }

  // --- v0.7.0: Durable Project Blueprints & Meta ---

  exportProjectBlueprint(workspaceId: string): Promise<ProjectBlueprint> {
    return firstValueFrom(this.http.get<ProjectBlueprint>(`/api/workspaces/${workspaceId}/export`));
  }

  importProjectBlueprint(blueprint: ProjectBlueprint): Promise<{ workspace: Workspace; importedMemories: number }> {
    return firstValueFrom(
      this.http.post<{ workspace: Workspace; importedMemories: number }>('/api/workspaces/import', blueprint),
    );
  }

  updateProjectMeta(
    workspaceId: string,
    payload: { description?: string; tags?: string[]; pinned?: boolean; archived?: boolean; group?: string },
  ): Promise<Workspace> {
    return firstValueFrom(this.http.patch<Workspace>(`/api/workspaces/${workspaceId}/meta`, payload));
  }

  // --- v0.7.0: Structured Long-Term Memory (LTM) ---

  listLTM(workspaceId: string, type = ''): Promise<{ entries: MemoryEntry[] }> {
    const q = type ? `?type=${encodeURIComponent(type)}` : '';
    return firstValueFrom(
      this.http.get<{ entries: MemoryEntry[] }>(`/api/workspaces/${workspaceId}/ltm${q}`),
    );
  }

  searchLTM(workspaceId: string, query: string, type = ''): Promise<{ entries: MemoryEntry[] }> {
    const params = new URLSearchParams({ q: query });
    if (type) params.set('type', type);
    return firstValueFrom(
      this.http.get<{ entries: MemoryEntry[] }>(`/api/workspaces/${workspaceId}/ltm/search?${params.toString()}`),
    );
  }

  createLTM(
    workspaceId: string,
    payload: { type: MemoryEntryType; title: string; content: string; tags?: string[]; pinned?: boolean; source?: string },
  ): Promise<MemoryEntry> {
    return firstValueFrom(this.http.post<MemoryEntry>(`/api/workspaces/${workspaceId}/ltm`, payload));
  }

  updateLTM(
    workspaceId: string,
    entryId: string,
    payload: Partial<{ type: MemoryEntryType; title: string; content: string; tags: string[]; pinned: boolean }>,
  ): Promise<MemoryEntry> {
    return firstValueFrom(
      this.http.put<MemoryEntry>(`/api/workspaces/${workspaceId}/ltm/${encodeURIComponent(entryId)}`, payload),
    );
  }

  deleteLTM(workspaceId: string, entryId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(`/api/workspaces/${workspaceId}/ltm/${encodeURIComponent(entryId)}`),
    );
  }

  extractLTM(workspaceId: string, runId = ''): Promise<{ created: MemoryEntry[]; count: number }> {
    return firstValueFrom(
      this.http.post<{ created: MemoryEntry[]; count: number }>(`/api/workspaces/${workspaceId}/ltm/extract`, { runId }),
    );
  }

  // --- v0.7.0: Persistent Project Kanban Task Board ---

  listTasks(workspaceId: string): Promise<{ tasks: ProjectTask[] }> {
    return firstValueFrom(this.http.get<{ tasks: ProjectTask[] }>(`/api/workspaces/${workspaceId}/tasks`));
  }

  createTask(
    workspaceId: string,
    payload: {
      title: string;
      description?: string;
      category?: string;
      source?: string;
      autoTriage?: boolean;
      priority?: TaskPriority;
      status?: TaskStatus;
      targetLayer?: string;
      tags?: string[];
      githubIssue?: number;
      goalId?: string;
      dependsOn?: string[];
      releaseTag?: string;
    },
  ): Promise<ProjectTask> {
    return firstValueFrom(this.http.post<ProjectTask>(`/api/workspaces/${workspaceId}/tasks`, payload));
  }

  updateTask(
    workspaceId: string,
    taskId: string,
    payload: Partial<{
      title: string;
      description: string;
      category: string;
      source: string;
      autoTriage: boolean;
      status: TaskStatus;
      priority: TaskPriority;
      targetLayer: string;
      tags: string[];
      branch: string;
      forgeIssueUrl: string;
      forgeProvider: string;
      pipelineRunId: string;
      prUrls: string[];
    }>,
  ): Promise<ProjectTask> {
    return firstValueFrom(
      this.http.put<ProjectTask>(`/api/workspaces/${workspaceId}/tasks/${encodeURIComponent(taskId)}`, payload),
    );
  }

  deleteTask(workspaceId: string, taskId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(`/api/workspaces/${workspaceId}/tasks/${encodeURIComponent(taskId)}`),
    );
  }

  launchTask(
    workspaceId: string,
    taskId: string,
    payload: { mode: 'pipeline' | 'agent'; layerId?: string; useWorktrees?: boolean },
  ): Promise<{ task: ProjectTask; run?: PipelineRun; job?: Job }> {
    return firstValueFrom(
      this.http.post<{ task: ProjectTask; run?: PipelineRun; job?: Job }>(
        `/api/workspaces/${workspaceId}/tasks/${encodeURIComponent(taskId)}/launch`,
        payload,
      ),
    );
  }

  assistTask(
    workspaceId: string,
    payload: { rawInput: string; category?: string },
  ): Promise<{ draft: TaskAssistDraft }> {
    return firstValueFrom(
      this.http.post<{ draft: TaskAssistDraft }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/tasks/assist`,
        payload,
      ),
    );
  }

  triageTask(
    workspaceId: string,
    taskId: string,
    payload?: { provider?: string; model?: string },
  ): Promise<{ task: ProjectTask }> {
    return firstValueFrom(
      this.http.post<{ task: ProjectTask }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/tasks/${encodeURIComponent(taskId)}/triage`,
        payload ?? {},
      ),
    );
  }

  fixTask(
    workspaceId: string,
    taskId: string,
    payload?: { useWorktrees?: boolean; autoMergeToDevelop?: boolean; enableVerifier?: boolean },
  ): Promise<{ task: ProjectTask; run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ task: ProjectTask; run: PipelineRun }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/tasks/${encodeURIComponent(taskId)}/fix`,
        payload ?? {},
      ),
    );
  }

  // --- v0.7.0: Cross-Repo Code Explorer & TODO Radar ---

  searchCode(workspaceId: string, query: string, layer = '', limit = 100): Promise<{ matches: CodeSearchMatch[] }> {
    const params = new URLSearchParams({ q: query, limit: String(limit) });
    if (layer) params.set('layer', layer);
    return firstValueFrom(
      this.http.get<{ matches: CodeSearchMatch[] }>(`/api/workspaces/${workspaceId}/code/search?${params.toString()}`),
    );
  }

  previewCodeFile(workspaceId: string, file: string, layer = ''): Promise<CodeFilePreview> {
    const params = new URLSearchParams({ path: file });
    if (layer) params.set('layer', layer);
    return firstValueFrom(
      this.http.get<CodeFilePreview>(`/api/workspaces/${workspaceId}/code/file?${params.toString()}`),
    );
  }

  scanCodeTodos(workspaceId: string, layer = ''): Promise<{ todos: CodeTodoItem[] }> {
    const q = layer ? `?layer=${encodeURIComponent(layer)}` : '';
    return firstValueFrom(
      this.http.get<{ todos: CodeTodoItem[] }>(`/api/workspaces/${workspaceId}/code/todos${q}`),
    );
  }

  // --- v0.8.0: Code Knowledge Graph (Graphify-inspired) & Optimal Repo Setup ---

  getCodeGraph(workspaceId: string, layer = ''): Promise<CodeGraphSummary> {
    const q = layer ? `?layer=${encodeURIComponent(layer)}` : '';
    return firstValueFrom(
      this.http.get<CodeGraphSummary>(`/api/workspaces/${workspaceId}/graph${q}`),
    );
  }

  buildCodeGraph(workspaceId: string, layer = ''): Promise<CodeGraphSummary> {
    return firstValueFrom(
      this.http.post<CodeGraphSummary>(`/api/workspaces/${workspaceId}/graph/build`, { layer }),
    );
  }

  queryCodeGraph(workspaceId: string, query: string, layer = ''): Promise<GraphQueryResult> {
    const params = new URLSearchParams({ q: query });
    if (layer) params.set('layer', layer);
    return firstValueFrom(
      this.http.get<GraphQueryResult>(`/api/workspaces/${workspaceId}/graph/query?${params.toString()}`),
    );
  }

  traceCodeGraphPath(workspaceId: string, from: string, to: string, layer = ''): Promise<GraphPathResult> {
    const params = new URLSearchParams({ from, to });
    if (layer) params.set('layer', layer);
    return firstValueFrom(
      this.http.get<GraphPathResult>(`/api/workspaces/${workspaceId}/graph/path?${params.toString()}`),
    );
  }

  explainCodeGraphNode(workspaceId: string, nodeId: string, layer = ''): Promise<GraphNodeExplain> {
    const params = new URLSearchParams({ node: nodeId });
    if (layer) params.set('layer', layer);
    return firstValueFrom(
      this.http.get<GraphNodeExplain>(`/api/workspaces/${workspaceId}/graph/explain?${params.toString()}`),
    );
  }

  auditRepoReadiness(workspaceId: string, layer = ''): Promise<RepoAuditResult> {
    const q = layer ? `?layer=${encodeURIComponent(layer)}` : '';
    return firstValueFrom(
      this.http.get<RepoAuditResult>(`/api/workspaces/${workspaceId}/repo/audit${q}`),
    );
  }

  optimizeRepo(
    workspaceId: string,
    payload: { layer?: string; installGitHook?: boolean; rebuildGraph?: boolean } = {},
  ): Promise<RepoOptimizeResult> {
    return firstValueFrom(
      this.http.post<RepoOptimizeResult>(`/api/workspaces/${workspaceId}/repo/optimize`, payload),
    );
  }

  // --- v0.8.0: Context-Guard & Handoff / Handout System ---

  getContextPressure(workspaceId: string, model = ''): Promise<ContextPressure> {
    const q = model ? `?model=${encodeURIComponent(model)}` : '';
    return firstValueFrom(
      this.http.get<ContextPressure>(`/api/workspaces/${workspaceId}/context/pressure${q}`),
    );
  }

  listHandoffs(workspaceId: string): Promise<{ handoffs: HandoffRecord[] }> {
    return firstValueFrom(
      this.http.get<{ handoffs: HandoffRecord[] }>(`/api/workspaces/${workspaceId}/handoffs`),
    );
  }

  createHandoff(
    workspaceId: string,
    payload: {
      layerId?: string;
      title?: string;
      summary?: string;
      nextSteps?: string[];
      trigger?: 'manual' | 'context_threshold' | 'pipeline_checkpoint';
    } = {},
  ): Promise<{ handoff: HandoffRecord }> {
    return firstValueFrom(
      this.http.post<{ handoff: HandoffRecord }>(`/api/workspaces/${workspaceId}/handoffs`, payload),
    );
  }

  deleteHandoff(workspaceId: string, handoffId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(`/api/workspaces/${workspaceId}/handoffs/${encodeURIComponent(handoffId)}`),
    );
  }

  resumeFromHandoff(
    workspaceId: string,
    handoffId: string,
    payload: { provider?: string; model?: string; effort?: string; layerId?: string; extraPrompt?: string } = {},
  ): Promise<{ job: Job; handoff: HandoffRecord; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; handoff: HandoffRecord; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/handoffs/${encodeURIComponent(handoffId)}/resume`,
        payload,
      ),
    );
  }

  // --- v0.9.0: Daily Usability — Context Preview, Multi-Repo Optimize & Workflow Playbooks ---

  previewContext(
    workspaceId: string,
    payload: { prompt: string; mode?: string; layerId?: string; context?: ContextOptions },
  ): Promise<ContextBreakdown> {
    return firstValueFrom(
      this.http.post<ContextBreakdown>(`/api/workspaces/${workspaceId}/context/preview`, payload),
    );
  }

  auditWorkspaceAll(workspaceId: string): Promise<WorkspaceAuditReport> {
    return firstValueFrom(
      this.http.get<WorkspaceAuditReport>(`/api/workspaces/${workspaceId}/repo/audit-all`),
    );
  }

  optimizeWorkspaceAll(
    workspaceId: string,
    payload: { installGitHook?: boolean; rebuildGraph?: boolean } = {},
  ): Promise<WorkspaceOptimizeReport> {
    return firstValueFrom(
      this.http.post<WorkspaceOptimizeReport>(`/api/workspaces/${workspaceId}/repo/optimize-all`, payload),
    );
  }

  getWorkflowTemplates(): Promise<{ templates: WorkflowTemplate[] }> {
    return firstValueFrom(
      this.http.get<{ templates: WorkflowTemplate[] }>('/api/workflows/templates'),
    );
  }

  // --- v0.10.0: Cross-Repo Quality Gate, Native MCP Info & Persistent Job History ---

  getLatestQuality(workspaceId: string): Promise<{ report: QualityReport | null }> {
    return firstValueFrom(
      this.http.get<{ report: QualityReport | null }>(`/api/workspaces/${workspaceId}/quality/latest`),
    );
  }

  runQualityChecks(
    workspaceId: string,
    payload: { layerId?: string } = {},
  ): Promise<{ report: QualityReport }> {
    return firstValueFrom(
      this.http.post<{ report: QualityReport }>(`/api/workspaces/${workspaceId}/quality/run`, payload),
    );
  }

  autofixQualityCheck(
    workspaceId: string,
    payload: { checkId?: string; layerId?: string; provider?: string; model?: string; effort?: string },
  ): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/quality/autofix`,
        payload,
      ),
    );
  }

  getMCPInfo(workspaceId = ''): Promise<MCPInfo> {
    const q = workspaceId ? `?workspaceId=${encodeURIComponent(workspaceId)}` : '';
    return firstValueFrom(this.http.get<MCPInfo>(`/api/mcp/info${q}`));
  }

  getJobHistory(workspaceId: string, limit = 30): Promise<{ jobs: Job[] }> {
    return firstValueFrom(
      this.http.get<{ jobs: Job[] }>(`/api/workspaces/${workspaceId}/jobs/history?limit=${limit}`),
    );
  }

  // --- v0.11.0: Scheduled Automations, Pre-Commit Diff Reviewer & Project Scripts ---

  listAutomations(workspaceId: string): Promise<{ schedules: ScheduledTask[] }> {
    return firstValueFrom(
      this.http.get<{ schedules: ScheduledTask[] }>(`/api/workspaces/${workspaceId}/automations`),
    );
  }

  createAutomation(
    workspaceId: string,
    payload: {
      name: string;
      kind: AutomationKind;
      intervalMinutes: number;
      cronExpr?: string;
      timeoutMinutes?: number;
      enabled?: boolean;
      layerId?: string;
      prompt?: string;
      scriptId?: string;
      subagent?: string;
      provider?: string;
      model?: string;
      effort?: string;
    },
  ): Promise<{ schedule: ScheduledTask }> {
    return firstValueFrom(
      this.http.post<{ schedule: ScheduledTask }>(`/api/workspaces/${workspaceId}/automations`, payload),
    );
  }

  updateAutomation(
    workspaceId: string,
    scheduleId: string,
    payload: Partial<{
      name: string;
      intervalMinutes: number;
      cronExpr: string;
      timeoutMinutes: number;
      enabled: boolean;
      layerId: string;
      prompt: string;
      scriptId: string;
      subagent: string;
      provider: string;
      model: string;
      effort: string;
    }>,
  ): Promise<{ schedule: ScheduledTask }> {
    return firstValueFrom(
      this.http.put<{ schedule: ScheduledTask }>(
        `/api/workspaces/${workspaceId}/automations/${encodeURIComponent(scheduleId)}`,
        payload,
      ),
    );
  }

  deleteAutomation(workspaceId: string, scheduleId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(
        `/api/workspaces/${workspaceId}/automations/${encodeURIComponent(scheduleId)}`,
      ),
    );
  }

  runAutomationNow(workspaceId: string, scheduleId: string): Promise<{ schedule: ScheduledTask }> {
    return firstValueFrom(
      this.http.post<{ schedule: ScheduledTask }>(
        `/api/workspaces/${workspaceId}/automations/${encodeURIComponent(scheduleId)}/run`,
        {},
      ),
    );
  }

  scanDiffReview(workspaceId: string, layerId = ''): Promise<DiffReviewReport> {
    const q = layerId ? `?layer=${encodeURIComponent(layerId)}` : '';
    return firstValueFrom(
      this.http.get<DiffReviewReport>(`/api/workspaces/${workspaceId}/review/diff${q}`),
    );
  }

  launchAIDiffReview(
    workspaceId: string,
    payload: { layerId?: string; provider?: string; model?: string; effort?: string } = {},
  ): Promise<{ job: Job; report: DiffReviewReport; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; report: DiffReviewReport; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/review/ai`,
        payload,
      ),
    );
  }

  listProjectScripts(workspaceId: string): Promise<{ scripts: ProjectScript[] }> {
    return firstValueFrom(
      this.http.get<{ scripts: ProjectScript[] }>(`/api/workspaces/${workspaceId}/scripts`),
    );
  }

  runProjectScript(
    workspaceId: string,
    payload: { scriptId: string },
  ): Promise<ScriptRunResult> {
    return firstValueFrom(
      this.http.post<ScriptRunResult>(`/api/workspaces/${workspaceId}/scripts/run`, payload),
    );
  }

  // --- Built-in CDP Browser Automation, DevTools & Browser QA Test-Agents ---

  getBrowserStatus(): Promise<BrowserStatusInfo> {
    return firstValueFrom(this.http.get<BrowserStatusInfo>('/api/browser/status'));
  }

  browserNavigate(payload: { url: string; viewportWidth?: number; viewportHeight?: number }): Promise<BrowserNavigateResult> {
    return firstValueFrom(this.http.post<BrowserNavigateResult>('/api/browser/navigate', payload));
  }

  browserScreenshot(fullPage = false): Promise<{ dataUrl: string; savedPath?: string }> {
    return firstValueFrom(
      this.http.post<{ dataUrl: string; savedPath?: string }>('/api/browser/screenshot', { fullPage }),
    );
  }

  browserDOM(maxChars = 4000): Promise<BrowserDOMSnapshot> {
    return firstValueFrom(this.http.get<BrowserDOMSnapshot>(`/api/browser/dom?maxChars=${maxChars}`));
  }

  browserClick(selector: string): Promise<{ clicked: string; screenshot?: string }> {
    return firstValueFrom(
      this.http.post<{ clicked: string; screenshot?: string }>('/api/browser/click', { selector }),
    );
  }

  browserType(selector: string, text: string, clear = true): Promise<{ typed: boolean; screenshot?: string }> {
    return firstValueFrom(
      this.http.post<{ typed: boolean; screenshot?: string }>('/api/browser/type', { selector, text, clear }),
    );
  }

  browserEval(expression: string): Promise<{ result: unknown }> {
    return firstValueFrom(this.http.post<{ result: unknown }>('/api/browser/eval', { expression }));
  }

  browserLogs(): Promise<{ console: BrowserConsoleEntry[]; networkErrors: BrowserNetworkError[] }> {
    return firstValueFrom(
      this.http.get<{ console: BrowserConsoleEntry[]; networkErrors: BrowserNetworkError[] }>('/api/browser/logs'),
    );
  }

  browserClose(): Promise<{ closed: boolean }> {
    return firstValueFrom(this.http.post<{ closed: boolean }>('/api/browser/close', {}));
  }

  getBrowserPresets(baseUrl = 'http://127.0.0.1:4200'): Promise<{ scenarios: BrowserTestScenario[] }> {
    return firstValueFrom(
      this.http.get<{ scenarios: BrowserTestScenario[] }>(
        `/api/browser/presets?baseUrl=${encodeURIComponent(baseUrl)}`,
      ),
    );
  }

  listBrowserTests(workspaceId: string, limit = 20): Promise<{ runs: BrowserTestRunResult[] }> {
    return firstValueFrom(
      this.http.get<{ runs: BrowserTestRunResult[] }>(
        `/api/workspaces/${workspaceId}/browser/tests?limit=${limit}`,
      ),
    );
  }

  runBrowserTest(workspaceId: string, scenario: BrowserTestScenario): Promise<{ run: BrowserTestRunResult }> {
    return firstValueFrom(
      this.http.post<{ run: BrowserTestRunResult }>(
        `/api/workspaces/${workspaceId}/browser/test`,
        scenario,
      ),
    );
  }

  launchBrowserTestAgent(
    workspaceId: string,
    payload: {
      url: string;
      focus?: string;
      layerId?: string;
      provider?: string;
      model?: string;
      effort?: string;
      runSmokeFirst?: boolean;
    },
  ): Promise<{ job: Job; smokeRun?: BrowserTestRunResult; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; smokeRun?: BrowserTestRunResult; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/browser/qa-agent`,
        payload,
      ),
    );
  }

  // --- v1.1.0: Autonomous AI Environment Architect & Smart MCP Provisioner ---

  getEnvArchCatalog(): Promise<EnvArchCatalog> {
    return firstValueFrom(this.http.get<EnvArchCatalog>('/api/envarch/catalog'));
  }

  analyzeEnvArch(
    workspaceId: string,
    payload: { projectHint?: string; selectedStacks?: string[]; devServerUrl?: string } = {},
  ): Promise<EnvArchAnalyzeResult> {
    return firstValueFrom(
      this.http.post<EnvArchAnalyzeResult>(`/api/workspaces/${workspaceId}/envarch/analyze`, payload),
    );
  }

  applyEnvArch(workspaceId: string, payload: EnvArchApplyRequest): Promise<EnvArchApplyResult> {
    return firstValueFrom(
      this.http.post<EnvArchApplyResult>(`/api/workspaces/${workspaceId}/envarch/apply`, payload),
    );
  }

  launchAIEnvSetup(
    workspaceId: string,
    payload: EnvArchApplyRequest & { goal?: string; provider?: string; model?: string; effort?: string },
  ): Promise<{ apply: EnvArchApplyResult; job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ apply: EnvArchApplyResult; job: Job; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/envarch/ai-setup`,
        payload,
      ),
    );
  }

  previewEnvArchMCP(
    workspaceId: string,
    payload: {
      selectedMcpIds?: string[];
      customMcps?: MCPServerSpec[];
      targetClients?: string[];
      selectedStacks?: string[];
      projectHint?: string;
    },
  ): Promise<{ files: PlannedFile[]; mcps: MCPServerSpec[] }> {
    return firstValueFrom(
      this.http.post<{ files: PlannedFile[]; mcps: MCPServerSpec[] }>(
        `/api/workspaces/${workspaceId}/envarch/mcp-preview`,
        payload,
      ),
    );
  }

  // --- v1.2.0: Closed-Loop DevStack, Docker Quick-Ops, Worktrees, EnvVault & Live MCP Prober ---

  listServices(workspaceId: string): Promise<WorkspaceServicesSnapshot> {
    return firstValueFrom(
      this.http.get<WorkspaceServicesSnapshot>(`/api/workspaces/${workspaceId}/services`),
    );
  }

  createService(workspaceId: string, payload: CreateServiceRequest): Promise<{ service: ServiceRuntime }> {
    return firstValueFrom(
      this.http.post<{ service: ServiceRuntime }>(`/api/workspaces/${workspaceId}/services`, payload),
    );
  }

  deleteService(workspaceId: string, serviceId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(
        `/api/workspaces/${workspaceId}/services/${encodeURIComponent(serviceId)}`,
      ),
    );
  }

  controlService(
    workspaceId: string,
    serviceId: string,
    action: 'start' | 'stop' | 'restart',
  ): Promise<{ service: ServiceRuntime }> {
    return firstValueFrom(
      this.http.post<{ service: ServiceRuntime }>(
        `/api/workspaces/${workspaceId}/services/${encodeURIComponent(serviceId)}/${action}`,
        {},
      ),
    );
  }

  controlAllServices(
    workspaceId: string,
    action: 'start-all' | 'stop-all',
  ): Promise<WorkspaceServicesSnapshot> {
    return firstValueFrom(
      this.http.post<WorkspaceServicesSnapshot>(`/api/workspaces/${workspaceId}/services/${action}`, {}),
    );
  }

  getServiceLogs(
    workspaceId: string,
    serviceId: string,
    limit = 200,
  ): Promise<{ serviceId: string; lines: ServiceLogLine[] }> {
    return firstValueFrom(
      this.http.get<{ serviceId: string; lines: ServiceLogLine[] }>(
        `/api/workspaces/${workspaceId}/services/${encodeURIComponent(serviceId)}/logs?limit=${limit}`,
      ),
    );
  }

  debugServiceWithAI(
    workspaceId: string,
    serviceId: string,
    payload: { provider?: string; model?: string; effort?: string; focus?: string; note?: string } = {},
  ): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    const resolvedFocus = (payload.focus ?? payload.note ?? '').trim() || undefined;
    const resolvedNote = (payload.note ?? payload.focus ?? '').trim() || undefined;
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/services/${encodeURIComponent(serviceId)}/ai-debug`,
        {
          provider: payload.provider,
          model: payload.model,
          effort: payload.effort,
          focus: resolvedFocus,
          note: resolvedNote,
        },
      ),
    );
  }

  getDockerOverview(workspaceId: string): Promise<DockerOverview> {
    return firstValueFrom(
      this.http.get<DockerOverview>(`/api/workspaces/${workspaceId}/docker/overview`),
    );
  }

  controlDockerContainer(
    workspaceId: string,
    containerId: string,
    action: 'start' | 'stop' | 'restart',
  ): Promise<DockerActionResult> {
    return firstValueFrom(
      this.http.post<DockerActionResult>(
        `/api/workspaces/${workspaceId}/docker/containers/${encodeURIComponent(containerId)}/${action}`,
        {},
      ),
    );
  }

  getDockerContainerLogs(
    workspaceId: string,
    containerId: string,
    tail = 120,
  ): Promise<{ containerId: string; logs: string }> {
    return firstValueFrom(
      this.http.get<{ containerId: string; logs: string }>(
        `/api/workspaces/${workspaceId}/docker/containers/${encodeURIComponent(containerId)}/logs?tail=${tail}`,
      ),
    );
  }

  controlComposeStack(
    workspaceId: string,
    payload: { filePath: string; action: 'up' | 'down' | 'restart' | 'ps' },
  ): Promise<DockerActionResult> {
    return firstValueFrom(
      this.http.post<DockerActionResult>(`/api/workspaces/${workspaceId}/docker/compose`, payload),
    );
  }

  scanEnvVault(workspaceId: string): Promise<EnvVaultReport> {
    return firstValueFrom(
      this.http.get<EnvVaultReport>(`/api/workspaces/${workspaceId}/env/report`),
    );
  }

  syncEnvVault(
    workspaceId: string,
    payload: { targetFile?: string; keys?: string[]; ensureGitIgnore?: boolean } = {},
  ): Promise<EnvVaultSyncResult> {
    return firstValueFrom(
      this.http.post<EnvVaultSyncResult>(`/api/workspaces/${workspaceId}/env/sync`, payload),
    );
  }

  setEnvVaultVariable(
    workspaceId: string,
    payload: { targetFile?: string; key: string; value: string },
  ): Promise<{ saved: boolean; key: string; targetFile: string }> {
    return firstValueFrom(
      this.http.post<{ saved: boolean; key: string; targetFile: string }>(
        `/api/workspaces/${workspaceId}/env/set`,
        payload,
      ),
    );
  }

  listWorktrees(workspaceId: string, layerId = ''): Promise<WorktreeListResponse> {
    const q = layerId ? `?layerId=${encodeURIComponent(layerId)}` : '';
    return firstValueFrom(
      this.http.get<WorktreeListResponse>(`/api/workspaces/${workspaceId}/worktrees${q}`),
    );
  }

  createWorktree(
    workspaceId: string,
    payload: WorktreeCreateRequest,
  ): Promise<{ worktree: WorktreeInfo }> {
    return firstValueFrom(
      this.http.post<{ worktree: WorktreeInfo }>(`/api/workspaces/${workspaceId}/worktrees`, payload),
    );
  }

  getWorktreeDiff(workspaceId: string, wtPath: string, layerId = ''): Promise<WorktreeDiffSummary> {
    const params = new URLSearchParams({ path: wtPath });
    if (layerId) params.set('layerId', layerId);
    return firstValueFrom(
      this.http.get<WorktreeDiffSummary>(
        `/api/workspaces/${workspaceId}/worktrees/diff?${params.toString()}`,
      ),
    );
  }

  removeWorktree(
    workspaceId: string,
    payload: { path: string; force?: boolean; layerId?: string },
  ): Promise<{ removed: string }> {
    return firstValueFrom(
      this.http.post<{ removed: string }>(`/api/workspaces/${workspaceId}/worktrees/remove`, payload),
    );
  }

  pruneWorktrees(workspaceId: string, layerId = ''): Promise<{ output: string }> {
    return firstValueFrom(
      this.http.post<{ output: string }>(`/api/workspaces/${workspaceId}/worktrees/prune`, { layerId }),
    );
  }

  mergeWorktree(
    workspaceId: string,
    payload: { branch: string; layerId?: string },
  ): Promise<WorktreeMergeResult> {
    return firstValueFrom(
      this.http.post<WorktreeMergeResult>(`/api/workspaces/${workspaceId}/worktrees/merge`, payload),
    );
  }

  launchWorktreeAgent(
    workspaceId: string,
    payload: {
      worktreePath: string;
      branch: string;
      prompt: string;
      provider?: string;
      model?: string;
      effort?: string;
      layerId?: string;
    },
  ): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/worktrees/launch-agent`,
        payload,
      ),
    );
  }

  probeMCPServers(
    workspaceId: string,
    payload: { serverIds?: string[] } = {},
  ): Promise<{ results: MCPProbeResult[] }> {
    return firstValueFrom(
      this.http.post<{ results: MCPProbeResult[] }>(
        `/api/workspaces/${workspaceId}/mcp/probe`,
        payload,
      ),
    );
  }

  callMCPTool(
    workspaceId: string,
    payload: { tool: string; args?: Record<string, unknown> },
  ): Promise<MCPToolCallResult> {
    return firstValueFrom(
      this.http.post<MCPToolCallResult>(`/api/workspaces/${workspaceId}/mcp/call`, payload),
    );
  }

  // --- v1.3.0: API Studio, Browser A11y/Perf Audits & Team Blueprints ---

  getAPIStudioState(workspaceId: string): Promise<APIStudioState> {
    return firstValueFrom(
      this.http.get<APIStudioState>(`/api/workspaces/${workspaceId}/api-studio/state`),
    );
  }

  executeAPIRequest(workspaceId: string, payload: APIExecuteRequest): Promise<APIExecuteResponse> {
    return firstValueFrom(
      this.http.post<APIExecuteResponse>(`/api/workspaces/${workspaceId}/api-studio/execute`, payload),
    );
  }

  saveAPIRequest(workspaceId: string, payload: Partial<SavedAPIRequest>): Promise<{ request: SavedAPIRequest }> {
    return firstValueFrom(
      this.http.post<{ request: SavedAPIRequest }>(`/api/workspaces/${workspaceId}/api-studio/saved`, payload),
    );
  }

  deleteSavedAPIRequest(workspaceId: string, requestId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(
        `/api/workspaces/${workspaceId}/api-studio/saved/${encodeURIComponent(requestId)}`,
      ),
    );
  }

  debugAPIResponseWithAI(
    workspaceId: string,
    payload: {
      method: string;
      url: string;
      statusCode: number;
      responseBody?: string;
      routeFile?: string;
      routeLine?: number;
      focus?: string;
    },
  ): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/api-studio/ai-debug`,
        payload,
      ),
    );
  }

  runBrowserAudit(url = ''): Promise<BrowserPageAuditReport> {
    return firstValueFrom(
      this.http.post<BrowserPageAuditReport>('/api/browser/audit', { url }),
    );
  }

  fixBrowserAuditWithAI(
    workspaceId: string,
    payload: { report: BrowserPageAuditReport; focus?: string; provider?: string; model?: string },
  ): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/browser/audit-fix`,
        payload,
      ),
    );
  }

  exportWorkspaceSnapshot(workspaceId: string): Promise<WorkspaceBundle> {
    return firstValueFrom(
      this.http.get<WorkspaceBundle>(`/api/workspaces/${workspaceId}/snapshot/export`),
    );
  }

  importWorkspaceSnapshot(
    workspaceId: string,
    payload: {
      bundle: WorkspaceBundle;
      importPolicy: boolean;
      importMemory: boolean;
      importServices: boolean;
      importApiRequests: boolean;
      dryRun?: boolean;
    },
  ): Promise<WorkspaceBundleImportResult> {
    return firstValueFrom(
      this.http.post<WorkspaceBundleImportResult>(
        `/api/workspaces/${workspaceId}/snapshot/import`,
        payload,
      ),
    );
  }

  // --- v1.4.0: Next-Gen Code Knowledge Graph Engine v2 ---

  getGraphAnalytics(workspaceId: string, layer = ''): Promise<GraphAnalytics> {
    const q = layer ? `?layer=${encodeURIComponent(layer)}` : '';
    return firstValueFrom(
      this.http.get<GraphAnalytics>(`/api/workspaces/${workspaceId}/graph/analytics${q}`),
    );
  }

  analyzeGraphImpact(
    workspaceId: string,
    payload: { targets?: string[]; useGitDiff?: boolean; maxHops?: number; layer?: string },
  ): Promise<GraphImpactReport> {
    return firstValueFrom(
      this.http.post<GraphImpactReport>(`/api/workspaces/${workspaceId}/graph/impact`, payload),
    );
  }

  packGraphContext(
    workspaceId: string,
    payload: GraphContextPackRequest,
  ): Promise<GraphContextPackResult> {
    return firstValueFrom(
      this.http.post<GraphContextPackResult>(
        `/api/workspaces/${workspaceId}/graph/context-pack`,
        payload,
      ),
    );
  }

  lookupGraphSymbol(
    workspaceId: string,
    symbol: string,
    layer = '',
  ): Promise<GraphSymbolLookupResult> {
    const params = new URLSearchParams({ q: symbol });
    if (layer) params.set('layer', layer);
    return firstValueFrom(
      this.http.get<GraphSymbolLookupResult>(
        `/api/workspaces/${workspaceId}/graph/symbol?${params.toString()}`,
      ),
    );
  }

  getGraphFederated(workspaceId: string): Promise<FederatedGraphSummary> {
    return firstValueFrom(
      this.http.get<FederatedGraphSummary>(`/api/workspaces/${workspaceId}/graph/federated`),
    );
  }

  getGraphWatcherStatus(): Promise<GraphWatcherStatus> {
    return firstValueFrom(this.http.get<GraphWatcherStatus>('/api/graph/watcher/status'));
  }

  toggleGraphWatcher(enabled: boolean): Promise<GraphWatcherStatus> {
    return firstValueFrom(
      this.http.post<GraphWatcherStatus>('/api/graph/watcher/toggle', { enabled }),
    );
  }

  triggerGraphWatcherSync(workspaceId: string): Promise<{ status: GraphWatcherStatus; graph: CodeGraphSummary }> {
    return firstValueFrom(
      this.http.post<{ status: GraphWatcherStatus; graph: CodeGraphSummary }>(
        `/api/workspaces/${workspaceId}/graph/watcher/sync`,
        {},
      ),
    );
  }

  refactorGraphFindingsWithAI(
    workspaceId: string,
    payload: { focus?: string; layer?: string; provider?: string; model?: string } = {},
  ): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${workspaceId}/graph/ai-refactor`,
        payload,
      ),
    );
  }

  // --- v1.5.0: Graph Engine v3 — Communities, Arch Guardrails, History, Subgraph & Export ---

  getGraphCommunities(workspaceId: string, layer = ''): Promise<GraphCommunityReport> {
    const q = layer ? `?layer=${encodeURIComponent(layer)}` : '';
    return firstValueFrom(
      this.http.get<GraphCommunityReport>(`/api/workspaces/${workspaceId}/graph/communities${q}`),
    );
  }

  getGraphArchGuard(workspaceId: string, layer = ''): Promise<ArchGuardReport> {
    const q = layer ? `?layer=${encodeURIComponent(layer)}` : '';
    return firstValueFrom(
      this.http.get<ArchGuardReport>(`/api/workspaces/${workspaceId}/graph/arch-guard${q}`),
    );
  }

  saveGraphArchRules(
    workspaceId: string,
    payload: { rules: ArchRule[]; layer?: string },
  ): Promise<ArchGuardReport> {
    return firstValueFrom(
      this.http.put<ArchGuardReport>(`/api/workspaces/${workspaceId}/graph/arch-guard/rules`, payload),
    );
  }

  getGraphHistory(workspaceId: string, layer = '', limit = 30): Promise<GraphHistoryReport> {
    const params = new URLSearchParams({ limit: String(limit) });
    if (layer) params.set('layer', layer);
    return firstValueFrom(
      this.http.get<GraphHistoryReport>(
        `/api/workspaces/${workspaceId}/graph/history?${params.toString()}`,
      ),
    );
  }

  extractGraphSubgraph(
    workspaceId: string,
    payload: {
      seeds: string[];
      direction?: 'both' | 'callers' | 'callees';
      maxHops?: number;
      maxNodes?: number;
      relations?: string[];
      layer?: string;
    },
  ): Promise<GraphSubgraphResult> {
    return firstValueFrom(
      this.http.post<GraphSubgraphResult>(`/api/workspaces/${workspaceId}/graph/subgraph`, payload),
    );
  }

  exportGraphDiagram(
    workspaceId: string,
    payload: {
      format: 'mermaid' | 'dot' | 'markdown';
      focus?: string;
      subsystem?: string;
      maxHops?: number;
      maxNodes?: number;
      clusterBy?: 'subsystem' | 'community' | 'none';
      layer?: string;
    },
  ): Promise<GraphExportResult> {
    return firstValueFrom(
      this.http.post<GraphExportResult>(`/api/workspaces/${workspaceId}/graph/export`, payload),
    );
  }

  // --- v1.6.0: Graph Engine v4 — GQL-Lite, Contract Drift, Task Planner, Call-Chain & Background Intel ---

  runGraphGQL(
    workspaceId: string,
    payload: { query: string; layer?: string },
  ): Promise<{ result: GQLResult; presets: GQLPreset[] }> {
    return firstValueFrom(
      this.http.post<{ result: GQLResult; presets: GQLPreset[] }>(
        `/api/workspaces/${workspaceId}/graph/gql`,
        payload,
      ),
    );
  }

  getGraphContractDrift(workspaceId: string, layer = ''): Promise<ContractDriftReport> {
    const q = layer ? `?layer=${encodeURIComponent(layer)}` : '';
    return firstValueFrom(
      this.http.get<ContractDriftReport>(`/api/workspaces/${workspaceId}/graph/contracts${q}`),
    );
  }

  planTaskFromGraph(
    workspaceId: string,
    payload: { task: string; focusFiles?: string[]; maxSteps?: number; layer?: string },
  ): Promise<TaskExecutionPlan> {
    return firstValueFrom(
      this.http.post<TaskExecutionPlan>(`/api/workspaces/${workspaceId}/graph/plan`, payload),
    );
  }

  traceGraphCallChain(
    workspaceId: string,
    payload: { from: string; to: string; maxPaths?: number; maxHops?: number; layer?: string },
  ): Promise<CallChainReport> {
    return firstValueFrom(
      this.http.post<CallChainReport>(`/api/workspaces/${workspaceId}/graph/callchain`, payload),
    );
  }

  getGraphBackgroundIntel(workspaceId: string, layer = '', refresh = false): Promise<BackgroundIntelReport> {
    const params = new URLSearchParams();
    if (layer) params.set('layer', layer);
    if (refresh) params.set('refresh', 'true');
    const q = params.toString() ? `?${params.toString()}` : '';
    return firstValueFrom(
      this.http.get<BackgroundIntelReport>(`/api/workspaces/${workspaceId}/graph/intel${q}`),
    );
  }

  // --- v1.7.0: Graph Engine v5 — Similarity/Clones, Git-Ref Arch Diff, Symbol Refactor Preview, Memory Sync & Benchmarks ---

  findSimilarGraphFiles(
    workspaceId: string,
    file: string,
    limit = 10,
    layer = '',
  ): Promise<SimilarityReport> {
    const params = new URLSearchParams({ file, limit: String(limit) });
    if (layer) params.set('layer', layer);
    return firstValueFrom(
      this.http.get<SimilarityReport>(`/api/workspaces/${workspaceId}/graph/similar?${params.toString()}`),
    );
  }

  detectGraphDuplicates(
    workspaceId: string,
    minSimilarity = 0.5,
    limit = 25,
    layer = '',
  ): Promise<DuplicateReport> {
    const params = new URLSearchParams({
      minSimilarity: String(minSimilarity),
      limit: String(limit),
    });
    if (layer) params.set('layer', layer);
    return firstValueFrom(
      this.http.get<DuplicateReport>(`/api/workspaces/${workspaceId}/graph/duplicates?${params.toString()}`),
    );
  }

  getGraphGitArchDiff(
    workspaceId: string,
    baseRef = 'HEAD~1',
    layer = '',
  ): Promise<GitArchDiffReport> {
    const params = new URLSearchParams();
    if (baseRef) params.set('base', baseRef);
    if (layer) params.set('layer', layer);
    const q = params.toString() ? `?${params.toString()}` : '';
    return firstValueFrom(
      this.http.get<GitArchDiffReport>(`/api/workspaces/${workspaceId}/graph/git-diff${q}`),
    );
  }

  previewGraphSymbolRefactor(
    workspaceId: string,
    payload: { symbol: string; newName?: string; layer?: string },
  ): Promise<SymbolRefactorPreview> {
    return firstValueFrom(
      this.http.post<SymbolRefactorPreview>(`/api/workspaces/${workspaceId}/graph/refactor-preview`, payload),
    );
  }

  syncGraphToMemory(
    workspaceId: string,
    payload: { layer?: string } = {},
  ): Promise<MemorySyncReport> {
    return firstValueFrom(
      this.http.post<MemorySyncReport>(`/api/workspaces/${workspaceId}/graph/memory-sync`, payload),
    );
  }

  runGraphBenchmark(
    workspaceId: string,
    payload: { layer?: string } = {},
  ): Promise<GraphBenchmarkReport> {
    return firstValueFrom(
      this.http.post<GraphBenchmarkReport>(`/api/workspaces/${workspaceId}/graph/benchmark`, payload),
    );
  }

  // --- v1.8.0: Autonomous Agent Brief ---

  getGraphBrief(
    workspaceId: string,
    opts: { layer?: string; maxTokens?: number; write?: boolean } = {},
  ): Promise<AgentBriefReport> {
    const params = new URLSearchParams();
    if (opts.layer) params.set('layer', opts.layer);
    if (opts.maxTokens && opts.maxTokens > 0) params.set('maxTokens', String(opts.maxTokens));
    if (opts.write) params.set('write', 'true');
    const q = params.toString() ? `?${params.toString()}` : '';
    return firstValueFrom(
      this.http.get<AgentBriefReport>(`/api/workspaces/${workspaceId}/graph/brief${q}`),
    );
  }

  // --- v1.15.0: Global Search, System Doctor, Templates, Favorites & Recents ---

  globalSearch(q: string, workspaceId?: string, limit?: number): Promise<GlobalSearchResponse> {
    const params = new URLSearchParams({ q: q.trim() });
    if (workspaceId?.trim()) params.set('workspaceId', workspaceId.trim());
    if (limit && limit > 0) params.set('limit', String(limit));
    return firstValueFrom(
      this.http.get<GlobalSearchResponse>(`/api/search?${params.toString()}`),
    );
  }

  getSystemDoctor(): Promise<DoctorReport> {
    return firstValueFrom(this.http.get<DoctorReport>('/api/system/doctor'));
  }

  listTemplates(workspaceId?: string): Promise<{ templates: SavedTemplate[] }> {
    const q = workspaceId?.trim() ? `?workspaceId=${encodeURIComponent(workspaceId.trim())}` : '';
    return firstValueFrom(
      this.http.get<{ templates: SavedTemplate[] }>(`/api/templates${q}`),
    );
  }

  saveTemplate(tpl: Partial<SavedTemplate>): Promise<{ template: SavedTemplate }> {
    return firstValueFrom(
      this.http.post<{ template: SavedTemplate }>('/api/templates', tpl),
    );
  }

  deleteTemplate(id: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(`/api/templates/${encodeURIComponent(id)}`),
    );
  }

  listFavorites(): Promise<{ favorites: UserFavorite[] }> {
    return firstValueFrom(
      this.http.get<{ favorites: UserFavorite[] }>('/api/user/favorites'),
    );
  }

  addFavorite(fav: Partial<UserFavorite>): Promise<{ favorite: UserFavorite }> {
    return firstValueFrom(
      this.http.post<{ favorite: UserFavorite }>('/api/user/favorites', fav),
    );
  }

  removeFavorite(id: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(`/api/user/favorites/${encodeURIComponent(id)}`),
    );
  }

  listRecents(limit?: number): Promise<{ recents: UserRecent[] }> {
    const q = limit && limit > 0 ? `?limit=${limit}` : '';
    return firstValueFrom(
      this.http.get<{ recents: UserRecent[] }>(`/api/user/recents${q}`),
    );
  }

  recordRecent(item: Partial<UserRecent>): Promise<{ recent: UserRecent }> {
    return firstValueFrom(
      this.http.post<{ recent: UserRecent }>('/api/user/recents', item),
    );
  }

  // --- v1.16.0: Multi-Repo Chats ---

  listRepoChats(wsId: string): Promise<{ sessions: RepoChatSession[] }> {
    return firstValueFrom(
      this.http.get<{ sessions: RepoChatSession[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats`,
      ),
    );
  }

  sendRepoChatMessage(
    wsId: string,
    body: {
      layerIds?: string[];
      message: string;
      provider?: string;
      model?: string;
      effort?: string;
      resetSession?: boolean;
    },
  ): Promise<{ sessions: RepoChatSession[]; startedLayers: string[] }> {
    return firstValueFrom(
      this.http.post<{ sessions: RepoChatSession[]; startedLayers: string[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats/send`,
        body,
      ),
    );
  }

  stopRepoChat(wsId: string, layerId: string): Promise<{ session: RepoChatSession }> {
    return firstValueFrom(
      this.http.post<{ session: RepoChatSession }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats/${encodeURIComponent(layerId)}/stop`,
        {},
      ),
    );
  }

  stopAllRepoChats(wsId: string): Promise<{ stopped: number; sessions: RepoChatSession[] }> {
    return firstValueFrom(
      this.http.post<{ stopped: number; sessions: RepoChatSession[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats/stop-all`,
        {},
      ),
    );
  }

  resetRepoChat(wsId: string, layerId: string): Promise<{ session: RepoChatSession }> {
    return firstValueFrom(
      this.http.post<{ session: RepoChatSession }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats/${encodeURIComponent(layerId)}/reset`,
        {},
      ),
    );
  }

  openRepoChatTerminal(
    wsId: string,
    layerId: string,
    body?: { provider?: string; model?: string },
  ): Promise<RepoChatTerminalResult> {
    return firstValueFrom(
      this.http.post<RepoChatTerminalResult>(
        `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats/${encodeURIComponent(layerId)}/open-terminal`,
        body ?? {},
      ),
    );
  }

  openRepoChatTerminals(
    wsId: string,
    body: { layerIds?: string[]; provider?: string; model?: string },
  ): Promise<{ results: RepoChatTerminalResult[]; launchedCount: number }> {
    return firstValueFrom(
      this.http.post<{ results: RepoChatTerminalResult[]; launchedCount: number }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats/open-terminals`,
        body,
      ),
    );
  }

  // --- v1.17.0: Interactive Repo-Chat Questions & Answers ---

  answerRepoChatQuestions(
    wsId: string,
    layerId: string,
    body: {
      answers: RepoChatQuestionAnswer[];
      rawMessage?: string;
      provider?: string;
      model?: string;
      effort?: string;
    },
  ): Promise<{ session: RepoChatSession }> {
    return firstValueFrom(
      this.http.post<{ session: RepoChatSession }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats/${encodeURIComponent(layerId)}/answer`,
        body,
      ),
    );
  }

  answerRepoChatQuestionsBatch(
    wsId: string,
    body: {
      items: Array<{
        layerId: string;
        answers: RepoChatQuestionAnswer[];
        rawMessage?: string;
      }>;
      provider?: string;
      model?: string;
      effort?: string;
    },
  ): Promise<{ sessions: RepoChatSession[]; startedLayers: string[] }> {
    return firstValueFrom(
      this.http.post<{ sessions: RepoChatSession[]; startedLayers: string[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats/answer-batch`,
        body,
      ),
    );
  }

  getGlobalPRReviewConfig(): Promise<{ global: PRReviewPolicy; effective: PRReviewPolicy }> {
    return firstValueFrom(
      this.http.get<{ global: PRReviewPolicy; effective: PRReviewPolicy }>('/api/settings/pr-review'),
    );
  }

  updateGlobalPRReviewConfig(policy: PRReviewPolicy): Promise<{ global: PRReviewPolicy; effective: PRReviewPolicy }> {
    return firstValueFrom(
      this.http.put<{ global: PRReviewPolicy; effective: PRReviewPolicy }>('/api/settings/pr-review', policy),
    );
  }

  getWorkspacePRReviewConfig(wsId: string): Promise<WorkspacePRReviewConfigResponse> {
    return firstValueFrom(
      this.http.get<WorkspacePRReviewConfigResponse>(
        `/api/workspaces/${encodeURIComponent(wsId)}/pr-review/config`,
      ),
    );
  }

  updateWorkspacePRReviewConfig(
    wsId: string,
    body: { clearOverride?: boolean; policy?: PRReviewPolicy },
  ): Promise<WorkspacePRReviewConfigResponse> {
    return firstValueFrom(
      this.http.put<WorkspacePRReviewConfigResponse>(
        `/api/workspaces/${encodeURIComponent(wsId)}/pr-review/config`,
        body,
      ),
    );
  }

  listWorkspaceOpenPRs(wsId: string): Promise<{ prs: WorkspaceOpenPR[]; effective: PRReviewPolicy }> {
    return firstValueFrom(
      this.http.get<{ prs: WorkspaceOpenPR[]; effective: PRReviewPolicy }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/pr-review/open`,
      ),
    );
  }

  listWorkspacePRReviews(wsId: string): Promise<{ reviews: PRReviewReport[] }> {
    return firstValueFrom(
      this.http.get<{ reviews: PRReviewReport[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/pr-review/history`,
      ),
    );
  }

  runWorkspacePRReview(
    wsId: string,
    body: {
      layerId?: string;
      repoPath?: string;
      instanceId?: string;
      repoFullPath?: string;
      prNumber: number;
      source?: string;
      provider?: string;
      model?: string;
      effort?: string;
      postComment?: boolean;
      autoApprove?: boolean;
    },
  ): Promise<{ review: PRReviewReport }> {
    return firstValueFrom(
      this.http.post<{ review: PRReviewReport }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/pr-review/run`,
        body,
      ),
    );
  }

  runWorkspaceBatchPRReview(
    wsId: string,
    body: { onlyExternal?: boolean; onlyUnreviewed?: boolean; layerId?: string; maxCount?: number },
  ): Promise<BatchPRReviewResult> {
    return firstValueFrom(
      this.http.post<BatchPRReviewResult>(
        `/api/workspaces/${encodeURIComponent(wsId)}/pr-review/run-all`,
        body,
      ),
    );
  }
}

