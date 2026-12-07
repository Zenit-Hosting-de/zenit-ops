import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  OnInit,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSkeleton,
  ZSpecItem,
  ZSpecList,
  ZTheme,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  DaemonStatus,
  DoctorCheck,
  DoctorCheckStatus,
  DoctorReport,
  MCPInfo,
  ModelOption,
  ProviderStatus,
  UpdateApplyResult,
} from '../../core/models';

interface ExtendedDaemonStatus extends DaemonStatus {
  backgroundRunning?: boolean;
  mode?: string;
  startedAt?: string;
}

interface DaemonLogsResponse {
  logs: string;
  lines: string[];
  tail: number;
  logPath: string;
}

interface MCPClientOption {
  id: string;
  label: string;
  aliases: readonly string[];
}

interface AccentOption {
  readonly id: string;
  readonly label: string;
}

interface CliSnippet {
  readonly id: string;
  readonly label: string;
  readonly description: string;
  readonly command: string;
}

interface DoctorCategoryGroup {
  readonly key: string;
  readonly label: string;
  readonly checks: readonly DoctorCheck[];
  readonly passCount: number;
  readonly warnCount: number;
  readonly failCount: number;
}

const MCP_CLIENTS: readonly MCPClientOption[] = [
  { id: 'antigravity', label: 'Antigravity', aliases: ['antigravity', 'agy'] },
  { id: 'claude-code', label: 'Claude Code', aliases: ['claude-code', 'claude', 'claude_code'] },
  { id: 'codex', label: 'Codex', aliases: ['codex', 'openai-codex'] },
  { id: 'gemini-cli', label: 'Gemini CLI', aliases: ['gemini-cli', 'gemini', 'gemini_cli'] },
  { id: 'cursor', label: 'Cursor', aliases: ['cursor'] },
];

const DOCTOR_CATEGORIES: readonly { readonly key: string; readonly label: string }[] = [
  { key: 'toolchain', label: 'Toolchain' },
  { key: 'ai-cli', label: 'AI-CLIs' },
  { key: 'forge', label: 'Git & Forge' },
  { key: 'daemon', label: 'Daemon' },
  { key: 'workspaces', label: 'Workspaces' },
];

const SCHEME_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'dark', label: 'Dunkel' },
  { value: 'light', label: 'Hell' },
  { value: 'contrast', label: 'Hoher Kontrast' },
  { value: 'system', label: 'System' },
];

const ACCENT_OPTIONS: readonly AccentOption[] = [
  { id: 'rot', label: 'Rot' },
  { id: 'blau', label: 'Blau' },
  { id: 'gruen', label: 'Grün' },
  { id: 'violett', label: 'Violett' },
  { id: 'indigo', label: 'Indigo' },
  { id: 'orange', label: 'Orange' },
  { id: 'rose', label: 'Rosé' },
  { id: 'schwarz', label: 'Schwarz' },
];

const CLI_QUICK_SNIPPETS: readonly CliSnippet[] = [
  {
    id: 'status',
    label: 'System- & Daemon-Status',
    description: 'Zeigt laufenden Daemon, Workspaces, aktive Pipelines und Budgets im Terminal.',
    command: 'zenit-ops status',
  },
  {
    id: 'quickstart',
    label: 'Projekt sofort registrieren',
    description: 'Registriert das aktuelle Verzeichnis als Workspace inkl. .agent/ Harness.',
    command: 'zenit-ops quickstart',
  },
  {
    id: 'doctor-json',
    label: 'System-Doctor (JSON)',
    description: 'Maschinenlesbarer Diagnosebericht für Skripte, CI-Prüfungen und Support.',
    command: 'zenit-ops doctor --json',
  },
  {
    id: 'completion-bash',
    label: 'Bash Shell-Completion',
    description: 'Aktiviert Tab-Vervollständigung für alle Subcommands in Bash (~/.bashrc).',
    command: 'eval "$(zenit-ops completion bash)"',
  },
  {
    id: 'completion-zsh',
    label: 'Zsh Shell-Completion',
    description: 'Aktiviert Tab-Vervollständigung für alle Subcommands in Zsh (~/.zshrc).',
    command: 'eval "$(zenit-ops completion zsh)"',
  },
  {
    id: 'completion-fish',
    label: 'Fish Shell-Completion',
    description: 'Aktiviert Tab-Vervollständigung für alle Subcommands in Fish (~/.config/fish/config.fish).',
    command: 'zenit-ops completion fish | source',
  },
];

const ENV_KEY_RE = /^[A-Za-z_][A-Za-z0-9_]*$/;

