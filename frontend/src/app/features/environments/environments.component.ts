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
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZDialog,
  ZDisclosure,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { EnvironmentsApiService } from '../../core/environments-api.service';
import {
  DBAccessMode,
  DBQueryResult,
  DBTableInfo,
  EnvBrowserTestResult,
  EnvCredential,
  EnvDatabaseConfig,
  EnvHealthProbeResult,
  EnvKind,
  EnvKnowledgeCategory,
  EnvKnowledgeEntry,
  EnvPodLogsResult,
  EnvResourceLink,
  EnvResourceLinkKind,
  EnvSQLSnippet,
  Environment,
  EnvironmentInput,
  EnvironmentK8sSnapshot,
} from '../../core/environments.models';
import { K8sOverview, LayerConfig, SSHHost } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';

type StudioTab = 'overview' | 'k8s' | 'browser' | 'database' | 'knowledge';

const KIND_LABELS: Record<EnvKind, string> = {
  prod: 'PROD',
  staging: 'STAGING',
  dev: 'DEV',
  qa: 'QA',
  custom: 'CUSTOM',
};

const DB_ACCESS_LABELS: Record<DBAccessMode, string> = {
  direct: 'Direct',
  ssh_tunnel: 'SSH-Tunnel',
  ssh_k8s_exec: 'K8s über SSH',
};

const LINK_KIND_LABELS: Record<string, string> = {
  repo: 'Repository',
  git_repo: 'Git-Repo',
  layer: 'Workspace-Ebene',
  ssh: 'SSH-Host',
  ssh_host: 'SSH-Host',
  k8s: 'Kubernetes',
  k8s_namespace: 'Kubernetes-Namespace',
  k8s_service: 'Kubernetes-Service',
  k8s_deployment: 'Kubernetes-Deployment',
  k8s_ingress: 'Kubernetes-Ingress',
  k8s_pod: 'Kubernetes-Pod',
  url: 'Web-URL',
  web: 'Web-URL',
  monitoring: 'Monitoring',
  database: 'Datenbank',
  db: 'Datenbank',
  postgres: 'PostgreSQL',
  environment: 'Umgebung',
  custom: 'Sonstiges',
};

const KNOWLEDGE_CATEGORIES: readonly { value: EnvKnowledgeCategory; label: string }[] = [
  { value: 'auth', label: 'Auth & Login' },
  { value: 'architecture', label: 'Architektur' },
  { value: 'database', label: 'Datenbank' },
  { value: 'testing', label: 'Testing & QA' },
  { value: 'incident', label: 'Incident & Ops' },
  { value: 'general', label: 'Allgemein' },
];

const KNOWLEDGE_CATEGORY_LABELS: Record<string, string> = {
  auth: 'Auth & Login',
  architecture: 'Architektur',
  database: 'Datenbank',
  testing: 'Testing & QA',
  incident: 'Incident & Ops',
  general: 'Allgemein',
};

function defaultDbConfig(): EnvDatabaseConfig {
  return {
    enabled: false,
    engine: 'postgres',
    accessMode: 'direct',
    sshHostId: '',
    host: 'localhost',
    port: 5432,
    database: '',
    username: 'postgres',
    password: '',
    sslMode: 'prefer',
    readOnly: true,
    kubeNamespace: '',
    kubeService: '',
    kubePodSelector: 'app=postgres',
    kubeContainer: '',
    notes: '',
  };
}

function makeClientId(prefix: string): string {
  return `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`;
}

