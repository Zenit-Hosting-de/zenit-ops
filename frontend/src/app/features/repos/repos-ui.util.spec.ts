import { describe, expect, it } from 'vitest';
import {
  ExtendedDiffReviewReport,
  diffScopeLabel,
  extractGitActionOutput,
  findingCategoryLabel,
  findingCategoryStatus,
  findingSeverityLabel,
  findingSeverityStatus,
  formatDuration,
  normalizeDiffReviewReport,
  scriptSourceBadgeStatus,
} from './repos-ui.util';

function makeDiffReport(
  overrides: Partial<ExtendedDiffReviewReport> = {},
): ExtendedDiffReviewReport {
  return {
    workspaceId: 'ws-1',
    scannedRepos: 2,
    changedFiles: 3,
    additions: 12,
    deletions: 4,
    criticalCount: 0,
    warningCount: 1,
    infoCount: 0,
    safeToCommit: true,
    suggestedCommit: 'chore(repos): update config',
    findings: [],
    scannedAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

describe('repos-ui.util', () => {
  describe('diffScopeLabel', () => {
    it('returns the staged label for staged scope', () => {
      expect(diffScopeLabel('staged')).toBe('Nur Gestaged (--cached)');
    });

    it('returns the working directory label for working or missing scope', () => {
      expect(diffScopeLabel('working')).toBe('Arbeitsverzeichnis');
      expect(diffScopeLabel(undefined)).toBe('Arbeitsverzeichnis');
      expect(diffScopeLabel('')).toBe('Arbeitsverzeichnis');
    });
  });

  describe('normalizeDiffReviewReport', () => {
    it('preserves explicit scope and findings', () => {
      const report = makeDiffReport({
        scope: 'staged',
        findings: [
          {
            severity: 'warning',
            category: 'debug',
            repo: 'zenit-ops',
            file: 'main.go',
            line: 10,
            message: 'Debug output found',
          },
        ],
      });

      expect(normalizeDiffReviewReport(report, 'working')).toEqual(report);
    });

    it('applies fallback scope and defaults missing findings to empty array', () => {
      const report = makeDiffReport({ scope: '' });
      const withMissingFindings = {
        ...report,
        findings: undefined,
      } as unknown as ExtendedDiffReviewReport;

      const normalized = normalizeDiffReviewReport(withMissingFindings, 'staged');
      expect(normalized.scope).toBe('staged');
      expect(normalized.findings).toEqual([]);
    });
  });

  describe('extractGitActionOutput', () => {
    it('extracts non-empty string output from nested error body', () => {
      expect(extractGitActionOutput({ error: { output: 'fatal: rejected' } })).toBe(
        'fatal: rejected',
      );
    });

    it('returns undefined for empty, non-string, or missing output', () => {
      expect(extractGitActionOutput({ error: { output: '' } })).toBeUndefined();
      expect(extractGitActionOutput({ error: { output: 42 } })).toBeUndefined();
      expect(extractGitActionOutput({ error: {} })).toBeUndefined();
      expect(extractGitActionOutput({ error: null })).toBeUndefined();
      expect(extractGitActionOutput(null)).toBeUndefined();
      expect(extractGitActionOutput('boom')).toBeUndefined();
    });
  });

  describe('finding severity helpers', () => {
    it('maps severities to badge statuses', () => {
      expect(findingSeverityStatus('critical')).toBe('danger');
      expect(findingSeverityStatus('warning')).toBe('warning');
      expect(findingSeverityStatus('info')).toBe('info');
    });

    it('maps severities to German labels', () => {
      expect(findingSeverityLabel('critical')).toBe('Kritisch');
      expect(findingSeverityLabel('warning')).toBe('Warnung');
      expect(findingSeverityLabel('info')).toBe('Hinweis');
    });
  });

  describe('finding category helpers', () => {
    it('maps categories to badge statuses', () => {
      expect(findingCategoryStatus('secret')).toBe('danger');
      expect(findingCategoryStatus('protection')).toBe('danger');
      expect(findingCategoryStatus('debug')).toBe('warning');
      expect(findingCategoryStatus('large_file')).toBe('warning');
      expect(findingCategoryStatus('quality')).toBe('info');
    });

    it('maps categories to German labels', () => {
      expect(findingCategoryLabel('secret')).toBe('Secret');
      expect(findingCategoryLabel('protection')).toBe('Pfad-Schutz');
      expect(findingCategoryLabel('debug')).toBe('Debug');
      expect(findingCategoryLabel('large_file')).toBe('Große Datei');
      expect(findingCategoryLabel('quality')).toBe('Qualität');
    });
  });

  describe('scriptSourceBadgeStatus', () => {
    it('maps all project script sources to badge statuses', () => {
      expect(scriptSourceBadgeStatus('npm')).toBe('info');
      expect(scriptSourceBadgeStatus('go')).toBe('info');
      expect(scriptSourceBadgeStatus('docker')).toBe('info');
      expect(scriptSourceBadgeStatus('cargo')).toBe('warning');
      expect(scriptSourceBadgeStatus('hook')).toBe('warning');
      expect(scriptSourceBadgeStatus('python')).toBe('success');
      expect(scriptSourceBadgeStatus('make')).toBe('neutral');
    });
  });

  describe('formatDuration', () => {
    it('formats non-negative finite durations with German decimal comma and nbsp', () => {
      expect(formatDuration(0)).toBe('0,00\u00a0s');
      expect(formatDuration(1.5)).toBe('1,50\u00a0s');
      expect(formatDuration(12.345)).toBe('12,35\u00a0s');
    });

    it('returns zero duration for negative or non-finite values', () => {
      expect(formatDuration(-0.5)).toBe('0,00\u00a0s');
      expect(formatDuration(Number.NaN)).toBe('0,00\u00a0s');
      expect(formatDuration(Number.POSITIVE_INFINITY)).toBe('0,00\u00a0s');
      expect(formatDuration(Number.NEGATIVE_INFINITY)).toBe('0,00\u00a0s');
    });
  });
});
