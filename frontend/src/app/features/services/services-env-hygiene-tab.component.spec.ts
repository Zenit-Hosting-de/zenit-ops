import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  EnvFileSummary,
  EnvSecretFinding,
  EnvVarEntry,
  EnvVaultReport,
  EnvVaultSyncResult,
  LayerConfig,
} from '../../core/models';
import { ServicesEnvHygieneTabComponent } from './services-env-hygiene-tab.component';
import { createClosedEnvEditorDraft, envVarRowKey } from './services-ui.util';
import type { EnvStatusFilter, EnvVarEditorDraft } from './services-ui.util';

interface EnvHygieneInputs {
  workspaceName?: string;
  workspaceLayers?: readonly LayerConfig[];
  report?: EnvVaultReport | null;
  loading?: boolean;
  error?: string;
  syncingEnv?: boolean;
  syncingEnvExample?: boolean;
  lastEnvSync?: EnvVaultSyncResult | null;
  envSearchQuery?: string;
  envStatusFilter?: EnvStatusFilter;
  selectedEnvLayerId?: string;
  envFilterBySelectedLayer?: boolean;
  deletingEnvVarKey?: string;
  editorDraft?: EnvVarEditorDraft;
  savingEnvVar?: boolean;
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

function makeEnvFile(overrides: Partial<EnvFileSummary> = {}): EnvFileSummary {
  return {
    relPath: '.env',
    repoPath: '/repo/zenit-ops',
    exists: true,
    isExample: false,
    isGitIgnored: true,
    isTracked: false,
    keyCount: 4,
    ...overrides,
  };
}

function makeEnvVar(overrides: Partial<EnvVarEntry> = {}): EnvVarEntry {
  return {
    key: 'APP_PORT',
    status: 'present',
    maskedValue: '3***',
    isSecret: false,
    sources: ['dotenv'],
    definedIn: ['.env'],
    repoPath: '/repo/zenit-ops',
    ...overrides,
  };
}

function makeSecretFinding(overrides: Partial<EnvSecretFinding> = {}): EnvSecretFinding {
  return {
    file: 'config/app.ts',
    line: 42,
    rule: 'generic-secret',
    severity: 'high',
    snippet: 'API_SECRET = "***redacted***"',
    ...overrides,
  };
}

function makeEnvReport(overrides: Partial<EnvVaultReport> = {}): EnvVaultReport {
  return {
    workspaceId: 'ws-1',
    repoPath: '/repo/zenit-ops',
    files: [makeEnvFile()],
    variables: [makeEnvVar()],
    secretFindings: [],
    gitIgnoreSafe: true,
    missingCount: 0,
    emptyCount: 0,
    presentCount: 4,
    healthScore: 95,
    recommendations: [],
    claudeProtected: true,
    ...overrides,
  };
}

function makeSyncResult(overrides: Partial<EnvVaultSyncResult> = {}): EnvVaultSyncResult {
  return {
    targetFile: '.env',
    addedKeys: ['NEW_KEY', 'OTHER_KEY'],
    skippedKeys: ['APP_PORT'],
    gitIgnoreUpdated: true,
    message: 'Synchronisation erfolgreich',
    ...overrides,
  };
}

function makeDraft(overrides: Partial<EnvVarEditorDraft> = {}): EnvVarEditorDraft {
  return {
    ...createClosedEnvEditorDraft(),
    ...overrides,
  };
}

function normalizeText(value: string | null | undefined): string {
  return (value ?? '').replace(/\s+/g, ' ').trim();
}

function findButton(root: ParentNode, label: string): HTMLButtonElement | undefined {
  return Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    normalizeText(btn.textContent).includes(label),
  );
}

function findBadge(root: ParentNode, label: string): HTMLElement | undefined {
  return Array.from(root.querySelectorAll<HTMLElement>('z-badge')).find((badge) =>
    normalizeText(badge.textContent).includes(label),
  );
}

