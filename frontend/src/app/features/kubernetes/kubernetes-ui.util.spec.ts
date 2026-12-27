import { describe, expect, it } from 'vitest';
import type {
  DeepK8sPodInfo,
  K8sDeploymentInfo,
} from '../../core/devops-deep-api.service';
import {
  DEFAULT_PROTECTED_NAMESPACES,
  INSPECTOR_MODE_OPTIONS,
  buildViewTabOptions,
  deploymentStatus,
  isBadRequestError,
  isK8sInspectorMode,
  isK8sViewTab,
  isMutatingKubectlCommand,
  isSamePod,
  parseProtectedNamespaces,
  podKey,
  podPhaseStatus,
  prependConsoleHistory,
  resolveConfiguredTestNamespace,
  resolveEffectiveTestNamespace,
  resourceKey,
  resourceKindLabel,
} from './kubernetes-ui.util';

const samplePod = (overrides: Partial<DeepK8sPodInfo> = {}): DeepK8sPodInfo => ({
  namespace: 'prod',
  name: 'api-0',
  phase: 'Running',
  ready: '1/1',
  restarts: 0,
  node: 'node-1',
  ...overrides,
});

const sampleDeployment = (overrides: Partial<K8sDeploymentInfo> = {}): K8sDeploymentInfo => ({
  namespace: 'prod',
  name: 'api',
  ready: 2,
  desired: 2,
  updated: 2,
  available: 2,
  ...overrides,
});

