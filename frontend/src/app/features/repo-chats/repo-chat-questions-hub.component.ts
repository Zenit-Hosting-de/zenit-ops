import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZBadge, ZButton, ZIcon } from 'zenit-ui';
import type {
  RepoChatQuestion,
  RepoChatQuestionOption,
  RepoChatSession,
} from '../../core/models';
import { RepoChatQuestionListComponent } from './repo-chat-question-list.component';
import {
  type QuestionDraft,
  buildLayerAnswers,
  pendingQuestionsFor,
  roleLabel,
} from './repo-chats-stream.util';

@Component({
  selector: 'app-repo-chat-questions-hub',
  standalone: true,
  imports: [ZBadge, ZButton, ZIcon, RepoChatQuestionListComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './repo-chat-questions-hub.component.html',
  styleUrl: './repo-chat-questions-hub.component.css',
})
export class RepoChatQuestionsHubComponent {
  readonly sessions = input.required<RepoChatSession[]>();
  readonly totalPendingQuestions = input.required<number>();
  readonly hasAnyRecommendedOption = input<boolean>(false);
  readonly preparedBatchCount = input<number>(0);
  readonly submittingBatchAnswers = input<boolean>(false);
  readonly canSubmitBatchAnswers = input<boolean>(false);
  readonly questionDrafts = input.required<Record<string, QuestionDraft>>();
  readonly answeringLayers = input.required<Record<string, boolean>>();
  readonly workspaceReady = input<boolean>(false);

  readonly selectAllRecommended = output<void>();
  readonly submitBatchAnswers = output<void>();
  readonly openRepoChat = output<string>();
  readonly optionToggle = output<{
    layerId: string;
    question: RepoChatQuestion;
    option: RepoChatQuestionOption;
  }>();
  readonly customTextChange = output<{
    layerId: string;
    questionId: string;
    value: string;
  }>();
  readonly customEnter = output<{ event: Event; session: RepoChatSession }>();
  readonly clearLayerDrafts = output<string>();
  readonly submitLayerAnswers = output<RepoChatSession>();

  layerRoleLabel(session: RepoChatSession): string {
    return roleLabel(session);
  }

  pendingCount(session: RepoChatSession): number {
    return pendingQuestionsFor(session).length;
  }

  answeredCount(session: RepoChatSession): number {
    return buildLayerAnswers(this.questionDrafts(), session).length;
  }

  isAnswering(layerId: string): boolean {
    return Boolean(this.answeringLayers()[layerId]);
  }

  canSubmitLayer(session: RepoChatSession): boolean {
    return (
      session.status !== 'RUNNING' &&
      !this.isAnswering(session.layerId) &&
      !this.submittingBatchAnswers() &&
      this.workspaceReady() &&
      this.answeredCount(session) > 0
    );
  }
}
