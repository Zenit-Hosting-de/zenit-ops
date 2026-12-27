import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
} from 'zenit-ui';
import { WorkspaceBundle, WorkspaceBundleImportResult } from '../../core/models';

@Component({
  selector: 'app-cockpit-blueprint',
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZDisclosure,
    ZField,
    ZIcon,
    ZInput,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit-blueprint.component.html',
  styleUrl: './cockpit-blueprint.component.css',
})
export class CockpitBlueprintComponent {
  readonly workspaceName = input.required<string>();
  readonly open = input<boolean>(false);
  readonly downloadFilename = input<string>('workspace-blueprint.json');

  readonly exportingBlueprint = input<boolean>(false);
  readonly exportedBundle = input<WorkspaceBundle | null>(null);
  readonly exportedBlueprintJson = input<string>('');
  readonly exportPreviewOpen = input<boolean>(false);
  readonly blueprintExportError = input<string>('');

  readonly importJsonText = input<string>('');
  readonly importFileName = input<string>('');
  readonly importPolicy = input<boolean>(true);
  readonly importMemory = input<boolean>(true);
  readonly importServices = input<boolean>(true);
  readonly importApiRequests = input<boolean>(true);
  readonly importingBlueprint = input<boolean>(false);
  readonly importingDryRun = input<boolean>(true);
  readonly blueprintImportError = input<string>('');
  readonly importResult = input<WorkspaceBundleImportResult | null>(null);
  readonly canRunBlueprintImport = input<boolean>(false);

  readonly openChange = output<boolean>();
  readonly exportBlueprint = output<void>();
  readonly copyExportedBlueprint = output<void>();
  readonly exportPreviewOpenChange = output<boolean>();
  readonly fileChosen = output<File>();
  readonly importJsonTextChange = output<string>();
  readonly clearImport = output<void>();
  readonly importPolicyChange = output<boolean>();
  readonly importMemoryChange = output<boolean>();
  readonly importServicesChange = output<boolean>();
  readonly importApiRequestsChange = output<boolean>();
  readonly runImport = output<boolean>();

  onFileInputChange(event: Event): void {
    const inputEl = event.target as HTMLInputElement | null;
    const file = inputEl?.files?.[0];
    if (!file) return;
    this.fileChosen.emit(file);
    if (inputEl) {
      inputEl.value = '';
    }
  }
}
