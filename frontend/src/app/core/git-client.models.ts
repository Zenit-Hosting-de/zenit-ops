import { ForgeCloneResult } from './forge.models';
import { GitSyncResult } from './forge-sync.models';
import { Workspace } from './models';

export interface GitFileChange {
  path: string;
  oldPath?: string;
  indexStatus: string;
  worktreeStatus: string;
  staged: boolean;
  unstaged: boolean;
  untracked: boolean;
  conflicted: boolean;
}

export interface WorkingTreeStatus {
  repoPath: string;
  isGitRepo: boolean;
  branch: string;
  headSha?: string;
  upstream?: string;
  ahead: number;
  behind: number;
  clean: boolean;
  inProgressOp?: string;
  staged: GitFileChange[];
  unstaged: GitFileChange[];
  untracked: GitFileChange[];
  conflicted: GitFileChange[];
  files: GitFileChange[];
  lastCommitSubject?: string;
}

export interface GitCommitRequest {
  message: string;
  body?: string;
  amend?: boolean;
  stageAll?: boolean;
}

export interface GitCommitResult {
  ok: boolean;
  sha?: string;
  short?: string;
  subject?: string;
  output?: string;
  error?: string;
}

export interface CommitLogEntry {
  hash: string;
  short: string;
  parents: string[];
  author: string;
  email?: string;
  date: string;
  relativeDate: string;
  subject: string;
  body?: string;
  refs: string[];
}

export interface CommitFileStat {
  path: string;
  oldPath?: string;
  status: string;
  additions: number;
  deletions: number;
}

export interface CommitDetail {
  commit: CommitLogEntry;
  files: CommitFileStat[];
  diff: string;
}

export interface LocalBranchInfo {
  name: string;
  fullRef: string;
  remote: boolean;
  current: boolean;
  upstream?: string;
  trackStatus?: string;
  commitSha?: string;
  commitSubject?: string;
  commitDate?: string;
}

export interface StashEntry {
  ref: string;
  index: number;
  branch?: string;
  message: string;
  date?: string;
}

export interface RemoteEntry {
  name: string;
  fetchUrl: string;
  pushUrl: string;
}

export interface SubmoduleEntry {
  path: string;
  sha: string;
  status: string;
  desc?: string;
}

export interface InitRepoRequest {
  parentDir: string;
  folderName: string;
  defaultBranch?: string;
  createReadme?: boolean;
  gitignoreKind?: string;
  initialCommit?: boolean;
  remoteUrl?: string;
  addAsWorkspace?: boolean;
}

export interface InitRepoResult {
  ok: boolean;
  repoPath: string;
  branch: string;
  workspaceId?: string;
  message: string;
  error?: string;
}

export interface AdvancedCloneRequest {
  instanceId?: string;
  cloneUrl: string;
  targetDir: string;
  folderName?: string;
  branch?: string;
  depth?: number;
  recursive?: boolean;
  useTokenHttps?: boolean;
  addAsWorkspace?: boolean;
  workspaceName?: string;
}

export interface GitActionResult {
  action?: string;
  success: boolean;
  output?: string;
  error?: string;
}

export interface CloneAdvancedResponse {
  clone: ForgeCloneResult;
  workspace?: Workspace;
}

export interface CommitAndPushResponse {
  commit: GitCommitResult;
  pushResult?: GitSyncResult;
}

export interface DeleteBranchResponse {
  local: GitActionResult;
  remote?: GitSyncResult;
}

export interface GitPatchOpResult {
  action: string;
  success: boolean;
  status?: WorkingTreeStatus;
  error?: string;
}

export interface ConflictDetail {
  path: string;
  base: string;
  ours: string;
  theirs: string;
  working: string;
  current?: string;
  hasBase: boolean;
  hasOurs: boolean;
  hasTheirs: boolean;
  inProgressOp?: string;
  oursTheirsSwapped?: boolean;
  oursLabel?: string;
  theirsLabel?: string;
  conflictType?: string;
}

export interface SaveConflictResult {
  action: string;
  success: boolean;
  path: string;
  staged: boolean;
  status?: WorkingTreeStatus;
  error?: string;
}

export interface BlameLine {
  lineNumber: number;
  origLine?: number;
  hash: string;
  short: string;
  author: string;
  email?: string;
  date?: string;
  summary?: string;
  content: string;
}

export interface BlameResponse {
  path: string;
  lines: BlameLine[];
}

export interface FileAtCommitResponse {
  sha: string;
  path: string;
  content: string;
}

