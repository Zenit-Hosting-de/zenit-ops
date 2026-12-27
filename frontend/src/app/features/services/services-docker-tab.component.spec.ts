import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  DockerComposeAction,
  DockerContainerInspect,
  DockerContainerStats,
} from '../../core/devops-deep-api.service';
import type {
  ComposeStackInfo,
  DockerActionResult,
  DockerContainerInfo,
  DockerOverview,
} from '../../core/models';
import { ServicesDockerTabComponent } from './services-docker-tab.component';
import { formatInspectJson } from './services-ui.util';
import type {
  DockerContainerAction,
  DockerContainerBusyAction,
  DockerDetailTab,
} from './services-ui.util';

function makeStack(overrides: Partial<ComposeStackInfo> = {}): ComposeStackInfo {
  return {
    id: 'stack-core',
    name: 'core',
    filePath: '/repo/zenit-ops/docker-compose.yml',
    workingDir: '/repo/zenit-ops',
    layerName: 'Backend',
    services: ['postgres', 'redis'],
    runningHint: 2,
    ...overrides,
  };
}

function makeContainer(overrides: Partial<DockerContainerInfo> = {}): DockerContainerInfo {
  return {
    id: 'cnt-1',
    name: 'zenit-postgres',
    image: 'postgres:16-alpine',
    state: 'running',
    status: 'Up 3 hours',
    ports: '5432->5432/tcp',
    project: 'core',
    service: 'postgres',
    ...overrides,
  };
}

function makeOverview(overrides: Partial<DockerOverview> = {}): DockerOverview {
  const statusOverrides = overrides.status;
  return {
    status: {
      available: true,
      composeV2: true,
      clientVersion: '27.1.0',
      serverVersion: '27.1.1',
      runningCount: 1,
      totalCount: 1,
      ...statusOverrides,
    },
    containers: overrides.containers ?? [makeContainer()],
    stacks: overrides.stacks ?? [makeStack()],
  };
}

function makeInspect(overrides: Partial<DockerContainerInspect> = {}): DockerContainerInspect {
  return {
    id: 'cnt-1',
    name: 'zenit-postgres',
    image: 'postgres:16-alpine',
    state: 'running',
    status: 'Up 3 hours',
    health: 'healthy',
    restartCount: 2,
    workingDir: '/app',
    command: ['postgres', '-c', 'max_connections=100'],
    env: {
      LOG_LEVEL: 'info',
      APP_ENV: 'production',
      DB_PASSWORD: '[REDACTED]',
    },
    mounts: [
      {
        type: 'volume',
        source: 'pgdata',
        destination: '/var/lib/postgresql/data',
        rw: true,
      },
      {
        type: 'bind',
        source: '/repo/init.sql',
        destination: '/docker-entrypoint-initdb.d/init.sql',
        rw: false,
      },
    ],
    ports: [
      { containerPort: '5432/tcp', hostIp: '127.0.0.1', hostPort: '5432' },
      { containerPort: '9187/tcp' },
    ],
    networks: ['core_default', 'monitoring'],
    ...overrides,
  };
}

function makeStats(overrides: Partial<DockerContainerStats> = {}): DockerContainerStats {
  return {
    id: 'cnt-1',
    name: 'zenit-postgres',
    cpuPerc: '12.4%',
    memUsage: '256MiB / 2GiB',
    memPerc: '12.5%',
    netIO: '1.2MB / 850kB',
    blockIO: '4.1MB / 9.8MB',
    pids: '42',
    ...overrides,
  };
}

function makeActionResult(overrides: Partial<DockerActionResult> = {}): DockerActionResult {
  return {
    ok: true,
    action: 'up',
    target: 'core',
    output: 'Container zenit-postgres Started',
    message: 'Stack erfolgreich gestartet.',
    ...overrides,
  };
}

interface DockerTabInputValues {
  overview: DockerOverview | null;
  loading: boolean;
  error: string;
  busyStackPath: string;
  busyStackAction: DockerComposeAction | '';
  busyContainerId: string;
  busyContainerAction: DockerContainerBusyAction;
  dockerRemoveForce: boolean;
  lastAction: DockerActionResult | null;
  selectedContainer: DockerContainerInfo | null;
  detailTab: DockerDetailTab;
  containerLogs: string;
  loadingContainerLogs: boolean;
  dockerLogTail: number;
  containerInspect: DockerContainerInspect | null;
  loadingContainerInspect: boolean;
  containerInspectError: string;
  containerStats: DockerContainerStats | null;
  loadingContainerStats: boolean;
  containerStatsError: string;
  dockerExecCommand: string;
  runningContainerExec: boolean;
  dockerExecError: string;
  dockerExecResult: DockerActionResult | null;
}

function visibleText(el: Element | null): string {
  if (!el) return '';
  const clone = el.cloneNode(true) as Element;
  clone.querySelectorAll('z-icon, z-spinner').forEach((node) => node.remove());
  return clone.textContent?.replace(/\s+/g, ' ').trim() ?? '';
}

