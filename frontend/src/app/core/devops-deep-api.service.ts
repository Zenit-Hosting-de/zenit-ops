import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  APIExecuteRequest,
  APIExecuteResponse,
  APIStudioState,
  BrowserNetworkError,
  BrowserTestRunResult,
  BrowserTestScenario,
  CreateServiceRequest,
  DockerActionResult,
  EnvVaultReport,
  EnvVaultSyncResult,
  K8sOverview,
  K8sPodInfo,
  K8sPodLogs,
  SavedAPIRequest,
  ServiceRuntime,
  ServiceSpec,
  SSHHost,
  WorkspaceServicesSnapshot,
} from './models';

// --- DevStack Supervision Extensions ---

export type ServiceRestartPolicy = 'never' | 'on-failure' | 'always';

export interface DeepServiceSpec extends ServiceSpec {
  restartPolicy?: ServiceRestartPolicy | string;
  maxRestarts?: number;
  dependsOn?: string[];
  disabled?: boolean;
}

export interface DeepServiceRuntime extends Omit<ServiceRuntime, 'spec'> {
  spec: DeepServiceSpec;
  restartCount?: number;
}

export interface DeepWorkspaceServicesSnapshot extends Omit<WorkspaceServicesSnapshot, 'services'> {
  services: DeepServiceRuntime[];
}

export interface DeepCreateServiceRequest extends CreateServiceRequest {
  restartPolicy?: ServiceRestartPolicy | string;
  maxRestarts?: number;
  dependsOn?: string[];
  disabled?: boolean;
}

// --- Docker Deep Ops ---

export type DockerComposeAction =
  | 'up'
  | 'down'
  | 'down_volumes'
  | 'restart'
  | 'ps'
  | 'build'
  | 'pull'
  | 'logs';

export interface DockerComposeActionPayload {
  filePath: string;
  action: DockerComposeAction;
}

export interface DockerContainerMount {
  type: string;
  source: string;
  destination: string;
  mode?: string;
  rw: boolean;
}

export interface DockerContainerPort {
  containerPort: string;
  hostIp?: string;
  hostPort?: string;
}

export interface DockerContainerInspect {
  id: string;
  name: string;
  image: string;
  state: string;
  status?: string;
  health?: string;
  restartCount: number;
  created?: string;
  startedAt?: string;
  workingDir?: string;
  command?: string[];
  env: Record<string, string>;
  mounts: DockerContainerMount[];
  ports: DockerContainerPort[];
  networks: string[];
}

export interface DockerContainerStats {
  id: string;
  name: string;
  cpuPerc: string;
  memUsage: string;
  memPerc: string;
  netIO: string;
  blockIO: string;
  pids: string;
}

// --- EnvVault Multi-Layer & CRUD ---

export interface EnvVaultSyncLayerPayload {
  layerId?: string;
  targetFile?: string;
  keys?: string[];
  ensureGitIgnore?: boolean;
}

export interface EnvVaultSetLayerPayload {
  layerId?: string;
  targetFile?: string;
  key: string;
  value: string;
}

export interface EnvVaultSetLayerResponse {
  saved: boolean;
  key: string;
  targetFile: string;
  layerId?: string;
}

export interface EnvVaultDeleteVarPayload {
  layerId?: string;
  fileName?: string;
  targetFile?: string;
  key: string;
}

export interface EnvVaultDeleteVarResponse {
  deleted: boolean;
  key: string;
  fileName: string;
  layerId?: string;
  report: EnvVaultReport;
}

export interface EnvVaultSyncExampleResponse {
  result: EnvVaultSyncResult;
  report: EnvVaultReport;
  targetFile: string;
  addedKeys: string[];
  skippedKeys: string[];
  message: string;
  layerId?: string;
}

// --- API Studio Environments, Auth, Redirects & cURL ---

export type APIAuthType = 'none' | 'bearer' | 'basic' | 'api_key';

export interface APIAuthConfig {
  type: APIAuthType | string;
  token?: string;
  username?: string;
  password?: string;
  headerName?: string;
  value?: string;
}

