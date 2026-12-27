import { Injectable, computed, inject, signal } from '@angular/core';
import { ApiService } from './api.service';
import { UserFavorite } from './models';

export function normalizeFavoriteRoute(route: string | undefined): string {
  const trimmed = (route || '').trim();
  if (!trimmed) return '';
  if (
    trimmed.length > 1 &&
    trimmed.endsWith('/') &&
    !trimmed.includes('?') &&
    !trimmed.includes('#')
  ) {
    return trimmed.slice(0, -1);
  }
  return trimmed;
}

@Injectable({ providedIn: 'root' })
export class FavoritesService {
  private readonly api = inject(ApiService);

  readonly favorites = signal<UserFavorite[]>([]);
  readonly loading = signal<boolean>(false);
  readonly routeFavorites = computed<UserFavorite[]>(() =>
    this.favorites().filter((f) => f.kind === 'route' && Boolean(f.route)),
  );

  private inflightLoad: Promise<UserFavorite[]> | null = null;
  private loadSeq = 0;
  private mutationSeq = 0;

  load(force = false): Promise<UserFavorite[]> {
    if (!force && this.inflightLoad) {
      return this.inflightLoad;
    }

    const seq = ++this.loadSeq;
    const mutationAtStart = this.mutationSeq;
    this.loading.set(true);

    const request = this.api
      .listFavorites()
      .then((res) => {
        if (seq === this.loadSeq && mutationAtStart === this.mutationSeq) {
          this.favorites.set(Array.isArray(res?.favorites) ? res.favorites : []);
        }
        return this.favorites();
      })
      .catch(() => {
        // Keep existing favorites on transient failure.
        return this.favorites();
      })
      .finally(() => {
        if (seq === this.loadSeq) {
          this.loading.set(false);
          this.inflightLoad = null;
        }
      });

    this.inflightLoad = request;
    return request;
  }

  isPinned(kind: UserFavorite['kind'], refId: string): boolean {
    const target = refId.trim();
    if (!target) return false;
    const normTarget = kind === 'route' ? normalizeFavoriteRoute(target) : '';
    return this.favorites().some(
      (f) =>
        f.kind === kind &&
        ((f.refId || '').trim() === target ||
          (Boolean(normTarget) && normalizeFavoriteRoute(f.route) === normTarget)),
    );
  }

  isRoutePinned(route: string): boolean {
    const norm = normalizeFavoriteRoute(route);
    if (!norm) return false;
    return Boolean(this.findRouteFavorite(norm));
  }

  async add(fav: Omit<UserFavorite, 'id' | 'createdAt'>): Promise<UserFavorite | null> {
    try {
      const res = await this.api.addFavorite(fav);
      if (!res?.favorite) {
        return null;
      }
      this.mutationSeq += 1;
      const saved = res.favorite;
      this.favorites.update((list) => [saved, ...list.filter((f) => f.id !== saved.id)]);
      return saved;
    } catch {
      return null;
    }
  }

  async remove(id: string): Promise<boolean> {
    const targetId = id.trim();
    if (!targetId) return false;
    try {
      await this.api.removeFavorite(targetId);
      this.mutationSeq += 1;
      this.favorites.update((list) => list.filter((f) => f.id !== targetId));
      return true;
    } catch {
      return false;
    }
  }

  async toggleRoutePin(route: string, label: string, icon?: string): Promise<boolean> {
    const norm = normalizeFavoriteRoute(route);
    if (!norm) return false;

    const existing = this.findRouteFavorite(norm);
    if (existing) {
      const removed = await this.remove(existing.id);
      return !removed;
    }

    const created = await this.add({
      kind: 'route',
      refId: norm,
      route: norm,
      label: label.trim() || norm,
      icon: icon?.trim() || undefined,
    });
    return Boolean(created);
  }

  clear(): void {
    this.mutationSeq += 1;
    this.favorites.set([]);
  }

  private findRouteFavorite(normalizedRoute: string): UserFavorite | undefined {
    return this.favorites().find(
      (f) =>
        f.kind === 'route' &&
        (normalizeFavoriteRoute(f.route) === normalizedRoute ||
          normalizeFavoriteRoute(f.refId) === normalizedRoute),
    );
  }
}
