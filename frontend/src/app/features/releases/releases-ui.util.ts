import type { DetectedForgeRepo } from '../../core/forge.models';
import type { LayerConfig } from '../../core/pipelines.models';

export interface ReleaseLayerOption {
  id: string;
  label: string;
}

export interface ReleaseQueryParams {
  layerId: string;
  tag: string;
}

export function parseReleaseQueryParams(
  getParam: (name: string) => string | null | undefined,
): ReleaseQueryParams {
  return {
    layerId: (getParam('layerId') ?? '').trim(),
    tag: (getParam('tag') ?? '').trim(),
  };
}

export function buildReleaseLayerOptions(
  layers: readonly Pick<LayerConfig, 'id' | 'name' | 'role'>[] | null | undefined,
  detectedRepos: readonly DetectedForgeRepo[],
): ReleaseLayerOption[] {
  if (layers && layers.length > 0) {
    return layers.map((layer) => ({
      id: layer.id,
      label: layer.role ? `${layer.name} (${layer.role})` : layer.name,
    }));
  }

  if (detectedRepos.length > 1) {
    return detectedRepos.map((repo) => ({
      id: repo.layerId ?? '',
      label: repo.layerName || repo.layerId || repo.fullPath || repo.repoPath,
    }));
  }

  return [];
}

export function resolveActiveDetectedRepo(
  detectedRepos: readonly DetectedForgeRepo[],
  selectedLayerId: string,
): DetectedForgeRepo | null {
  if (detectedRepos.length === 0) {
    return null;
  }
  if (selectedLayerId) {
    return detectedRepos.find((item) => item.layerId === selectedLayerId) ?? detectedRepos[0];
  }
  return detectedRepos[0];
}

export function resolveInitialLayerId(
  layers: readonly Pick<LayerConfig, 'id'>[] | null | undefined,
  requestedLayerId: string,
): string {
  const requested = requestedLayerId.trim();
  const list = layers ?? [];
  const hasRequested = !!requested && list.some((layer) => layer.id === requested);
  return hasRequested ? requested : (list[0]?.id ?? '');
}

export function resolveDetectedLayerId(
  detectedRepos: readonly DetectedForgeRepo[],
  currentLayerId: string,
): string {
  if (
    detectedRepos.length > 0 &&
    (!currentLayerId || !detectedRepos.some((repo) => (repo.layerId ?? '') === currentLayerId))
  ) {
    return detectedRepos[0].layerId ?? '';
  }
  return currentLayerId;
}
