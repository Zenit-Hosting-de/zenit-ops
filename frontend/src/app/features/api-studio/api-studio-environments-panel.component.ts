import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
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
} from 'zenit-ui';
import { APIEnvironment } from '../../core/devops-deep-api.service';
import {
  BEARER_TOKEN_TEMPLATE,
  ENV_PANEL_TITLE,
  ENV_SYNTAX_HINT,
  EnvVarRow,
  EnvVarRowUpdate,
  EnvVarSecretUpdate,
  EnvironmentVarDisplay,
  formatVarPlaceholder,
  objectKeysCount,
} from './api-studio-ui.util';

@Component({
  selector: 'app-api-studio-environments-panel',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZInput,
    ZSelect,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './api-studio-environments-panel.component.html',
  styleUrl: './api-studio-environments-panel.component.css',
})
export class ApiStudioEnvironmentsPanelComponent {
  readonly environments = input.required<APIEnvironment[]>();
  readonly activeEnvironmentId = input.required<string>();
  readonly activeEnvironment = input<APIEnvironment | null>(null);
  readonly activeEnvironmentVars = input<EnvironmentVarDisplay[]>([]);
  readonly envEditorOpen = input.required<boolean>();
  readonly envEditorId = input.required<string>();
  readonly envEditorName = input.required<string>();
  readonly envEditorRows = input.required<EnvVarRow[]>();
  readonly savingEnv = input.required<boolean>();
  readonly deletingEnvId = input.required<string>();

  readonly activeEnvironmentChange = output<string>();
  readonly openNew = output<void>();
  readonly openEdit = output<APIEnvironment>();
  readonly deleteEnv = output<APIEnvironment>();
  readonly copyPlaceholder = output<{ text: string; label: string }>();
  readonly closeEditor = output<void>();
  readonly saveEditor = output<void>();
  readonly editorNameChange = output<string>();
  readonly addVarRow = output<void>();
  readonly updateVarRow = output<EnvVarRowUpdate>();
  readonly updateVarSecret = output<EnvVarSecretUpdate>();
  readonly removeVarRow = output<number>();

  readonly envPanelTitle = ENV_PANEL_TITLE;
  readonly envSyntaxHint = ENV_SYNTAX_HINT;
  readonly bearerTokenTemplate = BEARER_TOKEN_TEMPLATE;

  readonly formatVarPlaceholder = formatVarPlaceholder;
  readonly objectKeysCount = objectKeysCount;
}