describe('ServicesEnvHygieneTabComponent', () => {
  let fixture: ComponentFixture<ServicesEnvHygieneTabComponent>;
  let component: ServicesEnvHygieneTabComponent;
  let root: HTMLElement;

  function applyInputs(overrides: EnvHygieneInputs = {}): void {
    const ref = fixture.componentRef;
    if (overrides.workspaceName !== undefined) {
      ref.setInput('workspaceName', overrides.workspaceName);
    }
    if (overrides.workspaceLayers !== undefined) {
      ref.setInput('workspaceLayers', overrides.workspaceLayers);
    }
    if (overrides.report !== undefined) {
      ref.setInput('report', overrides.report);
    }
    if (overrides.loading !== undefined) {
      ref.setInput('loading', overrides.loading);
    }
    if (overrides.error !== undefined) {
      ref.setInput('error', overrides.error);
    }
    if (overrides.syncingEnv !== undefined) {
      ref.setInput('syncingEnv', overrides.syncingEnv);
    }
    if (overrides.syncingEnvExample !== undefined) {
      ref.setInput('syncingEnvExample', overrides.syncingEnvExample);
    }
    if (overrides.lastEnvSync !== undefined) {
      ref.setInput('lastEnvSync', overrides.lastEnvSync);
    }
    if (overrides.envSearchQuery !== undefined) {
      ref.setInput('envSearchQuery', overrides.envSearchQuery);
    }
    if (overrides.envStatusFilter !== undefined) {
      ref.setInput('envStatusFilter', overrides.envStatusFilter);
    }
    if (overrides.selectedEnvLayerId !== undefined) {
      ref.setInput('selectedEnvLayerId', overrides.selectedEnvLayerId);
    }
    if (overrides.envFilterBySelectedLayer !== undefined) {
      ref.setInput('envFilterBySelectedLayer', overrides.envFilterBySelectedLayer);
    }
    if (overrides.deletingEnvVarKey !== undefined) {
      ref.setInput('deletingEnvVarKey', overrides.deletingEnvVarKey);
    }
    if (overrides.editorDraft !== undefined) {
      ref.setInput('editorDraft', overrides.editorDraft);
    }
    if (overrides.savingEnvVar !== undefined) {
      ref.setInput('savingEnvVar', overrides.savingEnvVar);
    }
    fixture.detectChanges();
  }

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [ServicesEnvHygieneTabComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(ServicesEnvHygieneTabComponent);
    component = fixture.componentInstance;
    root = fixture.nativeElement as HTMLElement;
    fixture.componentRef.setInput('workspaceName', 'Zenit Ops');
    fixture.componentRef.setInput('editorDraft', createClosedEnvEditorDraft());
  });

  afterEach(() => {
    fixture.destroy();
    vi.restoreAllMocks();
  });

  describe('loading, error, and initial states', () => {
    it('renders the security notice without skeleton or report panels before data loads', () => {
      fixture.detectChanges();

      const infoAlert = root.querySelector<HTMLElement>('z-alert.z-alert--info');
      expect(infoAlert).not.toBeNull();
      expect(normalizeText(infoAlert?.textContent)).toContain('Sicherheits- & Geheimnisschutz');
      expect(normalizeText(infoAlert?.textContent)).toContain('maskiert');
      expect(root.querySelector('z-skeleton')).toBeNull();
      expect(root.querySelector('z-panel')).toBeNull();
    });

    it('renders the loading skeleton while scanning without an existing report', () => {
      applyInputs({ loading: true, report: null });

      const statusRegion = root.querySelector<HTMLElement>('[role="status"][aria-busy="true"]');
      expect(statusRegion).not.toBeNull();
      expect(statusRegion?.getAttribute('aria-label')).toBe('.env-Scan läuft');
      expect(root.querySelectorAll('z-skeleton')).toHaveLength(3);
      expect(root.querySelector('.svc-env-summary')).toBeNull();
    });

    it('renders the error alert and emits reloadEnv when retrying', () => {
      const onReload = vi.fn<() => void>();
      component.reloadEnv.subscribe(onReload);

      applyInputs({ error: 'Scan-Timeout auf /repo/zenit-ops', loading: false, report: null });

      const errorAlert = root.querySelector<HTMLElement>('z-alert.z-alert--danger[role="alert"]');
      expect(errorAlert).not.toBeNull();
      expect(normalizeText(errorAlert?.textContent)).toContain('.env-Analyse fehlgeschlagen');
      expect(normalizeText(errorAlert?.textContent)).toContain('Scan-Timeout auf /repo/zenit-ops');

      const retryBtn = errorAlert ? findButton(errorAlert, 'Erneut scannen') : undefined;
      expect(retryBtn).toBeDefined();
      retryBtn?.click();
      expect(onReload).toHaveBeenCalledTimes(1);

      applyInputs({ loading: true });
      expect(retryBtn?.getAttribute('aria-busy')).toBe('true');
    });
  });

  describe('healthy report and empty states', () => {
    it('renders healthy summary, file chips, recommendations, and masked variables', () => {
      const files: EnvFileSummary[] = [
        makeEnvFile({ relPath: '.env.example', isExample: true, isGitIgnored: false, keyCount: 5 }),
        makeEnvFile({ relPath: '.env', isGitIgnored: true, isTracked: false, keyCount: 4 }),
        makeEnvFile({ relPath: '.env.local', isGitIgnored: false, isTracked: false, keyCount: 2 }),
        makeEnvFile({ relPath: '.env.prod', isGitIgnored: false, isTracked: true, keyCount: 3 }),
      ];
      const vars: EnvVarEntry[] = [
        makeEnvVar({
          key: 'API_SECRET',
          status: 'present',
          maskedValue: 'sk-***',
          isSecret: true,
          layerName: 'Backend API',
          defaultHint: 'Aus Secret-Vault beziehen',
          sources: ['dotenv', 'code'],
          definedIn: ['.env'],
        }),
        makeEnvVar({
          key: 'LOG_LEVEL',
          status: 'missing',
          maskedValue: '',
          isSecret: false,
          sources: ['example'],
          definedIn: ['.env.example'],
        }),
      ];

      applyInputs({
        report: makeEnvReport({
          files,
          variables: vars,
          secretFindings: [],
          gitIgnoreSafe: true,
          presentCount: 4,
          missingCount: 1,
          emptyCount: 2,
          healthScore: 92,
          recommendations: ['.env.prod aus Git-History entfernen'],
        }),
      });

      expect(findBadge(root, 'Hygiene Score: 92 / 100')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadge(root, '.gitignore schützt .env')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadge(root, '4 vorhanden')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadge(root, '1 fehlend')?.classList.contains('z-badge--danger')).toBe(true);
      expect(findBadge(root, '2 leer')?.classList.contains('z-badge--warning')).toBe(true);
      expect(normalizeText(root.textContent)).toContain('/repo/zenit-ops');

      const chips = Array.from(root.querySelectorAll<HTMLElement>('.svc-env-file-chip'));
      expect(chips).toHaveLength(4);
      expect(normalizeText(chips[0].textContent)).toContain('Vorlage');
      expect(normalizeText(chips[1].textContent)).toContain('Ignoriert');
      expect(normalizeText(chips[2].textContent)).toContain('Ungeschützt');
      expect(normalizeText(chips[3].textContent)).toContain('Git-getrackt!');
      expect(chips[3].classList.contains('svc-env-file-chip--danger')).toBe(true);

      const recommendations = Array.from(root.querySelectorAll<HTMLElement>('.svc-recommendations li'));
      expect(recommendations.map((li) => normalizeText(li.textContent))).toEqual([
        '.env.prod aus Git-History entfernen',
      ]);

      expect(findBadge(root, '0 Funde')?.classList.contains('z-badge--success')).toBe(true);
      const healthySecretAlert = root.querySelector<HTMLElement>('z-alert.z-alert--success[role="status"]');
      expect(healthySecretAlert).not.toBeNull();
      expect(normalizeText(healthySecretAlert?.textContent)).toContain(
        'Keine geleakten Secrets in getrackten Dateien gefunden',
      );
      expect(root.querySelector('.svc-leak-panel')).toBeNull();

      const rows = Array.from(root.querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(rows).toHaveLength(2);
      expect(normalizeText(rows[0].textContent)).toContain('API_SECRET');
      expect(normalizeText(rows[0].textContent)).toContain('Secret');
      expect(normalizeText(rows[0].textContent)).toContain('Backend API');
      expect(normalizeText(rows[0].textContent)).toContain('Aus Secret-Vault beziehen');
      expect(normalizeText(rows[0].textContent)).toContain('sk-***');
      expect(normalizeText(rows[0].textContent)).toContain('dotenv');
      expect(normalizeText(rows[0].textContent)).toContain('code');
      expect(normalizeText(rows[1].textContent)).toContain('LOG_LEVEL');
      expect(normalizeText(rows[1].textContent)).toContain('Fehlend');
      expect(rows[1].cells[2].textContent?.trim()).toBe('—');
    });

    it('renders warning and danger hygiene badges for degraded reports', () => {
      applyInputs({
        report: makeEnvReport({
          healthScore: 55,
          gitIgnoreSafe: false,
          missingCount: 0,
          emptyCount: 0,
        }),
      });

      expect(findBadge(root, 'Hygiene Score: 55 / 100')?.classList.contains('z-badge--warning')).toBe(true);
      expect(findBadge(root, '.env nicht sicher in .gitignore!')?.classList.contains('z-badge--danger')).toBe(true);
      expect(findBadge(root, 'fehlend')).toBeUndefined();
      expect(findBadge(root, 'leer')).toBeUndefined();

      applyInputs({
        report: makeEnvReport({
          healthScore: 30,
          gitIgnoreSafe: false,
        }),
      });

      expect(findBadge(root, 'Hygiene Score: 30 / 100')?.classList.contains('z-badge--danger')).toBe(true);
    });

    it('distinguishes empty workspace variables from zero filter matches in z-empty-state', () => {
      applyInputs({
        report: makeEnvReport({ variables: [] }),
      });

      const emptyWorkspace = root.querySelector<HTMLElement>('z-empty-state');
      expect(emptyWorkspace).not.toBeNull();
      expect(normalizeText(emptyWorkspace?.textContent)).toContain('Keine Umgebungsvariablen gefunden');
      expect(normalizeText(emptyWorkspace?.textContent)).toContain(
        'Im Workspace wurden noch keine .env-Keys oder Prozessvariablen erkannt.',
      );
      expect(root.querySelector('table')).toBeNull();

      applyInputs({
        report: makeEnvReport({ variables: [makeEnvVar({ key: 'APP_PORT' })] }),
        envSearchQuery: 'NON_EXISTENT',
      });

      const emptyFiltered = root.querySelector<HTMLElement>('z-empty-state');
      expect(emptyFiltered).not.toBeNull();
      expect(normalizeText(emptyFiltered?.textContent)).toContain(
        'Keine Einträge entsprechen dem aktuellen Such- oder Status-Filter.',
      );
    });
  });

  describe('secret-leak warning panel', () => {
    it('renders singular leak alert details with high severity danger badge', () => {
      applyInputs({
        report: makeEnvReport({
          secretFindings: [
            makeSecretFinding({
              file: 'src/auth.ts',
              line: 17,
              rule: 'jwt-private-key',
              severity: 'high',
              snippet: 'PRIVATE_KEY="***"',
            }),
          ],
        }),
      });

      expect(findBadge(root, '1 Fund')?.classList.contains('z-badge--danger')).toBe(true);
      expect(root.querySelector('z-alert.z-alert--success')).toBeNull();

      const leakPanel = root.querySelector<HTMLElement>('.svc-leak-panel[role="alert"]');
      expect(leakPanel).not.toBeNull();
      expect(normalizeText(leakPanel?.textContent)).toContain(
        'Achtung: 1 potenzielle Secret-Leaks in getrackten Dateien erkannt!',
      );

      const cards = Array.from(leakPanel?.querySelectorAll<HTMLElement>('.svc-leak-card') ?? []);
      expect(cards).toHaveLength(1);
      expect(findBadge(cards[0], 'Hoch')?.classList.contains('z-badge--danger')).toBe(true);
      expect(normalizeText(cards[0].textContent)).toContain('jwt-private-key');
      expect(normalizeText(cards[0].textContent)).toContain('src/auth.ts:17');
      expect(cards[0].querySelector('pre')?.textContent?.trim()).toBe('PRIVATE_KEY="***"');
    });

    it('renders plural leak count and warning badge for non-high severity findings', () => {
      applyInputs({
        report: makeEnvReport({
          secretFindings: [
            makeSecretFinding({ file: 'src/a.ts', line: 10, rule: 'token-high', severity: 'high' }),
            makeSecretFinding({ file: 'src/b.ts', line: 22, rule: 'token-med', severity: 'medium' }),
          ],
        }),
      });

      expect(findBadge(root, '2 Funde')?.classList.contains('z-badge--danger')).toBe(true);
      const cards = Array.from(root.querySelectorAll<HTMLElement>('.svc-leak-card'));
      expect(cards).toHaveLength(2);
      expect(findBadge(cards[0], 'Hoch')?.classList.contains('z-badge--danger')).toBe(true);
      expect(findBadge(cards[1], 'medium')?.classList.contains('z-badge--warning')).toBe(true);
    });
  });

  describe('sync-result success alert', () => {
    it('renders custom sync message, counts, target file, and gitignore update notice', () => {
      applyInputs({
        report: makeEnvReport(),
        lastEnvSync: makeSyncResult({
          targetFile: 'backend/.env',
          addedKeys: ['REDIS_URL', 'SENTRY_DSN'],
          skippedKeys: ['APP_PORT'],
          gitIgnoreUpdated: true,
          message: '2 fehlende Keys ergänzt',
        }),
      });

      const alerts = Array.from(
        root.querySelectorAll<HTMLElement>('z-alert.z-alert--success[role="status"][aria-live="polite"]'),
      );
      const syncAlert = alerts.find((el) => normalizeText(el.textContent).includes('backend/.env'));
      expect(syncAlert).toBeDefined();
      expect(normalizeText(syncAlert?.textContent)).toContain('2 fehlende Keys ergänzt');
      expect(normalizeText(syncAlert?.textContent)).toContain(
        'Zieldatei: backend/.env · 2 Keys ergänzt, 1 übersprungen · .gitignore automatisch abgesichert.',
      );
    });

    it('falls back to default sync title and omits gitignore note when unchanged', () => {
      applyInputs({
        report: makeEnvReport(),
        lastEnvSync: makeSyncResult({
          targetFile: '.env.example',
          addedKeys: [],
          skippedKeys: ['A', 'B'],
          gitIgnoreUpdated: false,
          message: '',
        }),
      });

      const syncAlert = Array.from(
        root.querySelectorAll<HTMLElement>('z-alert.z-alert--success[role="status"]'),
      ).find((el) => normalizeText(el.textContent).includes('.env.example'));
      expect(syncAlert).toBeDefined();
      expect(normalizeText(syncAlert?.textContent)).toContain('.env-Synchronisation abgeschlossen');
      expect(normalizeText(syncAlert?.textContent)).toContain('0 Keys ergänzt, 2 übersprungen.');
      expect(normalizeText(syncAlert?.textContent)).not.toContain('.gitignore automatisch abgesichert');
    });
  });

  describe('variable search, status, and layer filtering', () => {
    const vars: EnvVarEntry[] = [
      makeEnvVar({
        key: 'API_PORT',
        status: 'present',
        sources: ['dotenv'],
        definedIn: ['.env'],
        layerName: 'Backend API',
      }),
      makeEnvVar({
        key: 'WEB_ORIGIN',
        status: 'missing',
        sources: ['example'],
        definedIn: ['.env.example'],
        layerName: 'Web App',
      }),
      makeEnvVar({
        key: 'ROOT_FLAG',
        status: 'empty',
        sources: ['runtime'],
        definedIn: ['.env.local'],
      }),
    ];

    it('filters variables by search query and emits search changes', () => {
      const onSearch = vi.fn<(query: string) => void>();
      component.envSearchQueryChange.subscribe(onSearch);

      applyInputs({ report: makeEnvReport({ variables: vars }) });

      const searchInput = root.querySelector<HTMLInputElement>('#svc-env-search');
      expect(searchInput).not.toBeNull();
      if (searchInput) {
        searchInput.value = 'runtime';
        searchInput.dispatchEvent(new Event('input'));
      }
      expect(onSearch).toHaveBeenCalledWith('runtime');

      applyInputs({ envSearchQuery: 'example' });
      expect(component.filteredEnvVars().map((v) => v.key)).toEqual(['WEB_ORIGIN']);
      expect(findBadge(root, '1 / 3 Variablen')).toBeDefined();
      expect(root.querySelectorAll('tbody tr')).toHaveLength(1);

      applyInputs({ envSearchQuery: 'backend api' });
      expect(component.filteredEnvVars().map((v) => v.key)).toEqual(['API_PORT']);

      applyInputs({ envSearchQuery: '.env.local' });
      expect(component.filteredEnvVars().map((v) => v.key)).toEqual(['ROOT_FLAG']);
    });

    it('filters by status, ignores invalid status values, and manages reset button', () => {
      const onSearch = vi.fn<(query: string) => void>();
      const onStatus = vi.fn<(status: EnvStatusFilter) => void>();
      component.envSearchQueryChange.subscribe(onSearch);
      component.envStatusFilterChange.subscribe(onStatus);

      applyInputs({
        report: makeEnvReport({ variables: vars }),
        envSearchQuery: '   ',
        envStatusFilter: 'all',
      });

      expect(findButton(root, 'Filter zurücksetzen')).toBeUndefined();

      const statusSelect = root.querySelector<HTMLSelectElement>(
        'select[aria-label="Variablen nach Status filtern"]',
      );
      expect(statusSelect).not.toBeNull();
      if (statusSelect) {
        statusSelect.value = 'missing';
        statusSelect.dispatchEvent(new Event('change'));
      }
      expect(onStatus).toHaveBeenCalledWith('missing');

      onStatus.mockClear();
      component.onStatusFilterChange('invalid-status');
      expect(onStatus).not.toHaveBeenCalled();

      applyInputs({ envSearchQuery: 'api', envStatusFilter: 'present' });
      expect(component.filteredEnvVars().map((v) => v.key)).toEqual(['API_PORT']);

      const resetBtn = findButton(root, 'Filter zurücksetzen');
      expect(resetBtn).toBeDefined();
      resetBtn?.click();
      expect(onSearch).toHaveBeenCalledWith('');
      expect(onStatus).toHaveBeenCalledWith('all');
    });

    it('renders multi-repo layer controls, resolves target labels, and filters by layer', () => {
      const onLayerChange = vi.fn<(layerId: string) => void>();
      const onLayerFilterToggle = vi.fn<(enabled: boolean) => void>();
      component.selectedEnvLayerIdChange.subscribe(onLayerChange);
      component.envFilterBySelectedLayerChange.subscribe(onLayerFilterToggle);

      applyInputs({ report: makeEnvReport({ variables: vars }), workspaceLayers: [] });
      expect(root.querySelector('.svc-layer-bar')).toBeNull();
      expect(component.selectedEnvLayerLabel()).toBe('Workspace-Root (Zenit Ops)');

      applyInputs({ workspaceName: '' });
      expect(component.selectedEnvLayerLabel()).toBe('Workspace-Root (.)');

      const layers: LayerConfig[] = [
        makeLayer({ id: 'backend', name: 'Backend API', role: 'backend' }),
        makeLayer({ id: 'web', name: 'Web App', role: '' }),
      ];
      applyInputs({
        workspaceName: 'Zenit Ops',
        workspaceLayers: layers,
        selectedEnvLayerId: '',
        envFilterBySelectedLayer: true,
      });

      expect(root.querySelector('.svc-layer-bar')).not.toBeNull();
      expect(findBadge(root, 'Aktives Ziel: Workspace-Root (Zenit Ops)')).toBeDefined();
      expect(component.filteredEnvVars().map((v) => v.key)).toEqual(['ROOT_FLAG']);

      const layerSelect = root.querySelector<HTMLSelectElement>('#svc-env-layer');
      expect(layerSelect).not.toBeNull();
      if (layerSelect) {
        layerSelect.value = 'backend';
        layerSelect.dispatchEvent(new Event('change'));
      }
      expect(onLayerChange).toHaveBeenCalledWith('backend');

      const checkbox = root.querySelector<HTMLInputElement>('z-checkbox input[type="checkbox"]');
      expect(checkbox).not.toBeNull();
      if (checkbox) {
        checkbox.checked = false;
        checkbox.dispatchEvent(new Event('change'));
      }
      expect(onLayerFilterToggle).toHaveBeenCalledWith(false);

      applyInputs({ selectedEnvLayerId: 'backend' });
      expect(component.selectedEnvLayerLabel()).toBe('Backend API (backend)');
      expect(component.filteredEnvVars().map((v) => v.key)).toEqual(['API_PORT']);

      applyInputs({ selectedEnvLayerId: 'web' });
      expect(component.selectedEnvLayerLabel()).toBe('Web App');
      expect(component.filteredEnvVars().map((v) => v.key)).toEqual(['WEB_ORIGIN']);

      applyInputs({ selectedEnvLayerId: 'unknown-layer' });
      expect(component.selectedEnvLayerLabel()).toBe('unknown-layer');
    });
  });

  describe('action outputs and inline variable editor', () => {
    it('emits header sync/reload/editor actions and enforces mutual sync busy states', () => {
      const onReload = vi.fn<() => void>();
      const onSyncExample = vi.fn<() => void>();
      const onSyncMissing = vi.fn<() => void>();
      const onOpenNew = vi.fn<() => void>();
      component.reloadEnv.subscribe(onReload);
      component.syncToExample.subscribe(onSyncExample);
      component.syncMissingKeys.subscribe(onSyncMissing);
      component.openNewEditor.subscribe(onOpenNew);

      applyInputs({ report: makeEnvReport() });

      const reloadBtn = findButton(root, 'Neu scannen');
      const exampleBtn = findButton(root, '.env.example aktualisieren');
      const syncBtn = findButton(root, 'Fehlende Keys in .env ergänzen');
      const openNewBtn = findButton(root, 'Variable lokal setzen');

      reloadBtn?.click();
      exampleBtn?.click();
      syncBtn?.click();
      openNewBtn?.click();

      expect(onReload).toHaveBeenCalledTimes(1);
      expect(onSyncExample).toHaveBeenCalledTimes(1);
      expect(onSyncMissing).toHaveBeenCalledTimes(1);
      expect(onOpenNew).toHaveBeenCalledTimes(1);

      applyInputs({ syncingEnv: true, syncingEnvExample: false });
      expect(syncBtn?.getAttribute('aria-busy')).toBe('true');
      expect(exampleBtn?.disabled).toBe(true);

      applyInputs({ syncingEnv: false, syncingEnvExample: true });
      expect(exampleBtn?.getAttribute('aria-busy')).toBe('true');
      expect(syncBtn?.disabled).toBe(true);
    });

    it('emits row edit/delete outputs and disables non-deletable or deleting rows', () => {
      const onOpenEntry = vi.fn<(entry: EnvVarEntry) => void>();
      const onDelete = vi.fn<(entry: EnvVarEntry) => void>();
      component.openEntryEditor.subscribe(onOpenEntry);
      component.deleteVar.subscribe(onDelete);

      const presentVar = makeEnvVar({ key: 'APP_PORT', status: 'present', definedIn: ['.env'] });
      const missingVar = makeEnvVar({
        key: 'MISSING_KEY',
        status: 'missing',
        definedIn: ['.env.example'],
      });
      const processVar = makeEnvVar({
        key: 'RUNTIME_ONLY',
        status: 'process_only',
        definedIn: ['process'],
      });
      const deletingVar = makeEnvVar({ key: 'EMPTY_KEY', status: 'empty', definedIn: ['.env'] });

      applyInputs({
        report: makeEnvReport({ variables: [presentVar, missingVar, processVar, deletingVar] }),
        deletingEnvVarKey: envVarRowKey(deletingVar),
      });

      const rows = Array.from(root.querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(rows).toHaveLength(4);

      const row0Edit = findButton(rows[0], 'Lokal setzen');
      const row0Delete = findButton(rows[0], 'Variable löschen');
      expect(row0Delete?.disabled).toBe(false);
      row0Edit?.click();
      row0Delete?.click();

      expect(onOpenEntry).toHaveBeenCalledWith(presentVar);
      expect(onDelete).toHaveBeenCalledWith(presentVar);

      expect(findButton(rows[1], 'Variable löschen')?.disabled).toBe(true);
      expect(findButton(rows[2], 'Variable löschen')?.disabled).toBe(true);

      const row3Delete = findButton(rows[3], 'Variable löschen');
      expect(row3Delete?.disabled).toBe(true);
      expect(row3Delete?.getAttribute('aria-busy')).toBe('true');
    });

    it('renders the inline editor, detects secret keys, emits draft patches, and handles save/cancel', () => {
      const onDraftChange = vi.fn<(draft: EnvVarEditorDraft) => void>();
      const onSave = vi.fn<() => void>();
      const onCancel = vi.fn<() => void>();
      component.editorDraftChange.subscribe(onDraftChange);
      component.saveEditor.subscribe(onSave);
      component.cancelEditor.subscribe(onCancel);

      const layers = [makeLayer({ id: 'backend', name: 'Backend API', role: 'backend' })];
      const closedDraft = makeDraft({ open: false });
      applyInputs({
        report: makeEnvReport(),
        workspaceLayers: layers,
        editorDraft: closedDraft,
      });
      expect(root.querySelector('.svc-env-editor')).toBeNull();

      const customDraft = makeDraft({
        open: true,
        isCustomKey: true,
        key: 'PUBLIC_URL',
        value: 'https://example.test',
        targetFile: '.env',
        layerId: '',
        forceSecret: false,
      });
      applyInputs({ editorDraft: customDraft });

      const editor = root.querySelector<HTMLElement>('.svc-env-editor');
      expect(editor).not.toBeNull();
      expect(normalizeText(editor?.textContent)).toContain('Neue Umgebungsvariable lokal setzen');
      expect(component.isEditKeySecret()).toBe(false);
      expect(editor ? findBadge(editor, 'Secret (maskierte Eingabe)') : undefined).toBeUndefined();

      const keyInput = root.querySelector<HTMLInputElement>('#svc-env-key');
      const valueInput = root.querySelector<HTMLInputElement>('#svc-env-value');
      const targetInput = root.querySelector<HTMLInputElement>('#svc-env-target');
      const layerSelect = root.querySelector<HTMLSelectElement>('#svc-env-edit-layer');

      expect(keyInput?.readOnly).toBe(false);
      expect(valueInput?.type).toBe('text');

      if (keyInput) {
        keyInput.value = 'API_TOKEN';
        keyInput.dispatchEvent(new Event('input'));
      }
      if (valueInput) {
        valueInput.value = 'next-val';
        valueInput.dispatchEvent(new Event('input'));
      }
      if (targetInput) {
        targetInput.value = '.env.local';
        targetInput.dispatchEvent(new Event('input'));
      }
      if (layerSelect) {
        layerSelect.value = 'backend';
        layerSelect.dispatchEvent(new Event('change'));
      }

      expect(onDraftChange).toHaveBeenNthCalledWith(1, { ...customDraft, key: 'API_TOKEN' });
      expect(onDraftChange).toHaveBeenNthCalledWith(2, {
        ...customDraft,
        key: 'API_TOKEN',
        value: 'next-val',
      });
      expect(onDraftChange).toHaveBeenNthCalledWith(3, {
        ...customDraft,
        key: 'API_TOKEN',
        value: 'next-val',
        targetFile: '.env.local',
      });
      expect(onDraftChange).toHaveBeenNthCalledWith(4, {
        ...customDraft,
        key: 'API_TOKEN',
        value: 'next-val',
        targetFile: '.env.local',
        layerId: 'backend',
      });
      expect(customDraft.key).toBe('PUBLIC_URL');

      const saveBtn = editor ? findButton(editor, 'Lokal speichern') : undefined;
      expect(saveBtn?.disabled).toBe(false);
      saveBtn?.click();
      valueInput?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
      expect(onSave).toHaveBeenCalledTimes(2);

      const cancelButtons = Array.from(editor?.querySelectorAll<HTMLButtonElement>('button') ?? []).filter(
        (btn) => normalizeText(btn.textContent).includes('Abbrechen'),
      );
      expect(cancelButtons).toHaveLength(2);
      cancelButtons[0].click();
      cancelButtons[1].click();
      expect(onCancel).toHaveBeenCalledTimes(2);

      applyInputs({
        editorDraft: makeDraft({
          open: true,
          isCustomKey: false,
          key: 'CUSTOM_FLAG',
          forceSecret: true,
        }),
      });
      expect(normalizeText(editor?.textContent)).toContain('Wert lokal setzen für CUSTOM_FLAG');
      expect(keyInput?.readOnly).toBe(true);
      expect(component.isEditKeySecret()).toBe(true);
      expect(valueInput?.type).toBe('password');
      expect(editor ? findBadge(editor, 'Secret (maskierte Eingabe)') : undefined).toBeDefined();

      applyInputs({
        editorDraft: makeDraft({
          open: true,
          isCustomKey: true,
          key: '   ',
        }),
      });
      expect(saveBtn?.disabled).toBe(true);

      applyInputs({
        editorDraft: makeDraft({
          open: true,
          isCustomKey: true,
          key: 'API_SECRET',
        }),
        savingEnvVar: true,
      });
      expect(component.isEditKeySecret()).toBe(true);
      expect(saveBtn?.disabled).toBe(true);
      expect(saveBtn?.getAttribute('aria-busy')).toBe('true');
      expect(cancelButtons[1].disabled).toBe(true);
    });
  });
});
