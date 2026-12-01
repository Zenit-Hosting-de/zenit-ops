import { Injectable, inject, signal } from '@angular/core';
import { HttpClient, HttpInterceptorFn } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';

const STORAGE_KEY = 'zenit_ops_access_token';

@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly http = inject(HttpClient);

  readonly token = signal<string>(this.readStoredToken());
  readonly authenticated = signal<boolean>(false);
  readonly checking = signal<boolean>(false);

  private readStoredToken(): string {
    try {
      return localStorage.getItem(STORAGE_KEY) ?? '';
    } catch {
      return '';
    }
  }

  async verifyStoredToken(): Promise<boolean> {
    const tok = this.token();
    if (!tok) {
      this.authenticated.set(false);
      return false;
    }
    return this.login(tok);
  }

  async login(code: string): Promise<boolean> {
    const trimmed = code.trim();
    if (!trimmed) {
      this.authenticated.set(false);
      return false;
    }
    this.checking.set(true);
    try {
      const res = await firstValueFrom(
        this.http.post<{ valid: boolean }>('/api/auth/verify', { token: trimmed }),
      );
      if (res?.valid) {
        this.token.set(trimmed);
        this.authenticated.set(true);
        try {
          localStorage.setItem(STORAGE_KEY, trimmed);
        } catch {
          // ignore storage restrictions
        }
        return true;
      }
      this.authenticated.set(false);
      return false;
    } catch {
      this.authenticated.set(false);
      return false;
    } finally {
      this.checking.set(false);
    }
  }

  logout(): void {
    this.token.set('');
    this.authenticated.set(false);
    try {
      localStorage.removeItem(STORAGE_KEY);
    } catch {
      // ignore
    }
  }
}

export const authInterceptor: HttpInterceptorFn = (req, next) => {
  const auth = inject(AuthService);
  const tok = auth.token();
  if (tok && req.url.startsWith('/api/')) {
    req = req.clone({
      setHeaders: {
        Authorization: `Bearer ${tok}`,
      },
    });
  }
  return next(req);
};
