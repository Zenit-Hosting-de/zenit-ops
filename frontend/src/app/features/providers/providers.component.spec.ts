import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { computed, signal } from '@angular/core';
import type { Signal, WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZTheme, ZToast } from 'zenit-ui';
import type { ZToastOptions } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import type {
  CustomProviderConfig,
  DaemonLogsResponse,
  DaemonStatus,
  DoctorCheck,
  DoctorReport,
  MCPInfo,
  ModelOption,
  ProviderStatus,
  SystemInfo,
  UpdateApplyResult,
  UpdateCheckResult,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import type { ExtendedDaemonStatus } from './providers-ui.util';
import { ProvidersComponent } from './providers.component';

interface MockApiService {
  readonly getSystemDoctor: ReturnType<typeof vi.fn<() => Promise<DoctorReport>>>;
  readonly getMCPInfo: ReturnType<typeof vi.fn<(workspaceId?: string) => Promise<MCPInfo>>>;
  readonly enableAutostart: ReturnType<
    typeof vi.fn<() => Promise<{ status: DaemonStatus; path: string; message: string }>>
  >;
  readonly disableAutostart: ReturnType<
    typeof vi.fn<() => Promise<{ status: DaemonStatus; message: string }>>
  >;
  readonly applyUpdate: ReturnType<typeof vi.fn<() => Promise<UpdateApplyResult>>>;
  readonly discoverProviders: ReturnType<
    typeof vi.fn<() => Promise<{ providers: ProviderStatus[] }>>
  >;
  readonly setCustomProvider: ReturnType<
    typeof vi.fn<
      (
        cfg: CustomProviderConfig,
      ) => Promise<{ customProvider: CustomProviderConfig; providers: ProviderStatus[] }>
    >
  >;
}

interface MockWorkstationStateService {
  readonly providers: WritableSignal<ProviderStatus[]>;
  readonly activeProvider: WritableSignal<string>;
  readonly systemInfo: WritableSignal<SystemInfo | null>;
  readonly updateStatus: WritableSignal<UpdateCheckResult | null>;
  readonly selectedWorkspaceId: WritableSignal<string>;
  readonly selectedWorkspaceIdResolved: Signal<string>;
  readonly refreshProviders: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly refreshSystemInfo: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly refreshUpdateStatus: ReturnType<typeof vi.fn<() => Promise<UpdateCheckResult | null>>>;
  readonly switchProvider: ReturnType<typeof vi.fn<(providerId: string) => Promise<void>>>;
}

interface MockZTheme {
  readonly scheme: WritableSignal<string>;
  readonly resolvedScheme: WritableSignal<string>;
  readonly accent: WritableSignal<string>;
  readonly setScheme: ReturnType<typeof vi.fn<(id: string) => boolean>>;
  readonly setAccent: ReturnType<typeof vi.fn<(id: string) => boolean>>;
  readonly reset: ReturnType<typeof vi.fn<() => void>>;
}

interface MockZToast {
  readonly show: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly success: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
}

interface Deferred<T> {
  readonly promise: Promise<T>;
  readonly resolve: (value: T) => void;
  readonly reject: (reason?: unknown) => void;
}

type DiscoveredModelOption = ModelOption & { readonly discovered: boolean };

function createDeferred<T>(): Deferred<T> {
  let resolveFn!: (value: T) => void;
  let rejectFn!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolve, reject) => {
    resolveFn = resolve;
    rejectFn = reject;
  });
  return { promise, resolve: resolveFn, reject: rejectFn };
}

async function flushMicrotasks(turns = 6): Promise<void> {
  for (let i = 0; i < turns; i++) {
    await Promise.resolve();
  }
}

function makeDoctorCheck(overrides: Partial<DoctorCheck> = {}): DoctorCheck {
  return {
    id: 'go',
    category: 'toolchain',
    name: 'Go',
    status: 'pass',
    detail: 'go1.24',
    ...overrides,
  };
}

