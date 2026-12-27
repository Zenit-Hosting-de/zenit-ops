import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
} from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import { AgentMigrationResult, Workspace } from '../../core/models';
import { hasMigrationDetails } from './env-setup-ui.util';

@Component({
  selector: 'app-env-setup-migration-panel',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZBadge, ZButton, ZIcon, ZAlert],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-setup-migration-panel.component.html',
  styleUrl: './env-setup-migration-panel.component.css',
})
export class EnvSetupMigrationPanelComponent {
  readonly workspace = input.required<Workspace>();
  readonly migratingDryRun = input.required<boolean>();
  readonly migratingApply = input.required<boolean>();
  readonly migrationError = input.required<string>();
  readonly migrationResult = input<AgentMigrationResult | null>(null);

  readonly runMigration = output<boolean>();

  readonly showDetails = computed<boolean>(() => {
    const mig = this.migrationResult();
    return mig ? hasMigrationDetails(mig) : false;
  });
}
