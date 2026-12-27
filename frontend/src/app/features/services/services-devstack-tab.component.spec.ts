import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  DeepServiceRuntime,
  DeepServiceSpec,
} from '../../core/devops-deep-api.service';
import type {
  PortInfo,
  ServiceLogLine,
  ServiceRuntime,
  WorkspaceServicesSnapshot,
} from '../../core/models';
import { ServicesDevstackTabComponent } from './services-devstack-tab.component';
import { createInitialCustomServiceDraft } from './services-ui.util';
import type {
  CustomServiceFormDraft,
  LogClearedMarker,
  ServiceBusyAction,
  ServiceControlAction,
} from './services-ui.util';

interface ServiceOverrides extends Omit<Partial<DeepServiceRuntime>, 'spec'> {
  spec?: Partial<DeepServiceSpec>;
}

interface MountOptions {
  workspacePath?: string;
  snapshot?: WorkspaceServicesSnapshot | null;
  loading?: boolean;
  error?: string;
  busyServiceId?: string;
  busyServiceAction?: ServiceBusyAction;
  debuggingServiceId?: string;
  selectedServiceId?: string;
  serviceLogs?: readonly ServiceLogLine[];
  loadingLogs?: boolean;
  logSearchQuery?: string;
  logErrorsOnly?: boolean;
  autoRefreshLogs?: boolean;
  logClearedMarker?: LogClearedMarker | null;
  logResetNonce?: number;
  customFormDraft?: CustomServiceFormDraft;
  creatingService?: boolean;
}

function makeService(overrides: ServiceOverrides = {}): DeepServiceRuntime {
  const { spec: specOverrides, ...rest } = overrides;
  return {
    spec: {
      id: 'api',
      workspaceId: 'ws-1',
      name: 'API Server',
      category: 'backend',
      command: 'go run ./cmd/server',
      workingDir: '/repo/zenit-ops',
      port: 3334,
      autoDiscovered: true,
      ...specOverrides,
    },
    status: 'running',
    healthOk: false,
    portInUse: true,
    portConflict: false,
    errorCount: 0,
    warnCount: 0,
    logCount: 2,
    ...rest,
  };
}

function makePort(overrides: Partial<PortInfo> = {}): PortInfo {
  return {
    port: 3334,
    serviceId: 'api',
    serviceName: 'API Server',
    inUse: true,
    managed: true,
    ...overrides,
  };
}

function makeSnapshot(
  overrides: Partial<WorkspaceServicesSnapshot> = {},
): WorkspaceServicesSnapshot {
  const services: ServiceRuntime[] = overrides.services ?? [makeService()];
  return {
    workspaceId: 'ws-1',
    services,
    ports: [makePort()],
    runningCount: 1,
    healthyCount: 0,
    errorCount: 0,
    ...overrides,
  };
}

function makeLogLine(overrides: Partial<ServiceLogLine> = {}): ServiceLogLine {
  return {
    timestamp: '2026-12-27T10:00:00Z',
    stream: 'stdout',
    text: 'Server listening on :3334',
    level: 'info',
    ...overrides,
  };
}

function normalizeText(el: Element | null | undefined): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

function requireEl<T extends Element>(root: ParentNode, selector: string): T {
  const el = root.querySelector<T>(selector);
  if (!el) {
    throw new Error(`Expected element matching "${selector}" to exist.`);
  }
  return el;
}

function findButtonByLabel(root: ParentNode, label: string): HTMLButtonElement | null {
  const buttons = Array.from(root.querySelectorAll<HTMLButtonElement>('button'));
  return buttons.find((btn) => normalizeText(btn).endsWith(label)) ?? null;
}

function requireButtonByLabel(root: ParentNode, label: string): HTMLButtonElement {
  const btn = findButtonByLabel(root, label);
  if (!btn) {
    throw new Error(`Expected button ending with label "${label}" to exist.`);
  }
  return btn;
}

function requirePanelByTitle(root: ParentNode, title: string): HTMLElement {
  const panels = Array.from(root.querySelectorAll<HTMLElement>('z-panel'));
  const panel = panels.find((p) => normalizeText(p.querySelector('.z-panel__title')) === title);
  if (!panel) {
    throw new Error(`Expected z-panel with title "${title}" to exist.`);
  }
  return panel;
}

function findBadgeByText(root: ParentNode, text: string): HTMLElement | null {
  const badges = Array.from(root.querySelectorAll<HTMLElement>('z-badge'));
  return badges.find((badge) => normalizeText(badge) === text) ?? null;
}

function badgeTexts(root: ParentNode): string[] {
  return Array.from(root.querySelectorAll<HTMLElement>('z-badge')).map((badge) =>
    normalizeText(badge),
  );
}

