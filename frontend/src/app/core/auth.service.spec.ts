import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { AuthService, authInterceptor } from './auth.service';

const STORAGE_KEY = 'zenit_ops_access_token';

describe('AuthService', () => {
  let service: AuthService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    localStorage.clear();
    TestBed.configureTestingModule({
      providers: [
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
      ],
    });
    service = TestBed.inject(AuthService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
    localStorage.clear();
  });

  describe('verifyStoredToken', () => {
    it('authenticates immediately for local sessions', async () => {
      const promise = service.verifyStoredToken();

      const req = httpMock.expectOne('/api/auth/status');
      expect(req.request.method).toBe('GET');
      req.flush({ local: true, authenticated: false, tokenRequired: false });

      const result = await promise;
      expect(result).toBe(true);
      expect(service.isLocal()).toBe(true);
      expect(service.authenticated()).toBe(true);
      expect(service.checking()).toBe(false);
    });

    it('authenticates remote session when status reports authenticated', async () => {
      service.token.set('ABC12345');
      const promise = service.verifyStoredToken();

      const req = httpMock.expectOne('/api/auth/status');
      expect(req.request.headers.get('Authorization')).toBe('Bearer ABC12345');
      req.flush({ local: false, authenticated: true, tokenRequired: true });

      const result = await promise;
      expect(result).toBe(true);
      expect(service.isLocal()).toBe(false);
      expect(service.authenticated()).toBe(true);
      expect(service.token()).toBe('ABC12345');
    });

    it('clears stored token when remote session is unauthenticated', async () => {
      localStorage.setItem(STORAGE_KEY, 'STALE999');
      service.token.set('STALE999');

      const promise = service.verifyStoredToken();
      const req = httpMock.expectOne('/api/auth/status');
      req.flush({ local: false, authenticated: false, tokenRequired: true });

      const result = await promise;
      expect(result).toBe(false);
      expect(service.authenticated()).toBe(false);
      expect(service.token()).toBe('');
      expect(localStorage.getItem(STORAGE_KEY)).toBeNull();
    });

    it('captures 429 rate-limit error message and retryAfterSeconds', async () => {
      const promise = service.verifyStoredToken();

      const req = httpMock.expectOne('/api/auth/status');
      req.flush(
        { error: 'rate limited', retryAfter: 45 },
        { status: 429, statusText: 'Too Many Requests' },
      );

      const result = await promise;
      expect(result).toBe(false);
      expect(service.authenticated()).toBe(false);
      expect(service.retryAfterSeconds()).toBe(45);
      expect(service.lastError()).toContain('429');
      expect(service.lastError()).toContain('45');
    });

    it('falls back to /api/auth/verify on 404 when a stored token exists', async () => {
      service.token.set('CODE2026');
      const promise = service.verifyStoredToken();

      const statusReq = httpMock.expectOne('/api/auth/status');
      statusReq.flush({ error: 'not found' }, { status: 404, statusText: 'Not Found' });

      await Promise.resolve();
      const verifyReq = httpMock.expectOne('/api/auth/verify');
      expect(verifyReq.request.method).toBe('POST');
      expect(verifyReq.request.body).toEqual({ token: 'CODE2026' });
      verifyReq.flush({ valid: true, local: false });

      const result = await promise;
      expect(result).toBe(true);
      expect(service.authenticated()).toBe(true);
      expect(localStorage.getItem(STORAGE_KEY)).toBe('CODE2026');
    });
  });

  describe('login', () => {
    it('rejects empty input without making an HTTP request', async () => {
      const result = await service.login('   ');

      expect(result).toBe(false);
      expect(service.authenticated()).toBe(false);
      expect(service.lastError()).toContain('Zugangscode');
    });

    it('stores trimmed token on valid login', async () => {
      const promise = service.login('  12345678  ');

      const req = httpMock.expectOne('/api/auth/verify');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ token: '12345678' });
      req.flush({ valid: true, local: false });

      const result = await promise;
      expect(result).toBe(true);
      expect(service.authenticated()).toBe(true);
      expect(service.token()).toBe('12345678');
      expect(localStorage.getItem(STORAGE_KEY)).toBe('12345678');
      expect(service.lastError()).toBe('');
      expect(service.retryAfterSeconds()).toBe(0);
    });

    it('handles invalid code response', async () => {
      const promise = service.login('WRONGCOD');

      const req = httpMock.expectOne('/api/auth/verify');
      req.flush({ valid: false });

      const result = await promise;
      expect(result).toBe(false);
      expect(service.authenticated()).toBe(false);
      expect(service.lastError()).toContain('ungültig');
    });

    it('extracts Retry-After header on HTTP 429', async () => {
      const promise = service.login('12345678');

      const req = httpMock.expectOne('/api/auth/verify');
      req.flush(
        {},
        {
          status: 429,
          statusText: 'Too Many Requests',
          headers: { 'Retry-After': '30' },
        },
      );

      const result = await promise;
      expect(result).toBe(false);
      expect(service.authenticated()).toBe(false);
      expect(service.retryAfterSeconds()).toBe(30);
      expect(service.lastError()).toContain('30 Sekunden');
    });
  });

  describe('logout and onUnauthorized', () => {
    it('clears token, sets authenticated false for remote sessions, and notifies listeners', () => {
      localStorage.setItem(STORAGE_KEY, 'TOK12345');
      service.token.set('TOK12345');
      service.isLocal.set(false);
      service.authenticated.set(true);

      const listener = vi.fn();
      service.onUnauthorized(listener);

      service.logout();

      expect(service.token()).toBe('');
      expect(localStorage.getItem(STORAGE_KEY)).toBeNull();
      expect(service.authenticated()).toBe(false);
      expect(listener).toHaveBeenCalledTimes(1);
    });

    it('keeps local session authenticated on logout while clearing token and notifying listeners', () => {
      service.token.set('TOK12345');
      service.isLocal.set(true);
      service.authenticated.set(true);

      const listener = vi.fn();
      service.onUnauthorized(listener);

      service.logout();

      expect(service.token()).toBe('');
      expect(service.authenticated()).toBe(true);
      expect(listener).toHaveBeenCalledTimes(1);
    });

    it('supports unsubscribing and isolates listener errors', () => {
      const throwingListener = vi.fn(() => {
        throw new Error('boom');
      });
      const healthyListener = vi.fn();
      const unsubListener = vi.fn();

      service.onUnauthorized(throwingListener);
      service.onUnauthorized(healthyListener);
      const unsub = service.onUnauthorized(unsubListener);
      unsub();

      service.authenticated.set(true);
      service.handleUnauthorized();

      expect(service.authenticated()).toBe(false);
      expect(service.lastError()).toContain('Sitzung ist abgelaufen');
      expect(throwingListener).toHaveBeenCalledTimes(1);
      expect(healthyListener).toHaveBeenCalledTimes(1);
      expect(unsubListener).not.toHaveBeenCalled();
    });
  });

  describe('requestStreamTicket', () => {
    it('returns empty string without HTTP call for local sessions', async () => {
      service.isLocal.set(true);
      service.authenticated.set(true);

      const ticket = await service.requestStreamTicket();
      expect(ticket).toBe('');
      httpMock.expectNone('/api/auth/stream-ticket');
    });

    it('returns empty string without HTTP call when unauthenticated', async () => {
      service.isLocal.set(false);
      service.authenticated.set(false);

      const ticket = await service.requestStreamTicket();
      expect(ticket).toBe('');
      httpMock.expectNone('/api/auth/stream-ticket');
    });

    it('posts to /api/auth/stream-ticket and returns trimmed ticket on remote sessions', async () => {
      service.isLocal.set(false);
      service.authenticated.set(true);
      service.token.set('MASTER01');

      const promise = service.requestStreamTicket();
      const req = httpMock.expectOne('/api/auth/stream-ticket');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      expect(req.request.headers.get('Authorization')).toBe('Bearer MASTER01');
      req.flush({ ticket: '  stk-one-time-99  ', expiresInSec: 30 });

      const ticket = await promise;
      expect(ticket).toBe('stk-one-time-99');
    });

    it('returns empty string cleanly on HTTP 404 for older backends', async () => {
      service.isLocal.set(false);
      service.authenticated.set(true);

      const promise = service.requestStreamTicket();
      const req = httpMock.expectOne('/api/auth/stream-ticket');
      req.flush({ error: 'not found' }, { status: 404, statusText: 'Not Found' });

      const ticket = await promise;
      expect(ticket).toBe('');
    });

    it('returns empty string cleanly on HTTP 500 without rejecting', async () => {
      service.isLocal.set(false);
      service.authenticated.set(true);

      const promise = service.requestStreamTicket();
      const req = httpMock.expectOne('/api/auth/stream-ticket');
      req.flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });

      const ticket = await promise;
      expect(ticket).toBe('');
    });

    it('triggers unauthorized teardown via interceptor on HTTP 401 and returns empty string', async () => {
      service.isLocal.set(false);
      service.authenticated.set(true);
      service.token.set('EXPIRED1');

      const promise = service.requestStreamTicket();
      const req = httpMock.expectOne('/api/auth/stream-ticket');
      req.flush({ error: 'unauthorized' }, { status: 401, statusText: 'Unauthorized' });

      const ticket = await promise;
      expect(ticket).toBe('');
      expect(service.authenticated()).toBe(false);
      expect(service.token()).toBe('');
    });
  });

  describe('authInterceptor bypass path matching', () => {
    it('does not trigger unauthorized teardown for exact bypass paths with query strings', async () => {
      service.isLocal.set(false);
      service.authenticated.set(true);
      service.token.set('ACTIVE01');

      const promise = service.verifyStoredToken();
      const req = httpMock.expectOne('/api/auth/status');
      req.flush({ error: 'unauthorized' }, { status: 401, statusText: 'Unauthorized' });

      const result = await promise;
      expect(result).toBe(false);
      expect(service.token()).toBe('ACTIVE01');

      service.authenticated.set(true);
      const http = TestBed.inject(HttpClient);
      const queryPromise = new Promise<void>((resolve) => {
        http.get('/api/auth/status?check=1').subscribe({
          error: () => resolve(),
        });
      });
      const queryReq = httpMock.expectOne('/api/auth/status?check=1');
      queryReq.flush({ error: 'unauthorized' }, { status: 401, statusText: 'Unauthorized' });
      await queryPromise;
      expect(service.authenticated()).toBe(true);
      expect(service.token()).toBe('ACTIVE01');
    });

    it('triggers unauthorized teardown on prefix-collision paths not in AUTH_BYPASS_PATHS', async () => {
      service.isLocal.set(false);
      service.authenticated.set(true);
      service.token.set('ACTIVE01');

      const http = TestBed.inject(HttpClient);
      const reqPromise = new Promise<void>((resolve) => {
        http.get('/api/auth/status-extra').subscribe({
          error: () => resolve(),
        });
      });
      const req = httpMock.expectOne('/api/auth/status-extra');
      req.flush({ error: 'unauthorized' }, { status: 401, statusText: 'Unauthorized' });
      await reqPromise;

      expect(service.authenticated()).toBe(false);
      expect(service.token()).toBe('');
    });
  });
});
