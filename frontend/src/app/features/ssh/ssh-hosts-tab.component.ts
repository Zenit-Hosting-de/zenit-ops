import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import { SSHExecResult, SSHGroup, SSHHost, SSHKey } from '../../core/models';
import { SshTerminalPanelComponent } from './ssh-terminal-panel.component';
import {
  SSHHostFormDraft,
  SSHHostHealthSummary,
  groupNameById,
  hostKeyFingerprint,
  resolveHostKeyLabel,
} from './ssh-ui.util';

@Component({
  selector: 'app-ssh-hosts-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
    SshTerminalPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './ssh-hosts-tab.component.html',
  styleUrl: './ssh-hosts-tab.component.css',
})
export class SshHostsTabComponent {
  readonly hosts = input.required<readonly SSHHost[]>();
  readonly keys = input.required<readonly SSHKey[]>();
  readonly groups = input.required<readonly SSHGroup[]>();
  readonly lockedKeys = input.required<readonly SSHKey[]>();
  readonly editingHostId = input<string | null>(null);
  readonly savingHost = input.required<boolean>();
  readonly hostForm = input.required<SSHHostFormDraft>();
  readonly testingHostId = input<string | null>(null);
  readonly testingFleet = input.required<boolean>();
  readonly openingK8sHostId = input<string | null>(null);
  readonly resettingHostKeyId = input<string | null>(null);
  readonly hostHealth = input.required<Readonly<Record<string, SSHExecResult>>>();
  readonly fleetSummary = input<SSHHostHealthSummary | null>(null);
  readonly lastHostTest = input<SSHExecResult | null>(null);
  readonly activeHost = input<SSHHost | null>(null);
  readonly terminalSessionSeq = input.required<number>();

  readonly hostFormPatch = output<Partial<SSHHostFormDraft>>();
  readonly hostGroupToggle = output<{ groupId: string; checked: boolean }>();
  readonly saveHost = output<void>();
  readonly cancelEditHost = output<void>();
  readonly dismissLastHostTest = output<void>();
  readonly testAllHosts = output<void>();
  readonly testHost = output<SSHHost>();
  readonly connectTerminal = output<SSHHost>();
  readonly openInKubernetes = output<SSHHost>();
  readonly resetHostKey = output<SSHHost>();
  readonly startEditHost = output<SSHHost>();
  readonly deleteHost = output<SSHHost>();
  readonly jumpToUnlockKey = output<SSHKey>();
  readonly copyText = output<{ text: string; label: string }>();

  patchForm(update: Partial<SSHHostFormDraft>): void {
    this.hostFormPatch.emit(update);
  }

  getGroupName(groupId: string): string {
    return groupNameById(this.groups(), groupId);
  }

  getHostKeyLabel(host: SSHHost): string {
    return resolveHostKeyLabel(host, this.keys(), this.groups());
  }

  getHostKeyFingerprint(host: SSHHost): string {
    return hostKeyFingerprint(host);
  }
}
