import { ProjectTask, TaskPriority } from './models';

export type GoalStatus = 'draft' | 'active' | 'paused' | 'completed' | 'failed';

export type GoalDecomposeMode = 'instant' | 'ai' | 'none';

export interface GoalProgress {
  totalTasks: number;
  completedTasks: number;
  inProgressTasks: number;
  reviewTasks: number;
  backlogTasks: number;
  percent: number;
}

export interface Goal {
  id: string;
  workspaceId: string;
  title: string;
  description?: string;
  status: GoalStatus;
  priority: TaskPriority;
  targetLayers?: string[];
  targetReleaseTag?: string;
  autoCreatePRs?: boolean;
  autoPRDraft?: boolean;
  autoMergeToDevelop?: boolean;
  autoMergeTargetBranch?: string;
  protectedBranches?: string[];
  useWorktrees?: boolean;
  enableVerifier?: boolean;
  maxVerifierFixLoops?: number;
  autoPlan?: boolean;
  maxRetriesPerTask?: number;
  stopOnFailure?: boolean;
  progress?: GoalProgress;
  tasks?: ProjectTask[];
  createdAt: string;
  updatedAt: string;
  completedAt?: string;
}

export interface AutopilotConfig {
  enabled: boolean;
  maxConcurrentPipelines: number;
  autoCreatePRs: boolean;
  autoPRDraft: boolean;
  autoMergeToDevelop?: boolean;
  autoMergeTargetBranch?: string;
  protectedBranches?: string[];
  useWorktrees: boolean;
  enableVerifier: boolean;
  maxVerifierFixLoops: number;
  autoPlan: boolean;
  defaultStartLayer?: string;
  pauseOnFailure: boolean;
  lastTickAt?: string;
  lastAction?: string;
}

export interface AutopilotSnapshot {
  autopilot: AutopilotConfig;
  goals: Goal[];
  activeRuns: number;
  queuedTasks: number;
}

export interface TicketDraft {
  title: string;
  description?: string;
  priority?: TaskPriority;
  targetLayer?: string;
  dependsOn?: string[];
  tags?: string[];
}

export interface CreateGoalRequest {
  title: string;
  description?: string;
  priority?: TaskPriority;
  targetLayers?: string[];
  targetReleaseTag?: string;
  autoCreatePRs?: boolean;
  autoPRDraft?: boolean;
  autoMergeToDevelop?: boolean;
  autoMergeTargetBranch?: string;
  protectedBranches?: string[];
  useWorktrees?: boolean;
  enableVerifier?: boolean;
  maxVerifierFixLoops?: number;
  autoPlan?: boolean;
  maxRetriesPerTask?: number;
  stopOnFailure?: boolean;
  autoDecompose?: GoalDecomposeMode;
  autoStart?: boolean;
  tickets?: TicketDraft[];
}

export interface CreateGoalResponse {
  goal: Goal;
  tasks: ProjectTask[];
  decomposeJobId?: string;
}

export interface DecomposeGoalResponse {
  goal: Goal;
  tasks: ProjectTask[];
  jobId?: string;
}

export interface TickResult {
  workspaceId: string;
  started: string[];
  runIds: string[];
  activeRuns: number;
  queuedTasks: number;
  message: string;
}

export interface GoalStartResponse {
  goal: Goal;
  tick: TickResult;
}

export interface MultiRepoReleaseLayerPlan {
  layerId: string;
  name: string;
  role: string;
  currentTag: string;
  suggestedTag: string;
  bumpType: string;
  commitsCount: number;
  dirtyFiles: number;
  ready: boolean;
  score: number;
  blockers: string[];
  warnings: string[];
}

export interface MultiRepoReleasePlan {
  workspaceId: string;
  layers: MultiRepoReleaseLayerPlan[];
  allReady: boolean;
}
