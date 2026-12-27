import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ForgeApiService } from '../../core/forge-api.service';
import type {
  DetectedForgeRepo,
  ForgeAIFixResponse,
  ForgeAIReviewResponse,
  ForgePRComment,
  ForgePRFileDiff,
  ForgePullRequest,
} from '../../core/forge.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  type ForgePRReviewDraft,
  GitForgePrDetailComponent,
  defaultForgePRReviewDraft,
} from './git-forge-pr-detail.component';
import {
  type ForgeStateFilter,
  type MergeMethod,
  filterLabel,
  mergeableBadgeStatus,
  mergeableLabel,
  prPrefix,
  prReviewEventLabel,
  prStateBadgeStatus,
} from './git-forge-ui.util';

export interface ForgeNewPRFormDraft {
  title: string;
  sourceBranch: string;
  targetBranch: string;
  body: string;
  draft: boolean;
}

export function defaultForgeNewPRFormDraft(): ForgeNewPRFormDraft {
  return {
    title: '',
    sourceBranch: '',
    targetBranch: '',
    body: '',
    draft: false,
  };
}

@Component({
  selector: 'app-git-forge-prs-tab',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZAlertAction,
    ZBadge,
    ZButton,
    ZEmptyAction,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
    ZToggle,
    GitForgePrDetailComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-forge-prs-tab.component.html',
  styleUrl: './git-forge-prs-tab.component.css',
})
export class GitForgePrsTabComponent {
  private readonly forgeApi = inject(ForgeApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);

  readonly workspaceId = input<string>('');
  readonly layerId = input<string>('');
  readonly activeDetected = input<DetectedForgeRepo | null>(null);

  readonly openInstancesTab = output<void>();

  readonly prs = signal<ForgePullRequest[]>([]);
  readonly loadingPRs = signal<boolean>(false);
  readonly prsError = signal<string>('');
  readonly prStateFilter = signal<ForgeStateFilter>('open');
  readonly mergeMethodByPR = signal<Record<number, MergeMethod>>({});
  readonly mergingPRNumber = signal<number | null>(null);
  readonly commentingPRNumber = signal<number | null>(null);
  readonly prCommentBody = signal<string>('');
  readonly submittingPRComment = signal<boolean>(false);

  // PR / MR Detail & Review Panel state
  readonly selectedPRNumber = signal<number | null>(null);
  readonly selectedPRDetail = signal<ForgePullRequest | null>(null);
  readonly prFiles = signal<ForgePRFileDiff[]>([]);
  readonly prComments = signal<ForgePRComment[]>([]);
  readonly expandedPRFiles = signal<Record<string, boolean>>({});
  readonly loadingPRDetail = signal<boolean>(false);
  readonly prDetailError = signal<string>('');
  readonly reviewDraft = signal<ForgePRReviewDraft>(defaultForgePRReviewDraft());
  readonly submittingPRReview = signal<boolean>(false);
  readonly runningAIReview = signal<boolean>(false);
  readonly aiReviewResult = signal<ForgeAIReviewResponse | null>(null);
  readonly runningAIFix = signal<boolean>(false);
  readonly showAIFixInput = signal<boolean>(false);
  readonly aiFixInstructions = signal<string>('');
  readonly aiFixResult = signal<ForgeAIFixResponse | null>(null);

  // Create PR form state
  readonly newPRForm = signal<ForgeNewPRFormDraft>(defaultForgeNewPRFormDraft());
  readonly creatingPR = signal<boolean>(false);

  readonly prPrefix = prPrefix;
  readonly prStateBadgeStatus = prStateBadgeStatus;
  readonly mergeableBadgeStatus = mergeableBadgeStatus;
  readonly mergeableLabel = mergeableLabel;
  readonly filterLabel = filterLabel;

  private prsReqSeq = 0;
  private prDetailReqSeq = 0;

  resetForWorkspaceChange(): void {
    this.prsReqSeq++;
    this.prs.set([]);
    this.prsError.set('');
    this.commentingPRNumber.set(null);
    this.prCommentBody.set('');
    this.closePRDetail();
  }

