import { ZBadgeStatus } from 'zenit-ui';
import { MemoryEntry, MemoryEntryType, ProjectBlueprint } from '../../core/models';

export interface MemoryTypeOption {
  readonly value: MemoryEntryType;
  readonly label: string;
}

export type BlueprintParseResult =
  | { readonly ok: true; readonly blueprint: ProjectBlueprint }
  | { readonly ok: false; readonly error: string };

export const MEMORY_TYPE_LABELS: Readonly<Record<MemoryEntryType, string>> = {
  adr: 'ADR',
  convention: 'Konvention',
  gotcha: 'Gotcha',
  api_contract: 'API-Contract',
  infra: 'Infrastruktur',
  snippet: 'Snippet',
};

export const MEMORY_TYPE_OPTIONS: readonly MemoryTypeOption[] = [
  { value: 'adr', label: 'ADR (Architektur-Entscheidung)' },
  { value: 'convention', label: 'Konvention' },
  { value: 'gotcha', label: 'Gotcha / Falle' },
  { value: 'api_contract', label: 'API-Contract' },
  { value: 'infra', label: 'Infrastruktur' },
  { value: 'snippet', label: 'Snippet' },
];

const DEFAULT_MEMORY_HEADER_SUB =
  'Strukturiertes Langzeit-Wissen (ADRs, Konventionen, Gotchas) und portierbare Projekt-Blueprints';

const DEFAULT_MEMORY_DATE_FORMATTER = new Intl.DateTimeFormat('de-DE', {
  dateStyle: 'short',
  timeStyle: 'short',
});

export function memoryTypeLabel(type: MemoryEntryType): string {
  return MEMORY_TYPE_LABELS[type] ?? type;
}

export function memoryTypeBadgeStatus(type: MemoryEntryType): ZBadgeStatus {
  switch (type) {
    case 'adr':
    case 'api_contract':
      return 'info';
    case 'convention':
      return 'success';
    case 'gotcha':
      return 'warning';
    case 'infra':
    case 'snippet':
    default:
      return 'neutral';
  }
}

export function sortMemoryEntries(entries: readonly MemoryEntry[]): MemoryEntry[] {
  return [...entries].sort((a, b) => {
    if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
    return (b.updatedAt || b.createdAt).localeCompare(a.updatedAt || a.createdAt);
  });
}

export function replaceMemoryEntrySorted(
  entries: readonly MemoryEntry[],
  updated: MemoryEntry,
): MemoryEntry[] {
  return sortMemoryEntries(entries.map((item) => (item.id === updated.id ? updated : item)));
}

export function countPinnedEntries(entries: readonly MemoryEntry[]): number {
  return entries.reduce((count, entry) => (entry.pinned ? count + 1 : count), 0);
}

export function buildMemoryHeaderSub(
  workspaceName: string | null | undefined,
  totalCount: number,
  pinnedCount: number,
): string {
  if (!workspaceName) {
    return DEFAULT_MEMORY_HEADER_SUB;
  }
  return `Langzeit-Gedächtnis & dauerhafte Blueprints für ${workspaceName} (${totalCount} Einträge, ${pinnedCount} angepinnt)`;
}

export function formatMemoryDate(
  iso: string,
  formatter: Intl.DateTimeFormat = DEFAULT_MEMORY_DATE_FORMATTER,
): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return formatter.format(d);
}

export function splitCsvTags(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

export function formatTagsText(tags?: readonly string[]): string {
  return (tags ?? []).join(', ');
}

export function extractMemoryErrorMessage(err: unknown, fallback: string): string {
  if (typeof err !== 'object' || err === null) return fallback;
  const outer = (err as { error?: unknown }).error;
  if (typeof outer !== 'object' || outer === null) return fallback;
  const msg = (outer as { error?: unknown }).error;
  return typeof msg === 'string' && msg.length > 0 ? msg : fallback;
}

export function buildBlueprintFilename(workspaceName: string, workspaceId: string): string {
  const slug =
    workspaceName
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-|-$/g, '') || workspaceId;
  return `${slug}.zenit-project.json`;
}

export function parseBlueprintJson(rawText: string): BlueprintParseResult {
  const raw = rawText.trim();
  if (!raw) {
    return {
      ok: false,
      error: 'Bitte zuerst ein Blueprint-JSON einfügen oder eine .json-Datei wählen.',
    };
  }

  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { ok: false, error: 'Ungültiges JSON-Format im Blueprint.' };
  }

  if (
    !parsed ||
    typeof parsed !== 'object' ||
    Array.isArray(parsed) ||
    !(parsed as ProjectBlueprint).workspace?.name
  ) {
    return {
      ok: false,
      error: 'Blueprint muss ein gültiges "workspace"-Objekt mit "name" enthalten.',
    };
  }

  return { ok: true, blueprint: parsed as ProjectBlueprint };
}

export function isEntryFormSaveShortcut(
  event: Pick<KeyboardEvent, 'ctrlKey' | 'metaKey' | 'key'>,
): boolean {
  if (!(event.ctrlKey || event.metaKey)) return false;
  const key = event.key.toLowerCase();
  return key === 's' || event.key === 'Enter';
}

export function isMetaFormSaveShortcut(
  event: Pick<KeyboardEvent, 'ctrlKey' | 'metaKey' | 'key'>,
): boolean {
  return (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's';
}
