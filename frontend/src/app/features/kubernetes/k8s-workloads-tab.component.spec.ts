import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { beforeEach, describe, expect, it } from 'vitest';
import type {
  K8sDeploymentInfo,
  K8sIngressInfo,
  K8sServiceInfo,
} from '../../core/devops-deep-api.service';
import type {
  K8sInspectorOpenEvent,
  K8sScaleDeploymentEvent,
} from './kubernetes-ui.util';
import { K8sWorkloadsTabComponent } from './k8s-workloads-tab.component';

interface WorkloadsTabInputs {
  readonly deployments: K8sDeploymentInfo[];
  readonly services: K8sServiceInfo[];
  readonly ingresses: K8sIngressInfo[];
  readonly loadingResources: boolean;
  readonly workloadError: string;
  readonly scalingDepKey: string;
  readonly restartingDepKey: string;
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
    type: 'LoadBalancer',
    clusterIP: '10.96.0.10',
    externalIP: '203.0.113.10',
    ports: ['80/TCP', '443/TCP'],
    ...overrides,
  };
}

function makeIngress(overrides: Partial<K8sIngressInfo> = {}): K8sIngressInfo {
  return {
    name: 'api-ing',
    namespace: 'prod',
    className: 'nginx',
    hosts: ['api.example.test', 'admin.example.test'],
    addresses: ['198.51.100.20', '198.51.100.21'],
    ...overrides,
  };
}

