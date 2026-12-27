import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZToggle,
} from 'zenit-ui';
import {
  EnvHealthProbeResult,
  EnvKind,
  EnvResourceLink,
  EnvResourceLinkKind,
  Environment,
} from '../../core/environments.models';
import { K8sContextInfo, LayerConfig, SSHHost } from '../../core/models';
import {
  EnvOverviewDraft,
  formatLinkKind,
  healthBadgeText,
  makeClientId,
  safeExternalUrl,
} from './environments-ui.util';

@Component({
  selector: 'app-env-overview-tab',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-overview-tab.component.html',
  styleUrl: './env-overview-tab.component.css',
})
export class EnvOverviewTabComponent {
  readonly isCreatingNew = input.required<boolean>();
  readonly selectedEnv = input<Environment | null>(null);
  readonly selectedEnvHealth = input<EnvHealthProbeResult | null>(null);
  readonly savingEnv = input.required<boolean>();
  readonly deletingEnv = input.required<boolean>();
  readonly draft = input.required<EnvOverviewDraft>();
  readonly k8sContexts = input.required<readonly K8sContextInfo[]>();
  readonly k8sNamespaces = input.required<readonly string[]>();
  readonly sshHosts = input.required<readonly SSHHost[]>();
  readonly workspaceLayers = input.required<readonly LayerConfig[]>();
  readonly environments = input.required<readonly Environment[]>();

  readonly nameChange = output<string>();
  readonly kindChange = output<EnvKind>();
  readonly kubeContextSelect = output<string>();
  readonly draftPatch = output<Partial<EnvOverviewDraft>>();
  readonly linkAdd = output<EnvResourceLink>();
  readonly linkRemove = output<string>();
  readonly selectEnvByTarget = output<string>();
  readonly save = output<void>();
  readonly cancelCreate = output<void>();
  readonly deleteEnv = output<void>();

  readonly newLinkKind = signal<EnvResourceLinkKind>('url');
  readonly newLinkLabel = signal<string>('');
  readonly newLinkTarget = signal<string>('');
  readonly newLinkDescription = signal<string>('');

  readonly formatLinkKind = formatLinkKind;
  readonly healthBadgeText = healthBadgeText;
  readonly safeExternalUrl = safeExternalUrl;

  patch(update: Partial<EnvOverviewDraft>): void {
    this.draftPatch.emit(update);
  }

  onNewLinkKindChange(kind: EnvResourceLinkKind): void {
    this.newLinkKind.set(kind);
    this.newLinkTarget.set('');
    this.newLinkLabel.set('');
  }

  onPickSshHostForLink(hostId: string): void {
    this.newLinkTarget.set(hostId);
    const h = this.sshHosts().find((item) => item.id === hostId);
    if (h && !this.newLinkLabel().trim()) {
      this.newLinkLabel.set(`SSH: ${h.name}`);
    }
  }

  onPickLayerForLink(layerId: string): void {
    this.newLinkTarget.set(layerId);
    const l = this.workspaceLayers().find((item) => item.id === layerId);
    if (l && !this.newLinkLabel().trim()) {
      this.newLinkLabel.set(l.name);
    }
  }

  onPickEnvForLink(envId: string): void {
    this.newLinkTarget.set(envId);
    const e = this.environments().find((item) => item.id === envId);
    if (e && !this.newLinkLabel().trim()) {
      this.newLinkLabel.set(e.name);
    }
  }

  addLink(): void {
    const label = this.newLinkLabel().trim();
    const target = this.newLinkTarget().trim();
    if (!label || !target) return;
    if (this.newLinkKind() === 'url' && !safeExternalUrl(target)) {
      return;
    }

    const link: EnvResourceLink = {
      id: makeClientId('lnk'),
      kind: this.newLinkKind(),
      label,
      target,
      description: this.newLinkDescription().trim() || undefined,
    };
    this.linkAdd.emit(link);
    this.newLinkLabel.set('');
    this.newLinkTarget.set('');
    this.newLinkDescription.set('');
  }
}
