import { describe, expect, it } from 'vitest';
import {
  EnvHealthProbeResult,
  EnvSQLSnippet,
} from '../../core/environments.models';
import {
  dbAccessLabel,
  defaultDbConfig,
  findingSeverityStatus,
  formatLinkKind,
  formatSqlCell,
  healthBadgeText,
  isBuiltInSnippet,
  kindBadgeStatus,
  kindLabel,
  knowledgeCategoryLabel,
  makeClientId,
  parseKnowledgeTags,
  parseTestRoutesText,
  podPhaseStatus,
  safeExternalUrl,
  slugifyEnvironmentName,
  sourceBadgeStatus,
} from './environments-ui.util';

describe('environments-ui.util', () => {
  it('returns safe default database config', () => {
    const cfg = defaultDbConfig();
    expect(cfg.enabled).toBe(false);
    expect(cfg.engine).toBe('postgres');
    expect(cfg.accessMode).toBe('direct');
    expect(cfg.host).toBe('localhost');
    expect(cfg.port).toBe(5432);
    expect(cfg.readOnly).toBe(true);
    expect(cfg.k8sService).toBe('');
    expect(cfg.k8sPodSelector).toBe('app=postgres');
    expect(cfg.k8sContainer).toBe('');
    expect('kubeNamespace' in cfg).toBe(false);
    expect(cfg.password).toBe('');
  });

  it('generates prefixed unique client IDs', () => {
    const a = makeClientId('lnk');
    const b = makeClientId('cred');
    expect(a.startsWith('lnk-')).toBe(true);
    expect(b.startsWith('cred-')).toBe(true);
    expect(a).not.toBe(b);
  });

  it('slugifies environment names and trims boundary dashes', () => {
    expect(slugifyEnvironmentName('  Prod Cluster (EU)  ')).toBe('prod-cluster-eu');
    expect(slugifyEnvironmentName('---Staging_01---')).toBe('staging-01');
    expect(slugifyEnvironmentName('')).toBe('');
  });

  it('parses comma- or newline-separated test routes and knowledge tags', () => {
    expect(parseTestRoutesText('/\n /dashboard, /settings , \n')).toEqual([
      '/',
      '/dashboard',
      '/settings',
    ]);
    expect(parseKnowledgeTags('login, postgres , , seed')).toEqual([
      'login',
      'postgres',
      'seed',
    ]);
  });

  it('formats health probe badge text for success, HTTP failure, and network errors', () => {
    const base: EnvHealthProbeResult = {
      ok: true,
      url: 'https://example.com/healthz',
      statusCode: 200,
      statusText: 'OK',
      latencyMs: 42,
      checkedAt: '2026-12-27T10:00:00Z',
    };
    expect(healthBadgeText(base)).toBe('200 OK · 42 ms');
    expect(healthBadgeText({ ...base, statusCode: 0, statusText: '' })).toBe('OK · 42 ms');
    expect(
      healthBadgeText({ ...base, ok: false, statusCode: 503, statusText: 'Unavailable', latencyMs: 120 }),
    ).toBe('503 Unavailable · 120 ms');
    expect(
      healthBadgeText({ ...base, ok: false, statusCode: 500, statusText: '', latencyMs: 0 }),
    ).toBe('500 Fehler');

    const longError = 'Connection refused '.repeat(5);
    const formatted = healthBadgeText({
      ...base,
      ok: false,
      statusCode: 0,
      statusText: '',
      latencyMs: 0,
      error: longError,
    });
    expect(formatted).toBe(`Fehler: ${longError.slice(0, 48)}`);

    expect(
      healthBadgeText({ ...base, ok: false, statusCode: 0, statusText: '', latencyMs: 0, error: '' }),
    ).toBe('Nicht erreichbar');
  });

  it('maps environment kinds, DB access modes, and knowledge categories to labels and statuses', () => {
    expect(kindLabel('prod')).toBe('PROD');
    expect(kindLabel('staging')).toBe('STAGING');
    expect(kindLabel('dev')).toBe('DEV');
    expect(kindLabel('qa')).toBe('QA');
    expect(kindLabel('custom')).toBe('CUSTOM');

    expect(kindBadgeStatus('prod')).toBe('danger');
    expect(kindBadgeStatus('dev')).toBe('success');
    expect(kindBadgeStatus('staging')).toBe('info');
    expect(kindBadgeStatus('qa')).toBe('warning');
    expect(kindBadgeStatus('custom')).toBe('neutral');

    expect(dbAccessLabel('direct')).toBe('Direct');
    expect(dbAccessLabel('ssh_tunnel')).toBe('SSH-Tunnel');
    expect(dbAccessLabel('ssh_k8s_exec')).toBe('K8s über SSH');

    expect(knowledgeCategoryLabel('auth')).toBe('Auth & Login');
    expect(knowledgeCategoryLabel('incident')).toBe('Incident & Ops');
    expect(knowledgeCategoryLabel('custom_cat')).toBe('custom_cat');
  });

  it('formats known and custom resource link kinds', () => {
    expect(formatLinkKind('')).toBe('Verknüpfung');
    expect(formatLinkKind('k8s_service')).toBe('Kubernetes-Service');
    expect(formatLinkKind('SSH_HOST')).toBe('SSH-Host');
    expect(formatLinkKind('api_db_endpoint')).toBe('API-DB-Endpoint');
    expect(formatLinkKind('custom-sql-ui')).toBe('Custom-SQL-UI');
  });

  it('maps knowledge sources, pod phases, and finding severities to badge statuses', () => {
    expect(sourceBadgeStatus('agent')).toBe('info');
    expect(sourceBadgeStatus('browser')).toBe('warning');
    expect(sourceBadgeStatus('user')).toBe('neutral');

    expect(podPhaseStatus('Running')).toBe('success');
    expect(podPhaseStatus('Succeeded')).toBe('success');
    expect(podPhaseStatus('Pending')).toBe('warning');
    expect(podPhaseStatus('CrashLoopBackOff')).toBe('danger');

    expect(findingSeverityStatus('critical')).toBe('danger');
    expect(findingSeverityStatus('ERROR')).toBe('danger');
    expect(findingSeverityStatus('warning')).toBe('warning');
    expect(findingSeverityStatus('info')).toBe('info');
  });

  it('formats SQL cell values safely', () => {
    expect(formatSqlCell(null)).toBe('NULL');
    expect(formatSqlCell(undefined)).toBe('NULL');
    expect(formatSqlCell({ role: 'admin' })).toBe('{"role":"admin"}');
    expect(formatSqlCell(42)).toBe('42');
    expect(formatSqlCell('ok')).toBe('ok');
  });

  it('detects built-in SQL snippets from flags or id prefix', () => {
    const base: EnvSQLSnippet = {
      id: 'custom-1',
      name: 'Users',
      query: 'SELECT 1;',
    };
    expect(isBuiltInSnippet(base)).toBe(false);
    expect(isBuiltInSnippet({ ...base, builtIn: true })).toBe(true);
    expect(isBuiltInSnippet({ ...base, builtin: true })).toBe(true);
    expect(isBuiltInSnippet({ ...base, id: 'builtin-tables' })).toBe(true);
  });

  it('validates external URLs and rejects unsafe schemes', () => {
    expect(safeExternalUrl('https://app.example.com/path?a=1')).toBe(
      'https://app.example.com/path?a=1',
    );
    expect(safeExternalUrl('  HTTP://localhost:3333/healthz  ')).toBe(
      'HTTP://localhost:3333/healthz',
    );
    expect(safeExternalUrl('javascript:alert(1)')).toBeNull();
    expect(safeExternalUrl('JAVASCRIPT:void(0)')).toBeNull();
    expect(safeExternalUrl('data:text/html,<script>alert(1)</script>')).toBeNull();
    expect(safeExternalUrl('vbscript:msgbox(1)')).toBeNull();
    expect(safeExternalUrl('file:///etc/passwd')).toBeNull();
    expect(safeExternalUrl('//evil.example.com')).toBeNull();
    expect(safeExternalUrl('/relative/path')).toBeNull();
    expect(safeExternalUrl('https://')).toBeNull();
    expect(safeExternalUrl('   ')).toBeNull();
    expect(safeExternalUrl(undefined)).toBeNull();
    expect(safeExternalUrl(null)).toBeNull();
  });
});
