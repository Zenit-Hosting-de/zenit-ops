import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { ZAlert, ZBadge, ZButton, ZIcon, ZInput, ZToast } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { GitClientApiService } from '../../core/git-client-api.service';
import { ConflictDetail, WorkingTreeStatus } from '../../core/git-client.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';

@Component({
  selector: 'app-git-conflict-banner',
  standalone: true,
  imports: [FormsModule, ZAlert, ZBadge, ZButton, ZIcon, ZInput],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gcb-banner {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--danger-subtle);
      border: 1px solid var(--border);
      border-left: 4px solid var(--danger);
      border-radius: var(--radius-md);
    }

    .gcb-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gcb-list {
      display: grid;
      gap: var(--space-2);
    }

    .gcb-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gcb-row--editing {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .gcb-path {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      background: transparent;
      border: 0;
      padding: 0;
      color: var(--text);
      font-family: var(--font-mono);
      text-align: left;
      cursor: pointer;
      word-break: break-all;
    }

    .gcb-path:hover {
      text-decoration: underline;
    }

    .gcb-editor {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border-control);
      border-radius: var(--radius-md);
    }

    .gcb-editor-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gcb-three-way {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 960px) {
      .gcb-three-way {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .gcb-pane {
      display: grid;
      gap: var(--space-2);
      align-content: start;
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .gcb-pane-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gcb-pane-pre {
      margin: 0;
      padding: var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      max-height: calc(var(--space-9) * 4);
      overflow: auto;
      white-space: pre;
      color: var(--text);
    }

    .gcb-resolved-wrap {
      display: grid;
      gap: var(--space-2);
    }

    .gcb-resolved-textarea {
      width: 100%;
      min-height: calc(var(--space-9) * 4.5);
      resize: vertical;
      font-family: var(--font-mono);
      white-space: pre;
    }
  `,
  template: `
    @if (status(); as st) {
      <section class="gcb-banner" role="alert" aria-label="Aktive Git-Konflikte">
        <div class="gcb-head">
          <div class="z-cluster">
            <z-icon name="warning" size="sm" />
            <span class="title-sm">{{ conflictBannerTitle(st) }}</span>
            @if (st.inProgressOp) {
              <z-badge status="danger">{{ opLabel(st.inProgressOp) }} aktiv</z-badge>
            }
            <z-badge status="warning">{{ st.conflicted.length }} Konfliktdatei(en)</z-badge>
          </div>

          <div class="z-cluster">
            <button
              zBtn="primary"
              size="sm"
              type="button"
              [loading]="controllingOp() === 'continue'"
              [disabled]="controllingOp() !== ''"
              (click)="runControlOp('continue')"
            >
              <z-icon name="play_arrow" size="sm" />
              Fortsetzen (--continue)
            </button>

            @if (canSkipOp(st.inProgressOp)) {
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="controllingOp() === 'skip'"
                [disabled]="controllingOp() !== ''"
                (click)="runControlOp('skip')"
              >
                <z-icon name="skip_next" size="sm" />
                Überspringen (--skip)
              </button>
            }

            <button
              zBtn="danger"
              size="sm"
              type="button"
              [loading]="controllingOp() === 'abort'"
              [disabled]="controllingOp() !== ''"
              (click)="runControlOp('abort')"
            >
              <z-icon name="close" size="sm" />
              Abbrechen (--abort)
            </button>
          </div>
        </div>

        @if (st.inProgressOp === 'rebase') {
          <z-alert
            status="warning"
            icon="swap_horiz"
            title="Rebase aktiv: Ours &amp; Theirs sind vertauscht!"
          >
            Während eines <strong>Git Rebase</strong> bezeichnet <strong>Ours (:2:)</strong> den Ziel-/Upstream-Branch, auf den neu aufgesetzt wird, und <strong>Theirs (:3:)</strong> deinen aktuell eingespielten Commit. Prüfe die Zuordnung am besten im 3-Way Konflikt-Editor.
          </z-alert>
        }

        @if (st.conflicted.length > 0) {
          <div class="gcb-list">
            @for (cf of st.conflicted; track cf.path) {
              <div
                class="gcb-row"
                [class.gcb-row--editing]="editingPath() === cf.path"
              >
                <button
                  type="button"
                  class="gcb-path mono-sm"
                  (click)="inspectFile.emit(cf.path)"
                >
                  <z-badge status="danger">U</z-badge>
                  <span>{{ cf.path }}</span>
                </button>

                <div class="z-cluster">
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingDetailPath() === cf.path"
                    [disabled]="loadingDetailPath() !== '' && loadingDetailPath() !== cf.path"
                    (click)="toggleThreeWayEditor(cf.path)"
                  >
                    <z-icon name="compare" size="sm" />
                    {{ editingPath() === cf.path ? 'Editor schließen' : '3-Way Konflikt-Editor' }}
                  </button>

                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [title]="st.inProgressOp === 'rebase' ? 'Ours (:2: = Ziel-/Upstream-Branch während Rebase)' : 'Ours (:2: = aktueller Branch)'"
                    [loading]="resolvingConflict() === cf.path + '::ours'"
                    [disabled]="resolvingConflict() !== ''"
                    (click)="resolveConflictFile(cf.path, 'ours')"
                  >
                    {{ st.inProgressOp === 'rebase' ? 'Ours (Upstream)' : 'Ours' }}
                  </button>

                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [title]="st.inProgressOp === 'rebase' ? 'Theirs (:3: = dein rebaseter Commit)' : 'Theirs (:3: = eingehende Änderung)'"
                    [loading]="resolvingConflict() === cf.path + '::theirs'"
                    [disabled]="resolvingConflict() !== ''"
                    (click)="resolveConflictFile(cf.path, 'theirs')"
                  >
                    {{ st.inProgressOp === 'rebase' ? 'Theirs (Commit)' : 'Theirs' }}
                  </button>

                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="resolvingConflict() === cf.path + '::mark_resolved'"
                    [disabled]="resolvingConflict() !== ''"
                    (click)="resolveConflictFile(cf.path, 'mark_resolved')"
                  >
                    <z-icon name="check" size="sm" />
                    Als gelöst markieren
                  </button>

                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="solvingConflictAI() === cf.path"
                    [disabled]="solvingConflictAI() !== ''"
                    (click)="solveConflictWithAI(cf.path)"
                  >
                    <z-icon name="auto_awesome" size="sm" />
                    Mit KI lösen
                  </button>
                </div>
              </div>
            }
          </div>

          @if (editingPath()) {
            <div class="gcb-editor" aria-label="3-Way Konflikt-Editor">
              <div class="gcb-editor-head">
                <div class="z-cluster">
                  <z-icon name="compare" size="sm" />
                  <span class="title-sm">3-Way Konflikt-Editor</span>
                  <span class="mono-sm">{{ editingPath() }}</span>
                  @if (conflictDetail()?.conflictType; as cType) {
                    <z-badge status="warning">{{ cType }}</z-badge>
                  }
                </div>
                <button zBtn="ghost" size="sm" type="button" (click)="closeThreeWayEditor()">
                  <z-icon name="close" size="sm" />
                  Schließen
                </button>
              </div>

              @if (detailError()) {
                <z-alert status="danger" title="Konfliktdetails konnten nicht geladen werden" icon="error">
                  {{ detailError() }}
                </z-alert>
              } @else if (loadingDetailPath()) {
                <p class="body-sm z-muted" style="margin: 0;">Lade Base / Ours / Theirs für {{ editingPath() }} …</p>
              } @else if (conflictDetail(); as detail) {
                @if (detail.oursTheirsSwapped) {
                  <z-alert
                    status="warning"
                    icon="swap_horiz"
                    title="Achtung: Ours &amp; Theirs sind in diesem Rebase vertauscht"
                  >
                    <strong>Ours (:2:)</strong> = {{ detail.oursLabel || 'Ziel-/Upstream-Branch' }} ·
                    <strong>Theirs (:3:)</strong> = {{ detail.theirsLabel || 'Dein rebaseter Commit' }}.
                  </z-alert>
                }

                <div class="gcb-three-way">
                  <div class="gcb-pane">
                    <div class="gcb-pane-head">
                      <span class="title-sm">Base (:1:)</span>
                      @if (detail.hasBase) {
                        <button zBtn="ghost" size="sm" type="button" (click)="applyConflictSource('base')">
                          Übernehmen
                        </button>
                      } @else {
                        <z-badge status="neutral">Nicht vorhanden</z-badge>
                      }
                    </div>
                    <pre class="gcb-pane-pre mono-sm">{{ detail.hasBase ? detail.base : '(Keine gemeinsame Basis-Version vorhanden)' }}</pre>
                  </div>

                  <div class="gcb-pane">
                    <div class="gcb-pane-head">
                      <span class="title-sm">{{ detail.oursLabel || 'Ours (:2:)' }}</span>
                      @if (detail.hasOurs) {
                        <button zBtn="secondary" size="sm" type="button" (click)="applyConflictSource('ours')">
                          Übernehmen
                        </button>
                      } @else {
                        <z-badge status="warning">Gelöscht / Leer</z-badge>
                      }
                    </div>
                    <pre class="gcb-pane-pre mono-sm">{{ detail.hasOurs ? detail.ours : '(In Ours gelöscht oder nicht vorhanden)' }}</pre>
                  </div>

                  <div class="gcb-pane">
                    <div class="gcb-pane-head">
                      <span class="title-sm">{{ detail.theirsLabel || 'Theirs (:3:)' }}</span>
                      @if (detail.hasTheirs) {
                        <button zBtn="secondary" size="sm" type="button" (click)="applyConflictSource('theirs')">
                          Übernehmen
                        </button>
                      } @else {
                        <z-badge status="warning">Gelöscht / Leer</z-badge>
                      }
                    </div>
                    <pre class="gcb-pane-pre mono-sm">{{ detail.hasTheirs ? detail.theirs : '(In Theirs gelöscht oder nicht vorhanden)' }}</pre>
                  </div>
                </div>

                <div class="gcb-resolved-wrap">
                  <div class="gcb-editor-head">
                    <div class="z-cluster">
                      <span class="title-sm">Aufgelöster Dateiinhalt (editierbar)</span>
                      @if (hasRemainingConflictMarkers()) {
                        <z-badge status="danger" [dot]="true">Konfliktmarker (&lt;&lt;&lt;&lt;&lt;&lt;&lt;) noch vorhanden</z-badge>
                      } @else {
                        <z-badge status="success" [dot]="true">Keine Konfliktmarker erkannt</z-badge>
                      }
                    </div>
                    <div class="z-cluster">
                      @if (detail.hasOurs && detail.hasTheirs) {
                        <button zBtn="ghost" size="sm" type="button" (click)="applyConflictSource('both')">
                          Beide kombinieren
                        </button>
                      }
                      <button zBtn="ghost" size="sm" type="button" (click)="applyConflictSource('working')">
                        Arbeitsdatei zurücksetzen
                      </button>
                    </div>
                  </div>

                  <textarea
                    zInput
                    class="gcb-resolved-textarea mono-sm"
                    rows="12"
                    [attr.aria-label]="'Aufgelöster Inhalt für ' + detail.path"
                    [ngModel]="resolvedContent()"
                    (ngModelChange)="resolvedContent.set($event)"
                  ></textarea>

                  <div class="z-cluster">
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="savingConflict() === 'stage'"
                      [disabled]="savingConflict() !== ''"
                      (click)="saveResolvedConflict(true)"
                    >
                      <z-icon name="check_circle" size="sm" />
                      Speichern &amp; Stagen
                    </button>

                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="savingConflict() === 'save'"
                      [disabled]="savingConflict() !== ''"
                      (click)="saveResolvedConflict(false)"
                    >
                      <z-icon name="save" size="sm" />
                      Nur speichern
                    </button>

                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      [disabled]="savingConflict() !== ''"
                      (click)="closeThreeWayEditor()"
                    >
                      Abbrechen
                    </button>
                  </div>
                </div>
              }
            </div>
          }
        } @else {
          <p class="body-sm">
            Alle Konflikte wurden als gelöst markiert. Klicke auf
            <strong>Fortsetzen (--continue)</strong>, um den Vorgang abzuschließen.
          </p>
        }
      </section>
    }
  `,
})
export class GitConflictBannerComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly layerLabel = input<string>('');
  readonly status = input<WorkingTreeStatus | null>(null);

  readonly mutated = output<void>();
  readonly inspectFile = output<string>();

  private readonly api = inject(ApiService);
  private readonly gitApi = inject(GitClientApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly controllingOp = signal<'continue' | 'abort' | 'skip' | ''>('');
  readonly resolvingConflict = signal<string>('');
  readonly solvingConflictAI = signal<string>('');

  // 3-Way Conflict Editor state
  readonly editingPath = signal<string>('');
  readonly loadingDetailPath = signal<string>('');
  readonly detailError = signal<string>('');
  readonly conflictDetail = signal<ConflictDetail | null>(null);
  readonly resolvedContent = signal<string>('');
  readonly savingConflict = signal<'save' | 'stage' | ''>('');

  readonly hasRemainingConflictMarkers = computed<boolean>(() => {
    const content = this.resolvedContent();
    return /^(<<<<<<<|=======|>>>>>>>)/m.test(content);
  });

  private lastContextKey = '';
  private detailReqSeq = 0;

  constructor() {
    effect(() => {
      const key = `${this.workspaceId()}::${this.layerId()}`;
      if (key !== this.lastContextKey) {
        this.lastContextKey = key;
        untracked(() => this.closeThreeWayEditor());
      }
    });

    effect(() => {
      const st = this.status();
      const openPath = this.editingPath();
      if (openPath && st && !(st.conflicted ?? []).some((c) => c.path === openPath)) {
        untracked(() => this.closeThreeWayEditor());
      }
    });
  }

  canSkipOp(op?: string): boolean {
    return op === 'rebase' || op === 'cherry-pick';
  }

  async toggleThreeWayEditor(path: string): Promise<void> {
    if (this.editingPath() === path) {
      this.closeThreeWayEditor();
      return;
    }
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.detailReqSeq;
    this.editingPath.set(path);
    this.loadingDetailPath.set(path);
    this.detailError.set('');
    this.conflictDetail.set(null);
    this.resolvedContent.set('');

    try {
      const detail = await this.gitApi.getConflictDetail(wsId, path, this.layerId() || undefined);
      if (seq !== this.detailReqSeq) return;
      this.conflictDetail.set(detail);
      this.resolvedContent.set(detail.working ?? detail.current ?? '');
    } catch (err: unknown) {
      if (seq !== this.detailReqSeq) return;
      this.detailError.set(extractError(err, `Konfliktdetails für „${path}“ konnten nicht geladen werden.`));
    } finally {
      if (seq === this.detailReqSeq) {
        this.loadingDetailPath.set('');
      }
    }
  }

  closeThreeWayEditor(): void {
    this.detailReqSeq++;
    this.editingPath.set('');
    this.loadingDetailPath.set('');
    this.detailError.set('');
    this.conflictDetail.set(null);
    this.resolvedContent.set('');
  }

  applyConflictSource(source: 'base' | 'ours' | 'theirs' | 'both' | 'working'): void {
    const detail = this.conflictDetail();
    if (!detail) return;
    switch (source) {
      case 'base':
        this.resolvedContent.set(detail.base ?? '');
        break;
      case 'ours':
        this.resolvedContent.set(detail.ours ?? '');
        break;
      case 'theirs':
        this.resolvedContent.set(detail.theirs ?? '');
        break;
      case 'both': {
        const ours = detail.ours ?? '';
        const theirs = detail.theirs ?? '';
        const joiner = ours && !ours.endsWith('\n') ? '\n' : '';
        this.resolvedContent.set(`${ours}${joiner}${theirs}`);
        break;
      }
      case 'working':
        this.resolvedContent.set(detail.working ?? detail.current ?? '');
        break;
    }
  }

  async saveResolvedConflict(stage: boolean): Promise<void> {
    const wsId = this.workspaceId();
    const path = this.editingPath();
    if (!wsId || !path) return;

    this.savingConflict.set(stage ? 'stage' : 'save');
    try {
      const res = await this.gitApi.saveConflict(wsId, {
        layerId: this.layerId() || undefined,
        path,
        content: this.resolvedContent(),
        stage,
      });
      if (res.success) {
        this.toast.success(
          stage
            ? `„${path}“ gespeichert und als gelöst gestaged.`
            : `„${path}“ gespeichert (noch nicht gestaged).`,
        );
        if (stage) {
          this.closeThreeWayEditor();
        }
        this.mutated.emit();
      } else {
        this.toast.error(res.error || `Konnte „${path}“ nicht speichern.`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Konnte „${path}“ nicht speichern.`));
    } finally {
      this.savingConflict.set('');
    }
  }

  async runControlOp(action: 'continue' | 'abort' | 'skip'): Promise<void> {
    const wsId = this.workspaceId();
    const st = this.status();
    if (!wsId || !st) return;
    const op = st.inProgressOp || 'merge';
    this.controllingOp.set(action);
    try {
      const res = await this.gitApi.controlOp(wsId, {
        layerId: this.layerId() || undefined,
        op,
        action,
      });
      if (res.success) {
        this.toast.success(
          action === 'continue'
            ? `${this.opLabel(op)} erfolgreich fortgesetzt.`
            : action === 'skip'
              ? `Commit während ${this.opLabel(op)} übersprungen (--skip).`
              : `${this.opLabel(op)} abgebrochen.`,
        );
        this.closeThreeWayEditor();
      } else {
        this.toast.error(res.error || `Aktion „--${action}“ fehlgeschlagen.`);
      }
      this.mutated.emit();
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Aktion „--${action}“ fehlgeschlagen.`));
    } finally {
      this.controllingOp.set('');
    }
  }

  async resolveConflictFile(
    path: string,
    strategy: 'ours' | 'theirs' | 'mark_resolved',
  ): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.resolvingConflict.set(`${path}::${strategy}`);
    try {
      const res = await this.gitApi.resolveConflict(wsId, {
        layerId: this.layerId() || undefined,
        path,
        strategy,
      });
      if (res.success) {
        const label =
          strategy === 'ours'
            ? 'Ours übernommen'
            : strategy === 'theirs'
              ? 'Theirs übernommen'
              : 'Als gelöst markiert';
        this.toast.success(`${path}: ${label}.`);
        if (this.editingPath() === path) {
          this.closeThreeWayEditor();
        }
      } else {
        this.toast.error(res.error || `Konfliktlösung für „${path}“ fehlgeschlagen.`);
      }
      this.mutated.emit();
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Konfliktlösung für „${path}“ fehlgeschlagen.`));
    } finally {
      this.resolvingConflict.set('');
    }
  }

  async solveConflictWithAI(filePath: string): Promise<void> {
    const wsId = this.workspaceId();
    const st = this.status();
    if (!wsId) return;
    this.solvingConflictAI.set(filePath);
    try {
      const opText = st?.inProgressOp ? this.opLabel(st.inProgressOp) : 'Git-Merge';
      const allConflicted = (st?.conflicted ?? []).map((c) => c.path);
      const layerLine = this.layerLabel() ? `\nLayer: ${this.layerLabel()}` : '';
      const repoLine = st?.repoPath ? `\nRepository-Pfad: ${st.repoPath}` : '';
      const otherList =
        allConflicted.length > 1
          ? `\nAlle aktuellen Konfliktdateien:\n- ${allConflicted.join('\n- ')}`
          : '';

      const prompt =
        `Löse den aktiven ${opText}-Konflikt in Datei "${filePath}".${repoLine}${layerLine}\n` +
        `Aktiver Branch: ${st?.branch || 'unbekannt'}${otherList}\n\n` +
        `Aufgabe:\n` +
        `1. Lies die Datei "${filePath}" inklusive aller Konfliktmarker (<<<<<<<, =======, >>>>>>>) und prüfe den umgebenden Kontext.\n` +
        `2. Führe beide Seiten inhaltlich sauber und korrekt zusammen, ohne Funktionalität oder Formatierung zu beschädigen.\n` +
        `3. Stelle sicher, dass keine Konfliktmarker verbleiben, führe passende lokale Checks/Tests aus und markiere die Datei mit "git add" als gelöst.`;

      const activeLayerId = this.layerId().trim();
      if (activeLayerId) {
        await this.api.runLayerJob(wsId, activeLayerId, {
          mode: 'task',
          prompt,
        });
      } else {
        await this.api.runJob(wsId, {
          mode: 'task',
          prompt,
          agentName: 'git-conflict-resolver',
        });
      }
      await this.state.refreshWorkspaces();
      this.toast.success(`Konfliktlösung für „${filePath}“ an KI-Agenten übergeben.`);
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Konfliktlösung konnte nicht gestartet werden.'));
    } finally {
      this.solvingConflictAI.set('');
    }
  }

  opLabel(op: string): string {
    switch (op) {
      case 'merge':
        return 'Merge';
      case 'rebase':
        return 'Rebase';
      case 'cherry-pick':
        return 'Cherry-Pick';
      case 'revert':
        return 'Revert';
      default:
        return op || 'Git-Operation';
    }
  }

  conflictBannerTitle(st: WorkingTreeStatus): string {
    if (st.inProgressOp) {
      return `${this.opLabel(st.inProgressOp)} unterbrochen — Konflikte lösen oder Vorgang abbrechen`;
    }
    return 'Dateikonflikte im Arbeitsverzeichnis erkannt';
  }
}

