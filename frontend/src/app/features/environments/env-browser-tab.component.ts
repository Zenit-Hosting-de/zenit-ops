import {
  ChangeDetectionStrategy,
  Component,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { EnvironmentsApiService } from '../../core/environments-api.service';
import {
  EnvBrowserTestResult,
  EnvCredential,
  Environment,
} from '../../core/environments.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { findingSeverityStatus, makeClientId } from './environments-ui.util';

@Component({
  selector: 'app-env-browser-tab',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-browser-tab.component.html',
  styleUrl: './env-browser-tab.component.css',
})
export class EnvBrowserTabComponent {
  private readonly api = inject(EnvironmentsApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);

  readonly workspaceId = input.required<string>();
  readonly selectedEnv = input<Environment | null>(null);
  readonly isCreatingNew = input.required<boolean>();
  readonly savingEnv = input.required<boolean>();
  readonly credentials = input.required<readonly EnvCredential[]>();
  readonly resetToken = input<number>(0);

  readonly saveCredentials = output<EnvCredential[]>();
  readonly errorChange = output<string | null>();

  readonly editingCredId = signal<string | null>(null);
  readonly credLabel = signal<string>('');
  readonly credRole = signal<string>('');
  readonly credUsername = signal<string>('');
  readonly credPassword = signal<string>('');
  readonly credLoginUrl = signal<string>('');
  readonly credContext = signal<string>('');

  readonly browserTestUrl = signal<string>('');
  readonly browserTestCredId = signal<string>('');
  readonly browserTestMode = signal<'audit' | 'ai_qa'>('audit');
  readonly browserTestInstructions = signal<string>('');
  readonly runningBrowserTest = signal<boolean>(false);
  readonly browserTestResult = signal<EnvBrowserTestResult | null>(null);

  readonly findingSeverityStatus = findingSeverityStatus;

  constructor() {
    effect(() => {
      const env = this.selectedEnv();
      untracked(() => {
        if (env) {
          this.browserTestUrl.set(env.baseUrl ?? '');
          this.browserTestCredId.set(env.credentials?.[0]?.id ?? '');
        }
      });
    });

    effect(() => {
      this.resetToken();
      untracked(() => {
        this.browserTestResult.set(null);
        this.resetCredentialForm();
      });
    });
  }

  editCredential(cred: EnvCredential): void {
    this.editingCredId.set(cred.id);
    this.credLabel.set(cred.label ?? '');
    this.credRole.set(cred.role ?? '');
    this.credUsername.set(cred.username ?? '');
    this.credPassword.set('');
    this.credLoginUrl.set(cred.loginUrl ?? '');
    this.credContext.set(cred.context ?? cred.notes ?? '');
  }

  resetCredentialForm(): void {
    this.editingCredId.set(null);
    this.credLabel.set('');
    this.credRole.set('');
    this.credUsername.set('');
    this.credPassword.set('');
    this.credLoginUrl.set('');
    this.credContext.set('');
  }

  saveCredential(): void {
    const label = this.credLabel().trim();
    const username = this.credUsername().trim();
    if (!label || !username) return;

    const current = this.credentials();
    const editId = this.editingCredId();
    let next: EnvCredential[];

    if (editId) {
      next = current.map((c) => {
        if (c.id !== editId) return c;
        return {
          ...c,
          label,
          role: this.credRole().trim() || undefined,
          username,
          password: this.credPassword() ? this.credPassword() : undefined,
          loginUrl: this.credLoginUrl().trim() || undefined,
          context: this.credContext().trim() || undefined,
        };
      });
    } else {
      const created: EnvCredential = {
        id: makeClientId('cred'),
        label,
        role: this.credRole().trim() || undefined,
        username,
        password: this.credPassword() || undefined,
        loginUrl: this.credLoginUrl().trim() || undefined,
        context: this.credContext().trim() || undefined,
      };
      next = [...current, created];
    }

    this.resetCredentialForm();
    this.saveCredentials.emit(next);
  }

  deleteCredential(credId: string): void {
    const next = this.credentials().filter((c) => c.id !== credId);
    if (this.browserTestCredId() === credId) {
      this.browserTestCredId.set('');
    }
    this.saveCredentials.emit(next);
  }

  async runBrowserTest(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.runningBrowserTest.set(true);
    this.errorChange.emit(null);
    try {
      const res = await this.api.runBrowserTest(wsId, env.id, {
        mode: this.browserTestMode(),
        url: this.browserTestUrl().trim() || env.baseUrl || undefined,
        credentialId: this.browserTestCredId() || undefined,
        instructions: this.browserTestInstructions().trim() || undefined,
        provider: this.state.activeProvider() || undefined,
      });
      if (this.selectedEnv()?.id !== env.id) return;
      this.browserTestResult.set(res);
      this.toast.success(
        res.mode === 'ai_qa'
          ? 'KI Browser-QA Agent wurde gestartet.'
          : 'Browser-Audit abgeschlossen.',
      );
    } catch (err: unknown) {
      if (this.selectedEnv()?.id === env.id) {
        this.errorChange.emit(extractError(err));
      }
    } finally {
      this.runningBrowserTest.set(false);
    }
  }
}
