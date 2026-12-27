import { describe, expect, it } from 'vitest';
import { MemoryEntry, MemoryEntryType } from '../../core/models';
import {
  MEMORY_TYPE_LABELS,
  MEMORY_TYPE_OPTIONS,
  buildBlueprintFilename,
  buildMemoryHeaderSub,
  countPinnedEntries,
  extractMemoryErrorMessage,
  formatMemoryDate,
  formatTagsText,
  isEntryFormSaveShortcut,
  isMetaFormSaveShortcut,
  memoryTypeBadgeStatus,
  memoryTypeLabel,
  parseBlueprintJson,
  replaceMemoryEntrySorted,
  sortMemoryEntries,
  splitCsvTags,
} from './memory-ui.util';

function makeEntry(overrides: Partial<MemoryEntry> = {}): MemoryEntry {
  return {
    id: 'entry-1',
    workspaceId: 'ws-1',
    type: 'adr',
    title: 'Use HttpOnly cookies',
    content: 'Store session tokens in HttpOnly cookies only.',
    tags: ['auth', 'security'],
    pinned: false,
    createdAt: '2026-12-20T10:00:00Z',
    updatedAt: '2026-12-20T10:00:00Z',
    ...overrides,
  };
}

describe('memory-ui.util', () => {
  it('exposes consistent type labels and select options', () => {
    expect(MEMORY_TYPE_OPTIONS).toHaveLength(6);
    expect(MEMORY_TYPE_OPTIONS.map((o) => o.value)).toEqual([
      'adr',
      'convention',
      'gotcha',
      'api_contract',
      'infra',
      'snippet',
    ]);
    expect(MEMORY_TYPE_LABELS.api_contract).toBe('API-Contract');
    expect(memoryTypeLabel('adr')).toBe('ADR');
    expect(memoryTypeLabel('convention')).toBe('Konvention');
    expect(memoryTypeLabel('gotcha')).toBe('Gotcha');
    expect(memoryTypeLabel('infra')).toBe('Infrastruktur');
    expect(memoryTypeLabel('snippet')).toBe('Snippet');
    expect(memoryTypeLabel('unknown' as MemoryEntryType)).toBe('unknown');
  });

  it('maps entry types to zenit-ui badge statuses', () => {
    expect(memoryTypeBadgeStatus('adr')).toBe('info');
    expect(memoryTypeBadgeStatus('api_contract')).toBe('info');
    expect(memoryTypeBadgeStatus('convention')).toBe('success');
    expect(memoryTypeBadgeStatus('gotcha')).toBe('warning');
    expect(memoryTypeBadgeStatus('infra')).toBe('neutral');
    expect(memoryTypeBadgeStatus('snippet')).toBe('neutral');
  });

  it('sorts pinned entries first and newest updatedAt/createdAt descending without mutating input', () => {
    const oldestUnpinned = makeEntry({
      id: 'u-old',
      pinned: false,
      createdAt: '2026-12-01T08:00:00Z',
      updatedAt: '',
    });
    const newestUnpinned = makeEntry({
      id: 'u-new',
      pinned: false,
      createdAt: '2026-12-10T08:00:00Z',
      updatedAt: '2026-12-22T09:00:00Z',
    });
    const olderPinned = makeEntry({
      id: 'p-old',
      pinned: true,
      createdAt: '2026-12-05T08:00:00Z',
      updatedAt: '2026-12-05T08:00:00Z',
    });
    const newerPinned = makeEntry({
      id: 'p-new',
      pinned: true,
      createdAt: '2026-12-06T08:00:00Z',
      updatedAt: '2026-12-25T12:00:00Z',
    });
    const input = [oldestUnpinned, olderPinned, newestUnpinned, newerPinned];
    const sorted = sortMemoryEntries(input);

    expect(sorted.map((e) => e.id)).toEqual(['p-new', 'p-old', 'u-new', 'u-old']);
    expect(input.map((e) => e.id)).toEqual(['u-old', 'p-old', 'u-new', 'p-new']);
  });

  it('replaces an updated entry and re-sorts the list', () => {
    const a = makeEntry({ id: 'a', pinned: false, updatedAt: '2026-12-21T10:00:00Z' });
    const b = makeEntry({ id: 'b', pinned: true, updatedAt: '2026-12-20T10:00:00Z' });
    const updated = { ...a, pinned: true, updatedAt: '2026-12-27T10:00:00Z' };

    const result = replaceMemoryEntrySorted([b, a], updated);
    expect(result.map((e) => e.id)).toEqual(['a', 'b']);
    expect(result[0].pinned).toBe(true);
  });

  it('counts pinned entries and builds header subtitles', () => {
    const list = [
      makeEntry({ id: '1', pinned: true }),
      makeEntry({ id: '2', pinned: false }),
      makeEntry({ id: '3', pinned: true }),
    ];
    expect(countPinnedEntries(list)).toBe(2);
    expect(countPinnedEntries([])).toBe(0);

    expect(buildMemoryHeaderSub(undefined, 0, 0)).toBe(
      'Strukturiertes Langzeit-Wissen (ADRs, Konventionen, Gotchas) und portierbare Projekt-Blueprints',
    );
    expect(buildMemoryHeaderSub('zenit-ops', 3, 2)).toBe(
      'Langzeit-Gedächtnis & dauerhafte Blueprints für zenit-ops (3 Einträge, 2 angepinnt)',
    );
  });

  it('formats valid ISO dates and falls back gracefully for empty or invalid values', () => {
    expect(formatMemoryDate('')).toBe('—');
    expect(formatMemoryDate('not-a-date')).toBe('not-a-date');
    const formatter = new Intl.DateTimeFormat('de-DE', {
      dateStyle: 'short',
      timeStyle: 'short',
      timeZone: 'UTC',
    });
    const formatted = formatMemoryDate('2026-12-27T12:30:00Z', formatter);
    expect(formatted).toContain('27.12.26');
    expect(formatted).toContain('12:30');
  });

  it('splits CSV tags and formats tag arrays', () => {
    expect(splitCsvTags(' backend, security , , api,')).toEqual(['backend', 'security', 'api']);
    expect(splitCsvTags('   ')).toEqual([]);
    expect(formatTagsText(['go', 'angular'])).toBe('go, angular');
    expect(formatTagsText(undefined)).toBe('');
  });

  it('extracts API error messages with safe fallback handling', () => {
    expect(extractMemoryErrorMessage({ error: { error: 'Boom' } }, 'Fallback')).toBe('Boom');
    expect(extractMemoryErrorMessage({ error: { error: '' } }, 'Fallback')).toBe('Fallback');
    expect(extractMemoryErrorMessage({ error: 'plain' }, 'Fallback')).toBe('Fallback');
    expect(extractMemoryErrorMessage(null, 'Fallback')).toBe('Fallback');
    expect(extractMemoryErrorMessage(undefined, 'Fallback')).toBe('Fallback');
  });

  it('builds sanitized blueprint filenames', () => {
    expect(buildBlueprintFilename('Zenit Ops Core!', 'ws-123')).toBe(
      'zenit-ops-core.zenit-project.json',
    );
    expect(buildBlueprintFilename('   !!!   ', 'ws-fallback')).toBe(
      'ws-fallback.zenit-project.json',
    );
  });

  it('validates and parses blueprint JSON payloads', () => {
    expect(parseBlueprintJson('   ')).toEqual({
      ok: false,
      error: 'Bitte zuerst ein Blueprint-JSON einfügen oder eine .json-Datei wählen.',
    });
    expect(parseBlueprintJson('{broken')).toEqual({
      ok: false,
      error: 'Ungültiges JSON-Format im Blueprint.',
    });
    expect(parseBlueprintJson('[]')).toEqual({
      ok: false,
      error: 'Blueprint muss ein gültiges "workspace"-Objekt mit "name" enthalten.',
    });
    expect(parseBlueprintJson('{"workspace":{}}')).toEqual({
      ok: false,
      error: 'Blueprint muss ein gültiges "workspace"-Objekt mit "name" enthalten.',
    });

    const valid = parseBlueprintJson(
      '{"schemaVersion":"1","exportedAt":"2026-12-27T00:00:00Z","workspace":{"name":"Demo","path":"/repo","group":"Core","defaultProvider":"codex","layers":[]}}',
    );
    expect(valid.ok).toBe(true);
    if (valid.ok) {
      expect(valid.blueprint.workspace.name).toBe('Demo');
    }
  });

  it('detects form save keyboard shortcuts accurately', () => {
    expect(isEntryFormSaveShortcut({ ctrlKey: true, metaKey: false, key: 's' })).toBe(true);
    expect(isEntryFormSaveShortcut({ ctrlKey: false, metaKey: true, key: 'S' })).toBe(true);
    expect(isEntryFormSaveShortcut({ ctrlKey: true, metaKey: false, key: 'Enter' })).toBe(true);
    expect(isEntryFormSaveShortcut({ ctrlKey: false, metaKey: false, key: 'Enter' })).toBe(false);
    expect(isEntryFormSaveShortcut({ ctrlKey: true, metaKey: false, key: 'k' })).toBe(false);

    expect(isMetaFormSaveShortcut({ ctrlKey: true, metaKey: false, key: 's' })).toBe(true);
    expect(isMetaFormSaveShortcut({ ctrlKey: false, metaKey: true, key: 'S' })).toBe(true);
    expect(isMetaFormSaveShortcut({ ctrlKey: true, metaKey: false, key: 'Enter' })).toBe(false);
    expect(isMetaFormSaveShortcut({ ctrlKey: false, metaKey: false, key: 's' })).toBe(false);
  });
});
