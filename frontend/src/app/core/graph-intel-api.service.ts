import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  CodeGraphSummary,
  ContractDriftReport,
  ContractLink,
  CrossLayerLink,
  GraphEdge,
  GraphImpactReport,
  GraphNode,
} from './models';

// --- Deep API Connections Intelligence (internal/codegraph/api_connections.go) ---

export type APIEndpointStatus = 'matched' | 'method_mismatch' | 'broken_call' | 'unused_route';
export type APICallerStatus = 'matched' | 'method_mismatch' | 'broken_call';

export interface APIGroupSummary {
  group: string;
  totalEndpoints: number;
  matchedCount: number;
  methodMismatchCount: number;
  brokenCallCount: number;
  unusedRouteCount: number;
  callerCount: number;
}

export interface APIConnectionSummary {
  totalEndpoints: number;
  totalBackendRoutes: number;
  totalFrontendCalls: number;
  matchedCount: number;
  methodMismatchCount: number;
  brokenCallCount: number;
  unusedRouteCount: number;
  crossRepoConnections: number;
  coveragePercent: number;
  healthGrade: string;
  groups: APIGroupSummary[];
  summary: string;
}

export interface APICallerInfo {
  layer?: string;
  file: string;
  line?: number;
  method?: string;
  rawUrl?: string;
  queryParams?: string[];
  responseType?: string;
  requestType?: string;
  status: APICallerStatus | string;
  note?: string;
}

export interface APIEndpointConnection {
  id: string;
  method: string;
  path: string;
  normPath: string;
  group: string;
  status: APIEndpointStatus | string;
  backendLayer?: string;
  backendFile?: string;
  backendLine?: number;
  backendHandler?: string;
  backendQueryParams?: string[];
  frontendCallers: APICallerInfo[];
  mismatchDetails: string[];
  graphNodeId?: string;
}

export interface APIConnectionMap {
  summary: APIConnectionSummary;
  endpoints: APIEndpointConnection[];
  graphNodes: GraphNode[];
  graphEdges: GraphEdge[];
}

// --- Multi-Project & Federated Graph Intelligence (internal/codegraph/v2_types.go, federated.go, multi_project.go) ---

export interface ProjectDependencyLink {
  fromLayer: string;
  fromName: string;
  toLayer: string;
  toName: string;
  totalLinks: number;
  apiLinkCount: number;
  importLinkCount: number;
  contractCount: number;
  sampleEndpoints?: string[];
  samplePackages?: string[];
}

export interface MultiProjectCrossLink extends CrossLayerLink {
  package?: string;
}

export interface MultiProjectGraphSummary {
  workspaceId: string;
  workspaceName: string;
  workspaceIds?: string[];
  generatedAt: string;
  layerCount: number;
  totalFiles: number;
  totalNodes: number;
  totalEdges: number;
  crossLayerLinks: MultiProjectCrossLink[];
  projectMatrix: ProjectDependencyLink[];
  apiConnections?: APIConnectionMap;
  layers: CodeGraphSummary[];
  /** Optional alias retained for callers expecting layerGraphs */
  layerGraphs?: CodeGraphSummary[];
  unified?: CodeGraphSummary;
}

export interface MultiProjectImpactPayload {
  workspaceIds?: string[];
  workspaceId?: string;
  target: string;
  maxDepth?: number;
}

// --- Autonomous Agent Brief (internal/codegraph/agent_brief.go) ---

export interface AgentBriefResponse {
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

// --- Extended Contract Drift Types (Wave-2 fields from internal/codegraph/v4_types.go) ---

export interface ExtendedContractLink extends ContractLink {
  backendMethod?: string;
  frontendLine?: number;
  queryParams?: string[];
  responseType?: string;
}

export interface ExtendedContractDriftReport extends ContractDriftReport {
  methodMismatchCount?: number;
  methodMismatches?: ExtendedContractLink[];
  brokenCalls: ExtendedContractLink[];
  unusedRoutes: ExtendedContractLink[];
  matchedContracts: ExtendedContractLink[];
}

@Injectable({ providedIn: 'root' })
export class GraphIntelApiService {
  private readonly http = inject(HttpClient);

  getAPIConnections(
    workspaceId: string,
    opts?: { layer?: string; federated?: boolean },
  ): Promise<APIConnectionMap> {
    const params = new URLSearchParams();
    if (opts?.federated) {
      params.set('federated', 'true');
    } else if (opts?.layer) {
      params.set('layer', opts.layer);
    }
    const qs = params.toString() ? `?${params.toString()}` : '';
    return firstValueFrom(
      this.http.get<APIConnectionMap>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/graph/api-connections${qs}`,
      ),
    );
  }

  getFederatedGraph(workspaceId: string): Promise<MultiProjectGraphSummary> {
    return firstValueFrom(
      this.http.get<MultiProjectGraphSummary>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/graph/federated`,
      ),
    );
  }

  buildMultiProjectGraph(workspaceIds: string[]): Promise<MultiProjectGraphSummary> {
    return firstValueFrom(
      this.http.post<MultiProjectGraphSummary>('/api/graph/multi-project', {
        workspaceIds,
      }),
    );
  }

  simulateMultiProjectImpact(payload: MultiProjectImpactPayload): Promise<GraphImpactReport> {
    return firstValueFrom(
      this.http.post<GraphImpactReport>('/api/graph/multi-project/impact', payload),
    );
  }

  getAgentBrief(
    workspaceId: string,
    opts?: { layer?: string; maxTokens?: number; write?: boolean },
  ): Promise<AgentBriefResponse> {
    const params = new URLSearchParams();
    if (opts?.layer) {
      params.set('layer', opts.layer);
    }
    if (opts?.maxTokens && opts.maxTokens > 0) {
      params.set('maxTokens', String(Math.round(opts.maxTokens)));
    }
    if (opts?.write) {
      params.set('write', 'true');
    }
    const qs = params.toString() ? `?${params.toString()}` : '';
    const url = `/api/workspaces/${encodeURIComponent(workspaceId)}/graph/brief${qs}`;
    return firstValueFrom(
      opts?.write ? this.http.post<AgentBriefResponse>(url, {}) : this.http.get<AgentBriefResponse>(url),
    );
  }
}
