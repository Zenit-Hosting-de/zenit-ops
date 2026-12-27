import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { type WritableSignal, signal } from '@angular/core';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  DeepK8sPodInfo,
  K8sDeploymentInfo,
  K8sDescribeResponse,
  K8sIngressInfo,
  K8sNodeInfo,
  K8sServiceInfo,
  K8sWorkloadList,
  K8sYAMLResponse,
} from '../../core/devops-deep-api.service';
import type { K8sOverview, LayerConfig, SSHHost, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import type { K8sInspectorOpenEvent } from './kubernetes-ui.util';
import { KubernetesComponent } from './kubernetes.component';

interface MockWorkstationStateService {
  readonly workspaces: WritableSignal<Workspace[]>;
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly selectWorkspace: ReturnType<typeof vi.fn<(id: string) => void>>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
}

interface MockToast {
  readonly success: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string) => number>>;
}

interface MockRouter {
  readonly navigate: ReturnType<typeof vi.fn<(commands: string[]) => Promise<boolean>>>;
}

interface InitClusterOptions {
  readonly hosts?: SSHHost[];
  readonly overview?: K8sOverview;
  readonly namespaces?: string[];
  readonly pods?: DeepK8sPodInfo[];
  readonly workloads?: K8sWorkloadList;
  readonly nodes?: K8sNodeInfo[];
}

function makeLayer(id: string, name: string): LayerConfig {
  return {
    id,
    name,
    path: `/srv/${id}`,
    triggers: [id],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  };
}

function makeWorkspace(id: string, name: string, layers: LayerConfig[] = []): Workspace {
  return {
    id,
    name,
    path: `/srv/${id}`,
    group: 'platform',
    defaultProvider: 'claude',
    createdAt: '2026-12-27T09:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: false,
    layers,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
  };
}

function makeSSHHost(overrides: Partial<SSHHost> = {}): SSHHost {
  return {
    id: 'ssh-1',
    name: 'eu-control-plane',
    host: '10.0.0.10',
    port: 22,
    user: 'ops',
    keyPath: '/home/ops/.ssh/id_ed25519',
    createdAt: '2026-12-27T09:00:00.000Z',
    ...overrides,
  };
}

function makeOverview(overrides: Partial<K8sOverview> = {}): K8sOverview {
  return {
    kubeconfigPath: '/home/ops/.kube/config',
    kubeconfigFound: true,
    currentContext: 'prod-eu',
    contexts: [
      {
        name: 'prod-eu',
        cluster: 'eu-cluster',
        server: 'https://k8s.eu.example:6443',
        namespace: 'prod',
        current: true,
      },
      {
        name: 'staging-eu',
        cluster: 'eu-staging',
        server: 'https://staging.eu.example:6443',
        namespace: 'sandbox',
        current: false,
      },
    ],
    kubectlAvailable: true,
    kubectlVersion: 'v1.31.2',
    transport: 'local',
    ...overrides,
  };
}

function makePod(overrides: Partial<DeepK8sPodInfo> = {}): DeepK8sPodInfo {
  return {
    name: 'api-0',
    namespace: 'prod',
    phase: 'Running',
    ready: '1/1',
    restarts: 0,
    node: 'node-1',
    containers: ['api'],
    ...overrides,
  };
}

function makeDeployment(overrides: Partial<K8sDeploymentInfo> = {}): K8sDeploymentInfo {
  return {
    name: 'api',
    namespace: 'prod',
    ready: 2,
    desired: 2,
    available: 2,
    updated: 2,
    ...overrides,
  };
}

function makeService(overrides: Partial<K8sServiceInfo> = {}): K8sServiceInfo {
  return {
    name: 'api-svc',
    namespace: 'prod',
    type: 'ClusterIP',
    clusterIP: '10.96.0.10',
    ports: ['80/TCP'],
    ...overrides,
  };
}

function makeIngress(overrides: Partial<K8sIngressInfo> = {}): K8sIngressInfo {
  return {
    name: 'api-ing',
    namespace: 'prod',
    className: 'nginx',
    hosts: ['api.example.test'],
    ...overrides,
  };
}

function makeWorkloads(overrides: Partial<K8sWorkloadList> = {}): K8sWorkloadList {
  return {
    namespace: '_all',
    deployments: [makeDeployment()],
    services: [makeService()],
    ingresses: [makeIngress()],
    ...overrides,
  };
}

