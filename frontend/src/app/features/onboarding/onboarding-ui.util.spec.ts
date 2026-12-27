import { describe, expect, it } from 'vitest';
import { DirEntry, ProviderStatus } from '../../core/models';
import {
  DraftSolutionRepo,
  buildHubSpokeRolePrompt,
  buildInitialProvisionSteps,
  buildSolutionLayers,
  computeAutoTargetClients,
  computeCommonParent,
  defaultHookForRole,
  defaultWatchPatternsForRole,
  entriesToDraftRepos,
  extractWizardErrorMessage,
  filterScannedRepos,
  formatAutoTargetClientLabels,
  guessRepoRole,
  guessSolutionName,
  isPathSelected,
  makeUniqueLayerId,
  provisionStatusBadge,
  provisionStatusLabel,
  resolvePreferredProvider,
  resolveStartLayerId,
  updateProvisionStepState,
} from './onboarding-ui.util';

function makeDir(overrides: Partial<DirEntry> = {}): DirEntry {
  return {
    name: 'acme-api',
    path: '/srv/acme/acme-api',
    isGitRepo: true,
    hasHarness: false,
    hasClaudeDir: false,
    techStack: ['Go'],
    registered: false,
    ...overrides,
  };
}

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'antigravity',
    name: 'Antigravity',
    binary: 'agy',
    found: true,
    flags: [],
    ...overrides,
  };
}

function makeRepo(overrides: Partial<DraftSolutionRepo> = {}): DraftSolutionRepo {
  return {
    id: 'backend',
    name: 'acme-backend',
    path: '/srv/acme/acme-backend',
    role: 'backend',
    provider: 'antigravity',
    postHook: 'go test ./...',
    hasClaudeDir: false,
    techStack: ['Go'],
    ...overrides,
  };
}