export interface APIEnvironment {
  id: string;
  name: string;
  variables: Record<string, string>;
  updatedAt?: string;
}

export interface DeepAPIExecuteRequest extends APIExecuteRequest {
  queryParams?: Record<string, string>;
  environmentId?: string;
  auth?: APIAuthConfig;
  followRedirects?: boolean;
  variables?: Record<string, string>;
}

export interface DeepSavedAPIRequest extends SavedAPIRequest {
  queryParams?: Record<string, string>;
  environmentId?: string;
  auth?: APIAuthConfig;
  followRedirects?: boolean;
}

export interface DeepAPIStudioState extends Omit<APIStudioState, 'saved'> {
  saved: DeepSavedAPIRequest[];
  environments?: APIEnvironment[];
}

// --- Browser Deep Types ---

export interface DeepBrowserNetworkError extends BrowserNetworkError {
  responseBody?: string;
}

export interface DeepBrowserTestRunResult extends Omit<BrowserTestRunResult, 'networkErrors'> {
  networkErrors: DeepBrowserNetworkError[];
}

// --- Kubernetes Deep Ops ---

export interface DeepK8sPodInfo extends K8sPodInfo {
  containers?: string[];
}

export interface DeepK8sPodLogs extends K8sPodLogs {
  container?: string;
  previous?: boolean;
}

export interface K8sDeploymentInfo {
  name: string;
  namespace: string;
  ready: number;
  desired: number;
  available: number;
  updated: number;
  createdAt?: string;
}

export interface K8sServiceInfo {
  name: string;
  namespace: string;
  type: string;
  clusterIP?: string;
  externalIP?: string;
  ports?: string[];
  createdAt?: string;
}

export interface K8sIngressInfo {
  name: string;
  namespace: string;
  className?: string;
  hosts?: string[];
  addresses?: string[];
  createdAt?: string;
}

export interface K8sWorkloadList {
  namespace: string;
  deployments: K8sDeploymentInfo[];
  services: K8sServiceInfo[];
  ingresses: K8sIngressInfo[];
}

export interface K8sSwitchContextResponse {
  switched: boolean;
  context: string;
  currentContext: string;
  overview: K8sOverview;
}

export interface K8sDescribeResponse {
  context?: string;
  kind: string;
  namespace: string;
  name: string;
  output: string;
  describe: string;
}

export interface K8sYAMLResponse {
  context?: string;
  kind: string;
  namespace: string;
  name: string;
  yaml: string;
  output: string;
}

export interface K8sPodLogsOptions {
  context?: string;
  container?: string;
  previous?: boolean;
  tail?: number;
}

export interface K8sActionResponse {
  ok: boolean;
  context?: string;
  namespace: string;
  name: string;
  replicas?: number;
  deleted?: string;
  output: string;
}

export interface K8sTransportResponse {
  ok: boolean;
  transport: 'local' | 'ssh' | string;
  sshHostId?: string;
  overview: K8sOverview;
}

export interface K8sNodeInfo {
  name: string;
  status: string;
  roles: string[];
  version?: string;
  internalIP?: string;
  osImage?: string;
  kernelVersion?: string;
  runtime?: string;
  createdAt?: string;
}

export interface K8sCreateNamespaceResponse {
  created: boolean;
  name: string;
  output: string;
  namespaces: string[];
}

export interface K8sExecResult {
  command: string;
  args?: string[];
  transport: string;
  sshHostId?: string;
  sshHostName?: string;
  ok: boolean;
  output: string;
  error?: string;
  durationMs: number;
}

// --- SSH Deep Ops ---

export interface DeepSSHHost extends SSHHost {
  hostKey?: string;
  hostKeyFingerprint?: string;
}

export interface SSHResetHostKeyResponse {
  reset: boolean;
  hostId: string;
}

@Injectable({ providedIn: 'root' })
export class DevOpsDeepApiService {
  private readonly http = inject(HttpClient);

  // --- DevStack Services ---

