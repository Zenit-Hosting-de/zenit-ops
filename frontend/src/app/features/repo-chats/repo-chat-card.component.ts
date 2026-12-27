import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZBadge, ZBadgeStatus, ZButton, ZIcon, ZInput } from 'zenit-ui';
import type {
  RepoChatQuestion,
  RepoChatQuestionOption,
  RepoChatSession,
  RepoChatTerminalResult,
} from '../../core/models';
import { RepoChatMessageComponent } from './repo-chat-message.component';
import { RepoChatQuestionListComponent } from './repo-chat-question-list.component';
import {
  type QuestionDraft,
  buildLayerAnswers,
  formatCost,
  formatTokens,
  pendingQuestionsFor,
  roleLabel,
  shortSessionId,
  statusBadge,
} from './repo-chats-stream.util';

@Component({
  selector: 'app-repo-chat-card',
  standalone: true,
  imports: [
    FormsModule,
    ZBadge,
    ZButton,
    ZIcon,
    ZInput,
    RepoChatMessageComponent,
    RepoChatQuestionListComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './repo-chat-card.component.html',
  styleUrl: './repo-chat-card.component.css',
})
export class RepoChatCardComponent {
  readonly session = input.required<RepoChatSession>();
  readonly focused = input<boolean>(false);
  readonly totalSessions = input<number>(1);
  readonly submitHint = input.required<string>();
  readonly directDraft = input<string>('');
  readonly questionDrafts = input.required<Record<string, QuestionDraft>>();
  readonly sending = input<boolean>(false);
  readonly answering = input<boolean>(false);
  readonly submittingBatchAnswers = input<boolean>(false);
  readonly stopping = input<boolean>(false);
  readonly resetting = input<boolean>(false);
  readonly terminalLaunching = input<boolean>(false);
  readonly workspaceReady = input<boolean>(false);
  readonly fallbackCommand = input<RepoChatTerminalResult | null>(null);

  readonly focusRepo = output<string>();
  readonly openInTerminal = output<RepoChatSession>();
  readonly copyResumeCommand = output<RepoChatSession>();
  readonly stopSession = output<RepoChatSession>();
  readonly resetSession = output<RepoChatSession>();
  readonly copyText = output<{ text: string; successMessage: string }>();
  readonly dismissFallback = output<string>();
  readonly directDraftChange = output<{ layerId: string; value: string }>();
  readonly sendDirect = output<RepoChatSession>();
  readonly questionOptionToggle = output<{
    layerId: string;
    question: RepoChatQuestion;
    option: RepoChatQuestionOption;
  }>();
  readonly questionCustomTextChange = output<{
    layerId: string;
    questionId: string;
    value: string;
  }>();
  readonly questionCustomEnter = output<{ event: Event; session: RepoChatSession }>();
  readonly clearQuestionDrafts = output<string>();
  readonly submitLayerAnswers = output<RepoChatSession>();

  private readonly cardEl = viewChild<ElementRef<HTMLElement>>('cardEl');
  private readonly threadEl = viewChild<ElementRef<HTMLElement>>('threadEl');

  private pinnedBottom = true;
  readonly scrolledUp = signal<boolean>(false);

  readonly pendingQuestions = computed<RepoChatQuestion[]>(() =>
    pendingQuestionsFor(this.session()),
  );

  readonly layerRoleLabel = computed<string>(() => roleLabel(this.session()));

  readonly badgeStatus = computed<ZBadgeStatus>(() => statusBadge(this.session().status));

  readonly answeredCount = computed<number>(
    () => buildLayerAnswers(this.questionDrafts(), this.session()).length,
  );

  readonly canSendDirect = computed<boolean>(
    () =>
      !this.sending() &&
      this.directDraft().trim().length > 0 &&
      this.workspaceReady(),
  );

  readonly canSubmitLayer = computed<boolean>(
    () =>
      this.session().status !== 'RUNNING' &&
      !this.answering() &&
      !this.submittingBatchAnswers() &&
      this.workspaceReady() &&
      this.answeredCount() > 0,
  );

  shortId(id: string): string {
    return shortSessionId(id);
  }

  formatTok(n: number): string {
    return formatTokens(n);
  }

  formatPrice(usd: number): string {
    return formatCost(usd);
  }

  onThreadScroll(event: Event): void {
    const el = event.target as HTMLElement | null;
    if (!el) return;
    const distanceToBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const pinned = distanceToBottom <= 48;
    this.pinnedBottom = pinned;
    this.scrolledUp.set(!pinned);
  }

  jumpToBottom(): void {
    this.pinToBottomAndScroll();
  }

  pinToBottomAndScroll(): void {
    this.pinnedBottom = true;
    this.scrolledUp.set(false);
    this.scrollToBottom(true);
  }

  resetScroll(): void {
    this.pinnedBottom = true;
    this.scrolledUp.set(false);
  }

  scrollToBottom(force = false): void {
    if (!force && !this.pinnedBottom) return;
    queueMicrotask(() => {
      const el = this.threadEl()?.nativeElement;
      if (el) {
        el.scrollTop = el.scrollHeight;
      }
    });
  }

  scrollIntoViewAndBottom(): void {
    queueMicrotask(() => {
      this.cardEl()?.nativeElement.scrollIntoView({ behavior: 'smooth', block: 'center' });
      this.scrollToBottom(true);
    });
  }

  onDirectKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (this.canSendDirect()) {
        this.sendDirect.emit(this.session());
      }
    }
  }
}
