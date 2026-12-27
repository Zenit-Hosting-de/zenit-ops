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
  readonly lastError = signal<string>('');
  readonly retryAfterSeconds = signal<number>(0);

  private readonly unauthorizedListeners = new Set<() => void>();

  private readStoredToken(): string {
    try {
      return localStorage.getItem(STORAGE_KEY) ?? '';
    } catch {
      return '';
    }
  }

  private clearStoredToken(): void {
    this.token.set('');
    try {
      localStorage.removeItem(STORAGE_KEY);
    } catch {
      // ignore storage restrictions
    }
  }

  /**
   * Registers a teardown callback invoked whenever the session transitions to unauthorized
   * (e.g. HTTP 401 on an API call or explicit logout), avoiding circular DI with stream services.
   */
  onUnauthorized(listener: () => void): () => void {
    this.unauthorizedListeners.add(listener);
    return () => {
      this.unauthorizedListeners.delete(listener);
    };
  }

  private notifyUnauthorized(): void {
    for (const listener of this.unauthorizedListeners) {
      try {
        listener();
      } catch {
        // isolate listener errors during teardown
      }
    }
  }

  /**
   * Checks /api/auth/status once on boot: direct localhost/127.0.0.1 sessions authenticate
   * immediately without a code. Because authInterceptor already attaches any stored Bearer token
   * to /api/auth/status, we avoid sending the same stored token a second time to /api/auth/verify.
   */
  async verifyStoredToken(): Promise<boolean> {
    this.checking.set(true);
    this.lastError.set('');
    this.retryAfterSeconds.set(0);
    let fallbackToVerify = false;

    try {
      const st = await firstValueFrom(this.http.get<AuthStatus>('/api/auth/status'));
      this.isLocal.set(Boolean(st.local));
      if (st.local || st.authenticated) {
        this.authenticated.set(true);
        return true;
      }
      // /api/auth/status already evaluated our stored Bearer token (if any) and rejected it.
      if (this.token()) {
        this.clearStoredToken();
      }
      this.authenticated.set(false);
      return false;
    } catch (err: unknown) {
      if (err instanceof HttpErrorResponse && err.status === 404) {
        fallbackToVerify = true;
      } else {
        this.captureAuthError(err);
        this.authenticated.set(false);
        return false;
      }
    } finally {
      this.checking.set(false);
    }

    const tok = this.token();
    if (!fallbackToVerify || !tok) {
      this.authenticated.set(false);
      return false;
    }
    return this.login(tok);
  }

  async login(code: string): Promise<boolean> {
    const trimmed = code.trim();
    this.lastError.set('');
    this.retryAfterSeconds.set(0);
    if (!trimmed) {
      this.authenticated.set(false);
      this.lastError.set('Bitte gib den 8-stelligen Zugangscode ein.');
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
        this.lastError.set('');
        this.retryAfterSeconds.set(0);
        try {
          localStorage.setItem(STORAGE_KEY, trimmed);
        } catch {
          // ignore storage restrictions
        }
        return true;
      }
      this.authenticated.set(false);
      this.lastError.set('Der eingegebene Zugangscode ist ungültig.');
      return false;
    } catch (err: unknown) {
      this.authenticated.set(false);
      this.captureAuthError(err);
      return false;
    } finally {
      this.checking.set(false);
    }
  }

  logout(): void {
    this.clearStoredToken();
    this.lastError.set('');
    this.retryAfterSeconds.set(0);
    if (!this.isLocal()) {
      this.authenticated.set(false);
    }
    this.notifyUnauthorized();
  }

  handleUnauthorized(): void {
    const wasAuthenticated = this.authenticated();
    this.clearStoredToken();
    this.authenticated.set(false);
    if (wasAuthenticated) {
      this.lastError.set('Deine Sitzung ist abgelaufen oder der Zugangscode wurde geändert. Bitte melde dich erneut an.');
    }
    this.notifyUnauthorized();
  }

  /**
   * Requests a short-lived, single-use stream ticket for WebSocket/SSE upgrades so the
   * master access token is not placed in URL query strings. Returns '' for local sessions,
   * unauthenticated state, older backends (HTTP 404), or transient failures.
   * Callers on remote sessions must fail closed when '' is returned and never fall back to the raw token.
   */
  async requestStreamTicket(): Promise<string> {
    if (this.isLocal() || !this.authenticated()) {
      return '';
    }
    try {
      const res = await firstValueFrom(
        this.http.post<{ ticket?: string }>('/api/auth/stream-ticket', {}),
      );
      return typeof res?.ticket === 'string' ? res.ticket.trim() : '';
    } catch (err: unknown) {
      if (err instanceof HttpErrorResponse && err.status === 404) {
        return '';
      }
      // HTTP 401 is handled centrally by authInterceptor; never leave an unhandled rejection.
      return '';
    }
  }

  private captureAuthError(err: unknown): void {
    if (err instanceof HttpErrorResponse) {
      if (err.status === 429) {
        const secs = this.extractRetryAfter(err);
        this.retryAfterSeconds.set(secs);
        this.lastError.set(
          secs > 0
            ? `Zu viele fehlgeschlagene Anmeldeversuche (HTTP 429). Bitte warte ${secs} Sekunden und versuche es erneut.`
            : 'Zu viele fehlgeschlagene Anmeldeversuche (HTTP 429). Bitte warte kurz und versuche es erneut.',
        );
        return;
      }
      if (err.status === 401) {
        this.lastError.set('Der eingegebene Zugangscode ist ungültig.');
        return;
      }
      if (err.status === 0) {
        this.lastError.set('Der Zenit Ops Server ist nicht erreichbar. Prüfe Verbindung und Server-Status.');
        return;
      }
      const body = err.error as { error?: unknown; message?: unknown } | null;
      if (typeof body?.error === 'string' && body.error.trim()) {
        this.lastError.set(body.error.trim());
        return;
      }
      if (typeof body?.message === 'string' && body.message.trim()) {
        this.lastError.set(body.message.trim());
        return;
      }
    }
    this.lastError.set('Der eingegebene Zugangscode ist ungültig oder der Server ist nicht erreichbar.');
  }

  private extractRetryAfter(err: HttpErrorResponse): number {
    const body = err.error as { retryAfter?: unknown } | null;
    if (typeof body?.retryAfter === 'number' && Number.isFinite(body.retryAfter) && body.retryAfter > 0) {
      return Math.ceil(body.retryAfter);
    }
    if (typeof body?.retryAfter === 'string') {
      const parsed = Number.parseInt(body.retryAfter, 10);
      if (Number.isFinite(parsed) && parsed > 0) {
        return parsed;
      }
    }
    const headerVal = err.headers?.get('Retry-After');
    if (headerVal) {
      const parsed = Number.parseInt(headerVal, 10);
      if (Number.isFinite(parsed) && parsed > 0) {
        return parsed;
      }
    }
    return 0;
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
        !AUTH_BYPASS_PATHS.includes(req.url.split('?')[0])
      ) {
        auth.handleUnauthorized();
      }
      return throwError(() => err);
    }),
  );
};
