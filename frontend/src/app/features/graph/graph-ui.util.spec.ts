import { afterEach, describe, expect, it, vi } from 'vitest';
import { copyToClipboard as coreCopyToClipboard } from '../../core/utils/clipboard.util';
import { extractError as coreExtractError } from '../../core/utils/error.util';
import {
  BRIEF_TOKEN_OPTIONS,
  clampPercent,
  copyToClipboard,
  downloadTextFile,
  extractError,
  formatDecimal1,
  formatDecimal2,
  formatDecimal3,
  formatFileLine,
  formatInt,
  formatPercent,
  formatRatioPercent,
  formatTimestamp,
  gradeBadgeStatus,
  healthBadgeStatus,
  modularityQualityLabel,
  parseCsvList,
  riskAlertStatus,
  riskBadgeStatus,
  riskLabel,
  severityBadgeStatus,
  severityLabel,
  shortPath,
} from './graph-ui.util';

describe('graph-ui.util', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    if (typeof document !== 'undefined' && document.body) {
      document.body.innerHTML = '';
    }
  });

  describe('constants and core re-exports', () => {
    it('exports expected brief token budget options', () => {
      expect(BRIEF_TOKEN_OPTIONS).toEqual([500, 800, 1400, 2400]);
    });

    it('re-exports core clipboard and error helpers without duplication', () => {
      expect(copyToClipboard).toBe(coreCopyToClipboard);
      expect(extractError).toBe(coreExtractError);
    });
  });

  describe('number formatting helpers', () => {
    it('formats integers with de-DE grouping and handles non-finite values', () => {
      expect(formatInt(0)).toBe('0');
      expect(formatInt(-0.4)).toBe('0');
      expect(formatInt(1234.6)).toBe('1.235');
      expect(formatInt(-42000)).toBe('-42.000');
      expect(formatInt(undefined)).toBe('0');
      expect(formatInt(null)).toBe('0');
      expect(formatInt(Number.NaN)).toBe('0');
      expect(formatInt(Number.POSITIVE_INFINITY)).toBe('0');
    });

    it('clamps percentages between 0 and 100 and guards invalid values', () => {
      expect(clampPercent(-15)).toBe(0);
      expect(clampPercent(0)).toBe(0);
      expect(clampPercent(42.5)).toBe(42.5);
      expect(clampPercent(100)).toBe(100);
      expect(clampPercent(180)).toBe(100);
      expect(clampPercent(undefined)).toBe(0);
      expect(clampPercent(null)).toBe(0);
      expect(clampPercent(Number.NaN)).toBe(0);
      expect(clampPercent(Number.NEGATIVE_INFINITY)).toBe(0);
    });

    it('formats fixed 1, 2, and 3 decimal numbers in de-DE locale', () => {
      expect(formatDecimal1(12)).toBe('12,0');
      expect(formatDecimal1(12.36)).toBe('12,4');
      expect(formatDecimal1(-0)).toBe('0,0');
      expect(formatDecimal1(undefined)).toBe('0,0');
      expect(formatDecimal1(null)).toBe('0,0');
      expect(formatDecimal1(Number.NaN)).toBe('0,0');

      expect(formatDecimal2(3)).toBe('3,00');
      expect(formatDecimal2(0.756)).toBe('0,76');
      expect(formatDecimal2(-0)).toBe('0,00');
      expect(formatDecimal2(undefined)).toBe('0,00');
      expect(formatDecimal2(null)).toBe('0,00');
      expect(formatDecimal2(Number.POSITIVE_INFINITY)).toBe('0,00');

      expect(formatDecimal3(0.1)).toBe('0,100');
      expect(formatDecimal3(0.01234)).toBe('0,012');
      expect(formatDecimal3(-0)).toBe('0,000');
      expect(formatDecimal3(undefined)).toBe('0,000');
      expect(formatDecimal3(null)).toBe('0,000');
      expect(formatDecimal3(Number.NaN)).toBe('0,000');
    });

    it('formats percentages and ratio percentages with optional 1 decimal place', () => {
      expect(formatPercent(0)).toBe('0');
      expect(formatPercent(-0)).toBe('0');
      expect(formatPercent(25)).toBe('25');
      expect(formatPercent(25.46)).toBe('25,5');
      expect(formatPercent(undefined)).toBe('0');
      expect(formatPercent(null)).toBe('0');
      expect(formatPercent(Number.NaN)).toBe('0');
      expect(formatPercent(Number.POSITIVE_INFINITY)).toBe('0');

      expect(formatRatioPercent(0)).toBe('0');
      expect(formatRatioPercent(-0)).toBe('0');
      expect(formatRatioPercent(0.5)).toBe('50');
      expect(formatRatioPercent(0.425)).toBe('42,5');
      expect(formatRatioPercent(1)).toBe('100');
      expect(formatRatioPercent(42.5)).toBe('42,5');
      expect(formatRatioPercent(undefined)).toBe('0');
      expect(formatRatioPercent(null)).toBe('0');
      expect(formatRatioPercent(Number.NaN)).toBe('0');
      expect(formatRatioPercent(Number.NEGATIVE_INFINITY)).toBe('0');
    });
  });

  describe('string, path, list, and timestamp helpers', () => {
    it('formats valid ISO timestamps and returns raw string or dash for invalid/empty inputs', () => {
      const iso = '2026-05-14T09:30:00.000Z';
      const expected = new Intl.DateTimeFormat('de-DE', {
        day: '2-digit',
        month: '2-digit',
        year: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
      }).format(new Date(iso));

      expect(formatTimestamp(iso)).toBe(expected);
      expect(formatTimestamp(iso)).toMatch(/^\d{2}\.\d{2}\.\d{4}, \d{2}:\d{2}$/);
      expect(formatTimestamp(undefined)).toBe('—');
      expect(formatTimestamp(null)).toBe('—');
      expect(formatTimestamp('')).toBe('—');
      expect(formatTimestamp('not-a-timestamp')).toBe('not-a-timestamp');
    });

    it('shortens long paths to the last two segments', () => {
      expect(shortPath('')).toBe('—');
      expect(shortPath(undefined)).toBe('—');
      expect(shortPath(null)).toBe('—');
      expect(shortPath('main.go')).toBe('main.go');
      expect(shortPath('internal/server')).toBe('internal/server');
      expect(shortPath('internal/server/routes.go')).toBe('…/server/routes.go');
      expect(shortPath('frontend/src/app/features/graph/graph-ui.util.ts')).toBe(
        '…/graph/graph-ui.util.ts',
      );
    });

    it('formats file and optional positive finite line number', () => {
      expect(formatFileLine('')).toBe('—');
      expect(formatFileLine(undefined, 10)).toBe('—');
      expect(formatFileLine(null, 10)).toBe('—');
      expect(formatFileLine('internal/server/app.go')).toBe('internal/server/app.go');
      expect(formatFileLine('internal/server/app.go', 0)).toBe('internal/server/app.go');
      expect(formatFileLine('internal/server/app.go', -4)).toBe('internal/server/app.go');
      expect(formatFileLine('internal/server/app.go', Number.NaN)).toBe('internal/server/app.go');
      expect(formatFileLine('internal/server/app.go', Number.POSITIVE_INFINITY)).toBe(
        'internal/server/app.go',
      );
      expect(formatFileLine('internal/server/app.go', 42)).toBe('internal/server/app.go:42');
    });

    it('parses newline, comma, and semicolon separated lists', () => {
      expect(parseCsvList(undefined)).toEqual([]);
      expect(parseCsvList(null)).toEqual([]);
      expect(parseCsvList('')).toEqual([]);
      expect(parseCsvList(' , ; \n ')).toEqual([]);
      expect(parseCsvList('a.ts, b.ts; c.ts\n  d.ts ,, ')).toEqual([
        'a.ts',
        'b.ts',
        'c.ts',
        'd.ts',
      ]);
    });
  });

  describe('downloadTextFile', () => {
    it('returns false without touching browser APIs when content is empty', () => {
      const createObjectURL = vi.fn(() => 'blob:mock-url');
      vi.stubGlobal('URL', { createObjectURL, revokeObjectURL: vi.fn() });

      expect(downloadTextFile('', 'report.md', 'text/markdown;charset=utf-8')).toBe(false);
      expect(createObjectURL).not.toHaveBeenCalled();
    });

    it('creates a blob URL, clicks an anchor, cleans up DOM and URL, and returns true', () => {
      const capturedBlobs: Blob[] = [];
      const createObjectURL = vi.fn((blob: Blob) => {
        capturedBlobs.push(blob);
        return 'blob:graph-export';
      });
      const revokeObjectURL = vi.fn();
      vi.stubGlobal('URL', { createObjectURL, revokeObjectURL });

      const anchor = document.createElement('a');
      const clickSpy = vi.spyOn(anchor, 'click').mockImplementation(() => undefined);
      const createElementSpy = vi.spyOn(document, 'createElement').mockReturnValue(anchor);

      const ok = downloadTextFile('graph TD\n  A-->B', 'diagram.mmd');

      expect(ok).toBe(true);
      expect(createElementSpy).toHaveBeenCalledWith('a');
      expect(createObjectURL).toHaveBeenCalledTimes(1);
      expect(capturedBlobs[0]?.type).toBe('text/plain;charset=utf-8');
      expect(anchor.href).toContain('blob:graph-export');
      expect(anchor.download).toBe('diagram.mmd');
      expect(clickSpy).toHaveBeenCalledTimes(1);
      expect(anchor.parentNode).toBeNull();
      expect(revokeObjectURL).toHaveBeenCalledWith('blob:graph-export');
    });

    it('uses the provided mimeType and works when revokeObjectURL is unavailable', () => {
      let capturedType = '';
      const createObjectURL = vi.fn((blob: Blob) => {
        capturedType = blob.type;
        return 'blob:markdown-export';
      });
      vi.stubGlobal('URL', { createObjectURL });

      const anchor = document.createElement('a');
      vi.spyOn(anchor, 'click').mockImplementation(() => undefined);
      vi.spyOn(document, 'createElement').mockReturnValue(anchor);

      const ok = downloadTextFile('summary content', 'plan.md', 'text/markdown;charset=utf-8');

      expect(ok).toBe(true);
      expect(capturedType).toBe('text/markdown;charset=utf-8');
      expect(anchor.parentNode).toBeNull();
    });

    it('returns false when document, Blob, or URL.createObjectURL is unavailable', () => {
      const originalUrl = globalThis.URL;

      vi.stubGlobal('document', undefined);
      expect(downloadTextFile('data', 'file.txt')).toBe(false);
      vi.unstubAllGlobals();

      vi.stubGlobal('Blob', undefined);
      expect(downloadTextFile('data', 'file.txt')).toBe(false);
      vi.unstubAllGlobals();

      vi.stubGlobal('URL', { revokeObjectURL: vi.fn() });
      expect(downloadTextFile('data', 'file.txt')).toBe(false);

      vi.stubGlobal('URL', originalUrl);
    });

    it('returns false and still cleans up when click throws', () => {
      const createObjectURL = vi.fn(() => 'blob:throwing-export');
      const revokeObjectURL = vi.fn();
      vi.stubGlobal('URL', { createObjectURL, revokeObjectURL });

      const anchor = document.createElement('a');
      vi.spyOn(anchor, 'click').mockImplementation(() => {
        throw new Error('blocked download');
      });
      vi.spyOn(document, 'createElement').mockReturnValue(anchor);

      expect(downloadTextFile('data', 'blocked.txt')).toBe(false);
      expect(anchor.parentNode).toBeNull();
      expect(revokeObjectURL).toHaveBeenCalledWith('blob:throwing-export');
    });
  });

  describe('badge and label helpers', () => {
    it('maps health scores to badge statuses', () => {
      expect(healthBadgeStatus(100)).toBe('success');
      expect(healthBadgeStatus(80)).toBe('success');
      expect(healthBadgeStatus(79)).toBe('info');
      expect(healthBadgeStatus(60)).toBe('info');
      expect(healthBadgeStatus(59)).toBe('warning');
      expect(healthBadgeStatus(40)).toBe('warning');
      expect(healthBadgeStatus(39)).toBe('danger');
      expect(healthBadgeStatus(0)).toBe('danger');
      expect(healthBadgeStatus(Number.NaN)).toBe('danger');
    });

    it('maps risk levels to badge statuses, alert statuses, and German labels', () => {
      expect(riskBadgeStatus('critical')).toBe('danger');
      expect(riskBadgeStatus('HIGH')).toBe('danger');
      expect(riskBadgeStatus(' medium ')).toBe('warning');
      expect(riskBadgeStatus('low')).toBe('success');
      expect(riskBadgeStatus('other')).toBe('neutral');
      expect(riskBadgeStatus(undefined)).toBe('neutral');
      expect(riskBadgeStatus(null)).toBe('neutral');

      expect(riskAlertStatus('critical')).toBe('danger');
      expect(riskAlertStatus('high')).toBe('danger');
      expect(riskAlertStatus('medium')).toBe('warning');
      expect(riskAlertStatus('low')).toBe('success');
      expect(riskAlertStatus('unknown')).toBe('info');
      expect(riskAlertStatus(undefined)).toBe('info');

      expect(riskLabel('critical')).toBe('Kritisch');
      expect(riskLabel(' HIGH ')).toBe('Hoch');
      expect(riskLabel('medium')).toBe('Mittel');
      expect(riskLabel('low')).toBe('Niedrig');
      expect(riskLabel('custom')).toBe('custom');
      expect(riskLabel('   ')).toBe('Unbekannt');
      expect(riskLabel(undefined)).toBe('Unbekannt');
    });

    it('maps health grades to badge statuses', () => {
      expect(gradeBadgeStatus('A+')).toBe('success');
      expect(gradeBadgeStatus(' a ')).toBe('success');
      expect(gradeBadgeStatus('B')).toBe('success');
      expect(gradeBadgeStatus('c')).toBe('info');
      expect(gradeBadgeStatus('D')).toBe('warning');
      expect(gradeBadgeStatus('E')).toBe('danger');
      expect(gradeBadgeStatus('f')).toBe('danger');
      expect(gradeBadgeStatus('Z')).toBe('neutral');
      expect(gradeBadgeStatus(undefined)).toBe('neutral');
      expect(gradeBadgeStatus(null)).toBe('neutral');
    });

    it('maps severities to badge statuses and German labels', () => {
      expect(severityBadgeStatus('critical')).toBe('danger');
      expect(severityBadgeStatus(' WARNING ')).toBe('warning');
      expect(severityBadgeStatus('info')).toBe('info');
      expect(severityBadgeStatus('other')).toBe('info');
      expect(severityBadgeStatus(undefined)).toBe('info');

      expect(severityLabel('critical')).toBe('Kritisch');
      expect(severityLabel(' warning ')).toBe('Warnung');
      expect(severityLabel('info')).toBe('Info');
      expect(severityLabel('notice')).toBe('notice');
      expect(severityLabel('  ')).toBe('Info');
      expect(severityLabel(null)).toBe('Info');
    });

    it('maps modularity scores to German quality labels', () => {
      expect(modularityQualityLabel(0.45)).toBe('Stark modularisiert');
      expect(modularityQualityLabel(0.72)).toBe('Stark modularisiert');
      expect(modularityQualityLabel(0.25)).toBe('Solide Cluster-Struktur');
      expect(modularityQualityLabel(0.44)).toBe('Solide Cluster-Struktur');
      expect(modularityQualityLabel(0.01)).toBe('Leichte Vermischung');
      expect(modularityQualityLabel(0)).toBe('Hohe Kopplung');
      expect(modularityQualityLabel(-0.2)).toBe('Hohe Kopplung');
    });
  });
});
