import {
  DetectedForgeRepo,
  ForgeBranchInfo,
  ForgeProvider,
  ForgeRelease,
} from './forge.models';
import { ChecklistItem, CommitInfo } from './models';

export interface GitSyncStatus {
  repoPath: string;
  isGitRepo: boolean;
  branch: string;
  upstream?: string;
  ahead: number;
  behind: number;
  clean: boolean;
  dirtyCount: number;
  remoteName?: string;
  remoteUrl?: string;
  detected: boolean;
  provider?: ForgeProvider;
  instanceId?: string;
  instanceName?: string;
  baseUrl?: string;
  fullPath?: string;
  webUrl?: string;
  hasToken: boolean;
  authMode?: string;
  localBranches: string[];
  localTags: string[];
  latestTag?: string;
  error?: string;
}

export interface GitFetchRequest {
  instanceId?: string;
  remote?: string;
  prune?: boolean;
  tags?: boolean;
  useTokenHttps?: boolean;
}

export interface GitPullRequest {
  instanceId?: string;
  remote?: string;
  branch?: string;
  rebase?: boolean;
  autostash?: boolean;
  useTokenHttps?: boolean;
}

export interface GitPushRequest {
  instanceId?: string;
  remote?: string;
  branch?: string;
  commitMessage?: string;
  setUpstream?: boolean;
  pushTags?: boolean;
  forceWithLease?: boolean;
  useTokenHttps?: boolean;
}

export interface SwitchBranchRequest {
  branch: string;
  create?: boolean;
  startPoint?: string;
}

export interface GitSyncResult {
  ok: boolean;
  operation: string;
  branch?: string;
  remote?: string;
  commitSha?: string;
  authUsed?: string;
  instanceId?: string;
  output?: string;
  error?: string;
}

export interface CreateTagRequest {
  instanceId?: string;
  tagName: string;
  targetRef?: string;
  message?: string;
  annotated?: boolean;
  push?: boolean;
  useTokenHttps?: boolean;
}

export interface TagResult {
  ok: boolean;
  tagName: string;
  targetRef?: string;
  commitSha?: string;
  annotated: boolean;
  pushed: boolean;
  authUsed?: string;
  output?: string;
  error?: string;
}

export interface VersionBumpOptions {
  latestTag: string;
  recommended: string;
  patch: string;
  minor: string;
  major: string;
  prerelease: string;
  reason: string;
}

export interface ChangelogRequest {
  instanceId?: string;
  fromTag?: string;
  nextTag?: string;
  bump?: string;
  repoName?: string;
  fetchTags?: boolean;
  useTokenHttps?: boolean;
  maxCommits?: number;
}

export interface ChangelogResult {
  repoPath: string;
  repoName: string;
  latestTag: string;
  nextTag: string;
  tags: string[];
  bumpOptions: VersionBumpOptions;
  commits: CommitInfo[];
  compareUrl?: string;
  markdown: string;
  hasChangelogFile: boolean;
  changelogFilePath?: string;
  existingChangelog?: string;
  breakingCount: number;
  featureCount: number;
  fixCount: number;
  detected: DetectedForgeRepo;
}

export interface PublishReleaseRequest {
  instanceId?: string;
  repo?: string;
  tagName: string;
  targetRef?: string;
  name?: string;
  body?: string;
  draft?: boolean;
  prerelease?: boolean;
  writeChangelogFile?: boolean;
  commitChangelog?: boolean;
  commitMessage?: string;
  pushBranch?: boolean;
  createTag?: boolean;
  tagMessage?: string;
  pushTag?: boolean;
  publishForgeRelease?: boolean;
  useTokenHttps?: boolean;
}

export interface ReleaseStepStatus {
  step: string;
  status: string;
  message: string;
}

export interface PublishReleaseResult {
  ok: boolean;
  tagName: string;
  releaseName: string;
  branch?: string;
  commitSha?: string;
  changelogWritten: boolean;
  pushedBranch: boolean;
  createdTag: boolean;
  pushedTag: boolean;
  authUsed?: string;
  release?: ForgeRelease;
  webUrl?: string;
  steps: ReleaseStepStatus[];
  error?: string;
}

export interface ForgeBranchesResponse {
  localBranches: string[];
  remoteBranches: ForgeBranchInfo[];
  currentBranch: string;
}

export interface UnifiedReleasePlan {
  workspaceId: string;
  workspaceName: string;
  layerId?: string;
  repoPath: string;
  branch: string;
  dirtyCount: number;
  changelog: ChangelogResult;
  checklist: ChecklistItem[];
  remoteReleases: ForgeRelease[];
  remoteReleasesError?: string;
}

export interface ReleasePreflightRequest {
  layerId?: string;
  targetRef?: string;
  tag?: string;
}

export interface ReleasePreflightCheck {
  id?: string;
  name: string;
  status: 'pass' | 'warn' | 'fail' | string;
  message?: string;
  detail?: string;
}

export interface ReleasePreflightMergedPR {
  number: number;
  title: string;
  author?: string;
  url?: string;
}

export interface ReleasePreflightTask {
  id: string;
  title: string;
  status?: string;
}

export interface ReleasePreflightResult {
  ok?: boolean;
  ready?: boolean;
  score?: number;
  readinessScore?: number;
  verdict?: 'READY' | 'WARN' | 'BLOCKED' | string;
  summary?: string;
  checks: ReleasePreflightCheck[];
  mergedPRs?: ReleasePreflightMergedPR[];
  completedTasks?: ReleasePreflightTask[];
  commitCount?: number;
  targetRef?: string;
  tag?: string;
}

export interface AIReleasePlanRequest {
  layerId?: string;
  targetTag?: string;
  provider?: string;
  model?: string;
  instructions?: string;
}

export interface AIReleasePlanResult {
  ok?: boolean;
  job?: { id: string; status?: string; provider?: string; model?: string };
  jobId?: string;
  message?: string;
}

