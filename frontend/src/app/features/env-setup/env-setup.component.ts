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
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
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
  DetectedTech,
  EnvArchAnalyzeResult,
  EnvArchApplyRequest,
  EnvArchApplyResult,
  EnvStackPreset,
  MCPClientTarget,
  MCPServerSpec,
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
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="KI-Umgebungs-Architekt"
        sub="Automatische Stack-Erkennung, passende MCP-Server, maßgeschneiderter Kontext, Regeln &amp; Subagents — per 1-Klick oder autonom per KI"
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

        <z-alert
          status="info"
          icon="verified_user"
          title="Schutzgarantie für bestehende Claude-Konfigurationen"
        >
          {{ claudeProtectedMessage() }}
        </z-alert>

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
                    placeholder="z. B. Angular 22 SaaS-Frontend mit zenit-ui, Go REST API, PostgreSQL und Docker"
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
      }
    </div>
  `,
})
export class EnvSetupComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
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

  private lastWorkspaceId = '';
  private analyzeEpoch = 0;
  private providerDefaultsInitialized = false;

  private readonly numberFmt = new Intl.NumberFormat('de-DE');

  // Derived View Signals
  readonly claudeProtectedMessage = computed<string>(
    () =>
      this.analyzeResult()?.claudeProtectedMsg ||
      '.claude/ und CLAUDE.md bleiben zu 100 % geschützt und werden vom KI-Umgebungs-Architekten niemals verändert.',
  );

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
        this.aiGoal.set('');

        if (ws) {
          void this.analyze(true);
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
