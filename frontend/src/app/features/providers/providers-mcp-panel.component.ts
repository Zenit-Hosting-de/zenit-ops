import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { ZBadge, ZButton, ZIcon, ZPanel, ZPanelActions, ZSkeleton } from 'zenit-ui';
import { MCPInfo } from '../../core/models';
import {
  MCP_CLIENTS,
  MCPClientOption,
  mcpCategoryLabel,
  mcpCategoryStatus,
  resolveMcpSnippet,
  resolveNextMcpTabIndex,
} from './providers-ui.util';

@Component({
  selector: 'app-providers-mcp-panel',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZBadge, ZButton, ZIcon, ZSkeleton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './providers-mcp-panel.component.html',
  styleUrl: './providers-mcp-panel.component.css',
})
export class ProvidersMcpPanelComponent {
  readonly mcpInfo = input<MCPInfo | null>(null);
  readonly loadingMcp = input.required<boolean>();
  readonly selectedMcpClient = input.required<string>();
  readonly copiedMcpSnippet = input.required<boolean>();
  readonly mcpClients = input<readonly MCPClientOption[]>(MCP_CLIENTS);

  readonly refreshMcp = output<void>();
  readonly clientSelected = output<string>();
  readonly copySnippet = output<void>();

  readonly selectedSnippet = computed<string>(() =>
    resolveMcpSnippet(this.mcpInfo(), this.selectedMcpClient(), this.mcpClients()),
  );

  readonly mcpCategoryLabel = mcpCategoryLabel;
  readonly mcpCategoryStatus = mcpCategoryStatus;

  onTabKeydown(event: KeyboardEvent, index: number): void {
    const clients = this.mcpClients();
    const nextIdx = resolveNextMcpTabIndex(event.key, index, clients.length);
    if (nextIdx === null) return;
    event.preventDefault();
    const nextClient = clients[nextIdx];
    this.clientSelected.emit(nextClient.id);
    queueMicrotask(() => {
      const el = document.getElementById(`mcp-tab-${nextClient.id}`);
      el?.focus();
    });
  }
}
