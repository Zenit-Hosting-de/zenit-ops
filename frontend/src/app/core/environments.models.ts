import { BrowserPageAuditReport, K8sPodInfo } from './models';
import {
  K8sDeploymentInfo,
  K8sIngressInfo,
  K8sServiceInfo,
} from './devops-deep-api.service';

export type EnvKind = 'prod' | 'staging' | 'dev' | 'qa' | 'custom';

export type DBAccessMode = 'direct' | 'ssh_tunnel' | 'ssh_k8s_exec';

export type EnvKnowledgeCategory =
  | 'auth'
  | 'architecture'
  | 'database'
  | 'testing'
  | 'incident'
  | 'general';

export type EnvResourceLinkKind =
  | 'repo'
  | 'layer'
  | 'ssh'
  | 'k8s_service'
  | 'url'
  | 'database'
  | 'environment'
  | 'custom';

export interface EnvCredential {
  id: string;
  label: string;
  role?: string;
  username: string;
  password?: string;
  hasPassword?: boolean;
  loginUrl?: string;
  context?: string;
  notes?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface EnvKnowledgeEntry {
  id: string;
  category: EnvKnowledgeCategory | string;
  title: string;
  content: string;
  tags?: string[];
  source?: 'user' | 'agent' | 'browser' | string;
  createdAt?: string;
  updatedAt?: string;
}

export interface EnvDatabaseConfig {
  enabled: boolean;
  engine?: string;
  accessMode: DBAccessMode;
  sshHostId?: string;
  host?: string;
  port?: number;
  database?: string;
  username?: string;
  password?: string;
  hasPassword?: boolean;
  sslMode?: string;
  readOnly?: boolean;
  kubeNamespace?: string;
  kubeService?: string;
  kubePodSelector?: string;
  kubeContainer?: string;
  notes?: string;
}

export interface EnvResourceLink {
  id: string;
  kind: EnvResourceLinkKind | string;
  label: string;
  target: string;
  url?: string;
  notes?: string;
}

export interface Environment {
  id: string;
  workspaceId: string;
  name: string;
  slug: string;
  kind: EnvKind;
  protected: boolean;
  description?: string;
  baseUrl?: string;
  healthUrl?: string;
  loginUrl?: string;
  testRoutes?: string[];
  kubeContext?: string;
  kubeNamespace?: string;
  credentials?: EnvCredential[];
  database?: EnvDatabaseConfig;
  links?: EnvResourceLink[];
  knowledge?: EnvKnowledgeEntry[];
  tags?: string[];
  createdAt?: string;
  updatedAt?: string;
}

export interface EnvironmentInput {
  name: string;
  slug?: string;
  kind: EnvKind;
  protected?: boolean;
  description?: string;
  baseUrl?: string;
  healthUrl?: string;
  loginUrl?: string;
  testRoutes?: string[];
  kubeContext?: string;
  kubeNamespace?: string;
  credentials?: EnvCredential[];
  database?: EnvDatabaseConfig;
  links?: EnvResourceLink[];
  knowledge?: EnvKnowledgeEntry[];
  tags?: string[];
}

export interface EnvironmentPresetRequest {
  projectName?: string;
  prodNamespace?: string;
  devNamespace?: string;
  prodUrl?: string;
  devUrl?: string;
}

export interface EnvironmentK8sSnapshot {
  namespace: string;
  kubeContext: string;
  pods: K8sPodInfo[];
  deployments: K8sDeploymentInfo[];
  services: K8sServiceInfo[];
  ingresses: K8sIngressInfo[];
  error?: string;
}

export interface DBTableColumnInfo {
  name: string;
  type: string;
  nullable?: boolean;
}

export interface DBTableInfo {
  schema?: string;
  name: string;
  type?: string;
  rowEstimate?: number;
  sizeBytes?: number;
  sizePretty?: string;
  columns?: DBTableColumnInfo[];
}

export interface DBTablesResponse {
  tables: DBTableInfo[];
  accessPath: string;
  error?: string;
}

export interface DBQueryRequest {
  query: string;
  maxRows?: number;
}

export interface DBQueryResult {
  ok: boolean;
  accessPath?: string;
  columns?: string[];
  rows?: unknown[][];
  rowCount?: number;
  durationMs?: number;
  truncated?: boolean;
  rawOutput?: string;
  error?: string;
}

export interface EnvKnowledgeCreateRequest {
  category: EnvKnowledgeCategory | string;
  title: string;
  content: string;
  tags?: string[];
}

export interface EnvBrowserTestRequest {
  mode?: 'audit' | 'ai_qa';
  url?: string;
  credentialId?: string;
  instructions?: string;
  provider?: string;
}

export interface EnvBrowserTestResult {
  mode: 'audit' | 'ai_qa' | string;
  status: string;
  jobId?: string;
  auditReport?: BrowserPageAuditReport;
  message?: string;
}

export interface EnvHealthProbeResult {
  ok: boolean;
  url: string;
  statusCode: number;
  statusText: string;
  latencyMs: number;
  finalUrl?: string;
  error?: string;
  checkedAt: string;
}

export interface EnvPodLogsResult {
  namespace: string;
  podName: string;
  tail: number;
  logs: string;
  error?: string;
}

export interface EnvSQLSnippet {
  id: string;
  name: string;
  description?: string;
  query: string;
  category?: string;
  builtIn?: boolean;
  builtin?: boolean;
  createdAt?: string;
}

export interface EnvSQLSnippetCreateRequest {
  name: string;
  description?: string;
  query: string;
  category?: string;
}
