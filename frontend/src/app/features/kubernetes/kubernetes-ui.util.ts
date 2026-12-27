import type { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import type {
  DeepK8sPodInfo,
  K8sDeploymentInfo,
} from '../../core/devops-deep-api.service';

export type K8sViewTab = 'pods' | 'workloads' | 'nodes' | 'console';
export type K8sResourceKind = 'pod' | 'deployment' | 'service' | 'ingress';
export type K8sInspectorMode = 'describe' | 'yaml';

export interface K8sInspectorTarget {
  kind: K8sResourceKind;
  namespace: string;
  name: string;
}

export interface K8sInspectorOpenEvent {
  kind: K8sResourceKind;
  namespace: string;
  name: string;
  mode: K8sInspectorMode;
}

export interface K8sScaleDeploymentEvent {
  dep: K8sDeploymentInfo;
  replicas: number;
}

export const DEFAULT_PROTECTED_NAMESPACES =
  'kube-system, kube-public, kube-node-lease, default, ingress-nginx, cert-manager';

export const DEFAULT_TEST_NAMESPACE = 'sandbox';
export const DEFAULT_CONSOLE_COMMAND = 'get pods -n sandbox -o wide';
export const MAX_CONSOLE_HISTORY = 8;

export const INSPECTOR_MODE_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'describe', label: 'Describe' },
  { value: 'yaml', label: 'YAML' },
];

export function isK8sViewTab(value: string): value is K8sViewTab {
  return value === 'pods' || value === 'workloads' || value === 'nodes' || value === 'console';
}

export function isK8sInspectorMode(value: string): value is K8sInspectorMode {
  return value === 'describe' || value === 'yaml';
}

export function buildViewTabOptions(
  podsCount: number,
  workloadsCount: number,
  nodesCount: number,
): readonly ZSegmentOption[] {
  return [
    { value: 'pods', label: `Pods (${podsCount})` },
    { value: 'workloads', label: `Workloads (${workloadsCount})` },
    { value: 'nodes', label: `Nodes (${nodesCount})` },
    { value: 'console', label: 'kubectl Konsole' },
  ];
}

export function resolveConfiguredTestNamespace(text: string): string {
  return (text ?? '').trim().toLowerCase() || DEFAULT_TEST_NAMESPACE;
}

export function parseProtectedNamespaces(text: string): string[] {
  return (text ?? '')
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

export function resolveEffectiveTestNamespace(
  selectedNamespace: string,
  testNamespaceText: string,
  availableNamespaces: readonly string[],
): string {
  if (selectedNamespace && selectedNamespace !== '_all') {
    return selectedNamespace;
  }
  const configured = resolveConfiguredTestNamespace(testNamespaceText);
  return availableNamespaces.includes(configured) ? configured : 'default';
}

export function isMutatingKubectlCommand(cmd: string): boolean {
  return /\b(create|delete|run|scale|apply|rollout)\b/i.test(cmd);
}

export function prependConsoleHistory(
  history: readonly string[],
  cmd: string,
  max: number = MAX_CONSOLE_HISTORY,
): string[] {
  return [cmd, ...history.filter((c) => c !== cmd)].slice(0, max);
}

export function isBadRequestError(err: unknown): boolean {
  return typeof err === 'object' && err !== null && (err as { status?: number }).status === 400;
}

export function podKey(pod: DeepK8sPodInfo): string {
  return `${pod.namespace}/${pod.name}`;
}

export function resourceKey(namespace: string, name: string): string {
  return `${namespace}/${name}`;
}

export function isSamePod(a: DeepK8sPodInfo | null, b: DeepK8sPodInfo): boolean {
  return !!a && a.namespace === b.namespace && a.name === b.name;
}

export function resourceKindLabel(kind: K8sResourceKind): string {
  switch (kind) {
    case 'pod':
      return 'Pod';
    case 'deployment':
      return 'Deployment';
    case 'service':
      return 'Service';
    case 'ingress':
      return 'Ingress';
  }
}

export function deploymentStatus(dep: K8sDeploymentInfo): ZBadgeStatus {
  if (dep.desired === 0) return 'neutral';
  if (dep.ready >= dep.desired) return 'success';
  if (dep.ready > 0) return 'warning';
  return 'danger';
}

export function podPhaseStatus(phase: string): ZBadgeStatus {
  const raw = (phase ?? '').trim();
  const lower = raw.toLowerCase();
  if (!raw) return 'neutral';

  if (lower === 'running' || lower === 'succeeded' || lower === 'completed') {
    return 'success';
  }

  if (
    lower.includes('crashloopbackoff') ||
    lower.includes('oomkilled') ||
    lower.includes('imagepullbackoff') ||
    lower.includes('errimagepull') ||
    lower.includes('createcontainerconfigerror') ||
    lower.includes('createcontainererror') ||
    lower.includes('invalidimagename') ||
    lower.includes('runcontainererror') ||
    lower.includes('exitcode') ||
    lower.includes('error') ||
    lower.includes('failed') ||
    lower.includes('evicted') ||
    lower.includes('nodelost') ||
    lower === 'unknown'
  ) {
    return 'danger';
  }

  if (
    lower === 'pending' ||
    lower === 'terminating' ||
    lower.includes('creating') ||
    lower.includes('initializing') ||
    lower.startsWith('init:')
  ) {
    return 'warning';
  }

  return 'danger';
}
