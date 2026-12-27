import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZBadge, ZButton, ZIcon, ZPanel, ZPanelActions } from 'zenit-ui';
import { ProviderStatus } from '../../core/models';
import { isModelDiscovered, modelTierLabel, modelTierStatus } from './providers-ui.util';

@Component({
  selector: 'app-providers-agents-panel',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './providers-agents-panel.component.html',
  styleUrl: './providers-agents-panel.component.css',
})
export class ProvidersAgentsPanelComponent {
  readonly providers = input.required<readonly ProviderStatus[]>();
  readonly activeProvider = input.required<string>();
  readonly scanning = input.required<boolean>();

  readonly rescanRequested = output<void>();
  readonly providerSelected = output<string>();

  readonly modelTierStatus = modelTierStatus;
  readonly modelTierLabel = modelTierLabel;
  readonly isModelDiscovered = isModelDiscovered;
}
