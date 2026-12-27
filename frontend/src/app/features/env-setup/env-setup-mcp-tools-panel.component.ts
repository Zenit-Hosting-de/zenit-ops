import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import {
  MCPProbeResult,
  MCPToolCallResult,
  MCPToolInfo,
} from '../../core/models';
import {
  formatNumberDe,
  formatProbeCommand,
  formatToolOutput,
} from './env-setup-ui.util';

@Component({
  selector: 'app-env-setup-mcp-tools-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZAlert,
    ZDisclosure,
    ZField,
    ZSelect,
    ZInput,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-setup-mcp-tools-panel.component.html',
  styleUrl: './env-setup-mcp-tools-panel.component.css',
})
export class EnvSetupMcpToolsPanelComponent {
  readonly probingMcp = input.required<boolean>();
  readonly probeError = input.required<string>();
  readonly probeResults = input.required<readonly MCPProbeResult[]>();
  readonly probeOkCount = input.required<number>();
  readonly probeErrorCount = input.required<number>();
  readonly loadingMcpInfo = input.required<boolean>();
  readonly mcpTools = input.required<readonly MCPToolInfo[]>();
  readonly selectedPlaygroundTool = input.required<string>();
  readonly selectedPlaygroundToolInfo = input<MCPToolInfo | null>(null);
  readonly playgroundArgsJson = input.required<string>();
  readonly runningPlaygroundTool = input.required<boolean>();
  readonly playgroundError = input.required<string>();
  readonly playgroundResult = input<MCPToolCallResult | null>(null);

  readonly runMcpProbe = output<void>();
  readonly loadMcpTools = output<void>();
  readonly playgroundToolChange = output<string>();
  readonly playgroundArgsJsonChange = output<string>();
  readonly runPlaygroundTool = output<void>();
  readonly resetPlaygroundArgs = output<void>();
  readonly copyOutput = output<{ text: string; label: string }>();

  readonly formatNumber = formatNumberDe;
  readonly formatProbeCommand = formatProbeCommand;
  readonly formatToolOutput = formatToolOutput;
}
