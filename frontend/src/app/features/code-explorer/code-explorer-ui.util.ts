import { ZBadgeStatus } from 'zenit-ui';
import {
  CodeFilePreview,
  CodeSearchMatch,
  CodeTodoItem,
  LayerConfig,
  TaskPriority,
  Workspace,
} from '../../core/models';

export const PREVIEW_PAGE_SIZE = 400;

export type TodoKindFilter = 'ALL' | 'BUG' | 'FIXME' | 'HACK' | 'TODO';

export type TodoCounts = Record<CodeTodoItem['kind'], number>;

export interface ExtendedCodeFilePreview extends CodeFilePreview {
  startLine?: number;
  totalLines?: number;
}

export interface PreviewTargetMeta {
  file: string;
  layerId: string;
  layerName: string;
}

export interface DevPowerPrompt {
  id: string;
  title: string;
  category: string;
  badgeStatus: ZBadgeStatus;
  icon: string;
  mode: 'round' | 'verifier' | 'chat';
  summary: string;
  prompt: string;
}

export interface TodoTaskPayload {
  title: string;
  description: string;
  priority: TaskPriority;
  targetLayer: string | undefined;
  tags: string[];
}

export const DEV_POWER_PROMPTS: readonly DevPowerPrompt[] = [
  {
    id: 'code-review',
    title: 'Code Review & Diff-Qualität',
    category: 'Qualität',
    badgeStatus: 'info',
    icon: 'rate_review',
    mode: 'verifier',
    summary:
      'Prüft aktuelle Änderungen und Kernmodule auf Lesbarkeit, Typ-Sicherheit, Fehlerbehandlung, Edge-Cases und Projekt-Policies.',
    prompt:
      'Führe ein gründliches Code Review der aktuellen Änderungen (git diff / git status) sowie der betroffenen Module durch. Prüfe Typ-Sicherheit, Fehlerbehandlung, Edge-Cases, Architektur-Konsistenz und Projekt-Policies. Liste konkrete Verbesserungen mit Datei:Zeile auf und behebe offensichtliche Qualitätsmängel direkt.',
  },
  {
    id: 'security-audit',
    title: 'Security & Auth-Audit',
    category: 'Sicherheit',
    badgeStatus: 'danger',
    icon: 'security',
    mode: 'verifier',
    summary:
      'Untersucht Authentifizierung, Autorisierung, Eingabevalidierung, Path-Traversal, Command/SQL-Injection und Secrets-Handling.',
    prompt:
      'Führe ein umfassendes Security- und Auth-Audit durch. Prüfe insbesondere Authentifizierung, Autorisierung, Input-Validierung, Path-Traversal, Command- und SQL-Injection, Secrets-Handling, CORS/CSRF sowie Least-Privilege-Prinzipien. Dokumentiere Risiken nach Schweregrad (mit Datei:Zeile) und schließe kritische Sicherheitslücken direkt.',
  },
  {
    id: 'performance-races',
    title: 'Performance & Race-Condition-Check',
    category: 'Performance',
    badgeStatus: 'warning',
    icon: 'speed',
    mode: 'verifier',
    summary:
      'Analysiert Nebenläufigkeit, Locking/Mutexes, Speicher-/Goroutine-/Subscription-Leaks, N+1-Abfragen und Hot-Paths.',
    prompt:
      'Analysiere die Codebasis gezielt auf Performance-Engpässe und Race Conditions. Prüfe Concurrency, Locks/Mutexes, potenzielle Goroutine-/Memory-/Subscription-Leaks, N+1-Queries, unnötige Re-Renders und blockierende I/O-Pfade. Liefere einen priorisierten Befundbericht mit Datei:Zeile und optimiere eindeutige Bottlenecks direkt.',
  },
  {
    id: 'unit-integration-tests',
    title: 'Unit- & Integration-Tests ergänzen',
    category: 'Tests',
    badgeStatus: 'success',
    icon: 'science',
    mode: 'round',
    summary:
      'Identifiziert ungetestete kritische Pfade und Randfälle, ergänzt wartbare Unit- & Integration-Tests und führt die Testsuite aus.',
    prompt:
      'Identifiziere die wichtigsten ungetesteten oder schwach abgedeckten Codepfade, Fehlerfälle und Randbedingungen. Ergänze saubere, deterministische Unit- und Integration-Tests gemäß Projektkonventionen und führe anschließend Build und vollständige Testsuite aus, bis alle Tests grün sind.',
  },
  {
    id: 'refactoring-clean-code',
    title: 'Refactoring & Clean-Code',
    category: 'Architektur',
    badgeStatus: 'neutral',
    icon: 'cleaning_services',
    mode: 'round',
    summary:
      'Vereinfacht komplexe Funktionen, entfernt Duplikate und toten Code und verbessert Modularität bei unverändertem Verhalten.',
    prompt:
      'Analysiere gewachsene Module auf hohe Komplexität, Code-Duplikate, unklare Benennungen und toten Code. Führe ein gezieltes, sicheres Clean-Code-Refactoring durch, ohne bestehende öffentliche Schnittstellen oder Verhalten ungewollt zu brechen. Verifiziere das Ergebnis mit Build und Tests.',
  },
  {
    id: 'openapi-contracts-sync',
    title: 'OpenAPI / CONTRACTS.md synchronisieren',
    category: 'Contracts',
    badgeStatus: 'info',
    icon: 'api',
    mode: 'round',
    summary:
      'Gleicht Backend-Endpunkte, DTOs und Client-Typen mit OpenAPI / CONTRACTS.md ab und behebt Contract-Drift über Repos hinweg.',
    prompt:
      'Vergleiche die tatsächlich implementierten API-Endpunkte, Request/Response-DTOs, Fehlercodes und Events mit CONTRACTS.md bzw. vorhandenen OpenAPI-Definitionen sowie den konsumierenden Clients (Frontend/Daemon). Behebe Abweichungen (Contract-Drift), aktualisiere CONTRACTS.md vollständig und prüfe Typ- und Build-Kompatibilität.',
  },
];

