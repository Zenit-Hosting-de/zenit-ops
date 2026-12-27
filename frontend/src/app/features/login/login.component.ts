import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZAlert, ZButton, ZField, ZIcon, ZInput, ZPanel } from 'zenit-ui';
import { AuthService } from '../../core/auth.service';

@Component({
  selector: 'app-login',
  standalone: true,
  imports: [FormsModule, ZPanel, ZField, ZInput, ZButton, ZAlert, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './login.component.html',
  styleUrl: './login.component.css',
})
export class LoginComponent {
  readonly auth = inject(AuthService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly codeInput = viewChild<ElementRef<HTMLInputElement>>('codeInput');
  readonly loggedIn = output<void>();

  readonly code = signal<string>('');
  readonly showCode = signal<boolean>(false);
  readonly error = signal<string>('');
  readonly cooldownSec = signal<number>(0);
  readonly cooldownAnnouncement = signal<string>('');

  private cooldownTimer: ReturnType<typeof setInterval> | null = null;

  readonly displayError = computed<string>(() => {
    const secs = this.cooldownSec();
    if (secs > 0) {
      return `Zu viele fehlgeschlagene Anmeldeversuche. Bitte warte noch ${secs} ${secs === 1 ? 'Sekunde' : 'Sekunden'} und versuche es erneut.`;
    }
    return this.error() || this.auth.lastError();
  });

  readonly hasFieldError = computed<boolean>(() => {
    return this.cooldownSec() === 0 && Boolean(this.displayError());
  });

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.clearCooldownTimer();
    });

    effect(() => {
      const retryAfter = this.auth.retryAfterSeconds();
      if (retryAfter > 0) {
        untracked(() => {
          this.startCooldown(retryAfter);
        });
      }
    });
  }

  onCodeChange(value: string): void {
    this.code.set(value);
  }

  toggleCodeVisibility(): void {
    this.showCode.update((visible) => !visible);
  }

  async submit(): Promise<void> {
    if (this.cooldownSec() > 0 || this.auth.checking()) return;
    this.error.set('');
    const ok = await this.auth.login(this.code());
    if (ok) {
      this.clearCooldownTimer();
      this.cooldownSec.set(0);
      this.cooldownAnnouncement.set('');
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
      if (this.cooldownSec() === 0) {
        this.codeInput()?.nativeElement.focus();
      }
    }
  }

  private startCooldown(seconds: number): void {
    this.clearCooldownTimer();
    const initial = Math.max(1, Math.ceil(seconds));
    this.cooldownSec.set(initial);
    this.cooldownAnnouncement.set(
      `Zu viele fehlgeschlagene Anmeldeversuche. Bitte warte noch ${initial} ${initial === 1 ? 'Sekunde' : 'Sekunden'} und versuche es erneut.`,
    );
    this.cooldownTimer = setInterval(() => {
      const next = this.cooldownSec() - 1;
      if (next <= 0) {
        this.cooldownSec.set(0);
        this.cooldownAnnouncement.set('');
        this.clearCooldownTimer();
      } else {
        this.cooldownSec.set(next);
      }
    }, 1000);
  }

  private clearCooldownTimer(): void {
    if (this.cooldownTimer !== null) {
      clearInterval(this.cooldownTimer);
      this.cooldownTimer = null;
    }
  }
}