@Component({
  selector: 'app-providers',
  imports: [
    FormsModule,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZDisclosure,
    ZField,
    ZInput,
    ZSegment,
    ZSkeleton,
    ZSpecList,
    ZAlert,
    ZAlertAction,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .ops-env-row {
      display: grid;
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
      gap: var(--space-2);
      align-items: center;
    }

    .ops-daemon-logs {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
    }

    .ops-daemon-logs__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ops-daemon-log-pre {
      max-height: 360px;
      overflow: auto;
      margin: 0;
    }

    .ops-agy-routing-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 820px) {
      .ops-agy-routing-grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .ops-agy-tier-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
    }

    .ops-mcp-tools-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
    }

    .ops-mcp-tool-card {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      align-content: start;
      min-width: 0;
    }

    .ops-mcp-tool-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ops-mcp-tool-name {
      color: var(--text);
      font-weight: 600;
      word-break: break-all;
    }

    .ops-mcp-snippet-box {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .ops-mcp-snippet-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ops-provider-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 960px) {
      .ops-provider-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .ops-provider-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
    }

    .ops-provider-card--active {
      border-color: var(--info);
    }

    .ops-provider-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ops-provider-models {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .ops-model-row {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .ops-model-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ops-text-reset {
      margin: 0;
    }

    .ops-doctor-groups {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 960px) {
      .ops-doctor-groups {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .ops-doctor-group {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }

    .ops-doctor-group__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ops-doctor-checks {
      display: grid;
      gap: var(--space-2);
    }

    .ops-doctor-check {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .ops-doctor-check__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ops-doctor-check__name {
      color: var(--text);
      font-weight: 600;
    }

    .ops-doctor-hint {
      display: flex;
      align-items: flex-start;
      gap: var(--space-2);
      margin-top: var(--space-1);
      padding: var(--space-2);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      overflow-wrap: anywhere;
    }

    .ops-doctor-hint--warn {
      background: var(--warning-subtle);
      border-color: var(--warning);
    }

    .ops-doctor-hint--warn z-icon {
      color: var(--warning);
    }

    .ops-doctor-hint--fail {
      background: var(--danger-subtle);
      border-color: var(--danger);
    }

    .ops-doctor-hint--fail z-icon {
      color: var(--danger);
    }

    .ops-skeleton-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 960px) {
      .ops-skeleton-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .ops-skeleton-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .ops-theme-grid {
      display: grid;
      gap: var(--space-4);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 960px) {
      .ops-theme-grid {
        grid-template-columns: minmax(0, 1fr) minmax(0, 1.3fr);
        align-items: start;
      }
    }

    .ops-theme-section {
      display: grid;
      gap: var(--space-2);
      align-content: start;
    }

    .ops-accent-swatch {
      display: inline-block;
      width: 12px;
      height: 12px;
      border-radius: var(--radius-full);
      background: var(--accent);
      border: 1px solid var(--border-control);
      flex-shrink: 0;
    }

    .ops-cli-list {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
    }

    .ops-cli-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .ops-cli-row__body {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
      flex: 1 1 260px;
    }

    .ops-cli-cmd {
      color: var(--text);
      overflow-wrap: anywhere;
    }
  `,
  template: `
    <z-page-header
      title="Provider, System-Doctor &amp; Setup"
      sub="System-Diagnose, Design- &amp; Theme-Studio, Hintergrund-Daemon, Self-Updates, LAN-Pairing und lokale AI-CLIs"
    >
      <button zBtn="primary" size="sm" [loading]="scanning()" (click)="rescan()">
        <z-icon name="refresh" size="sm" />
        PATH neu scannen
      </button>
    </z-page-header>

    <!-- Interactive System Doctor Diagnostics Panel -->
    <z-panel title="System-Doctor &amp; Diagnose" [busy]="loadingDoctor()">
      <div class="z-cluster" zPanelActions>
        @if (doctorReport(); as rep) {
          <z-badge status="success" [dot]="true">{{ rep.summary.pass }} OK</z-badge>
          <z-badge
            [status]="rep.summary.warn > 0 ? 'warning' : 'neutral'"
            [dot]="rep.summary.warn > 0"
          >
            {{ rep.summary.warn }} Hinweise
          </z-badge>
          <z-badge
            [status]="rep.summary.fail > 0 ? 'danger' : 'neutral'"
            [dot]="rep.summary.fail > 0"
          >
            {{ rep.summary.fail }} Fehler
          </z-badge>
        }
        <button
          zBtn="secondary"
          size="sm"
          type="button"
          [loading]="loadingDoctor()"
          (click)="runSystemDoctor(true)"
        >
          <z-icon name="refresh" size="sm" />
          Erneut prüfen
        </button>
      </div>

      <div class="z-stack">
        @if (loadingDoctor() && !doctorReport()) {
          <div class="ops-skeleton-grid" role="status" aria-label="System-Doctor wird ausgeführt">
            <div class="ops-skeleton-card">
              <z-skeleton width="38%" />
              <z-skeleton width="92%" />
              <z-skeleton width="76%" />
            </div>
            <div class="ops-skeleton-card">
              <z-skeleton width="42%" />
              <z-skeleton width="88%" />
              <z-skeleton width="68%" />
            </div>
            <div class="ops-skeleton-card">
              <z-skeleton width="34%" />
              <z-skeleton width="84%" />
              <z-skeleton width="72%" />
            </div>
            <div class="ops-skeleton-card">
              <z-skeleton width="46%" />
              <z-skeleton width="90%" />
              <z-skeleton width="64%" />
            </div>
          </div>
        } @else if (doctorError(); as docErr) {
          <z-alert status="danger" title="System-Doctor konnte nicht geladen werden">
            {{ docErr }}
          </z-alert>
        } @else if (doctorReport(); as rep) {
          <div class="z-cluster">
            <z-badge [status]="rep.ok ? 'success' : 'danger'" [dot]="true">
              {{ rep.ok ? 'System betriebsbereit' : 'Handlungsbedarf erkannt' }}
            </z-badge>
            <span class="caption z-muted">
              {{ rep.checks.length }} Prüfungen abgeschlossen
              @if (rep.checkedAt) {
                · Stand {{ formatDoctorTimestamp(rep.checkedAt) }}
              }
            </span>
          </div>

          <div class="ops-doctor-groups">
            @for (group of doctorGroups(); track group.key) {
              <section class="ops-doctor-group" [attr.aria-label]="group.label">
                <div class="ops-doctor-group__head">
                  <span class="title-sm">{{ group.label }}</span>
                  <div class="z-cluster">
                    @if (group.failCount > 0) {
                      <z-badge status="danger" [dot]="true">{{ group.failCount }} Fehler</z-badge>
                    }
                    @if (group.warnCount > 0) {
                      <z-badge status="warning" [dot]="true">{{ group.warnCount }} Hinweise</z-badge>
                    }
                    <z-badge status="success">{{ group.passCount }}/{{ group.checks.length }} OK</z-badge>
                  </div>
                </div>

                <div class="ops-doctor-checks">
                  @for (chk of group.checks; track chk.id) {
                    <article class="ops-doctor-check">
                      <div class="ops-doctor-check__head">
                        <div class="z-cluster">
                          <span class="body-sm ops-doctor-check__name">{{ chk.name }}</span>
                          @if (chk.version) {
                            <span class="caption z-mono z-subtle">{{ chk.version }}</span>
                          }
                        </div>
                        <z-badge [status]="doctorStatusBadge(chk.status)" [dot]="true">
                          {{ doctorStatusLabel(chk.status) }}
                        </z-badge>
                      </div>

                      @if (chk.detail) {
                        <p class="caption z-muted ops-text-reset">{{ chk.detail }}</p>
                      }

                      @if ((chk.status === 'warn' || chk.status === 'fail') && chk.fixHint) {
                        <div
                          class="ops-doctor-hint caption"
                          [class.ops-doctor-hint--fail]="chk.status === 'fail'"
                          [class.ops-doctor-hint--warn]="chk.status !== 'fail'"
                        >
                          <z-icon
                            [name]="chk.status === 'fail' ? 'error_outline' : 'lightbulb'"
                            size="sm"
                          />
                          <span>{{ chk.fixHint }}</span>
                        </div>
                      }
                    </article>
                  }
                </div>
              </section>
            }
          </div>
        } @else {
          <p class="body-sm z-muted ops-text-reset">
            Noch kein Diagnosebericht geladen. Klicke oben auf „Erneut prüfen“, um Toolchain, AI-CLIs, Forge, Daemon und Workspaces zu prüfen.
          </p>
        }

        <z-disclosure
          title="CLI-Kurzreferenz &amp; Shell-Autovervollständigung"
          summary="status · quickstart · doctor --json · completion (bash / zsh / fish)"
        >
          <div class="ops-cli-list">
            @for (item of cliSnippets; track item.id) {
              <div class="ops-cli-row">
                <div class="ops-cli-row__body">
                  <div class="z-cluster">
                    <span class="body-sm ops-doctor-check__name">{{ item.label }}</span>
                    <span class="caption z-muted">{{ item.description }}</span>
                  </div>
                  <code class="mono-sm ops-cli-cmd">{{ item.command }}</code>
                </div>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="copyCliSnippet(item)"
                >
                  <z-icon
                    [name]="copiedCliId() === item.id ? 'check_circle' : 'content_copy'"
                    size="sm"
                  />
                  {{ copiedCliId() === item.id ? 'Kopiert' : 'Kopieren' }}
                </button>
              </div>
            }
          </div>
        </z-disclosure>
      </div>
    </z-panel>

    <!-- Built-in Design & Theme Studio Panel (ZTheme) -->
    <z-panel title="Design &amp; Theme Studio">
      <div class="z-cluster" zPanelActions>
        <z-badge status="info">{{ themeStatusSummary() }}</z-badge>
        <button
          zBtn="ghost"
          size="sm"
          type="button"
          [disabled]="isDefaultTheme()"
          (click)="resetTheme()"
        >
          Standard
        </button>
      </div>

      <div class="ops-theme-grid">
        <div class="ops-theme-section">
          <span class="title-sm">Farbschema</span>
          <z-segment
            [options]="schemeOptions"
            [value]="theme.scheme()"
            (valueChange)="selectScheme($event)"
            ariaLabel="Farbschema auswählen"
          />
          <p class="caption z-muted ops-text-reset">
            @if (theme.scheme() === 'system') {
              Folgt der Betriebssystem-Einstellung — aktuell aktiv:
              <strong>{{ schemeLabel(theme.resolvedScheme()) }}</strong>.
            } @else {
              Änderungen werden sofort übernommen und lokal im Browser gespeichert.
            }
          </p>
        </div>

        <div class="ops-theme-section">
          <span class="title-sm">Akzentfarbe</span>
          <div class="z-cluster" role="group" aria-label="Akzentfarbe auswählen">
            @for (acc of accentOptions; track acc.id) {
              <button
                [zBtn]="theme.accent() === acc.id ? 'primary' : 'secondary'"
                size="sm"
                type="button"
                [attr.aria-pressed]="theme.accent() === acc.id"
                (click)="selectAccent(acc.id)"
              >
                @if (theme.accent() === acc.id) {
                  <z-icon name="check" size="sm" />
                } @else {
                  <span
                    class="ops-accent-swatch"
                    [attr.data-theme]="theme.resolvedScheme()"
                    [attr.data-accent]="acc.id === 'rot' ? null : acc.id"
                    aria-hidden="true"
                  ></span>
                }
                <span>{{ acc.label }}</span>
              </button>
            }
          </div>
          <p class="caption z-muted ops-text-reset">
            Steuert primäre Aktionen, aktive Navigation und Fokus-Akzente mit WCAG-geprüftem Kontrast.
          </p>
        </div>
      </div>
    </z-panel>

    <!-- Dedicated Antigravity Orchestrator Control Panel -->
    <z-panel title="Antigravity Orchestrator (Gemini 4 Neon + Hydrogen)">
      <div class="z-cluster" zPanelActions>
        <button zBtn="secondary" size="sm" [loading]="scanning()" (click)="rescan()">
          <z-icon name="refresh" size="sm" />
          Modelle neu scannen
        </button>
        @if (antigravityProvider(); as agy) {
          @if (state.activeProvider() === 'antigravity') {
            <z-badge status="success" [dot]="true">Standard-Provider aktiv</z-badge>
          } @else if (agy.found) {
            <button zBtn="primary" size="sm" [loading]="switchingDefault()" (click)="setAntigravityDefault()">
              <z-icon name="bolt" size="sm" />
              Antigravity als Standard setzen
            </button>
          } @else {
            <z-badge status="neutral" [dot]="true">agy nicht installiert</z-badge>
          }
        }
      </div>

      <div class="z-stack">
        @if (antigravityProvider(); as agy) {
          <div class="z-cluster">
            <z-badge [status]="agy.found ? 'success' : 'neutral'" [dot]="true">
              {{ agy.found ? 'CLI bereit (agy)' : 'CLI nicht im PATH gefunden' }}
            </z-badge>
            @if (agy.version) {
              <z-badge status="neutral">{{ agy.version }}</z-badge>
            }
            @if (agy.models && agy.models.length > 0) {
              <z-badge status="info">{{ agy.models.length }} Modelle verfügbar</z-badge>
            }
            @if (antigravityLiveModelCount() > 0) {
              <z-badge status="success" [dot]="true">{{ antigravityLiveModelCount() }} via agy models Live erkannt</z-badge>
            }
          </div>
        }

        <p class="body-sm z-muted ops-text-reset">
          Zenit Ops steuert lokale Antigravity-Sessions non-interaktiv über
          <span class="z-mono">agy -p</span> und liest verfügbare Modell-Slugs automatisch per Live-Discovery
          (<span class="z-mono">agy models</span>) aus. Im Multi-Agent-Workflow greift das automatische
          <strong>Neon + Hydrogen Rollen-Routing</strong>:
        </p>

        <div class="ops-agy-routing-grid">
          <div class="ops-agy-tier-box">
            <div class="z-cluster">
              <z-badge status="info">Planner</z-badge>
              <span class="title-sm">Gemini 4 Neon</span>
            </div>
            <div class="caption z-mono z-subtle">gemini-4-neon</div>
            <p class="caption z-muted ops-text-reset">
              Für Architektur, Backend-APIs, <span class="z-mono">CONTRACTS.md</span> und
              <span class="z-mono">zenit-ui</span> Design-System-Komponenten.
            </p>
          </div>

          <div class="ops-agy-tier-box">
            <div class="z-cluster">
              <z-badge status="success">Fast · 4x Quota</z-badge>
              <span class="title-sm">Gemini 4 Hydrogen</span>
            </div>
            <div class="caption z-mono z-subtle">gemini-4-hydrogen</div>
            <p class="caption z-muted ops-text-reset">
              ~4× günstiger im Quota — ideal für parallele Frontend-, Daemon- und Worker-Agenten.
            </p>
          </div>

          <div class="ops-agy-tier-box">
            <div class="z-cluster">
              <z-badge status="warning">Deep · Eskalation</z-badge>
              <span class="title-sm">Auto-Retry-Eskalation</span>
            </div>
            <div class="caption z-mono z-subtle">gemini-4-neon / gemini-4-neon-xhigh</div>
            <p class="caption z-muted ops-text-reset">
              Bei fehlgeschlagenen Hooks oder Retries eskaliert Hydrogen automatisch auf Neon
              (und Neon bei Bedarf auf <span class="z-mono">xhigh</span>).
            </p>
          </div>
        </div>
      </div>
    </z-panel>

    <!-- Native MCP-Server Integration -->
    <z-panel title="Native MCP-Server Integration (zenit-ops mcp)">
      <div class="z-cluster" zPanelActions>
        @if (mcpInfo(); as info) {
          <z-badge status="info">{{ info.tools.length }} MCP-Tools</z-badge>
        }
        <button
          zBtn="ghost"
          size="sm"
          type="button"
          [loading]="loadingMcp()"
          (click)="loadMcpInfo()"
        >
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>
      </div>

      <div class="z-stack">
        <p class="body-sm z-muted ops-text-reset">
          Antigravity, Claude Code, Codex, Gemini CLI und Cursor können den Code Knowledge Graph, den
          Langzeit-Speicher, Handoffs und das Task-Board von Zenit Ops direkt als native MCP-Tools aufrufen.
        </p>

        @if (mcpInfo(); as info) {
          <div class="z-cluster">
            <span class="caption z-mono z-subtle">
              Befehl: {{ info.command }} {{ info.args.join(' ') }}
            </span>
            @if (info.workspacePath) {
              <span class="caption z-mono z-muted">· {{ info.workspacePath }}</span>
            }
          </div>

          @if (info.tools.length > 0) {
            <div class="ops-mcp-tools-grid">
              @for (tool of info.tools; track tool.name) {
                <article class="ops-mcp-tool-card">
                  <div class="ops-mcp-tool-card__head">
                    <code class="mono-sm ops-mcp-tool-name">{{ tool.name }}</code>
                    <z-badge [status]="mcpCategoryStatus(tool.category)">
                      {{ mcpCategoryLabel(tool.category) }}
                    </z-badge>
                  </div>
                  <p class="caption z-muted ops-text-reset">{{ tool.description }}</p>
                </article>
              }
            </div>
          }

          <div class="ops-mcp-snippet-box">
            <div class="ops-mcp-snippet-head">
              <div class="z-cluster" role="tablist" aria-label="MCP-Client auswählen">
                @for (client of mcpClients; track client.id; let idx = $index) {
                  <button
                    [zBtn]="selectedMcpClient() === client.id ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    role="tab"
                    [id]="'mcp-tab-' + client.id"
                    aria-controls="mcp-snippet-panel"
                    [attr.aria-selected]="selectedMcpClient() === client.id"
                    [tabindex]="selectedMcpClient() === client.id ? 0 : -1"
                    (click)="selectMcpClient(client.id)"
                    (keydown)="onMcpTabKeydown($event, idx)"
                  >
                    {{ client.label }}
                  </button>
                }
              </div>

              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [disabled]="!selectedMcpSnippet()"
                (click)="copyMcpSnippet()"
              >
                <z-icon
                  [name]="copiedMcpSnippet() ? 'check_circle' : 'content_copy'"
                  size="sm"
                />
                {{ copiedMcpSnippet() ? 'Kopiert' : 'Konfiguration kopieren' }}
              </button>
            </div>

            <div
              id="mcp-snippet-panel"
              role="tabpanel"
              [attr.aria-labelledby]="'mcp-tab-' + selectedMcpClient()"
            >
              @if (selectedMcpSnippet(); as snippet) {
                <pre class="ops-code-box mono-sm">{{ snippet }}</pre>
              } @else {
                <p class="caption z-muted ops-text-reset">
                  Für diesen Client ist kein Konfigurations-Snippet hinterlegt.
                </p>
              }
            </div>
          </div>
        } @else if (loadingMcp()) {
          <div class="ops-skeleton-grid" role="status" aria-label="MCP-Konfiguration wird geladen">
            <div class="ops-skeleton-card">
              <z-skeleton width="45%" />
              <z-skeleton width="90%" />
              <z-skeleton width="70%" />
            </div>
            <div class="ops-skeleton-card">
              <z-skeleton width="40%" />
              <z-skeleton width="85%" />
              <z-skeleton width="65%" />
            </div>
          </div>
        } @else {
          <p class="body-sm z-muted ops-text-reset">
            MCP-Konfiguration konnte noch nicht geladen werden. Klicke oben auf „Aktualisieren“.
          </p>
        }
      </div>
    </z-panel>

    <!-- Discovered CLI Providers & Models -->
    <z-panel title="Erkannte CLI-Agenten &amp; Modelle">
      <div class="z-cluster" zPanelActions>
        <button zBtn="ghost" size="sm" [loading]="scanning()" (click)="rescan()">
          <z-icon name="refresh" size="sm" />
          Modelle neu scannen
        </button>
      </div>

      <div class="z-stack">
        <div class="ops-provider-grid">
          @for (p of state.providers(); track p.id) {
            <article class="ops-provider-card" [class.ops-provider-card--active]="state.activeProvider() === p.id">
              <div class="ops-provider-card__head">
                <div>
                  <div class="z-cluster">
                    <span class="title-sm">{{ p.name }}</span>
                    @if (p.found) {
                      <z-badge status="success" [dot]="true">Verfügbar</z-badge>
                    } @else {
                      <z-badge status="neutral" [dot]="true">Nicht gefunden</z-badge>
                    }
                    @if (state.activeProvider() === p.id) {
                      <z-badge status="info">Aktiv</z-badge>
                    }
                  </div>
                  <div class="caption z-mono z-subtle">
                    {{ p.binary || '—' }}
                    @if (p.version) {
                      · {{ p.version }}
                    }
                  </div>
                </div>

                @if (state.activeProvider() !== p.id) {
                  <button zBtn="ghost" size="sm" (click)="selectDefaultProvider(p.id)">
                    Auswählen
                  </button>
                }
              </div>

              @if (p.error && !p.found) {
                <p class="caption z-muted ops-text-reset">{{ p.error }}</p>
              }

              @if (p.flags && p.flags.length > 0) {
                <div class="caption z-mono z-subtle">
                  Flags: {{ p.flags.slice(0, 6).join(' ') }}
                </div>
              }

              @if (p.models && p.models.length > 0) {
                <div class="ops-provider-models">
                  <div class="caption z-muted">Verfügbare Modelle ({{ p.models.length }})</div>
                  @for (m of p.models; track m.id) {
                    <div class="ops-model-row">
                      <div class="ops-model-row__head">
                        <div class="z-cluster">
                          <span class="body-sm">{{ m.label }}</span>
                          <span class="caption z-mono z-subtle">{{ m.id }}</span>
                        </div>
                        <div class="z-cluster">
                          @if (m.tier) {
                            <z-badge [status]="modelTierStatus(m.tier)">{{ modelTierLabel(m.tier) }}</z-badge>
                          }
                          @if (isModelDiscovered(m)) {
                            <z-badge status="success" [dot]="true">Live</z-badge>
                          }
                        </div>
                      </div>
                      @if (m.description) {
                        <p class="caption z-muted ops-text-reset">{{ m.description }}</p>
                      }
                    </div>
                  }
                </div>
              }
            </article>
          }
        </div>

        <p class="caption z-muted ops-text-reset">
          Schnell-Installation fehlender CLIs:
          <strong>Antigravity:</strong> <span class="z-mono">agy</span> ·
          <strong>Claude Code:</strong> <span class="z-mono">npm i -g &#64;anthropic-ai/claude-code</span> ·
          <strong>Codex CLI:</strong> <span class="z-mono">npm i -g &#64;openai/codex</span> ·
          <strong>Gemini CLI:</strong> <span class="z-mono">npm i -g &#64;google/gemini-cli</span>
        </p>
      </div>
    </z-panel>

    <!-- Background Daemon & Autostart -->
    <z-panel title="Hintergrund-Daemon &amp; Autostart">
      <div class="z-cluster" zPanelActions>
        <button zBtn="ghost" size="sm" type="button" (click)="loadDaemon()">Status prüfen</button>
        @if (daemonStatus()?.autostartEnabled) {
          <button zBtn="danger" size="sm" type="button" [loading]="togglingAutostart()" (click)="toggleAutostart(false)">
            Autostart deaktivieren
          </button>
        } @else {
          <button zBtn="primary" size="sm" type="button" [loading]="togglingAutostart()" (click)="toggleAutostart(true)">
            <z-icon name="power_settings_new" size="sm" />
            Autostart aktivieren
          </button>
        }
      </div>

      <div class="z-stack">
        @if (daemonStatus(); as d) {
          <div class="z-cluster">
            <z-badge [status]="daemonStatusBadgeStatus(d)" [dot]="true">
              {{ daemonStatusBadgeText(d) }}
            </z-badge>
            <z-badge [status]="isBackgroundDaemonRunning(d) ? 'success' : 'neutral'">
              Modus: {{ daemonModeLabel(d) }}
            </z-badge>
            <z-badge [status]="d.autostartEnabled ? 'success' : 'neutral'" [dot]="true">
              Autostart: {{ d.autostartEnabled ? 'Aktiv' : 'Aus' }}
            </z-badge>
            <span class="caption z-muted">{{ d.autostartMethod }}</span>
          </div>

          <z-spec-list [items]="daemonSpecs(d)" />

          <p class="caption z-muted ops-text-reset">
            CLI-Steuerung im Hintergrund:
            <span class="z-mono">zenit-ops --daemon</span> ·
            <span class="z-mono">zenit-ops --stop-daemon</span> ·
            <span class="z-mono">zenit-ops --install-autostart</span>
          </p>
        }

        <z-disclosure
          title="Daemon-Log-Viewer (letzte 200 Zeilen)"
          [summary]="daemonLogsSummary()"
          [open]="daemonLogsOpen()"
          (openChange)="onDaemonLogsToggle($event)"
        >
          <div class="ops-daemon-logs">
            <div class="ops-daemon-logs__head">
              <div class="z-cluster">
                @if (daemonLogsPath() || daemonStatus()?.logPath; as logPath) {
                  <span class="caption z-mono z-muted">{{ logPath }}</span>
                }
                @if (daemonLogsLoaded()) {
                  <z-badge status="neutral">{{ daemonLogsLineCount() }} Zeilen</z-badge>
                }
              </div>

              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingDaemonLogs()"
                (click)="loadDaemonLogs()"
              >
                <z-icon name="refresh" size="sm" />
                Logs aktualisieren
              </button>
            </div>

            @if (daemonLogsError(); as logErr) {
              <z-alert status="danger" title="Daemon-Logs konnten nicht geladen werden">
                {{ logErr }}
              </z-alert>
            } @else if (loadingDaemonLogs() && !daemonLogsLoaded()) {
              <div class="z-stack" role="status" aria-label="Daemon-Logs werden geladen">
                <z-skeleton width="75%" />
                <z-skeleton width="92%" />
                <z-skeleton width="64%" />
              </div>
            } @else if (!daemonLogs()) {
              <p class="caption z-muted ops-text-reset">
                Keine Daemon-Log-Einträge vorhanden. Starte den Hintergrund-Daemon per
                <span class="z-mono">zenit-ops --daemon</span>, um Logs zu erfassen.
              </p>
            } @else {
              <pre class="ops-code-box ops-daemon-log-pre mono-sm">{{ daemonLogs() }}</pre>
            }
          </div>
        </z-disclosure>
      </div>
    </z-panel>

    <!-- Updates & Releases -->
    <z-panel title="Updates &amp; Versionen (GitHub Releases)">
      <div class="z-cluster" zPanelActions>
        <button zBtn="secondary" size="sm" type="button" [loading]="checkingUpdate()" (click)="checkUpdates()">
          <z-icon name="sync" size="sm" />
          Auf Updates prüfen
        </button>
        @if (!updateApplied() && state.updateStatus()?.updateAvailable) {
          <button zBtn="primary" size="sm" type="button" [loading]="applyingUpdate()" (click)="installUpdate()">
            <z-icon name="system_update_alt" size="sm" />
            Update v{{ state.updateStatus()!.latestVersion }} jetzt installieren
          </button>
        }
      </div>

      <div class="z-stack">
        @if (updateApplied()) {
          <z-alert status="success" title="Update installiert — Neustart von Zenit Ops erforderlich">
            @if (updateApplyResult(); as res) {
              Version <strong class="z-mono">v{{ res.installedVersion }}</strong> wurde erfolgreich installiert.
              {{ res.message }}
              @if (res.sha256) {
                (SHA256: <span class="z-mono">{{ res.sha256.slice(0, 16) }}…</span>)
              }
            } @else {
              Das Update wurde erfolgreich installiert. Bitte starte Zenit Ops neu, damit die neue Version aktiv wird.
            }
          </z-alert>
        }

        @if (state.updateStatus(); as st) {
          <div class="z-cluster">
            <span class="body-sm">Installiert: <strong class="z-mono">v{{ st.currentVersion }}</strong></span>
            @if (st.latestVersion) {
              <span class="body-sm z-muted">Neueste Version: <strong class="z-mono">v{{ st.latestVersion }}</strong></span>
            }
            @if (updateApplied()) {
              <z-badge status="success" [dot]="true">Update installiert — Neustart erforderlich</z-badge>
            } @else if (st.updateAvailable) {
              <z-badge status="warning" [dot]="true">Update verfügbar</z-badge>
            } @else if (!st.error) {
              <z-badge status="success" [dot]="true">Aktuell</z-badge>
            }
            @if (st.releaseUrl) {
              <a [href]="st.releaseUrl" target="_blank" rel="noopener noreferrer" class="body-sm">GitHub Release öffnen</a>
            }
          </div>
          @if (st.error) {
            <p class="caption z-muted ops-text-reset">{{ st.error }}</p>
          }
          @if (st.releaseNotes) {
            <pre class="ops-pipe-log mono-sm">{{ st.releaseNotes }}</pre>
          }
        } @else {
          <p class="body-sm z-muted ops-text-reset">
            Klicke auf „Auf Updates prüfen“, um GitHub Releases nach einer neueren Version zu durchsuchen. Per CLI ist dies jederzeit auch mit <span class="z-mono">zenit-ops --update</span> möglich.
          </p>
        }
      </div>
    </z-panel>

    <div class="ops-grid-equal">
      <z-panel title="Custom CLI-Provider konfigurieren">
        <form class="z-stack" (ngSubmit)="saveCustom()" (input)="customEdited = true">
          <z-field label="Anzeigename" for="cp-label">
            <input zInput id="cp-label" name="label" [(ngModel)]="customLabel" placeholder="Mein Lokaler Agent" />
          </z-field>
          <z-field label="CLI-Befehl (Binary)" for="cp-cmd">
            <input zInput id="cp-cmd" name="command" [mono]="true" [(ngModel)]="customCommand" placeholder="z. B. aider oder my-agent" />
          </z-field>
          <z-field label="Non-Interactive Flags (Leerzeichen-getrennt)" for="cp-flags">
            <input zInput id="cp-flags" name="flags" [mono]="true" [(ngModel)]="customFlags" placeholder="--yes --no-stream" />
          </z-field>
          <z-field [label]="promptArgsLabel" for="cp-args">
            <input zInput id="cp-args" name="args" [mono]="true" [(ngModel)]="customArgs" [placeholder]="promptPlaceholder" />
          </z-field>
          <z-field label="Umgebungsvariablen" hint="Gespeicherte Werte bleiben verborgen; leer lassen = unverändert.">
            <div class="z-stack">
              @for (row of customEnv; track row; let i = $index) {
                <div class="ops-env-row">
                  <input
                    zInput
                    [mono]="true"
                    [name]="'env-key-' + i"
                    [(ngModel)]="row.key"
                    [readonly]="row.stored"
                    [invalid]="!envKeyValid(row.key)"
                    placeholder="API_KEY"
                    aria-label="Variablenname"
                  />
                  <input
                    zInput
                    [mono]="true"
                    type="password"
                    autocomplete="off"
                    [name]="'env-val-' + i"
                    [(ngModel)]="row.value"
                    [placeholder]="row.stored ? '•••••• (gespeichert)' : 'Wert'"
                    aria-label="Wert"
                  />
                  <button zBtn="ghost" size="sm" type="button" (click)="removeEnvRow(i)">Entfernen</button>
                </div>
              }
              <div>
                <button zBtn="secondary" size="sm" type="button" (click)="customEnv.push({ key: '', value: '', stored: false }); customEdited = true">
                  Variable hinzufügen
                </button>
              </div>
            </div>
          </z-field>
          <div>
            <button zBtn="primary" type="submit" [loading]="savingCustom()">Custom-Provider speichern</button>
          </div>
        </form>
      </z-panel>

      <z-panel title="Netzwerk, LAN-Zugriff &amp; Persistenz">
        <button zBtn="ghost" size="sm" zPanelActions (click)="state.refreshSystemInfo()">Aktualisieren</button>
        <div class="z-stack">
          @if (state.systemInfo()?.lanAccessToken; as lanCode) {
            <z-alert status="info" title="Lokal ohne Code — LAN-Code für Handy &amp; Tablet">
              Lokal (<span class="z-mono">127.0.0.1</span>) brauchst du keinen Code. Über das LAN (<span class="z-mono">{{ state.systemInfo()!.lanUrl }}</span>) lautet dein Zugangscode:
              <strong class="z-mono">{{ lanCode }}</strong>
              <button zBtn="secondary" size="sm" zAlertAction (click)="copyLanCode(lanCode)">Code kopieren</button>
            </z-alert>
          }
          <z-spec-list [items]="systemSpecs()" />
        </div>
      </z-panel>
    </div>
  `,
})
export class ProvidersComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  readonly theme = inject(ZTheme);
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);

  readonly schemeOptions = SCHEME_OPTIONS;
  readonly accentOptions = ACCENT_OPTIONS;
  readonly cliSnippets = CLI_QUICK_SNIPPETS;

  readonly doctorReport = signal<DoctorReport | null>(null);
  readonly loadingDoctor = signal<boolean>(false);
  readonly doctorError = signal<string>('');
  readonly copiedCliId = signal<string | null>(null);

  readonly mcpClients = MCP_CLIENTS;
  readonly mcpInfo = signal<MCPInfo | null>(null);
  readonly loadingMcp = signal<boolean>(false);
  readonly selectedMcpClient = signal<string>('antigravity');
  readonly copiedMcpSnippet = signal<boolean>(false);

  readonly scanning = signal(false);
  readonly switchingDefault = signal(false);
  readonly savingCustom = signal(false);
  readonly checkingUpdate = signal(false);
  readonly applyingUpdate = signal(false);
  readonly togglingAutostart = signal(false);
  readonly daemonStatus = signal<ExtendedDaemonStatus | null>(null);
  readonly daemonLogsOpen = signal(false);
  readonly daemonLogs = signal('');
  readonly daemonLogsLineCount = signal(0);
  readonly daemonLogsPath = signal('');
  readonly daemonLogsLoaded = signal(false);
  readonly loadingDaemonLogs = signal(false);
  readonly daemonLogsError = signal('');
  readonly updateApplied = signal(false);
  readonly updateApplyResult = signal<UpdateApplyResult | null>(null);
  readonly promptArgsLabel = 'Argumente (nutze {{prompt}} als Platzhalter)';
  readonly promptPlaceholder = '--message {{prompt}}';

  private doctorLoadSeq = 0;
  private mcpLoadSeq = 0;
  private daemonLogsSeq = 0;
  private mcpCopyTimer: ReturnType<typeof setTimeout> | null = null;
  private cliCopyTimer: ReturnType<typeof setTimeout> | null = null;

  readonly doctorGroups = computed<DoctorCategoryGroup[]>(() => {
    const rep = this.doctorReport();
    if (!rep?.checks?.length) return [];

    const byKey = new Map<string, DoctorCheck[]>();
    for (const chk of rep.checks) {
      const key = (chk.category || 'other').toLowerCase().trim();
      const bucket = byKey.get(key);
      if (bucket) {
        bucket.push(chk);
      } else {
        byKey.set(key, [chk]);
      }
    }

    const groups: DoctorCategoryGroup[] = [];
    const seen = new Set<string>();

    const pushGroup = (key: string, label: string, checks: DoctorCheck[]): void => {
      if (checks.length === 0) return;
      let passCount = 0;
      let warnCount = 0;
      let failCount = 0;
      for (const c of checks) {
        if (c.status === 'pass') passCount++;
        else if (c.status === 'fail') failCount++;
        else warnCount++;
      }
      groups.push({ key, label, checks, passCount, warnCount, failCount });
    };

    for (const def of DOCTOR_CATEGORIES) {
      const checks = byKey.get(def.key);
      if (checks && checks.length > 0) {
        seen.add(def.key);
        pushGroup(def.key, def.label, checks);
      }
    }

    for (const [key, checks] of byKey.entries()) {
      if (!seen.has(key)) {
        const label = key.charAt(0).toUpperCase() + key.slice(1);
        pushGroup(key, label, checks);
      }
    }

    return groups;
  });

  readonly isDefaultTheme = computed<boolean>(
    () => this.theme.scheme() === 'dark' && this.theme.accent() === 'rot',
  );

  readonly themeStatusSummary = computed<string>(() => {
    const scheme = this.theme.scheme();
    const resolved = this.theme.resolvedScheme();
    const schemePart =
      scheme === 'system'
        ? `System (${this.schemeLabel(resolved)})`
        : this.schemeLabel(scheme);
    const accentPart = this.accentLabel(this.theme.accent());
    return `${schemePart} · ${accentPart}`;
  });

  readonly daemonLogsSummary = computed<string>(() => {
    if (this.loadingDaemonLogs()) return 'Wird geladen…';
    if (this.daemonLogsError()) return 'Fehler beim Laden';
    if (this.daemonLogsLoaded()) {
      const n = this.daemonLogsLineCount();
      return n === 0 ? 'Keine Einträge' : `${n} Zeilen geladen`;
    }
    return 'Aufklappen zum Laden';
  });

  readonly selectedMcpSnippet = computed<string>(() => {
    const info = this.mcpInfo();
    if (!info?.snippets) return '';
    const selectedId = this.selectedMcpClient();
    const direct = info.snippets[selectedId];
    if (direct) return direct;

    const client = this.mcpClients.find((c) => c.id === selectedId);
    if (client) {
      for (const alias of client.aliases) {
        if (info.snippets[alias]) return info.snippets[alias];
      }
      const lowerAliases = new Set(client.aliases.map((a) => a.toLowerCase()));
      for (const [key, val] of Object.entries(info.snippets)) {
        if (lowerAliases.has(key.toLowerCase())) return val;
      }
    }
    return '';
  });

  readonly antigravityProvider = computed<ProviderStatus | null>(
    () => this.state.providers().find((p) => p.id === 'antigravity') ?? null,
  );

  readonly antigravityLiveModelCount = computed<number>(() => {
    const agy = this.antigravityProvider();
    if (!agy?.models) return 0;
    return agy.models.filter((m) => this.isModelDiscovered(m)).length;
  });

  customLabel = 'Custom CLI';
  customCommand = '';
  customFlags = '';
  customArgs = '{{prompt}}';
  customEdited = false;
  /** stored rows carry no value: '' means "keep the server-side secret". */
  customEnv: { key: string; value: string; stored: boolean }[] = [];

  private readonly destroyRef = inject(DestroyRef);
  private lastWorkspaceId: string | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      if (this.mcpCopyTimer) {
        clearTimeout(this.mcpCopyTimer);
        this.mcpCopyTimer = null;
      }
      if (this.cliCopyTimer) {
        clearTimeout(this.cliCopyTimer);
        this.cliCopyTimer = null;
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        void this.loadMcpInfo(wsId);
      });
    });

    // systemInfo may arrive after init; fill the form then, but never over the user's edits.
    effect(() => {
      const cp = this.state.systemInfo()?.customProvider;
      if (!cp || this.customEdited) return;
      this.customLabel = cp.label || 'Custom CLI';
      this.customCommand = cp.command || '';
      this.customFlags = (cp.nonInteractiveFlags ?? []).join(' ');
      this.customArgs = (cp.args ?? []).join(' ');
      this.customEnv = Object.keys(cp.env ?? {})
        .sort()
        .map((key) => ({ key, value: '', stored: true }));
    });
  }

  async ngOnInit(): Promise<void> {
    await Promise.all([
      this.runSystemDoctor(false),
      this.state.refreshProviders(),
      this.loadDaemon(),
      this.loadMcpInfo(this.state.selectedWorkspaceId()),
    ]);
  }

  async runSystemDoctor(notify = false): Promise<void> {
    const seq = ++this.doctorLoadSeq;
    this.loadingDoctor.set(true);
    this.doctorError.set('');
    try {
      const report = await this.api.getSystemDoctor();
      if (seq !== this.doctorLoadSeq) return;
      this.doctorReport.set(report);
      if (notify) {
        const s = report.summary;
        const msg = `System-Doctor: ${s.pass} OK, ${s.warn} Hinweise, ${s.fail} Fehler.`;
        if (s.fail > 0) {
          this.toast.show(msg, { status: 'warning' });
        } else {
          this.toast.success(msg);
        }
      }
    } catch (err: unknown) {
      if (seq !== this.doctorLoadSeq) return;
      const msg =
        (err as { error?: { error?: string } })?.error?.error ??
        'System-Doctor konnte nicht ausgeführt werden.';
      this.doctorError.set(msg);
      if (notify) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.doctorLoadSeq) {
        this.loadingDoctor.set(false);
      }
    }
  }

  doctorStatusBadge(status: DoctorCheckStatus): ZBadgeStatus {
    switch (status) {
      case 'pass':
        return 'success';
      case 'fail':
        return 'danger';
      case 'warn':
      default:
        return 'warning';
    }
  }

  doctorStatusLabel(status: DoctorCheckStatus): string {
    switch (status) {
      case 'pass':
        return 'OK';
      case 'fail':
        return 'Fehler';
      case 'warn':
      default:
        return 'Hinweis';
    }
  }

  formatDoctorTimestamp(raw: string): string {
    const dt = new Date(raw);
    if (Number.isNaN(dt.getTime())) return raw;
    return dt.toLocaleTimeString('de-DE', {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  }

  selectScheme(scheme: string): void {
    this.theme.setScheme(scheme);
  }

  selectAccent(accentId: string): void {
    this.theme.setAccent(accentId);
  }

  resetTheme(): void {
    this.theme.reset();
    this.toast.show('Design auf Standard (Dunkel · Rot) zurückgesetzt.');
  }

  schemeLabel(scheme: string): string {
    switch (scheme) {
      case 'light':
        return 'Hell';
      case 'contrast':
        return 'Hoher Kontrast';
      case 'system':
        return 'System';
      case 'dark':
      default:
        return 'Dunkel';
    }
  }

  accentLabel(accentId: string): string {
    return this.accentOptions.find((a) => a.id === accentId)?.label ?? accentId;
  }

  async copyCliSnippet(item: CliSnippet): Promise<void> {
    try {
      await navigator.clipboard.writeText(item.command);
      this.copiedCliId.set(item.id);
      if (this.cliCopyTimer) {
        clearTimeout(this.cliCopyTimer);
      }
      this.cliCopyTimer = setTimeout(() => {
        this.copiedCliId.set(null);
      }, 2000);
      this.toast.success(`Befehl „${item.label}“ kopiert.`);
    } catch {
      this.toast.error('Befehl konnte nicht in die Zwischenablage kopiert werden.');
    }
  }

  async loadMcpInfo(workspaceId = this.state.selectedWorkspaceId()): Promise<void> {
    const seq = ++this.mcpLoadSeq;
    this.loadingMcp.set(true);
    try {
      const info = await this.api.getMCPInfo(workspaceId);
      if (seq !== this.mcpLoadSeq) return;
      this.mcpInfo.set(info);
    } catch {
      if (seq !== this.mcpLoadSeq) return;
      this.mcpInfo.set(null);
    } finally {
      if (seq === this.mcpLoadSeq) {
        this.loadingMcp.set(false);
      }
    }
  }

  selectMcpClient(clientId: string): void {
    this.selectedMcpClient.set(clientId);
    this.copiedMcpSnippet.set(false);
  }

  onMcpTabKeydown(event: KeyboardEvent, index: number): void {
    const total = this.mcpClients.length;
    if (total === 0) return;
    let nextIdx = index;
    if (event.key === 'ArrowRight') {
      nextIdx = (index + 1) % total;
    } else if (event.key === 'ArrowLeft') {
      nextIdx = (index - 1 + total) % total;
    } else if (event.key === 'Home') {
      nextIdx = 0;
    } else if (event.key === 'End') {
      nextIdx = total - 1;
    } else {
      return;
    }
    event.preventDefault();
    const nextClient = this.mcpClients[nextIdx];
    this.selectMcpClient(nextClient.id);
    queueMicrotask(() => {
      const el = document.getElementById(`mcp-tab-${nextClient.id}`);
      el?.focus();
    });
  }

  mcpCategoryLabel(category: string): string {
    const lower = (category ?? '').toLowerCase();
    if (lower.includes('graph')) return 'Code-Graph';
    if (lower.includes('speicher') || lower.includes('memory') || lower.includes('ltm')) {
      return 'Langzeit-Speicher';
    }
    if (lower.includes('handoff')) return 'Handoff';
    if (lower.includes('task') || lower.includes('board')) return 'Task-Board';
    return category || 'MCP';
  }

  mcpCategoryStatus(category: string): ZBadgeStatus {
    const lower = (category ?? '').toLowerCase();
    if (lower.includes('graph')) return 'info';
    if (lower.includes('speicher') || lower.includes('memory') || lower.includes('ltm')) {
      return 'success';
    }
    if (lower.includes('handoff')) return 'warning';
    return 'neutral';
  }

  async copyMcpSnippet(): Promise<void> {
    const snippet = this.selectedMcpSnippet();
    if (!snippet) return;
    const clientLabel =
      this.mcpClients.find((c) => c.id === this.selectedMcpClient())?.label ??
      this.selectedMcpClient();
    try {
      await navigator.clipboard.writeText(snippet);
      this.copiedMcpSnippet.set(true);
      if (this.mcpCopyTimer) {
        clearTimeout(this.mcpCopyTimer);
      }
      this.mcpCopyTimer = setTimeout(() => {
        this.copiedMcpSnippet.set(false);
      }, 2000);
      this.toast.success(`MCP-Konfiguration für ${clientLabel} kopiert.`);
    } catch {
      this.toast.error('Konfiguration konnte nicht in die Zwischenablage kopiert werden.');
    }
  }

  modelTierStatus(tier?: string): ZBadgeStatus {
    switch ((tier ?? '').toLowerCase()) {
      case 'planner':
        return 'info';
      case 'fast':
        return 'success';
      case 'deep':
        return 'warning';
      case 'orchestrator':
        return 'info';
      case 'standard':
      default:
        return 'neutral';
    }
  }

  modelTierLabel(tier?: string): string {
    switch ((tier ?? '').toLowerCase()) {
      case 'planner':
        return 'Planner';
      case 'fast':
        return 'Fast · 4x Quota';
      case 'deep':
        return 'Deep';
      case 'orchestrator':
        return 'Orchestrator';
      case 'standard':
        return 'Standard';
      default:
        return tier || 'Standard';
    }
  }

  isModelDiscovered(m: ModelOption): boolean {
    return Boolean((m as ModelOption & { discovered?: boolean }).discovered);
  }

  async setAntigravityDefault(): Promise<void> {
    this.switchingDefault.set(true);
    try {
      await this.state.switchProvider('antigravity');
      this.toast.success('Antigravity (agy) als Standard-Provider gesetzt.');
    } finally {
      this.switchingDefault.set(false);
    }
  }

  async selectDefaultProvider(providerId: string): Promise<void> {
    await this.state.switchProvider(providerId);
    this.toast.success(`Standard-Provider auf „${providerId}“ umgestellt.`);
  }

  async loadDaemon(): Promise<void> {
    try {
      const st = await firstValueFrom(this.http.get<ExtendedDaemonStatus>('/api/system/daemon'));
      this.daemonStatus.set(st);
    } catch {
      // ignore
    }
  }

  isBackgroundDaemonRunning(d: ExtendedDaemonStatus): boolean {
    return d.backgroundRunning !== undefined ? d.backgroundRunning : d.running;
  }

  daemonModeLabel(d: ExtendedDaemonStatus): string {
    const mode = (d.mode ?? '').toLowerCase();
    if (mode === 'background') return 'Hintergrund-Daemon';
    if (mode === 'foreground') return 'Aktive Vordergrund-Instanz';
    if (this.isBackgroundDaemonRunning(d)) return 'Hintergrund-Daemon';
    if (d.running) return 'Aktive Vordergrund-Instanz';
    return 'Nicht aktiv';
  }

  daemonStatusBadgeStatus(d: ExtendedDaemonStatus): ZBadgeStatus {
    if (this.isBackgroundDaemonRunning(d)) return 'success';
    if (d.running || (d.mode ?? '').toLowerCase() === 'foreground') return 'info';
    return 'neutral';
  }

  daemonStatusBadgeText(d: ExtendedDaemonStatus): string {
    const pidPart = d.pid ? ` (PID ${d.pid})` : '';
    if (this.isBackgroundDaemonRunning(d)) {
      return `Hintergrund-Daemon läuft${pidPart}`;
    }
    if (d.running || (d.mode ?? '').toLowerCase() === 'foreground') {
      return `Aktive Vordergrund-Instanz${pidPart}`;
    }
    return 'Daemon nicht gestartet';
  }

  onDaemonLogsToggle(open: boolean): void {
    this.daemonLogsOpen.set(open);
    if (open && !this.loadingDaemonLogs()) {
      void this.loadDaemonLogs();
    }
  }

  async loadDaemonLogs(): Promise<void> {
    const seq = ++this.daemonLogsSeq;
    this.loadingDaemonLogs.set(true);
    this.daemonLogsError.set('');
    try {
      const res = await firstValueFrom(
        this.http.get<DaemonLogsResponse>('/api/system/daemon/logs?tail=200'),
      );
      if (seq !== this.daemonLogsSeq) return;
      const logsText = res.logs ?? '';
      const lineCount = Array.isArray(res.lines)
        ? res.lines.length
        : logsText.trim()
          ? logsText.trimEnd().split('\n').length
          : 0;
      this.daemonLogs.set(logsText);
      this.daemonLogsLineCount.set(lineCount);
      this.daemonLogsPath.set(res.logPath ?? '');
      this.daemonLogsLoaded.set(true);
    } catch (err: unknown) {
      if (seq !== this.daemonLogsSeq) return;
      const msg =
        (err as { error?: { error?: string } })?.error?.error ??
        'Daemon-Logs konnten nicht geladen werden.';
      this.daemonLogsError.set(msg);
    } finally {
      if (seq === this.daemonLogsSeq) {
        this.loadingDaemonLogs.set(false);
      }
    }
  }

  async toggleAutostart(enable: boolean): Promise<void> {
    this.togglingAutostart.set(true);
    try {
      const res = enable ? await this.api.enableAutostart() : await this.api.disableAutostart();
      this.daemonStatus.set(res.status as ExtendedDaemonStatus);
      this.toast.success(res.message);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Autostart-Änderung fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.togglingAutostart.set(false);
    }
  }

  daemonSpecs(d: ExtendedDaemonStatus): ZSpecItem[] {
    const items: ZSpecItem[] = [
      { term: 'Betriebsmodus', value: this.daemonModeLabel(d) },
      { term: 'Betriebssystem', value: d.os, mono: true },
    ];
    if (d.pid) {
      items.push({ term: 'Prozess-ID (PID)', value: String(d.pid), mono: true });
    }
    items.push(
      { term: 'Autostart-Datei', value: d.autostartPath, mono: true },
      { term: 'Daemon-Log', value: d.logPath, mono: true },
    );
    return items;
  }

  async copyLanCode(code: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(code);
      this.toast.success('LAN-Zugangscode kopiert.');
    } catch {
      this.toast.show(`LAN-Code: ${code}`);
    }
  }

  async checkUpdates(): Promise<void> {
    this.checkingUpdate.set(true);
    try {
      const res = await this.state.refreshUpdateStatus();
      if (res && !res.updateAvailable && !res.error) {
        this.updateApplied.set(false);
        this.updateApplyResult.set(null);
      }
      if (res?.updateAvailable) {
        if (this.updateApplied()) {
          this.toast.show('Update bereits installiert — bitte Zenit Ops neu starten.', {
            status: 'info',
          });
        } else {
          this.toast.show(`Neues Release v${res.latestVersion} verfügbar.`, { status: 'info' });
        }
      } else if (res?.error) {
        this.toast.show(res.error);
      } else {
        this.toast.success('Zenit Ops ist auf dem neuesten Stand.');
      }
    } finally {
      this.checkingUpdate.set(false);
    }
  }

  async installUpdate(): Promise<void> {
    this.applyingUpdate.set(true);
    try {
      const res = await this.api.applyUpdate();
      this.updateApplyResult.set(res);
      this.updateApplied.set(true);
      this.toast.success(
        res.message || 'Update installiert — Neustart von Zenit Ops erforderlich.',
      );
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Update fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.applyingUpdate.set(false);
    }
  }

  systemSpecs(): ZSpecItem[] {
    const info = this.state.systemInfo();
    if (!info) return [];
    return [
      { term: 'Version', value: info.version, mono: true },
      { term: 'Lokal (ohne Code)', value: info.localUrl, mono: true },
      { term: 'LAN-URL (mit Code)', value: info.lanUrl, mono: true },
      { term: 'Datenverzeichnis', value: info.dataDir, mono: true },
      { term: 'Token-Datei', value: info.tokenPath || 'ZENIT_OPS_TOKEN (Env)', mono: true },
    ];
  }

  async rescan(): Promise<void> {
    this.scanning.set(true);
    try {
      const res = await this.api.discoverProviders();
      this.state.providers.set(res.providers ?? []);
      this.toast.success('Provider & Modelle neu gescannt.');
    } catch {
      this.toast.error('Auto-Discovery fehlgeschlagen.');
    } finally {
      this.scanning.set(false);
    }
  }

  async saveCustom(): Promise<void> {
    const info = this.state.systemInfo();
    if (!info || this.savingCustom()) {
      if (!info) this.toast.error('Systeminfo nicht geladen — bitte erst „Aktualisieren“, sonst würde die gespeicherte Konfiguration überschrieben.');
      return;
    }
    const rows = this.customEnv.filter((r) => r.key.trim() || r.value);
    const bad = rows.find((r) => !ENV_KEY_RE.test(r.key.trim()));
    if (bad) {
      this.toast.error(`Ungültiger Variablenname „${bad.key}“ — erlaubt: Buchstaben, Ziffern, _ (nicht mit Ziffer beginnend).`);
      return;
    }
    const env: Record<string, string> = {};
    for (const r of rows) env[r.key.trim()] = r.value;
    if (Object.keys(env).length !== rows.length) {
      this.toast.error('Variablenname doppelt vergeben.');
      return;
    }
    this.savingCustom.set(true);
    try {
      const res = await this.api.setCustomProvider({
        label: this.customLabel.trim() || 'Custom CLI',
        command: this.customCommand.trim(),
        nonInteractiveFlags: this.customFlags.trim() ? this.customFlags.trim().split(/\s+/) : [],
        args: this.customArgs.trim() ? this.customArgs.trim().split(/\s+/) : [],
        // Empty values keep the stored secret server-side; keys left out are deleted.
        env,
      });
      this.state.providers.set(res.providers ?? []);
      this.customEdited = false;
      await this.state.refreshSystemInfo();
      this.toast.success('Custom CLI-Provider gespeichert und geprüft.');
    } catch {
      this.toast.error('Custom-Provider konnte nicht gespeichert werden.');
    } finally {
      this.savingCustom.set(false);
    }
  }

  envKeyValid(key: string): boolean {
    return key.trim() === '' || ENV_KEY_RE.test(key.trim());
  }

  removeEnvRow(i: number): void {
    this.customEnv.splice(i, 1);
    this.customEdited = true;
  }
}
