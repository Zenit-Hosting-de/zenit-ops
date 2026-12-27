import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { ZToastOptions } from 'zenit-ui';
import type {
  DBQueryResult,
  DBTableInfo,
  DBTablesResponse,
  EnvDatabaseConfig,
  EnvSQLSnippet,
  Environment,
} from '../../core/environments.models';
import type { SSHHost } from '../../core/models';
import { EnvDatabaseTabComponent } from './env-database-tab.component';
import { DEFAULT_SQL_QUERY } from './environments-ui.util';

interface MockToast {
  success: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  warning: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
}

interface FixtureOptions {
  workspaceId?: string;
  selectedEnv?: Environment | null;
  isCreatingNew?: boolean;
  savingEnv?: boolean;
  draftDb?: EnvDatabaseConfig;
  sshHosts?: readonly SSHHost[];
  isActive?: boolean;
  resetToken?: number;
  initialSnippets?: EnvSQLSnippet[];
}

const SNIPPETS_URL = '/api/workspaces/ws-alpha/environments/env-prod/db/snippets';
const DB_TEST_URL = '/api/workspaces/ws-alpha/environments/env-prod/db/test';
const DB_TABLES_URL = '/api/workspaces/ws-alpha/environments/env-prod/db/tables';
const DB_QUERY_URL = '/api/workspaces/ws-alpha/environments/env-prod/db/query';

function makeEnvironment(overrides: Partial<Environment> = {}): Environment {
  return {
    id: 'env-prod',
    workspaceId: 'ws-alpha',
    name: 'Production',
    slug: 'prod',
    kind: 'prod',
    protected: true,
    description: 'Live cluster',
    baseUrl: 'https://app.example.com',
    credentials: [],
    links: [],
    knowledge: [],
    ...overrides,
  };
}

function makeDbConfig(overrides: Partial<EnvDatabaseConfig> = {}): EnvDatabaseConfig {
  return {
    enabled: true,
    engine: 'postgres',
    accessMode: 'direct',
    sshHostId: '',
    host: 'db.internal',
    port: 5432,
    database: 'app_prod',
    username: 'postgres',
    password: '',
    hasPassword: false,
    sslMode: 'prefer',
    readOnly: true,
    kubeNamespace: '',
    kubeService: '',
    kubePodSelector: 'app=postgres',
    kubeContainer: '',
    ...overrides,
  };
}

