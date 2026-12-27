import { describe, expect, it } from 'vitest';
import type { DetectedForgeRepo } from '../../core/forge.models';
import type { LayerConfig } from '../../core/pipelines.models';
import {
  buildReleaseLayerOptions,
  parseReleaseQueryParams,
  resolveActiveDetectedRepo,
  resolveDetectedLayerId,
  resolveInitialLayerId,
} from './releases-ui.util';

function makeDetectedRepo(overrides: Partial<DetectedForgeRepo> = {}): DetectedForgeRepo {
  return {
    repoPath: '/repos/app',
    detected: true,
    hasAuth: true,
    ...overrides,
  };
}

function makeLayer(
  overrides: Partial<Pick<LayerConfig, 'id' | 'name' | 'role'>> = {},
): Pick<LayerConfig, 'id' | 'name' | 'role'> {
  return {
    id: 'backend',
    name: 'Backend',
    ...overrides,
  };
}

describe('parseReleaseQueryParams', () => {
  it('trims layerId and tag values', () => {
    const params: Record<string, string | null> = {
      layerId: '  api  ',
      tag: ' v1.2.3 ',
    };

    expect(parseReleaseQueryParams((name) => params[name])).toEqual({
      layerId: 'api',
      tag: 'v1.2.3',
    });
  });

  it('returns empty strings for missing or whitespace-only params', () => {
    const params: Record<string, string | null | undefined> = {
      layerId: '   ',
      tag: null,
    };

    expect(parseReleaseQueryParams((name) => params[name])).toEqual({
      layerId: '',
      tag: '',
    });
    expect(parseReleaseQueryParams(() => undefined)).toEqual({
      layerId: '',
      tag: '',
    });
  });

  it('handles partial query params independently', () => {
    expect(parseReleaseQueryParams((name) => (name === 'tag' ? 'v2.0.0' : null))).toEqual({
      layerId: '',
      tag: 'v2.0.0',
    });
  });
});

describe('buildReleaseLayerOptions', () => {
  it('formats workspace layers with and without roles', () => {
    const layers = [
      makeLayer({ id: 'api', name: 'API', role: 'backend' }),
      makeLayer({ id: 'web', name: 'Web', role: undefined }),
    ];
    const detected = [
      makeDetectedRepo({ layerId: 'other-1', layerName: 'Other 1' }),
      makeDetectedRepo({ layerId: 'other-2', layerName: 'Other 2' }),
    ];

    expect(buildReleaseLayerOptions(layers, detected)).toEqual([
      { id: 'api', label: 'API (backend)' },
      { id: 'web', label: 'Web' },
    ]);
  });

  it('falls back to detected repos when multiple repos exist and no workspace layers are configured', () => {
    const detected = [
      makeDetectedRepo({
        layerId: 'l1',
        layerName: 'Service A',
        fullPath: 'org/service-a',
        repoPath: '/repos/a',
      }),
      makeDetectedRepo({
        layerId: 'l2',
        fullPath: 'org/service-b',
        repoPath: '/repos/b',
      }),
      makeDetectedRepo({
        fullPath: 'org/service-c',
        repoPath: '/repos/c',
      }),
      makeDetectedRepo({
        repoPath: '/repos/d',
      }),
    ];

    expect(buildReleaseLayerOptions([], detected)).toEqual([
      { id: 'l1', label: 'Service A' },
      { id: 'l2', label: 'l2' },
      { id: '', label: 'org/service-c' },
      { id: '', label: '/repos/d' },
    ]);
    expect(buildReleaseLayerOptions(undefined, detected)).toHaveLength(4);
    expect(buildReleaseLayerOptions(null, detected)).toHaveLength(4);
  });

  it('returns an empty list when no layers and at most one detected repo exist', () => {
    expect(buildReleaseLayerOptions([], [])).toEqual([]);
    expect(buildReleaseLayerOptions(undefined, [makeDetectedRepo({ layerId: 'solo' })])).toEqual(
      [],
    );
  });
});

describe('resolveActiveDetectedRepo', () => {
  it('returns null when no repositories are detected', () => {
    expect(resolveActiveDetectedRepo([], 'api')).toBeNull();
  });

  it('returns the first repo when no layerId is selected', () => {
    const first = makeDetectedRepo({ layerId: 'api', repoPath: '/repos/api' });
    const second = makeDetectedRepo({ layerId: 'web', repoPath: '/repos/web' });

    expect(resolveActiveDetectedRepo([first, second], '')).toBe(first);
  });

  it('returns the matching repo when selectedLayerId matches', () => {
    const first = makeDetectedRepo({ layerId: 'api', repoPath: '/repos/api' });
    const second = makeDetectedRepo({ layerId: 'web', repoPath: '/repos/web' });

    expect(resolveActiveDetectedRepo([first, second], 'web')).toBe(second);
  });

  it('falls back to the first repo when selectedLayerId has no match', () => {
    const first = makeDetectedRepo({ layerId: 'api', repoPath: '/repos/api' });
    const second = makeDetectedRepo({ layerId: 'web', repoPath: '/repos/web' });

    expect(resolveActiveDetectedRepo([first, second], 'worker')).toBe(first);
  });
});

describe('resolveInitialLayerId', () => {
  it('keeps requestedLayerId when trimmed value exists in layers', () => {
    const layers = [makeLayer({ id: 'api' }), makeLayer({ id: 'web' })];

    expect(resolveInitialLayerId(layers, '  web ')).toBe('web');
  });

  it('falls back to the first layer when requestedLayerId is empty or unknown', () => {
    const layers = [makeLayer({ id: 'api' }), makeLayer({ id: 'web' })];

    expect(resolveInitialLayerId(layers, '')).toBe('api');
    expect(resolveInitialLayerId(layers, '   ')).toBe('api');
    expect(resolveInitialLayerId(layers, 'missing')).toBe('api');
  });

  it('returns empty string when layers are missing or empty', () => {
    expect(resolveInitialLayerId([], 'api')).toBe('');
    expect(resolveInitialLayerId(undefined, 'api')).toBe('');
    expect(resolveInitialLayerId(null, 'api')).toBe('');
  });
});

describe('resolveDetectedLayerId', () => {
  it('keeps currentLayerId when no repositories are detected', () => {
    expect(resolveDetectedLayerId([], 'api')).toBe('api');
    expect(resolveDetectedLayerId([], '')).toBe('');
  });

  it('keeps currentLayerId when it matches a detected repo', () => {
    const detected = [
      makeDetectedRepo({ layerId: 'api' }),
      makeDetectedRepo({ layerId: 'web' }),
    ];

    expect(resolveDetectedLayerId(detected, 'web')).toBe('web');
  });

  it('falls back to the first detected repo layerId when currentLayerId is empty or absent', () => {
    const detected = [
      makeDetectedRepo({ layerId: 'api' }),
      makeDetectedRepo({ layerId: 'web' }),
    ];

    expect(resolveDetectedLayerId(detected, '')).toBe('api');
    expect(resolveDetectedLayerId(detected, 'worker')).toBe('api');
  });

  it('returns empty string when fallback detected repo has no layerId', () => {
    const detected = [makeDetectedRepo({ repoPath: '/repos/root' })];

    expect(resolveDetectedLayerId(detected, 'missing')).toBe('');
  });
});