export function computeHeaderSubtitle(ws: Workspace | null | undefined): string {
  if (!ws) {
    return 'Cross-Repo Code-Suche, TODO / FIXME Radar & 1-Klick Entwickler-Prompts';
  }
  const count = ws.layers?.length ?? 0;
  const repoInfo = count > 0 ? ` (${count} Repos)` : '';
  return `Cross-Repo Code-Suche, TODO-Radar & Dev-Snippets für ${ws.name}${repoInfo}`;
}

export function computePreviewRangeLabel(
  pv: ExtendedCodeFilePreview | null,
  fallbackStartLine: number,
): string {
  if (!pv) return '';
  const start = pv.startLine && pv.startLine > 0 ? pv.startLine : fallbackStartLine;
  if (pv.lines <= 0) {
    return '0 Zeilen';
  }
  const end = start + pv.lines - 1;
  if (pv.totalLines && pv.totalLines > 0) {
    return `Zeilen ${start}–${end} von ${pv.totalLines}`;
  }
  return pv.truncated ? `Zeilen ${start}–${end}+` : `Zeilen ${start}–${end}`;
}

export function formatPreviewContent(
  pv: ExtendedCodeFilePreview | null,
  fallbackStartLine: number,
  highlightLine: number | null,
): string {
  if (!pv || pv.lines === 0) return '';
  const start = pv.startLine && pv.startLine > 0 ? pv.startLine : fallbackStartLine;
  const lines = pv.content.split('\n');
  const maxLineNo = start + lines.length - 1;
  const width = Math.max(3, String(maxLineNo).length);
  return lines
    .map((line, index) => {
      const lineNo = start + index;
      const marker = highlightLine === lineNo ? '>' : ' ';
      const num = String(lineNo).padStart(width, ' ');
      return `${marker} ${num} | ${line}`;
    })
    .join('\n');
}

export function computeInitialPreviewStart(
  highlightLine?: number,
  pageSize: number = PREVIEW_PAGE_SIZE,
): number {
  if (highlightLine && highlightLine > pageSize) {
    return Math.floor((highlightLine - 1) / pageSize) * pageSize + 1;
  }
  return 1;
}

