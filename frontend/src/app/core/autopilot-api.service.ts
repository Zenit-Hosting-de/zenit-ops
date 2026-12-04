import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  AutopilotConfig,
  AutopilotSnapshot,
  CreateGoalRequest,
  CreateGoalResponse,
  DecomposeGoalResponse,
  Goal,
  GoalStartResponse,
  MultiRepoReleasePlan,
  TickResult,
} from './autopilot.models';
import { PipelineRun } from './models';

@Injectable({ providedIn: 'root' })
export class AutopilotApiService {
  private readonly http = inject(HttpClient);

  getAutopilot(workspaceId: string): Promise<AutopilotSnapshot> {
    return firstValueFrom(
      this.http.get<AutopilotSnapshot>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/autopilot`,
      ),
    );
  }

  updateAutopilot(
    workspaceId: string,
    patch: Partial<AutopilotConfig>,
  ): Promise<{ autopilot: AutopilotConfig }> {
    return firstValueFrom(
      this.http.put<{ autopilot: AutopilotConfig }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/autopilot`,
        patch,
      ),
    );
  }

  tickAutopilot(workspaceId: string): Promise<TickResult> {
    return firstValueFrom(
      this.http.post<TickResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/autopilot/tick`,
        {},
      ),
    );
  }

  listGoals(workspaceId: string): Promise<{ goals: Goal[] }> {
    return firstValueFrom(
      this.http.get<{ goals: Goal[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/goals`,
      ),
    );
  }

  createGoal(workspaceId: string, req: CreateGoalRequest): Promise<CreateGoalResponse> {
    return firstValueFrom(
      this.http.post<CreateGoalResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/goals`,
        req,
      ),
    );
  }

  updateGoal(workspaceId: string, goalId: string, patch: Partial<Goal>): Promise<Goal> {
    return firstValueFrom(
      this.http.put<Goal>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/goals/${encodeURIComponent(goalId)}`,
        patch,
      ),
    );
  }

  deleteGoal(
    workspaceId: string,
    goalId: string,
    deleteTasks = false,
  ): Promise<{ deleted: string }> {
    const query = deleteTasks ? '?deleteTasks=true' : '?deleteTasks=false';
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/goals/${encodeURIComponent(goalId)}${query}`,
      ),
    );
  }

  decomposeGoal(
    workspaceId: string,
    goalId: string,
    mode: 'instant' | 'ai' = 'instant',
  ): Promise<DecomposeGoalResponse> {
    return firstValueFrom(
      this.http.post<DecomposeGoalResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/goals/${encodeURIComponent(goalId)}/decompose`,
        { mode },
      ),
    );
  }

  startGoal(workspaceId: string, goalId: string): Promise<GoalStartResponse> {
    return firstValueFrom(
      this.http.post<GoalStartResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/goals/${encodeURIComponent(goalId)}/start`,
        {},
      ),
    );
  }

  pauseGoal(workspaceId: string, goalId: string): Promise<{ goal: Goal }> {
    return firstValueFrom(
      this.http.post<{ goal: Goal }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/goals/${encodeURIComponent(goalId)}/pause`,
        {},
      ),
    );
  }

  resumePipeline(workspaceId: string, runId: string): Promise<PipelineRun> {
    return firstValueFrom(
      this.http.post<PipelineRun>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/pipeline/${encodeURIComponent(runId)}/resume`,
        {},
      ),
    );
  }

  getMultiRepoReleasePlan(workspaceId: string): Promise<MultiRepoReleasePlan> {
    return firstValueFrom(
      this.http.post<MultiRepoReleasePlan>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/releases/multi-plan`,
        {},
      ),
    );
  }
}