  resetForLayerChange(): void {
    this.prsReqSeq++;
    this.commentingPRNumber.set(null);
    this.prCommentBody.set('');
    this.closePRDetail();
  }

  onPRFilterChange(next: ForgeStateFilter): void {
    this.prStateFilter.set(next);
    void this.loadPRs();
  }

  async loadPRs(wsIdOverride?: string, layerIdOverride?: string): Promise<void> {
    const wsId = wsIdOverride ?? this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    const layerId = (layerIdOverride !== undefined ? layerIdOverride : this.layerId()) || undefined;
    const seq = ++this.prsReqSeq;
    this.loadingPRs.set(true);
    this.prsError.set('');
    try {
      const res = await this.forgeApi.listPRs(wsId, {
        layerId,
        state: this.prStateFilter(),
        limit: 50,
      });
      if (seq !== this.prsReqSeq || this.state.selectedWorkspace()?.id !== wsId) return;
      this.prs.set(res.prs ?? []);
    } catch (err: unknown) {
      if (seq !== this.prsReqSeq || this.state.selectedWorkspace()?.id !== wsId) return;
      this.prsError.set(extractError(err, 'Pull / Merge Requests konnten nicht geladen werden.'));
      this.prs.set([]);
    } finally {
      if (seq === this.prsReqSeq && this.state.selectedWorkspace()?.id === wsId) {
        this.loadingPRs.set(false);
      }
    }
  }

  togglePRDetail(pr: ForgePullRequest): void {
    if (this.selectedPRNumber() === pr.number) this.closePRDetail();
    else void this.openPRDetail(pr);
  }

  async openPRDetail(pr: ForgePullRequest): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    const layerId = this.layerId() || undefined;
    const seq = ++this.prDetailReqSeq;

    this.selectedPRNumber.set(pr.number);
    this.selectedPRDetail.set(pr);
    this.prFiles.set([]);
    this.prComments.set([]);
    this.expandedPRFiles.set({});
    this.prDetailError.set('');
    this.aiReviewResult.set(null);
    this.aiFixResult.set(null);
    this.showAIFixInput.set(false);
    this.aiFixInstructions.set('');
    this.patchReviewDraft({ inlineComments: [], inlinePath: '', inlineLine: '', inlineBody: '' });
    this.loadingPRDetail.set(true);