export function computeNextPreviewStart(
  pv: ExtendedCodeFilePreview,
  fallbackStartLine: number,
  pageSize: number = PREVIEW_PAGE_SIZE,
): number {
  const currentStart = pv.startLine && pv.startLine > 0 ? pv.startLine : fallbackStartLine;
  const step = pv.lines > 0 ? pv.lines : pageSize;
  return currentStart + step;
}

export function computeTodoCounts(todos: readonly CodeTodoItem[]): TodoCounts {
  const counts: TodoCounts = { TODO: 0, FIXME: 0, HACK: 0, BUG: 0 };
  for (const item of todos) {
    counts[item.kind] += 1;
  }
  return counts;
}

export function filterTodosByKind(
  todos: readonly CodeTodoItem[],
  kind: TodoKindFilter,
): CodeTodoItem[] {
  if (kind === 'ALL') return [...todos];
  return todos.filter((item) => item.kind === kind);
}

export function toTodoKindFilter(value: string): TodoKindFilter {
  switch (value) {
    case 'BUG':
    case 'FIXME':
    case 'HACK':
    case 'TODO':
      return value;
    default:
      return 'ALL';
  }
}

export function resolveDefaultPromptTarget(layers: readonly LayerConfig[]): {
  promptTarget: string;
  pipelineStartLayer: string;
} {
  if (layers.length > 0) {
    return {
      promptTarget: '__pipeline__',
      pipelineStartLayer: layers.find((l) => l.role === 'backend')?.id ?? layers[0].id,
    };
  }
  return {
    promptTarget: '__workspace__',
    pipelineStartLayer: '',
  };
}

export function computePromptTargetLabel(
  ws: Workspace | null | undefined,
  layers: readonly LayerConfig[],
  promptTarget: string,
  pipelineStartLayer: string,
): string {
  if (!ws) return '—';
  if (promptTarget === '__pipeline__') {
    const start = layers.find((l) => l.id === pipelineStartLayer);
    return start ? `Pipeline (Start: ${start.name})` : 'Multi-Repo Pipeline';
  }
  if (promptTarget === '__workspace__') {
    return `Master-Orchestrator (${ws.name})`;
  }
  const layer = layers.find((l) => l.id === promptTarget);
  return layer ? `Repo-Layer: ${layer.name}` : promptTarget;
}

export function hasWorkspaceLayer(ws: Workspace, layerId: string): boolean {
  return Boolean(layerId && ws.layers?.some((l) => l.id === layerId));
}

export function buildCodeSearchParams(
  query: string,
  layer: string,
  regex: boolean,
  caseSensitive: boolean,
  pathGlob: string,
): URLSearchParams {
  const params = new URLSearchParams();
  params.set('q', query);
  params.set('limit', '100');
  if (layer) {
    params.set('layer', layer);
  }
  if (regex) {
    params.set('regex', 'true');
  }
  if (caseSensitive) {
    params.set('caseSensitive', 'true');
  }
  if (pathGlob) {
    params.set('pathGlob', pathGlob);
  }
  return params;
}

export function buildFilePreviewParams(
  file: string,
  layerId: string,
  startLine: number,
  maxLines: number = PREVIEW_PAGE_SIZE,
): URLSearchParams {
  const params = new URLSearchParams();
  params.set('path', file);
  if (layerId) {
    params.set('layer', layerId);
  }
  params.set('startLine', String(startLine));
  params.set('maxLines', String(maxLines));
  return params;
}

export function buildMatchAgentPrompt(match: CodeSearchMatch, workspaceName: string): string {
  return [
    `Bearbeite die Fundstelle in ${match.file}:${match.line} (${match.layerName || match.layerId || workspaceName}).`,
    `Kontext-Zeile: ${match.text}`,
    'Analysiere den umliegenden Code, setze notwendige Korrekturen oder Verbesserungen sauber um und verifiziere Build & Tests.',
  ].join('\n');
}

