import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZBadge, ZIcon, ZInput } from 'zenit-ui';
import type {
  RepoChatQuestion,
  RepoChatQuestionOption,
  RepoChatSession,
} from '../../core/models';
import {
  type QuestionDraft,
  getQuestionDraft,
  hasQuestionDraft,
  isOptionSelected,
  pendingQuestionsFor,
  questionSourceLabel,
} from './repo-chats-stream.util';

@Component({
  selector: 'app-repo-chat-question-list',
  standalone: true,
  imports: [FormsModule, ZBadge, ZIcon, ZInput],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './repo-chat-question-list.component.html',
  styleUrl: './repo-chat-question-list.component.css',
})
export class RepoChatQuestionListComponent {
  readonly session = input.required<RepoChatSession>();
  readonly compact = input<boolean>(false);
  readonly questionDrafts = input.required<Record<string, QuestionDraft>>();
  readonly disabled = input<boolean>(false);

  readonly optionToggle = output<{ question: RepoChatQuestion; option: RepoChatQuestionOption }>();
  readonly customTextChange = output<{ questionId: string; value: string }>();
  readonly customEnter = output<Event>();

  readonly pendingQuestions = computed<RepoChatQuestion[]>(() =>
    pendingQuestionsFor(this.session()),
  );

  sourceLabel(source?: string): string {
    return questionSourceLabel(source);
  }

  hasDraft(questionId: string): boolean {
    return hasQuestionDraft(this.questionDrafts(), this.session().layerId, questionId);
  }

  isSelected(questionId: string, label: string): boolean {
    return isOptionSelected(this.questionDrafts(), this.session().layerId, questionId, label);
  }

  customTextFor(questionId: string): string {
    return getQuestionDraft(this.questionDrafts(), this.session().layerId, questionId).customText;
  }
}
