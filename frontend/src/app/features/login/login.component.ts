import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZAlert, ZButton, ZField, ZIcon, ZInput, ZPanel } from 'zenit-ui';
import { AuthService } from '../../core/auth.service';

@Component({
  selector: 'app-login',
  imports: [FormsModule, ZPanel, ZField, ZInput, ZButton, ZAlert, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ops-login-wrap">
      <div class="ops-login-card z-stack">
        <div class="z-cluster">
          <span class="ops-brand__mark">Z</span>
          <div>
            <h1 class="heading-1" style="margin: 0;">Zenit Ops</h1>
            <p class="body-sm z-muted" style="margin: 0;">DevOps &amp; Multi-Agent Workstation</p>
          </div>
        </div>

        <z-panel title="Netzwerk-Zugangscode erforderlich">
          <form class="z-stack" (ngSubmit)="submit()">
            <p class="body-sm z-muted" style="margin: 0;">
              Du greifst über das Netzwerk zu. Gib den 8-stelligen LAN-Code aus Zenit Ops (lokal unter
              <span class="z-mono">127.0.0.1</span> ist kein Code nötig) oder aus
              <span class="z-mono">~/.zenit-ops/.access_token</span> ein.
            </p>

            @if (displayError()) {
              <z-alert
                [status]="cooldownSec() > 0 ? 'warning' : 'danger'"
                [title]="cooldownSec() > 0 ? 'Zu viele Anmeldeversuche (HTTP 429)' : 'Anmeldung fehlgeschlagen'"
              >
                {{ displayError() }}
              </z-alert>
            }

            <z-field label="Zugangscode" for="zenit-token" hint="Wird lokal im Browser gespeichert (localStorage).">
              <input
                zInput
                id="zenit-token"
                name="token"
                type="password"
                autocomplete="current-password"
                [mono]="true"
                [(ngModel)]="code"
                placeholder="z. B. K7M9P2X4"
              />
            </z-field>

            <button
              zBtn="primary"
              type="submit"
              [block]="true"
              [loading]="auth.checking()"
              [disabled]="cooldownSec() > 0"
            >
              <z-icon [name]="cooldownSec() > 0 ? 'hourglass_top' : 'lock_open'" size="sm" />
              @if (cooldownSec() > 0) {
                Bitte {{ cooldownSec() }}&nbsp;s warten…
              } @else {
                Workstation entsperren
              }
            </button>
          </form>
        </z-panel>
      </div>
    </div>
  `,
})
export class LoginComponent {
  readonly auth = inject(AuthService);
  private readonly destroyRef = inject(DestroyRef);
  readonly loggedIn = output<void>();

  code = '';
  readonly error = signal<string>('');
  readonly cooldownSec = signal<number>(0);

  private cooldownTimer: ReturnType<typeof setInterval> | null = null;

  readonly displayError = computed<string>(() => {
    const secs = this.cooldownSec();
    if (secs > 0) {
      return `Zu viele fehlgeschlagene Anmeldeversuche. Bitte warte noch ${secs} ${secs === 1 ? 'Sekunde' : 'Sekunden'} und versuche es erneut.`;
    }
    return this.error() || this.auth.lastError();
  });

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.clearCooldownTimer();
    });

    effect(() => {
      const retryAfter = this.auth.retryAfterSeconds();
      if (retryAfter > 0) {
        this.startCooldown(retryAfter);
      }
    });
  }

  async submit(): Promise<void> {
    if (this.cooldownSec() > 0) return;
    this.error.set('');
    const ok = await this.auth.login(this.code);
    if (ok) {
      this.clearCooldownTimer();
      this.cooldownSec.set(0);
      this.loggedIn.emit();
    } else {
      const retryAfter = this.auth.retryAfterSeconds();
      if (retryAfter > 0) {
        this.startCooldown(retryAfter);
      }
      this.error.set(
        this.auth.lastError() ||
          'Der eingegebene Zugangscode ist ungültig oder der Server ist nicht erreichbar.',
      );
    }
  }

  private startCooldown(seconds: number): void {
    this.clearCooldownTimer();
    const initial = Math.max(1, Math.ceil(seconds));
    this.cooldownSec.set(initial);
    this.cooldownTimer = setInterval(() => {
      const next = this.cooldownSec() - 1;
      if (next <= 0) {
        this.cooldownSec.set(0);
        this.clearCooldownTimer();
      } else {
        this.cooldownSec.set(next);
      }
    }, 1000);
  }

  private clearCooldownTimer(): void {
    if (this.cooldownTimer) {
      clearInterval(this.cooldownTimer);
      this.cooldownTimer = null;
    }
  }
}
