import { Injectable, inject, signal } from '@angular/core';
import { HttpClient, HttpErrorResponse, HttpInterceptorFn } from '@angular/common/http';
import { catchError, firstValueFrom, throwError } from 'rxjs';
import { AuthStatus } from './models';

const STORAGE_KEY = 'zenit_ops_access_token';
const AUTH_BYPASS_PATHS = ['/api/auth/verify', '/api/auth/status'];

@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly http = inject(HttpClient);

  readonly token = signal<string>(this.readStoredToken());
  readonly authenticated = signal<boolean>(false);
  readonly isLocal = signal<boolean>(false);
  readonly checking = signal<boolean>(false);

  private readStoredToken(): string {
    try {
      return localStorage.getItem(STORAGE_KEY) ?? '';
    } catch {
      return '';
    }
  }

  /**
   * Checks /api/auth/status first: direct localhost/127.0.0.1 sessions are authenticated
   * immediately without needing an access code. LAN sessions require the 8-char code.
   */
  async verifyStoredToken(): Promise<boolean> {
    this.checking.set(true);
    try {
      const st = await firstValueFrom(this.http.get<AuthStatus>('/api/auth/status'));
      this.isLocal.set(Boolean(st.local));
      if (st.local || st.authenticated) {
        this.authenticated.set(true);
        return true;
      }
    } catch {
      // Fall back to token check if status check failed
    } finally {
      this.checking.set(false);
    }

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
        this.http.post<{ valid: boolean; local?: boolean }>('/api/auth/verify', { token: trimmed }),
      );
      if (res?.valid) {
        if (res.local) this.isLocal.set(true);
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
    if (!this.isLocal()) {
      this.authenticated.set(false);
    }
    try {
      localStorage.removeItem(STORAGE_KEY);
    } catch {
      // ignore
    }
  }

  handleUnauthorized(): void {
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
  return next(req).pipe(
    catchError((err: unknown) => {
      if (
        err instanceof HttpErrorResponse &&
        err.status === 401 &&
        req.url.startsWith('/api/') &&
        !AUTH_BYPASS_PATHS.some((path) => req.url.startsWith(path))
      ) {
        auth.handleUnauthorized();
      }
      return throwError(() => err);
    }),
  );
};
