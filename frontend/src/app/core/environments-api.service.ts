import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  DBQueryRequest,
  DBQueryResult,
  DBTablesResponse,
  EnvBrowserTestRequest,
  EnvBrowserTestResult,
  EnvHealthProbeResult,
  EnvKnowledgeCreateRequest,
  EnvKnowledgeEntry,
  EnvPodLogsResult,
  EnvSQLSnippet,
  EnvSQLSnippetCreateRequest,
  Environment,
  EnvironmentInput,
  EnvironmentK8sSnapshot,
  EnvironmentPresetRequest,
} from './environments.models';

@Injectable({ providedIn: 'root' })
export class EnvironmentsApiService {
  private readonly http = inject(HttpClient);

  private base(wsId: string): string {
    return `/api/workspaces/${encodeURIComponent(wsId)}/environments`;
  }

  listEnvironments(wsId: string): Promise<{ environments: Environment[] }> {
    return firstValueFrom(
      this.http.get<{ environments: Environment[] }>(this.base(wsId)),
    );
  }

  createEnvironment(wsId: string, input: EnvironmentInput): Promise<Environment> {
    return firstValueFrom(
      this.http.post<Environment>(this.base(wsId), input),
    );
  }

  createPreset(
    wsId: string,
    req: EnvironmentPresetRequest = {},
  ): Promise<{ environments: Environment[] }> {
    return firstValueFrom(
      this.http.post<{ environments: Environment[] }>(`${this.base(wsId)}/preset`, req),
    );
  }

  updateEnvironment(
    wsId: string,
    envId: string,
    input: EnvironmentInput,
  ): Promise<Environment> {
    return firstValueFrom(
      this.http.put<Environment>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}`,
        input,
      ),
    );
  }

  deleteEnvironment(wsId: string, envId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}`,
      ),
    );
  }

  getEnvironmentK8s(wsId: string, envId: string): Promise<EnvironmentK8sSnapshot> {
    return firstValueFrom(
      this.http.get<EnvironmentK8sSnapshot>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/k8s`,
      ),
    );
  }

  addKnowledge(
    wsId: string,
    envId: string,
    req: EnvKnowledgeCreateRequest,
  ): Promise<{ entry: EnvKnowledgeEntry; environment: Environment }> {
    return firstValueFrom(
      this.http.post<{ entry: EnvKnowledgeEntry; environment: Environment }>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/knowledge`,
        req,
      ),
    );
  }

  deleteKnowledge(
    wsId: string,
    envId: string,
    entryId: string,
  ): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/knowledge/${encodeURIComponent(entryId)}`,
      ),
    );
  }

  testDatabase(wsId: string, envId: string): Promise<DBQueryResult> {
    return firstValueFrom(
      this.http.post<DBQueryResult>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/db/test`,
        {},
      ),
    );
  }

  listDatabaseTables(wsId: string, envId: string): Promise<DBTablesResponse> {
    return firstValueFrom(
      this.http.get<DBTablesResponse>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/db/tables`,
      ),
    );
  }

  queryDatabase(
    wsId: string,
    envId: string,
    req: DBQueryRequest,
  ): Promise<DBQueryResult> {
    return firstValueFrom(
      this.http.post<DBQueryResult>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/db/query`,
        req,
      ),
    );
  }

  runBrowserTest(
    wsId: string,
    envId: string,
    req: EnvBrowserTestRequest,
  ): Promise<EnvBrowserTestResult> {
    return firstValueFrom(
      this.http.post<EnvBrowserTestResult>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/browser-test`,
        req,
      ),
    );
  }

  probeHealth(wsId: string, envId: string): Promise<EnvHealthProbeResult> {
    return firstValueFrom(
      this.http.post<EnvHealthProbeResult>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/health`,
        {},
      ),
    );
  }

  getK8sPodLogs(
    wsId: string,
    envId: string,
    podName: string,
    tail = 120,
  ): Promise<EnvPodLogsResult> {
    const qs = `?tail=${encodeURIComponent(String(tail))}`;
    return firstValueFrom(
      this.http.get<EnvPodLogsResult>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/k8s/pods/${encodeURIComponent(podName)}/logs${qs}`,
      ),
    );
  }

  listDBSnippets(
    wsId: string,
    envId: string,
  ): Promise<{ snippets: EnvSQLSnippet[] }> {
    return firstValueFrom(
      this.http.get<{ snippets: EnvSQLSnippet[] }>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/db/snippets`,
      ),
    );
  }

  createDBSnippet(
    wsId: string,
    envId: string,
    req: EnvSQLSnippetCreateRequest,
  ): Promise<EnvSQLSnippet> {
    return firstValueFrom(
      this.http.post<EnvSQLSnippet>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/db/snippets`,
        req,
      ),
    );
  }

  deleteDBSnippet(
    wsId: string,
    envId: string,
    snippetId: string,
  ): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(
        `${this.base(wsId)}/${encodeURIComponent(envId)}/db/snippets/${encodeURIComponent(snippetId)}`,
      ),
    );
  }
}
