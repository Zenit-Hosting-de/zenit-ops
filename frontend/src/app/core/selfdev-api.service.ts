import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  SelfDevAutoLoopRequest,
  SelfDevPromoteRequest,
  SelfDevRollbackRequest,
  SelfDevRun,
  SelfDevStatus,
  SelfDevVerifyRequest,
} from './selfdev.models';

@Injectable({ providedIn: 'root' })
export class SelfDevApiService {
  private readonly http = inject(HttpClient);

  getStatus(wsId: string): Promise<SelfDevStatus> {
    return firstValueFrom(
      this.http.get<SelfDevStatus>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/status`,
      ),
    );
  }

  startDevStack(wsId: string): Promise<{ status: SelfDevStatus; started: string[] }> {
    return firstValueFrom(
      this.http.post<{ status: SelfDevStatus; started: string[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/devstack/start`,
        {},
      ),
    );
  }

  stopDevStack(wsId: string): Promise<{ status: SelfDevStatus; stopped: string[] }> {
    return firstValueFrom(
      this.http.post<{ status: SelfDevStatus; stopped: string[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/devstack/stop`,
        {},
      ),
    );
  }

  startVerify(wsId: string, req: SelfDevVerifyRequest): Promise<{ run: SelfDevRun }> {
    return firstValueFrom(
      this.http.post<{ run: SelfDevRun }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/verify`,
        req,
      ),
    );
  }

  startAutoImprove(wsId: string, req: SelfDevAutoLoopRequest): Promise<{ run: SelfDevRun }> {
    return firstValueFrom(
      this.http.post<{ run: SelfDevRun }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/auto-improve`,
        req,
      ),
    );
  }

  startPromote(wsId: string, req: SelfDevPromoteRequest): Promise<{ run: SelfDevRun }> {
    return firstValueFrom(
      this.http.post<{ run: SelfDevRun }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/promote`,
        req,
      ),
    );
  }

  rollback(wsId: string, req?: SelfDevRollbackRequest): Promise<{ run: SelfDevRun }> {
    return firstValueFrom(
      this.http.post<{ run: SelfDevRun }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/rollback`,
        req ?? {},
      ),
    );
  }

  listRuns(wsId: string): Promise<{ runs: SelfDevRun[] }> {
    return firstValueFrom(
      this.http.get<{ runs: SelfDevRun[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/runs`,
      ),
    );
  }

  getRun(wsId: string, runId: string): Promise<{ run: SelfDevRun }> {
    return firstValueFrom(
      this.http.get<{ run: SelfDevRun }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/runs/${encodeURIComponent(runId)}`,
      ),
    );
  }

  cancelRun(
    wsId: string,
    runId: string,
  ): Promise<{ canceled: boolean; run?: SelfDevRun }> {
    return firstValueFrom(
      this.http.post<{ canceled: boolean; run?: SelfDevRun }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/self-dev/runs/${encodeURIComponent(runId)}/cancel`,
        {},
      ),
    );
  }
}
