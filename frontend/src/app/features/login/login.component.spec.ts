import { WritableSignal, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { AuthService } from '../../core/auth.service';
import { LoginComponent } from './login.component';

interface MockAuthService {
  readonly checking: WritableSignal<boolean>;
  readonly lastError: WritableSignal<string>;
  readonly retryAfterSeconds: WritableSignal<number>;
  readonly login: ReturnType<typeof vi.fn<(code: string) => Promise<boolean>>>;
}

describe('LoginComponent', () => {
  let fixture: ComponentFixture<LoginComponent>;
  let component: LoginComponent;
  let authMock: MockAuthService;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    fixture.nativeElement.querySelector(selector) as T | null;

  beforeEach(async () => {
    authMock = {
      checking: signal(false),
      lastError: signal(''),
      retryAfterSeconds: signal(0),
      login: vi.fn<(code: string) => Promise<boolean>>().mockResolvedValue(false),
    };

    await TestBed.configureTestingModule({
      imports: [LoginComponent],
      providers: [{ provide: AuthService, useValue: authMock }],
    }).compileComponents();

    fixture = TestBed.createComponent(LoginComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('renders accessible landmark, heading hierarchy, labeled input, and live regions', () => {
    expect(getEl('main.ops-login-wrap')).not.toBeNull();
    expect(getEl('h1')?.textContent?.trim()).toBe('Zenit Ops');
    expect(getEl('h2')?.textContent?.trim()).toBe('Netzwerk-Zugangscode erforderlich');
    expect(getEl('.ops-brand__mark')?.getAttribute('aria-hidden')).toBe('true');

    const label = getEl<HTMLLabelElement>('label[for="zenit-token"]');
    const input = getEl<HTMLInputElement>('#zenit-token');
    expect(label?.textContent?.trim()).toBe('Zugangscode');
    expect(input).not.toBeNull();
    expect(input?.type).toBe('password');
    expect(input?.getAttribute('name')).toBe('token');
    expect(input?.getAttribute('autocomplete')).toBe('current-password');
    expect(input?.getAttribute('autocorrect')).toBe('off');
    expect(input?.getAttribute('autocapitalize')).toBe('none');
    expect(input?.getAttribute('spellcheck')).toBe('false');
    expect(input?.getAttribute('enterkeyhint')).toBe('done');
    expect(input?.required).toBe(true);
    expect(input?.getAttribute('aria-invalid')).toBe('false');
    expect(input?.getAttribute('aria-describedby')).toContain('zenit-token-hint');
    expect(input?.getAttribute('aria-describedby')).not.toContain('zenit-login-error');

    const errorRegion = getEl('.login-error-region');
    expect(errorRegion?.getAttribute('role')).toBe('alert');
    expect(errorRegion?.getAttribute('aria-live')).toBe('assertive');
    expect(errorRegion?.getAttribute('aria-atomic')).toBe('true');

    const statusRegion = getEl('.z-visually-hidden[role="status"]');
    expect(statusRegion?.getAttribute('aria-live')).toBe('polite');

    const toggleBtn = getEl<HTMLButtonElement>('.login-visibility-btn');
    expect(toggleBtn?.type).toBe('button');
    expect(toggleBtn?.getAttribute('aria-pressed')).toBe('false');
    expect(toggleBtn?.getAttribute('aria-controls')).toBe('zenit-token');
    expect(toggleBtn?.getAttribute('aria-label')).toBe('Zugangscode anzeigen');

    const submitBtn = getEl<HTMLButtonElement>('button[type="submit"]');
    expect(submitBtn?.textContent).toContain('Workstation entsperren');
  });

  it('toggles access code visibility without submitting the form', () => {
    const toggleBtn = getEl<HTMLButtonElement>('.login-visibility-btn');
    const input = getEl<HTMLInputElement>('#zenit-token');

    toggleBtn?.click();
    fixture.detectChanges();

    expect(component.showCode()).toBe(true);
    expect(input?.type).toBe('text');
    expect(toggleBtn?.getAttribute('aria-pressed')).toBe('true');
    expect(toggleBtn?.getAttribute('aria-label')).toBe('Zugangscode verbergen');
    expect(authMock.login).not.toHaveBeenCalled();

    toggleBtn?.click();
    fixture.detectChanges();

    expect(component.showCode()).toBe(false);
    expect(input?.type).toBe('password');
    expect(toggleBtn?.getAttribute('aria-pressed')).toBe('false');
    expect(authMock.login).not.toHaveBeenCalled();
  });

  it('emits loggedIn and clears errors on successful submit', async () => {
    authMock.login.mockResolvedValueOnce(true);
    const loggedInSpy = vi.fn();
    component.loggedIn.subscribe(loggedInSpy);

    component.error.set('Alter Fehler');
    const input = getEl<HTMLInputElement>('#zenit-token');
    if (input) {
      input.value = 'K7M9P2X4';
      input.dispatchEvent(new Event('input'));
    }
    fixture.detectChanges();

    await component.submit();
    fixture.detectChanges();

    expect(authMock.login).toHaveBeenCalledWith('K7M9P2X4');
    expect(loggedInSpy).toHaveBeenCalledTimes(1);
    expect(component.error()).toBe('');
    expect(component.cooldownSec()).toBe(0);
    expect(getEl('z-alert')).toBeNull();
    expect(input?.getAttribute('aria-invalid')).toBe('false');
  });

  it('shows error alert, marks input invalid, and restores focus on failed submit', async () => {
    authMock.login.mockImplementationOnce(async () => {
      authMock.lastError.set('Der eingegebene Zugangscode ist ungültig.');
      return false;
    });
    const input = getEl<HTMLInputElement>('#zenit-token');
    const focusSpy = input ? vi.spyOn(input, 'focus') : null;

    component.onCodeChange('BADCODE1');
    await component.submit();
    fixture.detectChanges();

    const alert = getEl('z-alert');
    expect(alert?.classList.contains('z-alert--danger')).toBe(true);
    expect(alert?.textContent).toContain('Anmeldung fehlgeschlagen');
    expect(alert?.textContent).toContain('Der eingegebene Zugangscode ist ungültig.');
    expect(input?.getAttribute('aria-invalid')).toBe('true');
    expect(input?.getAttribute('aria-describedby')).toContain('zenit-login-error');
    expect(focusSpy).toHaveBeenCalledTimes(1);
  });

  it('uses fallback error message when AuthService leaves lastError empty', async () => {
    authMock.login.mockResolvedValueOnce(false);
    authMock.lastError.set('');

    await component.submit();
    fixture.detectChanges();

    expect(getEl('z-alert')?.textContent).toContain(
      'Der eingegebene Zugangscode ist ungültig oder der Server ist nicht erreichbar.',
    );
  });

  it('displays an existing auth.lastError signal immediately', () => {
    authMock.lastError.set('Deine Sitzung ist abgelaufen.');
    fixture.detectChanges();

    expect(getEl('z-alert')?.textContent).toContain('Deine Sitzung ist abgelaufen.');
    expect(getEl<HTMLInputElement>('#zenit-token')?.getAttribute('aria-invalid')).toBe('true');
  });

  it('prevents duplicate submissions while auth.checking is true', async () => {
    authMock.checking.set(true);
    fixture.detectChanges();

    await component.submit();

    expect(authMock.login).not.toHaveBeenCalled();
  });

  it('manages HTTP 429 cooldown from auth.retryAfterSeconds and avoids live-region tick spam', async () => {
    vi.useFakeTimers();

    authMock.retryAfterSeconds.set(2);
    fixture.detectChanges();

    const errorRegion = getEl('.login-error-region');
    const statusRegion = getEl('.z-visually-hidden[role="status"]');
    const submitBtn = getEl<HTMLButtonElement>('button[type="submit"]');
    const input = getEl<HTMLInputElement>('#zenit-token');

    expect(component.cooldownSec()).toBe(2);
    expect(getEl('z-alert')?.classList.contains('z-alert--warning')).toBe(true);
    expect(getEl('z-alert')?.textContent).toContain('Zu viele Anmeldeversuche (HTTP 429)');
    expect(errorRegion?.getAttribute('role')).toBeNull();
    expect(errorRegion?.getAttribute('aria-live')).toBe('off');
    expect(statusRegion?.textContent?.trim()).toContain('2 Sekunden');
    expect(submitBtn?.disabled).toBe(true);
    expect(input?.getAttribute('aria-invalid')).toBe('false');
    expect(input?.getAttribute('aria-describedby')).toContain('zenit-login-error');

    await component.submit();
    expect(authMock.login).not.toHaveBeenCalled();

    vi.advanceTimersByTime(1000);
    fixture.detectChanges();

    expect(component.cooldownSec()).toBe(1);
    expect(getEl('z-alert')?.textContent).toContain('1 Sekunde');
    expect(statusRegion?.textContent?.trim()).toContain('2 Sekunden');

    vi.advanceTimersByTime(1000);
    fixture.detectChanges();

    expect(component.cooldownSec()).toBe(0);
    expect(statusRegion?.textContent?.trim()).toBe('');
    expect(errorRegion?.getAttribute('role')).toBe('alert');
    expect(errorRegion?.getAttribute('aria-live')).toBe('assertive');
    expect(submitBtn?.disabled).toBe(false);
  });

  it('starts cooldown when submit returns false with retryAfterSeconds and clears timer on destroy', async () => {
    vi.useFakeTimers();
    const clearIntervalSpy = vi.spyOn(globalThis, 'clearInterval');
    authMock.login.mockImplementationOnce(async () => {
      authMock.retryAfterSeconds.set(3);
      return false;
    });

    await component.submit();
    fixture.detectChanges();

    expect(component.cooldownSec()).toBe(3);

    clearIntervalSpy.mockClear();
    fixture.destroy();
    expect(clearIntervalSpy).toHaveBeenCalledTimes(1);

    vi.advanceTimersByTime(3000);
    expect(component.cooldownSec()).toBe(3);
    clearIntervalSpy.mockRestore();
  });
});