describe('K8sWorkloadsTabComponent', () => {
  let fixture: ComponentFixture<K8sWorkloadsTabComponent>;
  let component: K8sWorkloadsTabComponent;

  const host = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends Element>(selector: string): T | null =>
    host().querySelector<T>(selector);

  const getAllEls = <T extends Element>(selector: string): T[] =>
    Array.from(host().querySelectorAll<T>(selector));

  const normalizedText = (el: Element | null | undefined): string =>
    el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

  const getTable = (index: 0 | 1 | 2): HTMLTableElement => {
    const tables = getAllEls<HTMLTableElement>('z-table-container table');
    const table = tables[index];
    if (!table) {
      throw new Error(`Expected table at index ${index} to exist`);
    }
    return table;
  };

  const getSectionCountBadge = (index: 0 | 1 | 2): HTMLElement => {
    const badges = getAllEls<HTMLElement>('.k8s-section-stack > .z-cluster > z-badge');
    const badge = badges[index];
    if (!badge) {
      throw new Error(`Expected section count badge at index ${index} to exist`);
    }
    return badge;
  };

  const getButtonByAriaLabel = (label: string): HTMLButtonElement => {
    const button = getEl<HTMLButtonElement>(`button[aria-label="${label}"]`);
    if (!button) {
      throw new Error(`Expected button with aria-label "${label}" to exist`);
    }
    return button;
  };

  const renderInputs = (overrides: Partial<WorkloadsTabInputs> = {}): void => {
    const values: WorkloadsTabInputs = {
      deployments: [],
      services: [],
      ingresses: [],
      loadingResources: false,
      workloadError: '',
      scalingDepKey: '',
      restartingDepKey: '',
      ...overrides,
    };

    fixture.componentRef.setInput('deployments', values.deployments);
    fixture.componentRef.setInput('services', values.services);
    fixture.componentRef.setInput('ingresses', values.ingresses);
    fixture.componentRef.setInput('loadingResources', values.loadingResources);
    fixture.componentRef.setInput('workloadError', values.workloadError);
    fixture.componentRef.setInput('scalingDepKey', values.scalingDepKey);
    fixture.componentRef.setInput('restartingDepKey', values.restartingDepKey);
    fixture.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [K8sWorkloadsTabComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(K8sWorkloadsTabComponent);
    component = fixture.componentInstance;
  });

  describe('empty, loading, and error alert states', () => {
    it('renders empty state rows and zero count badges without an alert', () => {
      renderInputs();

      expect(component).toBeTruthy();
      expect(getEl('z-alert')).toBeNull();

      expect(normalizedText(getSectionCountBadge(0))).toBe('0');
      expect(normalizedText(getSectionCountBadge(1))).toBe('0');
      expect(normalizedText(getSectionCountBadge(2))).toBe('0');
      expect(getSectionCountBadge(0).classList.contains('z-badge--info')).toBe(true);
      expect(getSectionCountBadge(1).classList.contains('z-badge--info')).toBe(true);
      expect(getSectionCountBadge(2).classList.contains('z-badge--info')).toBe(true);

      const depEmptyCell = getTable(0).querySelector<HTMLTableCellElement>('tbody td');
      const svcEmptyCell = getTable(1).querySelector<HTMLTableCellElement>('tbody td');
      const ingEmptyCell = getTable(2).querySelector<HTMLTableCellElement>('tbody td');

      expect(depEmptyCell?.colSpan).toBe(6);
      expect(depEmptyCell?.classList.contains('z-muted')).toBe(true);
      expect(normalizedText(depEmptyCell)).toBe('Keine Deployments gefunden.');

      expect(svcEmptyCell?.colSpan).toBe(7);
      expect(svcEmptyCell?.classList.contains('z-muted')).toBe(true);
      expect(normalizedText(svcEmptyCell)).toBe('Keine Services gefunden.');

      expect(ingEmptyCell?.colSpan).toBe(6);
      expect(ingEmptyCell?.classList.contains('z-muted')).toBe(true);
      expect(normalizedText(ingEmptyCell)).toBe('Keine Ingresses gefunden.');
    });

    it('renders the warning alert and error empty message when workloadError is set', () => {
      renderInputs({
        workloadError: 'RBAC forbidden: deployments.apps',
      });

      const alert = getEl<HTMLElement>('z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--warning')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('status');
      expect(alert?.getAttribute('aria-live')).toBe('polite');
      expect(normalizedText(alert?.querySelector('.z-alert__title'))).toBe(
        'Workloads konnten nicht geladen werden',
      );
      expect(normalizedText(alert?.querySelector('.z-alert__body'))).toBe(
        'RBAC forbidden: deployments.apps',
      );

      const depEmptyCell = getTable(0).querySelector<HTMLTableCellElement>('tbody td');
      expect(normalizedText(depEmptyCell)).toBe(
        'Keine Deployments verfügbar (siehe Hinweis oben).',
      );

      fixture.componentRef.setInput('workloadError', '');
      fixture.detectChanges();

      expect(getEl('z-alert')).toBeNull();
      expect(normalizedText(getTable(0).querySelector('tbody td'))).toBe(
        'Keine Deployments gefunden.',
      );
    });

    it('shows the loading message in Deployments and prioritizes it over workloadError', () => {
      renderInputs({
        loadingResources: true,
        workloadError: 'Temporary timeout',
      });

      expect(getEl('z-alert')).not.toBeNull();
      expect(normalizedText(getTable(0).querySelector('tbody td'))).toBe(
        'Lade Deployments…',
      );
      expect(normalizedText(getTable(1).querySelector('tbody td'))).toBe(
        'Keine Services gefunden.',
      );
      expect(normalizedText(getTable(2).querySelector('tbody td'))).toBe(
        'Keine Ingresses gefunden.',
      );
    });
  });

  describe('deployments, services, and ingresses tables', () => {
    it('renders deployments headers, counts, cells, numeric columns, and status badges', () => {
      renderInputs({
        deployments: [
          makeDeployment({ name: 'api', namespace: 'prod', ready: 2, desired: 2, updated: 2, available: 2 }),
          makeDeployment({ name: 'worker', namespace: 'prod', ready: 1, desired: 3, updated: 2, available: 1 }),
          makeDeployment({ name: 'mailer', namespace: 'staging', ready: 0, desired: 2, updated: 0, available: 0 }),
          makeDeployment({ name: 'paused', namespace: 'sandbox', ready: 0, desired: 0, updated: 0, available: 0 }),
        ],
      });

      expect(normalizedText(getSectionCountBadge(0))).toBe('4');

      const table = getTable(0);
      const headers = Array.from(table.querySelectorAll<HTMLTableCellElement>('thead th'));
      expect(headers.map((th) => normalizedText(th))).toEqual([
        'Deployment',
        'Namespace',
        'Replicas (Ready / Desired)',
        'Updated',
        'Available',
        'Aktionen',
      ]);
      expect(headers[3]?.classList.contains('z-table__num')).toBe(true);
      expect(headers[4]?.classList.contains('z-table__num')).toBe(true);

      const rows = Array.from(table.querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(rows).toHaveLength(4);

      const firstCells = Array.from(rows[0].querySelectorAll('td'));
      expect(normalizedText(firstCells[0])).toBe('api');
      expect(normalizedText(firstCells[1])).toBe('prod');
      expect(normalizedText(firstCells[3])).toBe('2');
      expect(normalizedText(firstCells[4])).toBe('2');
      expect(firstCells[3]?.classList.contains('z-table__num')).toBe(true);
      expect(firstCells[4]?.classList.contains('z-table__num')).toBe(true);

      const badges = rows.map((row) => row.querySelector<HTMLElement>('.k8s-scale-val z-badge'));
      expect(badges.map((badge) => normalizedText(badge))).toEqual(['2/2', '1/3', '0/2', '0/0']);
      expect(badges.every((badge) => badge?.querySelector('.z-badge__dot') !== null)).toBe(true);

      expect(badges[0]?.classList.contains('z-badge--success')).toBe(true);
      expect(badges[1]?.classList.contains('z-badge--warning')).toBe(true);
      expect(badges[2]?.classList.contains('z-badge--danger')).toBe(true);
      expect(badges[3]?.classList.contains('z-badge--success')).toBe(false);
      expect(badges[3]?.classList.contains('z-badge--warning')).toBe(false);
      expect(badges[3]?.classList.contains('z-badge--danger')).toBe(false);
      expect(badges[3]?.classList.contains('z-badge--info')).toBe(false);
    });

    it('renders services table with populated values and fallback placeholders', () => {
      renderInputs({
        services: [
          makeService(),
          makeService({
            name: 'internal-svc',
            namespace: 'staging',
            type: '',
            clusterIP: undefined,
            externalIP: undefined,
            ports: [],
          }),
        ],
      });

      expect(normalizedText(getSectionCountBadge(1))).toBe('2');

      const table = getTable(1);
      const headers = Array.from(table.querySelectorAll('thead th')).map((th) =>
        normalizedText(th),
      );
      expect(headers).toEqual([
        'Service',
        'Namespace',
        'Typ',
        'Cluster-IP',
        'External-IP',
        'Ports',
        'Inspektor',
      ]);

      const rows = Array.from(table.querySelectorAll('tbody tr'));
      expect(rows).toHaveLength(2);

      const populatedCells = Array.from(rows[0].querySelectorAll('td'));
      expect(normalizedText(populatedCells[0])).toBe('api-svc');
      expect(normalizedText(populatedCells[1])).toBe('prod');
      expect(normalizedText(populatedCells[2]?.querySelector('z-badge'))).toBe('LoadBalancer');
      expect(normalizedText(populatedCells[3])).toBe('10.96.0.10');
      expect(normalizedText(populatedCells[4])).toBe('203.0.113.10');
      expect(normalizedText(populatedCells[5])).toBe('80/TCP, 443/TCP');

      const fallbackCells = Array.from(rows[1].querySelectorAll('td'));
      expect(normalizedText(fallbackCells[0])).toBe('internal-svc');
      expect(normalizedText(fallbackCells[1])).toBe('staging');
      const fallbackBadge = fallbackCells[2]?.querySelector('z-badge');
      expect(normalizedText(fallbackBadge)).toBe('ClusterIP');
      expect(fallbackBadge?.classList.contains('z-badge--info')).toBe(false);
      expect(fallbackBadge?.classList.contains('z-badge--success')).toBe(false);
      expect(normalizedText(fallbackCells[3])).toBe('—');
      expect(normalizedText(fallbackCells[4])).toBe('—');
      expect(normalizedText(fallbackCells[5])).toBe('—');
    });

    it('renders ingresses table with populated values and fallback placeholders', () => {
      renderInputs({
        ingresses: [
          makeIngress(),
          makeIngress({
            name: 'minimal-ing',
            namespace: 'sandbox',
            className: undefined,
            hosts: undefined,
            addresses: [],
          }),
        ],
      });

      expect(normalizedText(getSectionCountBadge(2))).toBe('2');

      const table = getTable(2);
      const headers = Array.from(table.querySelectorAll('thead th')).map((th) =>
        normalizedText(th),
      );
      expect(headers).toEqual([
        'Ingress',
        'Namespace',
        'Class',
        'Hosts',
        'Addresses',
        'Inspektor',
      ]);

      const rows = Array.from(table.querySelectorAll('tbody tr'));
      expect(rows).toHaveLength(2);

      const populatedCells = Array.from(rows[0].querySelectorAll('td'));
      expect(normalizedText(populatedCells[0])).toBe('api-ing');
      expect(normalizedText(populatedCells[1])).toBe('prod');
      expect(normalizedText(populatedCells[2])).toBe('nginx');
      expect(normalizedText(populatedCells[3])).toBe('api.example.test, admin.example.test');
      expect(normalizedText(populatedCells[4])).toBe('198.51.100.20, 198.51.100.21');

      const fallbackCells = Array.from(rows[1].querySelectorAll('td'));
      expect(normalizedText(fallbackCells[0])).toBe('minimal-ing');
      expect(normalizedText(fallbackCells[1])).toBe('sandbox');
      expect(normalizedText(fallbackCells[2])).toBe('—');
      expect(normalizedText(fallbackCells[3])).toBe('—');
      expect(normalizedText(fallbackCells[4])).toBe('—');
    });
  });

  describe('replica scale outputs', () => {
    it('emits scale events for decrement and increment buttons', () => {
      const apiDep = makeDeployment({ name: 'api', namespace: 'prod', ready: 2, desired: 2 });
      const zeroDep = makeDeployment({ name: 'paused', namespace: 'sandbox', ready: 0, desired: 0 });
      renderInputs({ deployments: [apiDep, zeroDep] });

      const emitted: K8sScaleDeploymentEvent[] = [];
      const sub = component.scale.subscribe((event) => emitted.push(event));

      const decApi = getButtonByAriaLabel('Replicas verringern für prod/api');
      const incApi = getButtonByAriaLabel('Replicas erhöhen für prod/api');
      const decZero = getButtonByAriaLabel('Replicas verringern für sandbox/paused');
      const incZero = getButtonByAriaLabel('Replicas erhöhen für sandbox/paused');

      expect(normalizedText(decApi)).toBe('−');
      expect(normalizedText(incApi)).toBe('+');
      expect(decApi.disabled).toBe(false);
      expect(incApi.disabled).toBe(false);
      expect(decZero.disabled).toBe(true);
      expect(incZero.disabled).toBe(false);

      decApi.click();
      incApi.click();
      decZero.click();
      incZero.click();

      expect(emitted).toEqual([
        { dep: apiDep, replicas: 1 },
        { dep: apiDep, replicas: 3 },
        { dep: zeroDep, replicas: 1 },
      ]);

      sub.unsubscribe();
    });

    it('disables scale controls only for the deployment matching scalingDepKey', () => {
      const apiDep = makeDeployment({ name: 'api', namespace: 'prod', desired: 2 });
      const workerDep = makeDeployment({ name: 'worker', namespace: 'prod', desired: 3 });
      renderInputs({
        deployments: [apiDep, workerDep],
        scalingDepKey: 'prod/api',
      });

      const emitted: K8sScaleDeploymentEvent[] = [];
      const sub = component.scale.subscribe((event) => emitted.push(event));

      const decApi = getButtonByAriaLabel('Replicas verringern für prod/api');
      const incApi = getButtonByAriaLabel('Replicas erhöhen für prod/api');
      const decWorker = getButtonByAriaLabel('Replicas verringern für prod/worker');
      const incWorker = getButtonByAriaLabel('Replicas erhöhen für prod/worker');

      expect(decApi.disabled).toBe(true);
      expect(incApi.disabled).toBe(true);
      expect(decWorker.disabled).toBe(false);
      expect(incWorker.disabled).toBe(false);

      decApi.click();
      incApi.click();
      incWorker.click();

      expect(emitted).toEqual([{ dep: workerDep, replicas: 4 }]);

      fixture.componentRef.setInput('scalingDepKey', '');
      fixture.detectChanges();

      expect(getButtonByAriaLabel('Replicas verringern für prod/api').disabled).toBe(false);
      expect(getButtonByAriaLabel('Replicas erhöhen für prod/api').disabled).toBe(false);

      sub.unsubscribe();
    });
  });

  describe('rollout restart and inspector action outputs', () => {
    it('emits rolloutRestart and toggles loading/disabled state only for restartingDepKey', () => {
      const apiDep = makeDeployment({ name: 'api', namespace: 'prod' });
      const workerDep = makeDeployment({ name: 'worker', namespace: 'prod' });
      renderInputs({ deployments: [apiDep, workerDep] });

      const emitted: K8sDeploymentInfo[] = [];
      const sub = component.rolloutRestart.subscribe((dep) => emitted.push(dep));

      const restartApi = getButtonByAriaLabel('Rollout Restart für Deployment prod/api');
      const restartWorker = getButtonByAriaLabel('Rollout Restart für Deployment prod/worker');

      expect(restartApi.disabled).toBe(false);
      expect(restartApi.getAttribute('aria-busy')).toBeNull();
      expect(restartApi.querySelector('z-spinner')).toBeNull();
      const apiIcon = restartApi.querySelector<HTMLElement>('z-icon');
      expect(apiIcon).not.toBeNull();
      expect(normalizedText(apiIcon)).toBe('restart_alt');
      expect(apiIcon?.classList.contains('z-icon--sm')).toBe(true);

      restartApi.click();
      expect(emitted).toEqual([apiDep]);

      fixture.componentRef.setInput('restartingDepKey', 'prod/api');
      fixture.detectChanges();

      expect(restartApi.disabled).toBe(true);
      expect(restartApi.getAttribute('aria-busy')).toBe('true');
      expect(restartApi.querySelector('z-spinner')).not.toBeNull();
      expect(restartApi.querySelector('z-icon')).toBeNull();

      expect(restartWorker.disabled).toBe(false);
      expect(restartWorker.getAttribute('aria-busy')).toBeNull();
      expect(restartWorker.querySelector('z-spinner')).toBeNull();
      expect(restartWorker.querySelector('z-icon')).not.toBeNull();

      restartApi.click();
      restartWorker.click();

      expect(emitted).toEqual([apiDep, workerDep]);

      sub.unsubscribe();
    });

    it('emits describe and yaml inspect events for deployments, services, and ingresses', () => {
      renderInputs({
        deployments: [makeDeployment({ name: 'api', namespace: 'prod' })],
        services: [makeService({ name: 'api-svc', namespace: 'staging' })],
        ingresses: [makeIngress({ name: 'api-ing', namespace: 'edge' })],
      });

      const emitted: K8sInspectorOpenEvent[] = [];
      const sub = component.inspect.subscribe((event) => emitted.push(event));

      getButtonByAriaLabel('Describe für Deployment prod/api').click();
      getButtonByAriaLabel('YAML für Deployment prod/api').click();
      getButtonByAriaLabel('Describe für Service staging/api-svc').click();
      getButtonByAriaLabel('YAML für Service staging/api-svc').click();
      getButtonByAriaLabel('Describe für Ingress edge/api-ing').click();
      getButtonByAriaLabel('YAML für Ingress edge/api-ing').click();

      expect(emitted).toEqual([
        { kind: 'deployment', namespace: 'prod', name: 'api', mode: 'describe' },
        { kind: 'deployment', namespace: 'prod', name: 'api', mode: 'yaml' },
        { kind: 'service', namespace: 'staging', name: 'api-svc', mode: 'describe' },
        { kind: 'service', namespace: 'staging', name: 'api-svc', mode: 'yaml' },
        { kind: 'ingress', namespace: 'edge', name: 'api-ing', mode: 'describe' },
        { kind: 'ingress', namespace: 'edge', name: 'api-ing', mode: 'yaml' },
      ]);

      sub.unsubscribe();
    });
  });
});
