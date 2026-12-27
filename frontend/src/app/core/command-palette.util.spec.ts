import { describe, expect, it, vi } from 'vitest';
import {
  MAX_MRU_ITEMS,
  SPECIALIST_AUDIT_ACTIONS,
  THEME_CYCLE,
  canFavoriteCommand,
  favoriteKindForCommand,
  filterAndRankCommands,
  findFavoriteForCommand,
  fuzzySubsequenceScore,
  getActiveOptionId,
  getFavoriteSectionEndIndex,
  nextThemeScheme,
  parseMruIds,
  schemeIcon,
  schemeLabel,
  scorePaletteCommand,
  searchHitIcon,
  searchKindBadgeStatus,
  searchKindLabel,
  updateMruIds,
  type PaletteCommand,
} from './command-palette.util';
import type { GlobalSearchHit, UserFavorite } from './models';

function makeCommand(overrides: Partial<PaletteCommand> & Pick<PaletteCommand, 'id' | 'label'>): PaletteCommand {
  return {
    subtitle: 'Beschreibung',
    category: 'Navigation',
    icon: 'dashboard',
    keywords: [],
    run: () => undefined,
    ...overrides,
  };
}

function makeHit(overrides: Partial<GlobalSearchHit> & Pick<GlobalSearchHit, 'kind'>): GlobalSearchHit {
  return {
    id: 'hit-1',
    title: 'Treffer',
    route: '/cockpit',
    ...overrides,
  };
}