describe('ServicesDevstackTabComponent', () => {
  let fixture: ComponentFixture<ServicesDevstackTabComponent> | null = null;
  let component: ServicesDevstackTabComponent;

  function applyInputs(opts: MountOptions): void {
    if (!fixture) {
      throw new Error('Component fixture is not mounted.');
    }
    const ref = fixture.componentRef;
    if ('workspacePath' in opts) ref.setInput('workspacePath', opts.workspacePath);
    if ('snapshot' in opts) ref.setInput('snapshot', opts.snapshot);
    if ('loading' in opts) ref.setInput('loading', opts.loading);
    if ('error' in opts) ref.setInput('error', opts.error);
    if ('busyServiceId' in opts) ref.setInput('busyServiceId', opts.busyServiceId);
    if ('busyServiceAction' in opts) ref.setInput('busyServiceAction', opts.busyServiceAction);
    if ('debuggingServiceId' in opts) ref.setInput('debuggingServiceId', opts.debuggingServiceId);
    if ('selectedServiceId' in opts) ref.setInput('selectedServiceId', opts.selectedServiceId);
    if ('serviceLogs' in opts) ref.setInput('serviceLogs', opts.serviceLogs);
    if ('loadingLogs' in opts) ref.setInput('loadingLogs', opts.loadingLogs);
    if ('logSearchQuery' in opts) ref.setInput('logSearchQuery', opts.logSearchQuery);
    if ('logErrorsOnly' in opts) ref.setInput('logErrorsOnly', opts.logErrorsOnly);
    if ('autoRefreshLogs' in opts) ref.setInput('autoRefreshLogs', opts.autoRefreshLogs);
    if ('logClearedMarker' in opts) ref.setInput('logClearedMarker', opts.logClearedMarker);
    if ('logResetNonce' in opts) ref.setInput('logResetNonce', opts.logResetNonce);
    if ('customFormDraft' in opts) ref.setInput('customFormDraft', opts.customFormDraft);
    if ('creatingService' in opts) ref.setInput('creatingService', opts.creatingService);
  }

  function mount(opts: MountOptions = {}): HTMLElement {
    fixture = TestBed.createComponent(ServicesDevstackTabComponent);
    component = fixture.componentInstance;
    applyInputs({
      workspacePath: '/repo/zenit-ops',
      customFormDraft: createInitialCustomServiceDraft(),
      ...opts,
    });
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  function updateInputs(opts: MountOptions): void {
    applyInputs(opts);
    fixture?.detectChanges();
  }

  beforeEach(() => {
    fixture = null;
    TestBed.configureTestingModule({
      imports: [ServicesDevstackTabComponent],
    });
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = null;
  });

  describe('empty, loading, and error states', () => {
    it('renders empty port radar, services empty state, log console empty state, and safe defaults when snapshot is null', () => {
      const el = mount();

      expect(component).toBeTruthy();
      expect(component.serviceList()).toEqual([]);
      expect(component.trackedPorts()).toEqual([]);
      expect(component.runningServicesCount()).toBe(0);
      expect(component.portConflictCount()).toBe(0);
      expect(component.selectedService()).toBeNull();

      expect(el.querySelector('z-alert')).toBeNull();

      const portPanel = requirePanelByTitle(el, 'Port-Radar');
      expect(badgeTexts(portPanel)).toEqual(['0 Ports überwacht']);
      expect(portPanel.querySelector('[role="list"]')).toBeNull();
      expect(normalizeText(portPanel)).toContain(
        'Aktuell sind keine Ports für diesen Workspace hinterlegt.',
      );

      const servicesPanel = requirePanelByTitle(el, 'Lokale Services & DevStack');
      expect(badgeTexts(servicesPanel)).toEqual(['0 / 0 aktiv']);
      expect(servicesPanel.querySelector('[role="status"][aria-busy="true"]')).toBeNull();
      expect(servicesPanel.querySelectorAll('.svc-card')).toHaveLength(0);
      expect(normalizeText(servicesPanel.querySelector('z-empty-state'))).toContain(
        'Keine Services erkannt',
      );

      const logPanel = requirePanelByTitle(el, 'Live-Log-Konsole');
      expect(normalizeText(logPanel.querySelector('z-empty-state'))).toContain(
        'Kein Service für Logs ausgewählt',
      );

      expect(el.querySelectorAll('.svc-dep-chip')).toHaveLength(0);
    });

    it('renders the services empty state for a snapshot with zero services and ports', () => {
      const el = mount({
        snapshot: makeSnapshot({
          services: [],
          ports: [],
          runningCount: 0,
        }),
      });

      const servicesPanel = requirePanelByTitle(el, 'Lokale Services & DevStack');
      expect(badgeTexts(servicesPanel)).toEqual(['0 / 0 aktiv']);
      expect(servicesPanel.querySelectorAll('.svc-card')).toHaveLength(0);
      expect(normalizeText(servicesPanel.querySelector('z-empty-state'))).toContain(
        'Keine Services erkannt',
      );
      expect(el.querySelectorAll('.svc-dep-chip')).toHaveLength(0);
    });

    it('shows skeletons and locks reload while loading without a snapshot', () => {
      const el = mount({ loading: true, snapshot: null });
      const reloadSpy = vi.fn<() => void>();
      component.reloadServices.subscribe(reloadSpy);

      const servicesPanel = requirePanelByTitle(el, 'Lokale Services & DevStack');
      const statusEl = requireEl<HTMLElement>(
        servicesPanel,
        '[role="status"][aria-busy="true"][aria-label="Lokale Services werden geladen"]',
      );
      expect(statusEl.querySelectorAll('z-skeleton')).toHaveLength(3);
      expect(servicesPanel.querySelector('z-empty-state')).toBeNull();

      const reloadBtn = requireButtonByLabel(servicesPanel, 'Neu laden');
      expect(reloadBtn.getAttribute('aria-busy')).toBe('true');
      expect(reloadBtn.getAttribute('aria-disabled')).toBe('true');

      reloadBtn.click();
      expect(reloadSpy).not.toHaveBeenCalled();
    });

    it('keeps rendered service cards visible while reloading with an existing snapshot', () => {
      const el = mount({
        loading: true,
        snapshot: makeSnapshot({ services: [makeService()] }),
      });

      const servicesPanel = requirePanelByTitle(el, 'Lokale Services & DevStack');
      expect(servicesPanel.querySelector('[role="status"][aria-busy="true"]')).toBeNull();
      expect(servicesPanel.querySelectorAll('.svc-card')).toHaveLength(1);
      expect(requireButtonByLabel(servicesPanel, 'Neu laden').getAttribute('aria-busy')).toBe(
        'true',
      );
    });

    it('renders the danger error alert and emits reloadServices on retry click', () => {
      const el = mount({ error: 'Backend antwortet nicht (503)' });
      const reloadSpy = vi.fn<() => void>();
      component.reloadServices.subscribe(reloadSpy);

      const alert = requireEl<HTMLElement>(el, 'z-alert[role="alert"]');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(normalizeText(alert.querySelector('.z-alert__title'))).toBe(
        'Services konnten nicht geladen werden',
      );
      expect(normalizeText(alert.querySelector('.z-alert__body'))).toBe(
        'Backend antwortet nicht (503)',
      );

      const retryBtn = requireButtonByLabel(alert, 'Erneut laden');
      retryBtn.click();
      expect(reloadSpy).toHaveBeenCalledTimes(1);

      updateInputs({ loading: true });
      expect(retryBtn.getAttribute('aria-busy')).toBe('true');
      expect(retryBtn.getAttribute('aria-disabled')).toBe('true');
      retryBtn.click();
      expect(reloadSpy).toHaveBeenCalledTimes(1);

      updateInputs({ error: '', loading: false });
      expect(el.querySelector('z-alert')).toBeNull();
    });

    it('emits reloadServices when clicking Neu laden in the services panel', () => {
      const el = mount();
      const reloadSpy = vi.fn<() => void>();
      component.reloadServices.subscribe(reloadSpy);

      const servicesPanel = requirePanelByTitle(el, 'Lokale Services & DevStack');
      requireButtonByLabel(servicesPanel, 'Neu laden').click();

      expect(reloadSpy).toHaveBeenCalledTimes(1);
    });
  });

  describe('port radar, service cards, and status badges', () => {
    it('renders port radar pills for managed, external, and free ports with conflict indicator', () => {
      const el = mount({
        snapshot: makeSnapshot({
          services: [makeService({ portConflict: true })],
          ports: [
            makePort({ port: 3334, serviceId: 'api', serviceName: 'API Server', inUse: true, managed: true }),
            makePort({ port: 5432, serviceId: 'db', serviceName: '', inUse: true, managed: false }),
            makePort({ port: 4200, serviceId: 'web', serviceName: 'Frontend', inUse: false, managed: false }),
          ],
          runningCount: 1,
        }),
      });

      const portPanel = requirePanelByTitle(el, 'Port-Radar');
      expect(component.portConflictCount()).toBe(1);
      expect(findBadgeByText(portPanel, '3 Ports überwacht')).not.toBeNull();

      const conflictBadge = findBadgeByText(portPanel, 'Konflikt erkannt');
      expect(conflictBadge?.classList.contains('z-badge--warning')).toBe(true);
      expect(conflictBadge?.querySelector('.z-badge__dot')).not.toBeNull();

      const list = requireEl<HTMLElement>(portPanel, '[role="list"][aria-label="Überwachte Ports"]');
      const pills = Array.from(list.querySelectorAll<HTMLElement>('[role="listitem"].svc-port-pill'));
      expect(pills).toHaveLength(3);

      expect(pills[0].classList.contains('svc-port-pill--active')).toBe(true);
      expect(pills[0].classList.contains('svc-port-pill--external')).toBe(false);
      expect(normalizeText(pills[0])).toContain(':3334');
      expect(normalizeText(pills[0])).toContain('API Server');
      const managedBadge = findBadgeByText(pills[0], 'Belegt');
      expect(managedBadge?.classList.contains('z-badge--success')).toBe(true);
      expect(managedBadge?.querySelector('.z-badge__dot')).not.toBeNull();

      expect(pills[1].classList.contains('svc-port-pill--external')).toBe(true);
      expect(pills[1].classList.contains('svc-port-pill--active')).toBe(false);
      expect(normalizeText(pills[1])).toContain(':5432');
      const externalBadge = findBadgeByText(pills[1], 'Extern belegt');
      expect(externalBadge?.classList.contains('z-badge--warning')).toBe(true);
      expect(externalBadge?.querySelector('.z-badge__dot')).not.toBeNull();

      expect(pills[2].classList.contains('svc-port-pill--active')).toBe(false);
      expect(pills[2].classList.contains('svc-port-pill--external')).toBe(false);
      expect(normalizeText(pills[2])).toContain(':4200');
      const freeBadge = findBadgeByText(pills[2], 'Frei');
      expect(freeBadge?.querySelector('.z-badge__dot')).toBeNull();
      expect(freeBadge?.classList.contains('z-badge--success')).toBe(false);
      expect(freeBadge?.classList.contains('z-badge--warning')).toBe(false);
    });

    it('renders status badges, modifiers, metadata, and inline error alerts across all service states', () => {
      const healthySvc = makeService({
        spec: {
          id: 'api',
          name: 'API Server',
          category: 'backend',
          command: 'go run ./cmd/server',
          workingDir: '/repo/api',
          port: 3334,
          autoDiscovered: true,
          restartPolicy: 'always',
          maxRestarts: 0,
        },
        status: 'healthy',
        healthOk: true,
        healthLatencyMs: 14,
        pid: 4120,
        portInUse: true,
      });
      const runningSvc = makeService({
        spec: {
          id: 'web',
          name: 'Web Dev',
          category: 'frontend',
          command: 'npm run start:dev',
          workingDir: '/repo/web',
          port: 4200,
          autoDiscovered: true,
          restartPolicy: 'never',
        },
        status: 'running',
        healthOk: true,
        pid: 5100,
        portInUse: true,
      });
      const startingSvc = makeService({
        spec: {
          id: 'db',
          name: 'Postgres',
          category: 'database',
          command: 'postgres -D data',
          workingDir: '/repo/db',
          port: 5432,
          autoDiscovered: true,
        },
        status: 'starting',
        pid: 5200,
        portInUse: false,
      });
      const crashedSvc = makeService({
        spec: {
          id: 'worker',
          name: 'Queue Worker',
          category: 'worker',
          command: 'go run ./cmd/worker',
          workingDir: '/repo/worker',
          port: 8080,
          healthUrl: 'http://127.0.0.1:8080/health',
          evidence: '.agent/services.json',
          autoDiscovered: false,
          restartPolicy: 'on-failure',
          maxRestarts: 5,
          dependsOn: ['db', 'api'],
        },
        status: 'crashed',
        pid: 9999,
        exitCode: 1,
        lastError: 'bind: address already in use',
        portInUse: true,
        portConflict: true,
        restartCount: 2,
        errorCount: 3,
        warnCount: 2,
        logCount: 12,
      });
      const stoppedSvc = makeService({
        spec: {
          id: 'cron',
          name: 'Cron Job',
          category: 'custom',
          command: './scripts/cron.sh',
          workingDir: '/repo/cron',
          port: undefined,
          autoDiscovered: true,
        },
        status: 'stopped',
        lastError: 'unexpected shutdown',
        portInUse: false,
        logCount: 0,
      });

      const el = mount({
        snapshot: makeSnapshot({
          services: [healthySvc, runningSvc, startingSvc, crashedSvc, stoppedSvc],
          ports: [makePort({ port: 3334 })],
          runningCount: 3,
        }),
      });

      const servicesPanel = requirePanelByTitle(el, 'Lokale Services & DevStack');
      const countBadge = findBadgeByText(servicesPanel, '3 / 5 aktiv');
      expect(countBadge?.classList.contains('z-badge--info')).toBe(true);
      expect(countBadge?.querySelector('.z-badge__dot')).not.toBeNull();

      const cards = Array.from(servicesPanel.querySelectorAll<HTMLElement>('.svc-card'));
      expect(cards).toHaveLength(5);

      // healthy
      expect(cards[0].classList.contains('svc-card--healthy')).toBe(true);
      expect(findBadgeByText(cards[0], 'Gesund')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadgeByText(cards[0], 'Gesund · 14 ms')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadgeByText(cards[0], 'Backend')).not.toBeNull();
      expect(findBadgeByText(cards[0], 'Auto-erkannt')?.classList.contains('z-badge--info')).toBe(true);
      expect(findBadgeByText(cards[0], 'PID 4120')).not.toBeNull();
      expect(findBadgeByText(cards[0], 'Auto-Restart: always')?.classList.contains('z-badge--info')).toBe(true);
      expect(cards[0].querySelector('.svc-error-line')).toBeNull();

      // running with healthOk but without healthLatencyMs
      expect(cards[1].classList.contains('svc-card--running')).toBe(true);
      expect(cards[1].classList.contains('svc-card--healthy')).toBe(true);
      expect(findBadgeByText(cards[1], 'Läuft')?.classList.contains('z-badge--info')).toBe(true);
      expect(findBadgeByText(cards[1], 'Gesund')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadgeByText(cards[1], 'Frontend')).not.toBeNull();
      expect(findBadgeByText(cards[1], 'Port :4200')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadgeByText(cards[1], 'PID 5100')).not.toBeNull();
      expect(badgeTexts(cards[1]).some((t) => t.startsWith('Auto-Restart:'))).toBe(false);

      // starting
      expect(cards[2].classList.contains('svc-card--running')).toBe(true);
      expect(findBadgeByText(cards[2], 'Startet…')?.classList.contains('z-badge--info')).toBe(true);
      expect(findBadgeByText(cards[2], 'Datenbank')).not.toBeNull();
      expect(findBadgeByText(cards[2], 'PID 5200')).not.toBeNull();
      const dbPortBadge = findBadgeByText(cards[2], 'Port :5432');
      expect(dbPortBadge?.classList.contains('z-badge--success')).toBe(false);
      expect(dbPortBadge?.classList.contains('z-badge--warning')).toBe(false);

      // crashed custom service with conflict, restarts, dependencies, exit code error alert
      expect(cards[3].classList.contains('svc-card--crashed')).toBe(true);
      expect(cards[3].classList.contains('svc-card--conflict')).toBe(true);
      expect(findBadgeByText(cards[3], 'Abgestürzt')?.classList.contains('z-badge--danger')).toBe(true);
      expect(findBadgeByText(cards[3], 'Worker')).not.toBeNull();
      expect(findBadgeByText(cards[3], 'Benutzerdefiniert')?.classList.contains('z-badge--info')).toBe(false);
      expect(findBadgeByText(cards[3], 'Port :8080')?.classList.contains('z-badge--warning')).toBe(true);
      expect(findBadgeByText(cards[3], 'Port-Konflikt')?.classList.contains('z-badge--warning')).toBe(true);
      expect(findBadgeByText(cards[3], 'PID 9999')).toBeNull();
      expect(findBadgeByText(cards[3], 'Restarts: 2')?.classList.contains('z-badge--warning')).toBe(true);
      expect(findBadgeByText(cards[3], 'Auto-Restart: on-failure (max 5)')?.classList.contains('z-badge--info')).toBe(true);
      expect(findBadgeByText(cards[3], '3 Fehler')?.classList.contains('z-badge--danger')).toBe(true);
      expect(findBadgeByText(cards[3], '2 Warnungen')?.classList.contains('z-badge--warning')).toBe(true);
      const crashedText = normalizeText(cards[3]);
      expect(crashedText).toContain('Verzeichnis: /repo/worker');
      expect(crashedText).toContain('Health: http://127.0.0.1:8080/health');
      expect(crashedText).toContain('DependsOn: db, api');
      expect(crashedText).toContain('Quelle: .agent/services.json');
      expect(crashedText).toContain('12 Log-Zeilen');
      const crashedErr = requireEl<HTMLElement>(cards[3], '.svc-error-line[role="alert"]');
      expect(normalizeText(crashedErr)).toBe(
        'Letzter Fehler (Exit 1): bind: address already in use',
      );

      // stopped auto-discovered custom-category service with lastError and no exitCode
      expect(findBadgeByText(cards[4], 'Gestoppt')?.classList.contains('z-badge--danger')).toBe(false);
      expect(findBadgeByText(cards[4], 'Auto-erkannt')?.classList.contains('z-badge--info')).toBe(true);
      expect(findBadgeByText(cards[4], 'Benutzerdefiniert')).not.toBeNull();
      expect(findButtonByLabel(cards[4], 'Löschen')).toBeNull();
      expect(badgeTexts(cards[4]).some((t) => t.startsWith('Port :'))).toBe(false);
      expect(normalizeText(cards[4])).not.toContain('Log-Zeilen');
      const stoppedErr = requireEl<HTMLElement>(cards[4], '.svc-error-line[role="alert"]');
      expect(normalizeText(stoppedErr)).toBe('Letzter Fehler: unexpected shutdown');
    });

    it('highlights the selected service card and resolves selectedService for the log console', () => {
      const apiSvc = makeService({ spec: { id: 'api', name: 'API Server' } });
      const workerSvc = makeService({ spec: { id: 'worker', name: 'Queue Worker' } });
      const el = mount({
        snapshot: makeSnapshot({ services: [apiSvc, workerSvc], runningCount: 2 }),
        selectedServiceId: 'worker',
      });

      expect(component.selectedService()).toEqual(workerSvc);

      const cards = Array.from(el.querySelectorAll<HTMLElement>('.svc-card'));
      expect(cards[0].classList.contains('svc-card--selected')).toBe(false);
      expect(requireButtonByLabel(cards[0], 'Logs anzeigen').classList.contains('z-btn--secondary')).toBe(true);
      expect(cards[1].classList.contains('svc-card--selected')).toBe(true);
      expect(requireButtonByLabel(cards[1], 'Logs anzeigen').classList.contains('z-btn--primary')).toBe(true);

      const logPanel = requirePanelByTitle(el, 'Live-Log-Konsole');
      expect(logPanel.querySelector('z-empty-state')).toBeNull();
      expect(findBadgeByText(logPanel, 'Queue Worker')).not.toBeNull();

      updateInputs({ selectedServiceId: 'missing-id' });
      expect(component.selectedService()).toBeNull();
      expect(normalizeText(logPanel.querySelector('z-empty-state'))).toContain(
        'Kein Service für Logs ausgewählt',
      );
    });
  });

  describe('service control, selection, debug, and log console outputs', () => {
    it('emits controlService (start/stop/restart), selectServiceLogs, debugWithAi, and deleteService', () => {
      const stoppedCustom = makeService({
        spec: { id: 'custom-api', name: 'Custom API', autoDiscovered: false },
        status: 'stopped',
      });
      const runningAuto = makeService({
        spec: { id: 'auto-web', name: 'Auto Web', autoDiscovered: true },
        status: 'running',
      });

      const el = mount({
        snapshot: makeSnapshot({ services: [stoppedCustom, runningAuto], runningCount: 1 }),
      });

      const controlSpy = vi.fn<(event: { service: ServiceRuntime; action: ServiceControlAction }) => void>();
      const deleteSpy = vi.fn<(service: ServiceRuntime) => void>();
      const selectSpy = vi.fn<(service: ServiceRuntime) => void>();
      const debugSpy = vi.fn<(event: { service: ServiceRuntime; focus?: string }) => void>();

      component.controlService.subscribe(controlSpy);
      component.deleteService.subscribe(deleteSpy);
      component.selectServiceLogs.subscribe(selectSpy);
      component.debugWithAi.subscribe(debugSpy);

      const cards = Array.from(el.querySelectorAll<HTMLElement>('.svc-card'));

      // Stopped custom service exposes Start and Löschen (not Stop)
      expect(findButtonByLabel(cards[0], 'Stop')).toBeNull();
      requireButtonByLabel(cards[0], 'Start').click();
      requireButtonByLabel(cards[0], 'Restart').click();
      requireButtonByLabel(cards[0], 'Logs anzeigen').click();
      requireButtonByLabel(cards[0], 'Mit KI debuggen').click();
      requireButtonByLabel(cards[0], 'Löschen').click();

      // Running auto-discovered service exposes Stop (not Start or Löschen)
      expect(findButtonByLabel(cards[1], 'Start')).toBeNull();
      expect(findButtonByLabel(cards[1], 'Löschen')).toBeNull();
      requireButtonByLabel(cards[1], 'Stop').click();

      expect(controlSpy.mock.calls).toEqual([
        [{ service: stoppedCustom, action: 'start' }],
        [{ service: stoppedCustom, action: 'restart' }],
        [{ service: runningAuto, action: 'stop' }],
      ]);
      expect(selectSpy).toHaveBeenCalledWith(stoppedCustom);
      expect(debugSpy).toHaveBeenCalledWith({ service: stoppedCustom });
      expect(deleteSpy).toHaveBeenCalledWith(stoppedCustom);
    });

    it('locks only the busy service control buttons and sets aria-busy on the active action', () => {
      const busySvc = makeService({
        spec: { id: 'svc-a', name: 'Service A', autoDiscovered: false },
        status: 'stopped',
      });
      const idleSvc = makeService({
        spec: { id: 'svc-b', name: 'Service B', autoDiscovered: false },
        status: 'running',
      });

      const el = mount({
        snapshot: makeSnapshot({ services: [busySvc, idleSvc], runningCount: 1 }),
        busyServiceId: 'svc-a',
        busyServiceAction: 'start',
      });

      const cards = Array.from(el.querySelectorAll<HTMLElement>('.svc-card'));
      expect(requireButtonByLabel(cards[0], 'Start').disabled).toBe(true);
      expect(requireButtonByLabel(cards[0], 'Start').getAttribute('aria-busy')).toBe('true');
      expect(requireButtonByLabel(cards[0], 'Restart').disabled).toBe(true);
      expect(requireButtonByLabel(cards[0], 'Restart').getAttribute('aria-busy')).toBeNull();
      expect(requireButtonByLabel(cards[0], 'Löschen').disabled).toBe(true);
      expect(requireButtonByLabel(cards[0], 'Löschen').getAttribute('aria-busy')).toBeNull();
      expect(requireButtonByLabel(cards[0], 'Logs anzeigen').disabled).toBe(false);
      expect(requireButtonByLabel(cards[0], 'Mit KI debuggen').disabled).toBe(false);

      expect(requireButtonByLabel(cards[1], 'Stop').disabled).toBe(false);
      expect(requireButtonByLabel(cards[1], 'Restart').disabled).toBe(false);
      expect(requireButtonByLabel(cards[1], 'Löschen').disabled).toBe(false);

      updateInputs({ busyServiceAction: 'restart' });
      expect(requireButtonByLabel(cards[0], 'Start').getAttribute('aria-busy')).toBeNull();
      expect(requireButtonByLabel(cards[0], 'Restart').getAttribute('aria-busy')).toBe('true');

      updateInputs({ busyServiceAction: 'delete' });
      expect(requireButtonByLabel(cards[0], 'Delete' === 'Delete' ? 'Löschen' : '').getAttribute('aria-busy')).toBe('true');

      updateInputs({ busyServiceId: 'svc-b', busyServiceAction: 'stop' });
      expect(requireButtonByLabel(cards[1], 'Stop').disabled).toBe(true);
      expect(requireButtonByLabel(cards[1], 'Stop').getAttribute('aria-busy')).toBe('true');
      expect(requireButtonByLabel(cards[0], 'Start').disabled).toBe(false);
    });

    it('locks AI debug buttons on both card and log console when debuggingServiceId matches', () => {
      const apiSvc = makeService({ spec: { id: 'api', name: 'API Server' } });
      const el = mount({
        snapshot: makeSnapshot({ services: [apiSvc] }),
        selectedServiceId: 'api',
        debuggingServiceId: 'api',
      });

      const card = requireEl<HTMLElement>(el, '.svc-card');
      const cardDebugBtn = requireButtonByLabel(card, 'Mit KI debuggen');
      expect(cardDebugBtn.disabled).toBe(true);
      expect(cardDebugBtn.getAttribute('aria-busy')).toBe('true');

      const logPanel = requirePanelByTitle(el, 'Live-Log-Konsole');
      const consoleDebugBtn = requireButtonByLabel(logPanel, 'Fehler an KI senden');
      expect(consoleDebugBtn.disabled).toBe(true);
      expect(consoleDebugBtn.getAttribute('aria-busy')).toBe('true');
    });

    it('forwards live log console outputs and applies search, error filter, and cleared marker', () => {
      const apiSvc = makeService({ spec: { id: 'api', name: 'API Server' } });
      const oldLine = makeLogLine({
        timestamp: '2026-12-27T09:59:00Z',
        stream: 'stdout',
        level: 'info',
        text: 'old boot message',
      });
      const infoLine = makeLogLine({
        timestamp: '2026-12-27T10:00:00Z',
        stream: 'stdout',
        level: 'info',
        text: 'health ok',
      });
      const errLine = makeLogLine({
        timestamp: '2026-12-27T10:01:00Z',
        stream: 'stderr',
        level: 'error',
        text: 'panic: database unavailable',
      });

      const el = mount({
        snapshot: makeSnapshot({ services: [apiSvc] }),
        selectedServiceId: 'api',
        serviceLogs: [oldLine, infoLine, errLine],
        logClearedMarker: { ts: '2026-12-27T09:59:00Z', skipSameTs: 1 },
        logErrorsOnly: true,
        logSearchQuery: 'database',
        autoRefreshLogs: true,
      });

      const searchSpy = vi.fn<(q: string) => void>();
      const errorsOnlySpy = vi.fn<(flag: boolean) => void>();
      const autoRefreshSpy = vi.fn<(flag: boolean) => void>();
      const refreshSpy = vi.fn<(serviceId: string) => void>();
      const clearSpy = vi.fn<() => void>();
      const copySpy = vi.fn<(lines: readonly ServiceLogLine[]) => void>();
      const debugSpy = vi.fn<(event: { service: ServiceRuntime; focus?: string }) => void>();

      component.logSearchQueryChange.subscribe(searchSpy);
      component.logErrorsOnlyChange.subscribe(errorsOnlySpy);
      component.autoRefreshChange.subscribe(autoRefreshSpy);
      component.refreshLogs.subscribe(refreshSpy);
      component.clearLogs.subscribe(clearSpy);
      component.copyLogs.subscribe(copySpy);
      component.debugWithAi.subscribe(debugSpy);

      const logPanel = requirePanelByTitle(el, 'Live-Log-Konsole');
      expect(findBadgeByText(logPanel, '1 / 2 Zeilen')).not.toBeNull();
      expect(normalizeText(logPanel)).toContain('panic: database unavailable');
      expect(normalizeText(logPanel)).not.toContain('old boot message');

      requireButtonByLabel(logPanel, 'Logs aktualisieren').click();
      requireButtonByLabel(logPanel, 'Leeren').click();
      requireButtonByLabel(logPanel, 'Kopieren').click();
      requireButtonByLabel(logPanel, 'Fehler an KI senden').click();

      const searchInput = requireEl<HTMLInputElement>(logPanel, '#svc-log-search');
      searchInput.value = 'panic';
      searchInput.dispatchEvent(new Event('input'));

      const checkboxes = Array.from(
        logPanel.querySelectorAll<HTMLInputElement>('z-checkbox input[type="checkbox"]'),
      );
      expect(checkboxes).toHaveLength(3);
      checkboxes[0].checked = false;
      checkboxes[0].dispatchEvent(new Event('change'));
      checkboxes[1].checked = false;
      checkboxes[1].dispatchEvent(new Event('change'));

      expect(refreshSpy).toHaveBeenCalledWith('api');
      expect(clearSpy).toHaveBeenCalledTimes(1);
      expect(copySpy).toHaveBeenCalledWith([errLine]);
      expect(debugSpy).toHaveBeenCalledTimes(1);
      expect(debugSpy.mock.calls[0][0].service).toEqual(apiSvc);
      expect(debugSpy.mock.calls[0][0].focus).toContain('panic: database unavailable');
      expect(debugSpy.mock.calls[0][0].focus).toContain('database');
      expect(searchSpy).toHaveBeenCalledWith('panic');
      expect(errorsOnlySpy).toHaveBeenCalledWith(false);
      expect(autoRefreshSpy).toHaveBeenCalledWith(false);
    });
  });

  describe('custom service form, validation, and draft helpers', () => {
    it('renders the disclosure section and validates submit/reset button states', () => {
      const el = mount({
        workspacePath: '/srv/custom-workspace',
        customFormDraft: {
          ...createInitialCustomServiceDraft(),
          name: '   ',
          command: 'npm run dev',
        },
      });

      const submitSpy = vi.fn<() => void>();
      const resetSpy = vi.fn<() => void>();
      component.submitCustomService.subscribe(submitSpy);
      component.resetCustomService.subscribe(resetSpy);

      const formPanel = requirePanelByTitle(el, 'Eigenen Service registrieren');
      expect(normalizeText(formPanel.querySelector('summary'))).toContain(
        'Formular für benutzerdefinierten Service öffnen',
      );
      expect(requireEl<HTMLInputElement>(formPanel, '#svc-new-workdir').placeholder).toBe(
        '/srv/custom-workspace',
      );

      const submitBtn = requireButtonByLabel(formPanel, 'Service anlegen');
      const resetBtn = requireButtonByLabel(formPanel, 'Zurücksetzen');

      // Whitespace-only name disables submit
      expect(submitBtn.disabled).toBe(true);
      expect(resetBtn.disabled).toBe(false);

      // Whitespace-only command also disables submit
      updateInputs({
        customFormDraft: {
          ...createInitialCustomServiceDraft(),
          name: 'Gateway',
          command: '   ',
        },
      });
      expect(submitBtn.disabled).toBe(true);

      // Valid draft enables submit and emits submit/reset
      updateInputs({
        customFormDraft: {
          ...createInitialCustomServiceDraft(),
          name: 'Gateway',
          command: 'node server.js',
        },
      });
      expect(submitBtn.disabled).toBe(false);
      submitBtn.click();
      resetBtn.click();
      expect(submitSpy).toHaveBeenCalledTimes(1);
      expect(resetSpy).toHaveBeenCalledTimes(1);

      // Creating state locks both buttons and sets aria-busy on submit
      updateInputs({ creatingService: true });
      expect(submitBtn.disabled).toBe(true);
      expect(submitBtn.getAttribute('aria-busy')).toBe('true');
      expect(resetBtn.disabled).toBe(true);
    });

    it('emits merged customFormDraftChange updates without mutating input draft and validates restart policy', () => {
      const initialDraft = createInitialCustomServiceDraft();
      const el = mount({ customFormDraft: initialDraft });
      const draftSpy = vi.fn<(draft: CustomServiceFormDraft) => void>();
      component.customFormDraftChange.subscribe(draftSpy);

      const nameInput = requireEl<HTMLInputElement>(el, '#svc-new-name');
      nameInput.value = 'API Gateway';
      nameInput.dispatchEvent(new Event('input'));

      const categorySelect = requireEl<HTMLSelectElement>(el, '#svc-new-category');
      categorySelect.value = 'backend';
      categorySelect.dispatchEvent(new Event('change'));

      const commandInput = requireEl<HTMLInputElement>(el, '#svc-new-command');
      commandInput.value = 'go run ./cmd/gw';
      commandInput.dispatchEvent(new Event('input'));

      const portInput = requireEl<HTMLInputElement>(el, '#svc-new-port');
      portInput.value = '8081';
      portInput.dispatchEvent(new Event('input'));

      const healthInput = requireEl<HTMLInputElement>(el, '#svc-new-health');
      healthInput.value = 'http://127.0.0.1:8081/health';
      healthInput.dispatchEvent(new Event('input'));

      const workdirInput = requireEl<HTMLInputElement>(el, '#svc-new-workdir');
      workdirInput.value = 'apps/gateway';
      workdirInput.dispatchEvent(new Event('input'));

      const policySelect = requireEl<HTMLSelectElement>(el, '#svc-new-restart-policy');
      policySelect.value = 'on-failure';
      policySelect.dispatchEvent(new Event('change'));

      const maxRestartsInput = requireEl<HTMLInputElement>(el, '#svc-new-max-restarts');
      maxRestartsInput.value = '7';
      maxRestartsInput.dispatchEvent(new Event('input'));

      const dependsOnInput = requireEl<HTMLInputElement>(el, '#svc-new-depends-on');
      dependsOnInput.value = 'db, redis';
      dependsOnInput.dispatchEvent(new Event('input'));

      const afterDom = {
        ...initialDraft,
        name: 'API Gateway',
        category: 'backend',
        command: 'go run ./cmd/gw',
        port: '8081',
        healthUrl: 'http://127.0.0.1:8081/health',
        workingDir: 'apps/gateway',
        restartPolicy: 'on-failure' as const,
        maxRestarts: '7',
        dependsOn: 'db, redis',
      };
      expect(draftSpy.mock.calls).toEqual([
        [{ ...initialDraft, name: 'API Gateway' }],
        [{ ...initialDraft, name: 'API Gateway', category: 'backend' }],
        [{ ...initialDraft, name: 'API Gateway', category: 'backend', command: 'go run ./cmd/gw' }],
        [
          {
            ...initialDraft,
            name: 'API Gateway',
            category: 'backend',
            command: 'go run ./cmd/gw',
            port: '8081',
          },
        ],
        [
          {
            ...initialDraft,
            name: 'API Gateway',
            category: 'backend',
            command: 'go run ./cmd/gw',
            port: '8081',
            healthUrl: 'http://127.0.0.1:8081/health',
          },
        ],
        [
          {
            ...initialDraft,
            name: 'API Gateway',
            category: 'backend',
            command: 'go run ./cmd/gw',
            port: '8081',
            healthUrl: 'http://127.0.0.1:8081/health',
            workingDir: 'apps/gateway',
          },
        ],
        [
          {
            ...initialDraft,
            name: 'API Gateway',
            category: 'backend',
            command: 'go run ./cmd/gw',
            port: '8081',
            healthUrl: 'http://127.0.0.1:8081/health',
            workingDir: 'apps/gateway',
            restartPolicy: 'on-failure',
          },
        ],
        [
          {
            ...initialDraft,
            name: 'API Gateway',
            category: 'backend',
            command: 'go run ./cmd/gw',
            port: '8081',
            healthUrl: 'http://127.0.0.1:8081/health',
            workingDir: 'apps/gateway',
            restartPolicy: 'on-failure',
            maxRestarts: '7',
          },
        ],
        [afterDom],
      ]);

      // Null numeric values normalize to empty strings; invalid restart policy is ignored
      draftSpy.mockClear();
      component.onNumericDraftChange('port', null);
      component.onNumericDraftChange('maxRestarts', null);
      component.onRestartPolicyChange('always');
      component.onRestartPolicyChange('unsupported-policy');

      expect(draftSpy.mock.calls).toEqual([
        [{ ...afterDom, port: '' }],
        [{ ...afterDom, port: '', maxRestarts: '' }],
        [{ ...afterDom, port: '', maxRestarts: '', restartPolicy: 'always' }],
      ]);
      expect(initialDraft).toEqual(createInitialCustomServiceDraft());
    });

    it('renders dependency chips and appends unique service IDs to dependsOn', () => {
      const apiSvc = makeService({ spec: { id: 'api', name: 'API Server' } });
      const dbSvc = makeService({ spec: { id: 'db', name: 'Postgres' } });
      const el = mount({
        snapshot: makeSnapshot({ services: [apiSvc, dbSvc] }),
        customFormDraft: createInitialCustomServiceDraft(),
      });

      const draftSpy = vi.fn<(draft: CustomServiceFormDraft) => void>();
      component.customFormDraftChange.subscribe(draftSpy);

      const chips = Array.from(el.querySelectorAll<HTMLButtonElement>('.svc-dep-chip'));
      expect(chips.map((c) => normalizeText(c))).toEqual(['+ api', '+ db']);

      chips[0].click();
      expect(draftSpy).toHaveBeenLastCalledWith({
        ...createInitialCustomServiceDraft(),
        dependsOn: 'api',
      });

      updateInputs({
        customFormDraft: { ...createInitialCustomServiceDraft(), dependsOn: 'api' },
      });
      chips[1].click();
      expect(draftSpy).toHaveBeenLastCalledWith({
        ...createInitialCustomServiceDraft(),
        dependsOn: 'api, db',
      });

      // Duplicate ID must not emit a change
      draftSpy.mockClear();
      updateInputs({
        customFormDraft: { ...createInitialCustomServiceDraft(), dependsOn: 'api, db' },
      });
      chips[0].click();
      expect(draftSpy).not.toHaveBeenCalled();
    });
  });
});