export function buildPreviewAgentPrompt(
  pv: CodeFilePreview,
  layerLabel: string,
  workspaceName: string,
  highlightLine: number | null,
): string {
  const location = highlightLine ? `${pv.file}:${highlightLine}` : pv.file;
  return [
    `Prüfe und bearbeite die Datei ${location} (${layerLabel || pv.layerId || workspaceName}).`,
    'Lies die Datei im vollständigen Projektkontext, identifiziere konkrete Verbesserungen oder offene Probleme, setze Änderungen sauber um und führe relevante Tests aus.',
  ].join('\n');
}

export function buildTodoTaskPayload(todo: CodeTodoItem, ws: Workspace): TodoTaskPayload {
  const summary = todo.text.trim();
  const shortSummary = summary.length > 90 ? `${summary.slice(0, 87)}...` : summary;
  const title = shortSummary
    ? `[${todo.kind}] ${shortSummary}`
    : `[${todo.kind}] ${todo.file}:${todo.line}`;
  const description = [
    `Fundstelle: ${todo.file}:${todo.line}`,
    `Repo / Layer: ${todo.layerName || todo.layerId || ws.name}`,
    `Marker: ${todo.kind}`,
    '',
    summary || 'Keine zusätzliche Beschreibung im Code-Kommentar.',
  ].join('\n');

  return {
    title,
    description,
    priority: todoPriority(todo.kind),
    targetLayer: hasWorkspaceLayer(ws, todo.layerId) ? todo.layerId : undefined,
    tags: [todo.kind.toLowerCase()],
  };
}

export function buildTodoFixPrompt(todo: CodeTodoItem, workspaceName: string): string {
  return [
    `Behebe den ${todo.kind}-Marker in ${todo.file}:${todo.line} (${todo.layerName || todo.layerId || workspaceName}).`,
    `Kommentar: ${todo.text}`,
    'Implementiere eine saubere, dauerhafte Lösung, entferne den erledigten Marker und verifiziere Build & Tests.',
  ].join('\n');
}

export function buildPowerPromptText(item: DevPowerPrompt, focus: string): string {
  const trimmed = focus.trim();
  return trimmed
    ? `${item.title}\n\nFokus: ${trimmed}\n\n${item.prompt}`
    : `${item.title}\n\n${item.prompt}`;
}

export function matchKey(match: CodeSearchMatch, index: number): string {
  return `${match.layerId}:${match.file}:${match.line}:${index}`;
}

export function previewKey(layerId: string, file: string): string {
  return `${layerId}:${file}`;
}

export function todoKey(todo: CodeTodoItem, index: number): string {
  return `${todo.layerId}:${todo.file}:${todo.line}:${todo.kind}:${index}`;
}

export function todoIdentity(todo: CodeTodoItem): string {
  return `${todo.layerId}:${todo.file}:${todo.line}:${todo.kind}`;
}

export function todoKindBadgeStatus(kind: CodeTodoItem['kind']): ZBadgeStatus {
  switch (kind) {
    case 'BUG':
    case 'FIXME':
      return 'danger';
    case 'HACK':
      return 'warning';
    default:
      return 'info';
  }
}

export function todoPriority(kind: CodeTodoItem['kind']): TaskPriority {
  switch (kind) {
    case 'BUG':
      return 'critical';
    case 'FIXME':
      return 'high';
    case 'HACK':
      return 'medium';
    default:
      return 'low';
  }
}

export function layerBadgeStatus(layerId: string): ZBadgeStatus {
  if (!layerId) return 'neutral';
  const lower = layerId.toLowerCase();
  if (lower.includes('backend') || lower.includes('api')) return 'info';
  if (lower.includes('frontend') || lower.includes('ui')) return 'success';
  if (lower.includes('daemon') || lower.includes('worker')) return 'warning';
  return 'neutral';
}

export function extractCodeExplorerError(err: unknown, fallback: string): string {
  if (typeof err === 'object' && err !== null && 'error' in err) {
    const outer = (err as { error?: unknown }).error;
    if (typeof outer === 'object' && outer !== null && 'error' in outer) {
      const inner = (outer as { error?: unknown }).error;
      if (typeof inner === 'string') {
        return inner;
      }
    }
  }
  return fallback;
}
