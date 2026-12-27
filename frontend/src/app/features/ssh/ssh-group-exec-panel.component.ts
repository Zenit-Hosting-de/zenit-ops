import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import { SSHExecResult, SSHGroup, SSHHost } from '../../core/models';
import { hostNameById } from './ssh-ui.util';

@Component({
  selector: 'app-ssh-group-exec-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZField,
    ZSelect,
    ZInput,
    ZButton,
    ZIcon,
    ZAlert,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './ssh-group-exec-panel.component.html',
  styleUrl: './ssh-group-exec-panel.component.css',
})
export class SshGroupExecPanelComponent {
  readonly groups = input.required<readonly SSHGroup[]>();
  readonly hosts = input.required<readonly SSHHost[]>();
  readonly selectedTestGroup = input<SSHGroup | null>(null);
  readonly testGroupId = input.required<string>();
  readonly testHostFilter = input.required<string>();
  readonly testCommand = input.required<string>();
  readonly execRunning = input.required<boolean>();
  readonly execError = input.required<string>();
  readonly execResults = input.required<readonly SSHExecResult[]>();

  readonly testGroupChange = output<string>();
  readonly testHostFilterChange = output<string>();
  readonly testCommandChange = output<string>();
  readonly runCommand = output<void>();

  getHostLabel(hostId: string): string {
    return hostNameById(this.hosts(), hostId);
  }
}
