import { ZBadgeStatus } from 'zenit-ui';
import {
  DBAccessMode,
  EnvDatabaseConfig,
  EnvHealthProbeResult,
  EnvKind,
  EnvKnowledgeCategory,
  EnvResourceLink,
  EnvSQLSnippet,
} from '../../core/environments.models';

export type StudioTab = 'overview' | 'k8s' | 'browser' | 'database' | 'knowledge';

export interface KnowledgeCategoryOption {
  readonly value: EnvKnowledgeCategory;
  readonly label: string;
}

export interface EnvOverviewDraft {
  readonly name: string;
  readonly slug: string;
  readonly kind: EnvKind;
  readonly protected: boolean;
  readonly description: string;
  readonly baseUrl: string;
  readonly healthUrl: string;
  readonly loginUrl: string;
  readonly testRoutesText: string;
  readonly kubeContext: string;
  readonly kubeNamespace: string;
  readonly links: EnvResourceLink[];
}

export const DEFAULT_SQL_QUERY = 'SELECT now() AS server_time, current_database();';

export const KIND_LABELS: Record<EnvKind, string> = {
  prod: 'PROD',
  staging: 'STAGING',
  dev: 'DEV',
  qa: 'QA',
  custom: 'CUSTOM',
};

export const DB_ACCESS_LABELS: Record<DBAccessMode, string> = {
  direct: 'Direct',
  ssh_tunnel: 'SSH-Tunnel',
  ssh_k8s_exec: 'K8s über SSH',
};

export const LINK_KIND_LABELS: Record<string, string> = {
  repo: 'Repository',
  git_repo: 'Git-Repo',
  layer: 'Workspace-Ebene',
  ssh: 'SSH-Host',
  ssh_host: 'SSH-Host',
  k8s: 'Kubernetes',
  k8s_namespace: 'Kubernetes-Namespace',
  k8s_service: 'Kubernetes-Service',
  k8s_deployment: 'Kubernetes-Deployment',
  k8s_ingress: 'Kubernetes-Ingress',
  k8s_pod: 'Kubernetes-Pod',
  url: 'Web-URL',
  web: 'Web-URL',
  monitoring: 'Monitoring',
  database: 'Datenbank',
  db: 'Datenbank',
  postgres: 'PostgreSQL',
  environment: 'Umgebung',
  custom: 'Sonstiges',
};

const LINK_KIND_TOKEN_MAP: Record<string, string> = {
  k8s: 'Kubernetes',
  ssh: 'SSH',
  git: 'Git',
  db: 'DB',
  url: 'URL',
  api: 'API',
  ui: 'UI',
  sql: 'SQL',
};

export const KNOWLEDGE_CATEGORIES: readonly KnowledgeCategoryOption[] = [
  { value: 'auth', label: 'Auth & Login' },
  { value: 'architecture', label: 'Architektur' },
  { value: 'database', label: 'Datenbank' },
  { value: 'testing', label: 'Testing & QA' },
  { value: 'incident', label: 'Incident & Ops' },
  { value: 'general', label: 'Allgemein' },
];

export const KNOWLEDGE_CATEGORY_LABELS: Record<string, string> = {
  auth: 'Auth & Login',
  architecture: 'Architektur',
  database: 'Datenbank',
  testing: 'Testing & QA',
  incident: 'Incident & Ops',
  general: 'Allgemein',
};

export function defaultDbConfig(): EnvDatabaseConfig {
  return {
    enabled: false,
    engine: 'postgres',
    accessMode: 'direct',
    sshHostId: '',
    host: 'localhost',
    port: 5432,
    database: '',
    username: 'postgres',
    password: '',
    sslMode: 'prefer',
    readOnly: true,
    k8sService: '',
    k8sPodSelector: 'app=postgres',
    k8sContainer: '',
    notes: '',
  };
}

export function makeClientId(prefix: string): string {
  return `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`;
}

export function slugifyEnvironmentName(val: string): string {
  return val
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

export function parseTestRoutesText(raw: string): string[] {
  return raw
    .split(/[\n,]+/)
    .map((r) => r.trim())
    .filter(Boolean);
}

export function parseKnowledgeTags(raw: string): string[] {
  return raw
    .split(',')
    .map((t) => t.trim())
    .filter(Boolean);
}

export function healthBadgeText(res: EnvHealthProbeResult): string {
  if (res.ok) {
    const status = res.statusCode
      ? `${res.statusCode} ${res.statusText || 'OK'}`.trim()
      : 'OK';
    return `${status} · ${res.latencyMs} ms`;
  }
  if (res.statusCode > 0) {
    const status = `${res.statusCode} ${res.statusText || 'Fehler'}`.trim();
    return res.latencyMs > 0 ? `${status} · ${res.latencyMs} ms` : status;
  }
  return res.error ? `Fehler: ${res.error.slice(0, 48)}` : 'Nicht erreichbar';
}

export function kindLabel(kind: EnvKind): string {
  return KIND_LABELS[kind] ?? kind.toUpperCase();
}

export function kindBadgeStatus(kind: EnvKind): ZBadgeStatus {
  switch (kind) {
    case 'prod':
      return 'danger';
    case 'dev':
      return 'success';
    case 'staging':
      return 'info';
    case 'qa':
      return 'warning';
    default:
      return 'neutral';
  }
}

export function dbAccessLabel(mode: DBAccessMode): string {
  return DB_ACCESS_LABELS[mode] ?? mode;
}

export function formatLinkKind(kind: string): string {
  const raw = (kind ?? '').trim();
  if (!raw) return 'Verknüpfung';
  const key = raw.toLowerCase();
  if (LINK_KIND_LABELS[key]) {
    return LINK_KIND_LABELS[key];
  }
  return key
    .split(/[_-]+/)
    .filter(Boolean)
    .map((part) => LINK_KIND_TOKEN_MAP[part] ?? part.charAt(0).toUpperCase() + part.slice(1))
    .join('-');
}

export function knowledgeCategoryLabel(cat: string): string {
  return KNOWLEDGE_CATEGORY_LABELS[cat] ?? cat;
}

export function sourceBadgeStatus(source: string): ZBadgeStatus {
  switch (source) {
    case 'agent':
      return 'info';
    case 'browser':
      return 'warning';
    default:
      return 'neutral';
  }
}

export function podPhaseStatus(phase: string): ZBadgeStatus {
  const p = (phase || '').toLowerCase();
  if (p === 'running' || p === 'succeeded') return 'success';
  if (p === 'pending') return 'warning';
  return 'danger';
}

export function findingSeverityStatus(sev: string): ZBadgeStatus {
  const s = (sev || '').toLowerCase();
  if (s === 'critical' || s === 'error') return 'danger';
  if (s === 'warning') return 'warning';
  return 'info';
}

export function formatSqlCell(val: unknown): string {
  if (val === null || val === undefined) return 'NULL';
  if (typeof val === 'object') return JSON.stringify(val);
  return String(val);
}

export function isBuiltInSnippet(snippet: EnvSQLSnippet): boolean {
  return Boolean(snippet.builtIn || snippet.builtin || snippet.id.startsWith('builtin'));
}

const SAFE_EXTERNAL_URL_RE = /^https?:\/\//i;

export function safeExternalUrl(raw?: string | null): string | null {
  const trimmed = (raw ?? '').trim();
  if (!trimmed || !SAFE_EXTERNAL_URL_RE.test(trimmed)) {
    return null;
  }
  try {
    const parsed = new URL(trimmed);
    return parsed.protocol === 'http:' || parsed.protocol === 'https:' ? trimmed : null;
  } catch {
    return null;
  }
}