    try {
      const [detailRes, filesRes, commentsRes] = await Promise.allSettled([
        this.forgeApi.getPRDetail(wsId, pr.number, { layerId }),
        this.forgeApi.getPRFiles(wsId, pr.number, { layerId }),
        this.forgeApi.getPRComments(wsId, pr.number, { layerId }),
      ]);
      if (seq !== this.prDetailReqSeq || this.state.selectedWorkspace()?.id !== wsId) return;

      const errors: string[] = [];
      if (detailRes.status === 'fulfilled' && detailRes.value.pr) {
        this.selectedPRDetail.set(detailRes.value.pr);
      } else if (detailRes.status === 'rejected') {
        errors.push(extractError(detailRes.reason, 'PR-Metadaten konnten nicht geladen werden.'));
      }

      if (filesRes.status === 'fulfilled') {
        const files = filesRes.value.files ?? [];
        this.prFiles.set(files);
        const firstWithPatch = files.find((f) => Boolean(f.patch)) ?? files[0];
        this.expandedPRFiles.set(firstWithPatch ? { [firstWithPatch.path]: true } : {});
      } else {
        errors.push(extractError(filesRes.reason, 'Geänderte Dateien konnten nicht geladen werden.'));
      }

      if (commentsRes.status === 'fulfilled') {
        this.prComments.set(commentsRes.value.comments ?? []);
      } else {
        errors.push(extractError(commentsRes.reason, 'PR-Kommentare konnten nicht geladen werden.'));
      }

      if (errors.length > 0) this.prDetailError.set(errors.join(' · '));
    } finally {
      if (seq === this.prDetailReqSeq) this.loadingPRDetail.set(false);
    }
  }

  reloadSelectedPRDetail(): void {
    const active = this.selectedPRDetail();
    if (active) void this.openPRDetail(active);
  }

  closePRDetail(): void {
    this.prDetailReqSeq++;
    this.selectedPRNumber.set(null);
    this.selectedPRDetail.set(null);
    this.prFiles.set([]);
    this.prComments.set([]);
    this.expandedPRFiles.set({});
    this.loadingPRDetail.set(false);
    this.prDetailError.set('');
    this.reviewDraft.set(defaultForgePRReviewDraft());
    this.aiReviewResult.set(null);
    this.aiFixResult.set(null);
    this.showAIFixInput.set(false);
    this.aiFixInstructions.set('');
  }

  patchReviewDraft(update: Partial<ForgePRReviewDraft>): void {
    this.reviewDraft.update((prev) => ({ ...prev, ...update }));
  }

  prefillInlineComment(path: string): void {
    const current = this.reviewDraft();
    this.patchReviewDraft({
      inlinePath: path,
      inlineLine: current.inlineLine || 1,
    });
    this.toast.info(`Datei „${path}“ im Inline-Kommentar-Formular vorausgewählt.`);
  }

  addInlineComment(): void {
    const draft = this.reviewDraft();
    const path = draft.inlinePath.trim();
    const lineNum = Number(draft.inlineLine);
    const body = draft.inlineBody.trim();
    if (!path || !Number.isInteger(lineNum) || lineNum < 1 || !body) {
      this.toast.warning('Bitte Dateipfad, gültige Zeilennummer (≥ 1) und Kommentartext angeben.');
      return;
    }
    this.patchReviewDraft({
      inlineComments: [...draft.inlineComments, { path, line: lineNum, side: 'RIGHT', body }],
      inlineBody: '',
    });
  }

  removeInlineComment(index: number): void {
    this.reviewDraft.update((prev) => ({
      ...prev,
      inlineComments: prev.inlineComments.filter((_, idx) => idx !== index),
    }));
  }

  async runAIReviewPR(pr: ForgePullRequest): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    this.runningAIReview.set(true);
    try {
      const res = await this.forgeApi.aiReviewPR(wsId, pr.number, {
        layerId: this.layerId() || undefined,
        launchAgent: true,
        provider: this.state.activeProvider(),
      });
      this.aiReviewResult.set(res);
      const jobId = res.job?.id || res.jobId;
      this.toast.success(
        jobId
          ? `KI-Review für ${prPrefix(pr)}${pr.number} gestartet (Job ${jobId}).`
          : `Statische PR-Analyse für ${prPrefix(pr)}${pr.number} abgeschlossen.`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Review konnte nicht gestartet werden.'));
    } finally {
      this.runningAIReview.set(false);
    }
  }

  toggleAIFixPanel(): void {
    this.showAIFixInput.update((open) => !open);
  }

  async runAIFixPR(pr: ForgePullRequest): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    this.runningAIFix.set(true);
    try {
      const res = await this.forgeApi.aiFixPR(wsId, pr.number, {
        layerId: this.layerId() || undefined,
        instructions: this.aiFixInstructions().trim() || undefined,
        provider: this.state.activeProvider(),
      });
      this.aiFixResult.set(res);
      this.showAIFixInput.set(false);
      this.toast.success(`KI-Auto-Fix für ${prPrefix(pr)}${pr.number} gestartet.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Auto-Fix konnte nicht gestartet werden.'));
    } finally {
      this.runningAIFix.set(false);
    }
  }

  togglePRFileExpand(path: string): void {
    this.expandedPRFiles.update((prev) => ({ ...prev, [path]: !prev[path] }));
  }

  expandAllPRFiles(): void {
    const next: Record<string, boolean> = {};
    for (const file of this.prFiles()) next[file.path] = true;
    this.expandedPRFiles.set(next);
  }

  collapseAllPRFiles(): void {
    this.expandedPRFiles.set({});
  }

  async submitPRReview(pr: ForgePullRequest): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    const { event, inlineComments } = this.reviewDraft();
    const body = this.reviewDraft().body.trim();
    if (event !== 'APPROVE' && !body && inlineComments.length === 0) {
      this.toast.warning(
        `Bitte eine Review-Nachricht oder mindestens einen Inline-Kommentar für „${prReviewEventLabel(event)}“ eingeben.`,
      );
      return;
    }

    this.submittingPRReview.set(true);
    try {
      const res = await this.forgeApi.submitPRReview(wsId, pr.number, {
        layerId: this.layerId() || undefined,
        event,
        body: body || undefined,
        comments: inlineComments.length > 0 ? inlineComments : undefined,
      });
      this.toast.success(
        `Review (${res.review?.state || event}) für ${prPrefix(pr)}${pr.number} übermittelt.`,
      );
      this.patchReviewDraft({ body: '', inlineComments: [] });
      await this.openPRDetail(pr);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'PR-Review konnte nicht übermittelt werden.'));
    } finally {
      this.submittingPRReview.set(false);
    }
  }

  getMergeMethod(prNumber: number): MergeMethod {
    return this.mergeMethodByPR()[prNumber] ?? 'merge';
  }

  setMergeMethod(prNumber: number, method: MergeMethod): void {
    this.mergeMethodByPR.update((map) => ({ ...map, [prNumber]: method }));
  }

  async mergePR(pr: ForgePullRequest): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    const method = this.getMergeMethod(pr.number);
    this.mergingPRNumber.set(pr.number);
    try {
      await this.forgeApi.mergePR(wsId, pr.number, {
        layerId: this.layerId() || undefined,
        method,
      });
      this.toast.success(`${prPrefix(pr)}${pr.number} erfolgreich via „${method}“ gemergt.`);
      if (this.selectedPRNumber() === pr.number) this.closePRDetail();
      await this.loadPRs();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Merge fehlgeschlagen.'));
    } finally {
      this.mergingPRNumber.set(null);
    }
  }

  togglePRComment(prNumber: number): void {
    if (this.commentingPRNumber() === prNumber) {
      this.cancelPRComment();
    } else {
      this.commentingPRNumber.set(prNumber);
      this.prCommentBody.set('');
    }
  }

  cancelPRComment(): void {
    this.commentingPRNumber.set(null);
    this.prCommentBody.set('');
  }

  async submitPRComment(pr: ForgePullRequest): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    const body = this.prCommentBody().trim();
    if (!wsId || !body) {
      this.toast.warning('Bitte einen Kommentartext eingeben.');
      return;
    }
    this.submittingPRComment.set(true);
    try {
      await this.forgeApi.commentPR(wsId, pr.number, {
        layerId: this.layerId() || undefined,
        body,
      });
      this.toast.success(`Kommentar zu ${prPrefix(pr)}${pr.number} gesendet.`);
      this.cancelPRComment();
      if (this.selectedPRNumber() === pr.number) void this.openPRDetail(pr);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Kommentar konnte nicht gesendet werden.'));
    } finally {
      this.submittingPRComment.set(false);
    }
  }

  patchNewPR(update: Partial<ForgeNewPRFormDraft>): void {
    this.newPRForm.update((prev) => ({ ...prev, ...update }));
  }

  async createPR(): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    const form = this.newPRForm();
    const title = form.title.trim();
    const sourceBranch = form.sourceBranch.trim();
    if (!title || !sourceBranch) {
      this.toast.warning('Bitte Titel und Source-Branch angeben.');
      return;
    }
    this.creatingPR.set(true);
    try {
      const res = await this.forgeApi.createPR(wsId, {
        layerId: this.layerId() || undefined,
        title,
        sourceBranch,
        targetBranch: form.targetBranch.trim() || undefined,
        body: form.body.trim() || undefined,
        draft: form.draft,
      });
      this.toast.success(`${prPrefix(res.pr)}${res.pr.number} „${res.pr.title}“ erstellt.`);
      this.newPRForm.set(defaultForgeNewPRFormDraft());
      await this.loadPRs();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'PR / MR konnte nicht erstellt werden.'));
    } finally {
      this.creatingPR.set(false);
    }
  }
}
