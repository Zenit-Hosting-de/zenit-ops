import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { ZAlert, ZAlertAction, ZBadge, ZBadgeStatus, ZButton, ZIcon } from 'zenit-ui';
import { GitSyncResult, GitSyncStatus } from '../../core/forge-sync.models';
import { DetectedForgeRepo, ForgeProvider } from '../../core/forge.models';
import { WorkingTreeStatus } from '../../core/git-client.models';
import { shortSha } from './git-ui.utils';

@Component({
  selector: 'app-git-status-bar',
  standalone: true,
  imports: [ZAlert, ZAlertAction, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gsb-stack {
      display: grid;
      gap: var(--space-3);
      min-width: 0;
    }

    .gsb-bar {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gsb-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gsb-meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .gsb-link {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--info);
      text-decoration: none;
    }

    .gsb-link:hover {
      text-decoration: underline;
    }

    .gsb-pre {
      margin: var(--space-2) 0 0;
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      white-space: pre-wrap;
      word-break: break-word;
      overflow: auto;
      max-height: calc(var(--space-9) * 3);
      color: var(--text);
    }
  `,
  template: `
    <div class="gsb-stack">
      <section class="gsb-bar" aria-label="Git-Status-Übersicht">
        <div class="gsb-row">
          <div class="z-cluster">
            <span class="title-sm">{{ workspaceName() }}</span>

            @if (status(); as st) {
              @if (st.isGitRepo) {
                <z-badge status="info">Branch: {{ st.branch || 'HEAD detached' }}</z-badge>
                @if (st.headSha) {
                  <z-badge status="neutral">HEAD {{ shortShaFn(st.headSha) }}</z-badge>
                }
                <z-badge [status]="st.upstream ? 'neutral' : 'warning'">
                  {{ st.upstream || 'Kein Upstream' }}
                </z-badge>
                <z-badge [status]="st.ahead > 0 ? 'info' : 'neutral'">↑ {{ st.ahead }}</z-badge>
                <z-badge [status]="st.behind > 0 ? 'warning' : 'neutral'">↓ {{ st.behind }}</z-badge>
                <z-badge [status]="st.staged.length > 0 ? 'success' : 'neutral'">Staged: {{ st.staged.length }}</z-badge>
                <z-badge [status]="st.unstaged.length > 0 ? 'warning' : 'neutral'">Unstaged: {{ st.unstaged.length }}</z-badge>
                <z-badge [status]="st.untracked.length > 0 ? 'info' : 'neutral'">Untracked: {{ st.untracked.length }}</z-badge>
                @if (st.clean && st.conflicted.length === 0) {
                  <z-badge status="success" [dot]="true">Sauber</z-badge>
                }
              } @else {
                <z-badge status="warning" [dot]="true">Kein Git-Repository</z-badge>
              }
            } @else if (loadingStatus()) {
              <z-badge status="info">Lade Git-Status …</z-badge>
            }
          </div>

          <div class="z-cluster">
            @if (detected(); as det) {
              @if (det.detected && det.provider) {
                <z-badge [status]="providerBadgeStatus(det.provider)">
                  {{ providerLabel(det.provider) }}
                </z-badge>
                @if (det.instanceName) {
                  <span class="caption z-muted">{{ det.instanceName }}</span>
                }
                @if (det.fullPath) {
                  @if (det.webUrl) {
                    <a class="gsb-link mono-sm" [href]="det.webUrl" target="_blank" rel="noopener noreferrer">
                      {{ det.fullPath }}
                      <z-icon name="open_in_new" size="sm" />
                    </a>
                  } @else {
                    <span class="mono-sm">{{ det.fullPath }}</span>
                  }
                }
              }
            }

            <z-badge [status]="tokenAuthBadgeStatus()" [dot]="true">
              {{ tokenAuthLabel() }}
            </z-badge>
          </div>
        </div>

        @if (status()?.repoPath || status()?.lastCommitSubject) {
          <div class="gsb-meta">
            @if (status()?.repoPath; as rp) {
              <span class="caption z-mono z-muted">{{ rp }}</span>
            }
            @if (status()?.lastCommitSubject; as subj) {
              <span class="caption z-muted">Letzter Commit: {{ subj }}</span>
            }
          </div>
        }
      </section>

      @if (statusError()) {
        <z-alert status="danger" title="Git-Status konnte nicht geladen werden" icon="error">
          {{ statusError() }}
          <button zAlertAction zBtn="secondary" size="sm" type="button" (click)="retryStatus.emit()">
            Erneut versuchen
          </button>
        </z-alert>
      }

      @if (lastSyncResult(); as res) {
        <z-alert [status]="res.ok ? 'success' : 'danger'" [title]="syncResultTitle(res)">
          <div class="z-cluster">
            @if (res.branch) {
              <z-badge status="info">Branch: {{ res.branch }}</z-badge>
            }
            @if (res.remote) {
              <z-badge status="neutral">Remote: {{ res.remote }}</z-badge>
            }
            @if (res.authUsed) {
              <z-badge status="success">Auth: {{ authUsedLabel(res.authUsed) }}</z-badge>
            }
            @if (res.commitSha) {
              <z-badge status="neutral">SHA: {{ shortShaFn(res.commitSha) }}</z-badge>
            }
          </div>
          @if (res.error) {
            <p class="body-sm">{{ res.error }}</p>
          }
          @if (res.output) {
            <pre class="gsb-pre mono-sm">{{ res.output }}</pre>
          }
          <button zAlertAction zBtn="secondary" size="sm" type="button" (click)="dismissSyncResult.emit()">
            Schließen
          </button>
        </z-alert>
      }
    </div>
  `,
})
export class GitStatusBarComponent {
  readonly workspaceName = input<string>('');
  readonly status = input<WorkingTreeStatus | null>(null);
  readonly loadingStatus = input<boolean>(false);
  readonly statusError = input<string>('');
  readonly detected = input<DetectedForgeRepo | null>(null);
  readonly syncStatus = input<GitSyncStatus | null>(null);
  readonly lastSyncResult = input<GitSyncResult | null>(null);

  readonly retryStatus = output<void>();
  readonly dismissSyncResult = output<void>();

  readonly shortShaFn = shortSha;

  readonly tokenAuthLabel = computed<string>(() => {
    const ss = this.syncStatus();
    if (ss?.authMode === 'pat-https') return 'Token-Auth aktiv';
    if (ss?.authMode === 'pat-https-fallback') return 'Token-HTTPS bereit';
    if (ss?.hasToken || this.detected()?.hasAuth) return 'Token-Auth aktiv';
    if (ss?.authMode === 'ssh') return 'SSH-Auth';
    return 'Kein Token';
  });

  readonly tokenAuthBadgeStatus = computed<ZBadgeStatus>(() => {
    const ss = this.syncStatus();
    if (ss?.authMode === 'pat-https' || ss?.hasToken || this.detected()?.hasAuth) return 'success';
    if (ss?.authMode === 'pat-https-fallback' || ss?.authMode === 'ssh') return 'info';
    return 'warning';
  });

  providerLabel(provider: ForgeProvider): string {
    return provider === 'gitlab' ? 'GitLab' : 'GitHub';
  }

  providerBadgeStatus(provider: ForgeProvider): ZBadgeStatus {
    return provider === 'gitlab' ? 'warning' : 'info';
  }

  syncResultTitle(res: GitSyncResult): string {
    const opName =
      res.operation === 'fetch'
        ? 'Fetch'
        : res.operation === 'pull'
          ? 'Pull'
          : res.operation === 'push'
            ? 'Push'
            : res.operation || 'Git-Sync';
    return res.ok ? `${opName} erfolgreich` : `${opName} fehlgeschlagen`;
  }

  authUsedLabel(authUsed: string): string {
    switch (authUsed) {
      case 'pat-https':
        return 'PAT (HTTPS)';
      case 'pat-https-override':
        return 'PAT-HTTPS Override';
      case 'ssh':
        return 'SSH';
      case 'anonymous':
        return 'Anonym';
      default:
        return authUsed;
    }
  }
}
