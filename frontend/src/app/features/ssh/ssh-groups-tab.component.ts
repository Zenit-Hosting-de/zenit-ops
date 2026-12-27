import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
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
import { SSHExecResult, SSHGroup, SSHHost, SSHKey, Workspace } from '../../core/models';
import { SshGroupExecPanelComponent } from './ssh-group-exec-panel.component';
import {
  SSHGroupFormDraft,
  formatGroupNames,
  keyNameById,
} from './ssh-ui.util';

@Component({
  selector: 'app-ssh-groups-tab',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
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
    SshGroupExecPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './ssh-groups-tab.component.html',
  styleUrl: './ssh-groups-tab.component.css',
})
export class SshGroupsTabComponent {
  readonly groups = input.required<readonly SSHGroup[]>();
  readonly keys = input.required<readonly SSHKey[]>();
  readonly hosts = input.required<readonly SSHHost[]>();
  readonly editingGroupId = input<string | null>(null);
  readonly savingGroup = input.required<boolean>();
  readonly groupForm = input.required<SSHGroupFormDraft>();
  readonly groupAssignmentsMap = input.required<Readonly<Record<string, string[]>>>();
  readonly selectedTestGroup = input<SSHGroup | null>(null);
  readonly testGroupId = input.required<string>();
  readonly testHostFilter = input.required<string>();
  readonly testCommand = input.required<string>();
  readonly execRunning = input.required<boolean>();
  readonly execError = input.required<string>();
  readonly execResults = input.required<readonly SSHExecResult[]>();
  readonly selectedWorkspace = input<Workspace | null>(null);
  readonly wsSelectedGroupIds = input.required<readonly string[]>();
  readonly savingWsGroups = input.required<boolean>();

  readonly groupFormPatch = output<Partial<SSHGroupFormDraft>>();
  readonly groupHostToggle = output<{ hostId: string; checked: boolean }>();
  readonly saveGroup = output<void>();
  readonly cancelEditGroup = output<void>();
  readonly startEditGroup = output<SSHGroup>();
  readonly selectGroupForTester = output<SSHGroup>();
  readonly deleteGroup = output<SSHGroup>();
  readonly testGroupChange = output<string>();
  readonly testHostFilterChange = output<string>();
  readonly testCommandChange = output<string>();
  readonly runGroupCommand = output<void>();
  readonly workspaceGroupToggle = output<{ groupId: string; checked: boolean }>();
  readonly saveWorkspaceGroups = output<void>();

  patchForm(update: Partial<SSHGroupFormDraft>): void {
    this.groupFormPatch.emit(update);
  }

  onAccessModeChange(value: string): void {
    this.patchForm({ accessMode: value === 'read-write' ? 'read-write' : 'read-only' });
  }

  getKeyName(keyId: string): string {
    return keyNameById(this.keys(), keyId);
  }

  getFormattedGroupNames(groupIds: readonly string[]): string {
    return formatGroupNames(this.groups(), groupIds);
  }

  getWorkspacePanelTitle(): string {
    const ws = this.selectedWorkspace();
    return ws
      ? `Schnell-Freigabe für Workspace: ${ws.name}`
      : 'Agent-Zugriff für aktuelles Projekt';
  }
}
