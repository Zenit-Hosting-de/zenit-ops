import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import type { ZBadgeStatus } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import type {
  PRReviewPolicy,
  PRReviewReport,
  WorkspaceOpenPR,
  WorkspacePRReviewConfigResponse,
} from '../../core/models';
import { extractError } from '../../core/utils/error.util';

type PRFilterMode = 'all' | 'external' | 'pipeline' | 'unreviewed';

@Component({
  selector: 'app-pipeline-pr-review-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './pr-review-tab.component.html',
  styleUrl: './pr-review-tab.component.css',
})
export class PipelinePrReviewTabComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly workspaceId = input.required<string>();

  readonly openPRs = signal<WorkspaceOpenPR[]>([]);
  readonly reviewHistory = signal<PRReviewReport[]>([]);
  readonly configResp = signal<WorkspacePRReviewConfigResponse | null>(null);
  readonly loadingPRs = signal(false);
  readonly savingConfig = signal(false);
  readonly batchRunning = signal(false);
  readonly reviewingKey = signal<string | null>(null);
  readonly showConfig = signal(false);
  readonly configScope = signal<'project' | 'global'>('project');
  readonly filter = signal<PRFilterMode>('all');
  readonly errorMsg = signal<string | null>(null);

  editPolicy: PRReviewPolicy & { autoApproveIfClean: boolean } = {
    autoReviewPipelinePrs: true,
    autoReviewExternalPrs: false,
    provider: '',
    model: '',
    effort: 'high',
    postComment: true,
    autoApproveIfClean: false,
    extraInstructions: '',
  };

  readonly effectivePolicy = computed<PRReviewPolicy>(() => {
    return (
      this.configResp()?.effective ?? {
        autoReviewPipelinePrs: true,
        autoReviewExternalPrs: false,
        postComment: true,
      }
    );
  });

  readonly effectiveModelLabel = computed(() => {
    const p = this.effectivePolicy();
    const prov = p.provider || 'auto';
    const mod = p.model || 'strong-default';
    return `${prov} / ${mod}`;
  });

  readonly externalCount = computed(() => this.openPRs().filter((p) => p.isExternal).length);
  readonly pipelineCount = computed(() => this.openPRs().filter((p) => p.isPipelinePr).length);
  readonly unreviewedCount = computed(() => this.openPRs().filter((p) => !p.draft && p.needsReReview).length);

  readonly filteredPRs = computed(() => {
    const mode = this.filter();
    const list = this.openPRs();
    switch (mode) {
      case 'external':
        return list.filter((p) => p.isExternal);
      case 'pipeline':
        return list.filter((p) => p.isPipelinePr);
      case 'unreviewed':
        return list.filter((p) => p.needsReReview);
      default:
        return list;
    }
  });

  private refreshSeq = 0;

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      untracked(() => {
        this.savingConfig.set(false);
        this.reviewingKey.set(null);
        this.batchRunning.set(false);
        if (wsId) {
          void this.refreshAll();
        } else {
          this.refreshSeq++;
          this.loadingPRs.set(false);
          this.configResp.set(null);
          this.openPRs.set([]);
          this.reviewHistory.set([]);
          this.errorMsg.set(null);
        }
      });
    });
  }

  prKey(pr: WorkspaceOpenPR): string {
    return `${pr.repoFullPath}#${pr.number}`;
  }

  verdictBadge(verdict: string): ZBadgeStatus {
    const v = (verdict || '').toUpperCase();
    if (v === 'PASS' || v === 'APPROVED') return 'success';
    if (v === 'CHANGES_REQUESTED' || v === 'FAILED') return 'danger';
    return 'info';
  }

  async refreshAll(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    const seq = ++this.refreshSeq;
    this.loadingPRs.set(true);
    this.errorMsg.set(null);
    try {
      const [cfg, openRes, histRes] = await Promise.all([
        this.api.getWorkspacePRReviewConfig(wsId),
        this.api.listWorkspaceOpenPRs(wsId).catch((err: unknown) => {
          if (seq === this.refreshSeq && this.workspaceId() === wsId) {
            this.errorMsg.set(extractError(err, 'Offene MRs/PRs konnten nicht geladen werden.'));
          }
          return { prs: [] as WorkspaceOpenPR[], effective: this.effectivePolicy() };
        }),
        this.api.listWorkspacePRReviews(wsId).catch(() => ({ reviews: [] as PRReviewReport[] })),
      ]);
      if (seq !== this.refreshSeq || this.workspaceId() !== wsId) {
        return;
      }
      this.configResp.set(cfg);
      this.syncEditPolicyFromConfig(cfg);
      this.openPRs.set(openRes.prs ?? []);
      this.reviewHistory.set(histRes.reviews ?? []);
    } catch (err: unknown) {
      if (seq === this.refreshSeq && this.workspaceId() === wsId) {
        this.errorMsg.set(extractError(err, 'Fehler beim Laden der MR/PR-Review-Daten.'));
      }
    } finally {
      if (seq === this.refreshSeq && this.workspaceId() === wsId) {
        this.loadingPRs.set(false);
      }
    }
  }

  switchConfigScope(scope: 'project' | 'global'): void {
    this.configScope.set(scope);
    const cfg = this.configResp();
    if (cfg) {
      this.syncEditPolicyFromConfig(cfg);
    }
  }

  private syncEditPolicyFromConfig(cfg: WorkspacePRReviewConfigResponse): void {
    const src = this.configScope() === 'global' ? cfg.global : cfg.override ?? cfg.effective;
    this.editPolicy = {
      autoReviewPipelinePrs: !!src.autoReviewPipelinePrs,
      autoReviewExternalPrs: !!src.autoReviewExternalPrs,
      provider: src.provider ?? '',
      model: src.model ?? '',
      effort: src.effort ?? '',
      postComment: !!src.postComment,
      autoApproveIfClean: !!src.autoApproveIfClean,
      extraInstructions: src.extraInstructions ?? '',
    };
  }

  async saveConfig(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.savingConfig.set(true);
    try {
      if (this.configScope() === 'global') {
        await this.api.updateGlobalPRReviewConfig(this.editPolicy);
        if (this.workspaceId() !== wsId) return;
        this.toast.success('Globale MR/PR-Review-Konfiguration gespeichert.');
      } else {
        await this.api.updateWorkspacePRReviewConfig(wsId, { policy: this.editPolicy });
        if (this.workspaceId() !== wsId) return;
        this.toast.success('Projekt-MR/PR-Review-Konfiguration gespeichert.');
      }
      const fresh = await this.api.getWorkspacePRReviewConfig(wsId);
      if (this.workspaceId() !== wsId) return;
      this.configResp.set(fresh);
      this.syncEditPolicyFromConfig(fresh);
    } catch (err: unknown) {
      if (this.workspaceId() === wsId) {
        this.toast.error(extractError(err, 'Konfiguration konnte nicht gespeichert werden.'));
      }
    } finally {
      if (this.workspaceId() === wsId) {
        this.savingConfig.set(false);
      }
    }
  }

  async clearProjectOverride(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.savingConfig.set(true);
    try {
      const fresh = await this.api.updateWorkspacePRReviewConfig(wsId, { clearOverride: true });
      if (this.workspaceId() !== wsId) return;
      this.configResp.set(fresh);
      this.syncEditPolicyFromConfig(fresh);
      this.toast.info('Projekt-Override entfernt — nutzt jetzt den globalen Standard.');
    } catch (err: unknown) {
      if (this.workspaceId() === wsId) {
        this.toast.error(extractError(err, 'Override konnte nicht zurückgesetzt werden.'));
      }
    } finally {
      if (this.workspaceId() === wsId) {
        this.savingConfig.set(false);
      }
    }
  }

  async reviewSinglePR(pr: WorkspaceOpenPR): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    const key = this.prKey(pr);
    this.reviewingKey.set(key);
    try {
      const res = await this.api.runWorkspacePRReview(wsId, {
        layerId: pr.layerId,
        repoPath: pr.repoPath,
        instanceId: pr.instanceId,
        repoFullPath: pr.repoFullPath,
        prNumber: pr.number,
        source: pr.isExternal ? 'external' : 'pipeline',
      });
      if (this.workspaceId() !== wsId) return;
      this.toast.success(`KI-Review für #${pr.number} abgeschlossen: ${res.review.verdict}`);
      await this.refreshAll();
    } catch (err: unknown) {
      if (this.workspaceId() === wsId) {
        this.toast.error(extractError(err, `KI-Review für #${pr.number} fehlgeschlagen.`));
      }
    } finally {
      if (this.workspaceId() === wsId && this.reviewingKey() === key) {
        this.reviewingKey.set(null);
      }
    }
  }

  async runBatchReview(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.batchRunning.set(true);
    try {
      const onlyExternal = this.filter() === 'external';
      const res = await this.api.runWorkspaceBatchPRReview(wsId, {
        onlyExternal,
        onlyUnreviewed: true,
        maxCount: 5,
      });
      if (this.workspaceId() !== wsId) return;
      this.toast.success(`Batch-Review fertig: ${res.reviewed} geprüft, ${res.skipped} übersprungen, ${res.failed} fehlgeschlagen.`);
      await this.refreshAll();
    } catch (err: unknown) {
      if (this.workspaceId() === wsId) {
        this.toast.error(extractError(err, 'Batch-Review fehlgeschlagen.'));
      }
    } finally {
      if (this.workspaceId() === wsId) {
        this.batchRunning.set(false);
      }
    }
  }
}
