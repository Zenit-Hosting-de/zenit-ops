import type { ZBadgeStatus } from 'zenit-ui';
import { normalizeFavoriteRoute } from './favorites.service';
import type { GlobalSearchHit, UserFavorite } from './models';

export type PaletteCategory =
  | 'Favoriten'
  | 'Freigabe'
  | 'Zuletzt'
  | 'Suche'
  | 'Navigation'
  | 'Workspace'
  | 'Audit'
  | 'Provider'
  | 'Aktion';

export interface PaletteCommand {
  id: string;
  label: string;
  subtitle: string;
  category: PaletteCategory;
  icon: string;
  route?: string;
  keywords: string[];
  badge?: string;
  badgeStatus?: ZBadgeStatus;
  shortcut?: string;
  trackMru?: boolean;
  run: () => void | Promise<void>;
}

export interface SpecialistAuditAction {
  id: 'security-auditor' | 'code-quality' | 'performance-analyst' | 'ui-ux-reviewer' | 'api-architect';
  label: string;
  subtitle: string;
  icon: string;
  badge: string;
  badgeStatus: ZBadgeStatus;
  keywords: string[];
  prompt: string;
}

export interface FilterCommandsOptions {
  recentIds: readonly string[];
  favorites: readonly UserFavorite[];
  liveSearchCommands?: readonly PaletteCommand[];
  onNavigateFavorite?: (route: string) => void;
}

export const MRU_STORAGE_KEY = 'zenit.palette.mru.v1';
export const MAX_MRU_ITEMS = 6;
export const LIVE_SEARCH_DEBOUNCE_MS = 180;
export const THEME_CYCLE = ['dark', 'light', 'contrast', 'system'] as const;
export type ThemeScheme = (typeof THEME_CYCLE)[number];

export const SPECIALIST_AUDIT_ACTIONS: readonly SpecialistAuditAction[] = [
  {
    id: 'security-auditor',
    label: 'Audit: Security-Auditor',
    subtitle: 'OWASP Top 10, Secrets, Auth/Session, SSRF & Injection prüfen',
    icon: 'shield',
    badge: 'AppSec',
    badgeStatus: 'danger',
    keywords: ['audit', 'security', 'sicherheit', 'owasp', 'secrets', 'subagent', 'spezialist'],
    prompt:
      'Führe eine vollständige Sicherheitsanalyse (OWASP Top 10, Secrets, Auth/Session, CORS/CSRF/SSRF, Path-Traversal & Injection) für diesen Workspace durch. Liefere priorisierte Findings (CRITICAL/HIGH/MEDIUM/LOW) mit Datei:Zeile und Fix-Vorschlag.',
  },
  {
    id: 'code-quality',
    label: 'Audit: Code-Qualität',
    subtitle: 'Komplexität, Duplikate, Architektur-Zyklen & Fehlerbehandlung prüfen',
    icon: 'verified',
    badge: 'Quality',
    badgeStatus: 'info',
    keywords: ['audit', 'code', 'quality', 'qualität', 'refactor', 'duplikate', 'subagent'],
    prompt:
      'Analysiere Code-Qualität, zyklomatische Komplexität, Duplikate/Clones, Architektur-Zyklen, Dead Code und Fehlerbehandlung in diesem Workspace. Liefere konkrete Refactoring-Prioritäten mit Datei:Zeile.',
  },
  {
    id: 'performance-analyst',
    label: 'Audit: Performance-Analyst',
    subtitle: 'Hotspots, Latenz, Memory & Bundle-Größe identifizieren',
    icon: 'speed',
    badge: 'Perf',
    badgeStatus: 'warning',
    keywords: ['audit', 'performance', 'latenz', 'memory', 'bundle', 'speed', 'subagent'],
    prompt:
      'Identifiziere Performance-Engpässe, N+1-Abfragen, unnötige Re-Renders, Speicher-Hotspots und Build-/Bundle-Bremsen. Liefere messbare Optimierungsvorschläge mit Datei:Zeile.',
  },
  {
    id: 'ui-ux-reviewer',
    label: 'Audit: UI/UX-Review',
    subtitle: 'Barrierefreiheit (A11y), Kontrast, Layout & Token-Konsistenz prüfen',
    icon: 'palette',
    badge: 'UI/UX',
    badgeStatus: 'success',
    keywords: ['audit', 'ui', 'ux', 'a11y', 'barrierefreiheit', 'design', 'subagent'],
    prompt:
      'Prüfe die Benutzeroberfläche auf Barrierefreiheit (A11y), Responsive-Verhalten, klare visuelle Hierarchie, Design-Token-Konsistenz und Bedienbarkeit. Nenne konkrete UI-Verbesserungen mit Datei:Zeile.',
  },
  {
    id: 'api-architect',
    label: 'Audit: API-Architekt',
    subtitle: 'Backend-Routen, Contract-Drift, Fehlercodes & Schema-Hygiene prüfen',
    icon: 'api',
    badge: 'API',
    badgeStatus: 'info',
    keywords: ['audit', 'api', 'contracts', 'drift', 'endpoints', 'schema', 'subagent'],
    prompt:
      'Prüfe alle Backend-Routen, Frontend-API-Aufrufe, Contract-Drift, Fehlercodes, Validierung und Rückwärtskompatibilität. Liefere konkrete Schnittstellen-Findings mit Datei:Zeile.',
  },
];

