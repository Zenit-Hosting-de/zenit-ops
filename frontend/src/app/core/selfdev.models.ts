export type SelfDevStepPhase = 'agent' | 'verify' | 'browser' | 'promote' | 'rollback';
export type SelfDevStepStatus = 'pending' | 'running' | 'passed' | 'failed' | 'skipped';
export type SelfDevRunKind = 'verify' | 'promote' | 'auto-loop' | 'rollback';
export type SelfDevRunStatus = 'RUNNING' | 'PASSED' | 'READY_TO_PROMOTE' | 'FAILED' | 'CANCELED';

export interface SelfDevToolchainStatus {
  goVersion?: string;
  nodeVersion?: string;
  npmVersion?: string;
  hasNodeModules: boolean;
  hasChrome: boolean;
  chromePath?: string;
  goFound: boolean;
  nodeFound: boolean;
  npmFound: boolean;
}

export interface SelfDevStackStatus {
  backendRunning: boolean;
  backendHealthy: boolean;
  backendUrl: string;
  frontendRunning: boolean;
  frontendHealthy: boolean;
  frontendUrl: string;
}

export interface SelfDevProdStatus {
  running: boolean;
  healthy: boolean;
  port: number;
  pid?: number;
  mode?: string;
}

export interface SelfDevStep {
  id: string;
  name: string;
  phase: SelfDevStepPhase;
  iteration?: number;
  status: SelfDevStepStatus;
  command?: string;
  durationSec?: number;
  exitCode?: number;
  output?: string;
  startedAt?: string;
  finishedAt?: string;
}

export interface SelfDevBrowserSummary {
  route: string;
  url: string;
  passed: boolean;
  score: number;
  grade: string;
  consoleErrors: number;
  networkErrors: number;
  summary?: string;
}

export interface SelfDevRun {
  id: string;
  workspaceId: string;
  repoPath?: string;
  kind: SelfDevRunKind;
  status: SelfDevRunStatus;
  task?: string;
  provider?: string;
  model?: string;
  effort?: string;
  sessionId?: string;
  iteration?: number;
  maxIterations?: number;
  steps: SelfDevStep[];
  browserResults?: SelfDevBrowserSummary[];
  promotedBinary?: string;
  backupBinary?: string;
  rolledBack?: boolean;
  healthOk?: boolean;
  restartScheduled?: boolean;
  summary?: string;
  error?: string;
  agentOutput?: string;
  logTail?: string[];
  startedAt: string;
  finishedAt?: string;
  durationSec?: number;
}

export interface SelfDevStatus {
  isZenitOpsRepo: boolean;
  repoPath: string;
  currentVersion: string;
  gitBranch?: string;
  gitCommit?: string;
  gitDirty: boolean;
  changedFiles: string[] | number;
  targetBinary?: string;
  backupBinary?: string;
  hasBackup: boolean;
  runningExecutable?: string;
  harnessReady: boolean;
  missingHarnessFiles?: string[];
  toolchain: SelfDevToolchainStatus;
  devStack: SelfDevStackStatus;
  prod: SelfDevProdStatus;
  activeRun?: SelfDevRun | null;
  lastRun?: SelfDevRun | null;
  recentRuns?: SelfDevRun[];
}

export interface SelfDevVerifyRequest {
  fast?: boolean;
  skipTests?: boolean;
  cssOnly?: boolean;
  withBrowser?: boolean;
  browserUrl?: string;
  routes?: string[];
}

export interface SelfDevAutoLoopRequest {
  task: string;
  provider?: string;
  model?: string;
  effort?: string;
  maxIterations?: number;
  fastVerify?: boolean;
  withBrowser?: boolean;
  browserUrl?: string;
  autoPromote?: boolean;
  port?: number;
}

export interface SelfDevPromoteRequest {
  targetBinary?: string;
  port?: number;
  fast?: boolean;
  skipTests?: boolean;
  skipVerify?: boolean;
  withBrowser?: boolean;
  noRestart?: boolean;
}

export interface SelfDevRollbackRequest {
  targetBinary?: string;
  port?: number;
  noRestart?: boolean;
}
