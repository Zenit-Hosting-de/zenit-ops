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
import type { ConflictDetail, WorkingTreeStatus } from '../../core/git-client.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  buildConflictResolutionPrompt,
  canSkipOp,
  conflictBannerTitle,
  hasConflictMarkers,
  opLabel,
  resolveConflictSourceText,
} from './git-client-ui.util';
import type { ConflictSource } from './git-client-ui.util';

@Component({
  selector: 'app-git-conflict-banner',
  standalone: true,
  imports: [FormsModule, ZAlert, ZBadge, ZButton, ZIcon, ZInput],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './git-conflict-banner.component.css',
  templateUrl: './git-conflict-banner.component.html',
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

  readonly hasRemainingConflictMarkers = computed<boolean>(() =>
    hasConflictMarkers(this.resolvedContent()),
  );

  readonly canSkipOp = canSkipOp;
  readonly opLabel = opLabel;
  readonly conflictBannerTitle = conflictBannerTitle;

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

  applyConflictSource(source: ConflictSource): void {
    const detail = this.conflictDetail();
    if (!detail) return;
    this.resolvedContent.set(resolveConflictSourceText(detail, source));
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
      const prompt = buildConflictResolutionPrompt(filePath, st, this.layerLabel());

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
}
