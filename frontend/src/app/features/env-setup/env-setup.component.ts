import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZDialog,
  ZDisclosure,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  AgentMigrationResult,
  DetectedTech,
  EnvArchAnalyzeResult,
  EnvArchApplyRequest,
  EnvArchApplyResult,
  EnvStackPreset,
  MCPClientTarget,
  MCPInfo,
  MCPProbeResult,
  MCPServerSpec,
  MCPToolCallResult,
  MCPToolInfo,
  ModelOption,
  PlannedFile,
  ProviderStatus,
} from '../../core/models';

interface EffortOption {
  value: string;
  label: string;
}

const EFFORT_OPTIONS: readonly EffortOption[] = [
  { value: '', label: 'Provider-Standard' },
  { value: 'low', label: 'Niedrig (schnell)' },
  { value: 'medium', label: 'Mittel (ausgewogen)' },
  { value: 'high', label: 'Hoch (empfohlen für Architektur)' },
  { value: 'xhigh', label: 'Maximal (tiefe Analyse)' },
];

const MCP_TOOL_DEFAULT_ARGS: Record<string, string> = {
  zenit_migrate_agent: '{\n  "dryRun": true,\n  "includeClaude": true\n}',
  zenit_graph_query: '{\n  "query": "server"\n}',
  zenit_graph_path: '{\n  "from": "server",\n  "to": "runner"\n}',
  zenit_graph_explain: '{\n  "node": "internal/server"\n}',
  zenit_graph_report: '{}',
  zenit_memory_search: '{\n  "query": "architecture"\n}',
  zenit_memory_save: '{\n  "type": "convention",\n  "title": "Beispiel-Notiz",\n  "content": "Kurze Beschreibung der Entscheidung"\n}',
  zenit_handoff_latest: '{}',
  zenit_tasks_list: '{}',
  zenit_task_update: '{\n  "taskId": "",\n  "status": "in_progress"\n}',
  zenit_browser_navigate: '{\n  "url": "http://127.0.0.1:4200"\n}',
  zenit_browser_dom: '{\n  "maxChars": 4000\n}',
  zenit_browser_click: '{\n  "selector": "button"\n}',
  zenit_browser_type: '{\n  "selector": "input",\n  "text": "hello"\n}',
  zenit_browser_eval: '{\n  "expression": "document.title"\n}',
  zenit_browser_screenshot: '{\n  "fullPage": false\n}',
  zenit_browser_console: '{}',
  zenit_browser_test: '{\n  "preset": "smoke",\n  "baseUrl": "http://127.0.0.1:4200"\n}',
  zenit_env_analyze: '{}',
  zenit_env_status: '{}',
  zenit_service_list: '{}',
  zenit_service_logs: '{\n  "serviceId": "",\n  "limit": 50\n}',
  zenit_worktree_list: '{}',
  zenit_worktree_create: '{\n  "name": "sandbox-demo",\n  "baseRef": "HEAD"\n}',
  zenit_env_check: '{}',
};