export function fuzzySubsequenceScore(haystack: string, needle: string): number {
  let hIdx = 0;
  let consecutive = 0;
  let score = 0;

  for (let nIdx = 0; nIdx < needle.length; nIdx++) {
    const ch = needle[nIdx];
    if (ch === ' ') {
      continue;
    }
    const found = haystack.indexOf(ch, hIdx);
    if (found === -1) {
      return 0;
    }
    if (found === hIdx) {
      consecutive += 1;
      score += 15 + consecutive * 5;
    } else {
      consecutive = 0;
      score += 10;
    }
    hIdx = found + 1;
  }
  return score;
}

export function scorePaletteCommand(cmd: PaletteCommand, query: string): number {
  const q = query.trim().toLowerCase();
  if (!q) return 0;

  const label = cmd.label.toLowerCase();
  const subtitle = cmd.subtitle.toLowerCase();
  const category = cmd.category.toLowerCase();
  const keywords = cmd.keywords.join(' ').toLowerCase();

  if (label === q) return 1000;
  if (label.startsWith(q)) return 800;
  if (label.includes(q)) return 600;
  if (keywords.includes(q)) return 450;
  if (subtitle.includes(q) || category.includes(q)) return 300;

  const haystack = `${label} ${keywords} ${subtitle} ${category}`;
  return fuzzySubsequenceScore(haystack, q);
}

export function filterAndRankCommands(
  commands: readonly PaletteCommand[],
  query: string,
  options: FilterCommandsOptions,
): PaletteCommand[] {
  const q = query.trim().toLowerCase();

  if (!q) {
    const byId = new Map(commands.map((c) => [c.id, c]));
    const byRoute = new Map<string, PaletteCommand>();
    for (const c of commands) {
      if (c.route) {
        const norm = normalizeFavoriteRoute(c.route);
        if (norm && !byRoute.has(norm)) {
          byRoute.set(norm, c);
        }
      }
    }
    const seen = new Set<string>();

    const favoriteItems: PaletteCommand[] = [];
    for (const fav of options.favorites) {
      const refId = (fav.refId || '').trim();
      const favRoute = normalizeFavoriteRoute(fav.route);
      const found =
        (refId ? byId.get(refId) : undefined) ??
        (fav.kind === 'route' && favRoute ? byRoute.get(favRoute) : undefined);
      if (found && !seen.has(found.id)) {
        seen.add(found.id);
        favoriteItems.push({
          ...found,
          category: 'Favoriten',
        });
      } else if (!found && fav.route) {
        const syntheticId = `fav-${fav.id}`;
        if (!seen.has(syntheticId)) {
          seen.add(syntheticId);
          const route = fav.route;
          favoriteItems.push({
            id: syntheticId,
            label: fav.label,
            subtitle: fav.subtitle || route,
            category: 'Favoriten',
            icon: fav.icon || 'star',
            route,
            keywords: ['favorit', fav.label, fav.subtitle ?? '', route],
            trackMru: false,
            run: () => {
              options.onNavigateFavorite?.(route);
            },
          });
        }
      }
    }

    const urgent = commands.filter((c) => c.category === 'Freigabe' && !seen.has(c.id));
    for (const item of urgent) {
      seen.add(item.id);
    }

    const mruItems: PaletteCommand[] = [];
    for (const id of options.recentIds) {
      if (seen.has(id)) continue;
      const found = byId.get(id);
      if (found) {
        seen.add(id);
        mruItems.push({
          ...found,
          category: 'Zuletzt',
        });
      }
    }
    const rest = commands.filter((c) => !seen.has(c.id));
    return [...favoriteItems, ...urgent, ...mruItems, ...rest];
  }

  const scored: Array<{ cmd: PaletteCommand; score: number }> = [];
  for (const cmd of commands) {
    const score = scorePaletteCommand(cmd, q);
    if (score > 0) {
      scored.push({ cmd, score });
    }
  }
  scored.sort((a, b) => b.score - a.score);
  const localMatches = scored.map((entry) => entry.cmd);
  const liveMatches = options.liveSearchCommands ?? [];
  return [...localMatches, ...liveMatches];
}

