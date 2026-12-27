import { TestBed } from '@angular/core/testing';
import { ApiService } from './api.service';
import { FavoritesService } from './favorites.service';
import { UserFavorite } from './models';

interface MockApiService {
  listFavorites: ReturnType<typeof vi.fn>;
  addFavorite: ReturnType<typeof vi.fn>;
  removeFavorite: ReturnType<typeof vi.fn>;
}

describe('FavoritesService', () => {
  let service: FavoritesService;
  let apiMock: MockApiService;

  const routeFav: UserFavorite = {
    id: 'fav-1',
    kind: 'route',
    refId: '/pipelines',
    route: '/pipelines',
    label: 'Pipelines',
    icon: 'alt_route',
  };

  const workspaceFav: UserFavorite = {
    id: 'fav-2',
    kind: 'workspace',
    refId: 'ws-main',
    label: 'Main Workspace',
    icon: 'folder_open',
  };

  const routeWithoutPathFav: UserFavorite = {
    id: 'fav-3',
    kind: 'route',
    refId: 'nav-legacy',
    label: 'Legacy Route',
  };

  beforeEach(() => {
    apiMock = {
      listFavorites: vi.fn().mockResolvedValue({ favorites: [] }),
      addFavorite: vi.fn(),
      removeFavorite: vi.fn(),
    };

    TestBed.configureTestingModule({
      providers: [
        FavoritesService,
        { provide: ApiService, useValue: apiMock },
      ],
    });

    service = TestBed.inject(FavoritesService);
  });

  it('loads favorites and exposes only route favorites with a route in routeFavorites', async () => {
    apiMock.listFavorites.mockResolvedValue({
      favorites: [routeFav, workspaceFav, routeWithoutPathFav],
    });

    const result = await service.load();

    expect(apiMock.listFavorites).toHaveBeenCalledTimes(1);
    expect(result).toHaveLength(3);
    expect(service.favorites()).toHaveLength(3);
    expect(service.routeFavorites()).toEqual([routeFav]);
    expect(service.loading()).toBe(false);
  });

  it('deduplicates concurrent load calls and supports forced refresh', async () => {
    let resolveFirst!: (val: { favorites: UserFavorite[] }) => void;
    apiMock.listFavorites.mockImplementationOnce(
      () =>
        new Promise<{ favorites: UserFavorite[] }>((resolve) => {
          resolveFirst = resolve;
        }),
    );

    const p1 = service.load();
    const p2 = service.load();

    expect(service.loading()).toBe(true);
    expect(apiMock.listFavorites).toHaveBeenCalledTimes(1);

    resolveFirst({ favorites: [routeFav] });
    const [r1, r2] = await Promise.all([p1, p2]);

    expect(r1).toEqual([routeFav]);
    expect(r2).toEqual([routeFav]);
    expect(service.loading()).toBe(false);

    apiMock.listFavorites.mockResolvedValueOnce({ favorites: [routeFav, workspaceFav] });
    const refreshed = await service.load(true);
    expect(apiMock.listFavorites).toHaveBeenCalledTimes(2);
    expect(refreshed).toEqual([routeFav, workspaceFav]);
  });

  it('preserves existing favorites when load fails', async () => {
    apiMock.listFavorites.mockResolvedValueOnce({ favorites: [routeFav] });
    await service.load();

    apiMock.listFavorites.mockRejectedValueOnce(new Error('network error'));
    const afterError = await service.load(true);

    expect(afterError).toEqual([routeFav]);
    expect(service.favorites()).toEqual([routeFav]);
    expect(service.loading()).toBe(false);
  });

  it('does not overwrite a mutation with a stale in-flight load response', async () => {
    let resolveLoad!: (val: { favorites: UserFavorite[] }) => void;
    apiMock.listFavorites.mockImplementationOnce(
      () =>
        new Promise<{ favorites: UserFavorite[] }>((resolve) => {
          resolveLoad = resolve;
        }),
    );
    apiMock.addFavorite.mockResolvedValueOnce({ favorite: routeFav });

    const loadPromise = service.load();
    await service.add({
      kind: 'route',
      refId: '/pipelines',
      route: '/pipelines',
      label: 'Pipelines',
      icon: 'alt_route',
    });

    resolveLoad({ favorites: [] });
    await loadPromise;

    expect(service.favorites()).toEqual([routeFav]);
    expect(service.loading()).toBe(false);
  });

  it('checks pinned status accurately via isPinned and isRoutePinned', async () => {
    apiMock.listFavorites.mockResolvedValueOnce({
      favorites: [
        {
          id: 'fav-chats',
          kind: 'route',
          refId: 'nav-repo-chats',
          route: '/chats',
          label: 'Repo-Chats',
        },
        workspaceFav,
      ],
    });
    await service.load();

    expect(service.isRoutePinned('/chats')).toBe(true);
    expect(service.isRoutePinned('/chats/')).toBe(true);
    expect(service.isRoutePinned('/tasks')).toBe(false);
    expect(service.isPinned('route', 'nav-repo-chats')).toBe(true);
    expect(service.isPinned('route', '/chats')).toBe(true);
    expect(service.isPinned('workspace', 'ws-main')).toBe(true);
    expect(service.isPinned('route', 'ws-main')).toBe(false);
    expect(service.isPinned('workspace', '')).toBe(false);
  });

  it('toggleRoutePin adds when unpinned and removes when already pinned', async () => {
    apiMock.addFavorite.mockResolvedValueOnce({ favorite: routeFav });
    apiMock.removeFavorite.mockResolvedValueOnce({ deleted: 'fav-1' });

    const pinned = await service.toggleRoutePin('/pipelines/', 'Pipelines', 'alt_route');
    expect(pinned).toBe(true);
    expect(apiMock.addFavorite).toHaveBeenCalledWith({
      kind: 'route',
      refId: '/pipelines',
      route: '/pipelines',
      label: 'Pipelines',
      icon: 'alt_route',
    });
    expect(service.isRoutePinned('/pipelines')).toBe(true);
    expect(service.routeFavorites()).toEqual([routeFav]);

    const unpinned = await service.toggleRoutePin('/pipelines', 'Pipelines', 'alt_route');
    expect(unpinned).toBe(false);
    expect(apiMock.removeFavorite).toHaveBeenCalledWith('fav-1');
    expect(service.isRoutePinned('/pipelines')).toBe(false);
    expect(service.routeFavorites()).toEqual([]);
  });

  it('toggleRoutePin preserves state accurately when add or remove fails', async () => {
    apiMock.addFavorite.mockRejectedValueOnce(new Error('failed to add'));
    const addResult = await service.toggleRoutePin('/tasks', 'Task-Board', 'view_kanban');
    expect(addResult).toBe(false);
    expect(service.isRoutePinned('/tasks')).toBe(false);

    apiMock.listFavorites.mockResolvedValueOnce({ favorites: [routeFav] });
    await service.load();
    apiMock.removeFavorite.mockRejectedValueOnce(new Error('failed to remove'));

    const removeResult = await service.toggleRoutePin('/pipelines', 'Pipelines', 'alt_route');
    expect(removeResult).toBe(true);
    expect(service.isRoutePinned('/pipelines')).toBe(true);
  });
});
