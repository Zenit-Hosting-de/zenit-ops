import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import { MCPClientTarget, MCPServerSpec } from '../../core/models';
import { buildCustomMcpSpec, formatMcpCommand } from './env-setup-ui.util';

@Component({
  selector: 'app-env-setup-mcp-step',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZEmptyState,
    ZCheckbox,
    ZDisclosure,
    ZField,
    ZInput,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-setup-mcp-step.component.html',
  styleUrl: './env-setup-mcp-step.component.css',
})
export class EnvSetupMcpStepComponent {
  readonly allMcps = input.required<readonly MCPServerSpec[]>();
  readonly selectedMcpIds = input.required<readonly string[]>();
  readonly customMcps = input.required<readonly MCPServerSpec[]>();
  readonly availableClients = input.required<readonly MCPClientTarget[]>();
  readonly selectedClientIds = input.required<readonly string[]>();
  readonly loadingMcpPreview = input.required<boolean>();
  readonly mcpPreviewCount = input.required<number>();

  readonly mcpToggle = output<{ id: string; checked: boolean }>();
  readonly customMcpAdd = output<MCPServerSpec>();
  readonly customMcpRemove = output<string>();
  readonly customMcpWarning = output<string>();
  readonly clientToggle = output<{ id: string; checked: boolean }>();
  readonly loadMcpPreview = output<void>();

  readonly customMcpId = signal('');
  readonly customMcpName = signal('');
  readonly customMcpCommand = signal('');
  readonly customMcpArgs = signal('');

  readonly formatMcpCommand = formatMcpCommand;

  isMcpSelected(mcpId: string): boolean {
    return this.selectedMcpIds().includes(mcpId);
  }

  isCustomMcp(mcpId: string): boolean {
    return this.customMcps().some((m) => m.id === mcpId);
  }

  isClientSelected(clientId: string): boolean {
    return this.selectedClientIds().includes(clientId);
  }

  addCustomMcp(): void {
    const result = buildCustomMcpSpec(
      this.customMcpId(),
      this.customMcpName(),
      this.customMcpCommand(),
      this.customMcpArgs(),
      this.allMcps(),
    );
    if (result.error) {
      this.customMcpWarning.emit(result.error);
      return;
    }
    if (!result.spec) return;

    this.customMcpAdd.emit(result.spec);
    this.customMcpId.set('');
    this.customMcpName.set('');
    this.customMcpCommand.set('');
    this.customMcpArgs.set('');
  }
}
