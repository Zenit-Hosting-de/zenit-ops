import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import { GitSyncResult } from '../../core/forge-sync.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { WorkingTreeStatus } from '../../core/git-client.models';
import { DiffFinding, DiffReviewReport } from '../../core/models';
import { extractError } from '../../core/utils/error.util';

const CONVENTIONAL_PREFIXES = ['feat:', 'fix:', 'refactor:', 'docs:', 'chore:', 'test:'] as const;
const CONVENTIONAL_PREFIX_RE = /^(feat|fix|refactor|docs|chore|test)(\([^)]*\))?(!)?:\s*/i;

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
  styles: `
    .gcc-composer {
      display: grid;
      gap: var(--space-3);
    }

    .gcc-subject-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gcc-prefix-chips {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
    }

    .gcc-prefix-chip {
      display: inline-flex;
      align-items: center;
      padding: 2px var(--space-2);
      border: 1px solid var(--border);
      border-radius: var(--radius-full);
      background: var(--surface-raised);
      color: var(--text-muted);
      font-family: var(--font-mono);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
    }

    .gcc-prefix-chip:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
      color: var(--text);
    }

    .gcc-prefix-chip--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--text);
    }

    .gcc-char-count {
      color: var(--text-subtle);
      font-family: var(--font-mono);
      font-variant-numeric: tabular-nums;
      white-space: nowrap;
      margin-left: auto;
    }

    .gcc-char-count--warning {
      color: var(--warning);
    }

    .gcc-char-count--danger {
      color: var(--danger);
      font-weight: 600;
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

    .gcc-shortcut-hint {
      color: var(--text-subtle);
    }

    .gcc-scan-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gcc-scan-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gcc-finding-list {
      display: grid;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 3.5);
      overflow-y: auto;
    }

    .gcc-finding-row {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gcc-finding-row--critical {
      border-left: 3px solid var(--danger);
    }

    .gcc-finding-row--warning {
      border-left: 3px solid var(--warning);
    }

    .gcc-snippet {
      margin: 0;
      padding: var(--space-1) var(--space-2);
      background: var(--surface-raised);
      border-radius: var(--radius-sm);
      overflow-x: auto;
      white-space: pre-wrap;
      word-break: break-all;
      color: var(--text-muted);
    }
  `,
  template: `
    <z-panel title="Commit-Composer">
      <div class="z-cluster" zPanelActions>
        <button
          zBtn="secondary"
          size="sm"
          type="button"
          [loading]="scanningDiff()"
          [disabled]="!workspaceId() || !(status()?.isGitRepo ?? true)"
          (click)="runSecurityDiffScan()"
        >
          <z-icon name="security" size="sm" />
          Security &amp; Diff-Scan
        </button>
      </div>

      <form class="gcc-composer" (ngSubmit)="submitCommit(false)" (keydown)="onComposerKeydown($event)">
        @if (scanError()) {
          <z-alert status="danger" title="Security &amp; Diff-Scan fehlgeschlagen" icon="error">
            {{ scanError() }}
          </z-alert>
        }

        @if (scanReport(); as rep) {
          <div class="gcc-scan-box" role="region" aria-label="Security und Diff-Scan Ergebnis">
            <div class="gcc-scan-head">
              <div class="z-cluster">
                <z-badge
                  [status]="rep.criticalCount > 0 ? 'danger' : rep.warningCount > 0 ? 'warning' : 'success'"
                  [dot]="true"
                >
                  @if (rep.criticalCount > 0) {
                    {{ rep.criticalCount }} kritisch
                  } @else if (rep.warningCount > 0) {
                    {{ rep.warningCount }} Warnung(en)
                  } @else {
                    Sicher zum Committen
                  }
                </z-badge>
                <z-badge status="neutral">Staged: {{ rep.changedFiles }} Datei(en)</z-badge>
                <span class="mono-sm" style="color: var(--success);">+{{ rep.additions }}</span>
                <span class="mono-sm" style="color: var(--danger);">-{{ rep.deletions }}</span>
                @if (rep.warningCount > 0 && rep.criticalCount > 0) {
                  <z-badge status="warning">{{ rep.warningCount }} Warnungen</z-badge>
                }
                @if (rep.infoCount > 0) {
                  <z-badge status="info">{{ rep.infoCount }} Info</z-badge>
                }
              </div>

              <div class="z-cluster">
                @if (rep.suggestedCommit) {
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="applySuggestedCommit(rep.suggestedCommit)"
                  >
                    <z-icon name="auto_awesome" size="sm" />
                    Vorschlag übernehmen
                  </button>
                }
                <button
                  zBtn="ghost"
                  size="sm"
                  [iconOnly]="true"
                  type="button"
                  title="Scan-Bericht schließen"
                  aria-label="Scan-Bericht schließen"
                  (click)="clearScanReport()"
                >
                  <z-icon name="close" size="sm" />
                </button>
              </div>
            </div>

            @if (rep.findings.length > 0) {
              <div class="gcc-finding-list">
                @for (finding of rep.findings; track $index) {
                  <div
                    class="gcc-finding-row"
                    [class.gcc-finding-row--critical]="finding.severity === 'critical'"
                    [class.gcc-finding-row--warning]="finding.severity === 'warning'"
                  >
                    <div class="z-cluster">
                      <z-badge [status]="findingBadgeStatus(finding)">
                        {{ finding.severity.toUpperCase() }}
                      </z-badge>
                      <z-badge status="neutral">{{ finding.category }}</z-badge>
                      <span class="mono-sm">
                        {{ finding.file }}{{ finding.line ? ':' + finding.line : '' }}
                      </span>
                    </div>
                    <span class="body-sm">{{ finding.message }}</span>
                    @if (finding.snippet) {
                      <code class="gcc-snippet mono-sm">{{ finding.snippet }}</code>
                    }
                  </div>
                }
              </div>
            } @else {
              <p class="caption z-muted" style="margin: 0;">
                Keine Secrets, Debug-Reste oder geschützten Dateien im gestagten Diff gefunden.
              </p>
            }
          </div>
        }

        <div class="gcc-subject-bar">
          <div class="gcc-prefix-chips" role="group" aria-label="Conventional Commit Präfixe">
            @for (prefix of conventionalPrefixes; track prefix) {
              <button
                type="button"
                class="gcc-prefix-chip mono-sm"
                [class.gcc-prefix-chip--active]="activeConventionalPrefix() === prefix"
                [attr.aria-pressed]="activeConventionalPrefix() === prefix"
                (click)="applyConventionalPrefix(prefix)"
              >
                {{ prefix }}
              </button>
            }
          </div>

          <span
            class="gcc-char-count mono-sm"
            [class.gcc-char-count--warning]="subjectLength() > 50 && subjectLength() <= 72"
            [class.gcc-char-count--danger]="subjectLength() > 72"
            [title]="subjectCounterTitle()"
            aria-live="polite"
          >
            {{ subjectLength() }} / 72
          </span>
        </div>

        <z-field label="Commit-Betreff (Subject)" for="git-commit-subject" [hint]="commitHint()">
          <input
            #subjectInput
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
            title="Commit (Strg+Enter / Cmd+Enter)"
            [loading]="committing()"
            [disabled]="!canCommit() || committingAndPushing()"
          >
            <z-icon name="check_circle" size="sm" />
            Commit
          </button>

          <button
            zBtn="primary"
            type="button"
            title="Commit & Push (Strg+Shift+Enter / Cmd+Shift+Enter)"
            [loading]="committingAndPushing()"
            [disabled]="!canCommit() || committing()"
            (click)="submitCommit(true)"
          >
            <z-icon name="upload" size="sm" />
            Commit &amp; Push (Token)
          </button>

          <button
            zBtn="ghost"
            size="sm"
            type="button"
            [loading]="scanningDiff()"
            [disabled]="!workspaceId() || !(status()?.isGitRepo ?? true)"
            (click)="runSecurityDiffScan()"
          >
            <z-icon name="shield" size="sm" />
            Staged prüfen
          </button>
        </div>

        <span class="caption gcc-shortcut-hint">
          Strg+Enter: Commit · Strg+Shift+Enter: Commit &amp; Push
        </span>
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

  private readonly subjectInput = viewChild<ElementRef<HTMLInputElement>>('subjectInput');

  readonly conventionalPrefixes = CONVENTIONAL_PREFIXES;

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

  constructor() {
    effect(() => {
      const key = `${this.workspaceId()}::${this.layerId()}`;
      if (key !== this.lastContextKey) {
        this.lastContextKey = key;
        untracked(() => this.clearScanReport());
      }
    });
  }

  readonly subjectLength = computed<number>(() => this.commitSubject().length);

  readonly subjectCounterTitle = computed<string>(() => {
    const len = this.subjectLength();
    if (len > 72) return 'Empfohlene Maximallänge von 72 Zeichen überschritten.';
    if (len > 50) return 'Empfohlene Richtlänge von 50 Zeichen überschritten.';
    return 'Zeichenanzahl des Commit-Betreffs (Empfehlung: max. 50–72 Zeichen).';
  });

  readonly activeConventionalPrefix = computed<string>(() => {
    const match = this.commitSubject().match(CONVENTIONAL_PREFIX_RE);
    return match ? `${match[1].toLowerCase()}:` : '';
  });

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
    const nextType = prefix.replace(/:$/, '');
    const current = this.commitSubject();
    const match = current.match(CONVENTIONAL_PREFIX_RE);
    let nextValue: string;
    if (match) {
      const currentType = match[1].toLowerCase();
      const scope = match[2] ?? '';
      const bang = match[3] ?? '';
      const rest = current.slice(match[0].length);
      if (currentType === nextType.toLowerCase()) {
        nextValue = rest;
      } else {
        nextValue = `${nextType}${scope}${bang}: ${rest}`;
      }
    } else {
      const trimmedStart = current.trimStart();
      nextValue = trimmedStart ? `${nextType}: ${trimmedStart}` : `${nextType}: `;
    }
    this.commitSubject.set(nextValue);
    setTimeout(() => {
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

  findingBadgeStatus(finding: DiffFinding): ZBadgeStatus {
    if (finding.severity === 'critical') return 'danger';
    if (finding.severity === 'warning') return 'warning';
    return 'info';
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

