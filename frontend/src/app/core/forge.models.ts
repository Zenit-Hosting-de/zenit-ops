export type ForgeProvider = 'github' | 'gitlab';

export interface ForgeInstance {
  id: string;
  name: string;
  provider: ForgeProvider;
  baseUrl: string;
  apiBaseUrl?: string;
  token?: string;
  tokenHint?: string;
  hasToken: boolean;
  username?: string;
  defaultNamespace?: string;
  insecureSkipVerify?: boolean;
  isDefault?: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface ForgeConnectionTestResult {
  ok: boolean;
  instanceId: string;
  provider: ForgeProvider;
  baseUrl: string;
  username?: string;
  displayName?: string;
  version?: string;
  latencyMs: number;
  authSource?: string;
  error?: string;
}

export interface DetectedForgeRepo {
  layerId?: string;
  layerName?: string;
  repoPath: string;
  detected: boolean;
  provider?: ForgeProvider;
  instanceId?: string;
  instanceName?: string;
  baseUrl?: string;
  owner?: string;
  repo?: string;
  fullPath?: string;
  remoteUrl?: string;
  webUrl?: string;
  hasAuth: boolean;
  error?: string;
}

export interface ForgeRemoteRepo {
  id: string;
  provider: ForgeProvider;
  instanceId: string;
  name: string;
  fullPath: string;
  description?: string;
  private: boolean;
  defaultBranch?: string;
  webUrl: string;
  cloneUrl: string;
  sshUrl?: string;
  stars: number;
  openIssues: number;
  updatedAt?: string;
}

export interface ForgeBranchInfo {
  name: string;
  protected: boolean;
  default?: boolean;
  commitSha?: string;
}

export interface ForgeIssue {
  number: number;
  title: string;
  body?: string;
  state: string;
  author?: string;
  labels: string[];
  assignees?: string[];
  url: string;
  provider: ForgeProvider;
  createdAt?: string;
  updatedAt?: string;
}

export interface ForgePullRequest {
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
  labels: string[];
  provider: ForgeProvider;
  additions?: number;
  deletions?: number;
  changedFiles?: number;
  headSha?: string;
  baseSha?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface ForgePRFileDiff {
  path: string;
  oldPath?: string;
  status: string;
  additions: number;
  deletions: number;
  changes?: number;
  patch?: string;
  binary?: boolean;
  truncated?: boolean;
}

export interface ForgePRComment {
  id: string;
  author?: string;
  body: string;
  path?: string;
  line?: number;
  side?: string;
  url?: string;
  createdAt?: string;
  updatedAt?: string;
}

export type ForgePRReviewEvent = 'APPROVE' | 'REQUEST_CHANGES' | 'COMMENT';

export interface ForgeReviewInlineComment {
  path: string;
  line: number;
  side?: string;
  body: string;
}

export interface ForgePRReviewResult {
  id?: string;
  state: string;
  author?: string;
  body?: string;
  url?: string;
  provider: ForgeProvider;
  submittedAt?: string;
}

export interface ForgeCIJob {
  id: string;
  name: string;
  stage?: string;
  status: string;
  conclusion?: string;
  url?: string;
}

export interface ForgeCIJobLog {
  repo?: DetectedForgeRepo;
  jobId: string;
  jobName?: string;
  stage?: string;
  status?: string;
  log: string;
  truncated?: boolean;
  provider: ForgeProvider;
}

export interface ForgeCIPipeline {
  id: string;
  name: string;
  ref: string;
  sha?: string;
  status: string;
  conclusion: string;
  url: string;
  provider: ForgeProvider;
  createdAt?: string;
  updatedAt?: string;
  jobs?: ForgeCIJob[];
}

export interface ForgeRelease {
  id?: string;
  tagName: string;
  name: string;
  body?: string;
  draft?: boolean;
  prerelease?: boolean;
  url: string;
  provider: ForgeProvider;
  publishedAt?: string;
}

export interface ForgeCloneResult {
  repoPath: string;
  fullPath: string;
  cloneUrl: string;
  branch?: string;
  message: string;
}

export interface ForgeAIReviewFinding {
  severity: 'critical' | 'warning' | 'info' | string;
  category?: string;
  file?: string;
  line?: number;
  message: string;
  rule?: string;
}

export interface ForgeAIReviewResponse {
  ok?: boolean;
  prNumber?: number;
  verdict?: 'PASS' | 'WARN' | 'CHANGES_REQUESTED' | 'FAIL' | string;
  summary?: string;
  criticalCount?: number;
  warningCount?: number;
  infoCount?: number;
  findings?: ForgeAIReviewFinding[];
  job?: { id: string; status?: string; provider?: string; model?: string };
  jobId?: string;
  review?: ForgePRReviewResult;
  repo?: DetectedForgeRepo;
}

export interface ForgeAIFixResponse {
  ok?: boolean;
  prNumber?: number;
  job?: { id: string; status?: string; provider?: string; model?: string };
  jobId?: string;
  run?: { id: string; status?: string };
  runId?: string;
  message?: string;
  repo?: DetectedForgeRepo;
}