describe('kubernetes-ui.util', () => {
  it('exposes inspector mode options and view tab options with counts', () => {
    expect(INSPECTOR_MODE_OPTIONS).toEqual([
      { value: 'describe', label: 'Describe' },
      { value: 'yaml', label: 'YAML' },
    ]);
    expect(buildViewTabOptions(4, 9, 2)).toEqual([
      { value: 'pods', label: 'Pods (4)' },
      { value: 'workloads', label: 'Workloads (9)' },
      { value: 'nodes', label: 'Nodes (2)' },
      { value: 'console', label: 'kubectl Konsole' },
    ]);
  });

  it('validates view tab and inspector mode type guards', () => {
    expect(isK8sViewTab('pods')).toBe(true);
    expect(isK8sViewTab('workloads')).toBe(true);
    expect(isK8sViewTab('nodes')).toBe(true);
    expect(isK8sViewTab('console')).toBe(true);
    expect(isK8sViewTab('secrets')).toBe(false);

    expect(isK8sInspectorMode('describe')).toBe(true);
    expect(isK8sInspectorMode('yaml')).toBe(true);
    expect(isK8sInspectorMode('json')).toBe(false);
  });

  it('resolves configured and effective test namespaces', () => {
    expect(resolveConfiguredTestNamespace('')).toBe('sandbox');
    expect(resolveConfiguredTestNamespace('   ')).toBe('sandbox');
    expect(resolveConfiguredTestNamespace('  Dev-Test ')).toBe('dev-test');

    expect(resolveEffectiveTestNamespace('staging', 'sandbox', ['default', 'staging'])).toBe(
      'staging',
    );
    expect(resolveEffectiveTestNamespace('_all', 'Sandbox', ['default', 'sandbox'])).toBe(
      'sandbox',
    );
    expect(resolveEffectiveTestNamespace('_all', 'sandbox', ['default', 'kube-system'])).toBe(
      'default',
    );
  });

  it('parses comma-separated protected namespaces cleanly', () => {
    expect(parseProtectedNamespaces(DEFAULT_PROTECTED_NAMESPACES)).toEqual([
      'kube-system',
      'kube-public',
      'kube-node-lease',
      'default',
      'ingress-nginx',
      'cert-manager',
    ]);
    expect(parseProtectedNamespaces(' prod , , staging ,')).toEqual(['prod', 'staging']);
    expect(parseProtectedNamespaces('   ')).toEqual([]);
  });

  it('detects mutating kubectl commands and deduplicates console history', () => {
    expect(isMutatingKubectlCommand('get pods -o wide')).toBe(false);
    expect(isMutatingKubectlCommand('describe pod api-0')).toBe(false);
    expect(isMutatingKubectlCommand('run test-nginx --image=nginx:alpine')).toBe(true);
    expect(isMutatingKubectlCommand('SCALE deployment/api --replicas=3')).toBe(true);
    expect(isMutatingKubectlCommand('delete pod api-0')).toBe(true);
    expect(isMutatingKubectlCommand('rollout restart deployment/api')).toBe(true);
    expect(isMutatingKubectlCommand('apply -f app.yaml')).toBe(true);
    expect(isMutatingKubectlCommand('create namespace sandbox')).toBe(true);

    expect(prependConsoleHistory(['get pods', 'get nodes', 'get svc'], 'get nodes')).toEqual([
      'get nodes',
      'get pods',
      'get svc',
    ]);
    expect(prependConsoleHistory(['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'], 'i')).toEqual([
      'i',
      'a',
      'b',
      'c',
      'd',
      'e',
      'f',
      'g',
    ]);
  });

  it('detects HTTP 400 bad request errors safely', () => {
    expect(isBadRequestError({ status: 400 })).toBe(true);
    expect(isBadRequestError({ status: 500 })).toBe(false);
    expect(isBadRequestError(null)).toBe(false);
    expect(isBadRequestError('bad request')).toBe(false);
  });

  it('computes pod/resource keys, equality, and kind labels', () => {
    const a = samplePod({ namespace: 'app', name: 'web-1' });
    const b = samplePod({ namespace: 'app', name: 'web-1' });
    const c = samplePod({ namespace: 'app', name: 'web-2' });

    expect(podKey(a)).toBe('app/web-1');
    expect(resourceKey('app', 'web')).toBe('app/web');
    expect(isSamePod(a, b)).toBe(true);
    expect(isSamePod(a, c)).toBe(false);
    expect(isSamePod(null, a)).toBe(false);

    expect(resourceKindLabel('pod')).toBe('Pod');
    expect(resourceKindLabel('deployment')).toBe('Deployment');
    expect(resourceKindLabel('service')).toBe('Service');
    expect(resourceKindLabel('ingress')).toBe('Ingress');
  });

  it('maps deployment replica states to badge statuses', () => {
    expect(deploymentStatus(sampleDeployment({ ready: 0, desired: 0 }))).toBe('neutral');
    expect(deploymentStatus(sampleDeployment({ ready: 2, desired: 2 }))).toBe('success');
    expect(deploymentStatus(sampleDeployment({ ready: 3, desired: 2 }))).toBe('success');
    expect(deploymentStatus(sampleDeployment({ ready: 1, desired: 2 }))).toBe('warning');
    expect(deploymentStatus(sampleDeployment({ ready: 0, desired: 2 }))).toBe('danger');
  });

  it('maps pod phases and container failure states to badge statuses', () => {
    expect(podPhaseStatus('')).toBe('neutral');
    expect(podPhaseStatus('   ')).toBe('neutral');
    expect(podPhaseStatus('Running')).toBe('success');
    expect(podPhaseStatus('Succeeded')).toBe('success');
    expect(podPhaseStatus('Completed')).toBe('success');
    expect(podPhaseStatus('Pending')).toBe('warning');
    expect(podPhaseStatus('Terminating')).toBe('warning');
    expect(podPhaseStatus('ContainerCreating')).toBe('warning');
    expect(podPhaseStatus('PodInitializing')).toBe('warning');
    expect(podPhaseStatus('Init:0/2')).toBe('warning');
    expect(podPhaseStatus('CrashLoopBackOff')).toBe('danger');
    expect(podPhaseStatus('OOMKilled')).toBe('danger');
    expect(podPhaseStatus('ImagePullBackOff')).toBe('danger');
    expect(podPhaseStatus('ErrImagePull')).toBe('danger');
    expect(podPhaseStatus('CreateContainerConfigError')).toBe('danger');
    expect(podPhaseStatus('CreateContainerError')).toBe('danger');
    expect(podPhaseStatus('InvalidImageName')).toBe('danger');
    expect(podPhaseStatus('RunContainerError')).toBe('danger');
    expect(podPhaseStatus('Error (ExitCode 1)')).toBe('danger');
    expect(podPhaseStatus('Failed')).toBe('danger');
    expect(podPhaseStatus('Evicted')).toBe('danger');
    expect(podPhaseStatus('NodeLost')).toBe('danger');
    expect(podPhaseStatus('Unknown')).toBe('danger');
    expect(podPhaseStatus('UnexpectedState')).toBe('danger');
  });
});
