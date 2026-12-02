import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
import { Router } from '@angular/router';
import { ZBadge, ZButton, ZIcon, ZToast } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { GitClientApiService } from '../../core/git-client-api.service';
import { WorkingTreeStatus } from '../../core/git-client.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';

@Component({
  selector: 'app-git-conflict-banner',
  standalone: true,
  imports: [ZBadge, ZButton, ZIcon],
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

        @if (st.conflicted.length > 0) {
          <div class="gcb-list">
            @for (cf of st.conflicted; track cf.path) {
              <div class="gcb-row">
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
                    [loading]="resolvingConflict() === cf.path + '::ours'"
                    [disabled]="resolvingConflict() !== ''"
                    (click)="resolveConflictFile(cf.path, 'ours')"
                  >
                    Ours
                  </button>

                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="resolvingConflict() === cf.path + '::theirs'"
                    [disabled]="resolvingConflict() !== ''"
                    (click)="resolveConflictFile(cf.path, 'theirs')"
                  >
                    Theirs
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

  readonly controllingOp = signal<'continue' | 'abort' | ''>('');
  readonly resolvingConflict = signal<string>('');
  readonly solvingConflictAI = signal<string>('');

  async runControlOp(action: 'continue' | 'abort'): Promise<void> {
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
            : `${this.opLabel(op)} abgebrochen.`,
        );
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

      await this.api.runJob(wsId, {
        mode: 'task',
        prompt,
        agentName: 'git-conflict-resolver',
      });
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
