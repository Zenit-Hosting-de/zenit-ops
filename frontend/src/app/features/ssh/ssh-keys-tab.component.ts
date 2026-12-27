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
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import { DiscoveredSSHKey, SSHHost, SSHKey } from '../../core/models';
import {
  SSHKeyGenDraft,
  SSHKeyImportDraft,
  SSHKeyStatusBadge,
  hostsUsingKey,
  isKeyPathRegistered,
  keyStatusBadge,
} from './ssh-ui.util';

@Component({
  selector: 'app-ssh-keys-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './ssh-keys-tab.component.html',
  styleUrl: './ssh-keys-tab.component.css',
})
export class SshKeysTabComponent {
  readonly keys = input.required<readonly SSHKey[]>();
  readonly hosts = input.required<readonly SSHHost[]>();
  readonly discoveredKeys = input.required<readonly DiscoveredSSHKey[]>();
  readonly genForm = input.required<SSHKeyGenDraft>();
  readonly generatingKey = input.required<boolean>();
  readonly lastGeneratedKey = input<SSHKey | null>(null);
  readonly importForm = input.required<SSHKeyImportDraft>();
  readonly importingKey = input.required<boolean>();
  readonly discoveringKeys = input.required<boolean>();
  readonly registeringKeyPath = input<string | null>(null);
  readonly unlockingKeyId = input<string | null>(null);
  readonly unlockingKey = input.required<boolean>();
  readonly unlockPassphrase = input.required<string>();
  readonly unlockRememberPassphrase = input.required<boolean>();
  readonly assigningKeyId = input<string | null>(null);
  readonly assignHostSelection = input.required<readonly string[]>();
  readonly assigningKey = input.required<boolean>();

  readonly genFormPatch = output<Partial<SSHKeyGenDraft>>();
  readonly generateKey = output<void>();
  readonly dismissGeneratedKey = output<void>();
  readonly importFormPatch = output<Partial<SSHKeyImportDraft>>();
  readonly importKey = output<void>();
  readonly discoverKeys = output<void>();
  readonly registerDiscoveredKey = output<DiscoveredSSHKey>();
  readonly lockKey = output<SSHKey>();
  readonly toggleUnlockKey = output<SSHKey>();
  readonly cancelUnlockKey = output<void>();
  readonly unlockPassphraseChange = output<string>();
  readonly unlockRememberPassphraseChange = output<boolean>();
  readonly submitUnlockKey = output<SSHKey>();
  readonly deleteSavedPassphrase = output<SSHKey>();
  readonly toggleAssignKey = output<SSHKey>();
  readonly cancelAssignKey = output<void>();
  readonly selectAllHostsForAssign = output<void>();
  readonly assignHostToggle = output<{ hostId: string; checked: boolean }>();
  readonly submitAssignKey = output<SSHKey>();
  readonly newHostWithKey = output<SSHKey>();
  readonly deleteKey = output<SSHKey>();
  readonly copyText = output<{ text: string; label: string }>();

  patchGenForm(update: Partial<SSHKeyGenDraft>): void {
    this.genFormPatch.emit(update);
  }

  patchImportForm(update: Partial<SSHKeyImportDraft>): void {
    this.importFormPatch.emit(update);
  }

  isRegistered(path: string): boolean {
    return isKeyPathRegistered(this.keys(), path);
  }

  getHostsUsingKey(keyId: string): SSHHost[] {
    return hostsUsingKey(this.hosts(), keyId);
  }

  getKeyStatusBadge(key: SSHKey): SSHKeyStatusBadge | null {
    return keyStatusBadge(key);
  }

  onAssignHostCheckboxChange(hostId: string, event: Event): void {
    const target = event.target;
    if (target instanceof HTMLInputElement) {
      this.assignHostToggle.emit({ hostId, checked: target.checked });
    }
  }
}
