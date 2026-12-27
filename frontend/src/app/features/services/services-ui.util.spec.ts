import { describe, expect, it } from 'vitest';
import type { DeepServiceRuntime } from '../../core/devops-deep-api.service';
import type {
  DockerContainerInfo,
  EnvVarEntry,
  LayerConfig,
  ServiceLogLine,
  ServiceRuntime,
} from '../../core/models';
import {
  buildAiDebugFocus,
  buildClearLogsMarker,
  canDeleteEnvVar,
  categoryLabel,
  clampPercent,
  containerStateBadge,
  containerStateLabel,
  createClosedEnvEditorDraft,
  createInitialCustomServiceDraft,
  envStatusBadge,
  envStatusLabel,
  envVarRowKey,
  extractDockerActionResult,
  filterEnvVars,
  filterServiceLogs,
  filterVisibleServiceLogs,
  formatInspectJson,
  formatLogsForCopy,
  formatNumberDe,
  formatTimeDe,
  hygieneScoreBadge,
  isContainerRunning,
  isDockerDetailTab,
  isEnvStatusFilter,
  isRestartPolicy,
  isSecretEnvKey,
  isServiceActive,
  isServicesHubTab,
  logLevelBadge,
  logLevelLabel,
  logStreamBadge,
  parseCsv,
  pickEnvFileForEntry,
  portBadgeStatus,
  portStatusLabel,
  resolveLayerIdForEntry,
  serviceDependsOn,
  serviceMaxRestarts,
  serviceRestartCount,
  serviceRestartPolicy,
  serviceStatusBadge,
  serviceStatusLabel,
  tokenizeCommand,
} from './services-ui.util';

function makeService(overrides: Partial<DeepServiceRuntime> = {}): ServiceRuntime {
  const base: DeepServiceRuntime = {
    spec: {
      id: 'api',
      workspaceId: 'ws-1',
      name: 'API Server',
      category: 'backend',
      command: 'go run ./cmd/server',
      workingDir: '/repo',
      autoDiscovered: true,
      port: 3334,
      restartPolicy: 'on-failure',
      maxRestarts: 3,
      dependsOn: ['db'],
    },
    status: 'running',
    healthOk: false,
    portInUse: true,
    portConflict: false,
    errorCount: 0,
    warnCount: 0,
    logCount: 5,
    restartCount: 1,
    ...overrides,
  };
  return base as ServiceRuntime;
}

function makeEnvVar(overrides: Partial<EnvVarEntry> = {}): EnvVarEntry {
  return {
    key: 'APP_PORT',
    status: 'present',
    isSecret: false,
    sources: ['dotenv'],
    definedIn: ['.env'],
    repoPath: '/repo',
    ...overrides,
  };
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend API',
    path: 'apps/backend',
    role: 'backend',
    ...overrides,
  } as LayerConfig;
}