describe('onboarding-ui.util', () => {
  describe('resolvePreferredProvider', () => {
    it('prefers antigravity when available', () => {
      const providers = [
        makeProvider({ id: 'claude', name: 'Claude', binary: 'claude', found: true }),
        makeProvider({ id: 'antigravity', found: true }),
      ];
      expect(resolvePreferredProvider(providers, 'codex')).toBe('antigravity');
    });

    it('falls back to first available provider, then activeProvider, then antigravity', () => {
      const noAgy = [
        makeProvider({ id: 'antigravity', found: false }),
        makeProvider({ id: 'codex', name: 'Codex', binary: 'codex', found: true }),
      ];
      expect(resolvePreferredProvider(noAgy, 'claude')).toBe('codex');
      expect(resolvePreferredProvider([], 'claude')).toBe('claude');
      expect(resolvePreferredProvider([], undefined)).toBe('antigravity');
    });
  });

  describe('filterScannedRepos & isPathSelected', () => {
    it('filters by name, path, suggestedRole, and techStack case-insensitively', () => {
      const repos = [
        makeDir({ name: 'core-api', path: '/work/core-api', suggestedRole: 'backend', techStack: ['Go'] }),
        makeDir({ name: 'web-app', path: '/work/web-app', suggestedRole: 'frontend', techStack: ['Angular'] }),
      ];
      expect(filterScannedRepos(repos, '')).toHaveLength(2);
      expect(filterScannedRepos(repos, 'ANGULAR').map((r) => r.name)).toEqual(['web-app']);
      expect(filterScannedRepos(repos, 'backend').map((r) => r.name)).toEqual(['core-api']);
      expect(filterScannedRepos(repos, '/work/web')).toHaveLength(1);
      expect(filterScannedRepos(repos, 'rust')).toHaveLength(0);
    });

    it('checks path selection differently for solution and single mode', () => {
      const cart = [makeRepo({ path: '/srv/a' })];
      expect(isPathSelected('/srv/a', 'solution', cart, '/srv/b')).toBe(true);
      expect(isPathSelected('/srv/b', 'solution', cart, '/srv/b')).toBe(false);
      expect(isPathSelected('/srv/b', 'single', cart, '/srv/b')).toBe(true);
      expect(isPathSelected('/srv/a', 'single', cart, '/srv/b')).toBe(false);
    });
  });

  describe('guessRepoRole & naming helpers', () => {
    it('respects valid suggestedRole before heuristics', () => {
      expect(guessRepoRole(makeDir({ name: 'weird', suggestedRole: 'worker', techStack: ['Go'] }))).toBe(
        'worker',
      );
    });

    it('infers roles from repo names and tech stack', () => {
      expect(guessRepoRole(makeDir({ name: 'zenit-ui', techStack: [] }))).toBe('ui-lib');
      expect(guessRepoRole(makeDir({ name: 'node-agent', techStack: [] }))).toBe('daemon');
      expect(guessRepoRole(makeDir({ name: 'billing-worker', techStack: [] }))).toBe('worker');
      expect(guessRepoRole(makeDir({ name: 'admin-panel', techStack: ['Angular'] }))).toBe('frontend');
      expect(guessRepoRole(makeDir({ name: 'core-service', techStack: ['Rust'] }))).toBe('backend');
      expect(guessRepoRole(makeDir({ name: 'docs-repo', techStack: [] }))).toBe('service');
    });

    it('creates unique layer IDs with daemon shortcut', () => {
      expect(makeUniqueLayerId('zenit-daemon', 'daemon', new Set())).toBe('daemon');
      expect(makeUniqueLayerId('My API!', 'backend', new Set(['my-api']))).toBe('my-api-2');
      expect(makeUniqueLayerId('---', 'worker', new Set())).toBe('worker');
    });

    it('strips trailing role suffixes for solution names', () => {
      expect(guessSolutionName('zenit-backend')).toBe('zenit');
      expect(guessSolutionName('portal-ui')).toBe('portal');
      expect(guessSolutionName('platform')).toBe('platform');
    });
  });

  describe('defaultHookForRole & defaultWatchPatternsForRole', () => {
    it('selects expected test/build hooks', () => {
      expect(defaultHookForRole('ui-lib', ['Angular'])).toBe('npm run build:lib');
      expect(defaultHookForRole('frontend', ['Angular'])).toBe('npm run build');
      expect(defaultHookForRole('backend', ['Go'])).toBe('go test ./...');
      expect(defaultHookForRole('worker', ['Rust'])).toBe('cargo test');
      expect(defaultHookForRole('service', ['Python'])).toBe('pytest');
      expect(defaultHookForRole('service', ['Node.js'])).toBe('npm test');
      expect(defaultHookForRole('daemon', [])).toBe('go test ./...');
      expect(defaultHookForRole('service', [])).toBe('');
    });

    it('returns watch patterns per role', () => {
      expect(defaultWatchPatternsForRole('backend')).toContain('internal/server/');
      expect(defaultWatchPatternsForRole('frontend')).toEqual(['src/app/core/', 'CONTRACTS.md']);
      expect(defaultWatchPatternsForRole('daemon')).toContain('proto/');
      expect(defaultWatchPatternsForRole('ui-lib')).toContain('public-api');
      expect(defaultWatchPatternsForRole('worker')).toEqual(['CONTRACTS.md']);
    });
  });

  describe('computeCommonParent & entriesToDraftRepos', () => {
    it('finds deepest common parent for POSIX paths and ignores root-only matches', () => {
      expect(computeCommonParent(['/srv/zenit/api', '/srv/zenit/web'])).toBe('/srv/zenit');
      expect(computeCommonParent(['/srv/zenit/api/', '/srv/zenit/sub/web'])).toBe('/srv/zenit');
      expect(computeCommonParent(['/alpha', '/beta'])).toBe('');
      expect(computeCommonParent(['/srv/zenit/api'])).toBe('');
    });

    it('converts entries into unique DraftSolutionRepo records', () => {
      const drafts = entriesToDraftRepos(
        [
          makeDir({ name: 'acme-api', path: '/srv/acme/api', hasClaudeDir: true }),
          makeDir({ name: 'acme-api', path: '/srv/acme/api-copy', techStack: ['Rust'] }),
        ],
        'claude',
      );
      expect(drafts.map((d) => d.id)).toEqual(['acme-api', 'acme-api-2']);
      expect(drafts[0].hasClaudeDir).toBe(true);
      expect(drafts[1].postHook).toBe('cargo test');
      expect(drafts[0].provider).toBe('claude');
    });
  });

  describe('buildHubSpokeRolePrompt & buildSolutionLayers', () => {
    it('mentions ui-lib exception only when allowed and present', () => {
      expect(buildHubSpokeRolePrompt('frontend', true, ['zenit-ui'])).toContain('zenit-ui');
      expect(buildHubSpokeRolePrompt('frontend', false, ['zenit-ui'])).not.toContain('zenit-ui');
    });

    it('wires Steuerer-Hub topology with read-only orchestrator and spoke isolation', () => {
      const repos = [
        makeRepo({ id: 'api', name: 'API', path: '/srv/app/api', role: 'backend' }),
        makeRepo({ id: 'web', name: 'Web', path: '/srv/app/web', role: 'frontend', techStack: ['Angular'] }),
        makeRepo({ id: 'ui', name: 'UI', path: '/srv/app/ui', role: 'ui-lib', techStack: ['Angular'] }),
      ];
      const layers = buildSolutionLayers({
        repos,
        topology: 'steuerer-hub',
        selectedProvider: 'antigravity',
        allowFrontendToUILib: true,
        triggerOnlyOnAPI: false,
        useWorktrees: true,
      });

      expect(layers).toHaveLength(4);
      expect(layers[0].id).toBe('steuerer');
      expect(layers[0].access).toBe('read-only');
      expect(layers[0].path).toBe('/srv/app');
      expect(layers[0].triggers).toEqual(['api', 'web', 'ui']);
      expect(layers[1].canRequest).toEqual(['steuerer']);
      expect(layers[2].canRequest).toEqual(['ui', 'steuerer']);
      expect(layers[3].requireApproval).toBe(true);
      expect(layers[3].contractFile).toBe('README.md');
    });

    it('wires direct pipeline topology from backend to downstream repos', () => {
      const repos = [
        makeRepo({ id: 'api', name: 'API', path: '/srv/app/api', role: 'backend' }),
        makeRepo({ id: 'web', name: 'Web', path: '/srv/app/web', role: 'frontend', provider: 'codex', postHook: '' }),
        makeRepo({ id: 'daemon', name: 'Daemon', path: '/srv/app/daemon', role: 'daemon', provider: 'codex' }),
      ];
      const layers = buildSolutionLayers({
        repos,
        topology: 'direct',
        selectedProvider: 'antigravity',
        allowFrontendToUILib: false,
        triggerOnlyOnAPI: true,
        useWorktrees: false,
      });

      expect(layers.map((l) => l.id)).toEqual(['api', 'web', 'daemon']);
      expect(layers[0].triggers).toEqual(['web', 'daemon']);
      expect(layers[0].triggerOnlyOnContractChange).toBe(true);
      expect(layers[1].model).toBe('');
      expect(layers[1].postHook).toBe('npm run build');
      expect(layers[2].canRequest).toEqual(['api']);
    });
  });

  describe('auto target clients, provisioning steps, and helpers', () => {
    it('detects and labels installed AI clients without duplicates', () => {
      const providers = [
        makeProvider({ id: 'antigravity', found: true }),
        makeProvider({ id: 'gemini-cli', name: 'Gemini CLI', binary: 'gemini', found: true }),
        makeProvider({ id: 'codex', name: 'Codex', binary: 'codex', found: false }),
      ];
      expect(computeAutoTargetClients(providers)).toEqual([
        'agents',
        'cursor',
        'antigravity',
        'gemini_cli',
      ]);
      expect(formatAutoTargetClientLabels(providers)).toBe(
        '.agent/, Cursor, Antigravity, Gemini CLI',
      );
    });

    it('builds and updates provisioning steps', () => {
      const steps = buildInitialProvisionSteps({
        autoOptimizeRepos: true,
        autoProvisionAIEnv: false,
        existingWorkspaceId: '',
        targetClientLabels: '.agent/, Cursor',
        action: 'pipeline',
      });
      expect(steps.map((s) => `${s.id}:${s.status}`)).toEqual([
        'workspace:running',
        'graph:pending',
        'mcp:skipped',
        'launch:pending',
      ]);
      const updated = updateProvisionStepState(steps, 'workspace', 'done', '3 Ebenen');
      expect(updated[0].detail).toBe('3 Ebenen');
      expect(updateProvisionStepState(updated, 'workspace', 'done')[0].detail).toBe('3 Ebenen');
      expect(provisionStatusBadge('done')).toBe('success');
      expect(provisionStatusBadge('running')).toBe('info');
      expect(provisionStatusBadge('skipped')).toBe('neutral');
      expect(provisionStatusLabel('pending')).toBe('Wartet');
    });

    it('resolves start layer and extracts API error messages', () => {
      const hubLayers = buildSolutionLayers({
        repos: [
          makeRepo({ id: 'api', role: 'backend' }),
          makeRepo({ id: 'web', role: 'frontend' }),
        ],
        topology: 'steuerer-hub',
        selectedProvider: 'antigravity',
        allowFrontendToUILib: true,
        triggerOnlyOnAPI: false,
        useWorktrees: true,
      });
      expect(resolveStartLayerId(hubLayers)).toBe('steuerer');
      expect(resolveStartLayerId([])).toBe('');
      expect(extractWizardErrorMessage({ error: { error: 'Kaputt' } })).toBe('Kaputt');
      expect(extractWizardErrorMessage(new Error('nope'))).toBe('Einrichtung fehlgeschlagen.');
    });
  });
});