function makeDoctorReport(overrides: Partial<DoctorReport> = {}): DoctorReport {
  return {
    ok: true,
    checkedAt: '2026-12-27T12:00:00.000Z',
    summary: { pass: 1, warn: 0, fail: 0 },
    checks: [makeDoctorCheck()],
    ...overrides,
  };
}

function makeMcpInfo(overrides: Partial<MCPInfo> = {}): MCPInfo {
  return {
    command: 'zenit-ops',
    args: ['mcp'],
    workspacePath: '/srv/zenit-ops',
    tools: [
      {
        name: 'zenit_self_status',
        category: 'graph',
        description: 'Liefert den aktuellen Harness-Status.',
      },
    ],
    snippets: {
      antigravity: '{"server":"antigravity"}',
      CLAUDE: '{"server":"claude"}',
      cursor: '{"server":"cursor"}',
    },
    ...overrides,
  };
}

function makeDaemon(overrides: Partial<ExtendedDaemonStatus> = {}): ExtendedDaemonStatus {
  return {
    os: 'linux',
    running: true,
    backgroundRunning: true,
    mode: 'background',
    pid: 4321,
    logPath: '/home/dev/.zenit-ops/daemon.log',
    pidPath: '/home/dev/.zenit-ops/daemon.pid',
    autostartEnabled: false,
    autostartMethod: 'systemd',
    autostartPath: '/home/dev/.config/systemd/user/zenit-ops.service',
    port: 3333,
    ...overrides,
  };
}

function makeSystemInfo(overrides: Partial<SystemInfo> = {}): SystemInfo {
  return {
    name: 'zenit-ops',
    version: '1.0.0',
    port: 3333,
    localUrl: 'http://127.0.0.1:3333',
    lanUrl: 'http://192.168.1.10:3333',
    dataDir: '/home/dev/.zenit-ops',
    tokenPath: '/home/dev/.zenit-ops/token',
    defaultProvider: 'antigravity',
    customProvider: {
      label: 'Aider CLI',
      command: 'aider',
      args: ['--message', '{{prompt}}'],
      nonInteractiveFlags: ['--yes', '--no-stream'],
    },
    ...overrides,
  };
}

function makeDaemonLogs(overrides: Partial<DaemonLogsResponse> = {}): DaemonLogsResponse {
  return {
    logs: 'line 1\nline 2\n',
    lines: ['line 1', 'line 2'],
    tail: 200,
    logPath: '/home/dev/.zenit-ops/daemon.log',
    ...overrides,
  };
}

