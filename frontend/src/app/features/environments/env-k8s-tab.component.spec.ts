import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import type {
  K8sDeploymentInfo,
  K8sIngressInfo,
  K8sServiceInfo,
} from '../../core/devops-deep-api.service';
import type {
  Environment,
  EnvironmentK8sSnapshot,
  EnvPodLogsResult,
} from '../../core/environments.models';
import type { K8sPodInfo } from '../../core/models';
import { EnvK8sTabComponent } from './env-k8s-tab.component';

interface SetupOptions {
  readonly workspaceId?: string;
  readonly selectedEnv?: Environment | null;
  readonly isCreatingNew?: boolean;
  readonly resetToken?: number;
}

interface SetupResult {
  readonly fixture: ComponentFixture<EnvK8sTabComponent>;
  readonly component: EnvK8sTabComponent;
  readonly element: HTMLElement;
  readonly emittedErrors: Array<string | null>;
}

function makeEnvironment(overrides: Partial<Environment> = {}): Environment {
  return {
    id: 'env-prod',
    workspaceId: 'ws-alpha',
    name: 'Production',
    slug: 'prod',
    kind: 'prod',
    protected: true,
    kubeContext: 'zenit-eu',
    kubeNamespace: 'app-prod',
    ...overrides,
  };
}

function makePod(overrides: Partial<K8sPodInfo> = {}): K8sPodInfo {
  return {
    name: 'api-0',
    namespace: 'app-prod',
    phase: 'Running',
    ready: '1/1',
    restarts: 0,
    node: 'node-eu-1',
    ...overrides,
  };
}

function makeDeployment(overrides: Partial<K8sDeploymentInfo> = {}): K8sDeploymentInfo {
  return {
    name: 'api',
    namespace: 'app-prod',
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
    namespace: 'app-prod',
    type: 'ClusterIP',
    clusterIP: '10.96.0.10',
    ports: ['80/TCP', '443/TCP'],
    ...overrides,
  };
}

function makeIngress(overrides: Partial<K8sIngressInfo> = {}): K8sIngressInfo {
  return {
    name: 'api-ing',
    namespace: 'app-prod',
    className: 'nginx',
    hosts: ['api.example.test'],
    ...overrides,
  };
}

function makeSnapshot(
  overrides: Partial<EnvironmentK8sSnapshot> = {},
): EnvironmentK8sSnapshot {
  return {
    namespace: 'app-prod',
    kubeContext: 'zenit-eu',
    pods: [],
    deployments: [],
    services: [],
    ingresses: [],
    ...overrides,
  };
}