function makeNode(overrides: Partial<K8sNodeInfo> = {}): K8sNodeInfo {
  return {
    name: 'node-1',
    status: 'Ready',
    roles: ['control-plane'],
    version: 'v1.31.2',
    internalIP: '10.0.0.10',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('KubernetesComponent', () => {
  let fixture: ComponentFixture<KubernetesComponent>;
  let component: KubernetesComponent;
  let httpMock: HttpTestingController;
  let stateMock: MockWorkstationStateService;
  let toastMock: MockToast;
  let routerMock: MockRouter;

  const backendLayer = makeLayer('backend', 'Backend');
  const frontendLayer = makeLayer('frontend', 'Frontend');
  const primaryWorkspace = makeWorkspace('ws-1', 'Core Platform', [backendLayer]);
  const secondaryWorkspace = makeWorkspace('ws-2', 'Web Console', [frontendLayer]);

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    fixture.nativeElement.querySelector(selector) as T | null;

  const getAllEls = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(fixture.nativeElement.querySelectorAll(selector)) as T[];

  const initCluster = async (options: InitClusterOptions = {}): Promise<void> => {
    const overview = options.overview ?? makeOverview();
    const namespaces = options.namespaces ?? ['default', 'prod', 'sandbox'];
    const pods = options.pods ?? [makePod()];
    const workloads = options.workloads ?? makeWorkloads();
    const nodes = options.nodes ?? [makeNode()];
    const hosts = options.hosts ?? [makeSSHHost()];

    fixture.detectChanges();

    const hostsReq = httpMock.expectOne('/api/ssh/hosts');
    expect(hostsReq.request.method).toBe('GET');
    hostsReq.flush({ hosts });

    const overviewReq = httpMock.expectOne('/api/k8s/overview');
    expect(overviewReq.request.method).toBe('GET');
    overviewReq.flush(overview);

    await flushMicrotasks();

    const ctx = overview.currentContext || overview.contexts[0]?.name || '';
    if (overview.kubectlAvailable && (ctx || overview.transport === 'ssh')) {
      const nsReq = httpMock.expectOne(
        `/api/k8s/namespaces?context=${encodeURIComponent(ctx)}`,
      );
      expect(nsReq.request.method).toBe('GET');
      nsReq.flush({ namespaces });

      await flushMicrotasks();

      const podsReq = httpMock.expectOne(
        `/api/k8s/pods?context=${encodeURIComponent(ctx)}&namespace=_all`,
      );
      const workloadsReq = httpMock.expectOne(
        `/api/k8s/workloads?context=${encodeURIComponent(ctx)}&namespace=_all`,
      );
      const nodesReq = httpMock.expectOne(
        `/api/k8s/nodes?context=${encodeURIComponent(ctx)}`,
      );

      expect(podsReq.request.method).toBe('GET');
      expect(workloadsReq.request.method).toBe('GET');
      expect(nodesReq.request.method).toBe('GET');

      podsReq.flush({ pods });
      workloadsReq.flush(workloads);
      nodesReq.flush({ nodes });

      await flushMicrotasks();
    }

    fixture.detectChanges();
  };

  beforeEach(async () => {
    stateMock = {
      workspaces: signal<Workspace[]>([primaryWorkspace, secondaryWorkspace]),
      selectedWorkspace: signal<Workspace | null>(primaryWorkspace),
      selectWorkspace: vi.fn<(id: string) => void>(),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    };
    toastMock = {
      success: vi.fn<(text: string) => number>().mockReturnValue(1),
      error: vi.fn<(text: string) => number>().mockReturnValue(2),
    };
    routerMock = {
      navigate: vi.fn<(commands: string[]) => Promise<boolean>>().mockResolvedValue(true),
    };

    await TestBed.configureTestingModule({
      imports: [KubernetesComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
        { provide: Router, useValue: routerMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(KubernetesComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('creation and initialization', () => {
    it('creates the component, loads initial cluster resources, and renders default pods view', async () => {
      await initCluster();

      expect(component).toBeTruthy();
      expect(getEl('z-page-header')).not.toBeNull();
      expect(fixture.nativeElement.textContent).toContain('Kubernetes & Workloads');
      expect(component.sshHosts()).toHaveLength(1);
      expect(component.overview()?.currentContext).toBe('prod-eu');
      expect(component.selectedContext()).toBe('prod-eu');
      expect(component.selectedNamespace()).toBe('_all');
      expect(component.namespaces()).toEqual(['default', 'prod', 'sandbox']);
      expect(component.activeView()).toBe('pods');
      expect(component.isRefreshing()).toBe(false);
      expect(getEl('app-k8s-pods-tab')).not.toBeNull();
      expect(getEl('app-k8s-workloads-tab')).toBeNull();
      expect(getEl('app-k8s-inspector-drawer')).toBeNull();
    });

    it('skips resource loading when kubectl is unavailable', async () => {
      await initCluster({
        overview: makeOverview({ kubectlAvailable: false, currentContext: '' }),
      });

      expect(component.selectedContext()).toBe('');
      expect(component.namespaces()).toEqual([]);
      expect(component.pods()).toEqual([]);
      expect(component.nodes()).toEqual([]);
      expect(component.workloads()).toBeNull();
      expect(component.isRefreshing()).toBe(false);
      expect(getEl('app-k8s-pods-tab')).toBeNull();
    });

    it('toggles the available contexts panel', async () => {
      await initCluster();

      const hasContextsPanel = (): boolean =>
        Array.from(fixture.nativeElement.querySelectorAll('z-panel')).some((p) =>
          (p as HTMLElement).textContent?.includes('Verfügbare Cluster & Kontexte'),
        );

      expect(component.showContextsTable()).toBe(false);
      expect(hasContextsPanel()).toBe(false);

      component.toggleContextsTable();
      fixture.detectChanges();

      expect(component.showContextsTable()).toBe(true);
      expect(hasContextsPanel()).toBe(true);

      component.toggleContextsTable();
      fixture.detectChanges();

      expect(component.showContextsTable()).toBe(false);
      expect(hasContextsPanel()).toBe(false);
    });
  });

  describe('view tab switching', () => {
    it('switches rendered tab panels via onViewChange and ignores unknown tab values', async () => {
      await initCluster();

      component.onViewChange('workloads');
      fixture.detectChanges();
      expect(component.activeView()).toBe('workloads');
      expect(getEl('app-k8s-pods-tab')).toBeNull();
      expect(getEl('app-k8s-workloads-tab')).not.toBeNull();
      expect(getEl('app-k8s-nodes-tab')).toBeNull();
      expect(getEl('app-k8s-console-tab')).toBeNull();

      component.onViewChange('nodes');
      fixture.detectChanges();
      expect(component.activeView()).toBe('nodes');
      expect(getEl('app-k8s-nodes-tab')).not.toBeNull();
      expect(getEl('app-k8s-workloads-tab')).toBeNull();

      component.onViewChange('console');
      fixture.detectChanges();
      expect(component.activeView()).toBe('console');
      expect(getEl('app-k8s-console-tab')).not.toBeNull();
      expect(getEl('app-k8s-nodes-tab')).toBeNull();

      component.onViewChange('secrets');
      fixture.detectChanges();
      expect(component.activeView()).toBe('console');
      expect(getEl('app-k8s-console-tab')).not.toBeNull();

      component.onViewChange('pods');
      fixture.detectChanges();
      expect(component.activeView()).toBe('pods');
      expect(getEl('app-k8s-pods-tab')).not.toBeNull();
    });

    it('switches active view when clicking toolbar segment buttons', async () => {
      await initCluster();

      const buttons = getAllEls<HTMLButtonElement>('.k8s-toolbar z-segment button');
      expect(buttons).toHaveLength(4);
      expect(buttons[0]?.getAttribute('aria-pressed')).toBe('true');

      buttons[1]?.click();
      fixture.detectChanges();
      expect(component.activeView()).toBe('workloads');
      expect(buttons[1]?.getAttribute('aria-pressed')).toBe('true');
      expect(getEl('app-k8s-workloads-tab')).not.toBeNull();

      buttons[2]?.click();
      fixture.detectChanges();
      expect(component.activeView()).toBe('nodes');
      expect(getEl('app-k8s-nodes-tab')).not.toBeNull();

      buttons[3]?.click();
      fixture.detectChanges();
      expect(component.activeView()).toBe('console');
      expect(getEl('app-k8s-console-tab')).not.toBeNull();
    });
  });

  describe('inspector drawer open and close', () => {
    it('opens the drawer in describe mode, switches to yaml mode, and ignores invalid modes', async () => {
      await initCluster();

      const describePayload: K8sDescribeResponse = {
        context: 'prod-eu',
        kind: 'pod',
        namespace: 'prod',
        name: 'api-0',
        output: 'Name: api-0\nStatus: Running',
        describe: 'Name: api-0\nStatus: Running',
      };

      component.openInspector('pod', 'prod', 'api-0');
      fixture.detectChanges();

      expect(component.inspectorTarget()).toEqual({ kind: 'pod', namespace: 'prod', name: 'api-0' });
      expect(component.inspectorMode()).toBe('describe');
      expect(component.inspectorLoading()).toBe(true);
      expect(getEl('app-k8s-inspector-drawer')).not.toBeNull();

      const describeReq = httpMock.expectOne(
        '/api/k8s/describe?kind=pod&name=api-0&namespace=prod&context=prod-eu',
      );
      expect(describeReq.request.method).toBe('GET');
      describeReq.flush(describePayload);
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.inspectorLoading()).toBe(false);
      expect(component.inspectorContent()).toBe('Name: api-0\nStatus: Running');
      expect(getEl('pre.k8s-drawer__pre')?.textContent).toContain('Name: api-0');

      component.onInspectorModeChange('json');
      expect(component.inspectorMode()).toBe('describe');
      httpMock.expectNone('/api/k8s/yaml?kind=pod&name=api-0&namespace=prod&context=prod-eu');

      const yamlPayload: K8sYAMLResponse = {
        context: 'prod-eu',
        kind: 'pod',
        namespace: 'prod',
        name: 'api-0',
        yaml: 'apiVersion: v1\nkind: Pod',
        output: 'apiVersion: v1\nkind: Pod',
      };

      component.onInspectorModeChange('yaml');
      fixture.detectChanges();

      const yamlReq = httpMock.expectOne(
        '/api/k8s/yaml?kind=pod&name=api-0&namespace=prod&context=prod-eu',
      );
      expect(yamlReq.request.method).toBe('GET');
      yamlReq.flush(yamlPayload);
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.inspectorMode()).toBe('yaml');
      expect(component.inspectorContent()).toBe('apiVersion: v1\nkind: Pod');
      expect(getEl('pre.k8s-drawer__pre')?.textContent).toContain('apiVersion: v1');
    });

    it('opens via onInspect event in requested mode and closes on Escape key', async () => {
      await initCluster();

      const event: K8sInspectorOpenEvent = {
        kind: 'deployment',
        namespace: 'prod',
        name: 'api',
        mode: 'yaml',
      };
      component.onInspect(event);
      fixture.detectChanges();

      const req = httpMock.expectOne(
        '/api/k8s/yaml?kind=deployment&name=api&namespace=prod&context=prod-eu',
      );
      req.flush({
        context: 'prod-eu',
        kind: 'deployment',
        namespace: 'prod',
        name: 'api',
        yaml: 'kind: Deployment',
        output: 'kind: Deployment',
      });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('app-k8s-inspector-drawer [role="dialog"]')).not.toBeNull();

      component.onEscapeKey();
      fixture.detectChanges();

      expect(component.inspectorTarget()).toBeNull();
      expect(component.inspectorContent()).toBe('');
      expect(component.inspectorError()).toBe('');
      expect(component.inspectorLoading()).toBe(false);
      expect(getEl('app-k8s-inspector-drawer')).toBeNull();
    });

    it('closes the drawer when clicking the close button', async () => {
      await initCluster();

      component.openInspector('service', 'prod', 'api-svc');
      const req = httpMock.expectOne(
        '/api/k8s/describe?kind=service&name=api-svc&namespace=prod&context=prod-eu',
      );
      req.flush({
        context: 'prod-eu',
        kind: 'service',
        namespace: 'prod',
        name: 'api-svc',
        describe: 'Type: ClusterIP',
        output: 'Type: ClusterIP',
      });
      await flushMicrotasks();
      fixture.detectChanges();

      const closeBtn = getAllEls<HTMLButtonElement>('app-k8s-inspector-drawer button').find(
        (btn) => btn.textContent?.includes('Schließen') ?? false,
      );
      expect(closeBtn).toBeDefined();

      closeBtn?.click();
      fixture.detectChanges();

      expect(component.inspectorTarget()).toBeNull();
      expect(getEl('app-k8s-inspector-drawer')).toBeNull();
    });

    it('surfaces inspector request errors inside the drawer', async () => {
      await initCluster();

      component.openInspector('ingress', 'prod', 'api-ing');
      const req = httpMock.expectOne(
        '/api/k8s/describe?kind=ingress&name=api-ing&namespace=prod&context=prod-eu',
      );
      req.flush({ error: 'forbidden' }, { status: 403, statusText: 'Forbidden' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.inspectorLoading()).toBe(false);
      expect(component.inspectorError()).toContain('forbidden');
      expect(getEl('app-k8s-inspector-drawer z-alert')?.textContent).toContain('forbidden');
    });
  });

  describe('computed signals', () => {
    it('derives workload slices, total count, and view tab labels reactively', async () => {
      await initCluster({
        pods: [makePod({ name: 'api-0' }), makePod({ name: 'api-1' })],
        workloads: makeWorkloads({
          deployments: [makeDeployment({ name: 'api' }), makeDeployment({ name: 'worker' })],
          services: [makeService({ name: 'api-svc' })],
          ingresses: [makeIngress({ name: 'api-ing' })],
        }),
        nodes: [makeNode({ name: 'node-1' }), makeNode({ name: 'node-2' })],
      });

      expect(component.deployments()).toHaveLength(2);
      expect(component.services()).toHaveLength(1);
      expect(component.ingresses()).toHaveLength(1);
      expect(component.totalWorkloadsCount()).toBe(4);
      expect(component.viewTabOptions()).toEqual([
        { value: 'pods', label: 'Pods (2)' },
        { value: 'workloads', label: 'Workloads (4)' },
        { value: 'nodes', label: 'Nodes (2)' },
        { value: 'console', label: 'kubectl Konsole' },
      ]);

      component.workloads.set(null);
      component.pods.set([]);
      component.nodes.set([]);

      expect(component.deployments()).toEqual([]);
      expect(component.services()).toEqual([]);
      expect(component.ingresses()).toEqual([]);
      expect(component.totalWorkloadsCount()).toBe(0);
      expect(component.viewTabOptions()).toEqual([
        { value: 'pods', label: 'Pods (0)' },
        { value: 'workloads', label: 'Workloads (0)' },
        { value: 'nodes', label: 'Nodes (0)' },
        { value: 'console', label: 'kubectl Konsole' },
      ]);
    });

    it('tracks refreshing state across overview and resource loading signals', async () => {
      await initCluster();

      expect(component.isRefreshing()).toBe(false);

      component.loadingOverview.set(true);
      expect(component.isRefreshing()).toBe(true);

      component.loadingOverview.set(false);
      component.loadingResources.set(true);
      expect(component.isRefreshing()).toBe(true);

      component.loadingResources.set(false);
      expect(component.isRefreshing()).toBe(false);
    });

    it('computes configured, effective, and protected namespaces', async () => {
      await initCluster({ namespaces: ['default', 'prod', 'qa-ns'] });

      expect(component.configuredTestNamespace()).toBe('sandbox');
      expect(component.effectiveTestNamespace()).toBe('default');

      component.testNamespace.set('  QA-NS ');
      expect(component.configuredTestNamespace()).toBe('qa-ns');
      expect(component.effectiveTestNamespace()).toBe('qa-ns');

      component.selectedNamespace.set('prod');
      expect(component.effectiveTestNamespace()).toBe('prod');

      component.testNamespace.set('   ');
      expect(component.configuredTestNamespace()).toBe('sandbox');

      component.protectedNamespacesText.set(' kube-system , , prod , staging ');
      expect(component.protectedNamespacesList()).toEqual(['kube-system', 'prod', 'staging']);
    });

    it('syncs debugWorkspace and debugWorkspaceLayers with state workspaces', async () => {
      await initCluster();

      expect(component.debugWorkspaceId()).toBe('ws-1');
      expect(component.debugWorkspace()?.id).toBe('ws-1');
      expect(component.debugWorkspaceLayers()).toEqual([backendLayer]);

      component.onDebugWorkspaceChange('ws-2');
      component.debugLayerId.set('frontend');
      expect(component.debugWorkspace()?.id).toBe('ws-2');
      expect(component.debugWorkspaceLayers()).toEqual([frontendLayer]);

      stateMock.workspaces.set([primaryWorkspace]);
      fixture.detectChanges();

      expect(component.debugWorkspaceId()).toBe('ws-1');
      expect(component.debugLayerId()).toBe('');
      expect(component.debugWorkspaceLayers()).toEqual([backendLayer]);
    });
  });
});