export function getFavoriteSectionEndIndex(commands: readonly PaletteCommand[]): number {
  let lastIdx = -1;
  for (let i = 0; i < commands.length; i++) {
    if (commands[i].category === 'Favoriten') {
      lastIdx = i;
    } else {
      break;
    }
  }
  return lastIdx >= 0 && lastIdx < commands.length - 1 ? lastIdx : -1;
}

export function getActiveOptionId(commandCount: number, activeIndex: number): string | null {
  if (commandCount === 0) {
    return null;
  }
  const idx = Math.min(Math.max(0, activeIndex), commandCount - 1);
  return `cp-opt-${idx}`;
}

export function canFavoriteCommand(cmd: PaletteCommand): boolean {
  return cmd.category !== 'Freigabe' && cmd.category !== 'Suche';
}

export function findFavoriteForCommand(
  favorites: readonly UserFavorite[],
  cmd: PaletteCommand,
): UserFavorite | undefined {
  const cmdRoute = cmd.route ? normalizeFavoriteRoute(cmd.route) : '';
  return favorites.find(
    (f) =>
      f.refId === cmd.id ||
      `fav-${f.id}` === cmd.id ||
      (Boolean(cmdRoute) &&
        f.kind === 'route' &&
        normalizeFavoriteRoute(f.route) === cmdRoute),
  );
}

export function favoriteKindForCommand(cmd: PaletteCommand): UserFavorite['kind'] {
  if (cmd.id.startsWith('ws-')) return 'workspace';
  if (cmd.id.startsWith('audit-')) return 'agent';
  return 'route';
}

export function searchHitIcon(hit: GlobalSearchHit): string {
  if (hit.icon) return hit.icon;
  switch (hit.kind) {
    case 'workspace':
      return 'folder_open';
    case 'task':
      return 'view_kanban';
    case 'pipeline':
      return 'alt_route';
    case 'subagent':
      return 'smart_toy';
    case 'symbol':
    case 'file':
      return 'code';
    case 'route':
      return 'api';
    case 'template':
      return 'bookmark';
    case 'memory':
      return 'psychology';
    case 'service':
      return 'dns';
    default:
      return 'search';
  }
}

export function searchKindLabel(kind: string): string {
  switch (kind) {
    case 'workspace':
      return 'Workspace';
    case 'task':
      return 'Task';
    case 'pipeline':
      return 'Pipeline';
    case 'subagent':
      return 'Subagent';
    case 'symbol':
      return 'Symbol';
    case 'file':
      return 'Datei';
    case 'route':
      return 'API-Route';
    case 'template':
      return 'Vorlage';
    case 'memory':
      return 'Speicher';
    case 'service':
      return 'Service';
    default:
      return 'Treffer';
  }
}

export function searchKindBadgeStatus(kind: string): ZBadgeStatus {
  switch (kind) {
    case 'pipeline':
    case 'route':
      return 'info';
    case 'workspace':
    case 'subagent':
      return 'success';
    case 'task':
      return 'warning';
    default:
      return 'neutral';
  }
}

export function nextThemeScheme(currentScheme: string): ThemeScheme {
  const idx = THEME_CYCLE.indexOf(currentScheme as ThemeScheme);
  return THEME_CYCLE[(idx + 1) % THEME_CYCLE.length];
}

export function schemeLabel(scheme: string): string {
  switch (scheme) {
    case 'light':
      return 'Hell';
    case 'contrast':
      return 'Kontrast';
    case 'system':
      return 'System';
    default:
      return 'Dunkel';
  }
}

export function schemeIcon(scheme: string): string {
  switch (scheme) {
    case 'light':
      return 'light_mode';
    case 'contrast':
      return 'contrast';
    case 'system':
      return 'brightness_auto';
    default:
      return 'dark_mode';
  }
}

export function updateMruIds(
  currentIds: readonly string[],
  id: string,
  maxItems = MAX_MRU_ITEMS,
): string[] {
  return [id, ...currentIds.filter((x) => x !== id)].slice(0, maxItems);
}

export function parseMruIds(raw: string | null, maxItems = MAX_MRU_ITEMS): string[] {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw) as unknown;
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((x): x is string => typeof x === 'string').slice(0, maxItems);
  } catch {
    return [];
  }
}
