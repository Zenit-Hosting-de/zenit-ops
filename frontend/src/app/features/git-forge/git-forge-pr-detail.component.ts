import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type {
  ForgeAIFixResponse,
  ForgeAIReviewResponse,
  ForgePRComment,
  ForgePRFileDiff,
  ForgePRReviewEvent,
  ForgePullRequest,
  ForgeReviewInlineComment,
} from '../../core/forge.models';
import { GitDiffViewerComponent } from '../git-client/git-diff-viewer.component';
import {
  formatForgeDate,
  mergeableBadgeStatus,
  mergeableLabel,
  prFileStatusBadge,
  prPrefix,
  prReviewEventLabel,
  prStateBadgeStatus,
  shortSha,
} from './git-forge-ui.util';

export interface ForgePRReviewDraft {
  event: ForgePRReviewEvent;
  body: string;
  inlineComments: ForgeReviewInlineComment[];
  inlinePath: string;
  inlineLine: number | string;
  inlineBody: string;
}

export function defaultForgePRReviewDraft(): ForgePRReviewDraft {
  return {
    event: 'APPROVE',
    body: '',
    inlineComments: [],
    inlinePath: '',
    inlineLine: '',
    inlineBody: '',
  };
}

@Component({
  selector: 'app-git-forge-pr-detail',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    GitDiffViewerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-forge-pr-detail.component.html',
  styleUrl: './git-forge-pr-detail.component.css',
})
export class GitForgePrDetailComponent {
  readonly pr = input.required<ForgePullRequest>();
  readonly files = input.required<readonly ForgePRFileDiff[]>();
  readonly comments = input.required<readonly ForgePRComment[]>();
  readonly expandedFiles = input.required<Readonly<Record<string, boolean>>>();
  readonly loadingDetail = input.required<boolean>();
  readonly detailError = input<string>('');
  readonly reviewDraft = input.required<ForgePRReviewDraft>();
  readonly submittingReview = input.required<boolean>();
  readonly runningAIReview = input.required<boolean>();
  readonly aiReviewResult = input<ForgeAIReviewResponse | null>(null);
  readonly runningAIFix = input.required<boolean>();
  readonly showAIFixInput = input.required<boolean>();
  readonly aiFixInstructions = input<string>('');
  readonly aiFixResult = input<ForgeAIFixResponse | null>(null);

  readonly reloadDetail = output<void>();
  readonly closeDetail = output<void>();
  readonly runAIReview = output<ForgePullRequest>();
  readonly toggleAIFixPanel = output<void>();
  readonly aiFixInstructionsChange = output<string>();
  readonly runAIFix = output<ForgePullRequest>();
  readonly closeAIFixPanel = output<void>();
  readonly expandAllFiles = output<void>();
  readonly collapseAllFiles = output<void>();
  readonly toggleFileExpand = output<string>();
  readonly prefillInlineComment = output<string>();
  readonly reviewDraftPatch = output<Partial<ForgePRReviewDraft>>();
  readonly addInlineComment = output<void>();
  readonly removeInlineComment = output<number>();
  readonly submitReview = output<ForgePullRequest>();

  readonly prPrefix = prPrefix;
  readonly prStateBadgeStatus = prStateBadgeStatus;
  readonly mergeableBadgeStatus = mergeableBadgeStatus;
  readonly mergeableLabel = mergeableLabel;
  readonly prFileStatusBadge = prFileStatusBadge;
  readonly prReviewEventLabel = prReviewEventLabel;
  readonly shortSha = shortSha;
  readonly formatDate = formatForgeDate;

  readonly totalAdditions = computed<number>(() =>
    this.files().reduce((sum, file) => sum + (file.additions || 0), 0),
  );

  readonly totalDeletions = computed<number>(() =>
    this.files().reduce((sum, file) => sum + (file.deletions || 0), 0),
  );

  patchReview(update: Partial<ForgePRReviewDraft>): void {
    this.reviewDraftPatch.emit(update);
  }

  isFileExpanded(path: string): boolean {
    return Boolean(this.expandedFiles()[path]);
  }

  prNeedsAttention(pr: ForgePullRequest): boolean {
    const m = (pr.mergeable || '').toLowerCase();
    return (
      m === 'dirty' ||
      m === 'conflicting' ||
      m === 'conflict' ||
      m === 'cannot_be_merged' ||
      m === 'blocked' ||
      this.reviewDraft().event === 'REQUEST_CHANGES'
    );
  }
}
