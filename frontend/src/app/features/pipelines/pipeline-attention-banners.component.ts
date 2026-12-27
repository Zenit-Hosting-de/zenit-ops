import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  model,
  output,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZBadge, ZButton, ZField, ZIcon, ZInput } from 'zenit-ui';
import { ApprovalRequest, PipelineRun } from '../../core/models';
import {
  blockedLayersList,
  failedHookOutput,
  failedLayersCount,
  firstFailedHookLayer,
  firstResumableLayer,
  hasFailedHook,
  isPrimaryApproval,
  isVerifierChangesRequested,
  pendingApprovalsList,
  resumeReason,
  runLayerStats,
  runReviewFindings,
} from './pipeline-format.util';

@Component({
  selector: 'app-pipeline-attention-banners',
  imports: [FormsModule, ZBadge, ZButton, ZField, ZIcon, ZInput],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './pipeline-attention-banners.component.html',
  styleUrl: './pipeline-attention-banners.component.css',
})
export class PipelineAttentionBannersComponent {
  readonly run = input.required<PipelineRun>();
  readonly acting = input<boolean>(false);
  readonly showResumeForm = input<boolean>(false);
  readonly humanAnswerDrafts = input<Record<string, string>>({});
  readonly continuationNote = model<string>('');

  readonly decideApproval = output<{ runId: string; approved: boolean; layerId: string }>();
  readonly submitAnswer = output<{ runId: string; layerId: string }>();
  readonly humanAnswerChange = output<{ layerId: string; value: string }>();
  readonly retryLayer = output<{ runId: string; layerId: string }>();
  readonly openReview = output<void>();
  readonly openReviewDone = output<PipelineRun>();
  readonly toggleResumeForm = output<void>();
  readonly closeResumeForm = output<void>();
  readonly continueRun = output<{ runId: string; layerId: string }>();
  readonly retryAllFailed = output<string>();
  readonly retryLayerHook = output<{ runId: string; layerId: string }>();
  readonly skipHook = output<{ runId: string; layerId: string }>();

  readonly approvals = computed(() => pendingApprovalsList(this.run()));
  readonly verifierChangesRequested = computed(() => isVerifierChangesRequested(this.run()));
  readonly findings = computed(() => runReviewFindings(this.run()));
  readonly blockedList = computed(() => blockedLayersList(this.run()));
  readonly failedBannerStats = computed(() => runLayerStats(this.run()));
  readonly resumableLayer = computed(() => firstResumableLayer(this.run()));
  readonly failedHookLayer = computed(() => firstFailedHookLayer(this.run()));
  readonly failedCount = computed(() => failedLayersCount(this.run()));
  readonly resumeReasonText = computed(() => resumeReason(this.run()));
  readonly failedHookPresent = computed(() => hasFailedHook(this.run()));
  readonly failedHookLog = computed(() => failedHookOutput(this.run()));

  isPrimary(ap: ApprovalRequest, idx: number): boolean {
    return isPrimaryApproval(this.run(), ap, idx);
  }

  getDraft(layerId: string): string {
    const drafts = this.humanAnswerDrafts();
    const key = layerId || '__default__';
    return key in drafts ? drafts[key] : '';
  }

  onDraftChange(layerId: string, value: string): void {
    this.humanAnswerChange.emit({ layerId, value });
  }

  onHitlSubmitShortcut(event: Event, runId: string, layerId: string): void {
    event.preventDefault();
    if (this.acting()) return;
    this.submitAnswer.emit({ runId, layerId });
  }

  onContinueSubmitShortcut(event: Event, runId: string, layerId: string): void {
    event.preventDefault();
    if (this.acting()) return;
    this.continueRun.emit({ runId, layerId });
  }
}