function makeSSHHost(overrides: Partial<SSHHost> = {}): SSHHost {
  return {
    id: 'ssh-eu-1',
    name: 'EU Bastion',
    host: 'bastion.example.com',
    port: 22,
    user: 'ops',
    keyPath: '/home/ops/.ssh/id_ed25519',
    createdAt: '2026-01-01T00:00:00Z',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

function getRequiredEl<T extends Element>(root: ParentNode, selector: string): T {
  const el = root.querySelector<T>(selector);
  if (!el) {
    throw new Error(`Element "${selector}" not found`);
  }
  return el;
}

function findButtonByText(root: ParentNode, text: string): HTMLButtonElement {
  const buttons = Array.from(root.querySelectorAll<HTMLButtonElement>('button'));
  const match = buttons.find((btn) => (btn.textContent ?? '').includes(text));
  if (!match) {
    throw new Error(`Button containing "${text}" not found`);
  }
  return match;
}

function setInputValue(input: HTMLInputElement | HTMLTextAreaElement, value: string): void {
  input.value = value;
  input.dispatchEvent(new Event('input'));
}

function setSelectValue(select: HTMLSelectElement, value: string): void {
  select.value = value;
  select.dispatchEvent(new Event('change'));
}

describe('EnvDatabaseTabComponent', () => {
  let httpMock: HttpTestingController;
  let toastMock: MockToast;

  beforeEach(() => {
    toastMock = {
      success: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 1),
      warning: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 1),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 1),
    };

    TestBed.configureTestingModule({
      imports: [EnvDatabaseTabComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
      ],
    });

    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  function createFixture(options: FixtureOptions = {}): ComponentFixture<EnvDatabaseTabComponent> {
    const fixture = TestBed.createComponent(EnvDatabaseTabComponent);
    fixture.componentRef.setInput('workspaceId', options.workspaceId ?? 'ws-alpha');
    fixture.componentRef.setInput(
      'selectedEnv',
      options.selectedEnv === undefined ? makeEnvironment() : options.selectedEnv,
    );
    fixture.componentRef.setInput('isCreatingNew', options.isCreatingNew ?? false);
    fixture.componentRef.setInput('savingEnv', options.savingEnv ?? false);
    fixture.componentRef.setInput('draftDb', options.draftDb ?? makeDbConfig());
    fixture.componentRef.setInput('sshHosts', options.sshHosts ?? []);
    fixture.componentRef.setInput('isActive', options.isActive ?? true);
    if (options.resetToken !== undefined) {
      fixture.componentRef.setInput('resetToken', options.resetToken);
    }
    return fixture;
  }

  async function createActiveFixture(
    options: FixtureOptions = {},
  ): Promise<ComponentFixture<EnvDatabaseTabComponent>> {
    const fixture = createFixture(options);
    fixture.detectChanges();

    const env = options.selectedEnv === undefined ? makeEnvironment() : options.selectedEnv;
    const wsId = options.workspaceId ?? 'ws-alpha';
    const isCreating = options.isCreatingNew ?? false;
    const isActive = options.isActive ?? true;
    if (isActive && !isCreating && wsId && env) {
      const url = `/api/workspaces/${encodeURIComponent(wsId)}/environments/${encodeURIComponent(env.id)}/db/snippets`;
      const req = httpMock.expectOne(url);
      expect(req.request.method).toBe('GET');
      req.flush({ snippets: options.initialSnippets ?? [] });
    }

    await flushMicrotasks();
    fixture.detectChanges();
    return fixture;
  }

  describe('empty state and lifecycle', () => {
    it('renders the info alert and skips HTTP requests when creating a new environment or without selection', () => {
      const creatingFixture = createFixture({ isCreatingNew: true, selectedEnv: makeEnvironment() });
      creatingFixture.detectChanges();
      const creatingRoot = creatingFixture.nativeElement as HTMLElement;
      const creatingAlert = getRequiredEl<HTMLElement>(creatingRoot, 'z-alert');

      expect(creatingAlert.classList.contains('z-alert--info')).toBe(true);
      expect(creatingAlert.textContent).toContain('Speichere die Umgebung zuerst');
      expect(creatingRoot.querySelector('z-panel')).toBeNull();
      httpMock.expectNone(SNIPPETS_URL);

      const emptyFixture = createFixture({ isCreatingNew: false, selectedEnv: null });
      emptyFixture.detectChanges();
      const emptyRoot = emptyFixture.nativeElement as HTMLElement;
      const emptyAlert = getRequiredEl<HTMLElement>(emptyRoot, 'z-alert');

      expect(emptyAlert.classList.contains('z-alert--info')).toBe(true);
      expect(emptyRoot.querySelector('z-panel')).toBeNull();
      httpMock.expectNone(SNIPPETS_URL);
    });

    it('defers snippet loading while inactive and fetches once activated', async () => {
      const fixture = createFixture({ isActive: false });
      fixture.detectChanges();
      httpMock.expectNone(SNIPPETS_URL);

      fixture.componentRef.setInput('isActive', true);
      fixture.detectChanges();

      const req = httpMock.expectOne(SNIPPETS_URL);
      expect(req.request.method).toBe('GET');
      req.flush({ snippets: [] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(fixture.componentInstance.loadingSnippets()).toBe(false);
    });

    it('resets transient state and reloads snippets when resetToken changes', async () => {
      const initialSnippet: EnvSQLSnippet = {
        id: 'builtin-version',
        name: 'Version',
        query: 'SELECT version();',
        builtIn: true,
      };
      const fixture = await createActiveFixture({ initialSnippets: [initialSnippet] });
      const component = fixture.componentInstance;

      component.dbTestResult.set({ ok: true, accessPath: 'direct', durationMs: 12 });
      component.dbTables.set([{ schema: 'public', name: 'users', rowEstimate: 10 }]);
      component.dbTablesAccessPath.set('direct');
      component.dbTablesError.set('stale error');
      component.queryResult.set({ ok: true, columns: ['id'], rows: [[1]], rowCount: 1 });
      component.snippetsError.set('stale snippet error');
      component.showSaveSnippetForm.set(true);

      fixture.componentRef.setInput('resetToken', 1);
      fixture.detectChanges();

      expect(component.dbTestResult()).toBeNull();
      expect(component.dbTables()).toEqual([]);
      expect(component.dbTablesAccessPath()).toBe('');
      expect(component.dbTablesError()).toBeNull();
      expect(component.queryResult()).toBeNull();
      expect(component.dbSnippets()).toEqual([]);
      expect(component.snippetsError()).toBeNull();
      expect(component.showSaveSnippetForm()).toBe(false);

      const reloadReq = httpMock.expectOne(SNIPPETS_URL);
      expect(reloadReq.request.method).toBe('GET');
      reloadReq.flush({ snippets: [] });

      await flushMicrotasks();
      fixture.detectChanges();
      expect(component.loadingSnippets()).toBe(false);
    });
  });

  describe('production read-only warning alert', () => {
    it('renders the warning alert with polite status semantics when env kind is prod', async () => {
      const prodEnv = makeEnvironment({ kind: 'prod', protected: false });
      const fixture = await createActiveFixture({ selectedEnv: prodEnv });
      const root = fixture.nativeElement as HTMLElement;
      const alert = getRequiredEl<HTMLElement>(root, '.env-stack-4 > z-alert');

      expect(alert.classList.contains('z-alert--warning')).toBe(true);
      expect(alert.getAttribute('role')).toBe('status');
      expect(alert.getAttribute('aria-live')).toBe('polite');
      expect(alert.textContent).toContain('Produktions-Schutz aktiv:');
    });

    it('renders the warning alert when a non-prod environment is marked protected', async () => {
      const protectedDev = makeEnvironment({ id: 'env-dev', kind: 'dev', protected: true });
      const fixture = await createActiveFixture({ selectedEnv: protectedDev });
      const root = fixture.nativeElement as HTMLElement;
      const alert = getRequiredEl<HTMLElement>(root, '.env-stack-4 > z-alert');

      expect(alert.classList.contains('z-alert--warning')).toBe(true);
      expect(alert.getAttribute('role')).toBe('status');
      expect(alert.getAttribute('aria-live')).toBe('polite');
    });

    it('hides the warning alert for unprotected non-prod environments', async () => {
      const devEnv = makeEnvironment({ id: 'env-dev', kind: 'dev', protected: false });
      const fixture = await createActiveFixture({ selectedEnv: devEnv });
      const root = fixture.nativeElement as HTMLElement;

      expect(root.querySelector('.env-stack-4 > z-alert')).toBeNull();
    });
  });

  describe('draft patch outputs and save action', () => {
    it('emits dbPatch updates for toggles and direct connection fields', async () => {
      const fixture = await createActiveFixture({
        draftDb: makeDbConfig({ enabled: false, readOnly: true, hasPassword: false }),
      });
      const root = fixture.nativeElement as HTMLElement;
      const patches: Partial<EnvDatabaseConfig>[] = [];
      const sub = fixture.componentInstance.dbPatch.subscribe((patch) => patches.push(patch));

      const enableToggle = getRequiredEl<HTMLInputElement>(
        root,
        'input[role="switch"][aria-label="Datenbank aktivieren"]',
      );
      enableToggle.checked = true;
      enableToggle.dispatchEvent(new Event('change'));

      const readOnlyToggle = getRequiredEl<HTMLInputElement>(
        root,
        'input[role="switch"][aria-label="Datenbank Read-Only"]',
      );
      readOnlyToggle.checked = false;
      readOnlyToggle.dispatchEvent(new Event('change'));

      setSelectValue(getRequiredEl<HTMLSelectElement>(root, '#db-access-mode'), 'ssh_tunnel');
      setInputValue(getRequiredEl<HTMLInputElement>(root, '#db-host'), 'pg.eu.internal');
      setInputValue(getRequiredEl<HTMLInputElement>(root, '#db-port'), '5433');
      setInputValue(getRequiredEl<HTMLInputElement>(root, '#db-port'), '');
      setInputValue(getRequiredEl<HTMLInputElement>(root, '#db-name'), 'zenit_core');
      setInputValue(getRequiredEl<HTMLInputElement>(root, '#db-user'), 'readonly_app');
      const passInput = getRequiredEl<HTMLInputElement>(root, '#db-pass');
      expect(passInput.placeholder).toBe('Passwort eingeben');
      setInputValue(passInput, 'super-secret');
      setSelectValue(getRequiredEl<HTMLSelectElement>(root, '#db-ssl'), 'verify-full');

      fixture.detectChanges();
      sub.unsubscribe();

      expect(patches).toEqual([
        { enabled: true },
        { readOnly: false },
        { accessMode: 'ssh_tunnel' },
        { host: 'pg.eu.internal' },
        { port: 5433 },
        { port: 5432 },
        { database: 'zenit_core' },
        { username: 'readonly_app' },
        { password: 'super-secret' },
        { sslMode: 'verify-full' },
      ]);
    });

    it('renders SSH host and K8s inputs conditionally and emits their patches', async () => {
      const host = makeSSHHost();
      const fixture = await createActiveFixture({
        draftDb: makeDbConfig({ accessMode: 'ssh_tunnel', hasPassword: true }),
        sshHosts: [host],
      });
      const root = fixture.nativeElement as HTMLElement;
      const patches: Partial<EnvDatabaseConfig>[] = [];
      const sub = fixture.componentInstance.dbPatch.subscribe((patch) => patches.push(patch));

      expect(getRequiredEl<HTMLInputElement>(root, '#db-pass').placeholder).toBe(
        'Gespeichert (leer lassen zum Behalten)',
      );
      expect(root.querySelector('#db-k8s-svc')).toBeNull();

      const sshSelect = getRequiredEl<HTMLSelectElement>(root, '#db-ssh-host');
      expect(sshSelect.textContent).toContain('EU Bastion (ops@bastion.example.com:22)');
      setSelectValue(sshSelect, 'ssh-eu-1');

      fixture.componentRef.setInput(
        'draftDb',
        makeDbConfig({ accessMode: 'ssh_k8s_exec', sshHostId: 'ssh-eu-1', hasPassword: false }),
      );
      fixture.detectChanges();
      await flushMicrotasks();
      fixture.detectChanges();

      setInputValue(getRequiredEl<HTMLInputElement>(root, '#db-k8s-svc'), 'postgres-primary');
      setInputValue(getRequiredEl<HTMLInputElement>(root, '#db-k8s-sel'), 'app=postgres-primary');
      setInputValue(getRequiredEl<HTMLInputElement>(root, '#db-k8s-ctr'), 'postgres');

      sub.unsubscribe();

      expect(patches).toEqual([
        { sshHostId: 'ssh-eu-1' },
        { kubeService: 'postgres-primary' },
        { kubePodSelector: 'app=postgres-primary' },
        { kubeContainer: 'postgres' },
      ]);
    });

    it('emits saveDb on click and disables the save button while saving', async () => {
      const fixture = await createActiveFixture({ savingEnv: false });
      const root = fixture.nativeElement as HTMLElement;
      let saveCount = 0;
      const sub = fixture.componentInstance.saveDb.subscribe(() => {
        saveCount += 1;
      });

      const saveBtn = findButtonByText(root, 'DB-Konfiguration speichern');
      expect(saveBtn.disabled).toBe(false);
      saveBtn.click();
      expect(saveCount).toBe(1);

      fixture.componentRef.setInput('savingEnv', true);
      fixture.detectChanges();

      const savingBtn = findButtonByText(root, 'Speichere…');
      expect(savingBtn.disabled).toBe(true);
      sub.unsubscribe();
    });
  });

  describe('database connection test alerts', () => {
    it('renders a polite success status alert on successful connection test', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;
      const testBtn = findButtonByText(root, 'Verbindung testen');

      testBtn.click();
      fixture.detectChanges();

      expect(fixture.componentInstance.testingDb()).toBe(true);
      expect(testBtn.disabled).toBe(true);
      expect(testBtn.textContent).toContain('Teste…');

      const req = httpMock.expectOne(DB_TEST_URL);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      const result: DBQueryResult = { ok: true, accessPath: 'ssh_tunnel', durationMs: 18 };
      req.flush(result);

      await flushMicrotasks();
      fixture.detectChanges();

      const alert = getRequiredEl<HTMLElement>(root, '.env-stack-3 > z-alert');
      expect(alert.classList.contains('z-alert--success')).toBe(true);
      expect(alert.getAttribute('role')).toBe('status');
      expect(alert.getAttribute('aria-live')).toBe('polite');
      expect(alert.textContent).toContain('Verbindung erfolgreich');
      expect(alert.textContent).toContain('ssh_tunnel');
      expect(alert.textContent).toContain('18 ms');
      expect(alert.querySelector('.env-error-line')).toBeNull();
      expect(fixture.componentInstance.testingDb()).toBe(false);
    });

    it('renders an assertive danger alert without aria-live when the test result reports failure', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;

      findButtonByText(root, 'Verbindung testen').click();
      const req = httpMock.expectOne(DB_TEST_URL);
      req.flush({
        ok: false,
        accessPath: 'direct',
        durationMs: 42,
        error: 'password authentication failed',
      });

      await flushMicrotasks();
      fixture.detectChanges();

      const alert = getRequiredEl<HTMLElement>(root, '.env-stack-3 > z-alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.getAttribute('role')).toBe('alert');
      expect(alert.getAttribute('aria-live')).toBeNull();
      expect(alert.textContent).toContain('Verbindung fehlgeschlagen');
      expect(alert.textContent).toContain('direct');
      expect(alert.textContent).toContain('42 ms');
      expect(getRequiredEl<HTMLElement>(alert, '.env-error-line').textContent).toContain(
        'password authentication failed',
      );
    });

    it('renders a danger alert with role alert when the connection test HTTP request fails', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;

      findButtonByText(root, 'Verbindung testen').click();
      const req = httpMock.expectOne(DB_TEST_URL);
      req.flush({ error: 'dial tcp refused' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();
      fixture.detectChanges();

      const alert = getRequiredEl<HTMLElement>(root, '.env-stack-3 > z-alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.getAttribute('role')).toBe('alert');
      expect(alert.getAttribute('aria-live')).toBeNull();
      expect(alert.textContent).toContain('Verbindung fehlgeschlagen');
      expect(alert.textContent).toContain('dial tcp refused');
      expect(fixture.componentInstance.testingDb()).toBe(false);
    });
  });

  describe('table loading and error alerts', () => {
    it('loads tables, renders schema labels and estimates, and populates sqlQuery on selection', async () => {
      const fixture = await createActiveFixture();
      const component = fixture.componentInstance;
      const root = fixture.nativeElement as HTMLElement;

      const tables: DBTableInfo[] = [
        { schema: 'public', name: 'users', rowEstimate: 42 },
        { schema: 'audit', name: 'events' },
      ];
      const payload: DBTablesResponse = { tables, accessPath: 'ssh_k8s_exec' };

      const loadBtn = findButtonByText(root, 'Tabellen laden');
      loadBtn.click();
      fixture.detectChanges();

      expect(component.loadingTables()).toBe(true);
      expect(loadBtn.textContent).toContain('Lade Tabellen…');

      const req = httpMock.expectOne(DB_TABLES_URL);
      expect(req.request.method).toBe('GET');
      req.flush(payload);

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingTables()).toBe(false);
      expect(root.querySelector('.env-stack-2 > z-alert')).toBeNull();
      expect(root.textContent).toContain('Tabellen (2)');
      expect(getRequiredEl<HTMLElement>(root, '.env-stack-2 z-badge').textContent).toContain(
        'ssh_k8s_exec',
      );

      const tableButtons = Array.from(root.querySelectorAll<HTMLButtonElement>('.env-db-table-btn'));
      expect(tableButtons).toHaveLength(2);
      expect(tableButtons[0].textContent).toContain('users');
      expect(tableButtons[0].textContent).not.toContain('public.users');
      expect(tableButtons[0].textContent).toContain('~42');
      expect(tableButtons[1].textContent).toContain('audit.events');

      tableButtons[1].click();
      expect(component.sqlQuery()).toBe('SELECT * FROM "audit"."events" LIMIT 50;');

      tableButtons[0].click();
      expect(component.sqlQuery()).toBe('SELECT * FROM "public"."users" LIMIT 50;');
    });

    it('renders a danger alert when the tables payload contains an error message', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;

      findButtonByText(root, 'Tabellen laden').click();
      const req = httpMock.expectOne(DB_TABLES_URL);
      const payload: DBTablesResponse = {
        tables: [],
        accessPath: 'ssh_tunnel',
        error: 'permission denied for schema pg_catalog',
      };
      req.flush(payload);

      await flushMicrotasks();
      fixture.detectChanges();

      const alert = getRequiredEl<HTMLElement>(root, '.env-stack-2 > z-alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.getAttribute('role')).toBe('alert');
      expect(alert.textContent).toContain('permission denied for schema pg_catalog');
      expect(getRequiredEl<HTMLElement>(root, '.env-stack-2 z-badge').textContent).toContain(
        'ssh_tunnel',
      );
    });

    it('renders a danger alert when loading tables fails with an HTTP error', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;

      findButtonByText(root, 'Tabellen laden').click();
      const req = httpMock.expectOne(DB_TABLES_URL);
      req.flush({ error: 'tunnel timeout' }, { status: 502, statusText: 'Bad Gateway' });

      await flushMicrotasks();
      fixture.detectChanges();

      const alert = getRequiredEl<HTMLElement>(root, '.env-stack-2 > z-alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.getAttribute('role')).toBe('alert');
      expect(alert.textContent).toContain('tunnel timeout');
      expect(fixture.componentInstance.loadingTables()).toBe(false);
    });
  });

  describe('SQL snippets loading, errors, and CRUD', () => {
    it('renders built-in and custom snippets, applies them, and runs on play click', async () => {
      const builtIn: EnvSQLSnippet = {
        id: 'builtin-health',
        name: 'DB Health',
        description: 'Quick health check',
        query: 'SELECT 1 AS ok;',
        builtIn: true,
      };
      const custom: EnvSQLSnippet = {
        id: 'snip-users',
        name: 'Recent Users',
        query: 'SELECT id, email FROM users LIMIT 10;',
        category: 'custom',
      };
      const fixture = await createActiveFixture({ initialSnippets: [builtIn, custom] });
      const component = fixture.componentInstance;
      const root = fixture.nativeElement as HTMLElement;

      expect(root.textContent).toContain('SQL Snippets (2)');
      const chips = Array.from(root.querySelectorAll<HTMLElement>('.env-snippet-chip'));
      expect(chips).toHaveLength(2);
      expect(chips[0].classList.contains('env-snippet-chip--custom')).toBe(false);
      expect(chips[0].querySelector('button[aria-label="Snippet löschen"]')).toBeNull();
      expect(chips[1].classList.contains('env-snippet-chip--custom')).toBe(true);
      expect(chips[1].querySelector('button[aria-label="Snippet löschen"]')).not.toBeNull();

      getRequiredEl<HTMLButtonElement>(chips[0], '.env-snippet-chip__main').click();
      expect(component.sqlQuery()).toBe('SELECT 1 AS ok;');

      getRequiredEl<HTMLButtonElement>(chips[1], 'button[aria-label="Snippet direkt ausführen"]').click();
      const queryReq = httpMock.expectOne(DB_QUERY_URL);
      expect(queryReq.request.body).toEqual({
        query: 'SELECT id, email FROM users LIMIT 10;',
        maxRows: 100,
      });
      queryReq.flush({ ok: true, columns: ['id'], rows: [[7]], rowCount: 1 });

      await flushMicrotasks();
      fixture.detectChanges();
      expect(component.sqlQuery()).toBe('SELECT id, email FROM users LIMIT 10;');
    });

    it('renders a danger alert when snippet loading fails and recovers on refresh', async () => {
      const fixture = createFixture();
      fixture.detectChanges();

      const failedReq = httpMock.expectOne(SNIPPETS_URL);
      failedReq.flush({ error: 'snippets store offline' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();
      fixture.detectChanges();

      const root = fixture.nativeElement as HTMLElement;
      const alert = getRequiredEl<HTMLElement>(root, '.env-snippet-bar > z-alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.getAttribute('role')).toBe('alert');
      expect(alert.textContent).toContain('snippets store offline');

      getRequiredEl<HTMLButtonElement>(root, 'button[aria-label="Snippets neu laden"]').click();
      const retryReq = httpMock.expectOne(SNIPPETS_URL);
      retryReq.flush({
        snippets: [{ id: 'snip-1', name: 'Ping', query: 'SELECT 1;' }],
      });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(root.querySelector('.env-snippet-bar > z-alert')).toBeNull();
      expect(fixture.componentInstance.dbSnippets()).toHaveLength(1);
    });

    it('creates and deletes custom snippets and reports errors in the snippet alert', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;

      findButtonByText(root, 'Aktuelle Query als Snippet speichern').click();
      fixture.detectChanges();

      setInputValue(getRequiredEl<HTMLInputElement>(root, '#snippet-name-input'), 'Server Time');
      setInputValue(getRequiredEl<HTMLInputElement>(root, '#snippet-category-input'), 'ops');
      setInputValue(
        getRequiredEl<HTMLInputElement>(root, '#snippet-desc-input'),
        'Shows DB timestamp',
      );
      fixture.detectChanges();

      const saveForm = getRequiredEl<HTMLElement>(root, '.env-snippet-save-form');
      findButtonByText(saveForm, 'Snippet speichern').click();

      const createReq = httpMock.expectOne(SNIPPETS_URL);
      expect(createReq.request.method).toBe('POST');
      expect(createReq.request.body).toEqual({
        name: 'Server Time',
        description: 'Shows DB timestamp',
        query: DEFAULT_SQL_QUERY,
        category: 'ops',
      });
      const created: EnvSQLSnippet = {
        id: 'snip-time',
        name: 'Server Time',
        description: 'Shows DB timestamp',
        query: DEFAULT_SQL_QUERY,
        category: 'ops',
      };
      createReq.flush(created);

      await flushMicrotasks();
      fixture.detectChanges();

      expect(fixture.componentInstance.dbSnippets()).toEqual([created]);
      expect(root.querySelector('.env-snippet-save-form')).toBeNull();
      expect(toastMock.success).toHaveBeenCalledWith('Snippet „Server Time“ gespeichert.');

      const deleteBtn = getRequiredEl<HTMLButtonElement>(root, 'button[aria-label="Snippet löschen"]');
      deleteBtn.click();
      const deleteFailReq = httpMock.expectOne(`${SNIPPETS_URL}/snip-time`);
      expect(deleteFailReq.request.method).toBe('DELETE');
      deleteFailReq.flush({ error: 'delete rejected' }, { status: 403, statusText: 'Forbidden' });

      await flushMicrotasks();
      fixture.detectChanges();

      const alert = getRequiredEl<HTMLElement>(root, '.env-snippet-bar > z-alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.getAttribute('role')).toBe('alert');
      expect(alert.textContent).toContain('delete rejected');
      expect(fixture.componentInstance.dbSnippets()).toEqual([created]);

      deleteBtn.click();
      const deleteOkReq = httpMock.expectOne(`${SNIPPETS_URL}/snip-time`);
      deleteOkReq.flush({ deleted: 'snip-time' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(fixture.componentInstance.dbSnippets()).toEqual([]);
      expect(root.querySelector('.env-snippet-bar > z-alert')).toBeNull();
      expect(toastMock.success).toHaveBeenCalledWith('Snippet „Server Time“ gelöscht.');
    });
  });

  describe('SQL query execution and result rendering', () => {
    it('runs a query with maxRows and renders metadata badges and formatted table cells', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;

      setInputValue(
        getRequiredEl<HTMLTextAreaElement>(root, '#sql-query-input'),
        'SELECT id, name, note, meta FROM users;',
      );
      setInputValue(getRequiredEl<HTMLInputElement>(root, '#sql-max-rows'), '25');
      fixture.detectChanges();

      const runBtn = findButtonByText(root, 'Query ausführen');
      runBtn.click();
      fixture.detectChanges();

      expect(fixture.componentInstance.runningQuery()).toBe(true);
      expect(runBtn.disabled).toBe(true);
      expect(runBtn.textContent).toContain('Führe aus…');

      const req = httpMock.expectOne(DB_QUERY_URL);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        query: 'SELECT id, name, note, meta FROM users;',
        maxRows: 25,
      });
      const result: DBQueryResult = {
        ok: true,
        accessPath: 'ssh_tunnel',
        columns: ['id', 'name', 'note', 'meta'],
        rows: [
          [1, 'alpha', null, { role: 'admin' }],
          [2, 'beta', 'active', { role: 'viewer' }],
        ],
        rowCount: 2,
        durationMs: 31,
        truncated: true,
      };
      req.flush(result);

      await flushMicrotasks();
      fixture.detectChanges();

      expect(fixture.componentInstance.runningQuery()).toBe(false);
      expect(root.querySelector('.env-stack-3-min > z-alert')).toBeNull();
      expect(root.textContent).toContain('ssh_tunnel');
      expect(root.textContent).toContain('2 Zeilen');
      expect(root.textContent).toContain('31 ms');
      expect(root.textContent).toContain('Gekürzt');

      const headers = Array.from(root.querySelectorAll('table[zTable] thead th')).map((th) =>
        (th.textContent ?? '').trim(),
      );
      expect(headers).toEqual(['id', 'name', 'note', 'meta']);

      const rows = Array.from(root.querySelectorAll('table[zTable] tbody tr')).map((tr) =>
        Array.from(tr.querySelectorAll('td')).map((td) => (td.textContent ?? '').trim()),
      );
      expect(rows).toEqual([
        ['1', 'alpha', 'NULL', '{"role":"admin"}'],
        ['2', 'beta', 'active', '{"role":"viewer"}'],
      ]);
    });

    it('supports Ctrl+Enter and Meta+Enter shortcuts and renders rawOutput when columns are absent', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;
      const textarea = getRequiredEl<HTMLTextAreaElement>(root, '#sql-query-input');

      const ctrlEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        cancelable: true,
      });
      textarea.dispatchEvent(ctrlEnter);
      expect(ctrlEnter.defaultPrevented).toBe(true);

      const firstReq = httpMock.expectOne(DB_QUERY_URL);
      expect(firstReq.request.body).toEqual({
        query: DEFAULT_SQL_QUERY,
        maxRows: 100,
      });
      firstReq.flush({ ok: true, rawOutput: 'server_time | current_database\n2026-12-27 | app_prod' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(root.querySelector('table[zTable]')).toBeNull();
      expect(getRequiredEl<HTMLElement>(root, 'pre.env-pre').textContent).toContain(
        '2026-12-27 | app_prod',
      );

      const metaEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        metaKey: true,
        cancelable: true,
      });
      textarea.dispatchEvent(metaEnter);
      expect(metaEnter.defaultPrevented).toBe(true);

      const secondReq = httpMock.expectOne(DB_QUERY_URL);
      secondReq.flush({ ok: true, rawOutput: 'OK' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(getRequiredEl<HTMLElement>(root, 'pre.env-pre').textContent).toContain('OK');
    });

    it('renders danger alerts for query errors, fallback failure messages, and HTTP errors', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;
      const runBtn = findButtonByText(root, 'Query ausführen');

      runBtn.click();
      httpMock.expectOne(DB_QUERY_URL).flush({ ok: false, error: 'syntax error at or near "FROM"' });
      await flushMicrotasks();
      fixture.detectChanges();

      const explicitAlert = getRequiredEl<HTMLElement>(root, '.env-stack-3-min > z-alert');
      expect(explicitAlert.classList.contains('z-alert--danger')).toBe(true);
      expect(explicitAlert.getAttribute('role')).toBe('alert');
      expect(explicitAlert.textContent).toContain('syntax error at or near "FROM"');

      runBtn.click();
      httpMock.expectOne(DB_QUERY_URL).flush({ ok: false });
      await flushMicrotasks();
      fixture.detectChanges();

      const fallbackAlert = getRequiredEl<HTMLElement>(root, '.env-stack-3-min > z-alert');
      expect(fallbackAlert.textContent).toContain('Query fehlgeschlagen');

      runBtn.click();
      httpMock
        .expectOne(DB_QUERY_URL)
        .flush({ error: 'read-only transaction' }, { status: 403, statusText: 'Forbidden' });
      await flushMicrotasks();
      fixture.detectChanges();

      const httpErrorAlert = getRequiredEl<HTMLElement>(root, '.env-stack-3-min > z-alert');
      expect(httpErrorAlert.classList.contains('z-alert--danger')).toBe(true);
      expect(httpErrorAlert.getAttribute('role')).toBe('alert');
      expect(httpErrorAlert.textContent).toContain('read-only transaction');
      expect(fixture.componentInstance.runningQuery()).toBe(false);
    });

    it('disables query execution and skips HTTP requests when the SQL query is blank', async () => {
      const fixture = await createActiveFixture();
      const root = fixture.nativeElement as HTMLElement;

      setInputValue(getRequiredEl<HTMLTextAreaElement>(root, '#sql-query-input'), '   ');
      fixture.detectChanges();

      expect(findButtonByText(root, 'Query ausführen').disabled).toBe(true);
      await fixture.componentInstance.runSqlQuery();
      httpMock.expectNone(DB_QUERY_URL);
    });
  });
});
