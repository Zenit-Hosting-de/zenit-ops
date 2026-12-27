import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { computed, signal } from '@angular/core';
import type { Signal, WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import type { Observable } from 'rxjs';
import { ZDialog, ZToast } from 'zenit-ui';
import type { ZConfirmConfig, ZToastOptions } from 'zenit-ui';
import type { DeepSSHHost } from '../../core/devops-deep-api.service';
import type {
  DiscoveredSSHKey,
  LayerConfig,
  SSHExecResult,
  SSHGroup,
  SSHHost,
  SSHKey,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { SshComponent } from './ssh.component';
import { DEFAULT_SSH_KEY_PATH, DEFAULT_SSH_PORT, DEFAULT_SSH_USER } from './ssh-ui.util';

interface MockToast {
  readonly show: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly success: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly warning: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
}

interface MockDialog {
  readonly confirm: ReturnType<typeof vi.fn<(config: ZConfirmConfig) => Observable<boolean>>>;
}

interface MockWorkstationState {
  readonly workspaces: WritableSignal<Workspace[]>;
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly selectedWorkspaceIdResolved: Signal<string>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend API',
    role: 'backend',
    path: '/repo/zenit-ops/backend',
    triggers: ['api'],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repo/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-01T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    sshGroups: [],
    layers: [],
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeHost(overrides: Partial<DeepSSHHost> = {}): DeepSSHHost {
  return {
    id: 'h-1',
    name: 'Prod Node 01',
    host: '10.0.10.5',
    port: 22,
    user: 'deploy',
    keyId: 'k-1',
    keyPath: '~/.ssh/id_ed25519',
    groupIds: ['g-1'],
    description: 'EU-West primary node',
    hostKeyFingerprint: 'SHA256:hostfp1',
    createdAt: '2026-12-01T00:00:00Z',
    ...overrides,
  };
}

function makeKey(overrides: Partial<SSHKey> = {}): SSHKey {
  return {
    id: 'k-1',
    name: 'Prod Deploy Key',
    algorithm: 'ssh-ed25519',
    privateKeyPath: '/home/ops/.zenit-ops/keys/k-1',
    publicKey: 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAItest prod@zenit',
    fingerprint: 'SHA256:keyfp1',
    managed: true,
    encrypted: false,
    unlocked: false,
    hasSavedPassphrase: false,
    createdAt: '2026-12-01T00:00:00Z',
    ...overrides,
  };
}

function makeDiscoveredKey(overrides: Partial<DiscoveredSSHKey> = {}): DiscoveredSSHKey {
  return {
    name: 'id_ed25519',
    privateKeyPath: '/home/ops/.ssh/id_ed25519',
    algorithm: 'ssh-ed25519',
    publicKey: 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIlocal local@zenit',
    fingerprint: 'SHA256:localfp1',
    encrypted: false,
    ...overrides,
  };
}

function makeGroup(overrides: Partial<SSHGroup> = {}): SSHGroup {
  return {
    id: 'g-1',
    name: 'Daemon Nodes',
    description: 'Production daemon fleet',
    defaultKeyId: 'k-1',
    hostIds: ['h-1'],
    accessMode: 'read-only',
    allowedCommands: ['uptime', 'uname'],
    blockedCommands: ['reboot'],
    createdAt: '2026-12-01T00:00:00Z',
    ...overrides,
  };
}

function makeExecResult(overrides: Partial<SSHExecResult> = {}): SSHExecResult {
  return {
    hostId: 'h-1',
    hostName: 'Prod Node 01',
    address: '10.0.10.5:22',
    command: 'uptime',
    ok: true,
    output: 'up 12 days',
    latencyMs: 42,
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 8; i += 1) {
    await Promise.resolve();
  }
}

describe('SshComponent', () => {
  let fixture: ComponentFixture<SshComponent> | null;
  let component: SshComponent;
  let httpMock: HttpTestingController;
  let router: Router;
  let toastMock: MockToast;
  let dialogMock: MockDialog;
  let stateMock: MockWorkstationState;

  function flushLoadAll(
    data: {
      hosts?: SSHHost[];
      keys?: SSHKey[];
      groups?: SSHGroup[];
    } = {},
  ): void {
    const hostsReq = httpMock.expectOne('/api/ssh/hosts');
    expect(hostsReq.request.method).toBe('GET');
    hostsReq.flush({ hosts: data.hosts ?? [] });

    const keysReq = httpMock.expectOne('/api/ssh/keys');
    expect(keysReq.request.method).toBe('GET');
    keysReq.flush({ keys: data.keys ?? [] });

    const groupsReq = httpMock.expectOne('/api/ssh/groups');
    expect(groupsReq.request.method).toBe('GET');
    groupsReq.flush({ groups: data.groups ?? [] });
  }

  function mountComponent(): HTMLElement {
    fixture = TestBed.createComponent(SshComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  async function mountAndLoad(
    data: {
      hosts?: SSHHost[];
      keys?: SSHKey[];
      groups?: SSHGroup[];
    } = {},
  ): Promise<HTMLElement> {
    const el = mountComponent();
    flushLoadAll(data);
    await flushMicrotasks();
    fixture?.detectChanges();
    return el;
  }

  function clickTab(el: HTMLElement, index: number): HTMLButtonElement[] {
    const tabButtons = Array.from(el.querySelectorAll<HTMLButtonElement>('z-tab-group button[role="tab"]'));
    expect(tabButtons).toHaveLength(3);
    tabButtons[index].click();
    fixture?.detectChanges();
    return tabButtons;
  }

  beforeEach(() => {
    fixture = null;
    toastMock = {
      show: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 1),
      success: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 2),
      warning: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 3),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 4),
    };
    dialogMock = {
      confirm: vi.fn<(config: ZConfirmConfig) => Observable<boolean>>(() => of(true)),
    };
    const workspaces = signal<Workspace[]>([]);
    const selectedWorkspace = signal<Workspace | null>(null);
    stateMock = {
      workspaces,
      selectedWorkspace,
      selectedWorkspaceIdResolved: computed<string>(() => selectedWorkspace()?.id ?? ''),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    };

    TestBed.configureTestingModule({
      imports: [SshComponent],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
        { provide: ZDialog, useValue: dialogMock },
        { provide: WorkstationStateService, useValue: stateMock },
      ],
    });

    httpMock = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = null;
    httpMock.verify();
    vi.restoreAllMocks();
  });

  describe('creation and initial loading', () => {
    it('creates the component and loads hosts, keys, and groups in parallel', async () => {
      const host = makeHost();
      const key = makeKey();
      const group = makeGroup();

      const el = mountComponent();
      expect(component).toBeTruthy();
      expect(component.activeTab()).toBe('hosts');
      expect(component.loadingAll()).toBe(true);
      expect(el.querySelector('z-page-header')).not.toBeNull();
      expect(el.querySelector('app-ssh-hosts-tab')).not.toBeNull();
      expect(el.querySelector('app-ssh-keys-tab')).toBeNull();
      expect(el.querySelector('app-ssh-groups-tab')).toBeNull();

      flushLoadAll({ hosts: [host], keys: [key], groups: [group] });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingAll()).toBe(false);
      expect(component.hosts()).toEqual([host]);
      expect(component.keys()).toEqual([key]);
      expect(component.groups()).toEqual([group]);
      expect(component.testGroupId()).toBe('g-1');
      expect(el.textContent).toContain('Prod Node 01');
      expect(el.textContent).toContain('deploy@10.0.10.5:22');
      expect(el.textContent).toContain('SHA256:hostfp1');
      expect(el.textContent).toContain('Gespeicherte Hosts (1)');
    });

    it('keeps a valid testGroupId on reload and falls back when the selected group is removed', async () => {
      const g1 = makeGroup({ id: 'g-1', name: 'Alpha' });
      const g2 = makeGroup({ id: 'g-2', name: 'Beta' });

      await mountAndLoad({ groups: [g1, g2] });
      component.onTestGroupChange('g-2');
      component.testHostFilter.set('h-1');

      const keepPromise = component.loadAll();
      flushLoadAll({ groups: [g1, g2] });
      await keepPromise;

      expect(component.testGroupId()).toBe('g-2');
      expect(component.testHostFilter()).toBe('h-1');

      const replacePromise = component.loadAll();
      flushLoadAll({ groups: [g1] });
      await replacePromise;

      expect(component.testGroupId()).toBe('g-1');
      expect(component.testHostFilter()).toBe('');

      const clearPromise = component.loadAll();
      flushLoadAll({ groups: [] });
      await clearPromise;

      expect(component.testGroupId()).toBe('');
    });

    it('shows an error toast and clears loadingAll when initial loading fails', async () => {
      mountComponent();

      const hostsReq = httpMock.expectOne('/api/ssh/hosts');
      hostsReq.flush({ error: 'backend down' }, { status: 500, statusText: 'Server Error' });
      const keysReq = httpMock.expectOne('/api/ssh/keys');
      keysReq.flush({ keys: [] });
      const groupsReq = httpMock.expectOne('/api/ssh/groups');
      groupsReq.flush({ groups: [] });

      await flushMicrotasks();

      expect(component.loadingAll()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('SSH-Daten konnten nicht geladen werden.');
    });
  });

  describe('empty states', () => {
    it('renders empty states across hosts, keys, and groups tabs when no data or workspace exists', async () => {
      const el = await mountAndLoad();

      expect(el.textContent).toContain('Noch keine SSH-Hosts gespeichert.');
      expect(el.textContent).toContain('Gespeicherte Hosts (0)');
      const fleetBtn = Array.from(el.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
        btn.textContent?.includes('Alle Hosts testen'),
      );
      expect(fleetBtn?.disabled).toBe(true);
      expect(el.querySelector('z-alert.z-alert--warning')).toBeNull();
      expect(el.querySelector('app-ssh-terminal-panel')).toBeNull();

      clickTab(el, 1);
      expect(el.textContent).toContain('Key-Vault (0)');
      expect(el.textContent).toContain('Noch keine SSH-Keys im Vault.');
      expect(el.textContent).toContain('Lokale ~/.ssh Keys scannen');

      clickTab(el, 2);
      expect(el.textContent).toContain('SSH-Gruppen (0)');
      expect(el.textContent).toContain('Noch keine SSH-Gruppen konfiguriert.');
      expect(el.textContent).toContain('Noch keine Hosts angelegt.');
      expect(el.textContent).toContain('Agent-Zugriff für aktuelles Projekt');
      expect(el.textContent).toContain('Kein Workspace ausgewählt.');
    });

    it('renders workspace empty-groups hint when a workspace is selected but no groups exist', async () => {
      const ws = makeWorkspace({ name: 'Core Platform' });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      const el = await mountAndLoad();
      clickTab(el, 2);

      expect(el.textContent).toContain('Schnell-Freigabe für Workspace: Core Platform');
      expect(el.textContent).toContain(
        'Erstelle zuerst eine SSH-Gruppe oben, um Agent-Freigaben zu vergeben.',
      );
    });
  });

  describe('tab switching', () => {
    it('switches rendered panels between hosts, keys, and groups via tab buttons', async () => {
      const el = await mountAndLoad({
        hosts: [makeHost()],
        keys: [makeKey()],
        groups: [makeGroup()],
      });

      const initialTabs = Array.from(el.querySelectorAll<HTMLButtonElement>('z-tab-group button[role="tab"]'));
      expect(initialTabs).toHaveLength(3);
      expect(initialTabs[0].getAttribute('aria-selected')).toBe('true');
      expect(initialTabs[1].getAttribute('aria-selected')).toBe('false');
      expect(initialTabs[2].getAttribute('aria-selected')).toBe('false');

      const afterKeys = clickTab(el, 1);
      expect(component.activeTab()).toBe('keys');
      expect(afterKeys[1].getAttribute('aria-selected')).toBe('true');
      expect(el.querySelector('app-ssh-hosts-tab')).toBeNull();
      expect(el.querySelector('app-ssh-keys-tab')).not.toBeNull();
      expect(el.querySelector('app-ssh-groups-tab')).toBeNull();

      const afterGroups = clickTab(el, 2);
      expect(component.activeTab()).toBe('groups');
      expect(afterGroups[2].getAttribute('aria-selected')).toBe('true');
      expect(el.querySelector('app-ssh-keys-tab')).toBeNull();
      expect(el.querySelector('app-ssh-groups-tab')).not.toBeNull();

      const afterHosts = clickTab(el, 0);
      expect(component.activeTab()).toBe('hosts');
      expect(afterHosts[0].getAttribute('aria-selected')).toBe('true');
      expect(el.querySelector('app-ssh-hosts-tab')).not.toBeNull();
      expect(el.querySelector('app-ssh-groups-tab')).toBeNull();
    });

    it('jumps from hosts tab to the inline unlock form on the keys tab', async () => {
      const lockedKey = makeKey({
        id: 'k-locked',
        name: 'Locked Key',
        encrypted: true,
        unlocked: false,
      });
      const el = await mountAndLoad({ keys: [lockedKey] });

      component.unlockPassphrase.set('stale');
      component.unlockRememberPassphrase.set(false);

      const unlockBtn = Array.from(el.querySelectorAll<HTMLButtonElement>('z-alert button')).find((btn) =>
        btn.textContent?.includes('Key entsperren'),
      );
      expect(unlockBtn).toBeDefined();
      unlockBtn?.click();
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('keys');
      expect(component.unlockingKeyId()).toBe('k-locked');
      expect(component.unlockPassphrase()).toBe('');
      expect(component.unlockRememberPassphrase()).toBe(true);
      expect(el.querySelector('input[id="unlock-key-passphrase-k-locked"]')).not.toBeNull();
    });

    it('switches to hosts tab and pre-populates keyId when creating a host from a key', async () => {
      const key = makeKey({ id: 'k-9', name: 'Deploy Key 9' });
      const el = await mountAndLoad({ keys: [key] });
      clickTab(el, 1);
      component.editingHostId.set('h-old');

      component.newHostWithKey(key);
      fixture?.detectChanges();

      expect(component.editingHostId()).toBeNull();
      expect(component.hostForm().keyId).toBe('k-9');
      expect(component.hostForm().keyPath).toBe('');
      expect(component.activeTab()).toBe('hosts');
      expect(toastMock.show).toHaveBeenCalledWith('Neuer Server nutzt SSH-Key „Deploy Key 9“.');
    });
  });

  describe('computed signals', () => {
    it('computes lockedKeys, fleetSummary, selectedTestGroup, and groupAssignmentsMap', async () => {
      const plainKey = makeKey({ id: 'k-plain', encrypted: false, unlocked: false });
      const lockedKey = makeKey({ id: 'k-lock', name: 'Locked', encrypted: true, unlocked: false });
      const unlockedKey = makeKey({ id: 'k-open', encrypted: true, unlocked: true });
      const groupA = makeGroup({ id: 'g-1', name: 'Prod' });
      const groupB = makeGroup({ id: 'g-2', name: 'Staging' });
      const ws1 = makeWorkspace({
        id: 'ws-1',
        name: 'Zenit Ops',
        sshGroups: ['g-1', 'g-1'],
        layers: [
          makeLayer({ id: 'daemon', name: 'Daemon', sshGroups: ['g-1', 'g-2'] }),
          makeLayer({ id: 'frontend', name: '', sshGroups: ['g-2'] }),
        ],
      });
      const ws2 = makeWorkspace({
        id: 'ws-2',
        name: 'Billing',
        sshGroups: ['g-2'],
        layers: [],
      });
      stateMock.workspaces.set([ws1, ws2]);
      stateMock.selectedWorkspace.set(ws1);

      await mountAndLoad({
        keys: [plainKey, lockedKey, unlockedKey],
        groups: [groupA, groupB],
      });

      expect(component.lockedKeys().map((k) => k.id)).toEqual(['k-lock']);
      expect(component.fleetSummary()).toBeNull();

      component.hostHealth.set({
        'h-1': makeExecResult({ hostId: 'h-1', ok: true }),
        'h-2': makeExecResult({ hostId: 'h-2', ok: false, error: 'timeout' }),
        'h-3': makeExecResult({ hostId: 'h-3', ok: true }),
      });
      expect(component.fleetSummary()).toEqual({ online: 2, total: 3 });

      expect(component.selectedTestGroup()?.id).toBe('g-1');
      component.testGroupId.set('missing');
      expect(component.selectedTestGroup()).toBeNull();
      component.testGroupId.set('');
      expect(component.selectedTestGroup()).toBeNull();

      expect(component.groupAssignmentsMap()).toEqual({
        'g-1': ['Zenit Ops (Workspace)', 'Zenit Ops / Daemon'],
        'g-2': ['Zenit Ops / Daemon', 'Zenit Ops / frontend', 'Billing (Workspace)'],
      });
    });
  });

  describe('error alerts and group command execution', () => {
    it('renders locked-key warning alert on hosts tab with all locked key names', async () => {
      const k1 = makeKey({ id: 'k-1', name: 'Alpha Vault', encrypted: true, unlocked: false });
      const k2 = makeKey({ id: 'k-2', name: 'Beta Vault', encrypted: true, unlocked: false });

      const el = await mountAndLoad({ keys: [k1, k2] });
      const alert = el.querySelector('z-alert.z-alert--warning[role="status"]');
      expect(alert).not.toBeNull();
      expect(alert?.textContent).toContain('Alpha Vault');
      expect(alert?.textContent).toContain('Beta Vault');
    });

    it('renders danger alert for failed host test and clears it when dismissed', async () => {
      const host = makeHost();
      const el = await mountAndLoad({ hosts: [host] });

      const promise = component.testHost(host);
      const req = httpMock.expectOne('/api/ssh/hosts/h-1/test');
      expect(req.request.method).toBe('POST');
      req.flush(
        makeExecResult({
          ok: false,
          output: '',
          error: 'Permission denied (publickey)',
        }),
      );
      await promise;
      fixture?.detectChanges();

      expect(component.testingHostId()).toBeNull();
      expect(component.hostHealth()['h-1']?.ok).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith(
        'Test für „Prod Node 01“ fehlgeschlagen: Permission denied (publickey)',
      );
      const dangerAlert = el.querySelector('z-alert.z-alert--danger[role="alert"]');
      expect(dangerAlert).not.toBeNull();
      expect(dangerAlert?.textContent).toContain('Verbindungsfehler');
      expect(dangerAlert?.textContent).toContain('Permission denied (publickey)');

      const dismissBtn = Array.from(el.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
        btn.textContent?.includes('Schließen'),
      );
      expect(dismissBtn).toBeDefined();
      dismissBtn?.click();
      fixture?.detectChanges();

      expect(component.lastHostTest()).toBeNull();
      expect(el.querySelector('z-alert.z-alert--danger[role="alert"]')).toBeNull();
    });

    it('validates group command execution and renders API and per-host error alerts', async () => {
      const group = makeGroup();
      const el = await mountAndLoad({ hosts: [makeHost()], groups: [group] });
      clickTab(el, 2);

      component.testGroupId.set('');
      await component.runGroupCommand();
      expect(toastMock.error).toHaveBeenCalledWith('Bitte wähle zuerst eine SSH-Gruppe aus.');

      component.onTestGroupChange('g-1');
      component.testCommand.set('   ');
      await component.runGroupCommand();
      expect(toastMock.error).toHaveBeenCalledWith('Bitte gib einen Befehl ein.');

      component.testCommand.set('rm -rf /');
      const failPromise = component.runGroupCommand();
      const failReq = httpMock.expectOne('/api/ssh/groups/g-1/exec');
      expect(failReq.request.method).toBe('POST');
      expect(failReq.request.body).toEqual({ command: 'rm -rf /', hostId: '' });
      failReq.flush(
        { error: 'Befehl durch read-only Policy blockiert' },
        { status: 403, statusText: 'Forbidden' },
      );
      await failPromise;
      fixture?.detectChanges();

      expect(component.execRunning()).toBe(false);
      expect(component.execError()).toBe('Befehl durch read-only Policy blockiert');
      expect(toastMock.error).toHaveBeenCalledWith('Befehl durch read-only Policy blockiert');
      const execAlert = el.querySelector('app-ssh-group-exec-panel z-alert.z-alert--danger[role="alert"]');
      expect(execAlert).not.toBeNull();
      expect(execAlert?.textContent).toContain('Ausführung abgelehnt / fehlgeschlagen');
      expect(execAlert?.textContent).toContain('Befehl durch read-only Policy blockiert');

      component.testCommand.set('uptime');
      component.testHostFilter.set('h-1');
      const partialPromise = component.runGroupCommand();
      const partialReq = httpMock.expectOne('/api/ssh/groups/g-1/exec');
      expect(partialReq.request.body).toEqual({ command: 'uptime', hostId: 'h-1' });
      partialReq.flush({
        results: [
          makeExecResult({ hostId: 'h-1', ok: true, output: 'load average: 0.1' }),
          makeExecResult({
            hostId: 'h-2',
            hostName: 'Node 02',
            ok: false,
            output: '',
            error: 'Connection refused',
          }),
        ],
      });
      await partialPromise;
      fixture?.detectChanges();

      expect(component.execError()).toBe('');
      expect(component.execResults()).toHaveLength(2);
      expect(toastMock.show).toHaveBeenCalledWith('Ausführung abgeschlossen: 1/2 Hosts OK.');
      const hostErrAlert = el.querySelector('app-ssh-group-exec-panel .ssh-exec-result-error[role="alert"]');
      expect(hostErrAlert?.textContent).toContain('Connection refused');
    });

    it('handles empty and all-ok group exec responses', async () => {
      await mountAndLoad({ groups: [makeGroup()] });

      const emptyPromise = component.runGroupCommand();
      httpMock.expectOne('/api/ssh/groups/g-1/exec').flush({ results: [] });
      await emptyPromise;
      expect(toastMock.show).toHaveBeenCalledWith('Diese SSH-Gruppe enthält noch keine Hosts.');

      const okPromise = component.runGroupCommand();
      httpMock.expectOne('/api/ssh/groups/g-1/exec').flush({ results: [makeExecResult({ ok: true })] });
      await okPromise;
      expect(toastMock.success).toHaveBeenCalledWith('Befehl auf 1/1 Hosts erfolgreich ausgeführt.');
    });
  });

  describe('host CRUD, fleet checks, K8s transport, host-key reset, terminal, and clipboard', () => {
    it('validates required host fields and creates a new host with trimmed defaults', async () => {
      await mountAndLoad();

      await component.saveHost();
      expect(toastMock.error).toHaveBeenCalledWith('Name, Host und Benutzer sind Pflichtfelder.');
      httpMock.expectNone('/api/ssh/hosts');

      component.patchHostForm({
        name: '  Edge 01  ',
        host: '  10.0.20.9  ',
        port: '',
        user: '  ubuntu  ',
        keyId: '  k-1  ',
        keyPath: '   ',
        description: '  Frankfurt node  ',
      });
      component.toggleHostGroup('g-1', true);
      component.toggleHostGroup('g-2', true);
      component.toggleHostGroup('g-2', false);

      const promise = component.saveHost();
      const postReq = httpMock.expectOne('/api/ssh/hosts');
      expect(postReq.request.method).toBe('POST');
      expect(postReq.request.body).toEqual({
        name: 'Edge 01',
        host: '10.0.20.9',
        port: DEFAULT_SSH_PORT,
        user: 'ubuntu',
        keyId: 'k-1',
        keyPath: DEFAULT_SSH_KEY_PATH,
        groupIds: ['g-1'],
        description: 'Frankfurt node',
      });
      postReq.flush(makeHost({ id: 'h-new', name: 'Edge 01' }));

      await flushMicrotasks();
      flushLoadAll({ hosts: [makeHost({ id: 'h-new', name: 'Edge 01' })] });
      await promise;

      expect(component.savingHost()).toBe(false);
      expect(component.editingHostId()).toBeNull();
      expect(component.hostForm().user).toBe(DEFAULT_SSH_USER);
      expect(toastMock.success).toHaveBeenCalledWith('SSH-Host gespeichert.');
    });

    it('edits, cancels, and reports save errors for hosts', async () => {
      const host = makeHost({ port: 2222, keyId: 'k-1', description: 'Old desc' });
      await mountAndLoad({ hosts: [host] });

      component.startEditHost(host);
      expect(component.editingHostId()).toBe('h-1');
      expect(component.hostForm().port).toBe(2222);

      component.cancelEditHost();
      expect(component.editingHostId()).toBeNull();
      expect(component.hostForm().name).toBe('');

      component.startEditHost(host);
      component.patchHostForm({ description: 'Updated desc' });
      const updatePromise = component.saveHost();
      const putReq = httpMock.expectOne('/api/ssh/hosts/h-1');
      expect(putReq.request.method).toBe('PUT');
      expect(putReq.request.body).toEqual({
        name: 'Prod Node 01',
        host: '10.0.10.5',
        port: 2222,
        user: 'deploy',
        keyId: 'k-1',
        keyPath: '~/.ssh/id_ed25519',
        groupIds: ['g-1'],
        description: 'Updated desc',
      });
      putReq.flush({ ...host, description: 'Updated desc' });

      await flushMicrotasks();
      flushLoadAll({ hosts: [{ ...host, description: 'Updated desc' }] });
      await updatePromise;
      expect(toastMock.success).toHaveBeenCalledWith('SSH-Host aktualisiert.');

      component.patchHostForm({ name: 'Bad', host: 'bad.host', user: 'root' });
      const errPromise = component.saveHost();
      httpMock
        .expectOne('/api/ssh/hosts')
        .flush({ error: 'Duplicate host' }, { status: 409, statusText: 'Conflict' });
      await errPromise;

      expect(component.savingHost()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Duplicate host');
    });

    it('handles confirmed, cancelled, and failed host deletion', async () => {
      const host = makeHost();
      await mountAndLoad({ hosts: [host] });
      component.activeHost.set(host);
      component.startEditHost(host);

      dialogMock.confirm.mockReturnValueOnce(of(false));
      await component.deleteHost(host);
      httpMock.expectNone('/api/ssh/hosts/h-1');
      expect(component.activeHost()?.id).toBe('h-1');
      expect(component.editingHostId()).toBe('h-1');

      dialogMock.confirm.mockReturnValueOnce(of(true));
      const delPromise = component.deleteHost(host);
      await flushMicrotasks();
      const delReq = httpMock.expectOne('/api/ssh/hosts/h-1');
      expect(delReq.request.method).toBe('DELETE');
      delReq.flush({ deleted: 'h-1' });

      await flushMicrotasks();
      flushLoadAll({ hosts: [] });
      await delPromise;

      expect(component.activeHost()).toBeNull();
      expect(component.editingHostId()).toBeNull();
      expect(toastMock.show).toHaveBeenCalledWith('SSH-Host „Prod Node 01“ entfernt.');

      dialogMock.confirm.mockReturnValueOnce(of(true));
      const failPromise = component.deleteHost(host);
      await flushMicrotasks();
      httpMock
        .expectOne('/api/ssh/hosts/h-1')
        .flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
      await failPromise;
      expect(toastMock.error).toHaveBeenCalledWith('Entfernen fehlgeschlagen.');
    });

    it('runs single host test and fleet checks including partial failures', async () => {
      await mountAndLoad({ hosts: [] });
      await component.testAllHosts();
      httpMock.expectNone((req) => req.url.endsWith('/test'));

      const h1 = makeHost({ id: 'h-1', name: 'Node 1' });
      const h2 = makeHost({ id: 'h-2', name: 'Node 2' });
      component.hosts.set([h1, h2]);

      const singleOkPromise = component.testHost(h1);
      httpMock
        .expectOne('/api/ssh/hosts/h-1/test')
        .flush(makeExecResult({ hostId: 'h-1', ok: true, latencyMs: 18 }));
      await singleOkPromise;
      expect(toastMock.success).toHaveBeenCalledWith('Verbindung zu „Node 1“ OK (18 ms).');

      const singleErrPromise = component.testHost(h2);
      httpMock
        .expectOne('/api/ssh/hosts/h-2/test')
        .flush({ error: 'unreachable' }, { status: 502, statusText: 'Bad Gateway' });
      await singleErrPromise;
      expect(toastMock.error).toHaveBeenCalledWith('unreachable');

      const allOkPromise = component.testAllHosts();
      httpMock.expectOne('/api/ssh/hosts/h-1/test').flush(makeExecResult({ hostId: 'h-1', ok: true }));
      httpMock.expectOne('/api/ssh/hosts/h-2/test').flush(makeExecResult({ hostId: 'h-2', ok: true }));
      await allOkPromise;
      expect(component.testingFleet()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith('Fleet-Check: Alle 2/2 Server online.');

      const partialPromise = component.testAllHosts();
      httpMock.expectOne('/api/ssh/hosts/h-1/test').flush(makeExecResult({ hostId: 'h-1', ok: true }));
      httpMock
        .expectOne('/api/ssh/hosts/h-2/test')
        .flush({ error: 'down' }, { status: 500, statusText: 'Server Error' });
      await partialPromise;
      expect(toastMock.warning).toHaveBeenCalledWith('Fleet-Check: 1/2 Server online.');
    });

    it('switches Kubernetes transport, resets pinned host key with concurrency guard, opens terminal, and copies text', async () => {
      const host = makeHost();
      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      const el = await mountAndLoad({ hosts: [host] });

      const k8sPromise = component.openInKubernetes(host);
      const k8sReq = httpMock.expectOne('/api/k8s/transport');
      expect(k8sReq.request.method).toBe('POST');
      expect(k8sReq.request.body).toEqual({ sshHostId: 'h-1' });
      k8sReq.flush({
        ok: true,
        transport: 'ssh',
        sshHostId: 'h-1',
        overview: {
          kubeconfigPath: '',
          kubeconfigFound: false,
          currentContext: '',
          contexts: [],
          kubectlAvailable: true,
        },
      });
      await k8sPromise;

      expect(component.openingK8sHostId()).toBeNull();
      expect(toastMock.success).toHaveBeenCalledWith('Kubernetes-Transport auf SSH (Prod Node 01) gesetzt.');
      expect(navigateSpy).toHaveBeenCalledWith(['/kubernetes']);

      const k8sFailPromise = component.openInKubernetes(host);
      httpMock
        .expectOne('/api/k8s/transport')
        .flush({ error: 'kubectl missing' }, { status: 500, statusText: 'Server Error' });
      await k8sFailPromise;
      expect(toastMock.error).toHaveBeenCalledWith('kubectl missing');

      const resetPromise = component.resetHostKey(host);
      await component.resetHostKey(host);
      const resetReq = httpMock.expectOne('/api/ssh/hosts/h-1/reset-host-key');
      expect(resetReq.request.method).toBe('POST');
      expect(resetReq.request.body).toEqual({});
      resetReq.flush({ reset: true, hostId: 'h-1' });
      await flushMicrotasks();
      flushLoadAll({ hosts: [host] });
      await resetPromise;

      expect(component.resettingHostKeyId()).toBeNull();
      expect(toastMock.success).toHaveBeenCalledWith(
        'Gepinnter Host-Key für „Prod Node 01“ zurückgesetzt — beim nächsten Verbindungsaufbau wird der Server neu gepinnt.',
      );

      const resetFailPromise = component.resetHostKey(host);
      httpMock
        .expectOne('/api/ssh/hosts/h-1/reset-host-key')
        .flush({ error: 'reset denied' }, { status: 403, statusText: 'Forbidden' });
      await resetFailPromise;
      expect(toastMock.error).toHaveBeenCalledWith('reset denied');

      component.connectTerminal(host);
      fixture?.detectChanges();
      expect(component.activeHost()).toEqual(host);
      expect(component.terminalSessionSeq()).toBe(1);
      expect(el.querySelector('app-ssh-terminal-panel')).not.toBeNull();

      const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText },
      });
      try {
        await component.copyToClipboard('', 'Leer');
        expect(writeText).not.toHaveBeenCalled();

        await component.copyToClipboard('ssh-ed25519 AAAA', 'Public Key');
        expect(writeText).toHaveBeenCalledWith('ssh-ed25519 AAAA');
        expect(toastMock.success).toHaveBeenCalledWith('Public Key in die Zwischenablage kopiert.');

        writeText.mockRejectedValueOnce(new Error('denied'));
        await component.copyToClipboard('secret', 'Key');
        expect(toastMock.error).toHaveBeenCalledWith('Kopieren in die Zwischenablage fehlgeschlagen.');
      } finally {
        if (originalClipboard) {
          Object.defineProperty(navigator, 'clipboard', originalClipboard);
        } else {
          delete (navigator as { clipboard?: Clipboard }).clipboard;
        }
      }
    });
  });

  describe('key vault CRUD flows', () => {
    it('validates and generates an Ed25519 key with and without saved passphrase', async () => {
      await mountAndLoad();

      await component.generateKey();
      expect(toastMock.error).toHaveBeenCalledWith('Bitte gib einen Namen für den neuen SSH-Key an.');
      httpMock.expectNone('/api/ssh/keys/generate');

      component.patchGenForm({
        name: '  Deploy Key  ',
        comment: '  ci@zenit  ',
        passphrase: 'pw',
        savePassphrase: true,
      });
      const created = makeKey({ id: 'k-gen', name: 'Deploy Key', encrypted: true, hasSavedPassphrase: true });
      const genPromise = component.generateKey();
      const genReq = httpMock.expectOne('/api/ssh/keys/generate');
      expect(genReq.request.method).toBe('POST');
      expect(genReq.request.body).toEqual({
        name: 'Deploy Key',
        comment: 'ci@zenit',
        passphrase: 'pw',
        savePassphrase: true,
      });
      genReq.flush(created);

      await flushMicrotasks();
      flushLoadAll({ keys: [created] });
      await genPromise;

      expect(component.generatingKey()).toBe(false);
      expect(component.lastGeneratedKey()).toEqual(created);
      expect(component.genForm().name).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Ed25519 Key „Deploy Key“ erstellt (Passphrase verschlüsselt gespeichert).',
      );

      component.patchGenForm({ name: 'Fail Key', passphrase: '' });
      const errPromise = component.generateKey();
      const errReq = httpMock.expectOne('/api/ssh/keys/generate');
      expect(errReq.request.body).toEqual({
        name: 'Fail Key',
        comment: '',
        savePassphrase: false,
      });
      errReq.flush({ error: 'keygen failed' }, { status: 500, statusText: 'Server Error' });
      await errPromise;
      expect(toastMock.error).toHaveBeenCalledWith('keygen failed');
    });

    it('discovers local keys and handles plain vs encrypted discovered key registration', async () => {
      await mountAndLoad();

      const discPromise = component.discoverKeys();
      const discReq = httpMock.expectOne('/api/ssh/keys/discover');
      expect(discReq.request.method).toBe('GET');
      const plainDk = makeDiscoveredKey();
      const encNoPubDk = makeDiscoveredKey({
        name: 'id_rsa_enc',
        privateKeyPath: '/home/ops/.ssh/id_rsa_enc',
        publicKey: '',
        encrypted: true,
      });
      const encWithPubDk = makeDiscoveredKey({
        name: 'id_ed25519_enc',
        privateKeyPath: '/home/ops/.ssh/id_ed25519_enc',
        encrypted: true,
      });
      discReq.flush({ keys: [plainDk, encNoPubDk, encWithPubDk] });
      await discPromise;

      expect(component.discoveringKeys()).toBe(false);
      expect(component.discoveredKeys()).toHaveLength(3);
      expect(toastMock.show).toHaveBeenCalledWith('3 lokale(r) Key(s) in ~/.ssh gefunden.');

      await component.registerDiscoveredKey(encNoPubDk);
      httpMock.expectNone('/api/ssh/keys/import');
      expect(component.importForm().name).toBe('id_rsa_enc');
      expect(component.importForm().path).toBe('/home/ops/.ssh/id_rsa_enc');

      const regPromise = component.registerDiscoveredKey(encWithPubDk);
      const regReq = httpMock.expectOne('/api/ssh/keys/import');
      expect(regReq.request.method).toBe('POST');
      expect(regReq.request.body).toEqual({
        name: 'id_ed25519_enc',
        privateKeyPath: '/home/ops/.ssh/id_ed25519_enc',
      });
      const regKey = makeKey({ id: 'k-enc', name: 'id_ed25519_enc', encrypted: true });
      regReq.flush(regKey);
      await flushMicrotasks();
      flushLoadAll({ keys: [regKey] });
      await regPromise;

      expect(component.registeringKeyPath()).toBeNull();
      expect(component.unlockingKeyId()).toBe('k-enc');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Key „id_ed25519_enc“ registriert — Passphrase jetzt eingeben & optional speichern.',
      );

      const discErrPromise = component.discoverKeys();
      httpMock
        .expectOne('/api/ssh/keys/discover')
        .flush({ error: 'scan failed' }, { status: 500, statusText: 'Server Error' });
      await discErrPromise;
      expect(toastMock.error).toHaveBeenCalledWith('Lokale ~/.ssh Keys konnten nicht gescannt werden.');
    });

    it('validates and imports keys via path and PEM', async () => {
      await mountAndLoad();

      await component.importKey();
      expect(toastMock.error).toHaveBeenCalledWith('Bitte gib einen Key-Namen an.');

      component.patchImportForm({ name: 'Missing Source', path: '', pem: '' });
      await component.importKey();
      expect(toastMock.error).toHaveBeenCalledWith(
        'Gib entweder einen lokalen Dateipfad oder einen PEM Private Key an.',
      );

      component.patchImportForm({
        name: 'Path Key',
        path: '~/.ssh/id_custom',
        pem: '',
        passphrase: '',
        savePassphrase: true,
      });
      const pathPromise = component.importKey();
      const pathReq = httpMock.expectOne('/api/ssh/keys/import');
      expect(pathReq.request.body).toEqual({
        name: 'Path Key',
        privateKeyPath: '~/.ssh/id_custom',
        savePassphrase: false,
      });
      const importedPath = makeKey({ id: 'k-path', name: 'Path Key' });
      pathReq.flush(importedPath);
      await flushMicrotasks();
      flushLoadAll({ keys: [importedPath] });
      await pathPromise;
      expect(toastMock.success).toHaveBeenCalledWith('SSH-Key „Path Key“ importiert.');

      component.patchImportForm({
        name: 'PEM Key',
        path: 'ignored-when-pem-set',
        pem: '-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----',
        passphrase: 'secret',
        savePassphrase: false,
      });
      const pemPromise = component.importKey();
      const pemReq = httpMock.expectOne('/api/ssh/keys/import');
      expect(pemReq.request.body).toEqual({
        name: 'PEM Key',
        privateKey: '-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----',
        passphrase: 'secret',
        savePassphrase: false,
      });
      pemReq.flush(makeKey({ id: 'k-pem', name: 'PEM Key', unlocked: true }));
      await flushMicrotasks();
      flushLoadAll();
      await pemPromise;
      expect(toastMock.success).toHaveBeenCalledWith('SSH-Key „PEM Key“ importiert (im RAM entsperrt).');
    });

    it('unlocks, locks, removes saved passphrase, assigns hosts, and deletes keys', async () => {
      const hostA = makeHost({ id: 'h-1', keyId: 'k-1' });
      const hostB = makeHost({ id: 'h-2', name: 'Node 02', keyId: '' });
      const managedKey = makeKey({
        id: 'k-1',
        name: 'Vault Key',
        managed: true,
        encrypted: true,
        unlocked: false,
      });
      const extKey = makeKey({
        id: 'k-ext',
        name: 'Ext Key',
        managed: false,
        privateKeyPath: '/home/ops/.ssh/ext',
      });
      await mountAndLoad({ hosts: [hostA, hostB], keys: [managedKey, extKey] });
      component.lastGeneratedKey.set(managedKey);

      component.toggleUnlockKey(managedKey);
      expect(component.unlockingKeyId()).toBe('k-1');
      await component.submitUnlockKey(managedKey);
      httpMock.expectNone('/api/ssh/keys/k-1/unlock');

      component.unlockPassphrase.set('my-pass');
      component.unlockRememberPassphrase.set(true);
      const unlockPromise = component.submitUnlockKey(managedKey);
      const unlockReq = httpMock.expectOne('/api/ssh/keys/k-1/unlock');
      expect(unlockReq.request.method).toBe('POST');
      expect(unlockReq.request.body).toEqual({ passphrase: 'my-pass', remember: true });
      unlockReq.flush({ keyId: 'k-1', unlocked: true, hasSavedPassphrase: true });
      await flushMicrotasks();
      flushLoadAll({ hosts: [hostA, hostB], keys: [managedKey, extKey] });
      await unlockPromise;
      expect(component.unlockingKeyId()).toBeNull();
      expect(toastMock.success).toHaveBeenCalledWith(
        'SSH-Key „Vault Key“ entsperrt und Passphrase verschlüsselt gespeichert.',
      );

      component.toggleUnlockKey(managedKey);
      component.toggleUnlockKey(managedKey);
      expect(component.unlockingKeyId()).toBeNull();

      const lockPromise = component.lockKey(managedKey);
      const lockReq = httpMock.expectOne('/api/ssh/keys/k-1/lock');
      expect(lockReq.request.method).toBe('POST');
      expect(lockReq.request.body).toEqual({ forgetPassphrase: false });
      lockReq.flush({ keyId: 'k-1', unlocked: false, hasSavedPassphrase: true });
      await flushMicrotasks();
      flushLoadAll({ hosts: [hostA, hostB], keys: [managedKey, extKey] });
      await lockPromise;
      expect(toastMock.show).toHaveBeenCalledWith('SSH-Key „Vault Key“ im RAM gesperrt.');

      const delPwPromise = component.deleteSavedPassphrase(managedKey);
      const delPwReq = httpMock.expectOne('/api/ssh/keys/k-1/passphrase');
      expect(delPwReq.request.method).toBe('DELETE');
      delPwReq.flush({ keyId: 'k-1', unlocked: false, hasSavedPassphrase: false });
      await flushMicrotasks();
      flushLoadAll({ hosts: [hostA, hostB], keys: [managedKey, extKey] });
      await delPwPromise;
      expect(toastMock.show).toHaveBeenCalledWith(
        'Gespeicherte Passphrase für „Vault Key“ gelöscht und Key gesperrt.',
      );

      component.toggleAssignKey(managedKey);
      expect(component.assigningKeyId()).toBe('k-1');
      expect(component.assignHostSelection()).toEqual(['h-1']);
      component.toggleAssignHost('h-1', false);
      await component.submitAssignKey(managedKey);
      httpMock.expectNone('/api/ssh/keys/k-1/assign');

      component.selectAllHostsForAssign();
      expect(component.assignHostSelection()).toEqual(['h-1', 'h-2']);
      const assignPromise = component.submitAssignKey(managedKey);
      const assignReq = httpMock.expectOne('/api/ssh/keys/k-1/assign');
      expect(assignReq.request.method).toBe('POST');
      expect(assignReq.request.body).toEqual({ hostIds: ['h-1', 'h-2'] });
      assignReq.flush({ keyId: 'k-1', updated: [hostA, hostB], count: 2 });
      await flushMicrotasks();
      flushLoadAll({ hosts: [hostA, hostB], keys: [managedKey, extKey] });
      await assignPromise;
      expect(component.assigningKeyId()).toBeNull();
      expect(toastMock.show).toHaveBeenCalledWith('SSH-Key „Vault Key“ auf 2 Server(n) zugewiesen.');

      dialogMock.confirm.mockReturnValueOnce(of(false));
      await component.deleteKey(extKey);
      expect(dialogMock.confirm).toHaveBeenLastCalledWith(
        expect.objectContaining({
          body: expect.stringContaining('/home/ops/.ssh/ext'),
        }),
      );
      httpMock.expectNone('/api/ssh/keys/k-ext');

      dialogMock.confirm.mockReturnValueOnce(of(true));
      const delKeyPromise = component.deleteKey(managedKey);
      await flushMicrotasks();
      const delKeyReq = httpMock.expectOne('/api/ssh/keys/k-1');
      expect(delKeyReq.request.method).toBe('DELETE');
      delKeyReq.flush({ deleted: 'k-1' });
      await flushMicrotasks();
      flushLoadAll({ hosts: [hostA, hostB], keys: [extKey] });
      await delKeyPromise;
      expect(component.lastGeneratedKey()).toBeNull();
      expect(toastMock.show).toHaveBeenCalledWith('SSH-Key „Vault Key“ gelöscht.');
    });
  });

  describe('group CRUD flows', () => {
    it('validates, creates, edits, cancels, and reports save errors for groups', async () => {
      await mountAndLoad();

      await component.saveGroup();
      expect(toastMock.error).toHaveBeenCalledWith('Bitte gib einen Gruppennamen an.');
      httpMock.expectNone('/api/ssh/groups');

      component.patchGroupForm({
        name: '  Ops Fleet  ',
        description: '  Read-write nodes  ',
        defaultKeyId: '   ',
        accessMode: 'read-write',
        allowedCsv: ' docker ps, systemctl status , ',
        blockedCsv: 'reboot, shutdown',
      });
      component.toggleGroupHost('h-1', true);
      component.toggleGroupHost('h-2', true);
      component.toggleGroupHost('h-2', false);

      const createPromise = component.saveGroup();
      const postReq = httpMock.expectOne('/api/ssh/groups');
      expect(postReq.request.method).toBe('POST');
      expect(postReq.request.body).toEqual({
        name: 'Ops Fleet',
        description: 'Read-write nodes',
        hostIds: ['h-1'],
        accessMode: 'read-write',
        allowedCommands: ['docker ps', 'systemctl status'],
        blockedCommands: ['reboot', 'shutdown'],
      });
      const created = makeGroup({
        id: 'g-new',
        name: 'Ops Fleet',
        accessMode: 'read-write',
        hostIds: ['h-1'],
      });
      postReq.flush(created);
      await flushMicrotasks();
      flushLoadAll({ groups: [created] });
      await createPromise;

      expect(component.savingGroup()).toBe(false);
      expect(component.editingGroupId()).toBeNull();
      expect(component.groupForm().name).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith('SSH-Gruppe „Ops Fleet“ gespeichert.');

      component.startEditGroup(created);
      expect(component.editingGroupId()).toBe('g-new');
      expect(component.groupForm().accessMode).toBe('read-write');

      component.cancelEditGroup();
      expect(component.editingGroupId()).toBeNull();
      expect(component.groupForm().accessMode).toBe('read-only');

      component.startEditGroup(created);
      component.patchGroupForm({ defaultKeyId: 'k-1' });
      const editPromise = component.saveGroup();
      const putReq = httpMock.expectOne('/api/ssh/groups/g-new');
      expect(putReq.request.method).toBe('PUT');
      expect(putReq.request.body).toEqual({
        id: 'g-new',
        name: 'Ops Fleet',
        description: 'Production daemon fleet',
        defaultKeyId: 'k-1',
        hostIds: ['h-1'],
        accessMode: 'read-write',
        allowedCommands: ['uptime', 'uname'],
        blockedCommands: ['reboot'],
      });
      putReq.flush(created);
      await flushMicrotasks();
      flushLoadAll({ groups: [created] });
      await editPromise;

      component.patchGroupForm({ name: 'Bad Group' });
      const errPromise = component.saveGroup();
      httpMock
        .expectOne('/api/ssh/groups')
        .flush({ error: 'invalid policy' }, { status: 400, statusText: 'Bad Request' });
      await errPromise;
      expect(toastMock.error).toHaveBeenCalledWith('invalid policy');
    });

    it('deletes groups and selects a group for the command tester', async () => {
      const group = makeGroup();
      await mountAndLoad({ groups: [group] });
      component.startEditGroup(group);
      component.testHostFilter.set('h-1');
      component.execError.set('old error');
      component.execResults.set([makeExecResult()]);

      component.selectGroupForTester(group);
      expect(component.testGroupId()).toBe('g-1');
      expect(component.testHostFilter()).toBe('');
      expect(component.execError()).toBe('');
      expect(component.execResults()).toEqual([]);
      expect(toastMock.show).toHaveBeenCalledWith('Gruppe „Daemon Nodes“ für den Befehlstester ausgewählt.');

      dialogMock.confirm.mockReturnValueOnce(of(false));
      await component.deleteGroup(group);
      httpMock.expectNone('/api/ssh/groups/g-1');
      expect(component.editingGroupId()).toBe('g-1');

      dialogMock.confirm.mockReturnValueOnce(of(true));
      const delPromise = component.deleteGroup(group);
      await flushMicrotasks();
      const delReq = httpMock.expectOne('/api/ssh/groups/g-1');
      expect(delReq.request.method).toBe('DELETE');
      delReq.flush({ deleted: 'g-1' });
      await flushMicrotasks();
      flushLoadAll({ groups: [] });
      await delPromise;

      expect(component.editingGroupId()).toBeNull();
      expect(toastMock.show).toHaveBeenCalledWith('SSH-Gruppe „Daemon Nodes“ gelöscht.');

      dialogMock.confirm.mockReturnValueOnce(of(true));
      const failPromise = component.deleteGroup(group);
      await flushMicrotasks();
      httpMock
        .expectOne('/api/ssh/groups/g-1')
        .flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
      await failPromise;
      expect(toastMock.error).toHaveBeenCalledWith('SSH-Gruppe konnte nicht gelöscht werden.');
    });
  });

  describe('workspace quick-assignment', () => {
    it('syncs selected workspace groups via effect, renders layer badges, and saves assignments', async () => {
      const g1 = makeGroup({ id: 'g-1', name: 'Daemon Nodes' });
      const g2 = makeGroup({ id: 'g-2', name: 'Web Nodes', accessMode: 'read-write' });
      const ws1 = makeWorkspace({
        id: 'ws-1',
        name: 'Zenit Ops',
        sshGroups: ['g-1'],
        layers: [
          makeLayer({ id: 'daemon', name: 'Daemon', sshGroups: ['g-1'] }),
          makeLayer({ id: 'web', name: 'Frontend', sshGroups: [] }),
        ],
      });
      const ws2 = makeWorkspace({
        id: 'ws-2',
        name: 'Edge API',
        sshGroups: ['g-2'],
        layers: [],
      });
      stateMock.workspaces.set([ws1, ws2]);
      stateMock.selectedWorkspace.set(ws1);

      const el = await mountAndLoad({ groups: [g1, g2] });
      expect(component.wsSelectedGroupIds()).toEqual(['g-1']);

      clickTab(el, 2);
      expect(el.textContent).toContain('Schnell-Freigabe für Workspace: Zenit Ops');
      expect(el.textContent).toContain('Daemon: Daemon Nodes');
      expect(el.textContent).toContain('Frontend: keine Layer-Gruppen');

      const g1Checkbox = el.querySelector<HTMLInputElement>(
        'input[type="checkbox"][aria-label="Workspace-Freigabe Daemon Nodes"]',
      );
      const g2Checkbox = el.querySelector<HTMLInputElement>(
        'input[type="checkbox"][aria-label="Workspace-Freigabe Web Nodes"]',
      );
      expect(g1Checkbox?.checked).toBe(true);
      expect(g2Checkbox?.checked).toBe(false);

      component.toggleWorkspaceGroup('g-2', true);
      fixture?.detectChanges();
      expect(component.wsSelectedGroupIds()).toEqual(['g-1', 'g-2']);
      expect(g2Checkbox?.checked).toBe(true);

      const savePromise = component.saveWorkspaceGroups();
      const putReq = httpMock.expectOne('/api/workspaces/ws-1/ssh-groups');
      expect(putReq.request.method).toBe('PUT');
      expect(putReq.request.body).toEqual({ sshGroups: ['g-1', 'g-2'] });
      putReq.flush({ sshGroups: ['g-1', 'g-2'] });
      await savePromise;

      expect(component.savingWsGroups()).toBe(false);
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith('SSH-Freigaben für „Zenit Ops“ gespeichert.');

      stateMock.selectedWorkspace.set(ws2);
      fixture?.detectChanges();
      expect(component.wsSelectedGroupIds()).toEqual(['g-2']);

      const failPromise = component.saveWorkspaceGroups();
      httpMock
        .expectOne('/api/workspaces/ws-2/ssh-groups')
        .flush({ error: 'forbidden' }, { status: 403, statusText: 'Forbidden' });
      await failPromise;
      expect(component.savingWsGroups()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('forbidden');

      stateMock.selectedWorkspace.set(null);
      fixture?.detectChanges();
      expect(component.wsSelectedGroupIds()).toEqual([]);
      await component.saveWorkspaceGroups();
      httpMock.expectNone('/api/workspaces/ws-2/ssh-groups');
    });
  });
});