describe('ProvidersComponent', () => {
  let fixture: ComponentFixture<ProvidersComponent>;
  let component: ProvidersComponent;
  let httpMock: HttpTestingController;
  let apiMock: MockApiService;
  let stateMock: MockWorkstationStateService;
  let themeMock: MockZTheme;
  let toastMock: MockZToast;

  function host(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function normalizedText(selector: string): string {
    return host().querySelector(selector)?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
  }

  async function initComponent(daemonResponse: ExtendedDaemonStatus | null = makeDaemon()): Promise<void> {
    fixture.detectChanges();
    const daemonReq = httpMock.expectOne('/api/system/daemon');
    expect(daemonReq.request.method).toBe('GET');
    if (daemonResponse === null) {
      daemonReq.flush({ error: 'unavailable' }, { status: 500, statusText: 'Server Error' });
    } else {
      daemonReq.flush(daemonResponse);
    }
    await flushMicrotasks();
    fixture.detectChanges();
  }

  beforeEach(async () => {
    const selectedWorkspaceId = signal<string>('');
    const scheme = signal<string>('dark');
    const resolvedScheme = signal<string>('dark');
    const accent = signal<string>('rot');

    apiMock = {
      getSystemDoctor: vi.fn<() => Promise<DoctorReport>>().mockResolvedValue(makeDoctorReport()),
      getMCPInfo: vi.fn<(workspaceId?: string) => Promise<MCPInfo>>().mockResolvedValue(makeMcpInfo()),
      enableAutostart: vi
        .fn<() => Promise<{ status: DaemonStatus; path: string; message: string }>>()
        .mockResolvedValue({
          status: makeDaemon({ autostartEnabled: true }),
          path: '/home/dev/.config/systemd/user/zenit-ops.service',
          message: 'Autostart aktiviert.',
        }),
      disableAutostart: vi
        .fn<() => Promise<{ status: DaemonStatus; message: string }>>()
        .mockResolvedValue({
          status: makeDaemon({ autostartEnabled: false }),
          message: 'Autostart deaktiviert.',
        }),
      applyUpdate: vi.fn<() => Promise<UpdateApplyResult>>().mockResolvedValue({
        applied: true,
        previousVersion: '1.0.0',
        installedVersion: '1.1.0',
        binaryPath: '/usr/local/bin/zenit-ops',
        sha256: '0123456789abcdef0123456789abcdef',
        restartRequired: true,
        message: 'Update bereit.',
      }),
      discoverProviders: vi
        .fn<() => Promise<{ providers: ProviderStatus[] }>>()
        .mockResolvedValue({ providers: [] }),
      setCustomProvider: vi
        .fn<
          (
            cfg: CustomProviderConfig,
          ) => Promise<{ customProvider: CustomProviderConfig; providers: ProviderStatus[] }>
        >()
        .mockImplementation(async (cfg) => ({ customProvider: cfg, providers: [] })),
    };

    stateMock = {
      providers: signal<ProviderStatus[]>([]),
      activeProvider: signal<string>('antigravity'),
      systemInfo: signal<SystemInfo | null>(null),
      updateStatus: signal<UpdateCheckResult | null>(null),
      selectedWorkspaceId,
      selectedWorkspaceIdResolved: computed<string>(() => selectedWorkspaceId()),
      refreshProviders: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      refreshSystemInfo: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      refreshUpdateStatus: vi
        .fn<() => Promise<UpdateCheckResult | null>>()
        .mockResolvedValue(null),
      switchProvider: vi.fn<(providerId: string) => Promise<void>>().mockResolvedValue(undefined),
    };

    themeMock = {
      scheme,
      resolvedScheme,
      accent,
      setScheme: vi.fn<(id: string) => boolean>((id) => {
        scheme.set(id);
        if (id !== 'system') {
          resolvedScheme.set(id);
        }
        return true;
      }),
      setAccent: vi.fn<(id: string) => boolean>((id) => {
        accent.set(id);
        return true;
      }),
      reset: vi.fn<() => void>(() => {
        scheme.set('dark');
        resolvedScheme.set('dark');
        accent.set('rot');
      }),
    };

    toastMock = {
      show: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      success: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
    };

    await TestBed.configureTestingModule({
      imports: [ProvidersComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ApiService, useValue: apiMock },
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZTheme, useValue: themeMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(ProvidersComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    try {
      httpMock.verify();
    } finally {
      fixture.destroy();
      TestBed.resetTestingModule();
      vi.restoreAllMocks();
    }
  });

  describe('creation and lifecycle', () => {
    it('creates the component, renders all feature panels, and loads initial state', async () => {
      stateMock.systemInfo.set(makeSystemInfo());
      await initComponent();

      expect(component).toBeTruthy();
      expect(host().querySelector('z-page-header')).not.toBeNull();
      expect(host().querySelector('app-providers-doctor-panel')).not.toBeNull();
      expect(host().querySelector('app-providers-theme-panel')).not.toBeNull();
      expect(host().querySelector('app-providers-mcp-panel')).not.toBeNull();
      expect(host().querySelector('app-providers-agents-panel')).not.toBeNull();
      expect(host().querySelector('app-providers-daemon-panel')).not.toBeNull();

      expect(apiMock.getSystemDoctor).toHaveBeenCalledTimes(1);
      expect(stateMock.refreshProviders).toHaveBeenCalledTimes(1);
      expect(apiMock.getMCPInfo).toHaveBeenCalledWith('');
      expect(component.doctorReport()?.ok).toBe(true);
      expect(component.mcpInfo()?.command).toBe('zenit-ops');
      expect(component.daemonStatus()?.pid).toBe(4321);

      expect(component.customLabel).toBe('Aider CLI');
      expect(component.customCommand).toBe('aider');
      expect(component.customFlags).toBe('--yes --no-stream');
      expect(component.customArgs).toBe('--message {{prompt}}');
    });

    it('reloads MCP info when the resolved workspace signal changes', async () => {
      await initComponent();
      apiMock.getMCPInfo.mockClear();

      stateMock.selectedWorkspaceId.set('ws-alpha');
      fixture.detectChanges();
      await flushMicrotasks();

      expect(apiMock.getMCPInfo).toHaveBeenCalledWith('ws-alpha');
    });

    it('computes antigravity provider and live discovered model count', () => {
      const staticModel: ModelOption = { id: 'gemini-4-base', label: 'Base' };
      const liveModelA: DiscoveredModelOption = {
        id: 'gemini-4-neon',
        label: 'Neon',
        tier: 'planner',
        discovered: true,
      };
      const liveModelB: DiscoveredModelOption = {
        id: 'gemini-4-hydrogen',
        label: 'Hydrogen',
        tier: 'fast',
        discovered: true,
      };

      expect(component.antigravityProvider()).toBeNull();
      expect(component.antigravityLiveModelCount()).toBe(0);

      stateMock.providers.set([
        {
          id: 'antigravity',
          name: 'Antigravity',
          binary: 'agy',
          found: true,
          version: '1.2.3',
          flags: ['-p'],
          models: [staticModel, liveModelA, liveModelB],
        },
      ]);

      expect(component.antigravityProvider()?.version).toBe('1.2.3');
      expect(component.antigravityLiveModelCount()).toBe(2);
    });
  });

  describe('empty states', () => {
    it('starts with empty signals prior to initialization', () => {
      expect(component.doctorReport()).toBeNull();
      expect(component.loadingDoctor()).toBe(false);
      expect(component.doctorError()).toBe('');
      expect(component.doctorGroups()).toEqual([]);
      expect(component.mcpInfo()).toBeNull();
      expect(component.loadingMcp()).toBe(false);
      expect(component.selectedMcpSnippet()).toBe('');
      expect(component.daemonStatus()).toBeNull();
      expect(component.daemonLogsOpen()).toBe(false);
      expect(component.daemonLogs()).toBe('');
      expect(component.daemonLogsLoaded()).toBe(false);
      expect(component.daemonLogsSummary()).toBe('Aufklappen zum Laden');
      expect(component.systemSpecs()).toEqual([]);
    });

    it('renders empty states across doctor, MCP, daemon, and update panels', async () => {
      apiMock.getMCPInfo.mockRejectedValue(new Error('offline'));
      await initComponent(null);

      component.doctorReport.set(null);
      component.doctorError.set('');
      component.loadingDoctor.set(false);
      fixture.detectChanges();

      expect(normalizedText('app-providers-doctor-panel')).toContain(
        'Noch kein Diagnosebericht geladen.',
      );
      expect(normalizedText('app-providers-mcp-panel')).toContain(
        'MCP-Konfiguration konnte noch nicht geladen werden.',
      );
      expect(host().querySelector('app-providers-daemon-panel z-spec-list')).toBeNull();
      expect(normalizedText('app-providers-daemon-panel')).toContain('Aufklappen zum Laden');
      expect(host().textContent).toContain('Klicke auf „Auf Updates prüfen“');

      component.onDaemonLogsToggle(true);
      const logsReq = httpMock.expectOne('/api/system/daemon/logs?tail=200');
      logsReq.flush(makeDaemonLogs({ logs: '', lines: [] }));
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.daemonLogsSummary()).toBe('Keine Einträge');
      expect(normalizedText('app-providers-daemon-panel')).toContain(
        'Keine Daemon-Log-Einträge vorhanden.',
      );
    });
  });

  describe('panel switching', () => {
    it('switches MCP client panels via click and resolves alias snippets', async () => {
      await initComponent();

      expect(component.selectedMcpClient()).toBe('antigravity');
      expect(component.selectedMcpSnippet()).toBe('{"server":"antigravity"}');

      component.copiedMcpSnippet.set(true);
      const claudeTab = host().querySelector<HTMLButtonElement>('#mcp-tab-claude-code');
      expect(claudeTab).not.toBeNull();
      claudeTab?.click();
      fixture.detectChanges();

      expect(component.selectedMcpClient()).toBe('claude-code');
      expect(component.copiedMcpSnippet()).toBe(false);
      expect(component.selectedMcpSnippet()).toBe('{"server":"claude"}');
      expect(claudeTab?.getAttribute('aria-selected')).toBe('true');
      expect(
        host().querySelector('#mcp-snippet-panel')?.getAttribute('aria-labelledby'),
      ).toBe('mcp-tab-claude-code');
      expect(normalizedText('#mcp-snippet-panel')).toBe('{"server":"claude"}');

      component.selectMcpClient('codex');
      fixture.detectChanges();
      expect(component.selectedMcpSnippet()).toBe('');
      expect(normalizedText('#mcp-snippet-panel')).toContain(
        'Für diesen Client ist kein Konfigurations-Snippet hinterlegt.',
      );
    });

    it('supports keyboard panel switching across MCP tabs and ignores unrelated keys', async () => {
      await initComponent();

      const leftEvent = new KeyboardEvent('keydown', { key: 'ArrowLeft', cancelable: true });
      component.onMcpTabKeydown(leftEvent, 0);
      await flushMicrotasks();
      expect(leftEvent.defaultPrevented).toBe(true);
      expect(component.selectedMcpClient()).toBe('cursor');
      expect(document.activeElement?.id).toBe('mcp-tab-cursor');

      const rightEvent = new KeyboardEvent('keydown', { key: 'ArrowRight', cancelable: true });
      component.onMcpTabKeydown(rightEvent, 4);
      await flushMicrotasks();
      expect(rightEvent.defaultPrevented).toBe(true);
      expect(component.selectedMcpClient()).toBe('antigravity');
      expect(document.activeElement?.id).toBe('mcp-tab-antigravity');

      const endEvent = new KeyboardEvent('keydown', { key: 'End', cancelable: true });
      component.onMcpTabKeydown(endEvent, 0);
      await flushMicrotasks();
      expect(endEvent.defaultPrevented).toBe(true);
      expect(component.selectedMcpClient()).toBe('cursor');

      const homeEvent = new KeyboardEvent('keydown', { key: 'Home', cancelable: true });
      component.onMcpTabKeydown(homeEvent, 4);
      await flushMicrotasks();
      expect(homeEvent.defaultPrevented).toBe(true);
      expect(component.selectedMcpClient()).toBe('antigravity');

      const ignoredEvent = new KeyboardEvent('keydown', { key: 'Enter', cancelable: true });
      component.onMcpTabKeydown(ignoredEvent, 0);
      expect(ignoredEvent.defaultPrevented).toBe(false);
      expect(component.selectedMcpClient()).toBe('antigravity');
    });

    it('toggles the daemon logs panel and loads logs only when opening and idle', async () => {
      await initComponent();

      component.onDaemonLogsToggle(false);
      expect(component.daemonLogsOpen()).toBe(false);
      httpMock.expectNone('/api/system/daemon/logs?tail=200');

      component.onDaemonLogsToggle(true);
      expect(component.daemonLogsOpen()).toBe(true);
      expect(component.loadingDaemonLogs()).toBe(true);

      // Re-opening while a request is already in flight must not duplicate the request.
      component.onDaemonLogsToggle(true);
      const req = httpMock.expectOne('/api/system/daemon/logs?tail=200');
      req.flush(makeDaemonLogs());
      await flushMicrotasks();

      expect(component.loadingDaemonLogs()).toBe(false);
      expect(component.daemonLogsLoaded()).toBe(true);
      expect(component.daemonLogsLineCount()).toBe(2);

      component.onDaemonLogsToggle(false);
      expect(component.daemonLogsOpen()).toBe(false);
      httpMock.expectNone('/api/system/daemon/logs?tail=200');
    });
  });

  describe('theme signals', () => {
    it('tracks default status and summary reactively across scheme, resolvedScheme, and accent', async () => {
      await initComponent();

      expect(component.isDefaultTheme()).toBe(true);
      expect(component.themeStatusSummary()).toBe('Dunkel · Rot');

      component.selectScheme('system');
      themeMock.resolvedScheme.set('light');
      component.selectAccent('indigo');
      fixture.detectChanges();

      expect(themeMock.setScheme).toHaveBeenCalledWith('system');
      expect(themeMock.setAccent).toHaveBeenCalledWith('indigo');
      expect(component.isDefaultTheme()).toBe(false);
      expect(component.themeStatusSummary()).toBe('System (Hell) · Indigo');
      expect(component.accentLabel('indigo')).toBe('Indigo');
      expect(component.accentLabel('unbekannt')).toBe('unbekannt');

      component.resetTheme();
      fixture.detectChanges();

      expect(themeMock.reset).toHaveBeenCalledTimes(1);
      expect(component.isDefaultTheme()).toBe(true);
      expect(component.themeStatusSummary()).toBe('Dunkel · Rot');
      expect(toastMock.show).toHaveBeenCalledWith(
        'Design auf Standard (Dunkel · Rot) zurückgesetzt.',
      );
    });
  });

  describe('doctor signals', () => {
    it('populates doctorReport and doctorGroups and triggers success or warning toasts', async () => {
      const okReport = makeDoctorReport({
        summary: { pass: 2, warn: 0, fail: 0 },
        checks: [
          makeDoctorCheck({ id: 'go', category: 'toolchain', status: 'pass' }),
          makeDoctorCheck({ id: 'git', category: 'forge', status: 'pass' }),
        ],
      });
      apiMock.getSystemDoctor.mockResolvedValueOnce(okReport);

      await component.runSystemDoctor(true);
      expect(component.loadingDoctor()).toBe(false);
      expect(component.doctorError()).toBe('');
      expect(component.doctorReport()).toEqual(okReport);
      expect(component.doctorGroups().map((group) => group.key)).toEqual(['toolchain', 'forge']);
      expect(toastMock.success).toHaveBeenCalledWith('System-Doctor: 2 OK, 0 Hinweise, 0 Fehler.');

      const failingReport = makeDoctorReport({
        ok: false,
        summary: { pass: 1, warn: 1, fail: 1 },
        checks: [
          makeDoctorCheck({ id: 'go', category: 'toolchain', status: 'pass' }),
          makeDoctorCheck({ id: 'gh', category: 'forge', status: 'warn' }),
          makeDoctorCheck({ id: 'agy', category: 'ai-cli', status: 'fail' }),
        ],
      });
      apiMock.getSystemDoctor.mockResolvedValueOnce(failingReport);

      await component.runSystemDoctor(true);
      expect(toastMock.show).toHaveBeenCalledWith('System-Doctor: 1 OK, 1 Hinweise, 1 Fehler.', {
        status: 'warning',
      });
    });

    it('captures API errors in doctorError signal and ignores stale out-of-order responses', async () => {
      const first = createDeferred<DoctorReport>();
      const second = createDeferred<DoctorReport>();
      apiMock.getSystemDoctor.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);

      const firstRun = component.runSystemDoctor(false);
      expect(component.loadingDoctor()).toBe(true);

      const secondRun = component.runSystemDoctor(false);
      const latestReport = makeDoctorReport({
        checks: [makeDoctorCheck({ id: 'latest', category: 'daemon', status: 'pass' })],
      });
      second.resolve(latestReport);
      await secondRun;

      first.resolve(
        makeDoctorReport({
          checks: [makeDoctorCheck({ id: 'stale', category: 'toolchain', status: 'fail' })],
        }),
      );
      await firstRun;

      expect(component.loadingDoctor()).toBe(false);
      expect(component.doctorReport()).toEqual(latestReport);

      apiMock.getSystemDoctor.mockRejectedValueOnce({ error: { error: 'Doctor offline' } });
      await component.runSystemDoctor(true);
      expect(component.doctorError()).toBe('Doctor offline');
      expect(component.loadingDoctor()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Doctor offline');
    });
  });

  describe('daemon signals', () => {
    it('loads daemon logs, handles errors, and ignores stale log responses', async () => {
      const firstLoad = component.loadDaemonLogs();
      expect(component.loadingDaemonLogs()).toBe(true);
      expect(component.daemonLogsSummary()).toBe('Wird geladen…');

      const firstReq = httpMock.expectOne('/api/system/daemon/logs?tail=200');
      const secondLoad = component.loadDaemonLogs();
      const secondReq = httpMock.expectOne('/api/system/daemon/logs?tail=200');

      secondReq.flush(
        makeDaemonLogs({
          logs: 'fresh-1\nfresh-2\nfresh-3\n',
          lines: ['fresh-1', 'fresh-2', 'fresh-3'],
          logPath: '/var/log/zenit-fresh.log',
        }),
      );
      await secondLoad;

      firstReq.flush(makeDaemonLogs({ logs: 'stale', lines: ['stale'] }));
      await firstLoad;

      expect(component.loadingDaemonLogs()).toBe(false);
      expect(component.daemonLogsLoaded()).toBe(true);
      expect(component.daemonLogs()).toBe('fresh-1\nfresh-2\nfresh-3\n');
      expect(component.daemonLogsLineCount()).toBe(3);
      expect(component.daemonLogsPath()).toBe('/var/log/zenit-fresh.log');
      expect(component.daemonLogsSummary()).toBe('3 Zeilen geladen');

      const errorLoad = component.loadDaemonLogs();
      const errorReq = httpMock.expectOne('/api/system/daemon/logs?tail=200');
      errorReq.flush({ error: 'Log-Datei gesperrt' }, { status: 500, statusText: 'Server Error' });
      await errorLoad;

      expect(component.loadingDaemonLogs()).toBe(false);
      expect(component.daemonLogsError()).toBe('Log-Datei gesperrt');
      expect(component.daemonLogsSummary()).toBe('Fehler beim Laden');
    });

    it('updates daemonStatus when toggling autostart and surfaces errors via toast', async () => {
      await initComponent(makeDaemon({ autostartEnabled: false }));
      expect(component.daemonStatus()?.autostartEnabled).toBe(false);

      await component.toggleAutostart(true);
      expect(apiMock.enableAutostart).toHaveBeenCalledTimes(1);
      expect(component.daemonStatus()?.autostartEnabled).toBe(true);
      expect(component.togglingAutostart()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith('Autostart aktiviert.');

      await component.toggleAutostart(false);
      expect(apiMock.disableAutostart).toHaveBeenCalledTimes(1);
      expect(component.daemonStatus()?.autostartEnabled).toBe(false);
      expect(component.togglingAutostart()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith('Autostart deaktiviert.');

      apiMock.enableAutostart.mockRejectedValueOnce({ error: { error: 'systemd fehlt' } });
      await component.toggleAutostart(true);
      expect(component.togglingAutostart()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('systemd fehlt');
    });

    it('preserves previous daemonStatus when loadDaemon encounters an HTTP error', async () => {
      const initial = makeDaemon({ pid: 7777 });
      await initComponent(initial);

      const loadPromise = component.loadDaemon();
      const req = httpMock.expectOne('/api/system/daemon');
      req.flush({ error: 'timeout' }, { status: 503, statusText: 'Service Unavailable' });
      await loadPromise;

      expect(component.daemonStatus()).toEqual(initial);
    });
  });
});