describe('services-ui.util', () => {
  describe('type guards and default draft builders', () => {
    it('creates default custom service and closed env editor drafts', () => {
      expect(createInitialCustomServiceDraft()).toEqual({
        name: '',
        category: 'custom',
        command: '',
        port: '',
        healthUrl: '',
        workingDir: '',
        restartPolicy: 'never',
        maxRestarts: '3',
        dependsOn: '',
      });
      expect(createClosedEnvEditorDraft()).toEqual({
        open: false,
        isCustomKey: false,
        key: '',
        value: '',
        targetFile: '',
        layerId: '',
        forceSecret: false,
      });
    });

    it('validates tab, restart policy, and env filter guards', () => {
      expect(isServicesHubTab('services')).toBe(true);
      expect(isServicesHubTab('docker')).toBe(true);
      expect(isServicesHubTab('env')).toBe(true);
      expect(isServicesHubTab('other')).toBe(false);

      expect(isDockerDetailTab('logs')).toBe(true);
      expect(isDockerDetailTab('inspect')).toBe(true);
      expect(isDockerDetailTab('stats')).toBe(true);
      expect(isDockerDetailTab('exec')).toBe(true);
      expect(isDockerDetailTab('shell')).toBe(false);

      expect(isRestartPolicy('never')).toBe(true);
      expect(isRestartPolicy('on-failure')).toBe(true);
      expect(isRestartPolicy('always')).toBe(true);
      expect(isRestartPolicy('unless-stopped')).toBe(false);

      expect(isEnvStatusFilter('all')).toBe(true);
      expect(isEnvStatusFilter('process_only')).toBe(true);
      expect(isEnvStatusFilter('unknown')).toBe(false);
    });
  });

  describe('parsing and secret detection helpers', () => {
    it('parses comma-separated lists and trims empty entries', () => {
      expect(parseCsv(' db, redis , , worker ')).toEqual(['db', 'redis', 'worker']);
      expect(parseCsv('   ')).toEqual([]);
    });

    it('tokenizes commands with single and double quotes', () => {
      expect(tokenizeCommand('sh -c "echo hello world" \'foo bar\'')).toEqual([
        'sh',
        '-c',
        'echo hello world',
        'foo bar',
      ]);
      expect(tokenizeCommand('   ')).toEqual([]);
    });

    it('detects secret environment keys and honors forceSecret', () => {
      expect(isSecretEnvKey('DATABASE_PASSWORD')).toBe(true);
      expect(isSecretEnvKey('STRIPE_API_KEY')).toBe(true);
      expect(isSecretEnvKey('JWT_SIGNING_VALUE')).toBe(true);
      expect(isSecretEnvKey('APP_PORT')).toBe(false);
      expect(isSecretEnvKey('PUBLIC_LABEL', true)).toBe(true);
    });
  });

  describe('service and port helpers', () => {
    it('classifies active services and maps status badges and labels', () => {
      expect(isServiceActive(makeService({ status: 'running' }))).toBe(true);
      expect(isServiceActive(makeService({ status: 'healthy' }))).toBe(true);
      expect(isServiceActive(makeService({ status: 'starting' }))).toBe(true);
      expect(isServiceActive(makeService({ status: 'stopped' }))).toBe(false);
      expect(isServiceActive(makeService({ status: 'crashed' }))).toBe(false);

      expect(serviceStatusBadge('healthy')).toBe('success');
      expect(serviceStatusBadge('running')).toBe('info');
      expect(serviceStatusBadge('starting')).toBe('info');
      expect(serviceStatusBadge('crashed')).toBe('danger');
      expect(serviceStatusBadge('stopped')).toBe('neutral');

      expect(serviceStatusLabel('healthy')).toBe('Gesund');
      expect(serviceStatusLabel('running')).toBe('Läuft');
      expect(serviceStatusLabel('starting')).toBe('Startet…');
      expect(serviceStatusLabel('crashed')).toBe('Abgestürzt');
      expect(serviceStatusLabel('stopped')).toBe('Gestoppt');
      expect(serviceStatusLabel('')).toBe('Unbekannt');
      expect(serviceStatusLabel('custom-state')).toBe('custom-state');
    });

    it('maps service categories and reads deep supervision fields', () => {
      expect(categoryLabel('frontend')).toBe('Frontend');
      expect(categoryLabel('backend')).toBe('Backend');
      expect(categoryLabel('database')).toBe('Datenbank');
      expect(categoryLabel('worker')).toBe('Worker');
      expect(categoryLabel('custom')).toBe('Benutzerdefiniert');
      expect(categoryLabel('')).toBe('Service');
      expect(categoryLabel('gateway')).toBe('gateway');

      const svc = makeService();
      expect(serviceRestartCount(svc)).toBe(1);
      expect(serviceRestartPolicy(svc)).toBe('on-failure');
      expect(serviceMaxRestarts(svc)).toBe(3);
      expect(serviceDependsOn(svc)).toEqual(['db']);
    });

    it('maps port status badges and labels', () => {
      expect(portBadgeStatus({ port: 3000, inUse: false, managed: false })).toBe('neutral');
      expect(portBadgeStatus({ port: 3000, inUse: true, managed: true })).toBe('success');
      expect(portBadgeStatus({ port: 3000, inUse: true, managed: false })).toBe('warning');

      expect(portStatusLabel({ port: 3000, inUse: false, managed: false })).toBe('Frei');
      expect(portStatusLabel({ port: 3000, inUse: true, managed: true })).toBe('Belegt');
      expect(portStatusLabel({ port: 3000, inUse: true, managed: false })).toBe('Extern belegt');
    });
  });

  describe('log helpers', () => {
    const sampleLogs: ServiceLogLine[] = [
      { timestamp: '2026-12-27T10:00:00.000Z', stream: 'stdout', level: 'info', text: 'booting' },
      { timestamp: '2026-12-27T10:00:01.000Z', stream: 'stdout', level: 'warn', text: 'slow query' },
      { timestamp: '2026-12-27T10:00:01.000Z', stream: 'stderr', level: 'error', text: 'boom panic' },
      { timestamp: '2026-12-27T10:00:02.000Z', stream: 'system', level: 'info', text: 'restarting' },
    ];

    it('maps stream and level badges and labels', () => {
      expect(logStreamBadge('stderr')).toBe('danger');
      expect(logStreamBadge('system')).toBe('info');
      expect(logStreamBadge('stdout')).toBe('neutral');

      expect(logLevelBadge('error')).toBe('danger');
      expect(logLevelBadge('warn')).toBe('warning');
      expect(logLevelBadge('info')).toBe('neutral');

      expect(logLevelLabel('error')).toBe('ERROR');
      expect(logLevelLabel('warn')).toBe('WARN');
      expect(logLevelLabel('info')).toBe('INFO');
    });

    it('handles clear markers including duplicate timestamps', () => {
      expect(buildClearLogsMarker([])).toBeNull();

      const marker = buildClearLogsMarker(sampleLogs.slice(0, 3));
      expect(marker).toEqual({ ts: '2026-12-27T10:00:01.000Z', skipSameTs: 2 });

      const appended: ServiceLogLine[] = [
        ...sampleLogs,
        { timestamp: '2026-12-27T10:00:01.000Z', stream: 'stdout', level: 'info', text: 'same-ts new' },
      ];
      const visible = filterVisibleServiceLogs(appended, marker);
      expect(visible.map((l) => l.text)).toEqual(['restarting', 'same-ts new']);
      expect(filterVisibleServiceLogs(sampleLogs, null)).toHaveLength(4);
    });

    it('filters logs by error/warn flag and query text', () => {
      expect(filterServiceLogs(sampleLogs, '', true).map((l) => l.text)).toEqual([
        'slow query',
        'boom panic',
      ]);
      expect(filterServiceLogs(sampleLogs, 'system', false).map((l) => l.text)).toEqual([
        'restarting',
      ]);
      expect(filterServiceLogs(sampleLogs, 'boom', true).map((l) => l.text)).toEqual([
        'boom panic',
      ]);
    });

    it('formats logs for clipboard copy and builds AI debug focus', () => {
      const copied = formatLogsForCopy([sampleLogs[2]]);
      expect(copied).toContain('[stderr] [ERROR] boom panic');

      const focus = buildAiDebugFocus(makeService(), sampleLogs, 'boom');
      expect(focus).toContain('API Server');
      expect(focus).toContain('Aktiver Log-Filter: "boom"');
      expect(focus).toContain('boom panic');
    });
  });

  describe('docker helpers', () => {
    it('detects running containers and maps state badges and labels', () => {
      const running: DockerContainerInfo = {
        id: '1',
        name: 'web',
        image: 'nginx',
        state: 'Running',
        status: 'Up 2m',
        ports: '8080:80',
      };
      expect(isContainerRunning(running)).toBe(true);
      expect(isContainerRunning({ ...running, state: 'exited' })).toBe(false);

      expect(containerStateBadge('running')).toBe('success');
      expect(containerStateBadge('restarting')).toBe('warning');
      expect(containerStateBadge('paused')).toBe('warning');
      expect(containerStateBadge('dead')).toBe('danger');
      expect(containerStateBadge('exited')).toBe('danger');
      expect(containerStateBadge('created')).toBe('neutral');

      expect(containerStateLabel('running')).toBe('Läuft');
      expect(containerStateLabel('exited')).toBe('Beendet');
      expect(containerStateLabel('paused')).toBe('Pausiert');
      expect(containerStateLabel('restarting')).toBe('Neustart');
      expect(containerStateLabel('created')).toBe('Erstellt');
      expect(containerStateLabel('dead')).toBe('Defekt');
      expect(containerStateLabel('')).toBe('Unbekannt');
    });

    it('formats inspect JSON safely and extracts DockerActionResult from unknown errors', () => {
      expect(
        formatInspectJson({
          id: 'c1',
          name: 'app',
          image: 'node:22',
          state: 'running',
          restartCount: 0,
          env: {},
          mounts: [],
          ports: [],
          networks: [],
        }),
      ).toContain('"name": "app"');

      const circular: Record<string, unknown> = {};
      circular['self'] = circular;
      expect(formatInspectJson(circular as never)).toBe('');

      const result = { ok: false, action: 'rm', target: 'c1', output: 'conflict' };
      expect(extractDockerActionResult({ error: { result } })).toEqual(result);
      expect(extractDockerActionResult({ error: { result: { nope: true } } })).toBeNull();
      expect(extractDockerActionResult(null)).toBeNull();
      expect(extractDockerActionResult('boom')).toBeNull();
    });
  });

  describe('env hygiene helpers', () => {
    it('maps hygiene scores and env variable statuses', () => {
      expect(hygieneScoreBadge(95)).toBe('success');
      expect(hygieneScoreBadge(80)).toBe('success');
      expect(hygieneScoreBadge(79)).toBe('warning');
      expect(hygieneScoreBadge(50)).toBe('warning');
      expect(hygieneScoreBadge(49)).toBe('danger');

      expect(envStatusBadge('present')).toBe('success');
      expect(envStatusBadge('missing')).toBe('danger');
      expect(envStatusBadge('empty')).toBe('warning');
      expect(envStatusBadge('process_only')).toBe('info');
      expect(envStatusBadge('extra')).toBe('neutral');

      expect(envStatusLabel('present')).toBe('Vorhanden');
      expect(envStatusLabel('missing')).toBe('Fehlend');
      expect(envStatusLabel('empty')).toBe('Leer');
      expect(envStatusLabel('process_only')).toBe('Nur Prozess');
      expect(envStatusLabel('extra')).toBe('Extra');
      expect(envStatusLabel('')).toBe('Unbekannt');
    });

    it('picks writable env files, delete eligibility, row keys, and layer IDs', () => {
      const entry = makeEnvVar({ definedIn: ['process', '.env.example', '.env.local'] });
      expect(pickEnvFileForEntry(entry)).toBe('.env.local');
      expect(canDeleteEnvVar(entry)).toBe(true);
      expect(canDeleteEnvVar(makeEnvVar({ status: 'missing', definedIn: ['.env.example'] }))).toBe(false);
      expect(canDeleteEnvVar(makeEnvVar({ status: 'process_only', definedIn: ['process'] }))).toBe(false);
      expect(pickEnvFileForEntry(makeEnvVar({ status: 'missing', definedIn: ['.env.example'] }))).toBe('');
      expect(pickEnvFileForEntry(makeEnvVar({ status: 'present', definedIn: [] }))).toBe('.env');
      expect(envVarRowKey(makeEnvVar({ key: 'K', layerName: 'api', repoPath: '/r' }))).toBe('K::api::/r');

      const layers = [makeLayer({ id: 'api', name: 'Backend API' })];
      expect(resolveLayerIdForEntry(makeEnvVar({ layerName: 'backend api' }), layers, '')).toBe('api');
      expect(resolveLayerIdForEntry(makeEnvVar({ layerName: undefined }), layers, 'fallback')).toBe(
        'fallback',
      );
      expect(resolveLayerIdForEntry(makeEnvVar({ layerName: 'api' }), [], 'fallback')).toBe('');
    });

    it('filters env variables by layer, status, and search query', () => {
      const layers = [makeLayer({ id: 'api', name: 'Backend API' })];
      const vars: EnvVarEntry[] = [
        makeEnvVar({ key: 'ROOT_KEY', status: 'present', layerName: '', definedIn: ['.env'] }),
        makeEnvVar({
          key: 'API_PORT',
          status: 'missing',
          layerName: 'Backend API',
          definedIn: ['.env.example'],
        }),
        makeEnvVar({
          key: 'API_HOST',
          status: 'empty',
          layerName: 'api',
          sources: ['compose'],
        }),
      ];

      expect(
        filterEnvVars(vars, {
          query: '',
          statusFilter: 'all',
          filterByLayer: true,
          selectedLayerId: '',
          layers,
        }).map((v) => v.key),
      ).toEqual(['ROOT_KEY']);

      expect(
        filterEnvVars(vars, {
          query: '',
          statusFilter: 'all',
          filterByLayer: true,
          selectedLayerId: 'api',
          layers,
        }).map((v) => v.key),
      ).toEqual(['API_PORT', 'API_HOST']);

      expect(
        filterEnvVars(vars, {
          query: 'compose',
          statusFilter: 'empty',
          filterByLayer: false,
          selectedLayerId: '',
          layers,
        }).map((v) => v.key),
      ).toEqual(['API_HOST']);
    });
  });

  describe('numeric and time formatting', () => {
    it('clamps percentages and formats German numbers and timestamps', () => {
      expect(clampPercent(-5)).toBe(0);
      expect(clampPercent(42)).toBe(42);
      expect(clampPercent(150)).toBe(100);
      expect(clampPercent(Number.NaN)).toBe(0);

      expect(formatNumberDe(1234)).toBe('1.234');
      expect(formatNumberDe(Number.POSITIVE_INFINITY)).toBe('0');

      expect(formatTimeDe(undefined)).toBe('—');
      expect(formatTimeDe('not-a-date')).toBe('not-a-date');
      expect(formatTimeDe('2026-12-27T10:15:30.000Z')).toMatch(/^\d{2}:\d{2}:\d{2}$/);
    });
  });
});
