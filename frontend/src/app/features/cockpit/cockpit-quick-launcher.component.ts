import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { ZBadge, ZButton, ZIcon, ZInput, ZSegment, ZSelect } from 'zenit-ui';
import { LayerConfig } from '../../core/models';
import { CockpitQuickMode, QUICK_MODE_OPTIONS } from './cockpit-ui.util';

@Component({
  selector: 'app-cockpit-quick-launcher',
  imports: [FormsModule, RouterLink, ZBadge, ZButton, ZIcon, ZInput, ZSegment, ZSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit-quick-launcher.component.html',
  styleUrl: './cockpit-quick-launcher.component.css',
})
export class CockpitQuickLauncherComponent {
  readonly workspaceName = input.required<string>();
  readonly layers = input<LayerConfig[]>([]);
  readonly mode = input.required<CockpitQuickMode>();
  readonly layerId = input<string>('');
  readonly promptText = input<string>('');
  readonly submitting = input<boolean>(false);
  readonly error = input<string>('');
  readonly canSubmit = input<boolean>(false);
  readonly isHubSelected = input<boolean>(false);
  readonly placeholder = input<string>('');
  readonly submitLabel = input<string>('Starten');
  readonly submitIcon = input<string>('play_arrow');
  readonly targetHint = input<string>('');

  readonly modeChange = output<string>();
  readonly layerIdChange = output<string>();
  readonly promptTextChange = output<string>();
  readonly submitAction = output<void>();

  readonly quickModeOptions = QUICK_MODE_OPTIONS;

  onComposerKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (this.canSubmit()) {
        this.submitAction.emit();
      }
    }
  }
}