describe('ServicesDockerTabComponent', () => {
  let fixture: ComponentFixture<ServicesDockerTabComponent> | null;
  let component: ServicesDockerTabComponent;
  let httpMock: HttpTestingController;

  function host(): HTMLElement {
    if (!fixture) {
      throw new Error('Component fixture is not mounted.');
    }
    return fixture.nativeElement as HTMLElement;
  }

  function setInputs(inputs: Partial<DockerTabInputValues>): void {
    if (!fixture) {
      throw new Error('Component fixture is not mounted.');
    }
    for (const [key, value] of Object.entries(inputs) as Array<
      [keyof DockerTabInputValues, DockerTabInputValues[keyof DockerTabInputValues]]
    >) {
      fixture.componentRef.setInput(key, value);
    }
    fixture.detectChanges();
  }

  function findPanel(title: string): HTMLElement | null {
    const panels = Array.from(host().querySelectorAll<HTMLElement>('z-panel'));
    return (
      panels.find((panel) => visibleText(panel.querySelector('.z-panel__title')) === title) ?? null
    );
  }

  function requirePanel(title: string): HTMLElement {
    const panel = findPanel(title);
    if (!panel) {
      throw new Error(`Expected panel "${title}" to be rendered.`);
    }
    return panel;
  }

  function findButton(container: Element, label: string): HTMLButtonElement {
    const match = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(
      (btn) => visibleText(btn) === label,
    );
    if (!match) {
      throw new Error(`Expected button "${label}" to exist.`);
    }
    return match;
  }

  function findAlert(title: string): HTMLElement | null {
    const alerts = Array.from(host().querySelectorAll<HTMLElement>('z-alert'));
    return (
      alerts.find((alert) => visibleText(alert.querySelector('.z-alert__title')) === title) ?? null
    );
  }

  beforeEach(() => {
    fixture = null;
    TestBed.configureTestingModule({
      imports: [ServicesDockerTabComponent],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    httpMock = TestBed.inject(HttpTestingController);

    fixture = TestBed.createComponent(ServicesDockerTabComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = null;
    httpMock.verify();
    vi.restoreAllMocks();
  });

  describe('creation, idle, error, and initial loading states', () => {
    it('creates with safe defaults and renders nothing when overview is null and not loading', () => {
      expect(component).toBeTruthy();
      expect(component.inspectEnvEntries()).toEqual([]);
      expect(host().querySelector('z-alert')).toBeNull();
      expect(host().querySelector('z-panel')).toBeNull();
      expect(host().querySelector('.svc-context-bar')).toBeNull();
      httpMock.expectNone((req) => req.url.startsWith('/api/'));
    });

    it('renders the initial loading skeleton panel when overview is null and loading is true', () => {
      setInputs({ loading: true });

      const panel = requirePanel('Docker & Compose wird geprüft');
      const status = panel.querySelector<HTMLElement>('[role="status"]');
      expect(status?.getAttribute('aria-busy')).toBe('true');
      expect(status?.getAttribute('aria-label')).toBe('Docker-Übersicht wird geladen');
      expect(panel.querySelectorAll('z-skeleton')).toHaveLength(3);
      expect(findPanel('Erkannte Docker Compose Stacks')).toBeNull();
    });

    it('renders the danger error alert and emits reloadDocker when clicking retry', () => {
      const onReload = vi.fn<() => void>();
      component.reloadDocker.subscribe(onReload);

      setInputs({ error: 'Daemon antwortet nicht (ECONNREFUSED)' });

      const alert = findAlert('Docker-Übersicht konnte nicht geladen werden');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('alert');
      expect(visibleText(alert?.querySelector('.z-alert__body') ?? null)).toBe(
        'Daemon antwortet nicht (ECONNREFUSED)',
      );

      if (!alert) return;
      const retryBtn = findButton(alert, 'Erneut prüfen');
      expect(retryBtn.getAttribute('aria-busy')).toBeNull();
      retryBtn.click();
      expect(onReload).toHaveBeenCalledTimes(1);
    });

    it('locks the retry button inside the error alert while loading is true', () => {
      const onReload = vi.fn<() => void>();
      component.reloadDocker.subscribe(onReload);

      setInputs({
        error: 'Timeout beim Laden',
        loading: true,
        overview: makeOverview(),
      });

      const alert = findAlert('Docker-Übersicht konnte nicht geladen werden');
      expect(alert).not.toBeNull();
      expect(findPanel('Erkannte Docker Compose Stacks')).not.toBeNull();
      expect(findPanel('Docker & Compose wird geprüft')).toBeNull();

      if (!alert) return;
      const retryBtn = findButton(alert, 'Erneut prüfen');
      expect(retryBtn.disabled).toBe(false);
      expect(retryBtn.getAttribute('aria-busy')).toBe('true');
      expect(retryBtn.getAttribute('aria-disabled')).toBe('true');
      expect(retryBtn.querySelector('z-spinner')).not.toBeNull();
      retryBtn.click();
      expect(onReload).not.toHaveBeenCalled();
    });
  });

  describe('unavailable state and runtime info bar', () => {
    it('shows the custom unavailable message, hides containers, and disables stack actions', () => {
      const onReload = vi.fn<() => void>();
      const onCompose = vi.fn<(payload: { stack: ComposeStackInfo; action: DockerComposeAction }) => void>();
      component.reloadDocker.subscribe(onReload);
      component.composeAction.subscribe(onCompose);

      setInputs({
        overview: makeOverview({
          status: {
            available: false,
            composeV2: false,
            runningCount: 0,
            totalCount: 0,
            message: 'Docker Socket /var/run/docker.sock ist nicht erreichbar.',
          },
          containers: [makeContainer()],
          stacks: [makeStack()],
        }),
        selectedContainer: makeContainer(),
      });

      const alert = findAlert('Docker ist auf diesem System derzeit nicht verfügbar');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--info')).toBe(true);
      expect(visibleText(alert?.querySelector('.z-alert__body') ?? null)).toBe(
        'Docker Socket /var/run/docker.sock ist nicht erreichbar.',
      );

      if (alert) {
        findButton(alert, 'Erneut prüfen').click();
      }
      expect(onReload).toHaveBeenCalledTimes(1);

      expect(host().querySelector('.svc-context-bar')).toBeNull();
      expect(findPanel('Docker Container')).toBeNull();
      expect(findPanel('Container-Inspektor — zenit-postgres')).toBeNull();

      const stacksPanel = requirePanel('Erkannte Docker Compose Stacks');
      const card = stacksPanel.querySelector<HTMLElement>('.svc-stack-card');
      expect(card).not.toBeNull();
      if (!card) return;
      const buttons = Array.from(card.querySelectorAll<HTMLButtonElement>('button'));
      expect(buttons).toHaveLength(7);
      for (const btn of buttons) {
        expect(btn.disabled).toBe(true);
        btn.click();
      }
      expect(onCompose).not.toHaveBeenCalled();
    });

    it('falls back to the default unavailable hint when status.message is empty', () => {
      setInputs({
        overview: makeOverview({
          status: {
            available: false,
            composeV2: false,
            runningCount: 0,
            totalCount: 0,
          },
          stacks: [],
          containers: [],
        }),
      });

      const alert = findAlert('Docker ist auf diesem System derzeit nicht verfügbar');
      expect(visibleText(alert?.querySelector('.z-alert__body') ?? null)).toContain(
        'Docker Daemon oder Docker CLI wurden nicht gefunden oder sind aktuell nicht gestartet.',
      );
    });

    it('renders runtime badges with versions and emits reloadDocker from refresh button', () => {
      const onReload = vi.fn<() => void>();
      component.reloadDocker.subscribe(onReload);

      setInputs({ overview: makeOverview() });

      const bar = host().querySelector<HTMLElement>('.svc-context-bar');
      expect(bar).not.toBeNull();
      const badges = Array.from(bar?.querySelectorAll('z-badge') ?? []);
      expect(badges.map((b) => visibleText(b))).toEqual([
        'Docker bereit',
        'Compose V2 verfügbar',
        'Client 27.1.0',
        'Engine 27.1.1',
      ]);
      expect(badges[0].classList.contains('z-badge--success')).toBe(true);
      expect(badges[0].querySelector('.z-badge__dot')).not.toBeNull();
      expect(badges[1].classList.contains('z-badge--info')).toBe(true);

      if (bar) {
        findButton(bar, 'Docker aktualisieren').click();
      }
      expect(onReload).toHaveBeenCalledTimes(1);
    });

    it('renders Compose V2 warning badge and omits version badges when absent', () => {
      setInputs({
        overview: makeOverview({
          status: {
            available: true,
            composeV2: false,
            clientVersion: '',
            serverVersion: '',
            runningCount: 0,
            totalCount: 0,
          },
        }),
      });

      const bar = host().querySelector<HTMLElement>('.svc-context-bar');
      const badges = Array.from(bar?.querySelectorAll('z-badge') ?? []);
      expect(badges.map((b) => visibleText(b))).toEqual([
        'Docker bereit',
        'Compose V2 nicht erkannt',
      ]);
      expect(badges[1].classList.contains('z-badge--warning')).toBe(true);
    });
  });

  describe('compose stacks panel', () => {
    it('renders the empty state when no compose stacks exist', () => {
      setInputs({ overview: makeOverview({ stacks: [] }) });

      const panel = requirePanel('Erkannte Docker Compose Stacks');
      expect(visibleText(panel.querySelector('z-badge'))).toBe('0 Stacks');
      expect(visibleText(panel.querySelector('z-empty-state .z-empty__title'))).toBe(
        'Keine Compose-Dateien im Workspace gefunden',
      );
      expect(visibleText(panel.querySelector('z-empty-state'))).toContain('docker-compose.yml');
      expect(visibleText(panel.querySelector('z-empty-state'))).toContain('compose.yml');
    });

    it('renders active and inactive stack metadata accurately', () => {
      const activeStack = makeStack();
      const idleStack = makeStack({
        id: 'stack-obs',
        name: 'observability',
        filePath: '/repo/zenit-ops/obs/compose.yml',
        layerName: undefined,
        services: [],
        runningHint: 0,
      });

      setInputs({ overview: makeOverview({ stacks: [activeStack, idleStack] }) });

      const panel = requirePanel('Erkannte Docker Compose Stacks');
      expect(visibleText(panel.querySelector('.z-panel__header z-badge'))).toBe('2 Stacks');

      const cards = Array.from(panel.querySelectorAll<HTMLElement>('.svc-stack-card'));
      expect(cards).toHaveLength(2);

      expect(visibleText(cards[0])).toContain('core');
      expect(visibleText(cards[0])).toContain('Backend');
      expect(visibleText(cards[0])).toContain('2 aktiv');
      expect(cards[0].querySelector('.z-badge--success .z-badge__dot')).not.toBeNull();
      expect(cards[0].querySelector('[title="/repo/zenit-ops/docker-compose.yml"]')).not.toBeNull();
      expect(visibleText(cards[0])).toContain('Services:');
      expect(visibleText(cards[0])).toContain('postgres');
      expect(visibleText(cards[0])).toContain('redis');

      expect(visibleText(cards[1])).toContain('observability');
      expect(visibleText(cards[1])).toContain('Inaktiv');
      expect(cards[1].querySelector('.z-badge--success')).toBeNull();
      expect(cards[1].querySelector('.z-badge__dot')).toBeNull();
      expect(visibleText(cards[1])).not.toContain('Services:');
    });

    it('emits composeAction for all seven stack buttons', () => {
      const stack = makeStack();
      const emitted: Array<{ stack: ComposeStackInfo; action: DockerComposeAction }> = [];
      component.composeAction.subscribe((payload) => emitted.push(payload));

      setInputs({ overview: makeOverview({ stacks: [stack] }) });

      const card = requirePanel('Erkannte Docker Compose Stacks').querySelector<HTMLElement>(
        '.svc-stack-card',
      );
      expect(card).not.toBeNull();
      if (!card) return;

      const cases: ReadonlyArray<readonly [string, DockerComposeAction]> = [
        ['Up', 'up'],
        ['Restart', 'restart'],
        ['Build', 'build'],
        ['Pull', 'pull'],
        ['Logs', 'logs'],
        ['Down', 'down'],
        ['Down (-v)', 'down_volumes'],
      ];

      for (const [label, action] of cases) {
        findButton(card, label).click();
        expect(emitted[emitted.length - 1]).toEqual({ stack, action });
      }
      expect(emitted).toHaveLength(cases.length);
    });

    it('disables all buttons and shows spinner only on the matching busy stack action', () => {
      const busyStack = makeStack();
      const otherStack = makeStack({
        id: 'stack-other',
        name: 'other',
        filePath: '/repo/zenit-ops/other/compose.yml',
      });

      setInputs({
        overview: makeOverview({ stacks: [busyStack, otherStack] }),
        busyStackPath: busyStack.filePath,
        busyStackAction: 'restart',
      });

      const cards = Array.from(
        requirePanel('Erkannte Docker Compose Stacks').querySelectorAll<HTMLElement>(
          '.svc-stack-card',
        ),
      );
      expect(cards).toHaveLength(2);

      const busyButtons = Array.from(cards[0].querySelectorAll<HTMLButtonElement>('button'));
      for (const btn of busyButtons) {
        expect(btn.disabled).toBe(true);
      }
      const busyRestart = findButton(cards[0], 'Restart');
      expect(busyRestart.getAttribute('aria-busy')).toBe('true');
      expect(busyRestart.querySelector('z-spinner')).not.toBeNull();
      expect(findButton(cards[0], 'Up').getAttribute('aria-busy')).toBeNull();

      const otherUp = findButton(cards[1], 'Up');
      expect(otherUp.disabled).toBe(false);
      expect(otherUp.getAttribute('aria-busy')).toBeNull();
    });
  });

  describe('command output viewer (lastAction)', () => {
    it('stays hidden when lastAction is null', () => {
      setInputs({ overview: makeOverview(), lastAction: null });
      expect(findPanel('Docker-Befehlsausgabe')).toBeNull();
    });

    it('renders successful output and emits copyContent and clearLastAction', () => {
      const onCopy = vi.fn<(payload: { text: string; label: string }) => void>();
      const onClear = vi.fn<() => void>();
      component.copyContent.subscribe(onCopy);
      component.clearLastAction.subscribe(onClear);

      setInputs({
        overview: makeOverview(),
        lastAction: makeActionResult(),
      });

      const panel = requirePanel('Docker-Befehlsausgabe');
      const badges = Array.from(panel.querySelectorAll('z-badge'));
      expect(visibleText(badges[0])).toBe('Erfolgreich');
      expect(badges[0].classList.contains('z-badge--success')).toBe(true);
      expect(visibleText(badges[1])).toBe('up · core');
      expect(visibleText(panel.querySelector('.svc-muted-p'))).toBe('Stack erfolgreich gestartet.');
      expect(panel.querySelector('pre.ops-code-box')?.textContent).toBe(
        'Container zenit-postgres Started',
      );

      findButton(panel, 'Kopieren').click();
      expect(onCopy).toHaveBeenCalledWith({
        text: 'Container zenit-postgres Started',
        label: 'Docker-Ausgabe',
      });

      findButton(panel, 'Schließen').click();
      expect(onClear).toHaveBeenCalledTimes(1);
    });

    it('renders failure badges, fallback text, and message fallback on copy', () => {
      const onCopy = vi.fn<(payload: { text: string; label: string }) => void>();
      component.copyContent.subscribe(onCopy);

      setInputs({
        overview: makeOverview(),
        lastAction: makeActionResult({
          ok: false,
          action: 'down',
          target: 'core',
          output: '',
          message: 'Permission denied',
        }),
      });

      const panel = requirePanel('Docker-Befehlsausgabe');
      const statusBadge = panel.querySelector('z-badge');
      expect(visibleText(statusBadge)).toBe('Fehlgeschlagen');
      expect(statusBadge?.classList.contains('z-badge--danger')).toBe(true);
      expect(panel.querySelector('pre.ops-code-box')?.textContent).toBe('(Keine Konsolenausgabe)');

      findButton(panel, 'Kopieren').click();
      expect(onCopy).toHaveBeenLastCalledWith({
        text: 'Permission denied',
        label: 'Docker-Ausgabe',
      });

      setInputs({
        lastAction: makeActionResult({
          ok: false,
          output: '',
          message: '',
        }),
      });

      expect(requirePanel('Docker-Befehlsausgabe').querySelector('.svc-muted-p')).toBeNull();
      findButton(requirePanel('Docker-Befehlsausgabe'), 'Kopieren').click();
      expect(onCopy).toHaveBeenLastCalledWith({
        text: '',
        label: 'Docker-Ausgabe',
      });
    });
  });

  describe('container table and actions', () => {
    it('renders the empty state when no containers exist', () => {
      setInputs({
        overview: makeOverview({
          status: { available: true, composeV2: true, runningCount: 0, totalCount: 0 },
          containers: [],
        }),
      });

      const panel = requirePanel('Docker Container');
      const badges = Array.from(panel.querySelectorAll('.z-panel__header z-badge'));
      expect(visibleText(badges[0])).toBe('0 laufend');
      expect(badges[0].querySelector('.z-badge__dot')).toBeNull();
      expect(visibleText(badges[1])).toBe('0 gesamt');
      expect(visibleText(panel.querySelector('z-empty-state .z-empty__title'))).toBe(
        'Keine Docker Container vorhanden',
      );
      expect(panel.querySelector('table')).toBeNull();
    });

    it('renders container rows, badges, fallbacks, and force-remove checkbox binding', () => {
      const onForceChange = vi.fn<(value: boolean) => void>();
      component.dockerRemoveForceChange.subscribe(onForceChange);

      const running = makeContainer();
      const exited = makeContainer({
        id: 'cnt-2',
        name: 'zenit-migrate',
        image: 'zenit/migrate:1.0',
        state: 'exited',
        status: 'Exited (0) 5 minutes ago',
        ports: '',
        project: 'core',
        service: undefined,
      });
      const paused = makeContainer({
        id: 'cnt-3',
        name: 'zenit-worker',
        image: 'zenit/worker:1.0',
        state: 'paused',
        status: '',
        ports: '',
        project: undefined,
        service: 'worker',
      });

      setInputs({
        overview: makeOverview({
          status: { available: true, composeV2: true, runningCount: 1, totalCount: 3 },
          containers: [running, exited, paused],
        }),
        dockerRemoveForce: false,
      });

      const panel = requirePanel('Docker Container');
      const headerBadges = Array.from(panel.querySelectorAll('.z-panel__header z-badge'));
      expect(visibleText(headerBadges[0])).toBe('1 laufend');
      expect(headerBadges[0].querySelector('.z-badge__dot')).not.toBeNull();
      expect(visibleText(headerBadges[1])).toBe('3 gesamt');

      const checkbox = panel.querySelector<HTMLInputElement>('z-checkbox input[type="checkbox"]');
      expect(checkbox).not.toBeNull();
      expect(checkbox?.checked).toBe(false);
      if (checkbox) {
        checkbox.checked = true;
        checkbox.dispatchEvent(new Event('change'));
        expect(onForceChange).toHaveBeenLastCalledWith(true);

        setInputs({ dockerRemoveForce: true });
        expect(checkbox.checked).toBe(true);
        checkbox.checked = false;
        checkbox.dispatchEvent(new Event('change'));
        expect(onForceChange).toHaveBeenLastCalledWith(false);
      }

      const rows = Array.from(panel.querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(rows).toHaveLength(3);

      expect(visibleText(rows[0].cells[0])).toContain('core / postgres');
      expect(visibleText(rows[0].cells[2].querySelector('z-badge'))).toBe('Läuft');
      expect(rows[0].cells[2].querySelector('z-badge')?.classList.contains('z-badge--success')).toBe(
        true,
      );
      expect(visibleText(rows[0].cells[3])).toBe('5432->5432/tcp');
      expect(findButton(rows[0], 'Stop').classList.contains('z-btn--danger')).toBe(true);
      expect(findButton(rows[0], 'Exec').disabled).toBe(false);

      expect(visibleText(rows[1].cells[0])).toContain('core');
      expect(visibleText(rows[1].cells[0])).not.toContain('/');
      expect(visibleText(rows[1].cells[2].querySelector('z-badge'))).toBe('Beendet');
      expect(rows[1].cells[2].querySelector('z-badge')?.classList.contains('z-badge--danger')).toBe(
        true,
      );
      expect(visibleText(rows[1].cells[3])).toBe('—');
      expect(findButton(rows[1], 'Start').classList.contains('z-btn--primary')).toBe(true);
      expect(findButton(rows[1], 'Exec').disabled).toBe(true);

      expect(visibleText(rows[2].cells[0])).toContain('worker');
      expect(visibleText(rows[2].cells[0])).not.toContain('/');
      expect(visibleText(rows[2].cells[2].querySelector('z-badge'))).toBe('Pausiert');
      expect(
        rows[2].cells[2].querySelector('z-badge')?.classList.contains('z-badge--warning'),
      ).toBe(true);
    });

    it('emits control, detail, and remove outputs and highlights the active detail button', () => {
      const controls: Array<{ container: DockerContainerInfo; action: DockerContainerAction }> = [];
      const details: Array<{ container: DockerContainerInfo; tab: DockerDetailTab }> = [];
      const removed: DockerContainerInfo[] = [];

      component.controlContainer.subscribe((payload) => controls.push(payload));
      component.openContainerDetail.subscribe((payload) => details.push(payload));
      component.removeContainer.subscribe((payload) => removed.push(payload));

      const running = makeContainer();
      const stopped = makeContainer({
        id: 'cnt-2',
        name: 'zenit-redis',
        state: 'exited',
      });

      setInputs({
        overview: makeOverview({ containers: [running, stopped] }),
        selectedContainer: running,
        detailTab: 'stats',
      });

      const rows = Array.from(
        requirePanel('Docker Container').querySelectorAll<HTMLTableRowElement>('tbody tr'),
      );

      expect(findButton(rows[0], 'Stats').classList.contains('z-btn--primary')).toBe(true);
      expect(findButton(rows[0], 'Logs').classList.contains('z-btn--secondary')).toBe(true);
      expect(findButton(rows[0], 'Inspect').classList.contains('z-btn--secondary')).toBe(true);
      expect(findButton(rows[0], 'Exec').classList.contains('z-btn--secondary')).toBe(true);
      expect(findButton(rows[1], 'Stats').classList.contains('z-btn--secondary')).toBe(true);

      findButton(rows[0], 'Stop').click();
      findButton(rows[0], 'Restart').click();
      findButton(rows[1], 'Start').click();
      expect(controls).toEqual([
        { container: running, action: 'stop' },
        { container: running, action: 'restart' },
        { container: stopped, action: 'start' },
      ]);

      findButton(rows[0], 'Logs').click();
      findButton(rows[0], 'Inspect').click();
      findButton(rows[0], 'Stats').click();
      findButton(rows[0], 'Exec').click();
      findButton(rows[1], 'Exec').click();
      expect(details).toEqual([
        { container: running, tab: 'logs' },
        { container: running, tab: 'inspect' },
        { container: running, tab: 'stats' },
        { container: running, tab: 'exec' },
      ]);

      findButton(rows[0], 'Entfernen (rm)').click();
      expect(removed).toEqual([running]);
    });

    it('disables lifecycle buttons and marks the busy container action with a spinner', () => {
      const busyContainer = makeContainer();
      const idleContainer = makeContainer({ id: 'cnt-2', name: 'zenit-redis' });

      setInputs({
        overview: makeOverview({ containers: [busyContainer, idleContainer] }),
        busyContainerId: busyContainer.id,
        busyContainerAction: 'rm',
      });

      const rows = Array.from(
        requirePanel('Docker Container').querySelectorAll<HTMLTableRowElement>('tbody tr'),
      );

      expect(findButton(rows[0], 'Stop').disabled).toBe(true);
      expect(findButton(rows[0], 'Restart').disabled).toBe(true);
      const rmBtn = findButton(rows[0], 'Entfernen (rm)');
      expect(rmBtn.disabled).toBe(true);
      expect(rmBtn.getAttribute('aria-busy')).toBe('true');
      expect(rmBtn.querySelector('z-spinner')).not.toBeNull();
      expect(findButton(rows[0], 'Logs').disabled).toBe(false);

      expect(findButton(rows[1], 'Stop').disabled).toBe(false);
      expect(findButton(rows[1], 'Entfernen (rm)').getAttribute('aria-busy')).toBeNull();
    });
  });

  describe('container inspector shell and logs sub-tab', () => {
    it('renders inspector header, handles close and tab switching via z-segment', () => {
      const onClose = vi.fn<() => void>();
      const onTab = vi.fn<(tab: string) => void>();
      component.closeContainerDetail.subscribe(onClose);
      component.detailTabChange.subscribe(onTab);

      const container = makeContainer();
      setInputs({ overview: makeOverview(), selectedContainer: container, detailTab: 'logs' });

      const panel = requirePanel('Container-Inspektor — zenit-postgres');
      expect(visibleText(panel.querySelector('.z-panel__header z-badge'))).toBe('Läuft');

      const segmentBtns = Array.from(panel.querySelectorAll<HTMLButtonElement>('z-segment button'));
      expect(segmentBtns).toHaveLength(4);
      expect(segmentBtns[0].getAttribute('aria-pressed')).toBe('true');

      segmentBtns[0].click();
      expect(onTab).not.toHaveBeenCalled();

      segmentBtns[1].click();
      segmentBtns[2].click();
      segmentBtns[3].click();
      expect(onTab.mock.calls.map(([tab]) => tab)).toEqual(['inspect', 'stats', 'exec']);

      findButton(panel, 'Schließen').click();
      expect(onClose).toHaveBeenCalledTimes(1);
    });

    it('renders logs skeleton, existing logs while loading, empty placeholder, copy, reload, and tail changes', () => {
      const onReload = vi.fn<(container: DockerContainerInfo) => void>();
      const onCopy = vi.fn<(payload: { text: string; label: string }) => void>();
      const onTail = vi.fn<(tail: number) => void>();
      component.reloadContainerLogs.subscribe(onReload);
      component.copyContent.subscribe(onCopy);
      component.dockerLogTailChange.subscribe(onTail);

      const container = makeContainer();
      setInputs({
        overview: makeOverview(),
        selectedContainer: container,
        detailTab: 'logs',
        loadingContainerLogs: true,
        containerLogs: '',
      });

      let panel = requirePanel('Container-Inspektor — zenit-postgres');
      expect(panel.querySelector('[aria-label="Container-Logs werden geladen"]')).not.toBeNull();
      expect(panel.querySelector('pre.ops-code-box')).toBeNull();

      setInputs({ loadingContainerLogs: false, containerLogs: '' });
      panel = requirePanel('Container-Inspektor — zenit-postgres');
      expect(panel.querySelector('pre.ops-code-box')?.textContent).toBe(
        '(Keine Container-Logs vorhanden)',
      );

      setInputs({ loadingContainerLogs: true, containerLogs: 'ready to accept connections' });
      panel = requirePanel('Container-Inspektor — zenit-postgres');
      expect(panel.querySelector('[aria-label="Container-Logs werden geladen"]')).toBeNull();
      expect(panel.querySelector('pre.ops-code-box')?.textContent).toBe(
        'ready to accept connections',
      );
      expect(findButton(panel, 'Aktualisieren').getAttribute('aria-busy')).toBe('true');

      setInputs({ loadingContainerLogs: false });
      findButton(panel, 'Aktualisieren').click();
      expect(onReload).toHaveBeenCalledWith(container);

      findButton(panel, 'Kopieren').click();
      expect(onCopy).toHaveBeenCalledWith({
        text: 'ready to accept connections',
        label: 'Container-Logs',
      });

      const select = panel.querySelector<HTMLSelectElement>(
        'select[aria-label="Anzahl der Log-Zeilen wählen"]',
      );
      expect(select).not.toBeNull();
      expect(select?.options).toHaveLength(4);
      if (select) {
        select.value = select.options[2].value;
        select.dispatchEvent(new Event('change'));
        expect(onTail).toHaveBeenLastCalledWith(250);
      }

      component.onTailChange(0);
      expect(onTail).toHaveBeenLastCalledWith(120);
      component.onTailChange(Number.NaN);
      expect(onTail).toHaveBeenLastCalledWith(120);
      component.onTailChange(500);
      expect(onTail).toHaveBeenLastCalledWith(500);
    });
  });

  describe('container inspector — inspect sub-tab', () => {
    it('shows loading skeleton and error alert states without copy-JSON action', () => {
      const onReload = vi.fn<(container: DockerContainerInfo) => void>();
      component.reloadContainerInspect.subscribe(onReload);

      const container = makeContainer();
      setInputs({
        overview: makeOverview(),
        selectedContainer: container,
        detailTab: 'inspect',
        loadingContainerInspect: true,
        containerInspect: null,
      });

      let panel = requirePanel('Container-Inspektor — zenit-postgres');
      expect(
        panel.querySelector('[aria-label="Container-Metadaten werden geladen"]'),
      ).not.toBeNull();
      expect(panel.textContent).not.toContain('JSON kopieren');

      setInputs({
        loadingContainerInspect: false,
        containerInspectError: 'Container existiert nicht mehr',
      });

      panel = requirePanel('Container-Inspektor — zenit-postgres');
      const alert = findAlert('Inspect fehlgeschlagen');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('alert');
      expect(visibleText(alert?.querySelector('.z-alert__body') ?? null)).toBe(
        'Container existiert nicht mehr',
      );
      expect(panel.textContent).not.toContain('JSON kopieren');

      findButton(panel, 'Neu inspizieren').click();
      expect(onReload).toHaveBeenCalledWith(container);
    });

    it('renders full inspect details, sorted env entries, and emits copyContent with JSON', () => {
      const onCopy = vi.fn<(payload: { text: string; label: string }) => void>();
      component.copyContent.subscribe(onCopy);

      const container = makeContainer();
      const inspect = makeInspect();
      setInputs({
        overview: makeOverview(),
        selectedContainer: container,
        detailTab: 'inspect',
        containerInspect: inspect,
      });

      expect(component.inspectEnvEntries()).toEqual([
        { key: 'APP_ENV', value: 'production' },
        { key: 'DB_PASSWORD', value: '[REDACTED]' },
        { key: 'LOG_LEVEL', value: 'info' },
      ]);

      const panel = requirePanel('Container-Inspektor — zenit-postgres');
      const text = visibleText(panel);
      expect(text).toContain('postgres:16-alpine');
      expect(text).toContain('Health: healthy');
      expect(text).toContain('Restarts: 2');
      expect(text).toContain('WorkDir: /app');
      expect(panel.querySelector('pre.svc-cmd-box')?.textContent).toBe(
        'postgres -c max_connections=100',
      );
      expect(text).toContain('core_default');
      expect(text).toContain('monitoring');
      expect(text).toContain('127.0.0.1:5432');
      expect(text).toContain('0.0.0.0:—');
      expect(text).toContain('Mounts & Volumes (2)');
      expect(text).toContain('volume (rw)');
      expect(text).toContain('pgdata → /var/lib/postgresql/data');
      expect(text).toContain('bind (ro)');
      expect(text).toContain('3 Einträge');

      const healthBadge = Array.from(panel.querySelectorAll('z-badge')).find(
        (b) => visibleText(b) === 'Health: healthy',
      );
      expect(healthBadge?.classList.contains('z-badge--success')).toBe(true);

      findButton(panel, 'JSON kopieren').click();
      expect(onCopy).toHaveBeenCalledWith({
        text: formatInspectJson(inspect),
        label: 'Container-Inspect JSON',
      });
    });

    it('renders warning health badge and empty placeholders for missing inspect metadata', () => {
      const container = makeContainer();
      const minimalInspect = makeInspect({
        health: 'unhealthy',
        workingDir: '',
        command: [],
        networks: [],
        ports: [],
        mounts: [],
        env: {},
      });

      setInputs({
        overview: makeOverview(),
        selectedContainer: container,
        detailTab: 'inspect',
        containerInspect: minimalInspect,
      });

      const panel = requirePanel('Container-Inspektor — zenit-postgres');
      const text = visibleText(panel);
      const healthBadge = Array.from(panel.querySelectorAll('z-badge')).find(
        (b) => visibleText(b) === 'Health: unhealthy',
      );
      expect(healthBadge?.classList.contains('z-badge--warning')).toBe(true);
      expect(panel.querySelector('pre.svc-cmd-box')).toBeNull();
      expect(text).not.toContain('WorkDir:');
      expect(text).toContain('Keine Netzwerke');
      expect(text).toContain('Mounts & Volumes (0)');
      expect(text).toContain('Keine Mounts vorhanden.');
      expect(text).toContain('0 Einträge');
      expect(text).toContain('Keine Env-Variablen gesetzt.');
    });
  });

  describe('container inspector — stats sub-tab', () => {
    it('shows loading skeleton and error alert states and emits reloadContainerStats', () => {
      const onReload = vi.fn<(container: DockerContainerInfo) => void>();
      component.reloadContainerStats.subscribe(onReload);

      const container = makeContainer();
      setInputs({
        overview: makeOverview(),
        selectedContainer: container,
        detailTab: 'stats',
        loadingContainerStats: true,
        containerStats: null,
      });

      let panel = requirePanel('Container-Inspektor — zenit-postgres');
      expect(panel.querySelector('[aria-label="Container-Stats werden geladen"]')).not.toBeNull();

      setInputs({
        loadingContainerStats: false,
        containerStatsError: 'Stats-Stream unterbrochen',
      });

      panel = requirePanel('Container-Inspektor — zenit-postgres');
      const alert = findAlert('Container-Stats fehlgeschlagen');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('alert');
      expect(visibleText(alert?.querySelector('.z-alert__body') ?? null)).toBe(
        'Stats-Stream unterbrochen',
      );

      findButton(panel, 'Stats aktualisieren').click();
      expect(onReload).toHaveBeenCalledWith(container);
    });

    it('renders all four z-metric cards and fallback values for empty stat fields', () => {
      const container = makeContainer();
      setInputs({
        overview: makeOverview(),
        selectedContainer: container,
        detailTab: 'stats',
        containerStats: makeStats(),
      });

      let metrics = Array.from(
        requirePanel('Container-Inspektor — zenit-postgres').querySelectorAll('z-metric'),
      );
      expect(metrics).toHaveLength(4);
      expect(visibleText(metrics[0].querySelector('.z-metric__label'))).toBe('CPU-Auslastung');
      expect(visibleText(metrics[0].querySelector('.z-metric__value'))).toBe('12.4%');
      expect(visibleText(metrics[1].querySelector('.z-metric__value'))).toBe('12.5%');
      expect(visibleText(metrics[1].querySelector('.z-metric__sub'))).toBe('256MiB / 2GiB');
      expect(visibleText(metrics[2].querySelector('.z-metric__value'))).toBe('1.2MB / 850kB');
      expect(visibleText(metrics[3].querySelector('.z-metric__value'))).toBe('42 PIDs');
      expect(visibleText(metrics[3].querySelector('.z-metric__sub'))).toBe('4.1MB / 9.8MB');

      setInputs({
        containerStats: makeStats({
          cpuPerc: '',
          memPerc: '',
          memUsage: '',
          netIO: '',
          blockIO: '',
          pids: '',
        }),
      });

      metrics = Array.from(
        requirePanel('Container-Inspektor — zenit-postgres').querySelectorAll('z-metric'),
      );
      expect(visibleText(metrics[0].querySelector('.z-metric__value'))).toBe('0%');
      expect(visibleText(metrics[1].querySelector('.z-metric__value'))).toBe('0%');
      expect(visibleText(metrics[1].querySelector('.z-metric__sub'))).toBe('—');
      expect(visibleText(metrics[2].querySelector('.z-metric__value'))).toBe('—');
      expect(visibleText(metrics[3].querySelector('.z-metric__value'))).toBe('0 PIDs');
      expect(visibleText(metrics[3].querySelector('.z-metric__sub'))).toBe('—');
    });
  });

  describe('container inspector — exec sub-tab', () => {
    it('binds command input, preset chips, enter key, and execute button outputs', async () => {
      const onCmdChange = vi.fn<(cmd: string) => void>();
      const onRun = vi.fn<() => void>();
      component.dockerExecCommandChange.subscribe(onCmdChange);
      component.runContainerExec.subscribe(onRun);

      setInputs({
        overview: makeOverview(),
        selectedContainer: makeContainer(),
        detailTab: 'exec',
        dockerExecCommand: 'ls -la',
      });
      await fixture?.whenStable();

      const panel = requirePanel('Container-Inspektor — zenit-postgres');
      const input = panel.querySelector<HTMLInputElement>('#svc-docker-exec-cmd');
      expect(input).not.toBeNull();
      expect(input?.value).toBe('ls -la');

      if (input) {
        input.value = 'printenv PATH';
        input.dispatchEvent(new Event('input'));
        expect(onCmdChange).toHaveBeenLastCalledWith('printenv PATH');

        input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
        expect(onRun).toHaveBeenCalledTimes(1);
      }

      const runBtn = findButton(panel, 'Ausführen');
      expect(runBtn.disabled).toBe(false);
      runBtn.click();
      expect(onRun).toHaveBeenCalledTimes(2);

      const presets = Array.from(panel.querySelectorAll<HTMLButtonElement>('.svc-dep-chip'));
      expect(presets.map((btn) => visibleText(btn))).toEqual(['ls -la', 'env', 'ps aux', 'df -h']);
      for (const presetBtn of presets) {
        presetBtn.click();
        expect(onCmdChange).toHaveBeenLastCalledWith(visibleText(presetBtn));
      }
    });

    it('disables Ausführen when command is blank, exec is running, or container is stopped', () => {
      const running = makeContainer();
      const stopped = makeContainer({ id: 'cnt-2', name: 'zenit-redis', state: 'exited' });

      setInputs({
        overview: makeOverview({ containers: [running, stopped] }),
        selectedContainer: running,
        detailTab: 'exec',
        dockerExecCommand: '   ',
      });
      const panel = requirePanel('Container-Inspektor — zenit-postgres');
      expect(findButton(panel, 'Ausführen').disabled).toBe(true);

      setInputs({ dockerExecCommand: 'env', runningContainerExec: true });
      const loadingBtn = findButton(panel, 'Ausführen');
      expect(loadingBtn.disabled).toBe(true);
      expect(loadingBtn.getAttribute('aria-busy')).toBe('true');
      expect(loadingBtn.querySelector('z-spinner')).not.toBeNull();

      setInputs({ runningContainerExec: false, selectedContainer: stopped });
      const stoppedPanel = requirePanel('Container-Inspektor — zenit-redis');
      expect(findButton(stoppedPanel, 'Ausführen').disabled).toBe(true);
    });

    it('renders exec error alert, success output, and failure output with copy action', () => {
      const onCopy = vi.fn<(payload: { text: string; label: string }) => void>();
      component.copyContent.subscribe(onCopy);

      setInputs({
        overview: makeOverview(),
        selectedContainer: makeContainer(),
        detailTab: 'exec',
        dockerExecError: 'Interaktive Shell ist blockiert',
        dockerExecResult: makeActionResult({
          ok: true,
          action: 'exec',
          target: 'zenit-postgres',
          output: 'root\napp',
          message: 'Exit-Code 0',
        }),
      });

      let panel = requirePanel('Container-Inspektor — zenit-postgres');
      const alert = findAlert('Exec fehlgeschlagen');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('alert');
      expect(visibleText(alert?.querySelector('.z-alert__body') ?? null)).toBe(
        'Interaktive Shell ist blockiert',
      );

      const okBadge = panel.querySelector('.svc-stack-tight z-badge');
      expect(visibleText(okBadge)).toBe('Erfolgreich');
      expect(okBadge?.classList.contains('z-badge--success')).toBe(true);
      expect(visibleText(panel)).toContain('Exit-Code 0');
      expect(panel.querySelector('pre.ops-code-box')?.textContent).toBe('root\napp');

      findButton(panel, 'Kopieren').click();
      expect(onCopy).toHaveBeenLastCalledWith({ text: 'root\napp', label: 'Exec-Ausgabe' });

      setInputs({
        dockerExecError: '',
        dockerExecResult: makeActionResult({
          ok: false,
          action: 'exec',
          target: 'zenit-postgres',
          output: '',
          message: '',
        }),
      });

      panel = requirePanel('Container-Inspektor — zenit-postgres');
      expect(findAlert('Exec fehlgeschlagen')).toBeNull();
      const errBadge = panel.querySelector('.svc-stack-tight z-badge');
      expect(visibleText(errBadge)).toBe('Fehler');
      expect(errBadge?.classList.contains('z-badge--danger')).toBe(true);
      expect(panel.querySelector('pre.ops-code-box')?.textContent).toBe('(Keine Ausgabe)');

      findButton(panel, 'Kopieren').click();
      expect(onCopy).toHaveBeenLastCalledWith({ text: '', label: 'Exec-Ausgabe' });
    });
  });
});
