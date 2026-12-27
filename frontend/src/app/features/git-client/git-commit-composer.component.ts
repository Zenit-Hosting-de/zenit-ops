import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import type { ElementRef } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import type { GitSyncResult } from '../../core/forge-sync.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import type { WorkingTreeStatus } from '../../core/git-client.models';
import type { DiffReviewReport } from '../../core/models';
import { extractError } from '../../core/utils/error.util';
import {
  CONVENTIONAL_PREFIXES,
  detectConventionalPrefix,
  findingBadgeStatus,
  subjectCounterTitle,
  toggleConventionalPrefix,
} from './git-client-ui.util';

@Component({
  selector: 'app-git-commit-composer',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-commit-composer.component.html',
  styleUrl: './git-commit-composer.component.css',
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
  private readonly destroyRef = inject(DestroyRef);

  private readonly subjectInput = viewChild<ElementRef<HTMLInputElement>>('subjectInput');

  readonly conventionalPrefixes = CONVENTIONAL_PREFIXES;
  readonly findingBadgeStatus = findingBadgeStatus;

  readonly commitSubject = signal<string>('');
  readonly commitBody = signal<string>('');
  readonly commitAmend = signal<boolean>(false);
  readonly commitStageAll = signal<boolean>(false);
  readonly committing = signal<boolean>(false);
  readonly committingAndPushing = signal<boolean>(false);

  // Pre-commit Security & Diff-Scan state
  readonly scanningDiff = signal<boolean>(false);
  readonly scanReport = signal<DiffReviewReport | null>(null);
  readonly scanError = signal<string>('');

  private lastContextKey = '';
  private scanSeq = 0;
  private prefixFocusTimer: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      if (this.prefixFocusTimer !== null) {
        clearTimeout(this.prefixFocusTimer);
        this.prefixFocusTimer = null;
      }
    });

    effect(() => {
      const key = `${this.workspaceId()}::${this.layerId()}`;
      if (key !== this.lastContextKey) {
        this.lastContextKey = key;
        untracked(() => this.clearScanReport());
      }
    });
  }

  readonly subjectLength = computed<number>(() => this.commitSubject().length);

  readonly subjectCounterTitle = computed<string>(() =>
    subjectCounterTitle(this.subjectLength()),
  );

  readonly activeConventionalPrefix = computed<string>(() =>
    detectConventionalPrefix(this.commitSubject()),
  );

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

  applyConventionalPrefix(prefix: string): void {
    const nextValue = toggleConventionalPrefix(this.commitSubject(), prefix);
    this.commitSubject.set(nextValue);
    if (this.prefixFocusTimer !== null) {
      clearTimeout(this.prefixFocusTimer);
    }
    this.prefixFocusTimer = setTimeout(() => {
      this.prefixFocusTimer = null;
      const el = this.subjectInput()?.nativeElement;
      if (el) {
        el.focus();
        el.setSelectionRange(nextValue.length, nextValue.length);
      }
    }, 0);
  }

  onComposerKeydown(ev: KeyboardEvent): void {
    if (ev.key !== 'Enter' || !(ev.ctrlKey || ev.metaKey)) return;
    ev.preventDefault();
    if (this.committing() || this.committingAndPushing() || !this.canCommit()) return;
    void this.submitCommit(ev.shiftKey);
  }

  onAmendToggle(checked: boolean): void {
    this.commitAmend.set(checked);
    if (checked && !this.commitSubject().trim()) {
      const prev = this.status()?.lastCommitSubject;
      if (prev) this.commitSubject.set(prev);
    }
  }

  async runSecurityDiffScan(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    const seq = ++this.scanSeq;
    this.scanningDiff.set(true);
    this.scanError.set('');
    try {
      const rep = await this.gitApi.scanDiffReview(wsId, {
        layerId: this.layerId() || undefined,
        scope: 'staged',
      });
      if (seq !== this.scanSeq) return;
      this.scanReport.set({
        ...rep,
        findings: rep.findings ?? [],
      });
      if (rep.criticalCount > 0) {
        this.toast.error(
          `Security-Scan: ${rep.criticalCount} kritische Befunde im gestagten Diff entdeckt!`,
        );
      } else if (rep.warningCount > 0) {
        this.toast.warning(
          `Security-Scan: ${rep.warningCount} Warnung(en) im gestagten Diff gefunden.`,
        );
      } else {
        this.toast.success('Security & Diff-Scan abgeschlossen — keine kritischen Befunde.');
      }
    } catch (err: unknown) {
      if (seq !== this.scanSeq) return;
      this.scanReport.set(null);
      const msg = extractError(err, 'Security & Diff-Scan fehlgeschlagen.');
      this.scanError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.scanSeq) {
        this.scanningDiff.set(false);
      }
    }
  }

  applySuggestedCommit(suggested: string): void {
    const trimmed = suggested.trim();
    if (!trimmed) return;
    this.commitSubject.set(trimmed);
  }

  clearScanReport(): void {
    this.scanSeq++;
    this.scanReport.set(null);
    this.scanError.set('');
    this.scanningDiff.set(false);
  }

  async submitCommit(push: boolean): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !this.canCommit() || this.committing() || this.committingAndPushing()) return;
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
        this.clearScanReport();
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