@Component({
  selector: 'app-env-setup',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZCheckbox,
    ZAlert,
    ZEmptyState,
    ZEmptyAction,
    ZMetrics,
    ZMetric,
    ZDisclosure,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .es-hero-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .es-hero-main {
      display: grid;
      gap: var(--space-2);
      flex: 1 1 320px;
      min-width: 0;
    }

    .es-chip-list {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .es-tech-chip {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      max-width: 100%;
    }

    .es-preset-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fill, minmax(210px, 1fr));
    }

    .es-preset-chip {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      color: var(--text);
      text-align: left;
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .es-preset-chip:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .es-preset-chip--active {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .es-row-between {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .es-mcp-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 820px) {
      .es-mcp-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .es-mcp-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }

    .es-mcp-card--selected {
      border-left-color: var(--accent);
    }

    .es-cmd-line {
      margin: 0;
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text-muted);
      overflow-x: auto;
      white-space: pre-wrap;
      word-break: break-all;
    }

    .es-reason-box {
      padding: var(--space-2) var(--space-3);
      background: var(--info-subtle);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
    }

    .es-client-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 820px) {
      .es-client-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .es-client-card {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .es-client-card--selected {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .es-options-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 720px) {
      .es-options-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .es-option-item {
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .es-file-list {
      display: grid;
      gap: var(--space-2);
    }

    .es-file-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .es-wrap-code {
      white-space: pre-wrap;
      word-break: break-word;
    }

    .es-exec-actions {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 820px) {
      .es-exec-actions {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .es-exec-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: space-between;
    }

    .es-exec-card--primary {
      border-left: 3px solid var(--accent);
    }

    .es-muted-line {
      margin: 0;
      color: var(--text-muted);
      word-break: break-word;
    }

    .es-section-heading {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .es-form-grid-4 {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 720px) {
      .es-form-grid-4 {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    @media (min-width: 1080px) {
      .es-form-grid-4 {
        grid-template-columns: repeat(4, minmax(0, 1fr));
      }
    }

    .es-result-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--success);
      border-radius: var(--radius-md);
    }

    .es-probe-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 820px) {
      .es-probe-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .es-probe-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }

    .es-probe-card--ok {
      border-left-color: var(--success);
    }

    .es-probe-card--err {
      border-left-color: var(--danger);
    }

    .es-playground-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .es-mono-textarea {
      font-family: var(--font-mono);
    }

    .es-playground-out {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .es-migration-groups {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    }

    .es-migration-group {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }

    .es-migration-list {
      margin: 0;
      padding-left: var(--space-4);
      display: grid;
      gap: var(--space-1);
      color: var(--text-muted);
      word-break: break-word;
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="KI-Umgebungs-Architekt"
        sub="Generischer .agent/-Standard · Automatische Stack-Erkennung, passende MCP-Server, maßgeschneiderter Kontext, Regeln &amp; Subagents — per 1-Klick oder autonom per KI"
      >
        @if (state.selectedWorkspace()) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="analyzing()"
            (click)="analyze()"
          >
            <z-icon name="refresh" size="sm" />
            Neu analysieren
          </button>
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="applying()"
            [disabled]="launchingAI() || analyzing()"
            (click)="applySetup()"
          >
            <z-icon name="bolt" size="sm" />
            Sofort einrichten
          </button>
          <button
            zBtn="primary"
            size="sm"
            type="button"
            [loading]="launchingAI()"
            [disabled]="applying() || analyzing()"
            (click)="launchAIArchitect()"
          >
            <z-icon name="auto_awesome" size="sm" />
            KI-Architekt starten (Autonom)
          </button>
        }
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-empty-state title="Kein Projekt ausgewählt">
          Wähle links ein Projekt aus oder richte zuerst einen Workspace ein, damit der KI-Umgebungs-Architekt deinen Stack analysieren und MCP-Server, Regeln &amp; Kontext automatisch vorbereiten kann.
          <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
        </z-empty-state>
      } @else {
        @let ws = state.selectedWorkspace()!;

        <z-panel title="Generischer .agent/-Standard &amp; Auto-Migration" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (ws.hasAgentDir) {
              <z-badge status="success" [dot]="true">.agent/ aktiv</z-badge>
            } @else {
              <z-badge status="neutral">Noch kein .agent/</z-badge>
            }
            @if (ws.needsAgentMigration) {
              <z-badge status="warning" [dot]="true">Migration verfügbar</z-badge>
            }
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="migratingDryRun()"
              [disabled]="migratingApply()"
              (click)="runAgentMigration(true)"
            >
              <z-icon name="preview" size="sm" />
              Dry-Run prüfen
            </button>
            <button
              zBtn="primary"
              size="sm"
              type="button"
              [loading]="migratingApply()"
              [disabled]="migratingDryRun()"
              (click)="runAgentMigration(false)"
            >
              <z-icon name="drive_file_move" size="sm" />
              Jetzt auf .agent/ migrieren
            </button>
          </div>

          <div class="z-stack">
            <z-alert
              status="info"
              icon="verified_user"
              title="Generischer .agent/-Standard · Sicherheits- &amp; Geheimnisschutz (.env, .git/)"
            >
              Zenit Ops speichert Regeln, Subagents, MCP-Server, Memory &amp; Handoffs herstellerunabhängig unter
              <span class="z-mono">.agent/</span> und <span class="z-mono">.agentignore</span>.
              Bestehende Legacy-Ordner (<span class="z-mono">.agents/</span>, <span class="z-mono">.agentsignore</span>) sowie optionale Alt-Konfigurationen lassen sich per 1-Klick nicht-destruktiv migrieren — ohne bestehende Zieldateien zu überschreiben; sensible Pfade (<span class="z-mono">.env</span>, <span class="z-mono">.git/</span>) bleiben dauerhaft geschützt.
            </z-alert>

            @if (migrationError(); as migErr) {
              <z-alert status="danger" icon="error" title="Migration fehlgeschlagen">
                {{ migErr }}
              </z-alert>
            }

            @if (migrationResult(); as mig) {
              <z-alert
                [status]="mig.dryRun ? 'info' : 'success'"
                [icon]="mig.dryRun ? 'preview' : 'check_circle'"
                [title]="mig.dryRun ? 'Dry-Run Vorschau (keine Dateien verändert)' : 'Migration auf .agent/ abgeschlossen'"
              >
                {{ mig.summary }}
              </z-alert>

              <div class="z-cluster">
                <z-badge [status]="mig.migrated.length > 0 ? 'success' : 'neutral'">
                  {{ mig.migrated.length }} migriert
                </z-badge>
                <z-badge [status]="mig.merged.length > 0 ? 'info' : 'neutral'">
                  {{ mig.merged.length }} zusammengeführt
                </z-badge>
                <z-badge [status]="mig.claudeImported.length > 0 ? 'info' : 'neutral'">
                  {{ mig.claudeImported.length }} importiert
                </z-badge>
                <z-badge [status]="mig.removedLegacy.length > 0 ? 'warning' : 'neutral'">
                  {{ mig.removedLegacy.length }} Legacy bereinigt
                </z-badge>
                @if (mig.skipped.length > 0) {
                  <z-badge status="neutral">{{ mig.skipped.length }} übersprungen</z-badge>
                }
              </div>

              @if (
                mig.migrated.length > 0 ||
                mig.merged.length > 0 ||
                mig.claudeImported.length > 0 ||
                mig.removedLegacy.length > 0 ||
                mig.skipped.length > 0
              ) {
                <div class="es-migration-groups">
                  @if (mig.migrated.length > 0) {
                    <div class="es-migration-group">
                      <span class="caption title-sm">Migriert nach .agent/ ({{ mig.migrated.length }})</span>
                      <ul class="es-migration-list mono-sm">
                        @for (item of mig.migrated; track item) {
                          <li>{{ item }}</li>
                        }
                      </ul>
                    </div>
                  }
                  @if (mig.merged.length > 0) {
                    <div class="es-migration-group">
                      <span class="caption title-sm">Zusammengeführt ({{ mig.merged.length }})</span>
                      <ul class="es-migration-list mono-sm">
                        @for (item of mig.merged; track item) {
                          <li>{{ item }}</li>
                        }
                      </ul>
                    </div>
                  }
                  @if (mig.claudeImported.length > 0) {
                    <div class="es-migration-group">
                      <span class="caption title-sm">Importiert ({{ mig.claudeImported.length }})</span>
                      <ul class="es-migration-list mono-sm">
                        @for (item of mig.claudeImported; track item) {
                          <li>{{ item }}</li>
                        }
                      </ul>
                    </div>
                  }
                  @if (mig.removedLegacy.length > 0) {
                    <div class="es-migration-group">
                      <span class="caption title-sm">Bereinigte Legacy-Pfade ({{ mig.removedLegacy.length }})</span>
                      <ul class="es-migration-list mono-sm">
                        @for (item of mig.removedLegacy; track item) {
                          <li>{{ item }}</li>
                        }
                      </ul>
                    </div>
                  }
                  @if (mig.skipped.length > 0) {
                    <div class="es-migration-group">
                      <span class="caption title-sm">Übersprungen ({{ mig.skipped.length }})</span>
                      <ul class="es-migration-list mono-sm">
                        @for (item of mig.skipped; track item) {
                          <li>{{ item }}</li>
                        }
                      </ul>
                    </div>
                  }
                </div>
              }
            }
          </div>
        </z-panel>

        @if (analyzeError(); as errMsg) {
          <z-alert status="danger" icon="error" title="Projekt-Analyse fehlgeschlagen">
            {{ errMsg }}
          </z-alert>
        }

        @if (analyzing() && !analyzeResult()) {
          <z-panel title="Projekt-Stack wird analysiert">
            <p class="body-sm z-muted" style="margin: 0;">
              Durchsuche {{ ws.name }} ({{ ws.path }}) nach Frameworks, Sprachen, Build-Tools, Tests, Docker/Kubernetes und passenden MCP-Servern…
            </p>
          </z-panel>
        } @else if (analyzeResult(); as res) {
          <!-- ================================================================= -->
          <!-- SCHRITT 1: PROJEKT-TYP & STACK BESCHREIBEN / BESTÄTIGEN           -->
          <!-- ================================================================= -->
          <z-panel title="Schritt 1: Projekt-Typ &amp; Stack beschreiben / bestätigen" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <z-badge status="info" [dot]="true">{{ res.profile.projectType || 'Projekt erkannt' }}</z-badge>
              @if (detectedTechs().length > 0) {
                <z-badge status="neutral">{{ detectedTechs().length }} Technologien</z-badge>
              }
              @if (selectedStacks().length > 0) {
                <z-badge status="success">{{ selectedStacks().length }} Stack-Presets aktiv</z-badge>
              }
            </div>

            <div class="z-stack">
              <!-- Auto-Detected Hero Summary -->
              <div class="es-hero-bar">
                <div class="es-hero-main">
                  <div class="z-cluster">
                    <z-icon name="architecture" size="sm" />
                    <span class="title-sm">{{ ws.name }}</span>
                    <z-badge status="info" [dot]="true">{{ res.profile.projectType || 'Allgemeines Projekt' }}</z-badge>
                    @if (res.profile.hasFrontend) {
                      <z-badge status="neutral">Frontend</z-badge>
                    }
                    @if (res.profile.hasBackend) {
                      <z-badge status="neutral">Backend</z-badge>
                    }
                    @if (res.profile.hasDocker) {
                      <z-badge status="neutral">Docker</z-badge>
                    }
                    @if (res.profile.hasKubernetes) {
                      <z-badge status="neutral">Kubernetes</z-badge>
                    }
                    @if (res.profile.hasGitHub) {
                      <z-badge status="neutral">GitHub</z-badge>
                    }
                  </div>
                  @if (res.profile.summary) {
                    <p class="body-sm es-muted-line">{{ res.profile.summary }}</p>
                  }
                  <span class="caption z-mono z-subtle">{{ res.profile.rootPath || ws.path }}</span>
                </div>

                @if (res.profile.detectedAt) {
                  <span class="caption z-muted">Stand: {{ formatTimestamp(res.profile.detectedAt) }}</span>
                }
              </div>

              <!-- Detected Tech Chips -->
              @if (detectedTechs().length > 0) {
                <div class="z-stack" style="gap: var(--space-2);">
                  <span class="title-sm">Automatisch erkannte Technologien</span>
                  <div class="es-chip-list">
                    @for (tech of detectedTechs(); track tech.id + '-' + tech.name) {
                      <div class="es-tech-chip" [attr.title]="tech.evidence || tech.category">
                        <span class="body-sm">{{ tech.name }}</span>
                        @if (tech.version) {
                          <span class="mono-sm z-muted">{{ tech.version }}</span>
                        }
                        <z-badge status="neutral">{{ techCategoryLabel(tech.category) }}</z-badge>
                        <z-badge [status]="confidenceBadgeStatus(tech.confidence)">
                          {{ confidenceLabel(tech.confidence) }}
                        </z-badge>
                      </div>
                    }
                  </div>
                </div>
              }

              <!-- 1-Click Stack Selection Presets -->
              @if (stackPresets().length > 0) {
                <div class="z-stack" style="gap: var(--space-2);">
                  <div class="es-section-heading">
                    <span class="title-sm">1-Klick Stack-Auswahl (aktualisiert MCP-Server &amp; Regeln live)</span>
                    @if (selectedStacks().length > 0) {
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="analyzing()"
                        (click)="clearSelectedStacks()"
                      >
                        Auswahl zurücksetzen
                      </button>
                    }
                  </div>
                  <div class="es-preset-grid">
                    @for (preset of stackPresets(); track preset.id) {
                      @let active = isStackSelected(preset.id);
                      <button
                        type="button"
                        class="es-preset-chip"
                        [class.es-preset-chip--active]="active"
                        [attr.aria-pressed]="active"
                        [disabled]="analyzing()"
                        (click)="toggleStack(preset.id)"
                      >
                        <div class="es-row-between">
                          <span class="title-sm">{{ preset.label }}</span>
                          <z-badge [status]="active ? 'success' : 'neutral'" [dot]="active">
                            {{ active ? 'Aktiv' : preset.category }}
                          </z-badge>
                        </div>
                        <span class="caption z-muted">{{ preset.description }}</span>
                      </button>
                    }
                  </div>
                </div>
              }

              <!-- Free-Text Project Hint & Dev-Server URL -->
              <div class="ops-grid-2">
                <z-field
                  label="Projekt-Beschreibung / Hinweis für die KI"
                  for="es-project-hint"
                  hint="Beschreibe Besonderheiten, Architektur, Datenbanken oder Design-Systeme — MCPs &amp; Kontext passen sich direkt an."
                >
                  <textarea
                    zInput
                    id="es-project-hint"
                    name="projectHint"
                    rows="2"
                    [ngModel]="projectHint()"
                    (ngModelChange)="projectHint.set($event)"
                    placeholder="z. B. Web-Frontend mit Design-System, Go REST API, PostgreSQL und Docker"
                  ></textarea>
                </z-field>

                <z-field
                  label="Dev-Server URL"
                  for="es-dev-url"
                  hint="Wird automatisch aus dem Stack erkannt und für Browser-QA &amp; MCP-Tools hinterlegt."
                >
                  <input
                    zInput
                    id="es-dev-url"
                    name="devServerUrl"
                    [ngModel]="devServerUrl()"
                    (ngModelChange)="onDevServerUrlInput($event)"
                    placeholder="http://127.0.0.1:4200"
                  />
                </z-field>
              </div>

              <div class="z-cluster">
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="analyzing()"
                  (click)="analyze()"
                >
                  <z-icon name="manage_search" size="sm" />
                  Mit Hinweis neu analysieren
                </button>
                @if (projectHint().trim()) {
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [disabled]="analyzing()"
                    (click)="projectHint.set(''); analyze()"
                  >
                    Hinweis entfernen
                  </button>
                }
              </div>

              @if (profileLayers().length > 0) {
                <z-disclosure
                  title="Erkannte Layer-Profile anzeigen"
                  [summary]="profileLayers().length + '\u00a0Layer'"
                >
                  <div class="es-client-grid" style="padding-top: var(--space-2);">
                    @for (layer of profileLayers(); track layer.layerId) {
                      <div class="es-client-card">
                        <div class="es-row-between">
                          <span class="title-sm">{{ layer.layerName }}</span>
                          <z-badge status="info">{{ layer.primaryStack || layer.role || 'Layer' }}</z-badge>
                        </div>
                        <span class="caption z-mono z-subtle">{{ layer.repoPath }}</span>
                        @if (layer.buildCommand || layer.testCommand) {
                          <div class="z-cluster">
                            @if (layer.buildCommand) {
                              <z-badge status="neutral">Build: {{ layer.buildCommand }}</z-badge>
                            }
                            @if (layer.testCommand) {
                              <z-badge status="neutral">Test: {{ layer.testCommand }}</z-badge>
                            }
                          </div>
                        }
                      </div>
                    }
                  </div>
                </z-disclosure>
              }
            </div>
          </z-panel>

          <!-- ================================================================= -->
          <!-- SCHRITT 2: EMPFOHLENE MCP-SERVER & ZIEL-CLIENTS                   -->
          <!-- ================================================================= -->
          <z-panel title="Schritt 2: Empfohlene MCP-Server &amp; Ziel-Clients" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <z-badge status="info" [dot]="true">{{ selectedMcpIds().length }} MCP ausgewählt</z-badge>
              <z-badge status="neutral">{{ selectedClientIds().length }} Clients</z-badge>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingMcpPreview()"
                (click)="loadMcpPreview()"
              >
                <z-icon name="preview" size="sm" />
                MCP-Konfig-Vorschau laden
              </button>
            </div>

            <div class="z-stack">
              @if (allMcps().length === 0) {
                <z-empty-state title="Keine MCP-Server gefunden">
                  Wähle oben einen Stack aus oder füge unten einen eigenen MCP-Server hinzu.
                </z-empty-state>
              } @else {
                <div class="es-mcp-grid">
                  @for (m of allMcps(); track m.id) {
                    @let checked = isMcpSelected(m.id);
                    <article class="es-mcp-card" [class.es-mcp-card--selected]="checked">
                      <div class="es-row-between">
                        <z-checkbox
                          [checked]="checked"
                          (checkedChange)="toggleMcp(m.id, $event)"
                        >
                          <span class="title-sm">{{ m.name }}</span>
                        </z-checkbox>

                        <div class="z-cluster">
                          <z-badge status="neutral">{{ m.category || 'MCP' }}</z-badge>
                          @if (m.installedLocally) {
                            <z-badge status="success" [dot]="true">Lokal bereit</z-badge>
                          } @else if (m.transport === 'http') {
                            <z-badge status="info">HTTP</z-badge>
                          } @else {
                            <z-badge status="neutral">npx</z-badge>
                          }
                          @if (isCustomMcp(m.id)) {
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              aria-label="Eigenen MCP-Server entfernen"
                              (click)="removeCustomMcp(m.id)"
                            >
                              <z-icon name="close" size="sm" />
                            </button>
                          }
                        </div>
                      </div>

                      @if (m.description) {
                        <p class="body-sm es-muted-line">{{ m.description }}</p>
                      }

                      @if (m.reason) {
                        <div class="es-reason-box caption">
                          <strong>Warum gewählt:</strong> {{ m.reason }}
                        </div>
                      }

                      <pre class="es-cmd-line mono-sm">{{ formatMcpCommand(m) }}</pre>

                      @if ((m.requiredEnv ?? []).length > 0) {
                        <div class="z-cluster">
                          <span class="caption z-muted">Benötigte Env-Variablen:</span>
                          @for (envKey of m.requiredEnv ?? []; track envKey) {
                            <z-badge status="warning" [dot]="true">{{ envKey }}</z-badge>
                          }
                        </div>
                      }
                    </article>
                  }
                </div>
              }

              <!-- Add Custom MCP Server -->
              <z-disclosure
                title="Eigenen MCP-Server hinzufügen"
                [summary]="customMcps().length > 0 ? customMcps().length + '\u00a0eigene' : 'Optional'"
              >
                <div class="z-stack" style="padding-top: var(--space-3);">
                  <div class="es-form-grid-4">
                    <z-field label="Server-ID" for="es-custom-mcp-id">
                      <input
                        zInput
                        id="es-custom-mcp-id"
                        name="customMcpId"
                        [(ngModel)]="customMcpId"
                        placeholder="z. B. company-docs"
                      />
                    </z-field>

                    <z-field label="Anzeigename" for="es-custom-mcp-name">
                      <input
                        zInput
                        id="es-custom-mcp-name"
                        name="customMcpName"
                        [(ngModel)]="customMcpName"
                        placeholder="z. B. Firmen-Docs MCP"
                      />
                    </z-field>

                    <z-field label="Befehl (Command)" for="es-custom-mcp-cmd">
                      <input
                        zInput
                        id="es-custom-mcp-cmd"
                        name="customMcpCommand"
                        [(ngModel)]="customMcpCommand"
                        placeholder="z. B. npx oder node"
                      />
                    </z-field>

                    <z-field label="Argumente (Leerzeichen-getrennt)" for="es-custom-mcp-args">
                      <input
                        zInput
                        id="es-custom-mcp-args"
                        name="customMcpArgs"
                        [(ngModel)]="customMcpArgs"
                        placeholder="z. B. -y @acme/mcp-server"
                      />
                    </z-field>
                  </div>

                  <div class="z-cluster">
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      (click)="addCustomMcp()"
                    >
                      <z-icon name="add" size="sm" />
                      Eigenen MCP-Server hinzufügen
                    </button>
                  </div>
                </div>
              </z-disclosure>

              <hr class="ops-divider" />

              <!-- Target Clients -->
              <div class="z-stack" style="gap: var(--space-2);">
                <div class="es-section-heading">
                  <span class="title-sm">Ziel-Clients zum Eintragen</span>
                  <span class="caption z-muted">
                    Bestehende Konfigurationen werden sicher gemergt — vorhandene Server bleiben erhalten.
                  </span>
                </div>

                @if (availableClients().length === 0) {
                  <p class="body-sm z-muted" style="margin: 0;">Keine Ziel-Clients verfügbar.</p>
                } @else {
                  <div class="es-client-grid">
                    @for (client of availableClients(); track client.id) {
                      @let selected = isClientSelected(client.id);
                      <div class="es-client-card" [class.es-client-card--selected]="selected">
                        <div class="es-row-between">
                          <z-checkbox
                            [checked]="selected"
                            (checkedChange)="toggleClient(client.id, $event)"
                          >
                            <span class="title-sm">{{ client.label }}</span>
                          </z-checkbox>

                          <div class="z-cluster">
                            <z-badge [status]="client.scope === 'workspace' ? 'info' : 'neutral'">
                              {{ client.scope === 'workspace' ? 'Workspace' : 'Benutzer' }}
                            </z-badge>
                            <z-badge [status]="client.exists ? 'success' : 'neutral'" [dot]="client.exists">
                              {{ client.exists ? 'Existiert (Merge)' : 'Neu' }}
                            </z-badge>
                          </div>
                        </div>

                        <span class="mono-sm z-subtle">{{ client.configPath }}</span>
                        @if (client.description) {
                          <span class="caption z-muted">{{ client.description }}</span>
                        }
                      </div>
                    }
                  </div>
                }

                <div class="z-cluster">
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingMcpPreview()"
                    (click)="loadMcpPreview()"
                  >
                    <z-icon name="preview" size="sm" />
                    MCP-Konfig-Vorschau laden
                  </button>
                  @if (mcpPreviewFiles().length > 0) {
                    <z-badge status="success" [dot]="true">
                      {{ mcpPreviewFiles().length }} MCP-Konfig-Vorschauen geladen
                    </z-badge>
                  }
                </div>
              </div>
            </div>
          </z-panel>

          <!-- ================================================================= -->
          <!-- SCHRITT 3: KONTEXT, OPTIONEN & DATEI-VORSCHAU                     -->
          <!-- ================================================================= -->
          <z-panel title="Schritt 3: Kontext, Optionen &amp; Datei-Vorschau" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <z-badge status="neutral">{{ allPreviewFiles().length }} Dateien geplant</z-badge>
              @if (recommendedRules().length > 0) {
                <z-badge status="info">{{ recommendedRules().length }} Regeln</z-badge>
              }
              @if (recommendedAgents().length > 0) {
                <z-badge status="info">{{ recommendedAgents().length }} Subagents</z-badge>
              }
            </div>

            <div class="z-stack">
              <!-- Provisioning Options -->
              <div class="es-options-grid">
                <div class="es-option-item">
                  <z-checkbox
                    [checked]="buildCodeGraph()"
                    (checkedChange)="buildCodeGraph.set($event)"
                  >
                    Code Knowledge Graph neu bauen (.zenit-graph/)
                  </z-checkbox>
                </div>

                <div class="es-option-item">
                  <z-checkbox
                    [checked]="seedMemory()"
                    (checkedChange)="seedMemory.set($event)"
                  >
                    Langzeit-Speicher mit Stack-ADRs initialisieren
                  </z-checkbox>
                </div>

                <div class="es-option-item">
                  <z-checkbox
                    [checked]="applyPolicyPreset()"
                    (checkedChange)="applyPolicyPreset.set($event)"
                  >
                    Stack-Policies im Workspace aktivieren
                  </z-checkbox>
                </div>

                <div class="es-option-item">
                  <z-checkbox
                    [checked]="installGitHook()"
                    (checkedChange)="installGitHook.set($event)"
                  >
                    Git post-commit Hook für Graph-Refresh einrichten
                  </z-checkbox>
                </div>
              </div>

              <!-- Recommended Rules & Subagents -->
              @if (recommendedRules().length > 0 || recommendedAgents().length > 0) {
                <div class="ops-grid-equal">
                  <div class="es-option-item z-stack" style="gap: var(--space-2);">
                    <span class="title-sm">Empfohlene Stack-Regeln</span>
                    @if (recommendedRules().length === 0) {
                      <span class="caption z-muted">Keine zusätzlichen Regeln empfohlen.</span>
                    } @else {
                      <div class="es-chip-list">
                        @for (rule of recommendedRules(); track rule) {
                          <z-badge status="info">{{ rule }}</z-badge>
                        }
                      </div>
                    }
                  </div>

                  <div class="es-option-item z-stack" style="gap: var(--space-2);">
                    <span class="title-sm">Empfohlene Subagents</span>
                    @if (recommendedAgents().length === 0) {
                      <span class="caption z-muted">Keine zusätzlichen Subagents empfohlen.</span>
                    } @else {
                      <div class="es-chip-list">
                        @for (agent of recommendedAgents(); track agent) {
                          <z-badge status="success">{{ agent }}</z-badge>
                        }
                      </div>
                    }
                  </div>
                </div>
              }

              <!-- Planned Files & MCP Preview Files -->
              <div class="z-stack" style="gap: var(--space-2);">
                <div class="es-section-heading">
                  <span class="title-sm">Datei- &amp; Konfig-Vorschau</span>
                  <span class="caption z-muted">
                    Jede geplante Änderung ist vor der Ausführung vollständig einsehbar.
                  </span>
                </div>

                @if (allPreviewFiles().length === 0) {
                  <p class="body-sm z-muted" style="margin: 0;">
                    Keine Dateien in der Vorschau vorhanden. Klicke auf „Neu analysieren“ oder „MCP-Konfig-Vorschau laden“.
                  </p>
                } @else {
                  <div class="es-file-list">
                    @for (file of allPreviewFiles(); track file.path) {
                      <div class="es-file-card">
                        <div class="es-row-between">
                          <div class="z-cluster">
                            <z-badge [status]="fileActionBadgeStatus(file.action)" [dot]="true">
                              {{ fileActionLabel(file.action) }}
                            </z-badge>
                            <span class="mono-sm">{{ file.path }}</span>
                          </div>
                          <div class="z-cluster">
                            @if (file.category) {
                              <z-badge status="neutral">{{ file.category }}</z-badge>
                            }
                            @if (file.protected) {
                              <z-badge status="info">Geschützt</z-badge>
                            }
                          </div>
                        </div>

                        @if (file.summary) {
                          <span class="body-sm z-muted">{{ file.summary }}</span>
                        }

                        @if (file.preview) {
                          <z-disclosure
                            title="Datei-Inhalt anzeigen"
                            [summary]="previewLineSummary(file.preview)"
                          >
                            <div class="z-stack" style="padding-top: var(--space-2);">
                              <div class="z-cluster">
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  (click)="copyText(file.preview, file.path)"
                                >
                                  <z-icon name="content_copy" size="sm" />
                                  Vorschau kopieren
                                </button>
                              </div>
                              <pre class="ops-code-box mono-sm es-wrap-code">{{ file.preview }}</pre>
                            </div>
                          </z-disclosure>
                        }
                      </div>
                    }
                  </div>
                }
              </div>
            </div>
          </z-panel>

          <!-- ================================================================= -->
          <!-- SCHRITT 4: AUSFÜHREN — DETERMINISTISCH ODER AUTONOM PER KI        -->
          <!-- ================================================================= -->
          <z-panel title="Schritt 4: Ausführen — Deterministisch ODER Autonom per KI-Architekt" headingLevel="2">
            <div class="z-stack">
              <z-field
                label="Zusatzauftrag / Ziel für den autonomen KI-Architekten (optional)"
                for="es-ai-goal"
                hint="Wird direkt an den autonomen env-architect Agenten übergeben, nachdem das Grund-Setup angewendet wurde."
              >
                <textarea
                  zInput
                  id="es-ai-goal"
                  name="aiGoal"
                  rows="3"
                  [ngModel]="aiGoal()"
                  (ngModelChange)="aiGoal.set($event)"
                  placeholder="z. B. Analysiere alle API-Endpunkte, schreibe präzise CONTRACTS.md und erstelle passende Browser-E2E-Tests"
                ></textarea>
              </z-field>

              <div class="ops-form-row">
                <z-field label="KI-Provider" for="es-ai-provider">
                  <z-select size="sm">
                    <select
                      id="es-ai-provider"
                      name="aiProvider"
                      [ngModel]="aiProvider()"
                      (ngModelChange)="onProviderChange($event)"
                    >
                      <option value="">Workspace-Standard ({{ ws.defaultProvider || state.activeProvider() }})</option>
                      @for (prov of availableProviders(); track prov.id) {
                        <option [value]="prov.id">
                          {{ prov.name }}{{ prov.found ? '' : ' (nicht gefunden)' }}
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Modell" for="es-ai-model">
                  <z-select size="sm">
                    <select
                      id="es-ai-model"
                      name="aiModel"
                      [ngModel]="aiModel()"
                      (ngModelChange)="aiModel.set($event)"
                    >
                      <option value="">Provider-Standardmodell</option>
                      @for (m of activeModelOptions(); track m.id) {
                        <option [value]="m.id">{{ m.label }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Reasoning-Aufwand (Effort)" for="es-ai-effort">
                  <z-select size="sm">
                    <select
                      id="es-ai-effort"
                      name="aiEffort"
                      [ngModel]="aiEffort()"
                      (ngModelChange)="aiEffort.set($event)"
                    >
                      @for (eff of effortOptions; track eff.value) {
                        <option [value]="eff.value">{{ eff.label }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>

              <div class="es-exec-actions">
                <div class="es-exec-card">
                  <div class="z-stack" style="gap: var(--space-1);">
                    <div class="es-row-between">
                      <span class="title-sm">Deterministisches 1-Klick Setup</span>
                      <z-badge status="neutral">Sofort (&lt;1&nbsp;s)</z-badge>
                    </div>
                    <p class="body-sm es-muted-line">
                      Schreibt alle geplanten MCP-Client-Konfigs, Regeln, Subagents, Policies, Stack-ADRs und baut optional den Code Knowledge Graph — vollständig ohne LLM-Kosten.
                    </p>
                  </div>

                  <div>
                    <button
                      zBtn="secondary"
                      type="button"
                      [loading]="applying()"
                      [disabled]="launchingAI() || analyzing()"
                      (click)="applySetup()"
                    >
                      <z-icon name="bolt" size="sm" />
                      Umgebung sofort einrichten (&lt;1&nbsp;s)
                    </button>
                  </div>
                </div>

                <div class="es-exec-card es-exec-card--primary">
                  <div class="z-stack" style="gap: var(--space-1);">
                    <div class="es-row-between">
                      <span class="title-sm">Autonomer KI-Umgebungs-Architekt</span>
                      <z-badge status="info" [dot]="true">{{ aiModel() || 'gemini-4-neon' }}</z-badge>
                    </div>
                    <p class="body-sm es-muted-line">
                      Führt zuerst das deterministische Setup aus und startet direkt danach den autonomen <span class="z-mono">env-architect</span> Agenten, um Verträge, Regeln &amp; Tests tiefgehend an dein Repository anzupassen.
                    </p>
                  </div>

                  <div>
                    <button
                      zBtn="primary"
                      type="button"
                      [loading]="launchingAI()"
                      [disabled]="applying() || analyzing()"
                      (click)="launchAIArchitect()"
                    >
                      <z-icon name="auto_awesome" size="sm" />
                      KI-Architekt selbstständig einrichten &amp; verfeinern lassen
                    </button>
                  </div>
                </div>
              </div>

              @if (applyError(); as appErr) {
                <z-alert status="danger" icon="error" title="Einrichtung fehlgeschlagen">
                  {{ appErr }}
                </z-alert>
              }

              <!-- Apply Result Summary -->
              @if (applyResult(); as applied) {
                <div class="es-result-box">
                  <z-alert
                    status="success"
                    icon="check_circle"
                    [title]="applied.message || 'KI-Umgebung erfolgreich eingerichtet'"
                  >
                    Readiness Score: {{ applied.readinessScore }}&nbsp;% (Note {{ applied.readinessGrade }}) · {{ applied.createdCount }} neu erstellt, {{ applied.updatedCount }} aktualisiert, {{ applied.skippedCount }} übersprungen.
                  </z-alert>

                  <z-metrics>
                    <z-metric
                      label="AI-Readiness Score"
                      [value]="formatNumber(applied.readinessScore)"
                      unit="%"
                      [percent]="applied.readinessScore"
                      [sub]="'Note ' + (applied.readinessGrade || '—')"
                    />
                    <z-metric
                      label="Dateien erstellt / aktualisiert"
                      [value]="formatNumber(applied.createdCount) + ' / ' + formatNumber(applied.updatedCount)"
                      [sub]="formatNumber(applied.skippedCount) + ' übersprungen'"
                    />
                    <z-metric
                      label="MCP-Clients geschrieben"
                      [value]="formatNumber((applied.writtenClients ?? []).length)"
                      [sub]="formatNumber((applied.appliedMcps ?? []).length) + ' MCP-Server aktiv'"
                    />
                    <z-metric
                      label="Code Knowledge Graph"
                      [value]="formatNumber(applied.graphNodes)"
                      [sub]="formatNumber(applied.graphEdges) + ' Kanten'"
                    />
                    <z-metric
                      label="Langzeit-Speicher"
                      [value]="formatNumber(applied.memorySeededCount)"
                      sub="Stack-ADRs initialisiert"
                    />
                  </z-metrics>

                  @if ((applied.writtenClients ?? []).length > 0) {
                    <div class="z-stack" style="gap: var(--space-1);">
                      <span class="caption z-muted">Geschriebene MCP-Client-Konfigurationen</span>
                      <div class="es-chip-list">
                        @for (clientPath of applied.writtenClients ?? []; track clientPath) {
                          <z-badge status="success" [dot]="true">{{ clientPath }}</z-badge>
                        }
                      </div>
                    </div>
                  }

                  @if ((applied.files ?? []).length > 0) {
                    <z-disclosure
                      title="Verarbeitete Dateien anzeigen"
                      [summary]="(applied.files ?? []).length + '\u00a0Dateien'"
                    >
                      <div class="es-file-list" style="padding-top: var(--space-2);">
                        @for (f of applied.files ?? []; track f.path) {
                          <div class="ops-check-row">
                            <div class="z-cluster">
                              <z-badge [status]="fileActionBadgeStatus(f.action)">
                                {{ fileActionLabel(f.action) }}
                              </z-badge>
                              <span class="mono-sm">{{ f.path }}</span>
                            </div>
                            <span class="caption z-muted">{{ f.summary }}</span>
                          </div>
                        }
                      </div>
                    </z-disclosure>
                  }
                </div>
              }
            </div>
          </z-panel>
        }

        <!-- ================================================================= -->
        <!-- LIVE-MCP-GESUNDHEITSCHECK & TOOL-PLAYGROUND                       -->
        <!-- ================================================================= -->
        <z-panel title="Live-MCP-Gesundheitscheck &amp; Tool-Playground" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (probeResults().length > 0) {
              <z-badge status="success" [dot]="true">{{ probeOkCount() }} OK</z-badge>
              @if (probeErrorCount() > 0) {
                <z-badge status="danger" [dot]="true">{{ probeErrorCount() }} Fehler</z-badge>
              }
            }
            @if (mcpTools().length > 0) {
              <z-badge status="info">{{ mcpTools().length }} native Tools</z-badge>
            }
            <button
              zBtn="primary"
              size="sm"
              type="button"
              [loading]="probingMcp()"
              (click)="runMcpProbe()"
            >
              <z-icon name="monitor_heart" size="sm" />
              Konfigurierte MCP-Server live testen
            </button>
          </div>

          <div class="z-stack">
            <!-- Live MCP Prober -->
            <div class="z-stack" style="gap: var(--space-2);">
              <div class="es-section-heading">
                <span class="title-sm">Live MCP Prober (JSON-RPC Handshake &amp; Tool-Discovery)</span>
                <span class="caption z-muted">
                  Startet konfigurierte MCP-Server kurz an, führt <span class="z-mono">initialize</span> &amp; <span class="z-mono">tools/list</span> aus und misst die Antwortzeit.
                </span>
              </div>

              @if (probeError(); as pErr) {
                <z-alert status="danger" icon="error" title="MCP-Probing fehlgeschlagen">
                  {{ pErr }}
                </z-alert>
              }

              @if (probingMcp() && probeResults().length === 0) {
                <p class="body-sm z-muted" style="margin: 0;">
                  Führe Live-JSON-RPC-Handshake gegen konfigurierte MCP-Server aus…
                </p>
              } @else if (probeResults().length === 0) {
                <p class="body-sm z-muted" style="margin: 0;">
                  Noch kein Live-Check durchgeführt. Klicke oben auf „Konfigurierte MCP-Server live testen“, um Erreichbarkeit, Latenz, Protokollversion und verfügbare Tools zu prüfen.
                </p>
              } @else {
                <div class="es-probe-grid">
                  @for (probe of probeResults(); track probe.id) {
                    <article
                      class="es-probe-card"
                      [class.es-probe-card--ok]="probe.ok"
                      [class.es-probe-card--err]="!probe.ok"
                    >
                      <div class="es-row-between">
                        <div class="z-cluster">
                          <span class="title-sm">{{ probe.name || probe.id }}</span>
                          @if (probe.id && probe.name && probe.id !== probe.name) {
                            <span class="mono-sm z-subtle">{{ probe.id }}</span>
                          }
                        </div>

                        <div class="z-cluster">
                          <z-badge [status]="probe.ok ? 'success' : 'danger'" [dot]="true">
                            {{ probe.ok ? 'OK' : 'Fehler' }}
                          </z-badge>
                          <z-badge status="neutral">{{ formatNumber(probe.latencyMs) }}&nbsp;ms</z-badge>
                        </div>
                      </div>

                      <div class="z-cluster">
                        @if (probe.protocolVersion) {
                          <z-badge status="info">MCP {{ probe.protocolVersion }}</z-badge>
                        }
                        @if (probe.serverName) {
                          <z-badge status="neutral">
                            {{ probe.serverName }}{{ probe.serverVersion ? ' v' + probe.serverVersion : '' }}
                          </z-badge>
                        }
                        <z-badge [status]="probe.toolCount > 0 ? 'success' : 'neutral'">
                          {{ formatNumber(probe.toolCount) }} Tools entdeckt
                        </z-badge>
                      </div>

                      <pre class="es-cmd-line mono-sm">{{ formatProbeCommand(probe) }}</pre>

                      @if (probe.error) {
                        <z-alert status="danger" icon="error" title="Handshake-Fehler">
                          {{ probe.error }}
                        </z-alert>
                      }

                      @if ((probe.tools ?? []).length > 0) {
                        <z-disclosure
                          title="Entdeckte Tools anzeigen"
                          [summary]="formatNumber(probe.tools.length) + '\u00a0Tools'"
                        >
                          <div class="es-chip-list" style="padding-top: var(--space-2);">
                            @for (toolName of probe.tools; track toolName) {
                              <z-badge status="neutral">{{ toolName }}</z-badge>
                            }
                          </div>
                        </z-disclosure>
                      }
                    </article>
                  }
                </div>
              }
            </div>

            <hr class="ops-divider" />

            <!-- Interaktiver MCP Tool-Playground -->
            <div class="es-playground-box">
              <div class="es-section-heading">
                <div class="z-cluster">
                  <z-icon name="terminal" size="sm" />
                  <span class="title-sm">Interaktiver MCP Tool-Playground</span>
                  @if (mcpTools().length > 0) {
                    <z-badge status="info" [dot]="true">{{ mcpTools().length }} Tools bereit</z-badge>
                  }
                </div>

                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [loading]="loadingMcpInfo()"
                  (click)="loadMcpTools()"
                >
                  <z-icon name="refresh" size="sm" />
                  Tool-Liste laden
                </button>
              </div>

              @if (mcpTools().length === 0 && !loadingMcpInfo()) {
                <p class="body-sm z-muted" style="margin: 0;">
                  Keine nativen Zenit-Ops-MCP-Tools geladen. Klicke auf „Tool-Liste laden“, um den aktuellen Tool-Katalog abzurufen.
                </p>
              } @else {
                <div class="ops-grid-2">
                  <z-field
                    label="Natives Zenit Ops MCP-Tool auswählen"
                    for="es-playground-tool"
                    [hint]="selectedPlaygroundToolInfo()?.description || 'Wähle eines der nativen MCP-Tools für einen Live-Test im aktuellen Workspace.'"
                  >
                    <z-select size="sm">
                      <select
                        id="es-playground-tool"
                        name="playgroundTool"
                        [ngModel]="selectedPlaygroundTool()"
                        (ngModelChange)="onPlaygroundToolChange($event)"
                      >
                        @for (tool of mcpTools(); track tool.name) {
                          <option [value]="tool.name">
                            {{ tool.name }} [{{ tool.category }}]
                          </option>
                        }
                      </select>
                    </z-select>
                  </z-field>

                  <div class="z-stack" style="gap: var(--space-2); align-content: end;">
                    @if (selectedPlaygroundToolInfo(); as info) {
                      <div class="z-cluster">
                        <z-badge status="info">{{ info.category }}</z-badge>
                        <span class="mono-sm z-subtle">{{ info.name }}</span>
                      </div>
                    }
                    <div class="z-cluster">
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        [loading]="runningPlaygroundTool()"
                        [disabled]="!selectedPlaygroundTool()"
                        (click)="runPlaygroundTool()"
                      >
                        <z-icon name="play_arrow" size="sm" />
                        Tool ausführen
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="!selectedPlaygroundTool()"
                        (click)="resetPlaygroundArgs()"
                      >
                        Standard-JSON einsetzen
                      </button>
                    </div>
                  </div>
                </div>

                <z-field
                  label="JSON-Argumente"
                  for="es-playground-args"
                  hint="Gültiges JSON-Objekt für den Tool-Aufruf (z. B. {} oder tool-spezifische Parameter)."
                >
                  <textarea
                    zInput
                    class="es-mono-textarea"
                    id="es-playground-args"
                    name="playgroundArgs"
                    rows="4"
                    [ngModel]="playgroundArgsJson()"
                    (ngModelChange)="playgroundArgsJson.set($event)"
                    placeholder="{}"
                  ></textarea>
                </z-field>

                @if (playgroundError(); as pgErr) {
                  <z-alert status="danger" icon="error" title="Tool-Aufruf fehlgeschlagen">
                    {{ pgErr }}
                  </z-alert>
                }

                @if (playgroundResult(); as pgRes) {
                  <div class="es-playground-out">
                    <div class="es-row-between">
                      <div class="z-cluster">
                        <z-badge [status]="pgRes.ok ? 'success' : 'danger'" [dot]="true">
                          {{ pgRes.ok ? 'OK' : 'Fehler' }}
                        </z-badge>
                        <span class="mono-sm">{{ pgRes.tool }}</span>
                        <z-badge status="neutral">{{ formatNumber(pgRes.durationMs) }}&nbsp;ms</z-badge>
                      </div>

                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="copyText(formatToolOutput(pgRes.output), pgRes.tool + ' Ausgabe')"
                      >
                        <z-icon name="content_copy" size="sm" />
                        Ausgabe kopieren
                      </button>
                    </div>

                    @if (pgRes.error) {
                      <z-alert status="danger" icon="error" title="Fehlerantwort">
                        {{ pgRes.error }}
                      </z-alert>
                    }

                    <pre class="ops-code-box mono-sm es-wrap-code">{{ formatToolOutput(pgRes.output) }}</pre>
                  </div>
                }
              }
            </div>
          </div>
        </z-panel>
      }
    </div>
  `,
})
export class EnvSetupComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);
  readonly state = inject(WorkstationStateService);

  readonly effortOptions = EFFORT_OPTIONS;

  // Step 1: Stack & Analysis State
  readonly analyzing = signal(false);
  readonly analyzeError = signal('');
  readonly analyzeResult = signal<EnvArchAnalyzeResult | null>(null);
  readonly selectedStacks = signal<string[]>([]);
  readonly projectHint = signal('');
  readonly devServerUrl = signal('');
  private devUrlTouched = false;

  // Step 2: MCP Servers & Clients State
  readonly selectedMcpIds = signal<string[]>([]);
  readonly customMcps = signal<MCPServerSpec[]>([]);
  readonly selectedClientIds = signal<string[]>([]);
  readonly loadingMcpPreview = signal(false);
  readonly mcpPreviewFiles = signal<PlannedFile[]>([]);

  // Custom MCP Form Inputs
  customMcpId = '';
  customMcpName = '';
  customMcpCommand = '';
  customMcpArgs = '';

  // Step 3: Provisioning Options
  readonly buildCodeGraph = signal(true);
  readonly seedMemory = signal(true);
  readonly applyPolicyPreset = signal(true);
  readonly installGitHook = signal(false);

  // Step 4: Execution & AI Architect State
  readonly aiGoal = signal('');
  readonly aiProvider = signal('');
  readonly aiModel = signal('');
  readonly aiEffort = signal('high');
  readonly applying = signal(false);
  readonly launchingAI = signal(false);
  readonly applyError = signal('');
  readonly applyResult = signal<EnvArchApplyResult | null>(null);

  // .agent/ Auto-Migration State
  readonly migratingDryRun = signal(false);
  readonly migratingApply = signal(false);
  readonly migrationError = signal('');
  readonly migrationResult = signal<AgentMigrationResult | null>(null);

  // Live MCP Prober & Tool-Playground State
  readonly probingMcp = signal(false);
  readonly probeError = signal('');
  readonly probeResults = signal<MCPProbeResult[]>([]);
  readonly loadingMcpInfo = signal(false);
  readonly mcpInfo = signal<MCPInfo | null>(null);
  readonly selectedPlaygroundTool = signal('');
  readonly playgroundArgsJson = signal('{}');
  readonly runningPlaygroundTool = signal(false);
  readonly playgroundError = signal('');
  readonly playgroundResult = signal<MCPToolCallResult | null>(null);

  private lastWorkspaceId = '';
  private analyzeEpoch = 0;
  private mcpInfoEpoch = 0;
  private providerDefaultsInitialized = false;

  private readonly numberFmt = new Intl.NumberFormat('de-DE');

  // Derived View Signals
  readonly detectedTechs = computed<DetectedTech[]>(
    () => this.analyzeResult()?.profile?.techs ?? [],
  );

  readonly profileLayers = computed(() => this.analyzeResult()?.profile?.layers ?? []);

  readonly stackPresets = computed<EnvStackPreset[]>(
    () => this.analyzeResult()?.stackPresets ?? [],
  );

  readonly recommendedMcps = computed<MCPServerSpec[]>(
    () => this.analyzeResult()?.recommendedMcps ?? [],
  );

  readonly allMcps = computed<MCPServerSpec[]>(() => {
    const rec = this.recommendedMcps();
    const recIds = new Set(rec.map((m) => m.id));
    const extras = this.customMcps().filter((m) => !recIds.has(m.id));
    return [...rec, ...extras];
  });

  readonly availableClients = computed<MCPClientTarget[]>(
    () => this.analyzeResult()?.availableClients ?? [],
  );

  readonly recommendedRules = computed<string[]>(
    () => this.analyzeResult()?.recommendedRules ?? [],
  );

  readonly recommendedAgents = computed<string[]>(
    () => this.analyzeResult()?.recommendedAgents ?? [],
  );

  readonly allPreviewFiles = computed<PlannedFile[]>(() => {
    const planned = this.analyzeResult()?.plannedFiles ?? [];
    const mcpFiles = this.mcpPreviewFiles();
    if (mcpFiles.length === 0) return planned;

    const byPath = new Map<string, PlannedFile>();
    for (const f of planned) {
      byPath.set(f.path, f);
    }
    for (const f of mcpFiles) {
      byPath.set(f.path, f);
    }
    return Array.from(byPath.values());
  });

  readonly availableProviders = computed<ProviderStatus[]>(() => this.state.providers());

  readonly probeOkCount = computed<number>(
    () => this.probeResults().filter((r) => r.ok).length,
  );

  readonly probeErrorCount = computed<number>(
    () => this.probeResults().filter((r) => !r.ok).length,
  );

  readonly mcpTools = computed<MCPToolInfo[]>(() => this.mcpInfo()?.tools ?? []);

  readonly selectedPlaygroundToolInfo = computed<MCPToolInfo | null>(() => {
    const name = this.selectedPlaygroundTool();
    if (!name) return null;
    return this.mcpTools().find((t) => t.name === name) ?? null;
  });

  readonly activeModelOptions = computed<ModelOption[]>(() => {
    const selectedProv =
      this.aiProvider() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider();
    const match = this.state.providers().find((p) => p.id === selectedProv);
    const list = [...(match?.models ?? [])];

    if (selectedProv === 'antigravity' && !list.some((m) => m.id === 'gemini-4-neon')) {
      list.unshift({ id: 'gemini-4-neon', label: 'Gemini 4 Neon' });
    }
    if (list.length > 0) return list;

    const seen = new Set<string>();
    const fallback: ModelOption[] = [];
    for (const p of this.state.providers()) {
      for (const m of p.models ?? []) {
        if (!seen.has(m.id)) {
          seen.add(m.id);
          fallback.push(m);
        }
      }
    }
    return fallback;
  });

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;

      untracked(() => {
        this.analyzeResult.set(null);
        this.analyzeError.set('');
        this.selectedStacks.set([]);
        this.projectHint.set('');
        this.devServerUrl.set('');
        this.devUrlTouched = false;
        this.selectedMcpIds.set([]);
        this.customMcps.set([]);
        this.selectedClientIds.set([]);
        this.mcpPreviewFiles.set([]);
        this.applyResult.set(null);
        this.applyError.set('');
        this.migrationResult.set(null);
        this.migrationError.set('');
        this.aiGoal.set('');
        this.probeResults.set([]);
        this.probeError.set('');
        this.playgroundResult.set(null);
        this.playgroundError.set('');

        if (ws) {
          void this.analyze(true);
          void this.loadMcpTools();
        }
      });
    });

    effect(() => {
      const providers = this.state.providers();
      if (this.providerDefaultsInitialized || providers.length === 0) return;

      untracked(() => {
        this.providerDefaultsInitialized = true;
        const antigravity = providers.find((p) => p.id === 'antigravity');
        if (antigravity) {
          this.aiProvider.set('antigravity');
          const hasNeon = (antigravity.models ?? []).some((m) => m.id === 'gemini-4-neon');
          this.aiModel.set(hasNeon ? 'gemini-4-neon' : antigravity.models?.[0]?.id || 'gemini-4-neon');
          this.aiEffort.set('high');
        }
      });
    });
  }

  // --- .agent/ Auto-Migration Actions ---

  async runAgentMigration(dryRun: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    if (dryRun) {
      this.migratingDryRun.set(true);
    } else {
      this.migratingApply.set(true);
    }
    this.migrationError.set('');

    try {
      const res = await this.api.migrateWorkspaceAgentDir(ws.id, {
        dryRun,
        includeClaude: true,
        removeEmptyLegacy: true,
      });
      if (this.state.selectedWorkspace()?.id !== ws.id) return;
      const normalized: AgentMigrationResult = {
        ...res,
        migrated: res.migrated ?? [],
        merged: res.merged ?? [],
        claudeImported: res.claudeImported ?? [],
        skipped: res.skipped ?? [],
        removedLegacy: res.removedLegacy ?? [],
      };
      this.migrationResult.set(normalized);
      if (dryRun) {
        this.toast.success(normalized.summary || 'Dry-Run Vorschau erstellt.');
      } else {
        await this.state.refreshWorkspaces();
        await this.analyze(true);
        this.toast.success(normalized.summary || 'Migration auf .agent/ abgeschlossen.');
      }
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== ws.id) return;
      const msg = this.extractError(err, 'Migration auf .agent/ fehlgeschlagen.');
      this.migrationError.set(msg);
      this.toast.error(msg);
    } finally {
      if (dryRun) {
        this.migratingDryRun.set(false);
      } else {
        this.migratingApply.set(false);
      }
    }
  }

  // --- Step 1 Actions ---

  async analyze(isInitial = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = ++this.analyzeEpoch;
    this.analyzing.set(true);
    this.analyzeError.set('');

    const payload = isInitial
      ? {}
      : {
          projectHint: this.projectHint().trim() || undefined,
          selectedStacks: this.selectedStacks().length > 0 ? this.selectedStacks() : undefined,
          devServerUrl: this.devServerUrl().trim() || undefined,
        };

    try {
      const res = await this.api.analyzeEnvArch(ws.id, payload);
      if (epoch !== this.analyzeEpoch) return;

      this.analyzeResult.set(res);
      this.mcpPreviewFiles.set([]);

      if (isInitial) {
        this.selectedStacks.set([...(res.profile?.selectedStacks ?? [])]);
        this.devServerUrl.set(res.profile?.devServerUrl ?? '');
        this.selectedMcpIds.set(
          (res.recommendedMcps ?? [])
            .filter((m) => m.selectedByDefault)
            .map((m) => m.id),
        );
        this.selectedClientIds.set(
          (res.availableClients ?? [])
            .filter((c) => c.safeDefault)
            .map((c) => c.id),
        );
      } else {
        if (!this.devUrlTouched && res.profile?.devServerUrl) {
          this.devServerUrl.set(res.profile.devServerUrl);
        }
        const defaultMcpIds = (res.recommendedMcps ?? [])
          .filter((m) => m.selectedByDefault)
          .map((m) => m.id);
        const customIds = this.customMcps().map((m) => m.id);
        this.selectedMcpIds.set(Array.from(new Set([...defaultMcpIds, ...customIds])));

        if (this.selectedClientIds().length === 0) {
          this.selectedClientIds.set(
            (res.availableClients ?? [])
              .filter((c) => c.safeDefault)
              .map((c) => c.id),
          );
        }
      }
    } catch (err: unknown) {
      if (epoch !== this.analyzeEpoch) return;
      const msg = this.extractError(err, 'Analyse des Projekts fehlgeschlagen.');
      this.analyzeError.set(msg);
      this.toast.error(msg);
    } finally {
      if (epoch === this.analyzeEpoch) {
        this.analyzing.set(false);
      }
    }
  }

  isStackSelected(stackId: string): boolean {
    return this.selectedStacks().includes(stackId);
  }

  toggleStack(stackId: string): void {
    const prev = this.selectedStacks();
    const next = prev.includes(stackId)
      ? prev.filter((id) => id !== stackId)
      : [...prev, stackId];
    this.selectedStacks.set(next);
    void this.analyze(false);
  }

  clearSelectedStacks(): void {
    this.selectedStacks.set([]);
    void this.analyze(false);
  }

  onDevServerUrlInput(value: string): void {
    this.devUrlTouched = true;
    this.devServerUrl.set(value);
  }

  // --- Step 2 Actions ---

  isMcpSelected(mcpId: string): boolean {
    return this.selectedMcpIds().includes(mcpId);
  }

  toggleMcp(mcpId: string, checked: boolean): void {
    this.selectedMcpIds.update((list) => {
      if (checked) {
        return list.includes(mcpId) ? list : [...list, mcpId];
      }
      return list.filter((id) => id !== mcpId);
    });
  }

  isCustomMcp(mcpId: string): boolean {
    return this.customMcps().some((m) => m.id === mcpId);
  }

  addCustomMcp(): void {
    const id = this.customMcpId.trim().replace(/\s+/g, '-').toLowerCase();
    const name = this.customMcpName.trim();
    const command = this.customMcpCommand.trim();
    const args = this.customMcpArgs
      .trim()
      .split(/\s+/)
      .filter((part) => part.length > 0);

    if (!id || !name || !command) {
      this.toast.warning('Bitte mindestens Server-ID, Anzeigename und Befehl angeben.');
      return;
    }

    if (this.allMcps().some((m) => m.id === id)) {
      this.toast.warning(`Ein MCP-Server mit der ID „${id}“ existiert bereits.`);
      return;
    }

    const spec: MCPServerSpec = {
      id,
      name,
      category: 'custom',
      description: 'Benutzerdefinierter MCP-Server',
      reason: 'Manuell im KI-Umgebungs-Architekten hinzugefügt.',
      transport: 'stdio',
      command,
      args,
      selectedByDefault: true,
    };

    this.customMcps.update((list) => [...list, spec]);
    this.selectedMcpIds.update((list) => (list.includes(id) ? list : [...list, id]));

    this.customMcpId = '';
    this.customMcpName = '';
    this.customMcpCommand = '';
    this.customMcpArgs = '';
    this.toast.success(`Eigener MCP-Server „${name}“ hinzugefügt.`);
  }

  removeCustomMcp(mcpId: string): void {
    this.customMcps.update((list) => list.filter((m) => m.id !== mcpId));
    this.selectedMcpIds.update((list) => list.filter((id) => id !== mcpId));
  }

  isClientSelected(clientId: string): boolean {
    return this.selectedClientIds().includes(clientId);
  }

  toggleClient(clientId: string, checked: boolean): void {
    this.selectedClientIds.update((list) => {
      if (checked) {
        return list.includes(clientId) ? list : [...list, clientId];
      }
      return list.filter((id) => id !== clientId);
    });
  }

  async loadMcpPreview(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingMcpPreview.set(true);
    try {
      const res = await this.api.previewEnvArchMCP(ws.id, {
        selectedMcpIds: this.selectedMcpIds(),
        customMcps: this.customMcps().length > 0 ? this.customMcps() : undefined,
        targetClients: this.selectedClientIds(),
        selectedStacks: this.selectedStacks().length > 0 ? this.selectedStacks() : undefined,
        projectHint: this.projectHint().trim() || undefined,
      });
      const files = res.files ?? [];
      this.mcpPreviewFiles.set(files);
      this.toast.success(`MCP-Konfig-Vorschau geladen (${files.length} Dateien).`);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'MCP-Konfig-Vorschau konnte nicht geladen werden.'));
    } finally {
      this.loadingMcpPreview.set(false);
    }
  }

  // --- Step 4 Actions ---

  onProviderChange(providerId: string): void {
    this.aiProvider.set(providerId);
    if (providerId === 'antigravity') {
      const match = this.state.providers().find((p) => p.id === 'antigravity');
      const hasNeon = (match?.models ?? []).some((m) => m.id === 'gemini-4-neon');
      this.aiModel.set(hasNeon ? 'gemini-4-neon' : match?.models?.[0]?.id || 'gemini-4-neon');
    } else {
      this.aiModel.set('');
    }
  }

  private buildApplyPayload(): EnvArchApplyRequest {
    return {
      projectHint: this.projectHint().trim() || undefined,
      selectedStacks: this.selectedStacks().length > 0 ? this.selectedStacks() : undefined,
      devServerUrl: this.devServerUrl().trim() || undefined,
      selectedMcpIds: this.selectedMcpIds(),
      customMcps: this.customMcps().length > 0 ? this.customMcps() : undefined,
      targetClients: this.selectedClientIds(),
      buildCodeGraph: this.buildCodeGraph(),
      installGitHook: this.installGitHook(),
      seedMemory: this.seedMemory(),
      applyPolicyPreset: this.applyPolicyPreset(),
      dryRun: false,
    };
  }

  async applySetup(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.applying.set(true);
    this.applyError.set('');
    try {
      const res = await this.api.applyEnvArch(ws.id, this.buildApplyPayload());
      this.applyResult.set(res);
      this.toast.success(
        `Umgebung eingerichtet — Readiness Score ${res.readinessScore}\u00a0% (Note ${res.readinessGrade}).`,
      );
      void this.state.refreshWorkspaces();
      void this.analyze(false);
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Einrichtung der Umgebung fehlgeschlagen.');
      this.applyError.set(msg);
      this.toast.error(msg);
    } finally {
      this.applying.set(false);
    }
  }

  async launchAIArchitect(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.launchingAI.set(true);
    this.applyError.set('');
    try {
      const res = await this.api.launchAIEnvSetup(ws.id, {
        ...this.buildApplyPayload(),
        goal: this.aiGoal().trim() || undefined,
        provider: this.aiProvider().trim() || undefined,
        model: this.aiModel().trim() || undefined,
        effort: this.aiEffort().trim() || undefined,
      });
      if (res.apply) {
        this.applyResult.set(res.apply);
      }
      this.toast.success(
        `Grund-Setup fertig & autonomer KI-Architekt gestartet (${res.job.provider}${res.job.model ? ' · ' + res.job.model : ''}).`,
      );
      void this.state.refreshWorkspaces();
      void this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Autonomer KI-Architekt konnte nicht gestartet werden.');
      this.applyError.set(msg);
      this.toast.error(msg);
    } finally {
      this.launchingAI.set(false);
    }
  }

  // --- Live MCP Prober & Tool-Playground Actions ---

  async loadMcpTools(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = ++this.mcpInfoEpoch;
    this.loadingMcpInfo.set(true);
    try {
      const info = await this.api.getMCPInfo(ws.id);
      if (epoch !== this.mcpInfoEpoch) return;

      this.mcpInfo.set(info);
      const tools = info.tools ?? [];
      const current = this.selectedPlaygroundTool();
      if (tools.length > 0 && !tools.some((t) => t.name === current)) {
        const firstTool = tools[0].name;
        this.selectedPlaygroundTool.set(firstTool);
        this.playgroundArgsJson.set(MCP_TOOL_DEFAULT_ARGS[firstTool] ?? '{}');
      }
    } catch (err: unknown) {
      if (epoch !== this.mcpInfoEpoch) return;
      this.toast.error(this.extractError(err, 'MCP-Tool-Katalog konnte nicht geladen werden.'));
    } finally {
      if (epoch === this.mcpInfoEpoch) {
        this.loadingMcpInfo.set(false);
      }
    }
  }

  async runMcpProbe(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.probingMcp.set(true);
    this.probeError.set('');
    try {
      let res = await this.api.probeMCPServers(ws.id, {});
      if (res.requiresConfirmation) {
        // The confirm dialog renders the body as one line of text, so the list is numbered inline.
        const commands = res.commands ?? [];
        const sources = [...new Set(commands.map((c) => c.source))].join(', ');
        const lines = commands.map((c, i) => {
          const env = c.envKeys.length ? ` (Env: ${c.envKeys.join(', ')})` : '';
          return `(${i + 1}) ${c.id}: „${[c.command, ...c.args].join(' ')}“${env}`;
        });
        const confirmed = await firstValueFrom(
          this.dialog.confirm({
            title: 'Befehle aus der Workspace-Konfiguration ausführen?',
            body: `Der Live-Handshake startet ${lines.length} Befehl(e) aus ${sources} als lokale Prozesse — nur bestätigen, wenn du dieser Konfiguration vertraust. ${lines.join('; ')}.`,
            confirmLabel: 'Ausführen',
            cancelLabel: 'Abbrechen',
            danger: true,
          }),
        );
        if (!confirmed) return;
        res = await this.api.probeMCPServers(ws.id, { confirm: true });
      }
      const results = res.results ?? [];
      this.probeResults.set(results);
      const okCount = results.filter((r) => r.ok).length;
      if (results.length === 0) {
        this.toast.warning('Keine konfigurierten MCP-Server für diesen Workspace gefunden.');
      } else if (okCount === results.length) {
        this.toast.success(`Alle ${okCount} MCP-Server haben den Live-Handshake bestanden.`);
      } else {
        this.toast.warning(`${okCount} von ${results.length} MCP-Servern erreichbar.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Live-MCP-Check fehlgeschlagen.');
      this.probeError.set(msg);
      this.toast.error(msg);
    } finally {
      this.probingMcp.set(false);
    }
  }

  onPlaygroundToolChange(toolName: string): void {
    this.selectedPlaygroundTool.set(toolName);
    this.playgroundArgsJson.set(MCP_TOOL_DEFAULT_ARGS[toolName] ?? '{}');
    this.playgroundError.set('');
  }

  resetPlaygroundArgs(): void {
    const tool = this.selectedPlaygroundTool();
    if (!tool) return;
    this.playgroundArgsJson.set(MCP_TOOL_DEFAULT_ARGS[tool] ?? '{}');
    this.playgroundError.set('');
  }

  async runPlaygroundTool(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const tool = this.selectedPlaygroundTool();
    if (!ws || !tool) return;

    let parsedArgs: Record<string, unknown> = {};
    const rawJson = this.playgroundArgsJson().trim();
    if (rawJson) {
      try {
        const parsed: unknown = JSON.parse(rawJson);
        if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
          this.playgroundError.set('JSON-Argumente müssen ein JSON-Objekt sein (z. B. {"query": "server"}).');
          return;
        }
        parsedArgs = parsed as Record<string, unknown>;
      } catch (parseErr: unknown) {
        const detail = parseErr instanceof Error ? parseErr.message : 'Ungültige JSON-Syntax';
        this.playgroundError.set(`Ungültiges JSON in den Argumenten: ${detail}`);
        return;
      }
    }

    this.runningPlaygroundTool.set(true);
    this.playgroundError.set('');
    try {
      const result = await this.api.callMCPTool(ws.id, { tool, args: parsedArgs });
      this.playgroundResult.set(result);
      if (result.ok) {
        this.toast.success(`${tool} in ${this.formatNumber(result.durationMs)}\u00a0ms ausgeführt.`);
      } else {
        this.toast.warning(`${tool} meldete einen Fehler.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Ausführung von ${tool} fehlgeschlagen.`);
      this.playgroundError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningPlaygroundTool.set(false);
    }
  }

  formatProbeCommand(probe: MCPProbeResult): string {
    const args = (probe.args ?? []).join(' ');
    return args ? `${probe.command} ${args}` : probe.command;
  }

  formatToolOutput(output: unknown): string {
    if (output === null || output === undefined) return 'null';
    if (typeof output === 'string') return output;
    try {
      return JSON.stringify(output, null, 2);
    } catch {
      return String(output);
    }
  }

  // --- Formatting & Display Helpers ---

  formatMcpCommand(m: MCPServerSpec): string {
    if (m.transport === 'http' && m.url) {
      return `HTTP ${m.url}`;
    }
    const args = (m.args ?? []).join(' ');
    return args ? `${m.command} ${args}` : m.command;
  }

  confidenceBadgeStatus(confidence: DetectedTech['confidence']): ZBadgeStatus {
    if (confidence === 'high') return 'success';
    if (confidence === 'user_override') return 'info';
    return 'warning';
  }

  confidenceLabel(confidence: DetectedTech['confidence']): string {
    if (confidence === 'high') return 'Sicher';
    if (confidence === 'user_override') return 'Manuell';
    return 'Vermutet';
  }

  techCategoryLabel(category: string): string {
    switch (category) {
      case 'language':
        return 'Sprache';
      case 'framework':
        return 'Framework';
      case 'database':
        return 'Datenbank';
      case 'devops':
        return 'DevOps';
      case 'testing':
        return 'Tests';
      case 'design_system':
        return 'UI-System';
      default:
        return category || 'Stack';
    }
  }

  fileActionBadgeStatus(action: PlannedFile['action']): ZBadgeStatus {
    switch (action) {
      case 'create':
        return 'success';
      case 'merge':
        return 'info';
      case 'update':
        return 'warning';
      default:
        return 'neutral';
    }
  }

  fileActionLabel(action: PlannedFile['action']): string {
    switch (action) {
      case 'create':
        return 'Neu';
      case 'merge':
        return 'Merge';
      case 'update':
        return 'Update';
      default:
        return 'Übersprungen';
    }
  }

  previewLineSummary(preview: string): string {
    const lines = preview.split('\n').length;
    return `${this.formatNumber(lines)}\u00a0Zeilen`;
  }

  formatNumber(value: number): string {
    return this.numberFmt.format(Number.isFinite(value) ? value : 0);
  }

  formatTimestamp(iso?: string): string {
    if (!iso) return '—';
    const dt = new Date(iso);
    if (Number.isNaN(dt.getTime())) return iso;
    return dt.toLocaleString('de-DE', {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  async copyText(text: string, label: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.error('Konnte nicht in die Zwischenablage kopieren.');
    }
  }

  private extractError(err: unknown, fallback: string): string {
    if (typeof err === 'object' && err !== null) {
      const record = err as Record<string, unknown>;
      const nested = record['error'];
      if (typeof nested === 'object' && nested !== null) {
        const msg = (nested as Record<string, unknown>)['error'] ?? (nested as Record<string, unknown>)['message'];
        if (typeof msg === 'string' && msg.trim()) return msg;
      }
      if (typeof nested === 'string' && nested.trim()) return nested;
      if (typeof record['message'] === 'string' && record['message'].trim()) {
        return record['message'];
      }
    }
    return fallback;
  }
}