  createService(wsId: string, payload: DeepCreateServiceRequest): Promise<{ service: DeepServiceRuntime }> {
    return firstValueFrom(
      this.http.post<{ service: DeepServiceRuntime }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/services`,
        payload,
      ),
    );
  }

  // --- Docker Deep Ops ---

  execContainer(wsId: string, containerId: string, command: string[]): Promise<DockerActionResult> {
    return firstValueFrom(
      this.http.post<DockerActionResult>(
        `/api/workspaces/${encodeURIComponent(wsId)}/docker/containers/${encodeURIComponent(containerId)}/exec`,
        { command },
      ),
    );
  }

  inspectContainer(wsId: string, containerId: string): Promise<DockerContainerInspect> {
    return firstValueFrom(
      this.http.get<DockerContainerInspect>(
        `/api/workspaces/${encodeURIComponent(wsId)}/docker/containers/${encodeURIComponent(containerId)}/inspect`,
      ),
    );
  }

  containerStats(wsId: string, containerId: string): Promise<DockerContainerStats> {
    return firstValueFrom(
      this.http.get<DockerContainerStats>(
        `/api/workspaces/${encodeURIComponent(wsId)}/docker/containers/${encodeURIComponent(containerId)}/stats`,
      ),
    );
  }

  removeContainer(wsId: string, containerId: string, force = false): Promise<DockerActionResult> {
    return firstValueFrom(
      this.http.post<DockerActionResult>(
        `/api/workspaces/${encodeURIComponent(wsId)}/docker/containers/${encodeURIComponent(containerId)}/rm`,
        { force },
      ),
    );
  }

  composeAction(wsId: string, payload: DockerComposeActionPayload): Promise<DockerActionResult> {
    return firstValueFrom(
      this.http.post<DockerActionResult>(
        `/api/workspaces/${encodeURIComponent(wsId)}/docker/compose`,
        payload,
      ),
    );
  }

  // --- EnvVault Multi-Layer & CRUD ---

  syncEnvLayer(
    wsId: string,
    layerId?: string,
    options: Omit<EnvVaultSyncLayerPayload, 'layerId'> = {},
  ): Promise<EnvVaultSyncResult> {
    const body: EnvVaultSyncLayerPayload = {
      ensureGitIgnore: true,
      ...options,
      ...(layerId?.trim() ? { layerId: layerId.trim() } : {}),
    };
    return firstValueFrom(
      this.http.post<EnvVaultSyncResult>(
        `/api/workspaces/${encodeURIComponent(wsId)}/env/sync`,
        body,
      ),
    );
  }

  setEnvLayer(wsId: string, payload: EnvVaultSetLayerPayload): Promise<EnvVaultSetLayerResponse> {
    return firstValueFrom(
      this.http.post<EnvVaultSetLayerResponse>(
        `/api/workspaces/${encodeURIComponent(wsId)}/env/set`,
        payload,
      ),
    );
  }

  deleteEnvVar(wsId: string, payload: EnvVaultDeleteVarPayload): Promise<EnvVaultDeleteVarResponse> {
    const params = new URLSearchParams({ key: payload.key });
    const fileName = payload.fileName?.trim() || payload.targetFile?.trim();
    if (fileName) {
      params.set('fileName', fileName);
    }
    if (payload.layerId?.trim()) {
      params.set('layerId', payload.layerId.trim());
    }
    return firstValueFrom(
      this.http.delete<EnvVaultDeleteVarResponse>(
        `/api/workspaces/${encodeURIComponent(wsId)}/env/var?${params.toString()}`,
        { body: payload },
      ),
    );
  }

  syncToExample(wsId: string, layerId?: string): Promise<EnvVaultSyncExampleResponse> {
    const body = layerId?.trim() ? { layerId: layerId.trim() } : {};
    return firstValueFrom(
      this.http.post<EnvVaultSyncExampleResponse>(
        `/api/workspaces/${encodeURIComponent(wsId)}/env/sync-example`,
        body,
      ),
    );
  }

  // --- API Studio ---

  getAPIStudioState(wsId: string): Promise<DeepAPIStudioState> {
    return firstValueFrom(
      this.http.get<DeepAPIStudioState>(
        `/api/workspaces/${encodeURIComponent(wsId)}/api-studio/state`,
      ),
    );
  }

  executeAPIRequest(wsId: string, payload: DeepAPIExecuteRequest): Promise<APIExecuteResponse> {
    return firstValueFrom(
      this.http.post<APIExecuteResponse>(
        `/api/workspaces/${encodeURIComponent(wsId)}/api-studio/execute`,
        payload,
      ),
    );
  }

  saveAPIRequest(
    wsId: string,
    payload: Partial<DeepSavedAPIRequest>,
  ): Promise<{ request: DeepSavedAPIRequest }> {
    return firstValueFrom(
      this.http.post<{ request: DeepSavedAPIRequest }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/api-studio/saved`,
        payload,
      ),
    );
  }

  listEnvironments(wsId: string): Promise<{ environments: APIEnvironment[] }> {
    return firstValueFrom(
      this.http.get<{ environments: APIEnvironment[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/api-studio/environments`,
      ),
    );
  }

  saveEnvironment(
    wsId: string,
    env: Partial<APIEnvironment> & { name: string; variables: Record<string, string> },
  ): Promise<{ environment: APIEnvironment }> {
    const id = env.id?.trim();
    if (id) {
      return firstValueFrom(
        this.http.put<{ environment: APIEnvironment }>(
          `/api/workspaces/${encodeURIComponent(wsId)}/api-studio/environments/${encodeURIComponent(id)}`,
          { ...env, id },
        ),
      );
    }
    return firstValueFrom(
      this.http.post<{ environment: APIEnvironment }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/api-studio/environments`,
        env,
      ),
    );
  }

  deleteEnvironment(wsId: string, envId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/api-studio/environments/${encodeURIComponent(envId)}`,
      ),
    );
  }

  exportCurl(wsId: string, req: DeepAPIExecuteRequest): Promise<{ curl: string }> {
    return firstValueFrom(
      this.http.post<{ curl: string }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/api-studio/export-curl`,
        req,
      ),
    );
  }

  // --- Browser Scenarios ---

  listScenarios(wsId: string): Promise<{ scenarios: BrowserTestScenario[] }> {
    return firstValueFrom(
      this.http.get<{ scenarios: BrowserTestScenario[] }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/browser/scenarios`,
      ),
    );
  }

  saveScenario(
    wsId: string,
    scenario: Partial<BrowserTestScenario> & {
      name: string;
      baseUrl: string;
      steps: BrowserTestScenario['steps'];
    },
  ): Promise<{ scenario: BrowserTestScenario }> {
    return firstValueFrom(
      this.http.post<{ scenario: BrowserTestScenario }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/browser/scenarios`,
        scenario,
      ),
    );
  }

  deleteScenario(wsId: string, scenarioId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(
        `/api/workspaces/${encodeURIComponent(wsId)}/browser/scenarios/${encodeURIComponent(scenarioId)}`,
      ),
    );
  }

  // --- Kubernetes Deep Ops ---

  switchContext(context: string): Promise<K8sSwitchContextResponse> {
    return firstValueFrom(
      this.http.post<K8sSwitchContextResponse>('/api/k8s/context', { context }),
    );
  }

  listWorkloads(context?: string, namespace?: string): Promise<K8sWorkloadList> {
    const params = new URLSearchParams();
    if (context?.trim()) params.set('context', context.trim());
    if (namespace?.trim()) params.set('namespace', namespace.trim());
    const qs = params.toString();
    return firstValueFrom(
      this.http.get<K8sWorkloadList>(`/api/k8s/workloads${qs ? '?' + qs : ''}`),
    );
  }

  describeResource(
    kind: string,
    namespace: string,
    name: string,
    context?: string,
  ): Promise<K8sDescribeResponse> {
    const params = new URLSearchParams({ kind, name });
    if (namespace?.trim()) params.set('namespace', namespace.trim());
    if (context?.trim()) params.set('context', context.trim());
    return firstValueFrom(
      this.http.get<K8sDescribeResponse>(`/api/k8s/describe?${params.toString()}`),
    );
  }

  getResourceYAML(
    kind: string,
    namespace: string,
    name: string,
    context?: string,
  ): Promise<K8sYAMLResponse> {
    const params = new URLSearchParams({ kind, name });
    if (namespace?.trim()) params.set('namespace', namespace.trim());
    if (context?.trim()) params.set('context', context.trim());
    return firstValueFrom(
      this.http.get<K8sYAMLResponse>(`/api/k8s/yaml?${params.toString()}`),
    );
  }

  getPodLogsOptions(
    namespace: string,
    pod: string,
    opts: K8sPodLogsOptions = {},
  ): Promise<DeepK8sPodLogs> {
    const params = new URLSearchParams({ namespace, pod });
    if (opts.context?.trim()) params.set('context', opts.context.trim());
    if (opts.container?.trim()) params.set('container', opts.container.trim());
    if (opts.previous) params.set('previous', 'true');
    if (opts.tail && opts.tail > 0) params.set('tail', String(opts.tail));
    return firstValueFrom(
      this.http.get<DeepK8sPodLogs>(`/api/k8s/logs?${params.toString()}`),
    );
  }

  rolloutRestart(namespace: string, name: string, context?: string): Promise<K8sActionResponse> {
    return firstValueFrom(
      this.http.post<K8sActionResponse>('/api/k8s/rollout-restart', {
        namespace,
        name,
        ...(context?.trim() ? { context: context.trim() } : {}),
      }),
    );
  }

  scaleDeployment(
    namespace: string,
    name: string,
    replicas: number,
    context?: string,
  ): Promise<K8sActionResponse> {
    return firstValueFrom(
      this.http.post<K8sActionResponse>('/api/k8s/scale', {
        namespace,
        name,
        replicas,
        ...(context?.trim() ? { context: context.trim() } : {}),
      }),
    );
  }

  deletePod(namespace: string, name: string, context?: string): Promise<K8sActionResponse> {
    return firstValueFrom(
      this.http.post<K8sActionResponse>('/api/k8s/pods/delete', {
        namespace,
        name,
        ...(context?.trim() ? { context: context.trim() } : {}),
      }),
    );
  }

  setK8sTransport(sshHostId: string): Promise<K8sTransportResponse> {
    return firstValueFrom(
      this.http.post<K8sTransportResponse>('/api/k8s/transport', { sshHostId }),
    );
  }

  listK8sNodes(context?: string): Promise<{ nodes: K8sNodeInfo[] }> {
    const qs = context?.trim() ? `?context=${encodeURIComponent(context.trim())}` : '';
    return firstValueFrom(this.http.get<{ nodes: K8sNodeInfo[] }>(`/api/k8s/nodes${qs}`));
  }

  createK8sNamespace(
    name: string,
    labels?: Record<string, string>,
  ): Promise<K8sCreateNamespaceResponse> {
    return firstValueFrom(
      this.http.post<K8sCreateNamespaceResponse>('/api/k8s/namespaces', {
        name,
        ...(labels ? { labels } : {}),
      }),
    );
  }

  execKubectl(
    command: string,
    namespace?: string,
    sshHostId?: string,
  ): Promise<K8sExecResult> {
    return firstValueFrom(
      this.http.post<K8sExecResult>('/api/k8s/exec', {
        command,
        ...(namespace?.trim() ? { namespace: namespace.trim() } : {}),
        ...(sshHostId?.trim() ? { sshHostId: sshHostId.trim() } : {}),
      }),
    );
  }

  // --- SSH Deep Ops ---

  resetHostKey(hostId: string): Promise<SSHResetHostKeyResponse> {
    return firstValueFrom(
      this.http.post<SSHResetHostKeyResponse>(
        `/api/ssh/hosts/${encodeURIComponent(hostId)}/reset-host-key`,
        {},
      ),
    );
  }
}
