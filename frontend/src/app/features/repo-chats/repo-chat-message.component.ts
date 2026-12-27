import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { ZBadge, ZBadgeStatus, ZDisclosure, ZIcon, ZSpinner } from 'zenit-ui';
import type {
  RepoChatMessage,
  RepoChatQuestion,
  RepoChatSession,
  RepoChatToolCall,
} from '../../core/models';
import {
  answeredQuestionsFor,
  formatCost,
  formatDuration,
  formatTime,
  formatTokens,
  hasMessageFooter,
  isStreamingMessage,
  toolCallSummary,
  toolStatusBadge,
  truncateText,
} from './repo-chats-stream.util';

@Component({
  selector: 'app-repo-chat-message',
  standalone: true,
  imports: [ZBadge, ZDisclosure, ZIcon, ZSpinner],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './repo-chat-message.component.html',
  styleUrl: './repo-chat-message.component.css',
})
export class RepoChatMessageComponent {
  readonly session = input.required<RepoChatSession>();
  readonly message = input.required<RepoChatMessage>();
  readonly isLast = input<boolean>(false);

  readonly streaming = computed<boolean>(() =>
    isStreamingMessage(this.session(), this.message(), this.isLast()),
  );

  readonly answeredQuestions = computed<RepoChatQuestion[]>(() =>
    answeredQuestionsFor(this.message()),
  );

  readonly showFooter = computed<boolean>(() => hasMessageFooter(this.message()));

  toolSummary(calls: RepoChatToolCall[]): string {
    return toolCallSummary(calls);
  }

  toolBadge(status?: string): ZBadgeStatus {
    return toolStatusBadge(status);
  }

  formatTimestamp(iso?: string): string {
    return formatTime(iso);
  }

  truncate(value: string, maxLen: number): string {
    return truncateText(value, maxLen);
  }

  formatDur(sec: number): string {
    return formatDuration(sec);
  }

  formatTok(n: number): string {
    return formatTokens(n);
  }

  formatPrice(usd: number): string {
    return formatCost(usd);
  }
}
