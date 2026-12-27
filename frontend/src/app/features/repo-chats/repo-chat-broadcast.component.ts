import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  input,
  output,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type { ModelOption, ProviderStatus, RepoChatSession } from '../../core/models';
import {
  pendingQuestionsFor,
  repoChipAriaLabel,
  roleLabel,
} from './repo-chats-stream.util';

@Component({
  selector: 'app-repo-chat-broadcast',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZInput,
    ZSelect,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './repo-chat-broadcast.component.html',
  styleUrl: './repo-chat-broadcast.component.css',
})
export class RepoChatBroadcastComponent {
  readonly sessions = input.required<RepoChatSession[]>();
  readonly selectedLayerIds = input.required<string[]>();
  readonly hasReadOnlyRepo = input<boolean>(false);
  readonly broadcastText = input.required<string>();
  readonly selectedProvider = input.required<string>();
  readonly selectedModel = input.required<string>();
  readonly availableProviders = input.required<ProviderStatus[]>();
  readonly defaultProviderLabel = input.required<string>();
  readonly selectedProviderModels = input.required<ModelOption[]>();
  readonly sendingBroadcast = input<boolean>(false);
  readonly canSendBroadcast = input<boolean>(false);
  readonly submitHint = input.required<string>();

  readonly selectCodeRepos = output<void>();
  readonly selectAllRepos = output<void>();
  readonly clearSelection = output<void>();
  readonly toggleLayer = output<string>();
  readonly broadcastTextChange = output<string>();
  readonly providerChange = output<string>();
  readonly modelChange = output<string>();
  readonly send = output<void>();

  private readonly broadcastInput = viewChild<ElementRef<HTMLTextAreaElement>>('broadcastInput');

  isLayerSelected(layerId: string): boolean {
    return this.selectedLayerIds().includes(layerId);
  }

  pendingCount(session: RepoChatSession): number {
    return pendingQuestionsFor(session).length;
  }

  chipAriaLabel(session: RepoChatSession): string {
    return repoChipAriaLabel(session);
  }

  layerRoleLabel(session: RepoChatSession): string {
    return roleLabel(session);
  }

  onBroadcastKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (this.canSendBroadcast()) {
        this.send.emit();
      }
    }
  }

  focusInput(): void {
    const el = this.broadcastInput()?.nativeElement;
    if (el) {
      el.focus();
      el.scrollIntoView({ block: 'nearest' });
    }
  }
}
