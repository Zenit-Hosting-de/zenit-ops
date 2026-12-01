import { ChangeDetectionStrategy, Component, inject, output, signal } from '@angular/core';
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

            @if (error()) {
              <z-alert status="danger" title="Anmeldung fehlgeschlagen">
                {{ error() }}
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

            <button zBtn="primary" type="submit" [block]="true" [loading]="auth.checking()">
              <z-icon name="lock_open" size="sm" />
              Workstation entsperren
            </button>
          </form>
        </z-panel>
      </div>
    </div>
  `,
})
export class LoginComponent {
  readonly auth = inject(AuthService);
  readonly loggedIn = output<void>();

  code = '';
  readonly error = signal<string>('');

  async submit(): Promise<void> {
    this.error.set('');
    const ok = await this.auth.login(this.code);
    if (ok) {
      this.loggedIn.emit();
    } else {
      this.error.set('Der eingegebene Zugangscode ist ungültig oder der Server ist nicht erreichbar.');
    }
  }
}
