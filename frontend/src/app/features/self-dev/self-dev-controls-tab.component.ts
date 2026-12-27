import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
} from '@angular/core';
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
} from 'zenit-ui';
import { SelfDevStatus, SelfDevVerifyRequest } from '../../core/selfdev.models';
import {
  VerifyPresetId,
  devBackendUrl,
  devFrontendUrl,
  devStackBadgeStatus,
  devStackMetricValue,
  isDevStackAnyRunning,
  prodBadgeLabel,
  prodBadgeStatus,
  serviceBadgeLabel,
  serviceBadgeStatus,
} from './self-dev-ui.util';

export interface VerifyTriggerEvent {
  preset: VerifyPresetId;
  req: SelfDevVerifyRequest;
}

@Component({
  selector: 'app-self-dev-controls-tab',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZInput,
    ZField,
    ZCheckbox,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './self-dev-controls-tab.component.html',
  styleUrl: './self-dev-controls-tab.component.css',
})
export class SelfDevControlsTabComponent {
  readonly status = input.required<SelfDevStatus>();
  readonly startingDevStack = input.required<boolean>();
  readonly stoppingDevStack = input.required<boolean>();
  readonly startingVerifyPreset = input.required<VerifyPresetId | null>();
  readonly isAnyRunActive = input.required<boolean>();
  readonly promotePort = input.required<string>();
  readonly promotePortNumber = input.required<number>();
  readonly promoteSkipVerify = input.required<boolean>();
  readonly promoteNoRestart = input.required<boolean>();
  readonly promoteWithBrowser = input.required<boolean>();
  readonly startingPromote = input.required<boolean>();
  readonly startingRollback = input.required<boolean>();

  readonly startDevStack = output<void>();
  readonly stopDevStack = output<void>();
  readonly startVerify = output<VerifyTriggerEvent>();
  readonly promotePortChange = output<unknown>();
  readonly promoteSkipVerifyChange = output<boolean>();
  readonly promoteNoRestartChange = output<boolean>();
  readonly promoteWithBrowserChange = output<boolean>();
  readonly promote = output<void>();
  readonly rollback = output<void>();

  readonly isDevStackAnyRunning = isDevStackAnyRunning;
  readonly devBackendUrl = devBackendUrl;
  readonly devFrontendUrl = devFrontendUrl;
  readonly devStackBadgeStatus = devStackBadgeStatus;
  readonly devStackMetricValue = devStackMetricValue;
  readonly prodBadgeStatus = prodBadgeStatus;
  readonly prodBadgeLabel = prodBadgeLabel;
  readonly serviceBadgeStatus = serviceBadgeStatus;
  readonly serviceBadgeLabel = serviceBadgeLabel;

  emitVerify(preset: VerifyPresetId, req: SelfDevVerifyRequest): void {
    this.startVerify.emit({ preset, req });
  }
}