describe('command-palette.util', () => {
  describe('fuzzySubsequenceScore', () => {
    it('scores consecutive character matches higher than scattered matches', () => {
      const consecutive = fuzzySubsequenceScore('cockpit', 'coc');
      const scattered = fuzzySubsequenceScore('x-c-x-o-x-c', 'coc');

      expect(consecutive).toBeGreaterThan(scattered);
      expect(consecutive).toBe(20 + 25 + 30);
      expect(scattered).toBe(10 + 10 + 10);
    });

    it('ignores spaces in the needle and returns zero for empty or whitespace-only needles', () => {
      expect(fuzzySubsequenceScore('git studio', '')).toBe(0);
      expect(fuzzySubsequenceScore('git studio', '   ')).toBe(0);
      expect(fuzzySubsequenceScore('git studio', 'g s')).toBeGreaterThan(0);
    });

    it('returns zero when characters are missing or out of order', () => {
      expect(fuzzySubsequenceScore('pipelines', 'px')).toBe(0);
      expect(fuzzySubsequenceScore('pipelines', 'sp')).toBe(0);
    });
  });

  describe('scorePaletteCommand', () => {
    const cmd = makeCommand({
      id: 'nav-pipelines',
      label: 'Pipelines',
      subtitle: 'Workflow-Ebenen & Freigaben',
      category: 'Navigation',
      keywords: ['workflow', 'approval', 'layers'],
    });

    it('applies exact, prefix, substring, keyword, subtitle, category, and fuzzy tiers', () => {
      expect(scorePaletteCommand(cmd, 'pipelines')).toBe(1000);
      expect(scorePaletteCommand(cmd, 'pipe')).toBe(800);
      expect(scorePaletteCommand(cmd, 'line')).toBe(600);
      expect(scorePaletteCommand(cmd, 'approval')).toBe(450);
      expect(scorePaletteCommand(cmd, 'freigaben')).toBe(300);
      expect(scorePaletteCommand(cmd, 'navigation')).toBe(300);

      const fuzzy = scorePaletteCommand(cmd, 'pplns');
      expect(fuzzy).toBeGreaterThan(0);
      expect(fuzzy).toBeLessThan(300);
    });

    it('normalizes case and surrounding whitespace and returns zero for blank or unmatched queries', () => {
      expect(scorePaletteCommand(cmd, '  PIPELINES  ')).toBe(1000);
      expect(scorePaletteCommand(cmd, '   ')).toBe(0);
      expect(scorePaletteCommand(cmd, 'zzz-no-match')).toBe(0);
    });
  });

  describe('filterAndRankCommands', () => {
    const cockpit = makeCommand({
      id: 'nav-cockpit',
      label: 'Projekt-Cockpit',
      route: '/cockpit',
      keywords: ['start', 'home'],
    });
    const pipelines = makeCommand({
      id: 'nav-pipelines',
      label: 'Pipelines',
      route: '/pipelines',
      keywords: ['workflow'],
    });
    const approval = makeCommand({
      id: 'approval-1',
      label: 'Freigabe prüfen',
      category: 'Freigabe',
      keywords: ['approval'],
    });
    const settings = makeCommand({
      id: 'nav-providers',
      label: 'Provider',
      route: '/providers',
      keywords: ['doctor'],
    });
    const wsCmd = makeCommand({
      id: 'ws-alpha',
      label: 'Workspace Alpha',
      category: 'Workspace',
      keywords: ['alpha'],
    });
    const all = [cockpit, pipelines, approval, settings, wsCmd];

    it('orders empty-query results as Favoriten, Freigabe, Zuletzt, then remaining commands', () => {
      const favorites: UserFavorite[] = [
        {
          id: 'f1',
          kind: 'route',
          refId: 'nav-providers',
          route: '/providers',
          label: 'Provider',
        },
        {
          id: 'f2',
          kind: 'route',
          route: '/cockpit/',
          label: 'Cockpit Trailing Slash',
        },
      ];

      const result = filterAndRankCommands(all, '   ', {
        favorites,
        recentIds: ['missing-id', 'ws-alpha', 'nav-providers', 'approval-1'],
      });

      expect(result.map((c) => c.id)).toEqual([
        'nav-providers',
        'nav-cockpit',
        'approval-1',
        'ws-alpha',
        'nav-pipelines',
      ]);
      expect(result[0].category).toBe('Favoriten');
      expect(result[1].category).toBe('Favoriten');
      expect(result[2].category).toBe('Freigabe');
      expect(result[3].category).toBe('Zuletzt');
      expect(result[4].category).toBe('Navigation');
    });

    it('creates synthetic entries for unmatched route favorites and invokes onNavigateFavorite', () => {
      const onNavigateFavorite = vi.fn();
      const favorites: UserFavorite[] = [
        {
          id: 'custom-1',
          kind: 'route',
          route: '/custom-view',
          label: 'Eigene Ansicht',
        },
        {
          id: 'custom-1',
          kind: 'route',
          route: '/custom-view',
          label: 'Duplikat',
        },
        {
          id: 'no-route',
          kind: 'workspace',
          refId: 'unknown-ws',
          label: 'Ohne Route',
        },
      ];

      const result = filterAndRankCommands([cockpit], '', {
        favorites,
        recentIds: [],
        onNavigateFavorite,
      });

      expect(result.map((c) => c.id)).toEqual(['fav-custom-1', 'nav-cockpit']);
      expect(result[0].category).toBe('Favoriten');
      expect(result[0].icon).toBe('star');
      expect(result[0].subtitle).toBe('/custom-view');
      expect(result[0].trackMru).toBe(false);

      void result[0].run();
      expect(onNavigateFavorite).toHaveBeenCalledWith('/custom-view');
    });

    it('ranks local matches descending by score, preserves ties, and appends live search commands', () => {
      const tieA = makeCommand({ id: 'a', label: 'Alpha', keywords: ['shared'] });
      const tieB = makeCommand({ id: 'b', label: 'Beta', keywords: ['shared'] });
      const exact = makeCommand({ id: 'c', label: 'shared' });
      const prefix = makeCommand({ id: 'd', label: 'shared-view' });
      const liveHit = makeCommand({
        id: 'live-hit-task-1',
        label: 'Live Task',
        category: 'Suche',
      });

      const result = filterAndRankCommands([tieA, prefix, tieB, exact, pipelines], 'SHARED', {
        favorites: [],
        recentIds: ['a'],
        liveSearchCommands: [liveHit],
      });

      expect(result.map((c) => c.id)).toEqual(['c', 'd', 'a', 'b', 'live-hit-task-1']);
    });
  });

  describe('getFavoriteSectionEndIndex', () => {
    it('returns the last index of the leading Favoriten block when more commands follow', () => {
      const list = [
        makeCommand({ id: '1', label: 'One', category: 'Favoriten' }),
        makeCommand({ id: '2', label: 'Two', category: 'Favoriten' }),
        makeCommand({ id: '3', label: 'Three', category: 'Navigation' }),
        makeCommand({ id: '4', label: 'Four', category: 'Favoriten' }),
      ];

      expect(getFavoriteSectionEndIndex(list)).toBe(1);
    });

    it('returns -1 when empty, without leading favorites, or when all items are favorites', () => {
      expect(getFavoriteSectionEndIndex([])).toBe(-1);
      expect(getFavoriteSectionEndIndex([makeCommand({ id: '1', label: 'One' })])).toBe(-1);
      expect(
        getFavoriteSectionEndIndex([makeCommand({ id: '1', label: 'One', category: 'Favoriten' })]),
      ).toBe(-1);
    });
  });

  describe('getActiveOptionId', () => {
    it('returns null when empty and clamps index within valid bounds', () => {
      expect(getActiveOptionId(0, 0)).toBeNull();
      expect(getActiveOptionId(3, -5)).toBe('cp-opt-0');
      expect(getActiveOptionId(3, 1)).toBe('cp-opt-1');
      expect(getActiveOptionId(3, 99)).toBe('cp-opt-2');
    });
  });

  describe('favorite helpers', () => {
    const favorites: UserFavorite[] = [
      { id: 'f1', kind: 'workspace', refId: 'ws-1', label: 'WS 1' },
      { id: 'f2', kind: 'route', refId: 'nav-code', route: '/code/', label: 'Code' },
      { id: 'f3', kind: 'route', route: '/custom', label: 'Custom' },
      { id: 'f4', kind: 'pipeline', refId: 'pipe-1', route: '/pipelines', label: 'Pipeline' },
    ];

    it('determines which commands can be favorited', () => {
      expect(canFavoriteCommand(makeCommand({ id: '1', label: 'Nav', category: 'Navigation' }))).toBe(true);
      expect(canFavoriteCommand(makeCommand({ id: '2', label: 'WS', category: 'Workspace' }))).toBe(true);
      expect(canFavoriteCommand(makeCommand({ id: '3', label: 'Approval', category: 'Freigabe' }))).toBe(false);
      expect(canFavoriteCommand(makeCommand({ id: '4', label: 'Hit', category: 'Suche' }))).toBe(false);
    });

    it('matches favorites by refId, synthetic fav-id, and normalized route for route favorites only', () => {
      expect(findFavoriteForCommand(favorites, makeCommand({ id: 'ws-1', label: 'WS' }))?.id).toBe('f1');
      expect(findFavoriteForCommand(favorites, makeCommand({ id: 'fav-f3', label: 'Custom' }))?.id).toBe('f3');
      expect(
        findFavoriteForCommand(favorites, makeCommand({ id: 'other', label: 'Code', route: '/code' }))?.id,
      ).toBe('f2');
      expect(
        findFavoriteForCommand(favorites, makeCommand({ id: 'nav-pipe', label: 'Pipe', route: '/pipelines' })),
      ).toBeUndefined();
    });

    it('maps command id prefixes to UserFavorite kind', () => {
      expect(favoriteKindForCommand(makeCommand({ id: 'ws-42', label: 'WS' }))).toBe('workspace');
      expect(favoriteKindForCommand(makeCommand({ id: 'audit-security-auditor', label: 'Audit' }))).toBe('agent');
      expect(favoriteKindForCommand(makeCommand({ id: 'nav-cockpit', label: 'Cockpit' }))).toBe('route');
    });
  });

  describe('search presentation helpers', () => {
    it('prefers explicit icon and falls back by kind', () => {
      expect(searchHitIcon(makeHit({ kind: 'task', icon: 'star' }))).toBe('star');
      expect(searchHitIcon(makeHit({ kind: 'workspace' }))).toBe('folder_open');
      expect(searchHitIcon(makeHit({ kind: 'task' }))).toBe('view_kanban');
      expect(searchHitIcon(makeHit({ kind: 'pipeline' }))).toBe('alt_route');
      expect(searchHitIcon(makeHit({ kind: 'subagent' }))).toBe('smart_toy');
      expect(searchHitIcon(makeHit({ kind: 'symbol' }))).toBe('code');
      expect(searchHitIcon(makeHit({ kind: 'file' }))).toBe('code');
      expect(searchHitIcon(makeHit({ kind: 'route' }))).toBe('api');
      expect(searchHitIcon(makeHit({ kind: 'template' }))).toBe('bookmark');
      expect(searchHitIcon(makeHit({ kind: 'memory' }))).toBe('psychology');
      expect(searchHitIcon(makeHit({ kind: 'service' }))).toBe('dns');
      expect(searchHitIcon(makeHit({ kind: 'unknown' }))).toBe('search');
    });

    it('returns German labels and badge statuses for search kinds', () => {
      expect(searchKindLabel('workspace')).toBe('Workspace');
      expect(searchKindLabel('file')).toBe('Datei');
      expect(searchKindLabel('route')).toBe('API-Route');
      expect(searchKindLabel('template')).toBe('Vorlage');
      expect(searchKindLabel('memory')).toBe('Speicher');
      expect(searchKindLabel('other')).toBe('Treffer');

      expect(searchKindBadgeStatus('pipeline')).toBe('info');
      expect(searchKindBadgeStatus('route')).toBe('info');
      expect(searchKindBadgeStatus('workspace')).toBe('success');
      expect(searchKindBadgeStatus('subagent')).toBe('success');
      expect(searchKindBadgeStatus('task')).toBe('warning');
      expect(searchKindBadgeStatus('file')).toBe('neutral');
    });
  });

  describe('theme scheme helpers', () => {
    it('cycles through THEME_CYCLE and wraps unknown schemes back to dark', () => {
      expect(THEME_CYCLE).toEqual(['dark', 'light', 'contrast', 'system']);
      expect(nextThemeScheme('dark')).toBe('light');
      expect(nextThemeScheme('light')).toBe('contrast');
      expect(nextThemeScheme('contrast')).toBe('system');
      expect(nextThemeScheme('system')).toBe('dark');
      expect(nextThemeScheme('unknown')).toBe('dark');
    });

    it('returns expected labels and icons for each scheme', () => {
      expect(schemeLabel('light')).toBe('Hell');
      expect(schemeLabel('contrast')).toBe('Kontrast');
      expect(schemeLabel('system')).toBe('System');
      expect(schemeLabel('dark')).toBe('Dunkel');
      expect(schemeLabel('other')).toBe('Dunkel');

      expect(schemeIcon('light')).toBe('light_mode');
      expect(schemeIcon('contrast')).toBe('contrast');
      expect(schemeIcon('system')).toBe('brightness_auto');
      expect(schemeIcon('dark')).toBe('dark_mode');
      expect(schemeIcon('other')).toBe('dark_mode');
    });
  });

  describe('MRU helpers', () => {
    it('prepends, deduplicates, and caps MRU entries', () => {
      const next = updateMruIds(['a', 'b', 'c', 'd', 'e', 'f'], 'c');
      expect(next).toEqual(['c', 'a', 'b', 'd', 'e', 'f']);

      const capped = updateMruIds(['a', 'b', 'c', 'd', 'e', 'f'], 'g');
      expect(capped).toHaveLength(MAX_MRU_ITEMS);
      expect(capped).toEqual(['g', 'a', 'b', 'c', 'd', 'e']);
    });

    it('parses valid string arrays safely and ignores malformed payloads', () => {
      expect(parseMruIds(null)).toEqual([]);
      expect(parseMruIds('{invalid')).toEqual([]);
      expect(parseMruIds('{"a":1}')).toEqual([]);
      expect(parseMruIds(JSON.stringify(['a', 123, null, 'b', 'c', 'd', 'e', 'f', 'g']))).toEqual([
        'a',
        'b',
        'c',
        'd',
        'e',
        'f',
      ]);
    });
  });

  describe('SPECIALIST_AUDIT_ACTIONS', () => {
    it('defines five unique specialists with prompts and keywords', () => {
      expect(SPECIALIST_AUDIT_ACTIONS).toHaveLength(5);
      const ids = new Set(SPECIALIST_AUDIT_ACTIONS.map((a) => a.id));
      expect(ids.size).toBe(5);
      for (const action of SPECIALIST_AUDIT_ACTIONS) {
        expect(action.prompt.length).toBeGreaterThan(20);
        expect(action.keywords.length).toBeGreaterThan(0);
      }
    });
  });
});