@Component({
  selector: 'app-environments',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZEmptyAction,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZSegment,
    ZSelect,
    ZTable,
    ZTableContainer,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .env-cards-strip {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
      max-width: 100%;
      gap: var(--space-3);
      align-items: stretch;
    }

    .env-card {
      display: grid;
      grid-template-rows: auto auto 1fr;
      gap: var(--space-1);
      height: 100%;
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      text-align: left;
      cursor: pointer;
      color: inherit;
      transition:
        border-color var(--duration-fast) var(--ease-standard),
        background var(--duration-fast) var(--ease-standard),
        box-shadow var(--duration-fast) var(--ease-standard);
      min-width: 0;
    }

    .env-card:hover {
      border-color: var(--border-strong);
      background: var(--surface-raised);
    }

    .env-card--active {
      border-color: var(--accent);
      background: var(--surface-raised);
      box-shadow: 0 0 0 1px var(--accent);
    }

    .env-card__head {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      min-width: 0;
    }

    .env-card__title {
      flex: 1 1 auto;
      min-width: 0;
      font-weight: 600;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    .env-card__url {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      color: var(--text-muted);
    }

    .env-card__meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      align-self: end;
      gap: var(--space-1);
    }

    .env-card__head z-badge,
    .env-card__meta z-badge {
      flex-shrink: 0;
      white-space: nowrap;
    }

    .env-grid-2 {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
      gap: var(--space-3);
    }

    .env-grid-3 {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
      gap: var(--space-3);
    }

    .env-toggle-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
    }

    .env-textarea {
      width: 100%;
      min-height: 76px;
      padding: var(--space-2) var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      background: var(--surface-sunken, var(--surface));
      color: var(--text);
      font-family: inherit;
      font-size: var(--text-sm, 0.875rem);
      line-height: 1.45;
      resize: vertical;
      box-sizing: border-box;
    }

    .env-textarea--compact {
      min-height: 52px;
    }

    .env-textarea--mono {
      font-family: var(--font-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
      font-size: 0.8125rem;
      min-height: 120px;
    }

    .env-textarea:focus {
      outline: 2px solid var(--accent);
      outline-offset: 1px;
    }

    .env-links-grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(250px, 1fr));
      gap: var(--space-3);
    }

    .env-link-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
      min-width: 0;
    }

    .env-link-card__head {
      display: flex;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .env-link-card__target {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    .env-action-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface);
    }

    .env-action-bar__meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
    }

    .env-studio-tabs {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .env-cred-card,
    .env-kb-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
    }

    .env-cred-card__head,
    .env-kb-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .env-kb-content {
      white-space: pre-wrap;
      word-break: break-word;
      margin: 0;
      line-height: 1.5;
    }

    .env-db-layout {
      display: grid;
      grid-template-columns: minmax(220px, 280px) minmax(0, 1fr);
      gap: var(--space-4);
      align-items: start;
    }

    @media (max-width: 960px) {
      .env-db-layout {
        grid-template-columns: 1fr;
      }
    }

    .env-db-table-list {
      display: grid;
      gap: var(--space-1);
      max-height: 440px;
      overflow-y: auto;
    }

    .env-db-table-btn {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      width: 100%;
      padding: var(--space-2) var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      background: var(--surface);
      color: inherit;
      text-align: left;
      cursor: pointer;
      font-size: 0.8125rem;
    }

    .env-db-table-btn:hover {
      border-color: var(--accent);
      background: var(--surface-raised);
    }

    .env-sql-result-scroll {
      overflow-x: auto;
      max-height: 460px;
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .env-pre {
      margin: 0;
      padding: var(--space-3);
      border-radius: var(--radius-sm);
      background: var(--surface-sunken, var(--surface));
      border: 1px solid var(--border);
      font-family: var(--font-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
      font-size: 0.78rem;
      overflow-x: auto;
      white-space: pre-wrap;
      word-break: break-word;
    }

    .env-score-strip {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
      gap: var(--space-2);
    }

    .env-score-box {
      padding: var(--space-2) var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      display: grid;
      gap: 2px;
    }

    .env-filter-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .env-preset-panel {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
    }

    .env-log-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
      min-width: 0;
    }

    .env-log-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .env-log-viewer {
      max-height: 420px;
      overflow-y: auto;
      line-height: 1.45;
    }

    .env-snippet-bar {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
    }

    .env-snippet-chips {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .env-snippet-chip {
      display: inline-flex;
      align-items: center;
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      background: var(--surface);
      overflow: hidden;
      max-width: 100%;
    }

    .env-snippet-chip--custom {
      border-color: var(--accent);
    }

    .env-snippet-chip__main {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      padding: 4px 8px;
      border: 0;
      background: transparent;
      color: var(--text);
      font-size: 0.78rem;
      font-weight: 500;
      cursor: pointer;
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
      max-width: 240px;
    }

    .env-snippet-chip__main:hover {
      background: var(--surface-raised);
    }

    .env-snippet-chip__action {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      padding: 4px 6px;
      border: 0;
      border-left: 1px solid var(--border);
      background: transparent;
      color: var(--text-muted);
      cursor: pointer;
    }

    .env-snippet-chip__action:hover {
      background: var(--surface-raised);
      color: var(--text);
    }

    .env-snippet-save-form {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
    }
  `,
  template: `
    <z-page-header
      title="Environments &amp; DB Studio"
      subtitle="Umgebungen, Kubernetes-Namespaces, Browser-QA mit Login-Kontext, PostgreSQL-Studio &amp; persistentes Umgebungs-Wissen"
    >
      <div class="z-cluster">
        <button
          zBtn="secondary"
          size="sm"
          type="button"
          [disabled]="!workspaceId() || loading()"
          (click)="loadWorkspaceData()"
        >
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>
        <button
          zBtn="secondary"
          size="sm"
          type="button"
          [disabled]="!workspaceId() || creatingPreset()"
          (click)="togglePresetForm()"
        >
          <z-icon name="auto_fix_high" size="sm" />
          Prod + Dev Preset
        </button>
        <button
          zBtn="primary"
          size="sm"
          type="button"
          [disabled]="!workspaceId()"
          (click)="startCreateEnvironment()"
        >
          <z-icon name="add" size="sm" />
          Neue Umgebung
        </button>
      </div>
    </z-page-header>

    @if (!workspaceId()) {
      <z-empty-state
        icon="dns"
        title="Kein Workspace ausgewählt"
        description="Wähle oben einen Workspace aus, um Umgebungen, Kubernetes-Namespaces, Browser-Tests und Test-Datenbanken zu verwalten."
      >
        <a zBtn="primary" routerLink="/repos" zEmptyAction>Workspaces öffnen</a>
      </z-empty-state>
    } @else {
      @if (errorMsg()) {
        <z-alert status="danger" title="Fehler" icon="error">
          <div class="z-cluster" style="justify-content: space-between;">
            <span>{{ errorMsg() }}</span>
            <button zBtn="ghost" size="sm" type="button" (click)="errorMsg.set(null)">
              Schließen
            </button>
          </div>
        </z-alert>
      }

      @if (showPresetForm()) {
        <section class="env-preset-panel" aria-label="Prod + Dev Preset erstellen">
          <div class="z-cluster" style="justify-content: space-between;">
            <div class="z-stack" style="gap: 2px;">
              <span class="heading-3">Prod + Dev Preset anlegen</span>
              <span class="caption z-muted">
                Erstellt automatisch eine geschützte Produktions- und eine Entwicklungs-Umgebung mit konfigurierbaren K8s-Namespaces.
              </span>
            </div>
            <button
              zBtn="ghost"
              size="sm"
              type="button"
              (click)="showPresetForm.set(false)"
            >
              Schließen
            </button>
          </div>
          <div class="env-grid-3">
            <z-field label="Projektname (optional)" for="preset-project">
              <input
                zInput
                id="preset-project"
                type="text"
                [ngModel]="presetProjectName()"
                (ngModelChange)="presetProjectName.set($event)"
                placeholder="z. B. my-app"
              />
            </z-field>
            <z-field label="Prod Namespace" for="preset-prod-ns">
              <input
                zInput
                id="preset-prod-ns"
                type="text"
                [ngModel]="presetProdNs()"
                (ngModelChange)="presetProdNs.set($event)"
                placeholder="z. B. prod, staging, dev"
              />
            </z-field>
            <z-field label="Dev Namespace" for="preset-dev-ns">
              <input
                zInput
                id="preset-dev-ns"
                type="text"
                [ngModel]="presetDevNs()"
                (ngModelChange)="presetDevNs.set($event)"
                placeholder="z. B. prod, staging, dev"
              />
            </z-field>
            <z-field label="Prod URL (optional)" for="preset-prod-url">
              <input
                zInput
                id="preset-prod-url"
                type="url"
                [ngModel]="presetProdUrl()"
                (ngModelChange)="presetProdUrl.set($event)"
                placeholder="https://app.example.com"
              />
            </z-field>
            <z-field label="Dev URL (optional)" for="preset-dev-url">
              <input
                zInput
                id="preset-dev-url"
                type="url"
                [ngModel]="presetDevUrl()"
                (ngModelChange)="presetDevUrl.set($event)"
                placeholder="https://dev.example.com"
              />
            </z-field>
          </div>
          <div class="z-cluster">
            <button
              zBtn="primary"
              size="sm"
              type="button"
              [disabled]="creatingPreset()"
              (click)="bootstrapPreset()"
            >
              <z-icon name="rocket_launch" size="sm" />
              {{ creatingPreset() ? 'Erstelle Preset…' : 'Prod + Dev Preset jetzt erstellen' }}
            </button>
          </div>
        </section>
      }

      <!-- Environment Switcher Cards -->
      @if (environments().length === 0 && !isCreatingNew()) {
        <z-empty-state
          icon="cloud_queue"
          title="Noch keine Umgebungen konfiguriert"
          description="Lege deine erste Umgebung frei an oder starte direkt mit dem Prod + Dev Preset."
        >
          <div class="z-cluster" zEmptyAction>
            <button
              zBtn="primary"
              type="button"
              [disabled]="creatingPreset()"
              (click)="bootstrapPreset()"
            >
              <z-icon name="auto_fix_high" size="sm" />
              Prod + Dev Preset
            </button>
            <button
              zBtn="secondary"
              type="button"
              (click)="startCreateEnvironment()"
            >
              <z-icon name="add" size="sm" />
              Eigene Umgebung anlegen
            </button>
          </div>
        </z-empty-state>
      } @else {
        <section class="env-cards-strip" aria-label="Konfigurierte Umgebungen">
          @for (env of environments(); track env.id) {
            <button
              type="button"
              class="env-card"
              [class.env-card--active]="!isCreatingNew() && selectedEnvId() === env.id"
              (click)="selectEnvironment(env.id)"
            >
              <div class="env-card__head">
                <span class="env-card__title">{{ env.name }}</span>
                <z-badge [status]="kindBadgeStatus(env.kind)" [dot]="true">
                  {{ kindLabel(env.kind) }}
                </z-badge>
              </div>
              <span class="caption z-mono env-card__url">
                {{ env.baseUrl || env.slug || env.id }}
              </span>
              <div class="env-card__meta">
                @if (env.kubeNamespace) {
                  <z-badge status="neutral">ns: {{ env.kubeNamespace }}</z-badge>
                }
                @if (env.database?.enabled) {
                  <z-badge status="info">
                    DB: {{ dbAccessLabel(env.database!.accessMode) }}
                  </z-badge>
                }
                @if (env.protected) {
                  <z-badge status="warning">
                    <z-icon name="lock" size="sm" />
                    Geschützt
                  </z-badge>
                }
                @if (healthByEnv()[env.id]; as cardHealth) {
                  <z-badge
                    [status]="cardHealth.ok ? 'success' : 'danger'"
                    [dot]="true"
                    [title]="cardHealth.error || cardHealth.finalUrl || cardHealth.url"
                  >
                    {{ healthBadgeText(cardHealth) }}
                  </z-badge>
                }
              </div>
            </button>
          }

          @if (isCreatingNew()) {
            <div class="env-card env-card--active" role="status">
              <div class="env-card__head">
                <span class="env-card__title">{{ draftName() || 'Neue Umgebung' }}</span>
                <z-badge status="info" [dot]="true">NEU</z-badge>
              </div>
              <span class="caption z-muted">Noch nicht gespeichert</span>
            </div>
          }
        </section>

        <!-- Studio Tabs + Quick Actions on one clean row -->
        <div class="env-studio-tabs">
          <z-segment
            ariaLabel="Umgebungs-Studio Bereiche"
            [options]="studioTabOptions()"
            [value]="activeTab()"
            (valueChange)="onTabChange($event)"
          />
          @if (selectedEnv(); as env) {
            <div class="z-cluster">
              @if (!isCreatingNew()) {
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [disabled]="probingHealthFor() === env.id || (!env.healthUrl && !env.baseUrl)"
                  (click)="probeSelectedEnvHealth()"
                >
                  <z-icon name="monitor_heart" size="sm" />
                  {{ probingHealthFor() === env.id ? 'Prüfe…' : 'Health prüfen' }}
                </button>
              }
              @if (env.baseUrl) {
                <a
                  zBtn="ghost"
                  size="sm"
                  [href]="env.baseUrl"
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <z-icon name="open_in_new" size="sm" />
                  App öffnen
                </a>
              }
              <a zBtn="ghost" size="sm" routerLink="/kubernetes">
                <z-icon name="dns" size="sm" />
                Kubernetes
              </a>
            </div>
          }
        </div>

        <!-- TAB 1: Übersicht & Konfiguration -->
        @if (activeTab() === 'overview') {
          <z-panel
            [title]="isCreatingNew() ? 'Neue Umgebung konfigurieren' : 'Übersicht & Konfiguration'"
            headingLevel="2"
          >
            <div class="z-cluster" zPanelActions>
              @if (!isCreatingNew() && selectedEnv()) {
                <button
                  zBtn="danger"
                  size="sm"
                  type="button"
                  [disabled]="savingEnv() || deletingEnv()"
                  (click)="deleteSelectedEnvironment()"
                >
                  <z-icon name="delete" size="sm" />
                  {{ deletingEnv() ? 'Lösche…' : 'Löschen' }}
                </button>
              }
              @if (isCreatingNew()) {
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="cancelCreateEnvironment()"
                >
                  Abbrechen
                </button>
              }
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [disabled]="savingEnv() || !draftName().trim()"
                (click)="saveEnvironment()"
              >
                <z-icon name="save" size="sm" />
                {{ savingEnv() ? 'Speichere…' : (isCreatingNew() ? 'Umgebung anlegen' : 'Änderungen speichern') }}
              </button>
            </div>

            <div class="z-stack" style="gap: var(--space-4);">
              @if (!isCreatingNew()) {
                @if (selectedEnvHealth(); as health) {
                  @if (!health.ok || health.error) {
                    <z-alert status="danger">
                      <div class="z-cluster" style="justify-content: space-between;">
                        <div class="z-cluster">
                          <strong>Health-Check fehlgeschlagen</strong>
                          <z-badge status="danger">{{ healthBadgeText(health) }}</z-badge>
                        </div>
                        <span class="caption z-mono z-muted">{{ health.finalUrl || health.url }}</span>
                      </div>
                      @if (health.error) {
                        <div class="caption z-mono" style="margin-top: 4px;">{{ health.error }}</div>
                      }
                    </z-alert>
                  }
                }
              }

              <div class="env-grid-3">
                <z-field label="Name" for="env-name">
                  <input
                    zInput
                    id="env-name"
                    type="text"
                    [ngModel]="draftName()"
                    (ngModelChange)="onDraftNameChange($event)"
                    placeholder="z. B. Produktion, Dev-Cluster, Staging EU"
                  />
                </z-field>
                <z-field label="Slug (optional)" for="env-slug">
                  <input
                    zInput
                    id="env-slug"
                    type="text"
                    [ngModel]="draftSlug()"
                    (ngModelChange)="draftSlug.set($event)"
                    placeholder="z. B. prod, staging, dev"
                  />
                </z-field>
                <z-field label="Umgebungs-Typ (Kind)" for="env-kind">
                  <z-select>
                    <select
                      id="env-kind"
                      [ngModel]="draftKind()"
                      (ngModelChange)="onDraftKindChange($event)"
                    >
                      <option value="prod">Produktion (prod)</option>
                      <option value="staging">Staging (staging)</option>
                      <option value="dev">Entwicklung (dev)</option>
                      <option value="qa">QA / Testing (qa)</option>
                      <option value="custom">Benutzerdefiniert (custom)</option>
                    </select>
                  </z-select>
                </z-field>
              </div>

              <div class="env-toggle-row">
                <div class="z-stack" style="gap: 2px;">
                  <span class="body-sm" style="font-weight: 600;">
                    Produktions-Schutz (Protected)
                  </span>
                  <span class="caption z-muted">
                    Schützt vor versehentlichen Schreibzugriffen in der DB-Konsole und warnt KI-Agenten bei Änderungen.
                  </span>
                </div>
                <z-toggle
                  [checked]="draftProtected()"
                  ariaLabel="Umgebung schützen"
                  (checkedChange)="draftProtected.set($event)"
                />
              </div>

              <div class="env-grid-3">
                <z-field label="Base-URL" for="env-base-url">
                  <input
                    zInput
                    id="env-base-url"
                    type="url"
                    [ngModel]="draftBaseUrl()"
                    (ngModelChange)="draftBaseUrl.set($event)"
                    placeholder="https://dev.example.com"
                  />
                </z-field>
                <z-field label="Health-URL" for="env-health-url">
                  <input
                    zInput
                    id="env-health-url"
                    type="url"
                    [ngModel]="draftHealthUrl()"
                    (ngModelChange)="draftHealthUrl.set($event)"
                    placeholder="https://dev.example.com/healthz"
                  />
                </z-field>
                <z-field label="Login-URL" for="env-login-url">
                  <input
                    zInput
                    id="env-login-url"
                    type="url"
                    [ngModel]="draftLoginUrl()"
                    (ngModelChange)="draftLoginUrl.set($event)"
                    placeholder="https://dev.example.com/login"
                  />
                </z-field>
              </div>

              <div class="env-grid-2">
                <z-field label="Beschreibung" for="env-desc">
                  <textarea
                    id="env-desc"
                    rows="2"
                    class="env-textarea env-textarea--compact"
                    [ngModel]="draftDescription()"
                    (ngModelChange)="draftDescription.set($event)"
                    placeholder="Zweck, Cluster, Besonderheiten oder Deployment-Hinweise dieser Umgebung…"
                  ></textarea>
                </z-field>
                <z-field
                  label="Test-Routen (komma- oder zeilengetrennt)"
                  for="env-test-routes"
                >
                  <textarea
                    id="env-test-routes"
                    rows="2"
                    class="env-textarea env-textarea--compact"
                    [ngModel]="draftTestRoutesText()"
                    (ngModelChange)="draftTestRoutesText.set($event)"
                    placeholder="/&#10;/dashboard&#10;/settings"
                  ></textarea>
                </z-field>
              </div>

              <div class="env-grid-2">
                <z-field label="Kubernetes Context" for="env-k8s-ctx">
                  @if (k8sContexts().length > 0) {
                    <div class="z-stack" style="gap: var(--space-2);">
                      <z-select>
                        <select
                          id="env-k8s-ctx"
                          [ngModel]="draftKubeContext()"
                          (ngModelChange)="onKubeContextSelected($event)"
                        >
                          <option value="">Standard-Context verwenden</option>
                          @for (ctx of k8sContexts(); track ctx.name) {
                            <option [value]="ctx.name">
                              {{ ctx.name }}{{ ctx.current ? ' (aktiv)' : '' }}
                            </option>
                          }
                        </select>
                      </z-select>
                      <input
                        zInput
                        type="text"
                        [ngModel]="draftKubeContext()"
                        (ngModelChange)="draftKubeContext.set($event)"
                        placeholder="Oder Context-Namen frei eingeben"
                      />
                    </div>
                  } @else {
                    <input
                      zInput
                      id="env-k8s-ctx"
                      type="text"
                      [ngModel]="draftKubeContext()"
                      (ngModelChange)="draftKubeContext.set($event)"
                      placeholder="z. B. prod-cluster (optional)"
                    />
                  }
                </z-field>

                <z-field label="Kubernetes Namespace" for="env-k8s-ns">
                  @if (k8sNamespaces().length > 0) {
                    <div class="z-stack" style="gap: var(--space-2);">
                      <z-select>
                        <select
                          id="env-k8s-ns-select"
                          [ngModel]="draftKubeNamespace()"
                          (ngModelChange)="draftKubeNamespace.set($event)"
                        >
                          <option value="">Namespace wählen…</option>
                          @for (ns of k8sNamespaces(); track ns) {
                            <option [value]="ns">{{ ns }}</option>
                          }
                        </select>
                      </z-select>
                      <input
                        zInput
                        id="env-k8s-ns"
                        type="text"
                        [ngModel]="draftKubeNamespace()"
                        (ngModelChange)="draftKubeNamespace.set($event)"
                        placeholder="z. B. prod, staging, dev"
                      />
                    </div>
                  } @else {
                    <input
                      zInput
                      id="env-k8s-ns"
                      type="text"
                      [ngModel]="draftKubeNamespace()"
                      (ngModelChange)="draftKubeNamespace.set($event)"
                      placeholder="z. B. prod, staging, dev"
                    />
                  }
                </z-field>
              </div>
            </div>
          </z-panel>

          <!-- Verknüpfungen (Links) Panel -->
          <z-panel title="Verknüpfungen (Links)" headingLevel="2">
            <div class="z-stack" style="gap: var(--space-4);">
              <span class="caption z-muted">
                Verknüpfe Repos/Ebenen, SSH-Hosts, K8s-Services, externe URLs, Datenbanken oder verwandte Umgebungen.
              </span>

              @if (draftLinks().length === 0) {
                <span class="body-sm z-muted">Noch keine Verknüpfungen hinzugefügt.</span>
              } @else {
                <div class="env-links-grid">
                  @for (link of draftLinks(); track link.id) {
                    <div class="env-link-card">
                      <div class="env-link-card__head">
                        <div class="z-stack" style="gap: 2px; min-width: 0;">
                          <z-badge status="neutral">{{ formatLinkKind(link.kind) }}</z-badge>
                          <span class="body-sm" style="font-weight: 600;">{{ link.label }}</span>
                        </div>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          title="Verknüpfung entfernen"
                          (click)="removeLink(link.id)"
                        >
                          <z-icon name="close" size="sm" />
                        </button>
                      </div>
                      <span class="caption z-mono env-link-card__target">{{ link.target }}</span>
                      @if (link.notes) {
                        <span class="caption z-muted">{{ link.notes }}</span>
                      }
                      <div class="z-cluster">
                        @if (link.url || link.kind === 'url') {
                          <a
                            zBtn="secondary"
                            size="sm"
                            [href]="link.url || link.target"
                            target="_blank"
                            rel="noopener noreferrer"
                          >
                            <z-icon name="open_in_new" size="sm" />
                            Öffnen
                          </a>
                        } @else if (link.kind === 'ssh' || link.kind === 'ssh_host') {
                          <a zBtn="secondary" size="sm" routerLink="/ssh">
                            <z-icon name="terminal" size="sm" />
                            SSH öffnen
                          </a>
                        } @else if (link.kind === 'k8s_service' || link.kind.startsWith('k8s')) {
                          <a zBtn="secondary" size="sm" routerLink="/kubernetes">
                            <z-icon name="dns" size="sm" />
                            K8s öffnen
                          </a>
                        } @else if (link.kind === 'environment') {
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            (click)="selectEnvironmentByTarget(link.target)"
                          >
                            <z-icon name="swap_horiz" size="sm" />
                            Wechseln
                          </button>
                        }
                      </div>
                    </div>
                  }
                </div>
              }

              <z-disclosure summary="Verknüpfung hinzufügen" [open]="draftLinks().length === 0">
                <div class="z-stack" style="gap: var(--space-3); padding-top: var(--space-2);">
                  <div class="env-grid-3">
                    <z-field label="Typ" for="new-link-kind">
                      <z-select>
                        <select
                          id="new-link-kind"
                          [ngModel]="newLinkKind()"
                          (ngModelChange)="onNewLinkKindChange($event)"
                        >
                          <option value="repo">Repository / Ebene</option>
                          <option value="ssh">SSH-Host</option>
                          <option value="k8s_service">K8s Service</option>
                          <option value="url">Web-URL / Monitoring</option>
                          <option value="database">Datenbank</option>
                          <option value="environment">Andere Umgebung</option>
                          <option value="custom">Sonstiges</option>
                        </select>
                      </z-select>
                    </z-field>

                    @if (newLinkKind() === 'ssh' && sshHosts().length > 0) {
                      <z-field label="SSH-Host auswählen" for="new-link-ssh-pick">
                        <z-select>
                          <select
                            id="new-link-ssh-pick"
                            [ngModel]="newLinkTarget()"
                            (ngModelChange)="onPickSshHostForLink($event)"
                          >
                            <option value="">Host wählen…</option>
                            @for (h of sshHosts(); track h.id) {
                              <option [value]="h.id">
                                {{ h.name }} ({{ h.user }}&#64;{{ h.host }}:{{ h.port }})
                              </option>
                            }
                          </select>
                        </z-select>
                      </z-field>
                    } @else if (newLinkKind() === 'repo' && workspaceLayers().length > 0) {
                      <z-field label="Workspace-Repo / Ebene" for="new-link-layer-pick">
                        <z-select>
                          <select
                            id="new-link-layer-pick"
                            [ngModel]="newLinkTarget()"
                            (ngModelChange)="onPickLayerForLink($event)"
                          >
                            <option value="">Ebene wählen…</option>
                            @for (l of workspaceLayers(); track l.id) {
                              <option [value]="l.id">{{ l.name }} ({{ l.role }})</option>
                            }
                          </select>
                        </z-select>
                      </z-field>
                    } @else if (newLinkKind() === 'environment' && environments().length > 0) {
                      <z-field label="Ziel-Umgebung" for="new-link-env-pick">
                        <z-select>
                          <select
                            id="new-link-env-pick"
                            [ngModel]="newLinkTarget()"
                            (ngModelChange)="onPickEnvForLink($event)"
                          >
                            <option value="">Umgebung wählen…</option>
                            @for (e of environments(); track e.id) {
                              <option [value]="e.id">{{ e.name }} ({{ e.slug }})</option>
                            }
                          </select>
                        </z-select>
                      </z-field>
                    } @else {
                      <z-field label="Ziel / Identifier" for="new-link-target">
                        <input
                          zInput
                          id="new-link-target"
                          type="text"
                          [ngModel]="newLinkTarget()"
                          (ngModelChange)="newLinkTarget.set($event)"
                          placeholder="z. B. https://grafana.local oder svc/api"
                        />
                      </z-field>
                    }

                    <z-field label="Anzeigename (Label)" for="new-link-label">
                      <input
                        zInput
                        id="new-link-label"
                        type="text"
                        [ngModel]="newLinkLabel()"
                        (ngModelChange)="newLinkLabel.set($event)"
                        placeholder="z. B. Grafana Dashboard, Bastion SSH"
                      />
                    </z-field>
                  </div>

                  <div class="env-grid-2">
                    <z-field label="Klickbare URL (optional)" for="new-link-url">
                      <input
                        zInput
                        id="new-link-url"
                        type="url"
                        [ngModel]="newLinkUrl()"
                        (ngModelChange)="newLinkUrl.set($event)"
                        placeholder="https://…"
                      />
                    </z-field>
                    <z-field label="Notiz (optional)" for="new-link-notes">
                      <input
                        zInput
                        id="new-link-notes"
                        type="text"
                        [ngModel]="newLinkNotes()"
                        (ngModelChange)="newLinkNotes.set($event)"
                        placeholder="Kurzer Hinweis zur Verknüpfung"
                      />
                    </z-field>
                  </div>

                  <div class="z-cluster">
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [disabled]="!newLinkLabel().trim() || !newLinkTarget().trim()"
                      (click)="addLink()"
                    >
                      <z-icon name="add_link" size="sm" />
                      Verknüpfung hinzufügen
                    </button>
                  </div>
                </div>
              </z-disclosure>
            </div>
          </z-panel>
        }

        <!-- TAB 2: Kubernetes & Live-Daten -->
        @if (activeTab() === 'k8s') {
          @if (isCreatingNew() || !selectedEnv()) {
            <z-alert status="info">
              Speichere die Umgebung zuerst im Tab „Übersicht &amp; Konfiguration“, um Kubernetes-Live-Daten abzurufen.
            </z-alert>
          } @else {
            <z-panel title="Kubernetes &amp; Live-Daten" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <a zBtn="ghost" size="sm" routerLink="/kubernetes">
                  <z-icon name="open_in_new" size="sm" />
                  Volles K8s-Studio
                </a>
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [disabled]="loadingK8s()"
                  (click)="loadK8sSnapshot()"
                >
                  <z-icon name="cloud_sync" size="sm" />
                  {{ loadingK8s() ? 'Lade Namespace…' : 'K8s Namespace laden' }}
                </button>
              </div>

              <div class="z-stack" style="gap: var(--space-4);">
                <div class="z-cluster">
                  <z-badge status="neutral">
                    Context: {{ selectedEnv()!.kubeContext || 'default' }}
                  </z-badge>
                  <z-badge [status]="selectedEnv()!.kubeNamespace ? 'info' : 'warning'">
                    Namespace: {{ selectedEnv()!.kubeNamespace || 'nicht konfiguriert' }}
                  </z-badge>
                </div>

                @if (!selectedEnv()!.kubeNamespace) {
                  <z-alert status="warning">
                    Kein Kubernetes-Namespace für diese Umgebung gesetzt. Trage im Tab „Übersicht &amp; Konfiguration“ einen Namespace (z. B. <code>prod</code>, <code>staging</code> oder <code>dev</code>) ein.
                  </z-alert>
                }

                @if (k8sSnapshot(); as snap) {
                  @if (snap.error) {
                    <z-alert status="danger">{{ snap.error }}</z-alert>
                  }

                  <!-- Pods -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="z-cluster">
                      <span class="heading-3">Pods</span>
                      <z-badge status="neutral">{{ snap.pods.length }}</z-badge>
                    </div>
                    @if (snap.pods.length === 0) {
                      <span class="caption z-muted">Keine Pods im Namespace „{{ snap.namespace }}“ gefunden.</span>
                    } @else {
                      <z-table-container>
                        <table zTable>
                          <thead>
                            <tr>
                              <th>Name</th>
                              <th>Status</th>
                              <th>Ready</th>
                              <th>Restarts</th>
                              <th>Node</th>
                              <th>Logs</th>
                            </tr>
                          </thead>
                          <tbody>
                            @for (pod of snap.pods; track pod.name) {
                              <tr>
                                <td class="z-mono">{{ pod.name }}</td>
                                <td>
                                  <z-badge [status]="podPhaseStatus(pod.phase)" [dot]="true">
                                    {{ pod.phase }}
                                  </z-badge>
                                </td>
                                <td class="z-mono">{{ pod.ready }}</td>
                                <td class="z-mono">{{ pod.restarts }}</td>
                                <td class="caption z-muted">{{ pod.node || '—' }}</td>
                                <td>
                                  <button
                                    zBtn="ghost"
                                    size="sm"
                                    type="button"
                                    [disabled]="loadingPodLogs() && selectedPodLogName() === pod.name"
                                    (click)="loadPodLogs(pod.name)"
                                  >
                                    <z-icon name="article" size="sm" />
                                    {{ loadingPodLogs() && selectedPodLogName() === pod.name ? 'Lade…' : 'Logs' }}
                                  </button>
                                </td>
                              </tr>
                            }
                          </tbody>
                        </table>
                      </z-table-container>

                      @if (selectedPodLogName(); as logPod) {
                        <section class="env-log-card" aria-label="Pod-Logs">
                          <div class="env-log-card__head">
                            <div class="z-cluster">
                              <z-icon name="article" size="sm" />
                              <span class="body-sm z-mono" style="font-weight: 600;">{{ logPod }}</span>
                              @if (podLogs(); as pl) {
                                <z-badge status="neutral">ns: {{ pl.namespace }}</z-badge>
                                <z-badge status="info">tail: {{ pl.tail }}</z-badge>
                              }
                            </div>
                            <div class="z-cluster">
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [disabled]="loadingPodLogs()"
                                (click)="loadPodLogs(logPod)"
                              >
                                <z-icon name="refresh" size="sm" />
                                {{ loadingPodLogs() ? 'Lade…' : 'Aktualisieren' }}
                              </button>
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="closePodLogs()"
                              >
                                <z-icon name="close" size="sm" />
                                Schließen
                              </button>
                            </div>
                          </div>

                          @if (podLogsError()) {
                            <z-alert status="danger">{{ podLogsError() }}</z-alert>
                          } @else if (podLogs()?.error) {
                            <z-alert status="danger">{{ podLogs()!.error }}</z-alert>
                          }

                          @if (loadingPodLogs() && !podLogs()) {
                            <span class="caption z-muted">Lade Pod-Logs…</span>
                          } @else if (podLogs(); as pl) {
                            <pre class="env-pre env-log-viewer">{{ pl.logs || '(Keine Log-Ausgabe vorhanden)' }}</pre>
                          }
                        </section>
                      }
                    }
                  </div>

                  <!-- Deployments -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="z-cluster">
                      <span class="heading-3">Deployments</span>
                      <z-badge status="neutral">{{ snap.deployments.length }}</z-badge>
                    </div>
                    @if (snap.deployments.length === 0) {
                      <span class="caption z-muted">Keine Deployments gefunden.</span>
                    } @else {
                      <z-table-container>
                        <table zTable>
                          <thead>
                            <tr>
                              <th>Name</th>
                              <th>Ready / Desired</th>
                              <th>Available</th>
                              <th>Updated</th>
                            </tr>
                          </thead>
                          <tbody>
                            @for (dep of snap.deployments; track dep.name) {
                              <tr>
                                <td class="z-mono">{{ dep.name }}</td>
                                <td>
                                  <z-badge [status]="dep.ready >= dep.desired && dep.desired > 0 ? 'success' : 'warning'">
                                    {{ dep.ready }} / {{ dep.desired }}
                                  </z-badge>
                                </td>
                                <td class="z-mono">{{ dep.available }}</td>
                                <td class="z-mono">{{ dep.updated }}</td>
                              </tr>
                            }
                          </tbody>
                        </table>
                      </z-table-container>
                    }
                  </div>

                  <!-- Services -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="z-cluster">
                      <span class="heading-3">Services</span>
                      <z-badge status="neutral">{{ snap.services.length }}</z-badge>
                    </div>
                    @if (snap.services.length === 0) {
                      <span class="caption z-muted">Keine Services gefunden.</span>
                    } @else {
                      <z-table-container>
                        <table zTable>
                          <thead>
                            <tr>
                              <th>Name</th>
                              <th>Typ</th>
                              <th>ClusterIP</th>
                              <th>Ports</th>
                            </tr>
                          </thead>
                          <tbody>
                            @for (svc of snap.services; track svc.name) {
                              <tr>
                                <td class="z-mono">{{ svc.name }}</td>
                                <td><z-badge status="neutral">{{ svc.type }}</z-badge></td>
                                <td class="z-mono">{{ svc.clusterIP || '—' }}</td>
                                <td class="z-mono caption">{{ (svc.ports || []).join(', ') || '—' }}</td>
                              </tr>
                            }
                          </tbody>
                        </table>
                      </z-table-container>
                    }
                  </div>

                  <!-- Ingresses -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="z-cluster">
                      <span class="heading-3">Ingresses</span>
                      <z-badge status="neutral">{{ snap.ingresses.length }}</z-badge>
                    </div>
                    @if (snap.ingresses.length === 0) {
                      <span class="caption z-muted">Keine Ingresses gefunden.</span>
                    } @else {
                      <z-table-container>
                        <table zTable>
                          <thead>
                            <tr>
                              <th>Name</th>
                              <th>Class</th>
                              <th>Hosts</th>
                            </tr>
                          </thead>
                          <tbody>
                            @for (ing of snap.ingresses; track ing.name) {
                              <tr>
                                <td class="z-mono">{{ ing.name }}</td>
                                <td class="caption">{{ ing.className || '—' }}</td>
                                <td class="z-mono caption">{{ (ing.hosts || []).join(', ') || '—' }}</td>
                              </tr>
                            }
                          </tbody>
                        </table>
                      </z-table-container>
                    }
                  </div>
                } @else {
                  <span class="body-sm z-muted">
                    Klicke auf „K8s Namespace laden“, um Live-Pods, Deployments, Services und Ingresses dieser Umgebung abzurufen.
                  </span>
                }
              </div>
            </z-panel>
          }
        }

        <!-- TAB 3: Browser-Test & Login-Kontext -->
        @if (activeTab() === 'browser') {
          @if (isCreatingNew() || !selectedEnv()) {
            <z-alert status="info">
              Speichere die Umgebung zuerst, um Login-Profile und Browser-Tests auszuführen.
            </z-alert>
          } @else {
            <z-panel title="Login-Zugangsdaten &amp; Kontext" headingLevel="2">
              <div class="z-stack" style="gap: var(--space-4);">
                <span class="caption z-muted">
                  Hinterlege Test-Accounts, Rollen und Login-Hinweise. Passwörter bleiben serverseitig geschützt — leer lassen beim Bearbeiten behält das gespeicherte Passwort.
                </span>

                @if (draftCredentials().length > 0) {
                  <div class="z-stack" style="gap: var(--space-2);">
                    @for (cred of draftCredentials(); track cred.id) {
                      <div class="env-cred-card">
                        <div class="env-cred-card__head">
                          <div class="z-cluster">
                            <span class="body-sm" style="font-weight: 600;">{{ cred.label }}</span>
                            @if (cred.role) {
                              <z-badge status="info">{{ cred.role }}</z-badge>
                            }
                            <z-badge [status]="cred.hasPassword || cred.password ? 'success' : 'neutral'">
                              {{ cred.hasPassword || cred.password ? 'Passwort hinterlegt' : 'Ohne Passwort' }}
                            </z-badge>
                          </div>
                          <div class="z-cluster">
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="editCredential(cred)"
                            >
                              <z-icon name="edit" size="sm" />
                              Bearbeiten
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="deleteCredential(cred.id)"
                            >
                              <z-icon name="delete" size="sm" />
                            </button>
                          </div>
                        </div>
                        <div class="z-cluster caption z-mono z-muted">
                          <span>User: {{ cred.username }}</span>
                          @if (cred.loginUrl) {
                            <span>· Login: {{ cred.loginUrl }}</span>
                          }
                        </div>
                        @if (cred.context || cred.notes) {
                          <p class="caption z-muted" style="margin: 0;">
                            {{ cred.context || cred.notes }}
                          </p>
                        }
                      </div>
                    }
                  </div>
                } @else {
                  <span class="body-sm z-muted">Noch keine Login-Profile gespeichert.</span>
                }

                <z-disclosure
                  [summary]="editingCredId() ? 'Login-Profil bearbeiten' : 'Neues Login-Profil hinzufügen'"
                  [open]="editingCredId() !== null || draftCredentials().length === 0"
                >
                  <div class="z-stack" style="gap: var(--space-3); padding-top: var(--space-2);">
                    <div class="env-grid-3">
                      <z-field label="Label" for="cred-label">
                        <input
                          zInput
                          id="cred-label"
                          type="text"
                          [ngModel]="credLabel()"
                          (ngModelChange)="credLabel.set($event)"
                          placeholder="z. B. Admin-Testkonto"
                        />
                      </z-field>
                      <z-field label="Rolle" for="cred-role">
                        <input
                          zInput
                          id="cred-role"
                          type="text"
                          [ngModel]="credRole()"
                          (ngModelChange)="credRole.set($event)"
                          placeholder="z. B. admin, customer, editor"
                        />
                      </z-field>
                      <z-field label="Benutzername / E-Mail" for="cred-user">
                        <input
                          zInput
                          id="cred-user"
                          type="text"
                          [ngModel]="credUsername()"
                          (ngModelChange)="credUsername.set($event)"
                          placeholder="qa-admin@example.com"
                        />
                      </z-field>
                    </div>

                    <div class="env-grid-2">
                      <z-field label="Passwort" for="cred-pass">
                        <input
                          zInput
                          id="cred-pass"
                          type="password"
                          autocomplete="new-password"
                          [ngModel]="credPassword()"
                          (ngModelChange)="credPassword.set($event)"
                          [placeholder]="editingCredId() ? 'Leer lassen, um bestehendes Passwort zu behalten' : 'Passwort eingeben'"
                        />
                      </z-field>
                      <z-field label="Login-URL (optional)" for="cred-login-url">
                        <input
                          zInput
                          id="cred-login-url"
                          type="url"
                          [ngModel]="credLoginUrl()"
                          (ngModelChange)="credLoginUrl.set($event)"
                          [placeholder]="selectedEnv()!.loginUrl || selectedEnv()!.baseUrl || 'https://…/login'"
                        />
                      </z-field>
                    </div>

                    <z-field label="Kontext / Hinweise für Browser &amp; KI-Agent" for="cred-context">
                      <textarea
                        id="cred-context"
                        class="env-textarea"
                        [ngModel]="credContext()"
                        (ngModelChange)="credContext.set($event)"
                        placeholder="z. B. Nach dem Login Tenant 'Acme' wählen; 2FA ist auf Dev deaktiviert."
                      ></textarea>
                    </z-field>

                    <div class="z-cluster">
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        [disabled]="savingEnv() || !credLabel().trim() || !credUsername().trim()"
                        (click)="saveCredential()"
                      >
                        <z-icon name="save" size="sm" />
                        {{ editingCredId() ? 'Profil aktualisieren' : 'Login-Profil speichern' }}
                      </button>
                      @if (editingCredId()) {
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="resetCredentialForm()"
                        >
                          Abbrechen
                        </button>
                      }
                    </div>
                  </div>
                </z-disclosure>
              </div>
            </z-panel>

            <z-panel title="Browser-Test starten" headingLevel="2">
              <div class="z-stack" style="gap: var(--space-3);">
                <div class="env-grid-3">
                  <z-field label="Ziel-URL" for="bt-url">
                    <input
                      zInput
                      id="bt-url"
                      type="url"
                      [ngModel]="browserTestUrl()"
                      (ngModelChange)="browserTestUrl.set($event)"
                      [placeholder]="selectedEnv()!.baseUrl || 'https://…'"
                    />
                  </z-field>
                  <z-field label="Login-Profil (optional)" for="bt-cred">
                    <z-select>
                      <select
                        id="bt-cred"
                        [ngModel]="browserTestCredId()"
                        (ngModelChange)="browserTestCredId.set($event)"
                      >
                        <option value="">Ohne Login (anonym)</option>
                        @for (cred of draftCredentials(); track cred.id) {
                          <option [value]="cred.id">
                            {{ cred.label }}{{ cred.role ? ' (' + cred.role + ')' : '' }}
                          </option>
                        }
                      </select>
                    </z-select>
                  </z-field>
                  <z-field label="Test-Modus" for="bt-mode">
                    <z-select>
                      <select
                        id="bt-mode"
                        [ngModel]="browserTestMode()"
                        (ngModelChange)="browserTestMode.set($event)"
                      >
                        <option value="audit">Headless Browser Audit</option>
                        <option value="ai_qa">KI Browser-QA Agent mit Login &amp; Wissen</option>
                      </select>
                    </z-select>
                  </z-field>
                </div>

                <z-field label="Test-Anweisungen (optional)" for="bt-instructions">
                  <textarea
                    id="bt-instructions"
                    class="env-textarea"
                    [ngModel]="browserTestInstructions()"
                    (ngModelChange)="browserTestInstructions.set($event)"
                    placeholder="z. B. Melde dich an, prüfe das Dashboard auf Konsolenfehler und teste den Checkout-Flow."
                  ></textarea>
                </z-field>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    type="button"
                    [disabled]="runningBrowserTest()"
                    (click)="runBrowserTest()"
                  >
                    <z-icon name="travel_explore" size="sm" />
                    {{ runningBrowserTest() ? 'Browser-Test läuft…' : 'Anwendung im Browser testen' }}
                  </button>
                  <a zBtn="ghost" size="sm" routerLink="/browser">
                    Browser &amp; QA öffnen
                  </a>
                </div>

                @if (browserTestResult(); as res) {
                  <div class="z-stack" style="gap: var(--space-3); padding-top: var(--space-2);">
                    <z-alert [status]="res.status === 'failed' || res.status === 'error' ? 'danger' : 'success'">
                      <div class="z-cluster">
                        <strong>{{ res.mode === 'ai_qa' ? 'KI Browser-QA Agent' : 'Headless Browser Audit' }}</strong>
                        <z-badge status="neutral">{{ res.status }}</z-badge>
                        @if (res.jobId) {
                          <span class="z-mono caption">Job: {{ res.jobId }}</span>
                          <a zBtn="ghost" size="sm" routerLink="/mission-control">
                            In Mission Control ansehen
                          </a>
                        }
                      </div>
                      @if (res.message) {
                        <div class="body-sm" style="margin-top: 4px;">{{ res.message }}</div>
                      }
                    </z-alert>

                    @if (res.auditReport; as report) {
                      <div class="env-score-strip">
                        <div class="env-score-box">
                          <span class="caption z-muted">Gesamt</span>
                          <span class="heading-2 z-mono">{{ report.overallScore }} ({{ report.grade }})</span>
                        </div>
                        <div class="env-score-box">
                          <span class="caption z-muted">A11y</span>
                          <span class="heading-3 z-mono">{{ report.a11yScore }}</span>
                        </div>
                        <div class="env-score-box">
                          <span class="caption z-muted">Performance</span>
                          <span class="heading-3 z-mono">{{ report.perfScore }}</span>
                        </div>
                        <div class="env-score-box">
                          <span class="caption z-muted">Hygiene</span>
                          <span class="heading-3 z-mono">{{ report.hygieneScore }}</span>
                        </div>
                        <div class="env-score-box">
                          <span class="caption z-muted">Ladezeit</span>
                          <span class="heading-3 z-mono">{{ report.durationMs }} ms</span>
                        </div>
                      </div>

                      @if (report.summary) {
                        <p class="body-sm" style="margin: 0;">{{ report.summary }}</p>
                      }

                      @if (report.findings && report.findings.length > 0) {
                        <z-table-container>
                          <table zTable>
                            <thead>
                              <tr>
                                <th>Severity</th>
                                <th>Kategorie</th>
                                <th>Finding</th>
                                <th>Detail</th>
                              </tr>
                            </thead>
                            <tbody>
                              @for (f of report.findings; track f.id) {
                                <tr>
                                  <td>
                                    <z-badge [status]="findingSeverityStatus(f.severity)">
                                      {{ f.severity }}
                                    </z-badge>
                                  </td>
                                  <td class="caption z-mono">{{ f.category }}</td>
                                  <td style="font-weight: 500;">{{ f.title }}</td>
                                  <td class="caption z-muted">{{ f.detail }}</td>
                                </tr>
                              }
                            </tbody>
                          </table>
                        </z-table-container>
                      }
                    }
                  </div>
                }
              </div>
            </z-panel>
          }
        }

        <!-- TAB 4: PostgreSQL & Test-DB -->
        @if (activeTab() === 'database') {
          @if (isCreatingNew() || !selectedEnv()) {
            <z-alert status="info">
              Speichere die Umgebung zuerst, um PostgreSQL-Verbindungen und SQL-Abfragen auszuführen.
            </z-alert>
          } @else {
            <z-panel title="PostgreSQL &amp; Verbindungs-Konfiguration" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [disabled]="savingEnv()"
                  (click)="saveEnvironment()"
                >
                  <z-icon name="save" size="sm" />
                  {{ savingEnv() ? 'Speichere…' : 'DB-Konfiguration speichern' }}
                </button>
              </div>

              <div class="z-stack" style="gap: var(--space-4);">
                <div class="env-toggle-row">
                  <div class="z-stack" style="gap: 2px;">
                    <span class="body-sm" style="font-weight: 600;">PostgreSQL-Integration aktivieren</span>
                    <span class="caption z-muted">
                      Ermöglicht Verbindungstests, Schema-Browser und SQL-Abfragen über Direct TCP, SSH-Tunnel oder K8s über SSH.
                    </span>
                  </div>
                  <z-toggle
                    [checked]="draftDb().enabled"
                    ariaLabel="Datenbank aktivieren"
                    (checkedChange)="patchDb({ enabled: $event })"
                  />
                </div>

                @if (selectedEnv()!.kind === 'prod' || selectedEnv()!.protected) {
                  <z-alert status="warning">
                    <strong>Produktions-Schutz aktiv:</strong> Diese Umgebung ist als Produktion / geschützt markiert. Halte „ReadOnly“ aktiviert, um Schreib-Queries zu verhindern.
                  </z-alert>
                }

                <div class="env-grid-2">
                  <z-field label="Zugriffsmodus (AccessMode)" for="db-access-mode">
                    <z-select>
                      <select
                        id="db-access-mode"
                        [ngModel]="draftDb().accessMode"
                        (ngModelChange)="patchDb({ accessMode: $event })"
                      >
                        <option value="direct">Direkt (TCP / psql)</option>
                        <option value="ssh_tunnel">Automatisch über SSH-Tunnel</option>
                        <option value="ssh_k8s_exec">K8s-intern automatisch über SSH + kubectl</option>
                      </select>
                    </z-select>
                  </z-field>

                  @if (draftDb().accessMode === 'ssh_tunnel' || draftDb().accessMode === 'ssh_k8s_exec') {
                    <z-field label="Zenit Ops SSH-Host" for="db-ssh-host">
                      <z-select>
                        <select
                          id="db-ssh-host"
                          [ngModel]="draftDb().sshHostId || ''"
                          (ngModelChange)="patchDb({ sshHostId: $event })"
                        >
                          <option value="">SSH-Host auswählen…</option>
                          @for (host of sshHosts(); track host.id) {
                            <option [value]="host.id">
                              {{ host.name }} ({{ host.user }}&#64;{{ host.host }}:{{ host.port }})
                            </option>
                          }
                        </select>
                      </z-select>
                    </z-field>
                  }
                </div>

                <div class="env-grid-3">
                  <z-field label="Host" for="db-host">
                    <input
                      zInput
                      id="db-host"
                      type="text"
                      [ngModel]="draftDb().host || ''"
                      (ngModelChange)="patchDb({ host: $event })"
                      placeholder="localhost oder postgres.dev.svc"
                    />
                  </z-field>
                  <z-field label="Port" for="db-port">
                    <input
                      zInput
                      id="db-port"
                      type="number"
                      [ngModel]="draftDb().port ?? 5432"
                      (ngModelChange)="patchDb({ port: +$event || 5432 })"
                      placeholder="5432"
                    />
                  </z-field>
                  <z-field label="Datenbankname" for="db-name">
                    <input
                      zInput
                      id="db-name"
                      type="text"
                      [ngModel]="draftDb().database || ''"
                      (ngModelChange)="patchDb({ database: $event })"
                      placeholder="app_dev"
                    />
                  </z-field>
                  <z-field label="Benutzername" for="db-user">
                    <input
                      zInput
                      id="db-user"
                      type="text"
                      [ngModel]="draftDb().username || ''"
                      (ngModelChange)="patchDb({ username: $event })"
                      placeholder="postgres"
                    />
                  </z-field>
                  <z-field label="Passwort" for="db-pass">
                    <input
                      zInput
                      id="db-pass"
                      type="password"
                      autocomplete="new-password"
                      [ngModel]="draftDb().password || ''"
                      (ngModelChange)="patchDb({ password: $event })"
                      [placeholder]="draftDb().hasPassword ? 'Gespeichert (leer lassen zum Behalten)' : 'Passwort eingeben'"
                    />
                  </z-field>
                  <z-field label="SSL-Modus" for="db-ssl">
                    <z-select>
                      <select
                        id="db-ssl"
                        [ngModel]="draftDb().sslMode || 'prefer'"
                        (ngModelChange)="patchDb({ sslMode: $event })"
                      >
                        <option value="prefer">prefer</option>
                        <option value="disable">disable</option>
                        <option value="require">require</option>
                        <option value="verify-ca">verify-ca</option>
                        <option value="verify-full">verify-full</option>
                      </select>
                    </z-select>
                  </z-field>
                </div>

                @if (draftDb().accessMode === 'ssh_k8s_exec') {
                  <div class="env-grid-3">
                    <z-field label="K8s Service" for="db-k8s-svc">
                      <input
                        zInput
                        id="db-k8s-svc"
                        type="text"
                        [ngModel]="draftDb().kubeService || ''"
                        (ngModelChange)="patchDb({ kubeService: $event })"
                        placeholder="z. B. postgres"
                      />
                    </z-field>
                    <z-field label="K8s Pod-Selector" for="db-k8s-sel">
                      <input
                        zInput
                        id="db-k8s-sel"
                        type="text"
                        [ngModel]="draftDb().kubePodSelector || ''"
                        (ngModelChange)="patchDb({ kubePodSelector: $event })"
                        placeholder="z. B. app=postgres"
                      />
                    </z-field>
                    <z-field label="K8s Container (optional)" for="db-k8s-ctr">
                      <input
                        zInput
                        id="db-k8s-ctr"
                        type="text"
                        [ngModel]="draftDb().kubeContainer || ''"
                        (ngModelChange)="patchDb({ kubeContainer: $event })"
                        placeholder="postgres"
                      />
                    </z-field>
                  </div>
                }

                <div class="env-toggle-row">
                  <div class="z-stack" style="gap: 2px;">
                    <span class="body-sm" style="font-weight: 600;">Read-Only Modus</span>
                    <span class="caption z-muted">
                      Blockiert schreibende SQL-Anweisungen (INSERT/UPDATE/DELETE/DDL). Für Prod dringend empfohlen.
                    </span>
                  </div>
                  <z-toggle
                    [checked]="draftDb().readOnly ?? true"
                    ariaLabel="Datenbank Read-Only"
                    (checkedChange)="patchDb({ readOnly: $event })"
                  />
                </div>
              </div>
            </z-panel>

            <!-- SQL Query Console & Tables -->
            <z-panel title="SQL Query Console &amp; Tabellen" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [disabled]="testingDb()"
                  (click)="testDbConnection()"
                >
                  <z-icon name="cable" size="sm" />
                  {{ testingDb() ? 'Teste…' : 'Verbindung testen' }}
                </button>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [disabled]="loadingTables()"
                  (click)="loadDbTables()"
                >
                  <z-icon name="table_chart" size="sm" />
                  {{ loadingTables() ? 'Lade Tabellen…' : 'Tabellen laden' }}
                </button>
              </div>

              <div class="z-stack" style="gap: var(--space-3);">
                @if (dbTestResult(); as testRes) {
                  <z-alert [status]="testRes.ok ? 'success' : 'danger'">
                    <div class="z-cluster">
                      <strong>{{ testRes.ok ? 'Verbindung erfolgreich' : 'Verbindung fehlgeschlagen' }}</strong>
                      @if (testRes.accessPath) {
                        <z-badge status="info">{{ testRes.accessPath }}</z-badge>
                      }
                      @if (testRes.durationMs !== undefined) {
                        <span class="caption z-mono">{{ testRes.durationMs }} ms</span>
                      }
                    </div>
                    @if (testRes.error) {
                      <div class="caption z-mono" style="margin-top: 4px;">{{ testRes.error }}</div>
                    }
                  </z-alert>
                }

                <div class="env-db-layout">
                  <!-- Left: Tables list -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="z-cluster" style="justify-content: space-between;">
                      <span class="body-sm" style="font-weight: 600;">Tabellen ({{ dbTables().length }})</span>
                      @if (dbTablesAccessPath()) {
                        <z-badge status="neutral">{{ dbTablesAccessPath() }}</z-badge>
                      }
                    </div>
                    @if (dbTablesError()) {
                      <z-alert status="danger">{{ dbTablesError() }}</z-alert>
                    }
                    @if (dbTables().length === 0) {
                      <span class="caption z-muted">
                        Klicke auf „Tabellen laden“, um das Schema anzuzeigen.
                      </span>
                    } @else {
                      <div class="env-db-table-list">
                        @for (tbl of dbTables(); track (tbl.schema || 'public') + '.' + tbl.name) {
                          <button
                            type="button"
                            class="env-db-table-btn"
                            (click)="selectDbTable(tbl)"
                          >
                            <span class="z-mono" style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
                              {{ tbl.schema && tbl.schema !== 'public' ? tbl.schema + '.' : '' }}{{ tbl.name }}
                            </span>
                            @if (tbl.rowEstimate !== undefined) {
                              <span class="caption z-muted z-mono">~{{ tbl.rowEstimate }}</span>
                            }
                          </button>
                        }
                      </div>
                    }
                  </div>

                  <!-- Right: SQL Console + Result -->
                  <div class="z-stack" style="gap: var(--space-3); min-width: 0;">
                    <!-- Saved SQL Snippets -->
                    <div class="env-snippet-bar">
                      <div class="z-cluster" style="justify-content: space-between;">
                        <div class="z-cluster">
                          <span class="caption" style="font-weight: 600;">
                            SQL Snippets ({{ dbSnippets().length }})
                          </span>
                          @if (loadingSnippets()) {
                            <span class="caption z-muted">Lade…</span>
                          }
                        </div>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="loadingSnippets()"
                          (click)="loadDbSnippets()"
                          title="Snippets neu laden"
                        >
                          <z-icon name="refresh" size="sm" />
                        </button>
                      </div>

                      @if (snippetsError()) {
                        <z-alert status="danger">{{ snippetsError() }}</z-alert>
                      }

                      @if (dbSnippets().length === 0 && !loadingSnippets()) {
                        <span class="caption z-muted">
                          Keine SQL-Snippets vorhanden. Speichere deine häufigsten Abfragen als Snippet.
                        </span>
                      } @else if (dbSnippets().length > 0) {
                        <div class="env-snippet-chips">
                          @for (snippet of dbSnippets(); track snippet.id) {
                            <div
                              class="env-snippet-chip"
                              [class.env-snippet-chip--custom]="!isBuiltInSnippet(snippet)"
                            >
                              <button
                                type="button"
                                class="env-snippet-chip__main"
                                [title]="snippet.description ? snippet.description + ' — ' + snippet.query : snippet.query"
                                (click)="applySnippet(snippet)"
                              >
                                <span>{{ snippet.name }}</span>
                              </button>
                              <button
                                type="button"
                                class="env-snippet-chip__action"
                                title="Snippet direkt ausführen"
                                [disabled]="runningQuery()"
                                (click)="applyAndRunSnippet(snippet)"
                              >
                                <z-icon name="play_arrow" size="sm" />
                              </button>
                              @if (!isBuiltInSnippet(snippet)) {
                                <button
                                  type="button"
                                  class="env-snippet-chip__action"
                                  title="Snippet löschen"
                                  [disabled]="deletingSnippetId() === snippet.id"
                                  (click)="deleteDbSnippet(snippet)"
                                >
                                  <z-icon name="close" size="sm" />
                                </button>
                              }
                            </div>
                          }
                        </div>
                      }
                    </div>

                    <z-field label="SQL-Abfrage (Strg+Enter zum Ausführen)" for="sql-query-input">
                      <textarea
                        id="sql-query-input"
                        class="env-textarea env-textarea--mono"
                        [ngModel]="sqlQuery()"
                        (ngModelChange)="sqlQuery.set($event)"
                        (keydown)="onSqlKeydown($event)"
                        placeholder="SELECT now() AS server_time, current_database();"
                      ></textarea>
                    </z-field>

                    <div class="z-cluster" style="justify-content: space-between;">
                      <div class="z-cluster">
                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [disabled]="runningQuery() || !sqlQuery().trim()"
                          (click)="runSqlQuery()"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          {{ runningQuery() ? 'Führe aus…' : 'Query ausführen' }}
                        </button>
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [disabled]="!sqlQuery().trim()"
                          (click)="toggleSaveSnippetForm()"
                        >
                          <z-icon name="bookmark_add" size="sm" />
                          Aktuelle Query als Snippet speichern
                        </button>
                        <label class="z-cluster caption z-muted" for="sql-max-rows">
                          <span>Max. Zeilen:</span>
                          <input
                            zInput
                            id="sql-max-rows"
                            type="number"
                            style="width: 84px;"
                            [ngModel]="sqlMaxRows()"
                            (ngModelChange)="sqlMaxRows.set(+$event || 100)"
                          />
                        </label>
                      </div>
                      @if (queryResult(); as qr) {
                        <div class="z-cluster caption">
                          @if (qr.accessPath) {
                            <z-badge status="info">{{ qr.accessPath }}</z-badge>
                          }
                          @if (qr.rowCount !== undefined) {
                            <z-badge status="neutral">{{ qr.rowCount }} Zeilen</z-badge>
                          }
                          @if (qr.durationMs !== undefined) {
                            <span class="z-mono z-muted">{{ qr.durationMs }} ms</span>
                          }
                          @if (qr.truncated) {
                            <z-badge status="warning">Gekürzt</z-badge>
                          }
                        </div>
                      }
                    </div>

                    @if (showSaveSnippetForm()) {
                      <div class="env-snippet-save-form">
                        <div class="env-grid-3">
                          <z-field label="Snippet-Name" for="snippet-name-input">
                            <input
                              zInput
                              id="snippet-name-input"
                              type="text"
                              [ngModel]="snippetName()"
                              (ngModelChange)="snippetName.set($event)"
                              placeholder="z. B. Aktive Nutzer (24h)"
                            />
                          </z-field>
                          <z-field label="Kategorie (optional)" for="snippet-category-input">
                            <input
                              zInput
                              id="snippet-category-input"
                              type="text"
                              [ngModel]="snippetCategory()"
                              (ngModelChange)="snippetCategory.set($event)"
                              placeholder="custom"
                            />
                          </z-field>
                          <z-field label="Beschreibung (optional)" for="snippet-desc-input">
                            <input
                              zInput
                              id="snippet-desc-input"
                              type="text"
                              [ngModel]="snippetDescription()"
                              (ngModelChange)="snippetDescription.set($event)"
                              placeholder="Kurzer Hinweis zur Query"
                            />
                          </z-field>
                        </div>
                        <div class="z-cluster">
                          <button
                            zBtn="primary"
                            size="sm"
                            type="button"
                            [disabled]="savingSnippet() || !snippetName().trim() || !sqlQuery().trim()"
                            (click)="saveCurrentQueryAsSnippet()"
                          >
                            <z-icon name="save" size="sm" />
                            {{ savingSnippet() ? 'Speichere…' : 'Snippet speichern' }}
                          </button>
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            (click)="showSaveSnippetForm.set(false)"
                          >
                            Abbrechen
                          </button>
                        </div>
                      </div>
                    }

                    @if (queryResult(); as qr) {
                      @if (!qr.ok || qr.error) {
                        <z-alert status="danger">{{ qr.error || 'Query fehlgeschlagen' }}</z-alert>
                      }
                      @if (qr.columns && qr.columns.length > 0) {
                        <div class="env-sql-result-scroll">
                          <table zTable>
                            <thead>
                              <tr>
                                @for (col of qr.columns; track col) {
                                  <th class="z-mono">{{ col }}</th>
                                }
                              </tr>
                            </thead>
                            <tbody>
                              @for (row of qr.rows || []; track $index) {
                                <tr>
                                  @for (cell of row; track $index) {
                                    <td class="z-mono caption">{{ formatCell(cell) }}</td>
                                  }
                                </tr>
                              }
                            </tbody>
                          </table>
                        </div>
                      } @else if (qr.rawOutput) {
                        <pre class="env-pre">{{ qr.rawOutput }}</pre>
                      }
                    }
                  </div>
                </div>
              </div>
            </z-panel>
          }
        }

        <!-- TAB 5: Wissen (Knowledge Base) -->
        @if (activeTab() === 'knowledge') {
          @if (isCreatingNew() || !selectedEnv()) {
            <z-alert status="info">
              Speichere die Umgebung zuerst, um dauerhaftes Umgebungs-Wissen zu pflegen.
            </z-alert>
          } @else {
            <z-alert status="info">
              <strong>Automatischer Agenten-Kontext:</strong> Alle Einträge dieser Umgebungs-Wissensdatenbank werden dauerhaft gespeichert und automatisch in KI Browser-Tests, Subagents und den MCP-Server (<code>zenit_env_knowledge</code>) eingespeist.
            </z-alert>

            <z-panel title="Neuen Wissenseintrag hinzufügen" headingLevel="2">
              <div class="z-stack" style="gap: var(--space-3);">
                <div class="env-grid-3">
                  <z-field label="Titel" for="kb-title">
                    <input
                      zInput
                      id="kb-title"
                      type="text"
                      [ngModel]="kbTitle()"
                      (ngModelChange)="kbTitle.set($event)"
                      placeholder="z. B. Seed-Daten &amp; Test-Tenant"
                    />
                  </z-field>
                  <z-field label="Kategorie" for="kb-category">
                    <z-select>
                      <select
                        id="kb-category"
                        [ngModel]="kbCategory()"
                        (ngModelChange)="kbCategory.set($event)"
                      >
                        @for (cat of knowledgeCategories; track cat.value) {
                          <option [value]="cat.value">{{ cat.label }}</option>
                        }
                      </select>
                    </z-select>
                  </z-field>
                  <z-field label="Tags (kommagetrennt)" for="kb-tags">
                    <input
                      zInput
                      id="kb-tags"
                      type="text"
                      [ngModel]="kbTags()"
                      (ngModelChange)="kbTags.set($event)"
                      placeholder="login, postgres, seed"
                    />
                  </z-field>
                </div>

                <z-field label="Inhalt" for="kb-content">
                  <textarea
                    id="kb-content"
                    class="env-textarea"
                    [ngModel]="kbContent()"
                    (ngModelChange)="kbContent.set($event)"
                    placeholder="Wichtige Fakten, Besonderheiten, bekannte Quirks oder Runbook-Schritte für diese Umgebung…"
                  ></textarea>
                </z-field>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [disabled]="savingKb() || !kbTitle().trim() || !kbContent().trim()"
                    (click)="addKnowledgeEntry()"
                  >
                    <z-icon name="add" size="sm" />
                    {{ savingKb() ? 'Speichere…' : 'Wissen speichern' }}
                  </button>
                </div>
              </div>
            </z-panel>

            <z-panel title="Gespeichertes Wissen" headingLevel="2">
              <div class="z-stack" style="gap: var(--space-3);">
                <div class="env-filter-bar">
                  <button
                    [zBtn]="kbFilterCategory() === 'all' ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    (click)="kbFilterCategory.set('all')"
                  >
                    Alle ({{ knowledgeEntries().length }})
                  </button>
                  @for (cat of knowledgeCategories; track cat.value) {
                    <button
                      [zBtn]="kbFilterCategory() === cat.value ? 'primary' : 'secondary'"
                      size="sm"
                      type="button"
                      (click)="kbFilterCategory.set(cat.value)"
                    >
                      {{ cat.label }}
                    </button>
                  }
                </div>

                @if (filteredKnowledge().length === 0) {
                  <span class="body-sm z-muted">
                    Keine Einträge in dieser Kategorie vorhanden.
                  </span>
                } @else {
                  <div class="z-stack" style="gap: var(--space-3);">
                    @for (entry of filteredKnowledge(); track entry.id) {
                      <article class="env-kb-card">
                        <div class="env-kb-card__head">
                          <div class="z-cluster">
                            <span class="body-sm" style="font-weight: 600;">{{ entry.title }}</span>
                            <z-badge status="info">{{ knowledgeCategoryLabel(entry.category) }}</z-badge>
                            @if (entry.source) {
                              <z-badge [status]="sourceBadgeStatus(entry.source)">
                                {{ entry.source }}
                              </z-badge>
                            }
                          </div>
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            title="Eintrag löschen"
                            (click)="deleteKnowledgeEntry(entry.id)"
                          >
                            <z-icon name="delete" size="sm" />
                          </button>
                        </div>
                        <p class="body-sm env-kb-content">{{ entry.content }}</p>
                        @if (entry.tags && entry.tags.length > 0) {
                          <div class="z-cluster">
                            @for (tag of entry.tags; track tag) {
                              <z-badge status="neutral">#{{ tag }}</z-badge>
                            }
                          </div>
                        }
                      </article>
                    }
                  </div>
                }
              </div>
            </z-panel>
          }
        }
      }
    }
  `,
})
export class EnvironmentsComponent {
  private readonly api = inject(EnvironmentsApiService);
  private readonly coreApi = inject(ApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  readonly knowledgeCategories = KNOWLEDGE_CATEGORIES;

  readonly workspaceId = computed(() => this.state.selectedWorkspaceIdResolved());
  readonly workspaceLayers = computed<LayerConfig[]>(
    () => this.state.selectedWorkspace()?.layers ?? [],
  );

  // Core data
  readonly environments = signal<Environment[]>([]);
  readonly selectedEnvId = signal<string | null>(null);
  readonly isCreatingNew = signal<boolean>(false);
  readonly activeTab = signal<StudioTab>('overview');
  readonly loading = signal<boolean>(false);
  readonly savingEnv = signal<boolean>(false);
  readonly deletingEnv = signal<boolean>(false);
  readonly errorMsg = signal<string | null>(null);

  // Supporting infra data
  readonly sshHosts = signal<SSHHost[]>([]);
  readonly k8sOverview = signal<K8sOverview | null>(null);
  readonly k8sNamespaces = signal<string[]>([]);
  readonly k8sContexts = computed(() => this.k8sOverview()?.contexts ?? []);
  private k8sMetadataLoaded = false;

  // Preset bootstrap form
  readonly showPresetForm = signal<boolean>(false);
  readonly creatingPreset = signal<boolean>(false);
  readonly presetProjectName = signal<string>('');
  readonly presetProdNs = signal<string>('prod');
  readonly presetDevNs = signal<string>('dev');
  readonly presetProdUrl = signal<string>('');
  readonly presetDevUrl = signal<string>('');

  // Editable draft for selected/new environment
  readonly draftName = signal<string>('');
  readonly draftSlug = signal<string>('');
  readonly draftKind = signal<EnvKind>('dev');
  readonly draftProtected = signal<boolean>(false);
  readonly draftDescription = signal<string>('');
  readonly draftBaseUrl = signal<string>('');
  readonly draftHealthUrl = signal<string>('');
  readonly draftLoginUrl = signal<string>('');
  readonly draftTestRoutesText = signal<string>('');
  readonly draftKubeContext = signal<string>('');
  readonly draftKubeNamespace = signal<string>('');
  readonly draftLinks = signal<EnvResourceLink[]>([]);
  readonly draftCredentials = signal<EnvCredential[]>([]);
  readonly draftDb = signal<EnvDatabaseConfig>(defaultDbConfig());

  // New link form
  readonly newLinkKind = signal<EnvResourceLinkKind>('url');
  readonly newLinkLabel = signal<string>('');
  readonly newLinkTarget = signal<string>('');
  readonly newLinkUrl = signal<string>('');
  readonly newLinkNotes = signal<string>('');

  // Live Health Check cache (per env.id)
  readonly healthByEnv = signal<Record<string, EnvHealthProbeResult>>({});
  readonly probingHealthFor = signal<string | null>(null);

  // Tab 2: K8s snapshot & Pod Logs
  readonly loadingK8s = signal<boolean>(false);
  readonly k8sSnapshot = signal<EnvironmentK8sSnapshot | null>(null);
  readonly selectedPodLogName = signal<string | null>(null);
  readonly loadingPodLogs = signal<boolean>(false);
  readonly podLogs = signal<EnvPodLogsResult | null>(null);
  readonly podLogsError = signal<string | null>(null);

  // Tab 3: Credentials & Browser Test
  readonly editingCredId = signal<string | null>(null);
  readonly credLabel = signal<string>('');
  readonly credRole = signal<string>('');
  readonly credUsername = signal<string>('');
  readonly credPassword = signal<string>('');
  readonly credLoginUrl = signal<string>('');
  readonly credContext = signal<string>('');

  readonly browserTestUrl = signal<string>('');
  readonly browserTestCredId = signal<string>('');
  readonly browserTestMode = signal<'audit' | 'ai_qa'>('audit');
  readonly browserTestInstructions = signal<string>('');
  readonly runningBrowserTest = signal<boolean>(false);
  readonly browserTestResult = signal<EnvBrowserTestResult | null>(null);

  // Tab 4: PostgreSQL Studio
  readonly testingDb = signal<boolean>(false);
  readonly dbTestResult = signal<DBQueryResult | null>(null);
  readonly loadingTables = signal<boolean>(false);
  readonly dbTables = signal<DBTableInfo[]>([]);
  readonly dbTablesAccessPath = signal<string>('');
  readonly dbTablesError = signal<string | null>(null);
  readonly sqlQuery = signal<string>('SELECT now() AS server_time, current_database();');
  readonly sqlMaxRows = signal<number>(100);
  readonly runningQuery = signal<boolean>(false);
  readonly queryResult = signal<DBQueryResult | null>(null);
  // Latest request per action; an older one finishing must not clear the flag of a newer one.
  private readonly envReqs = { k8s: 0, db: 0, tables: 0, query: 0 };
  readonly dbSnippets = signal<EnvSQLSnippet[]>([]);
  readonly loadingSnippets = signal<boolean>(false);
  readonly snippetsError = signal<string | null>(null);
  readonly showSaveSnippetForm = signal<boolean>(false);
  readonly savingSnippet = signal<boolean>(false);
  readonly snippetName = signal<string>('');
  readonly snippetCategory = signal<string>('custom');
  readonly snippetDescription = signal<string>('');
  readonly deletingSnippetId = signal<string | null>(null);

  // Tab 5: Knowledge Base
  readonly kbTitle = signal<string>('');
  readonly kbCategory = signal<EnvKnowledgeCategory>('general');
  readonly kbContent = signal<string>('');
  readonly kbTags = signal<string>('');
  readonly savingKb = signal<boolean>(false);
  readonly kbFilterCategory = signal<string>('all');

  readonly selectedEnv = computed<Environment | null>(() => {
    const id = this.selectedEnvId();
    if (!id) return null;
    return this.environments().find((e) => e.id === id) ?? null;
  });

  readonly selectedEnvHealth = computed<EnvHealthProbeResult | null>(() => {
    const env = this.selectedEnv();
    if (!env) return null;
    return this.healthByEnv()[env.id] ?? null;
  });

  readonly knowledgeEntries = computed<EnvKnowledgeEntry[]>(
    () => this.selectedEnv()?.knowledge ?? [],
  );

  readonly filteredKnowledge = computed<EnvKnowledgeEntry[]>(() => {
    const cat = this.kbFilterCategory();
    const list = this.knowledgeEntries();
    if (cat === 'all') return list;
    return list.filter((e) => e.category === cat);
  });

  readonly studioTabOptions = computed<readonly ZSegmentOption[]>(() => {
    const kbCount = this.knowledgeEntries().length;
    const credCount = this.draftCredentials().length;
    return [
      { value: 'overview', label: 'Übersicht & Konfiguration' },
      { value: 'k8s', label: 'Kubernetes & Live-Daten' },
      {
        value: 'browser',
        label: credCount > 0 ? `Browser-Test & Login (${credCount})` : 'Browser-Test & Login',
      },
      { value: 'database', label: 'PostgreSQL & Test-DB' },
      {
        value: 'knowledge',
        label: kbCount > 0 ? `Wissen (${kbCount})` : 'Wissen',
      },
    ];
  });

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      untracked(() => {
        if (wsId) {
          void this.loadWorkspaceData();
        } else {
          this.environments.set([]);
          this.selectedEnvId.set(null);
        }
      });
    });
  }

  async loadWorkspaceData(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    this.loading.set(true);
    this.errorMsg.set(null);
    try {
      const [envRes, sshRes] = await Promise.all([
        this.api.listEnvironments(wsId),
        this.coreApi.listSSHHosts().catch(() => ({ hosts: [] as SSHHost[] })),
      ]);

      const envs = envRes.environments ?? [];
      this.environments.set(envs);
      this.sshHosts.set(sshRes.hosts ?? []);

      if (this.activeTab() === 'k8s') {
        void this.ensureK8sMetadataLoaded(true);
      }

      const currentId = this.selectedEnvId();
      if (currentId && envs.some((e) => e.id === currentId)) {
        this.applyEnvToDraft(envs.find((e) => e.id === currentId)!);
      } else if (envs.length > 0) {
        this.selectEnvironment(envs[0].id);
      } else {
        this.selectedEnvId.set(null);
      }
    } catch (err) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.loading.set(false);
    }
  }

  private async ensureK8sMetadataLoaded(force = false): Promise<void> {
    if (this.k8sMetadataLoaded && !force) return;
    this.k8sMetadataLoaded = true;
    try {
      const k8sRes = await this.coreApi.getK8sOverview().catch(() => null);
      this.k8sOverview.set(k8sRes);
      if (k8sRes?.kubectlAvailable && k8sRes.currentContext) {
        await this.loadNamespacesForContext(k8sRes.currentContext);
      } else {
        this.k8sNamespaces.set([]);
      }
    } catch {
      this.k8sOverview.set(null);
      this.k8sNamespaces.set([]);
    }
  }

  private async loadNamespacesForContext(ctx: string): Promise<void> {
    if (!ctx.trim()) {
      this.k8sNamespaces.set([]);
      return;
    }
    try {
      const res = await this.coreApi.getK8sNamespaces(ctx);
      this.k8sNamespaces.set(res.namespaces ?? []);
    } catch {
      this.k8sNamespaces.set([]);
    }
  }

  onKubeContextSelected(ctx: string): void {
    this.draftKubeContext.set(ctx);
    if (ctx) {
      void this.loadNamespacesForContext(ctx);
    }
  }

  togglePresetForm(): void {
    const next = !this.showPresetForm();
    if (next && !this.presetProjectName()) {
      this.presetProjectName.set(this.state.selectedWorkspace()?.name ?? '');
    }
    this.showPresetForm.set(next);
  }

  async bootstrapPreset(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    this.creatingPreset.set(true);
    this.errorMsg.set(null);
    try {
      const prodNs = this.presetProdNs().trim() || 'prod';
      const devNs = this.presetDevNs().trim() || 'dev';
      const res = await this.api.createPreset(wsId, {
        projectName: this.presetProjectName().trim() || undefined,
        prodNamespace: prodNs,
        devNamespace: devNs,
        prodUrl: this.presetProdUrl().trim() || undefined,
        devUrl: this.presetDevUrl().trim() || undefined,
      });
      this.showPresetForm.set(false);
      await this.loadWorkspaceData();
      const firstCreated = res.environments?.[0];
      if (firstCreated) {
        this.selectEnvironment(firstCreated.id);
      }
      this.toast.success(`Prod + Dev Preset (${prodNs} / ${devNs}) wurde erstellt.`);
    } catch (err) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.creatingPreset.set(false);
    }
  }

  startCreateEnvironment(): void {
    this.isCreatingNew.set(true);
    this.activeTab.set('overview');
    this.draftName.set('');
    this.draftSlug.set('');
    this.draftKind.set('dev');
    this.draftProtected.set(false);
    this.draftDescription.set('');
    this.draftBaseUrl.set('');
    this.draftHealthUrl.set('');
    this.draftLoginUrl.set('');
    this.draftTestRoutesText.set('');
    this.draftKubeContext.set(this.k8sOverview()?.currentContext ?? '');
    this.draftKubeNamespace.set('');
    this.draftLinks.set([]);
    this.draftCredentials.set([]);
    this.draftDb.set(defaultDbConfig());
    this.resetTabTransientState();
  }

  cancelCreateEnvironment(): void {
    this.isCreatingNew.set(false);
    const current = this.selectedEnv() ?? this.environments()[0];
    if (current) {
      this.selectEnvironment(current.id);
    }
  }

  selectEnvironment(envId: string): void {
    const env = this.environments().find((e) => e.id === envId);
    if (!env) return;
    this.isCreatingNew.set(false);
    this.selectedEnvId.set(env.id);
    this.applyEnvToDraft(env);
    this.resetTabTransientState();
    if (this.activeTab() === 'database') {
      void this.loadDbSnippets();
    }
  }

  selectEnvironmentByTarget(target: string): void {
    const match = this.environments().find(
      (e) => e.id === target || e.slug === target || e.name === target,
    );
    if (match) {
      this.selectEnvironment(match.id);
    }
  }

  private applyEnvToDraft(env: Environment): void {
    this.draftName.set(env.name ?? '');
    this.draftSlug.set(env.slug ?? '');
    this.draftKind.set(env.kind ?? 'custom');
    this.draftProtected.set(Boolean(env.protected));
    this.draftDescription.set(env.description ?? '');
    this.draftBaseUrl.set(env.baseUrl ?? '');
    this.draftHealthUrl.set(env.healthUrl ?? '');
    this.draftLoginUrl.set(env.loginUrl ?? '');
    this.draftTestRoutesText.set((env.testRoutes ?? []).join('\n'));
    this.draftKubeContext.set(env.kubeContext ?? '');
    this.draftKubeNamespace.set(env.kubeNamespace ?? '');
    this.draftLinks.set([...(env.links ?? [])]);
    this.draftCredentials.set([...(env.credentials ?? [])]);
    this.draftDb.set({
      ...defaultDbConfig(),
      ...(env.database ?? {}),
      password: '',
    });
    this.browserTestUrl.set(env.baseUrl ?? '');
    this.browserTestCredId.set(env.credentials?.[0]?.id ?? '');
  }

  private resetTabTransientState(): void {
    this.loadingK8s.set(false);
    this.testingDb.set(false);
    this.loadingTables.set(false);
    this.runningQuery.set(false);
    this.k8sSnapshot.set(null);
    this.closePodLogs();
    this.browserTestResult.set(null);
    this.dbTestResult.set(null);
    this.dbTables.set([]);
    this.dbTablesAccessPath.set('');
    this.dbTablesError.set(null);
    this.queryResult.set(null);
    this.dbSnippets.set([]);
    this.snippetsError.set(null);
    this.showSaveSnippetForm.set(false);
    this.resetCredentialForm();
  }

  onTabChange(tab: string): void {
    const next = tab as StudioTab;
    this.activeTab.set(next);
    if (next === 'k8s') {
      void this.ensureK8sMetadataLoaded();
    }
    if (next === 'database' && !this.isCreatingNew() && this.selectedEnv()) {
      void this.loadDbSnippets();
    }
  }

  onDraftNameChange(val: string): void {
    this.draftName.set(val);
    if (this.isCreatingNew() && !this.draftSlug()) {
      const slug = val
        .toLowerCase()
        .trim()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-+|-+$/g, '');
      this.draftSlug.set(slug);
    }
  }

  onDraftKindChange(kind: EnvKind): void {
    this.draftKind.set(kind);
    if (kind === 'prod') {
      this.draftProtected.set(true);
      this.patchDb({ readOnly: true });
    }
  }

  patchDb(patch: Partial<EnvDatabaseConfig>): void {
    this.draftDb.update((cur) => ({ ...cur, ...patch }));
  }

  private buildEnvironmentInput(): EnvironmentInput {
    const testRoutes = this.draftTestRoutesText()
      .split(/[\n,]+/)
      .map((r) => r.trim())
      .filter(Boolean);

    const db = { ...this.draftDb() };
    if (!db.password) {
      delete db.password;
    }

    const credentials = this.draftCredentials().map((c) => {
      const copy = { ...c };
      if (!copy.password) {
        delete copy.password;
      }
      return copy;
    });

    return {
      name: this.draftName().trim(),
      slug: this.draftSlug().trim() || undefined,
      kind: this.draftKind(),
      protected: this.draftProtected(),
      description: this.draftDescription().trim() || undefined,
      baseUrl: this.draftBaseUrl().trim() || undefined,
      healthUrl: this.draftHealthUrl().trim() || undefined,
      loginUrl: this.draftLoginUrl().trim() || undefined,
      testRoutes,
      kubeContext: this.draftKubeContext().trim() || undefined,
      kubeNamespace: this.draftKubeNamespace().trim() || undefined,
      links: this.draftLinks(),
      credentials,
      database: db,
    };
  }

  async saveEnvironment(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !this.draftName().trim()) return;

    this.savingEnv.set(true);
    this.errorMsg.set(null);
    try {
      const payload = this.buildEnvironmentInput();
      if (this.isCreatingNew()) {
        const created = await this.api.createEnvironment(wsId, payload);
        this.environments.update((list) => [...list, created]);
        this.isCreatingNew.set(false);
        this.selectedEnvId.set(created.id);
        this.applyEnvToDraft(created);
        this.toast.success(`Umgebung „${created.name}“ wurde angelegt.`);
      } else {
        const envId = this.selectedEnvId();
        if (!envId) return;
        const updated = await this.api.updateEnvironment(wsId, envId, payload);
        this.environments.update((list) =>
          list.map((item) => (item.id === updated.id ? updated : item)),
        );
        this.applyEnvToDraft(updated);
        this.toast.success(`Umgebung „${updated.name}“ gespeichert.`);
      }
    } catch (err) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.savingEnv.set(false);
    }
  }

  async deleteSelectedEnvironment(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Umgebung „${env.name}“ löschen?`,
        body: env.protected
          ? `ACHTUNG: „${env.name}“ ist als geschützt markiert. Die Umgebung wird dauerhaft entfernt.`
          : `Die Umgebung „${env.name}“ wird dauerhaft entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingEnv.set(true);
    this.errorMsg.set(null);
    try {
      await this.api.deleteEnvironment(wsId, env.id);
      const remaining = this.environments().filter((e) => e.id !== env.id);
      this.environments.set(remaining);
      if (remaining.length > 0) {
        this.selectEnvironment(remaining[0].id);
      } else {
        this.selectedEnvId.set(null);
      }
      this.toast.success(`Umgebung „${env.name}“ gelöscht.`);
    } catch (err) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.deletingEnv.set(false);
    }
  }

  // --- Links helpers ---
  onNewLinkKindChange(kind: EnvResourceLinkKind): void {
    this.newLinkKind.set(kind);
    this.newLinkTarget.set('');
    this.newLinkLabel.set('');
    this.newLinkUrl.set('');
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

    const link: EnvResourceLink = {
      id: makeClientId('lnk'),
      kind: this.newLinkKind(),
      label,
      target,
      url: this.newLinkUrl().trim() || undefined,
      notes: this.newLinkNotes().trim() || undefined,
    };
    this.draftLinks.update((list) => [...list, link]);
    this.newLinkLabel.set('');
    this.newLinkTarget.set('');
    this.newLinkUrl.set('');
    this.newLinkNotes.set('');
  }

  removeLink(id: string): void {
    this.draftLinks.update((list) => list.filter((l) => l.id !== id));
  }

  // --- Live Health Check ---
  async probeSelectedEnvHealth(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.probingHealthFor.set(env.id);
    try {
      const res = await this.api.probeHealth(wsId, env.id);
      this.healthByEnv.update((cache) => ({ ...cache, [env.id]: res }));
      if (res.ok) {
        this.toast.success(
          `${env.name}: ${res.statusCode} ${res.statusText || 'OK'} (${res.latencyMs} ms)`,
        );
      }
    } catch (err) {
      const fallback: EnvHealthProbeResult = {
        ok: false,
        url: env.healthUrl || env.baseUrl || '',
        statusCode: 0,
        statusText: 'Fehler',
        latencyMs: 0,
        error: extractError(err),
        checkedAt: new Date().toISOString(),
      };
      this.healthByEnv.update((cache) => ({ ...cache, [env.id]: fallback }));
    } finally {
      if (this.probingHealthFor() === env.id) {
        this.probingHealthFor.set(null);
      }
    }
  }

  healthBadgeText(res: EnvHealthProbeResult): string {
    if (res.ok) {
      const status = res.statusCode
        ? `${res.statusCode} ${res.statusText || 'OK'}`.trim()
        : 'OK';
      return `${status} · ${res.latencyMs} ms`;
    }
    if (res.statusCode > 0) {
      const status = `${res.statusCode} ${res.statusText || 'Fehler'}`.trim();
      return res.latencyMs > 0 ? `${status} · ${res.latencyMs} ms` : status;
    }
    return res.error ? `Fehler: ${res.error.slice(0, 48)}` : 'Nicht erreichbar';
  }

  // --- Tab 2: K8s ---
  async loadK8sSnapshot(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.loadingK8s.set(true);
    const req = ++this.envReqs.k8s;
    this.errorMsg.set(null);
    try {
      const snap = await this.api.getEnvironmentK8s(wsId, env.id);
      if (this.selectedEnvId() !== env.id) return;
      this.k8sSnapshot.set({
        namespace: snap.namespace ?? env.kubeNamespace ?? '',
        kubeContext: snap.kubeContext ?? env.kubeContext ?? '',
        pods: snap.pods ?? [],
        deployments: snap.deployments ?? [],
        services: snap.services ?? [],
        ingresses: snap.ingresses ?? [],
        error: snap.error,
      });
    } catch (err) {
      if (this.selectedEnvId() !== env.id) return;
      this.errorMsg.set(extractError(err));
    } finally {
      if (req === this.envReqs.k8s) this.loadingK8s.set(false);
    }
  }

  async loadPodLogs(podName: string, tail = 120): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env || !podName) return;

    this.selectedPodLogName.set(podName);
    this.loadingPodLogs.set(true);
    this.podLogsError.set(null);
    try {
      const res = await this.api.getK8sPodLogs(wsId, env.id, podName, tail);
      if (this.selectedPodLogName() === podName) {
        this.podLogs.set(res);
      }
    } catch (err) {
      if (this.selectedPodLogName() === podName) {
        this.podLogsError.set(extractError(err));
      }
    } finally {
      this.loadingPodLogs.set(false);
    }
  }

  closePodLogs(): void {
    this.selectedPodLogName.set(null);
    this.podLogs.set(null);
    this.podLogsError.set(null);
    this.loadingPodLogs.set(false);
  }

  // --- Tab 3: Credentials & Browser Test ---
  editCredential(cred: EnvCredential): void {
    this.editingCredId.set(cred.id);
    this.credLabel.set(cred.label ?? '');
    this.credRole.set(cred.role ?? '');
    this.credUsername.set(cred.username ?? '');
    this.credPassword.set('');
    this.credLoginUrl.set(cred.loginUrl ?? '');
    this.credContext.set(cred.context ?? cred.notes ?? '');
  }

  resetCredentialForm(): void {
    this.editingCredId.set(null);
    this.credLabel.set('');
    this.credRole.set('');
    this.credUsername.set('');
    this.credPassword.set('');
    this.credLoginUrl.set('');
    this.credContext.set('');
  }

  async saveCredential(): Promise<void> {
    const label = this.credLabel().trim();
    const username = this.credUsername().trim();
    if (!label || !username) return;

    const editId = this.editingCredId();
    if (editId) {
      this.draftCredentials.update((list) =>
        list.map((c) => {
          if (c.id !== editId) return c;
          return {
            ...c,
            label,
            role: this.credRole().trim() || undefined,
            username,
            password: this.credPassword() ? this.credPassword() : undefined,
            loginUrl: this.credLoginUrl().trim() || undefined,
            context: this.credContext().trim() || undefined,
          };
        }),
      );
    } else {
      const created: EnvCredential = {
        id: makeClientId('cred'),
        label,
        role: this.credRole().trim() || undefined,
        username,
        password: this.credPassword() || undefined,
        loginUrl: this.credLoginUrl().trim() || undefined,
        context: this.credContext().trim() || undefined,
      };
      this.draftCredentials.update((list) => [...list, created]);
    }

    this.resetCredentialForm();
    await this.saveEnvironment();
  }

  async deleteCredential(credId: string): Promise<void> {
    this.draftCredentials.update((list) => list.filter((c) => c.id !== credId));
    if (this.browserTestCredId() === credId) {
      this.browserTestCredId.set('');
    }
    await this.saveEnvironment();
  }

  async runBrowserTest(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.runningBrowserTest.set(true);
    this.errorMsg.set(null);
    try {
      const res = await this.api.runBrowserTest(wsId, env.id, {
        mode: this.browserTestMode(),
        url: this.browserTestUrl().trim() || env.baseUrl || undefined,
        credentialId: this.browserTestCredId() || undefined,
        instructions: this.browserTestInstructions().trim() || undefined,
        provider: this.state.activeProvider() || undefined,
      });
      this.browserTestResult.set(res);
      this.toast.success(
        res.mode === 'ai_qa'
          ? 'KI Browser-QA Agent wurde gestartet.'
          : 'Browser-Audit abgeschlossen.',
      );
    } catch (err) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.runningBrowserTest.set(false);
    }
  }

  // --- Tab 4: PostgreSQL Studio ---
  async testDbConnection(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.testingDb.set(true);
    const req = ++this.envReqs.db;
    this.dbTestResult.set(null);
    try {
      const res = await this.api.testDatabase(wsId, env.id);
      if (this.selectedEnvId() !== env.id) return;
      this.dbTestResult.set(res);
    } catch (err) {
      if (this.selectedEnvId() !== env.id) return;
      this.dbTestResult.set({ ok: false, error: extractError(err) });
    } finally {
      if (req === this.envReqs.db) this.testingDb.set(false);
    }
  }

  async loadDbTables(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.loadingTables.set(true);
    const req = ++this.envReqs.tables;
    this.dbTablesError.set(null);
    try {
      const res = await this.api.listDatabaseTables(wsId, env.id);
      if (this.selectedEnvId() !== env.id) return;
      this.dbTables.set(res.tables ?? []);
      this.dbTablesAccessPath.set(res.accessPath ?? '');
      if (res.error) {
        this.dbTablesError.set(res.error);
      }
    } catch (err) {
      if (this.selectedEnvId() !== env.id) return;
      this.dbTablesError.set(extractError(err));
    } finally {
      if (req === this.envReqs.tables) this.loadingTables.set(false);
    }
  }

  selectDbTable(tbl: DBTableInfo): void {
    const schema = tbl.schema || 'public';
    this.sqlQuery.set(`SELECT * FROM "${schema}"."${tbl.name}" LIMIT 50;`);
  }

  onSqlKeydown(ev: KeyboardEvent): void {
    if ((ev.ctrlKey || ev.metaKey) && ev.key === 'Enter') {
      ev.preventDefault();
      void this.runSqlQuery();
    }
  }

  async runSqlQuery(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    const query = this.sqlQuery().trim();
    if (!wsId || !env || !query) return;

    this.runningQuery.set(true);
    const req = ++this.envReqs.query;
    try {
      const res = await this.api.queryDatabase(wsId, env.id, {
        query,
        maxRows: this.sqlMaxRows() || 100,
      });
      if (this.selectedEnvId() !== env.id) return;
      this.queryResult.set(res);
    } catch (err) {
      if (this.selectedEnvId() !== env.id) return;
      this.queryResult.set({ ok: false, error: extractError(err) });
    } finally {
      if (req === this.envReqs.query) this.runningQuery.set(false);
    }
  }

  formatCell(val: unknown): string {
    if (val === null || val === undefined) return 'NULL';
    if (typeof val === 'object') return JSON.stringify(val);
    return String(val);
  }

  async loadDbSnippets(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.loadingSnippets.set(true);
    this.snippetsError.set(null);
    try {
      const res = await this.api.listDBSnippets(wsId, env.id);
      if (this.selectedEnvId() === env.id) {
        this.dbSnippets.set(res.snippets ?? []);
      }
    } catch (err) {
      this.snippetsError.set(extractError(err));
    } finally {
      this.loadingSnippets.set(false);
    }
  }

  applySnippet(snippet: EnvSQLSnippet): void {
    this.sqlQuery.set(snippet.query);
  }

  applyAndRunSnippet(snippet: EnvSQLSnippet): void {
    this.sqlQuery.set(snippet.query);
    void this.runSqlQuery();
  }

  toggleSaveSnippetForm(): void {
    const next = !this.showSaveSnippetForm();
    if (next) {
      this.snippetName.set('');
      this.snippetDescription.set('');
      this.snippetCategory.set('custom');
    }
    this.showSaveSnippetForm.set(next);
  }

  async saveCurrentQueryAsSnippet(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    const name = this.snippetName().trim();
    const query = this.sqlQuery().trim();
    if (!wsId || !env || !name || !query) return;

    this.savingSnippet.set(true);
    this.snippetsError.set(null);
    try {
      const created = await this.api.createDBSnippet(wsId, env.id, {
        name,
        description: this.snippetDescription().trim() || undefined,
        query,
        category: this.snippetCategory().trim() || 'custom',
      });
      this.dbSnippets.update((list) => [...list, created]);
      this.showSaveSnippetForm.set(false);
      this.snippetName.set('');
      this.snippetDescription.set('');
      this.toast.success(`Snippet „${created.name}“ gespeichert.`);
    } catch (err) {
      this.snippetsError.set(extractError(err));
    } finally {
      this.savingSnippet.set(false);
    }
  }

  async deleteDbSnippet(snippet: EnvSQLSnippet): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.deletingSnippetId.set(snippet.id);
    this.snippetsError.set(null);
    try {
      await this.api.deleteDBSnippet(wsId, env.id, snippet.id);
      this.dbSnippets.update((list) => list.filter((s) => s.id !== snippet.id));
      this.toast.success(`Snippet „${snippet.name}“ gelöscht.`);
    } catch (err) {
      this.snippetsError.set(extractError(err));
    } finally {
      if (this.deletingSnippetId() === snippet.id) {
        this.deletingSnippetId.set(null);
      }
    }
  }

  isBuiltInSnippet(snippet: EnvSQLSnippet): boolean {
    return Boolean(
      snippet.builtIn ||
        snippet.builtin ||
        snippet.id.startsWith('builtin'),
    );
  }

  // --- Tab 5: Knowledge Base ---
  async addKnowledgeEntry(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    const title = this.kbTitle().trim();
    const content = this.kbContent().trim();
    if (!wsId || !env || !title || !content) return;

    const tags = this.kbTags()
      .split(',')
      .map((t) => t.trim())
      .filter(Boolean);

    this.savingKb.set(true);
    this.errorMsg.set(null);
    try {
      const res = await this.api.addKnowledge(wsId, env.id, {
        category: this.kbCategory(),
        title,
        content,
        tags,
      });
      if (res.environment) {
        this.environments.update((list) =>
          list.map((item) => (item.id === res.environment.id ? res.environment : item)),
        );
      } else if (res.entry) {
        this.environments.update((list) =>
          list.map((item) =>
            item.id === env.id
              ? { ...item, knowledge: [...(item.knowledge ?? []), res.entry] }
              : item,
          ),
        );
      }
      this.kbTitle.set('');
      this.kbContent.set('');
      this.kbTags.set('');
      this.toast.success('Wissenseintrag gespeichert.');
    } catch (err) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.savingKb.set(false);
    }
  }

  async deleteKnowledgeEntry(entryId: string): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    try {
      await this.api.deleteKnowledge(wsId, env.id, entryId);
      this.environments.update((list) =>
        list.map((item) =>
          item.id === env.id
            ? {
                ...item,
                knowledge: (item.knowledge ?? []).filter((k) => k.id !== entryId),
              }
            : item,
        ),
      );
      this.toast.success('Wissenseintrag gelöscht.');
    } catch (err) {
      this.errorMsg.set(extractError(err));
    }
  }

  // --- UI Helpers ---
  kindLabel(kind: EnvKind): string {
    return KIND_LABELS[kind] ?? kind.toUpperCase();
  }

  kindBadgeStatus(kind: EnvKind): ZBadgeStatus {
    switch (kind) {
      case 'prod':
        return 'danger';
      case 'dev':
        return 'success';
      case 'staging':
        return 'info';
      case 'qa':
        return 'warning';
      default:
        return 'neutral';
    }
  }

  dbAccessLabel(mode: DBAccessMode): string {
    return DB_ACCESS_LABELS[mode] ?? mode;
  }

  formatLinkKind(kind: string): string {
    const raw = (kind ?? '').trim();
    if (!raw) return 'Verknüpfung';
    const key = raw.toLowerCase();
    if (LINK_KIND_LABELS[key]) {
      return LINK_KIND_LABELS[key];
    }
    const tokenMap: Record<string, string> = {
      k8s: 'Kubernetes',
      ssh: 'SSH',
      git: 'Git',
      db: 'DB',
      url: 'URL',
      api: 'API',
      ui: 'UI',
      sql: 'SQL',
    };
    return key
      .split(/[_-]+/)
      .filter(Boolean)
      .map((part) => tokenMap[part] ?? part.charAt(0).toUpperCase() + part.slice(1))
      .join('-');
  }

  linkKindLabel(kind: string): string {
    return this.formatLinkKind(kind);
  }

  knowledgeCategoryLabel(cat: string): string {
    return KNOWLEDGE_CATEGORY_LABELS[cat] ?? cat;
  }

  sourceBadgeStatus(source: string): ZBadgeStatus {
    switch (source) {
      case 'agent':
        return 'info';
      case 'browser':
        return 'warning';
      default:
        return 'neutral';
    }
  }

  podPhaseStatus(phase: string): ZBadgeStatus {
    const p = (phase || '').toLowerCase();
    if (p === 'running' || p === 'succeeded') return 'success';
    if (p === 'pending') return 'warning';
    return 'danger';
  }

  findingSeverityStatus(sev: string): ZBadgeStatus {
    const s = (sev || '').toLowerCase();
    if (s === 'critical' || s === 'error') return 'danger';
    if (s === 'warning') return 'warning';
    return 'info';
  }
}