function makePodLogs(overrides: Partial<EnvPodLogsResult> = {}): EnvPodLogsResult {
  return {
    namespace: 'app-prod',
    podName: 'api-0',
    tail: 120,
    logs: '2026-12-27T12:00:00Z INFO server listening on :8080',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

function sectionByHeading(root: HTMLElement, heading: string): HTMLElement {
  const sections = Array.from(root.querySelectorAll<HTMLElement>('.env-stack-2'));
  const match = sections.find(
    (section) => section.querySelector('.heading-3')?.textContent?.trim() === heading,
  );
  if (!match) {
    throw new Error(`Expected section "${heading}" to be rendered`);
  }
  return match;
}

describe('EnvK8sTabComponent', () => {
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [EnvK8sTabComponent],
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    });
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  function createSetup(options: SetupOptions = {}): SetupResult {
    const fixture = TestBed.createComponent(EnvK8sTabComponent);
    const component = fixture.componentInstance;
    const emittedErrors: Array<string | null> = [];
    component.errorChange.subscribe((err: string | null) => {
      emittedErrors.push(err);
    });

    fixture.componentRef.setInput('workspaceId', options.workspaceId ?? 'ws-alpha');
    fixture.componentRef.setInput(
      'selectedEnv',
      options.selectedEnv === undefined ? makeEnvironment() : options.selectedEnv,
    );
    fixture.componentRef.setInput('isCreatingNew', options.isCreatingNew ?? false);
    if (options.resetToken !== undefined) {
      fixture.componentRef.setInput('resetToken', options.resetToken);
    }
    fixture.detectChanges();

    return {
      fixture,
      component,
      element: fixture.nativeElement as HTMLElement,
      emittedErrors,
    };
  }

  async function loadSnapshotInto(
    setup: SetupResult,
    snapshot: EnvironmentK8sSnapshot,
    workspaceId = 'ws-alpha',
    envId = 'env-prod',
  ): Promise<void> {
    const loadButton = setup.element.querySelector<HTMLButtonElement>('button.z-btn--primary');
    if (!loadButton) {
      throw new Error('Expected load snapshot button to be rendered');
    }
    loadButton.click();
    setup.fixture.detectChanges();

    const req = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(workspaceId)}/environments/${encodeURIComponent(envId)}/k8s`,
    );
    expect(req.request.method).toBe('GET');
    req.flush(snapshot);

    await flushMicrotasks();
    setup.fixture.detectChanges();
  }

  describe('initial states and missing-namespace warning', () => {
    it('shows the info alert and hides the panel while creating a new environment', () => {
      const { element } = createSetup({ isCreatingNew: true });

      const infoAlert = element.querySelector<HTMLElement>('z-alert.z-alert--info');
      expect(infoAlert).not.toBeNull();
      expect(infoAlert?.textContent).toContain('Speichere die Umgebung zuerst');
      expect(element.querySelector('z-panel')).toBeNull();
    });

    it('shows the info alert and hides the panel when no environment is selected', () => {
      const { element } = createSetup({ selectedEnv: null });

      const infoAlert = element.querySelector<HTMLElement>('z-alert.z-alert--info');
      expect(infoAlert).not.toBeNull();
      expect(infoAlert?.textContent).toContain('Speichere die Umgebung zuerst');
      expect(element.querySelector('z-panel')).toBeNull();
    });

    it('renders the missing-namespace warning and fallback badges when kubeNamespace is empty', () => {
      const { element } = createSetup({
        selectedEnv: makeEnvironment({ kubeContext: '', kubeNamespace: '' }),
      });

      const badges = Array.from(element.querySelectorAll<HTMLElement>('z-badge'));
      expect(badges).toHaveLength(2);
      expect(badges[0].textContent).toContain('Context: default');
      expect(badges[1].textContent).toContain('Namespace: nicht konfiguriert');
      expect(badges[1].classList.contains('z-badge--warning')).toBe(true);

      const warningAlert = element.querySelector<HTMLElement>(
        'z-alert.z-alert--warning[role="status"][aria-live="polite"]',
      );
      expect(warningAlert).not.toBeNull();
      expect(warningAlert?.textContent).toContain(
        'Kein Kubernetes-Namespace für diese Umgebung gesetzt',
      );
    });

    it('hides the missing-namespace warning and renders header actions when configured', () => {
      const { element } = createSetup();

      expect(element.querySelector('h2.z-panel__title')?.textContent?.trim()).toBe(
        'Kubernetes & Live-Daten',
      );
      expect(element.querySelector('z-alert.z-alert--warning')).toBeNull();

      const badges = Array.from(element.querySelectorAll<HTMLElement>('z-badge'));
      expect(badges[0].textContent).toContain('Context: zenit-eu');
      expect(badges[1].textContent).toContain('Namespace: app-prod');
      expect(badges[1].classList.contains('z-badge--info')).toBe(true);

      const studioLink = element.querySelector<HTMLAnchorElement>('a.z-btn--ghost');
      expect(studioLink?.getAttribute('href')).toBe('/kubernetes');
      expect(studioLink?.textContent).toContain('Volles K8s-Studio');

      const loadButton = element.querySelector<HTMLButtonElement>('button.z-btn--primary');
      expect(loadButton?.disabled).toBe(false);
      expect(loadButton?.textContent).toContain('K8s Namespace laden');
      expect(element.textContent).toContain('Klicke auf „K8s Namespace laden“');
    });
  });

  describe('snapshot loading, errorChange output, and snapshot error alert', () => {
    it('does nothing when workspaceId is empty or selectedEnv is null', async () => {
      const noWorkspace = createSetup({ workspaceId: '' });
      await noWorkspace.component.loadK8sSnapshot();
      expect(noWorkspace.component.loadingK8s()).toBe(false);
      expect(noWorkspace.emittedErrors).toEqual([]);

      const noEnv = createSetup({ selectedEnv: null });
      await noEnv.component.loadK8sSnapshot();
      expect(noEnv.component.loadingK8s()).toBe(false);
      expect(noEnv.emittedErrors).toEqual([]);

      httpMock.expectNone('/api/workspaces/ws-alpha/environments/env-prod/k8s');
    });

    it('emits null errorChange, toggles loading state, and applies snapshot fallbacks', async () => {
      const setup = createSetup();
      const loadButton = setup.element.querySelector<HTMLButtonElement>('button.z-btn--primary');
      expect(loadButton).not.toBeNull();

      const loadPromise = setup.component.loadK8sSnapshot();
      setup.fixture.detectChanges();

      expect(setup.component.loadingK8s()).toBe(true);
      expect(setup.emittedErrors).toEqual([null]);
      expect(loadButton?.disabled).toBe(true);
      expect(loadButton?.textContent).toContain('Lade Namespace…');

      const req = httpMock.expectOne('/api/workspaces/ws-alpha/environments/env-prod/k8s');
      expect(req.request.method).toBe('GET');
      req.flush({});

      await loadPromise;
      setup.fixture.detectChanges();

      expect(setup.component.loadingK8s()).toBe(false);
      expect(loadButton?.disabled).toBe(false);
      expect(loadButton?.textContent).toContain('K8s Namespace laden');
      expect(setup.component.k8sSnapshot()).toEqual({
        namespace: 'app-prod',
        kubeContext: 'zenit-eu',
        pods: [],
        deployments: [],
        services: [],
        ingresses: [],
        error: undefined,
      });
      expect(setup.element.textContent).toContain(
        'Keine Pods im Namespace „app-prod“ gefunden.',
      );
      expect(setup.element.textContent).toContain('Keine Deployments gefunden.');
      expect(setup.element.textContent).toContain('Keine Services gefunden.');
      expect(setup.element.textContent).toContain('Keine Ingresses gefunden.');
    });

    it('renders the snapshot error alert when snap.error is returned', async () => {
      const setup = createSetup();
      await loadSnapshotInto(
        setup,
        makeSnapshot({ error: 'kubectl forbidden in namespace app-prod' }),
      );

      const errorAlert = setup.element.querySelector<HTMLElement>(
        '.env-stack-4 > z-alert.z-alert--danger[role="alert"]',
      );
      expect(errorAlert).not.toBeNull();
      expect(errorAlert?.textContent).toContain('kubectl forbidden in namespace app-prod');
      expect(setup.emittedErrors).toEqual([null]);
    });

    it('emits extracted error messages on HTTP failure and resets loadingK8s', async () => {
      const setup = createSetup();
      const loadButton = setup.element.querySelector<HTMLButtonElement>('button.z-btn--primary');
      loadButton?.click();
      setup.fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-alpha/environments/env-prod/k8s');
      req.flush({ error: 'cluster unreachable' }, { status: 502, statusText: 'Bad Gateway' });

      await flushMicrotasks();
      setup.fixture.detectChanges();

      expect(setup.component.loadingK8s()).toBe(false);
      expect(setup.component.k8sSnapshot()).toBeNull();
      expect(setup.emittedErrors).toEqual([null, 'cluster unreachable']);
    });

    it('ignores stale snapshot responses and errors after switching selectedEnv', async () => {
      const setup = createSetup();
      const staging = makeEnvironment({
        id: 'env-staging',
        slug: 'staging',
        name: 'Staging',
        kind: 'staging',
        protected: false,
        kubeNamespace: 'app-staging',
      });

      const firstPromise = setup.component.loadK8sSnapshot();
      setup.fixture.componentRef.setInput('selectedEnv', staging);
      setup.fixture.detectChanges();

      const firstReq = httpMock.expectOne('/api/workspaces/ws-alpha/environments/env-prod/k8s');
      firstReq.flush(makeSnapshot({ pods: [makePod({ name: 'stale-pod' })] }));
      await firstPromise;

      expect(setup.component.k8sSnapshot()).toBeNull();
      expect(setup.component.loadingK8s()).toBe(false);
      expect(setup.emittedErrors).toEqual([null]);

      const secondPromise = setup.component.loadK8sSnapshot();
      setup.fixture.componentRef.setInput('selectedEnv', makeEnvironment());
      setup.fixture.detectChanges();

      const secondReq = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-staging/k8s',
      );
      secondReq.flush({ error: 'stale failure' }, { status: 500, statusText: 'Server Error' });
      await secondPromise;

      expect(setup.component.loadingK8s()).toBe(false);
      expect(setup.emittedErrors).toEqual([null, null]);
    });
  });

  describe('pods and workloads rendering', () => {
    it('renders pods, deployments, services, and ingresses with status badges and fallbacks', async () => {
      const setup = createSetup();
      await loadSnapshotInto(
        setup,
        makeSnapshot({
          pods: [
            makePod({ name: 'api-0', phase: 'Running', ready: '1/1', restarts: 0, node: 'node-1' }),
            makePod({ name: 'job-1', phase: 'Succeeded', ready: '0/1', restarts: 0, node: '' }),
            makePod({ name: 'init-2', phase: 'Pending', ready: '0/1', restarts: 1, node: 'node-2' }),
            makePod({
              name: 'crash-3',
              phase: 'Failed',
              ready: '0/1',
              restarts: 7,
              node: 'node-3',
            }),
          ],
          deployments: [
            makeDeployment({ name: 'api', ready: 2, desired: 2, available: 2, updated: 2 }),
            makeDeployment({ name: 'worker', ready: 1, desired: 3, available: 1, updated: 2 }),
            makeDeployment({ name: 'paused', ready: 0, desired: 0, available: 0, updated: 0 }),
          ],
          services: [
            makeService({
              name: 'api-svc',
              type: 'ClusterIP',
              clusterIP: '10.96.0.10',
              ports: ['80/TCP', '443/TCP'],
            }),
            makeService({
              name: 'headless-svc',
              type: 'ExternalName',
              clusterIP: '',
              ports: [],
            }),
          ],
          ingresses: [
            makeIngress({
              name: 'api-ing',
              className: 'nginx',
              hosts: ['api.example.test', 'admin.example.test'],
            }),
            makeIngress({
              name: 'empty-ing',
              className: '',
              hosts: [],
            }),
          ],
        }),
      );

      const podsSection = sectionByHeading(setup.element, 'Pods');
      expect(podsSection.querySelector('z-badge')?.textContent?.trim()).toBe('4');
      const podRows = Array.from(podsSection.querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(podRows).toHaveLength(4);
      expect(podRows[0].querySelector('z-badge')?.classList.contains('z-badge--success')).toBe(
        true,
      );
      expect(podRows[1].querySelector('z-badge')?.classList.contains('z-badge--success')).toBe(
        true,
      );
      expect(podRows[1].children[4].textContent?.trim()).toBe('—');
      expect(podRows[2].querySelector('z-badge')?.classList.contains('z-badge--warning')).toBe(
        true,
      );
      expect(podRows[3].querySelector('z-badge')?.classList.contains('z-badge--danger')).toBe(true);
      expect(podRows[3].children[3].textContent?.trim()).toBe('7');

      const depSection = sectionByHeading(setup.element, 'Deployments');
      expect(depSection.querySelector('z-badge')?.textContent?.trim()).toBe('3');
      const depRows = Array.from(depSection.querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(depRows).toHaveLength(3);
      expect(depRows[0].querySelector('z-badge')?.classList.contains('z-badge--success')).toBe(
        true,
      );
      expect(depRows[0].querySelector('z-badge')?.textContent).toContain('2 / 2');
      expect(depRows[1].querySelector('z-badge')?.classList.contains('z-badge--warning')).toBe(
        true,
      );
      expect(depRows[1].querySelector('z-badge')?.textContent).toContain('1 / 3');
      expect(depRows[2].querySelector('z-badge')?.classList.contains('z-badge--warning')).toBe(
        true,
      );
      expect(depRows[2].querySelector('z-badge')?.textContent).toContain('0 / 0');

      const svcSection = sectionByHeading(setup.element, 'Services');
      expect(svcSection.querySelector('z-badge')?.textContent?.trim()).toBe('2');
      const svcRows = Array.from(svcSection.querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(svcRows).toHaveLength(2);
      expect(svcRows[0].children[2].textContent?.trim()).toBe('10.96.0.10');
      expect(svcRows[0].children[3].textContent?.trim()).toBe('80/TCP, 443/TCP');
      expect(svcRows[1].children[2].textContent?.trim()).toBe('—');
      expect(svcRows[1].children[3].textContent?.trim()).toBe('—');

      const ingSection = sectionByHeading(setup.element, 'Ingresses');
      expect(ingSection.querySelector('z-badge')?.textContent?.trim()).toBe('2');
      const ingRows = Array.from(ingSection.querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(ingRows).toHaveLength(2);
      expect(ingRows[0].children[1].textContent?.trim()).toBe('nginx');
      expect(ingRows[0].children[2].textContent?.trim()).toBe(
        'api.example.test, admin.example.test',
      );
      expect(ingRows[1].children[1].textContent?.trim()).toBe('—');
      expect(ingRows[1].children[2].textContent?.trim()).toBe('—');
    });
  });

  describe('pod logs viewer and actions', () => {
    it('does nothing when podName, workspaceId, or selectedEnv is missing', async () => {
      const setup = createSetup();
      await setup.component.loadPodLogs('');
      expect(setup.component.selectedPodLogName()).toBeNull();
      expect(setup.component.loadingPodLogs()).toBe(false);

      const noEnv = createSetup({ selectedEnv: null });
      await noEnv.component.loadPodLogs('api-0');
      expect(noEnv.component.selectedPodLogName()).toBeNull();
      expect(noEnv.component.loadingPodLogs()).toBe(false);
    });

    it('shows loading state while fetching logs, then renders metadata and log content', async () => {
      const setup = createSetup();
      await loadSnapshotInto(setup, makeSnapshot({ pods: [makePod({ name: 'api-0' })] }));

      const podsSection = sectionByHeading(setup.element, 'Pods');
      const logsButton = podsSection.querySelector<HTMLButtonElement>('tbody tr button');
      expect(logsButton).not.toBeNull();
      logsButton?.click();
      setup.fixture.detectChanges();

      const card = setup.element.querySelector<HTMLElement>(
        'section.env-log-card[aria-label="Pod-Logs"]',
      );
      expect(card).not.toBeNull();
      expect(card?.textContent).toContain('api-0');
      expect(card?.textContent).toContain('Lade Pod-Logs…');
      expect(logsButton?.disabled).toBe(true);
      expect(logsButton?.textContent).toContain('Lade…');

      const refreshButton = card?.querySelector<HTMLButtonElement>('button.z-btn--secondary');
      expect(refreshButton?.disabled).toBe(true);
      expect(refreshButton?.textContent).toContain('Lade…');

      const req = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/k8s/pods/api-0/logs?tail=120',
      );
      expect(req.request.method).toBe('GET');
      req.flush(makePodLogs({ tail: 120, logs: 'line one\nline two' }));

      await flushMicrotasks();
      setup.fixture.detectChanges();

      expect(setup.component.loadingPodLogs()).toBe(false);
      expect(logsButton?.disabled).toBe(false);
      expect(logsButton?.textContent).toContain('Logs');
      expect(refreshButton?.disabled).toBe(false);
      expect(refreshButton?.textContent).toContain('Aktualisieren');
      expect(card?.textContent).toContain('ns: app-prod');
      expect(card?.textContent).toContain('tail: 120');
      expect(card?.querySelector('pre.env-log-viewer')?.textContent).toBe('line one\nline two');
    });

    it('renders fallback text when pod logs are empty and supports explicit tail refreshes', async () => {
      const setup = createSetup();
      await loadSnapshotInto(setup, makeSnapshot({ pods: [makePod({ name: 'api-0' })] }));

      const logsPromise = setup.component.loadPodLogs('api-0', 250);
      setup.fixture.detectChanges();

      const req = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/k8s/pods/api-0/logs?tail=250',
      );
      expect(req.request.method).toBe('GET');
      req.flush(makePodLogs({ tail: 250, logs: '' }));

      await logsPromise;
      setup.fixture.detectChanges();

      const card = setup.element.querySelector<HTMLElement>('section.env-log-card');
      expect(card?.textContent).toContain('tail: 250');
      expect(card?.querySelector('pre.env-log-viewer')?.textContent).toBe(
        '(Keine Log-Ausgabe vorhanden)',
      );
    });

    it('renders payload error and HTTP error alerts with podLogsError taking precedence', async () => {
      const setup = createSetup();
      await loadSnapshotInto(setup, makeSnapshot({ pods: [makePod({ name: 'api-0' })] }));

      const payloadPromise = setup.component.loadPodLogs('api-0');
      const payloadReq = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/k8s/pods/api-0/logs?tail=120',
      );
      payloadReq.flush(makePodLogs({ error: 'container creating', logs: '' }));
      await payloadPromise;
      setup.fixture.detectChanges();

      const card = setup.element.querySelector<HTMLElement>('section.env-log-card');
      const payloadAlert = card?.querySelector<HTMLElement>('z-alert.z-alert--danger[role="alert"]');
      expect(payloadAlert?.textContent).toContain('container creating');

      const refreshButton = card?.querySelector<HTMLButtonElement>('button.z-btn--secondary');
      refreshButton?.click();
      setup.fixture.detectChanges();

      const failReq = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/k8s/pods/api-0/logs?tail=120',
      );
      failReq.flush({ error: 'pod log stream failed' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      setup.fixture.detectChanges();

      const alerts = Array.from(
        card?.querySelectorAll<HTMLElement>('z-alert.z-alert--danger[role="alert"]') ?? [],
      );
      expect(alerts).toHaveLength(1);
      expect(alerts[0].textContent).toContain('pod log stream failed');
      expect(setup.component.podLogsError()).toBe('pod log stream failed');
    });

    it('closes the pod logs viewer and clears state on close button click', async () => {
      const setup = createSetup();
      await loadSnapshotInto(setup, makeSnapshot({ pods: [makePod({ name: 'api-0' })] }));

      const loadPromise = setup.component.loadPodLogs('api-0');
      const req = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/k8s/pods/api-0/logs?tail=120',
      );
      req.flush(makePodLogs());
      await loadPromise;
      setup.fixture.detectChanges();

      const closeButton = setup.element.querySelector<HTMLButtonElement>(
        'section.env-log-card button.z-btn--ghost',
      );
      expect(closeButton?.textContent).toContain('Schließen');
      closeButton?.click();
      setup.fixture.detectChanges();

      expect(setup.component.selectedPodLogName()).toBeNull();
      expect(setup.component.podLogs()).toBeNull();
      expect(setup.component.podLogsError()).toBeNull();
      expect(setup.component.loadingPodLogs()).toBe(false);
      expect(setup.element.querySelector('section.env-log-card')).toBeNull();
    });

    it('ignores stale pod log responses and errors after selecting another pod', async () => {
      const setup = createSetup();
      await loadSnapshotInto(
        setup,
        makeSnapshot({
          pods: [makePod({ name: 'api-0' }), makePod({ name: 'worker-0' })],
        }),
      );

      const apiPromise = setup.component.loadPodLogs('api-0');
      const workerPromise = setup.component.loadPodLogs('worker-0');

      const apiReq = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/k8s/pods/api-0/logs?tail=120',
      );
      apiReq.flush(makePodLogs({ podName: 'api-0', logs: 'stale api log' }));
      await apiPromise;

      expect(setup.component.selectedPodLogName()).toBe('worker-0');
      expect(setup.component.podLogs()).toBeNull();

      const workerReq = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/k8s/pods/worker-0/logs?tail=120',
      );
      workerReq.flush(makePodLogs({ podName: 'worker-0', logs: 'fresh worker log' }));
      await workerPromise;
      setup.fixture.detectChanges();

      expect(setup.component.podLogs()?.logs).toBe('fresh worker log');
      expect(setup.element.querySelector('pre.env-log-viewer')?.textContent).toBe(
        'fresh worker log',
      );

      const staleFailPromise = setup.component.loadPodLogs('api-0');
      setup.component.closePodLogs();
      const staleFailReq = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/k8s/pods/api-0/logs?tail=120',
      );
      staleFailReq.flush({ error: 'late failure' }, { status: 500, statusText: 'Server Error' });
      await staleFailPromise;

      expect(setup.component.podLogsError()).toBeNull();
      expect(setup.component.selectedPodLogName()).toBeNull();
    });
  });

  describe('resetToken effect', () => {
    it('clears loaded snapshot and closes an open pod logs viewer when resetToken changes', async () => {
      const setup = createSetup({ resetToken: 0 });
      await loadSnapshotInto(setup, makeSnapshot({ pods: [makePod({ name: 'api-0' })] }));

      const logsPromise = setup.component.loadPodLogs('api-0');
      const req = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/k8s/pods/api-0/logs?tail=120',
      );
      req.flush(makePodLogs());
      await logsPromise;
      setup.fixture.detectChanges();

      expect(setup.component.k8sSnapshot()).not.toBeNull();
      expect(setup.element.querySelector('section.env-log-card')).not.toBeNull();

      setup.fixture.componentRef.setInput('resetToken', 1);
      setup.fixture.detectChanges();

      expect(setup.component.k8sSnapshot()).toBeNull();
      expect(setup.component.selectedPodLogName()).toBeNull();
      expect(setup.component.podLogs()).toBeNull();
      expect(setup.component.podLogsError()).toBeNull();
      expect(setup.component.loadingPodLogs()).toBe(false);
      expect(setup.element.querySelector('section.env-log-card')).toBeNull();
      expect(setup.element.textContent).toContain('Klicke auf „K8s Namespace laden“');
    });
  });
});
