import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZButton, ZCheckbox, ZField, ZIcon, ZInput, ZPanel, ZToast } from 'zenit-ui';
import { GitSyncResult } from '../../core/forge-sync.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { WorkingTreeStatus } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';

@Component({
  selector: 'app-git-commit-composer',
  standalone: true,
  imports: [FormsModule, ZButton, ZCheckbox, ZField, ZIcon, ZInput, ZPanel],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gcc-composer {
      display: grid;
      gap: var(--space-3);
    }

    .gcc-textarea {
      width: 100%;
      min-height: calc(var(--space-9) * 1.6);
      resize: vertical;
      font-family: var(--font-mono);
    }

    .gcc-checks {
      display: grid;
      gap: var(--space-2);
    }
  `,
  template: `
    <z-panel title="Commit-Composer">
      <form class="gcc-composer" (ngSubmit)="submitCommit(false)">
        <z-field label="Commit-Betreff (Subject)" for="git-commit-subject" [hint]="commitHint()">
          <input
            zInput
            id="git-commit-subject"
            name="commitSubject"
            type="text"
            placeholder="z. B. feat: neues Feature implementiert"
            [ngModel]="commitSubject()"
            (ngModelChange)="commitSubject.set($event)"
          />
        </z-field>

        <z-field label="Beschreibung (Body, optional)" for="git-commit-body">
          <textarea
            zInput
            id="git-commit-body"
            name="commitBody"
            class="gcc-textarea"
            rows="4"
            placeholder="Optionale Details, Kontext oder Breaking Changes …"
            [ngModel]="commitBody()"
            (ngModelChange)="commitBody.set($event)"
          ></textarea>
        </z-field>

        <div class="gcc-checks" role="group" aria-label="Commit-Optionen">
          <z-checkbox [checked]="commitAmend()" (checkedChange)="onAmendToggle($event)">
            Letzten Commit ändern (--amend)
          </z-checkbox>

          <z-checkbox [checked]="commitStageAll()" (checkedChange)="commitStageAll.set($event)">
            Alle Änderungen automatisch stagen
          </z-checkbox>

          <z-checkbox [checked]="useTokenHttps()" (checkedChange)="useTokenHttpsChange.emit($event)">
            Token-Auth über HTTPS erzwingen
          </z-checkbox>
        </div>

        <div class="z-cluster">
          <button
            zBtn="secondary"
            type="submit"
            [loading]="committing()"
            [disabled]="!canCommit() || committingAndPushing()"
          >
            <z-icon name="check_circle" size="sm" />
            Commit
          </button>

          <button
            zBtn="primary"
            type="button"
            [loading]="committingAndPushing()"
            [disabled]="!canCommit() || committing()"
            (click)="submitCommit(true)"
          >
            <z-icon name="upload" size="sm" />
            Commit &amp; Push (Token)
          </button>
        </div>
      </form>
    </z-panel>
  `,
})
export class GitCommitComposerComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly status = input<WorkingTreeStatus | null>(null);
  readonly detectedInstanceId = input<string>('');
  readonly useTokenHttps = input<boolean>(true);

  readonly committed = output<void>();
  readonly pushResultReceived = output<GitSyncResult>();
  readonly useTokenHttpsChange = output<boolean>();

  private readonly gitApi = inject(GitClientApiService);
  private readonly toast = inject(ZToast);

  readonly commitSubject = signal<string>('');
  readonly commitBody = signal<string>('');
  readonly commitAmend = signal<boolean>(false);
  readonly commitStageAll = signal<boolean>(false);
  readonly committing = signal<boolean>(false);
  readonly committingAndPushing = signal<boolean>(false);

  readonly canCommit = computed<boolean>(() => {
    const st = this.status();
    if (!this.workspaceId() || !st || !st.isGitRepo) return false;
    const hasMessage = this.commitSubject().trim().length > 0;
    if (!hasMessage && !this.commitAmend()) return false;
    return this.commitAmend() || this.commitStageAll() || (st.staged && st.staged.length > 0);
  });

  readonly commitHint = computed<string>(() => {
    const st = this.status();
    if (this.commitAmend()) {
      return st?.lastCommitSubject
        ? `Ändert den letzten Commit („${st.lastCommitSubject}“).`
        : 'Ändert den letzten lokalen Commit (--amend).';
    }
    const stagedCount = st?.staged?.length ?? 0;
    if (stagedCount > 0) return `${stagedCount} Datei(en) zum Commit vorgemerkt.`;
    if (this.commitStageAll()) {
      return 'Alle offenen Änderungen werden vor dem Commit automatisch gestaged.';
    }
    return 'Stage mindestens eine Datei oder aktiviere „Alle Änderungen automatisch stagen“.';
  });

  onAmendToggle(checked: boolean): void {
    this.commitAmend.set(checked);
    if (checked && !this.commitSubject().trim()) {
      const prev = this.status()?.lastCommitSubject;
      if (prev) this.commitSubject.set(prev);
    }
  }

  async submitCommit(push: boolean): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !this.canCommit()) return;
    const subject = this.commitSubject().trim() || this.status()?.lastCommitSubject || '';
    if (!subject) {
      this.toast.warning('Bitte einen Commit-Betreff angeben.');
      return;
    }

    if (push) this.committingAndPushing.set(true);
    else this.committing.set(true);

    try {
      const res = await this.gitApi.commit(wsId, {
        layerId: this.layerId() || undefined,
        message: subject,
        body: this.commitBody().trim() || undefined,
        amend: this.commitAmend(),
        stageAll: this.commitStageAll(),
        push,
        instanceId: this.detectedInstanceId() || undefined,
        useTokenHttps: this.useTokenHttps(),
      });

      if (res.pushResult) {
        this.pushResultReceived.emit(res.pushResult);
      }

      if (res.commit?.ok) {
        this.commitSubject.set('');
        this.commitBody.set('');
        this.commitAmend.set(false);
        const short = res.commit.short ? ` (${res.commit.short})` : '';
        if (push) {
          if (res.pushResult?.ok) {
            this.toast.success(`Commit${short} erstellt und erfolgreich gepusht.`);
          } else {
            this.toast.warning(
              `Commit${short} lokal erstellt, aber Push fehlgeschlagen: ${res.pushResult?.error || 'Siehe Details'}`,
            );
          }
        } else {
          this.toast.success(`Commit${short} erstellt.`);
        }
      } else {
        this.toast.error(res.commit?.error || 'Commit fehlgeschlagen.');
      }

      this.committed.emit();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, push ? 'Commit & Push fehlgeschlagen.' : 'Commit fehlgeschlagen.'),
      );
    } finally {
      this.committing.set(false);
      this.committingAndPushing.set(false);
    }
  }
}
