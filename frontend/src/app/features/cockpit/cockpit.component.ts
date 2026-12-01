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
  ZAlertAction,
  ZAlertStatus,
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
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  ContextPressure,
  HandoffRecord,
  LayerAuditEntry,
  ProjectTask,
  QualityCheckResult,
  QualityReport,
  WorkspaceAuditReport,
  WorkspaceBundle,
  WorkspaceBundleImportResult,
  WorkspaceOptimizeReport,
} from '../../core/models';

interface CockpitPlaybook {
  id: 'env-setup' | 'pipeline' | 'chat' | 'graph' | 'optimize' | 'handoff' | 'telemetry';
  icon: string;
  title: string;
  description: string;
  badge: string;
  badgeStatus: ZBadgeStatus;
  ctaLabel: string;
  route?: string;
}

interface CliCommandItem {
  command: string;
  description: string;
}

interface DailyLoopStep {
  step: string;
  title: string;
  detail: string;
}

const PLAYBOOKS: readonly CockpitPlaybook[] = [
  {
    id: 'env-setup',
    icon: 'auto_awesome',
    title: 'KI-Umgebung & MCPs automatisch einrichten',
    description:
      'Erkennt Angular, React, Go, Python usw., trägt passende MCP-Server ein und lässt eine KI Kontext, Regeln & Subagents kalibrieren.',
    badge: 'Auto-MCP + KI',
    badgeStatus: 'info',
    ctaLabel: 'KI-Umgebungs-Architekt öffnen',
    route: '/env-setup',
  },
  {
    id: 'pipeline',
    icon: 'alt_route',
    title: 'Multi-Repo Feature bauen',
    description:
      'Starte eine koordinierte Pipeline über Backend, Frontend & Infra mit automatischem Diff-Review und verknüpften PRs.',
    badge: 'Neon + Hydrogen',
    badgeStatus: 'info',
    ctaLabel: 'Pipeline starten',
    route: '/pipelines',
  },
  {
    id: 'chat',
    icon: 'smart_toy',
    title: 'Aufgabe / Bug im Chat lösen',
    description:
      'Direkter Agenten-Chat mit Live-Kontext-Vorschau, Ziel-Repo-Wahl und fertigen Workflow-Vorlagen.',
    badge: 'Neon / Hydrogen',
    badgeStatus: 'info',
    ctaLabel: 'Mission Control öffnen',
    route: '/mission-control',
  },
  {
    id: 'graph',
    icon: 'account_tree',
    title: 'Codebase per Graph verstehen',
    description:
      'Architektur-Hubs, Subsysteme und Pfad-Tracer gezielt abfragen statt ganze Repositories einzulesen.',
    badge: 'Graph · weniger Tokens',
    badgeStatus: 'success',
    ctaLabel: 'Code-Graph öffnen',
    route: '/graph',
  },
  {
    id: 'optimize',
    icon: 'auto_fix_high',
    title: 'Alle Repos AI-optimal einrichten',
    description:
      'Erstellt Code-Graph, .agentsignore, Contracts & .agents/HANDOFF.md in allen Ebenen — .claude/ bleibt unberührt.',
    badge: 'Lokal · 0 Tokens',
    badgeStatus: 'success',
    ctaLabel: 'Alle Repos optimieren',
  },
  {
    id: 'handoff',
    icon: 'compress',
    title: 'Kontext aufräumen (Handoff)',
    description:
      'Komprimiert den aktuellen Arbeitsstand in ein kompaktes Handoff-Dokument für eine frische, schnelle Session.',
    badge: 'Context-Guard',
    badgeStatus: 'warning',
    ctaLabel: 'Handoff erstellen',
  },
  {
    id: 'telemetry',
    icon: 'analytics',
    title: 'Token-Verbrauch & Kosten prüfen',
    description:
      'Sieh auf einen Blick, welche Workflows, Agenten und Projekte heute Tokens nutzen und steuere Budgets.',
    badge: 'Telemetrie',
    badgeStatus: 'neutral',
    ctaLabel: 'Telemetrie öffnen',
    route: '/telemetry',
  },
];

const DAILY_LOOP_STEPS: readonly DailyLoopStep[] = [
  {
    step: '1',
    title: 'Repo optimieren',
    detail: 'Code Knowledge Graph, .agentsignore, Contracts & .agents/HANDOFF.md mit 1 Klick aufbauen.',
  },
  {
    step: '2',
    title: 'Task / Pipeline starten',
    detail: 'Mit Neon + Hydrogen gezielt im Mission-Control-Chat oder als Multi-Repo-Pipeline umsetzen.',
  },
  {
    step: '3',
    title: 'Kontext-Wächter & Handoff',
    detail: 'Bei hohem Kontext-Druck per 1 Klick komprimieren und ohne Qualitätsverlust frisch weiterarbeiten.',
  },
  {
    step: '4',
    title: 'Diff-Review & Linked PRs',
    detail: 'Änderungen je Repository prüfen und verknüpfte Pull Requests direkt aus Zenit Ops erstellen.',
  },
];

const CLI_COMMANDS: readonly CliCommandItem[] = [
  {
    command: 'zenit-ops doctor',
    description: 'Prüft Provider-CLIs, Git, Daemon-Status und Projekt-Gesundheit',
  },
  {
    command: 'zenit-ops optimize . --hook',
    description: 'Richtet AI-Readiness, Graph, .agentsignore und Git-Hook lokal ein',
  },
  {
    command: 'zenit-ops graph .',
    description: 'Baut den Code Knowledge Graph für das aktuelle Repository neu auf',
  },
  {
    command: 'zenit-ops handoff .',
    description: 'Erzeugt ein frisches .agents/HANDOFF.md für kompakte Sessions',
  },
];

@Component({
  selector: 'app-cockpit',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZMetrics,
    ZMetric,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZInput,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
    ZDisclosure,
    ZTableContainer,
    ZTable,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .cp-welcome-steps {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
      margin-top: var(--space-4);
      text-align: left;
    }

    .cp-welcome-step {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
    }

    .cp-step-num {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: var(--space-5);
      height: var(--space-5);
      border-radius: var(--radius-full);
      background: var(--accent-subtle);
      color: var(--accent-text);
      font-family: var(--font-mono);
      font-weight: 600;
      flex-shrink: 0;
    }

    .cp-alerts-stack {
      display: grid;
      gap: var(--space-3);
    }

    .cp-playbook-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
    }

    .cp-playbook-card {
      display: grid;
      grid-template-rows: auto 1fr auto;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      transition: background-color 120ms ease, border-color 120ms ease;
      min-width: 0;
    }

    .cp-playbook-card:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .cp-playbook-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .cp-playbook-icon {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: var(--control-sm);
      height: var(--control-sm);
      border-radius: var(--radius-sm);
      background: var(--surface);
      border: 1px solid var(--border);
      color: var(--text);
      flex-shrink: 0;
    }

    .cp-playbook-body {
      display: grid;
      gap: var(--space-1);
      align-content: start;
    }

    .cp-playbook-desc {
      margin: 0;
      color: var(--text-muted);
    }

    .cp-playbook-actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .cp-score-cell {
      display: grid;
      gap: var(--space-1);
      min-width: calc(var(--space-9) * 1.4);
    }

    .cp-progress-track {
      height: var(--space-1);
      width: 100%;
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-full);
      overflow: hidden;
    }

    .cp-progress-fill {
      height: 100%;
      border-radius: var(--radius-full);
      background: var(--info);
      transition: width 200ms ease, background-color 150ms ease;
    }

    .cp-progress-fill--success {
      background: var(--success);
    }

    .cp-progress-fill--warning {
      background: var(--warning);
    }

    .cp-progress-fill--danger {
      background: var(--danger);
    }

    .cp-opt-summary {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3) var(--space-4);
      background: var(--success-subtle);
      border: 1px solid var(--border);
      border-left: 3px solid var(--success);
      border-radius: var(--radius-md);
      margin-bottom: var(--space-4);
    }

    .cp-opt-summary__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .cp-loop-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
      margin-bottom: var(--space-4);
    }

    .cp-loop-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
    }

    .cp-loop-title {
      display: flex;
      align-items: center;
      gap: var(--space-2);
    }

    .cp-cli-list {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
    }

    .cp-cli-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .cp-cli-info {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
    }

    .cp-cli-cmd {
      color: var(--text);
      word-break: break-all;
    }

    .cp-muted-p {
      margin: 0;
      color: var(--text-muted);
    }

    .cp-quality-summary {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--success);
      border-radius: var(--radius-md);
      margin-bottom: var(--space-4);
    }

    .cp-quality-summary--failed {
      background: var(--danger-subtle);
      border-left-color: var(--danger);
    }

    .cp-quality-list {
      display: grid;
      gap: var(--space-3);
    }

    .cp-quality-row {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--success);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .cp-quality-row--failed {
      background: var(--danger-subtle);
      border-left-color: var(--danger);
    }

    .cp-quality-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .cp-quality-row__info {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
    }

    .cp-quality-row__actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      flex-shrink: 0;
    }

    .cp-quality-output {
      padding-top: var(--space-2);
    }

    .cp-blueprint-grid {
      display: grid;
      gap: var(--space-4);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 960px) {
      .cp-blueprint-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .cp-blueprint-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }

    .cp-blueprint-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .cp-blueprint-notes {
      display: grid;
      gap: var(--space-1);
      margin: 0;
      padding-left: var(--space-4);
      color: var(--text-muted);
    }

    .cp-blueprint-checks {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .cp-blueprint-file-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .cp-blueprint-file-input {
      position: absolute;
      width: 1px;
      height: 1px;
      padding: 0;
      margin: -1px;
      overflow: hidden;
      clip: rect(0, 0, 0, 0);
      white-space: nowrap;
      border: 0;
    }

    .cp-blueprint-pre {
      margin: 0;
      padding: var(--space-3);
      max-height: calc(var(--space-9) * 3.8);
      overflow: auto;
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      white-space: pre;
    }

    .cp-blueprint-result {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--success-subtle);
      border: 1px solid var(--border);
      border-left: 3px solid var(--success);
      border-radius: var(--radius-sm);
    }

    .cp-blueprint-result--dry {
      background: var(--accent-subtle);
      border-left-color: var(--info);
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header title="Projekt-Cockpit" [sub]="headerSubtitle()">
        <button
          zBtn="ghost"
          size="sm"
          type="button"
          [loading]="loadingDashboard()"
          (click)="refreshCockpit()"
        >
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>

        <a zBtn="secondary" size="sm" routerLink="/env-setup">
          <z-icon name="auto_awesome" size="sm" />
          KI-Umgebungs-Architekt
        </a>

        <a zBtn="secondary" size="sm" routerLink="/setup">
          <z-icon name="add_circle" size="sm" />
          + Projekt &amp; Session
        </a>

        @if (state.selectedWorkspace()) {
          <button
            zBtn="primary"
            size="sm"
            type="button"
            [loading]="optimizingAll()"
            (click)="optimizeAll()"
          >
            <z-icon name="auto_fix_high" size="sm" />
            Alle Repos optimieren
          </button>
        }
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-panel title="Schnellstart in 3 Schritten" headingLevel="2">
          <z-empty-state title="Noch kein Projekt eingerichtet">
            Verbinde dein erstes lokales Repository oder ein Multi-Repo-Projekt, um Code Knowledge Graph, AI-Readiness, Kontext-Wächter und Pipelines per 1-Klick zu nutzen.

            <div class="cp-welcome-steps">
              <div class="cp-welcome-step">
                <div class="cp-loop-title">
                  <span class="cp-step-num caption">1</span>
                  <span class="title-sm">Repos auswählen</span>
                </div>
                <p class="body-sm cp-muted-p">
                  Einzelnes Repository oder zusammenhängende Ebenen (Backend, Frontend, Infra) im Assistenten wählen.
                </p>
              </div>
              <div class="cp-welcome-step">
                <div class="cp-loop-title">
                  <span class="cp-step-num caption">2</span>
                  <span class="title-sm">AI-Readiness aktivieren</span>
                </div>
                <p class="body-sm cp-muted-p">
                  Zenit Ops erstellt Code-Graph, .agentsignore &amp; .agents/HANDOFF.md — ohne .claude/ zu verändern.
                </p>
              </div>
              <div class="cp-welcome-step">
                <div class="cp-loop-title">
                  <span class="cp-step-num caption">3</span>
                  <span class="title-sm">Direkt losarbeiten</span>
                </div>
                <p class="body-sm cp-muted-p">
                  Starte Aufgaben im Chat oder als Multi-Repo-Pipeline mit Live-Telemetrie und Context-Guard.
                </p>
              </div>
            </div>

            <a zBtn="primary" routerLink="/setup" zEmptyAction>
              <z-icon name="rocket_launch" size="sm" />
              Projekt &amp; Session einrichten
            </a>
          </z-empty-state>
        </z-panel>
      } @else {
        @let ws = state.selectedWorkspace()!;

        <!-- 1. Projekt-Gesundheit Hero -->
        <z-panel title="Projekt-Gesundheit" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (auditAll(); as a) {
              <z-badge [status]="readinessBadgeStatus(a.averageScore)" [dot]="true">
                Note {{ a.grade }} · {{ a.readyRepos }}/{{ a.totalRepos }} optimal
              </z-badge>
            }
            @if (pressure(); as p) {
              <z-badge [status]="pressureBadgeStatus(p.level)" [dot]="true">
                Kontext {{ pressureLevelLabel(p.level) }}
              </z-badge>
            }
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="creatingHandoff()"
              (click)="quickHandoff()"
            >
              <z-icon name="compress" size="sm" />
              Handoff erstellen
            </button>
            <a zBtn="ghost" size="sm" routerLink="/graph">
              Handoff-Hub
            </a>
          </div>

          <z-metrics>
            <z-metric
              label="AI-Readiness Score"
              [value]="auditAll() ? '' + auditAll()!.averageScore : '—'"
              [unit]="auditAll() ? '%' : ''"
              [sub]="readinessSub()"
            />
            <z-metric
              label="Kontext-Wächter"
              [value]="pressure() ? formatPercent(pressure()!.percentUsed) : '—'"
              [unit]="pressure() ? '%' : ''"
              [percent]="pressure() ? clampPercent(pressure()!.percentUsed) : null"
              [sub]="pressureSub()"
            />
            <z-metric
              label="Offene Aufgaben"
              [value]="'' + openTasksCount()"
              [sub]="tasksSub()"
            />
            <z-metric
              label="Tokens heute"
              [value]="todayTokensDisplay()"
              [sub]="todayTokensSub()"
            />
          </z-metrics>
        </z-panel>

        <!-- 2. Proaktive Hinweise -->
        @if (auditError() || showReadinessBanner() || pressure()?.recommendHandoff || lastHandoff()) {
          <div class="cp-alerts-stack">
            @if (auditError(); as err) {
              <z-alert status="danger" title="Status konnte nicht vollständig geladen werden" icon="error">
                {{ err }}
                <button zBtn="secondary" size="sm" type="button" zAlertAction (click)="refreshCockpit()">
                  Erneut laden
                </button>
              </z-alert>
            }

            @if (showReadinessBanner() && auditAll(); as a) {
              <z-alert
                [status]="readinessAlertStatus(a.averageScore)"
                [title]="'AI-Readiness bei ' + a.averageScore + '\u00a0% (Note ' + a.grade + ') — noch Potenzial in ' + (a.totalRepos - a.readyRepos) + ' ' + (a.totalRepos - a.readyRepos === 1 ? 'Repo' : 'Repos')"
                icon="auto_fix_high"
              >
                Erstellt automatisch den Code Knowledge Graph, .agentsignore, .agents/HANDOFF.md und Contracts über alle Layer-Repos hinweg — deine bestehenden .claude/-Dateien bleiben garantiert unberührt.
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  zAlertAction
                  [loading]="optimizingAll()"
                  (click)="optimizeAll()"
                >
                  Alle Repos jetzt auf 100&nbsp;% AI-Readiness einrichten
                </button>
              </z-alert>
            }

            @if (pressure()?.recommendHandoff && pressure(); as p) {
              <z-alert
                [status]="pressureAlertStatus(p.level)"
                [title]="'Kontext-Fenster bei ' + formatPercent(p.percentUsed) + '\u00a0% — frisches Handoff empfohlen'"
                icon="warning"
              >
                {{ p.message }} Komprimiere den aktuellen Stand jetzt als Handoff, damit der nächste Agenten-Lauf wieder schnell und präzise startet.
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  zAlertAction
                  [loading]="creatingHandoff()"
                  (click)="quickHandoff()"
                >
                  Kontext jetzt als Handoff komprimieren
                </button>
              </z-alert>
            }

            @if (lastHandoff(); as h) {
              <z-alert
                status="success"
                [title]="'Handoff gespeichert: ' + (h.title || 'Aktueller Projektstand')"
                icon="check_circle"
              >
                Kompaktes .agents/HANDOFF.md erstellt (~{{ formatNumber(h.tokenEstimate) }} Tokens, ca. {{ formatNumber(h.savedTokensEstimate) }} Tokens eingespart). Du kannst im Handoff-Hub direkt eine frische Session fortsetzen.
                <a zBtn="secondary" size="sm" routerLink="/graph" zAlertAction>
                  Im Handoff-Hub öffnen
                </a>
              </z-alert>
            }
          </div>
        }

        <!-- 3. Was möchtest du jetzt tun? — fertige 1-Klick Playbooks -->
        <z-panel title="Was möchtest du jetzt tun?" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="neutral">{{ playbooks.length }} Schnellaktionen · {{ ws.name }}</z-badge>
          </div>

          <div class="cp-playbook-grid">
            @for (pb of playbooks; track pb.id) {
              <article class="cp-playbook-card">
                <div class="cp-playbook-head">
                  <span class="cp-playbook-icon" aria-hidden="true">
                    <z-icon [name]="pb.icon" size="sm" />
                  </span>
                  <z-badge [status]="pb.badgeStatus">{{ pb.badge }}</z-badge>
                </div>

                <div class="cp-playbook-body">
                  <h3 class="title-sm" style="margin: 0;">{{ pb.title }}</h3>
                  <p class="body-sm cp-playbook-desc">{{ pb.description }}</p>
                </div>

                <div class="cp-playbook-actions">
                  @if (pb.route) {
                    <a zBtn="secondary" size="sm" [routerLink]="pb.route">
                      {{ pb.ctaLabel }}
                      <z-icon name="arrow_forward" size="sm" />
                    </a>
                  } @else if (pb.id === 'optimize') {
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="optimizingAll()"
                      (click)="optimizeAll()"
                    >
                      <z-icon name="auto_fix_high" size="sm" />
                      {{ pb.ctaLabel }}
                    </button>
                  } @else if (pb.id === 'handoff') {
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="creatingHandoff()"
                      (click)="quickHandoff()"
                    >
                      <z-icon name="compress" size="sm" />
                      {{ pb.ctaLabel }}
                    </button>
                    <a zBtn="ghost" size="sm" routerLink="/graph">
                      Zum Hub
                    </a>
                  }
                </div>
              </article>
            }
          </div>
        </z-panel>

        <!-- 4. Qualitäts-Check (Tests & Builds über alle Repos) -->
        <z-panel title="Qualitäts-Check (Tests &amp; Builds über alle Repos)" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (qualityReport(); as qr) {
              <z-badge [status]="qr.passed ? 'success' : 'danger'" [dot]="true">
                {{ qr.passed ? 'Bestanden' : 'Fehlgeschlagen' }}
              </z-badge>
              <z-badge [status]="qr.failedChecks > 0 ? 'danger' : 'success'">
                {{ qr.passedChecks }} / {{ qr.totalChecks }}
              </z-badge>
            }
            <button
              zBtn="primary"
              size="sm"
              type="button"
              [loading]="runningQuality()"
              [disabled]="runningQuality()"
              (click)="runQualityChecks()"
            >
              <z-icon name="fact_check" size="sm" />
              Alle Checks starten
            </button>
          </div>

          @if (qualityError(); as qErr) {
            <div style="margin-bottom: var(--space-3);">
              <z-alert status="danger" title="Qualitäts-Check fehlgeschlagen" icon="error">
                {{ qErr }}
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  zAlertAction
                  [loading]="runningQuality()"
                  (click)="runQualityChecks()"
                >
                  Erneut versuchen
                </button>
              </z-alert>
            </div>
          }

          @if (qualityReport(); as qr) {
            <div
              class="cp-quality-summary"
              [class.cp-quality-summary--failed]="!qr.passed"
              role="status"
            >
              <div class="z-cluster">
                <z-badge [status]="qr.passed ? 'success' : 'danger'" [dot]="true">
                  {{ qr.passed ? 'Bestanden' : 'Fehlgeschlagen' }}
                </z-badge>
                <z-badge [status]="qr.failedChecks > 0 ? 'warning' : 'success'">
                  {{ qr.passedChecks }} / {{ qr.totalChecks }} bestanden
                </z-badge>
                @if (qr.failedChecks > 0) {
                  <z-badge status="danger">
                    {{ qr.failedChecks }} fehlgeschlagen
                  </z-badge>
                }
                <z-badge status="neutral">
                  Laufzeit {{ formatDurationSec(qr.durationSec) }}
                </z-badge>
              </div>
              <span class="caption z-mono z-muted">
                Stand: {{ formatTimestamp(qr.createdAt) }}
              </span>
            </div>

            @if (qr.checks.length === 0) {
              <z-empty-state title="Keine automatischen Checks erkannt">
                In den verbundenen Repositories wurden keine unterstützten Test- oder Build-Skripte gefunden.
                <button
                  zBtn="secondary"
                  type="button"
                  zEmptyAction
                  [loading]="runningQuality()"
                  (click)="runQualityChecks()"
                >
                  Erneut prüfen
                </button>
              </z-empty-state>
            } @else {
              <div class="cp-quality-list">
                @for (check of qr.checks; track check.id) {
                  <article
                    class="cp-quality-row"
                    [class.cp-quality-row--failed]="!check.passed"
                  >
                    <div class="cp-quality-row__head">
                      <div class="cp-quality-row__info">
                        <div class="z-cluster">
                          <span class="title-sm">{{ check.layerName }}</span>
                          @if (check.stack) {
                            <z-badge status="info">{{ check.stack }}</z-badge>
                          }
                          <z-badge [status]="check.passed ? 'success' : 'danger'" [dot]="true">
                            {{ check.passed ? 'Bestanden' : 'Fehlgeschlagen' }}
                          </z-badge>
                          <span class="caption z-mono z-muted">
                            {{ formatDurationSec(check.durationSec) }}
                          </span>
                          @if (!check.passed) {
                            <span class="caption z-mono z-subtle">
                              Exit {{ check.exitCode }}
                            </span>
                          }
                        </div>

                        <div class="z-cluster">
                          <span class="body-sm">{{ check.name }}</span>
                          <code class="mono-sm cp-cli-cmd">{{ check.command }}</code>
                        </div>
                      </div>

                      <div class="cp-quality-row__actions">
                        @if (!check.passed) {
                          <button
                            zBtn="primary"
                            size="sm"
                            type="button"
                            [loading]="autofixingCheckId() === check.id"
                            [disabled]="autofixingCheckId() !== ''"
                            (click)="autofixCheck(check)"
                          >
                            <z-icon name="auto_fix_high" size="sm" />
                            Mit KI fixen
                          </button>
                        }
                      </div>
                    </div>

                    @if (check.output || !check.passed) {
                      <z-disclosure
                        [title]="check.passed ? 'Ausgabe anzeigen' : 'Fehlerausgabe anzeigen'"
                        [summary]="check.command"
                        [open]="isQualityCheckOpen(check)"
                        (openChange)="setQualityCheckOpen(check.id, $event)"
                      >
                        <div class="cp-quality-output">
                          <pre class="ops-pipe-log mono-sm">{{ check.output || '(Keine Konsolenausgabe erfasst)' }}</pre>
                        </div>
                      </z-disclosure>
                    }
                  </article>
                }
              </div>
            }
          } @else {
            <z-empty-state title="Noch kein Qualitäts-Check ausgeführt">
              Starte einen übergreifenden Test- &amp; Build-Lauf über alle verknüpften Repositories, um Fehler sofort zu erkennen und per 1-Klick mit KI zu beheben.
              <button
                zBtn="primary"
                type="button"
                zEmptyAction
                [loading]="runningQuality()"
                [disabled]="runningQuality()"
                (click)="runQualityChecks()"
              >
                <z-icon name="fact_check" size="sm" />
                Alle Checks starten
              </button>
            </z-empty-state>
          }
        </z-panel>

        <!-- 5. Multi-Repo Readiness Matrix -->
        <z-panel title="Multi-Repo Readiness Matrix" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (auditAll(); as a) {
              <z-badge [status]="readinessBadgeStatus(a.averageScore)">
                {{ a.readyRepos }} / {{ a.totalRepos }} Repos bereit
              </z-badge>
            }
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="optimizingAll()"
              (click)="optimizeAll()"
            >
              <z-icon name="auto_fix_high" size="sm" />
              Alle Repos optimieren
            </button>
            <a zBtn="ghost" size="sm" routerLink="/graph">
              Graph &amp; Details
            </a>
          </div>

          @if (lastOptimizeResult(); as opt) {
            <div class="cp-opt-summary" role="status">
              <div class="cp-opt-summary__head">
                <div class="z-cluster">
                  <z-icon name="check_circle" size="sm" />
                  <span class="title-sm">Optimierung abgeschlossen</span>
                  <z-badge status="success">
                    {{ opt.averageScoreBefore }}&nbsp;% → {{ opt.averageScoreAfter }}&nbsp;%
                    @if (opt.averageScoreAfter - opt.averageScoreBefore >= 0) {
                      (+{{ opt.averageScoreAfter - opt.averageScoreBefore }} Punkte)
                    }
                  </z-badge>
                  <z-badge status="info">Note {{ opt.gradeAfter }}</z-badge>
                </div>
                <span class="caption z-mono z-muted">
                  {{ formatNumber(opt.totalNodes) }} Knoten · {{ formatNumber(opt.totalEdges) }} Kanten · {{ opt.totalCreated }} erstellt · {{ opt.totalUpdated }} aktualisiert
                </span>
              </div>
              @if (opt.message) {
                <p class="body-sm cp-muted-p">{{ opt.message }}</p>
              }
            </div>
          }

          @if (auditAll(); as a) {
            @if (a.layers.length === 0) {
              <z-empty-state title="Keine Repositories gefunden">
                Prüfe die Repository-Pfade im Setup oder füge Layer hinzu, um die AI-Readiness pro Repo zu sehen.
                <a zBtn="secondary" routerLink="/repos" zEmptyAction>Repos verwalten</a>
              </z-empty-state>
            } @else {
              <z-table-container ariaLabel="AI-Readiness Matrix aller verknüpften Repositories">
                <table zTable>
                  <thead>
                    <tr>
                      <th>Repo / Ebene</th>
                      <th>AI-Readiness</th>
                      <th>Code-Graph</th>
                      <th>Hinweis</th>
                      <th>Aktion</th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (entry of a.layers; track entry.layerId + ':' + entry.repoPath) {
                      <tr>
                        <td>
                          <div class="z-cluster">
                            <span class="title-sm">{{ entry.layerName }}</span>
                            @if (entry.role) {
                              <z-badge status="info">{{ entry.role }}</z-badge>
                            }
                          </div>
                          <div class="caption z-mono z-subtle">{{ entry.repoPath }}</div>
                        </td>
                        <td>
                          <div class="cp-score-cell">
                            <div class="z-cluster">
                              <span class="mono-sm">{{ entry.audit.score }}&nbsp;%</span>
                              <z-badge [status]="readinessBadgeStatus(entry.audit.score)">
                                Note {{ entry.audit.grade }}
                              </z-badge>
                            </div>
                            <div
                              class="cp-progress-track"
                              role="progressbar"
                              aria-valuemin="0"
                              aria-valuemax="100"
                              [attr.aria-valuenow]="clampPercent(entry.audit.score)"
                              [attr.aria-label]="'AI-Readiness ' + entry.layerName"
                            >
                              <div
                                class="cp-progress-fill"
                                [class.cp-progress-fill--success]="entry.audit.score >= 80"
                                [class.cp-progress-fill--warning]="entry.audit.score >= 50 && entry.audit.score < 80"
                                [class.cp-progress-fill--danger]="entry.audit.score < 50"
                                [style.width.%]="clampPercent(entry.audit.score)"
                              ></div>
                            </div>
                          </div>
                        </td>
                        <td>
                          @if (entry.audit.graphExists) {
                            <div class="z-cluster">
                              <z-badge status="success" [dot]="true">Aktuell</z-badge>
                              @if (entry.audit.graphAgeHours !== undefined) {
                                <span class="caption z-muted">
                                  vor {{ formatHours(entry.audit.graphAgeHours) }}
                                </span>
                              }
                            </div>
                          } @else {
                            <z-badge status="warning" [dot]="true">Fehlt</z-badge>
                          }
                        </td>
                        <td>
                          @if (entry.audit.recommendations.length > 0) {
                            <span class="body-sm z-muted">{{ entry.audit.recommendations[0] }}</span>
                          } @else {
                            <span class="body-sm z-muted">Optimal eingerichtet</span>
                          }
                        </td>
                        <td>
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [loading]="optimizingLayerId() === entry.layerId"
                            [disabled]="optimizingAll()"
                            (click)="optimizeLayer(entry)"
                          >
                            <z-icon name="auto_fix_high" size="sm" />
                            Optimieren
                          </button>
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
              </z-table-container>
            }
          } @else {
            <p class="body-sm cp-muted-p">
              @if (loadingDashboard()) {
                Lade Multi-Repo AI-Readiness…
              } @else {
                Noch keine Audit-Daten geladen. Klicke oben auf „Aktualisieren“.
              }
            </p>
          }
        </z-panel>

        <!-- 6. Team-Blueprint (Export & Import) -->
        <z-panel title="Team-Blueprint (Export &amp; Import)" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="success" [dot]="true">100&nbsp;% secret-frei</z-badge>
            <z-badge status="neutral">JSON · Portabel</z-badge>
          </div>

          <div class="z-stack">
            <p class="body-sm cp-muted-p">
              Teile dein komplettes Workspace-Setup sauber im Team oder als Backup: exportierte Bundles enthalten ausschließlich
              <strong>Policies, gepinnte ADRs/Memory, Custom-Services, gespeicherte API-Requests und relative Layer-Strukturen</strong>
              — garantiert <strong>ohne</strong> Tokens, API-Keys, Passwörter, SSH-Schlüssel oder <code class="mono-sm">.env</code>-Werte.
            </p>

            <div class="cp-blueprint-grid">
              <!-- Export Card -->
              <section class="cp-blueprint-card" aria-label="Team-Blueprint exportieren">
                <div class="cp-blueprint-head">
                  <div class="z-cluster">
                    <z-icon name="download" size="sm" />
                    <h3 class="title-sm" style="margin: 0;">Blueprint exportieren</h3>
                  </div>
                  @if (exportedBundle(); as eb) {
                    <z-badge status="info">{{ eb.schemaVersion }}</z-badge>
                  }
                </div>

                <p class="body-sm cp-muted-p">
                  Erzeugt einen portablen Snapshot für <code class="mono-sm">{{ ws.name }}</code> und lädt ihn direkt als
                  <code class="mono-sm">{{ blueprintDownloadFilename() }}</code> herunter.
                </p>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="exportingBlueprint()"
                    [disabled]="exportingBlueprint()"
                    (click)="exportBlueprint()"
                  >
                    <z-icon name="download" size="sm" />
                    Blueprint exportieren (JSON)
                  </button>
                  @if (exportedBlueprintJson()) {
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      (click)="copyExportedBlueprint()"
                    >
                      <z-icon name="content_copy" size="sm" />
                      JSON kopieren
                    </button>
                  }
                </div>

                @if (blueprintExportError(); as expErr) {
                  <z-alert status="danger" title="Export fehlgeschlagen" icon="error">
                    {{ expErr }}
                  </z-alert>
                }

                @if (exportedBundle(); as eb) {
                  <div class="z-cluster">
                    <z-badge status="neutral">{{ eb.layers.length }} Layer</z-badge>
                    <z-badge status="neutral">{{ eb.pinnedMemory.length }} gepinnte ADRs</z-badge>
                    <z-badge status="neutral">{{ eb.customServices.length }} Services</z-badge>
                    <z-badge status="neutral">{{ eb.savedRequests.length }} API-Requests</z-badge>
                  </div>

                  @if (eb.redactedNotes && eb.redactedNotes.length > 0) {
                    <z-alert status="info" title="Automatisch geschwärzte / ausgeschlossene Daten" icon="shield">
                      <ul class="cp-blueprint-notes body-sm">
                        @for (note of eb.redactedNotes; track $index) {
                          <li>{{ note }}</li>
                        }
                      </ul>
                    </z-alert>
                  }

                  <z-disclosure
                    title="Exportierte JSON-Vorschau"
                    [summary]="blueprintDownloadFilename()"
                    [open]="exportPreviewOpen()"
                    (openChange)="exportPreviewOpen.set($event)"
                  >
                    <pre class="cp-blueprint-pre mono-sm">{{ exportedBlueprintJson() }}</pre>
                  </z-disclosure>
                }
              </section>

              <!-- Import Card -->
              <section class="cp-blueprint-card" aria-label="Team-Blueprint importieren">
                <div class="cp-blueprint-head">
                  <div class="z-cluster">
                    <z-icon name="upload" size="sm" />
                    <h3 class="title-sm" style="margin: 0;">Blueprint importieren</h3>
                  </div>
                  @if (importFileName()) {
                    <z-badge status="info">{{ importFileName() }}</z-badge>
                  }
                </div>

                <div class="cp-blueprint-file-row">
                  <input
                    #blueprintFileInput
                    type="file"
                    accept=".json,application/json"
                    class="cp-blueprint-file-input"
                    aria-label="Blueprint JSON-Datei auswählen"
                    (change)="onBlueprintFileSelected($event)"
                  />
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="blueprintFileInput.click()"
                  >
                    <z-icon name="upload_file" size="sm" />
                    JSON-Datei wählen
                  </button>
                  @if (importJsonText().trim()) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="clearBlueprintImport()"
                    >
                      Zurücksetzen
                    </button>
                  }
                </div>

                <z-field
                  label="Blueprint-JSON (Datei laden oder direkt einfügen)"
                  hint="Vor dem Anwenden kannst du jederzeit einen risikofreien Trockenlauf (Vorschau) starten."
                >
                  <textarea
                    zInput
                    rows="5"
                    class="mono-sm"
                    placeholder='{"schemaVersion": "zenit-ops-blueprint/v1", ...}'
                    [ngModel]="importJsonText()"
                    (ngModelChange)="onImportJsonTextChange($event)"
                  ></textarea>
                </z-field>

                <div class="cp-blueprint-checks" role="group" aria-label="Zu importierende Bestandteile">
                  <z-checkbox
                    [checked]="importPolicy()"
                    (checkedChange)="importPolicy.set($event)"
                  >
                    Policies
                  </z-checkbox>
                  <z-checkbox
                    [checked]="importMemory()"
                    (checkedChange)="importMemory.set($event)"
                  >
                    Memory-ADRs
                  </z-checkbox>
                  <z-checkbox
                    [checked]="importServices()"
                    (checkedChange)="importServices.set($event)"
                  >
                    Services
                  </z-checkbox>
                  <z-checkbox
                    [checked]="importApiRequests()"
                    (checkedChange)="importApiRequests.set($event)"
                  >
                    API-Requests
                  </z-checkbox>
                </div>

                <div class="z-cluster">
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [disabled]="!canRunBlueprintImport() || importingBlueprint()"
                    [loading]="importingBlueprint() && importingDryRun()"
                    (click)="runBlueprintImport(true)"
                  >
                    <z-icon name="visibility" size="sm" />
                    Trockenlauf (Vorschau)
                  </button>
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [disabled]="!canRunBlueprintImport() || importingBlueprint()"
                    [loading]="importingBlueprint() && !importingDryRun()"
                    (click)="runBlueprintImport(false)"
                  >
                    <z-icon name="publish" size="sm" />
                    Jetzt importieren
                  </button>
                </div>

                @if (blueprintImportError(); as impErr) {
                  <z-alert status="danger" title="Import-Fehler" icon="error">
                    {{ impErr }}
                  </z-alert>
                }

                @if (importResult(); as res) {
                  <div
                    class="cp-blueprint-result"
                    [class.cp-blueprint-result--dry]="res.dryRun"
                    role="status"
                  >
                    <div class="z-cluster">
                      <z-badge [status]="res.dryRun ? 'info' : 'success'" [dot]="true">
                        {{ res.dryRun ? 'Trockenlauf (Vorschau)' : 'Import angewendet' }}
                      </z-badge>
                      <z-badge [status]="res.policyUpdated ? 'success' : 'neutral'">
                        Policies: {{ res.policyUpdated ? 'aktualisiert' : 'unverändert' }}
                      </z-badge>
                    </div>

                    <div class="z-cluster">
                      <z-badge status="neutral">ADRs: +{{ res.memoryImported }} ({{ res.memorySkipped }} übersprungen)</z-badge>
                      <z-badge status="neutral">Services: +{{ res.servicesAdded }}</z-badge>
                      <z-badge status="neutral">API-Requests: +{{ res.requestsAdded }}</z-badge>
                    </div>

                    @if (res.message) {
                      <p class="body-sm cp-muted-p">{{ res.message }}</p>
                    }

                    @if (res.warnings && res.warnings.length > 0) {
                      <ul class="cp-blueprint-notes caption">
                        @for (warn of res.warnings; track $index) {
                          <li>{{ warn }}</li>
                        }
                      </ul>
                    }
                  </div>
                }
              </section>
            </div>
          </div>
        </z-panel>

        <!-- 7. Kompakter Schnellstart-Guide & Terminal-Befehle -->
        <z-panel title="Schnellstart-Guide &amp; Terminal-Befehle" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="neutral">4-Schritte Daily Loop</z-badge>
          </div>

          <div class="cp-loop-grid">
            @for (item of dailyLoopSteps; track item.step) {
              <div class="cp-loop-card">
                <div class="cp-loop-title">
                  <span class="cp-step-num caption">{{ item.step }}</span>
                  <span class="title-sm">{{ item.title }}</span>
                </div>
                <p class="body-sm cp-muted-p">{{ item.detail }}</p>
              </div>
            }
          </div>

          <z-disclosure
            title="CLI Power-Befehle für das Terminal"
            summary="doctor · optimize · graph · handoff"
            [open]="cliDisclosureOpen()"
            (openChange)="cliDisclosureOpen.set($event)"
          >
            <div class="cp-cli-list">
              @for (item of cliCommands; track item.command) {
                <div class="cp-cli-row">
                  <div class="cp-cli-info">
                    <code class="mono-sm cp-cli-cmd">{{ item.command }}</code>
                    <span class="caption z-muted">{{ item.description }}</span>
                  </div>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="copyCliCommand(item.command)"
                  >
                    <z-icon
                      [name]="copiedCommand() === item.command ? 'check_circle' : 'content_copy'"
                      size="sm"
                    />
                    {{ copiedCommand() === item.command ? 'Kopiert' : 'Kopieren' }}
                  </button>
                </div>
              }
            </div>
          </z-disclosure>
        </z-panel>
      }
    </div>
  `,
})
export class CockpitComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly playbooks = PLAYBOOKS;
  readonly dailyLoopSteps = DAILY_LOOP_STEPS;
  readonly cliCommands = CLI_COMMANDS;

  readonly auditAll = signal<WorkspaceAuditReport | null>(null);
  readonly pressure = signal<ContextPressure | null>(null);
  readonly tasks = signal<ProjectTask[]>([]);
  readonly qualityReport = signal<QualityReport | null>(null);
  readonly lastOptimizeResult = signal<WorkspaceOptimizeReport | null>(null);
  readonly lastHandoff = signal<HandoffRecord | null>(null);

  readonly loadingDashboard = signal<boolean>(false);
  readonly optimizingAll = signal<boolean>(false);
  readonly optimizingLayerId = signal<string>('');
  readonly creatingHandoff = signal<boolean>(false);
  readonly runningQuality = signal<boolean>(false);
  readonly autofixingCheckId = signal<string>('');
  readonly auditError = signal<string>('');
  readonly qualityError = signal<string>('');
  readonly expandedQualityChecks = signal<Record<string, boolean>>({});
  readonly cliDisclosureOpen = signal<boolean>(true);
  readonly copiedCommand = signal<string>('');

  // Team-Blueprint (Export & Import) state
  readonly exportingBlueprint = signal<boolean>(false);
  readonly exportedBundle = signal<WorkspaceBundle | null>(null);
  readonly exportedBlueprintJson = signal<string>('');
  readonly exportPreviewOpen = signal<boolean>(false);
  readonly blueprintExportError = signal<string>('');

  readonly importJsonText = signal<string>('');
  readonly importFileName = signal<string>('');
  readonly importPolicy = signal<boolean>(true);
  readonly importMemory = signal<boolean>(true);
  readonly importServices = signal<boolean>(true);
  readonly importApiRequests = signal<boolean>(true);
  readonly importingBlueprint = signal<boolean>(false);
  readonly importingDryRun = signal<boolean>(true);
  readonly blueprintImportError = signal<string>('');
  readonly importResult = signal<WorkspaceBundleImportResult | null>(null);

  private readonly numberFmt = new Intl.NumberFormat('de-DE');
  private readonly decimalFmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 0,
    maximumFractionDigits: 1,
  });
  private readonly currencyFmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });

  private loadSeq = 0;
  private copiedResetTimer: ReturnType<typeof setTimeout> | null = null;

  readonly headerSubtitle = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      return 'Dein ruhiger Startpunkt für Multi-Repo-Pipelines, Code Knowledge Graph und Kontext-Hygiene.';
    }
    const repoCount = this.auditAll()?.totalRepos ?? Math.max(1, ws.layers?.length ?? 0);
    const repoLabel = repoCount === 1 ? '1 Repository' : `${repoCount} Repositories`;
    const groupLabel = ws.group?.trim() || 'Standard';
    return `${ws.name} · ${groupLabel} · ${repoLabel}`;
  });

  readonly blueprintDownloadFilename = computed<string>(() => {
    const wsName = this.state.selectedWorkspace()?.name || 'workspace';
    return `${this.slugifyFilename(wsName)}-blueprint.json`;
  });

  readonly canRunBlueprintImport = computed<boolean>(() => {
    const hasJson = this.importJsonText().trim().length > 0;
    const anySection =
      this.importPolicy() ||
      this.importMemory() ||
      this.importServices() ||
      this.importApiRequests();
    return Boolean(this.state.selectedWorkspace()) && hasJson && anySection;
  });

  readonly openTasksCount = computed<number>(
    () => this.tasks().filter((t) => t.status !== 'done').length,
  );

  readonly inProgressTasksCount = computed<number>(
    () => this.tasks().filter((t) => t.status === 'in_progress').length,
  );

  readonly showReadinessBanner = computed<boolean>(() => {
    const a = this.auditAll();
    return a !== null && a.averageScore < 80;
  });

  readonly readinessSub = computed<string>(() => {
    const a = this.auditAll();
    if (!a) {
      return this.loadingDashboard() ? 'Prüfe Repositories…' : 'Noch nicht geprüft';
    }
    return `Note ${a.grade} · ${a.readyRepos}/${a.totalRepos} Repos optimal`;
  });

  readonly pressureSub = computed<string>(() => {
    const p = this.pressure();
    if (!p) {
      return this.loadingDashboard() ? 'Prüfe Kontext-Druck…' : 'Keine aktive Session';
    }
    const levelLabel = this.pressureLevelLabel(p.level);
    return p.recommendHandoff
      ? `${levelLabel} · Handoff empfohlen`
      : `${levelLabel} · ${this.formatNumber(p.estimatedTokens)} / ${this.formatNumber(p.contextWindow)} Tok`;
  });

  readonly tasksSub = computed<string>(() => {
    const total = this.tasks().length;
    if (total === 0) return 'Keine Aufgaben im Kanban-Board';
    const open = this.openTasksCount();
    const active = this.inProgressTasksCount();
    if (open === 0) return `Alle ${total} Aufgaben erledigt`;
    return active > 0 ? `${active} in Arbeit · ${total} gesamt` : `${total} Aufgaben gesamt`;
  });

  readonly todayTokensDisplay = computed<string>(() => {
    const tokens = this.state.usageSummary()?.todayTokens ?? 0;
    return this.formatNumber(tokens);
  });

  readonly todayTokensSub = computed<string>(() => {
    const summary = this.state.usageSummary();
    const top = summary?.byPurpose?.[0];
    if (top) {
      return `${top.label} · ${Math.round(top.sharePct)}\u00a0%`;
    }
    const cost = summary?.todayCostUsd ?? 0;
    if (cost > 0) {
      return `Heute $${this.currencyFmt.format(cost)}`;
    }
    return 'Noch keine Token-Läufe heute';
  });

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      untracked(() => {
        this.onWorkspaceChanged(wsId);
      });
    });
  }

  private onWorkspaceChanged(wsId: string): void {
    this.auditError.set('');
    this.qualityError.set('');
    this.lastOptimizeResult.set(null);
    this.lastHandoff.set(null);
    this.expandedQualityChecks.set({});
    this.exportedBundle.set(null);
    this.exportedBlueprintJson.set('');
    this.exportPreviewOpen.set(false);
    this.blueprintExportError.set('');
    this.blueprintImportError.set('');
    this.importResult.set(null);

    if (!wsId) {
      this.auditAll.set(null);
      this.pressure.set(null);
      this.tasks.set([]);
      this.qualityReport.set(null);
      return;
    }

    void this.loadWorkspaceCockpit(wsId);
  }

  async refreshCockpit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    await Promise.all([
      this.state.refreshWorkspaces(),
      this.state.refreshTelemetry(),
      ws ? this.loadWorkspaceCockpit(ws.id) : Promise.resolve(),
    ]);
  }

  private async loadWorkspaceCockpit(workspaceId: string): Promise<void> {
    const seq = ++this.loadSeq;
    this.loadingDashboard.set(true);
    this.auditError.set('');

    const [auditRes, pressureRes, tasksRes, qualityRes] = await Promise.allSettled([
      this.api.auditWorkspaceAll(workspaceId),
      this.api.getContextPressure(workspaceId),
      this.api.listTasks(workspaceId),
      this.api.getLatestQuality(workspaceId),
    ]);

    if (seq !== this.loadSeq) {
      return;
    }

    if (auditRes.status === 'fulfilled') {
      this.auditAll.set(auditRes.value);
    } else {
      this.auditAll.set(null);
      this.auditError.set(
        this.extractError(auditRes.reason, 'Multi-Repo AI-Readiness konnte nicht geladen werden.'),
      );
    }

    if (pressureRes.status === 'fulfilled') {
      this.pressure.set(pressureRes.value);
    } else {
      this.pressure.set(null);
    }

    if (tasksRes.status === 'fulfilled') {
      this.tasks.set(tasksRes.value.tasks ?? []);
    } else {
      this.tasks.set([]);
    }

    if (qualityRes.status === 'fulfilled') {
      this.applyQualityReport(qualityRes.value.report ?? null);
    } else {
      this.qualityReport.set(null);
    }

    this.loadingDashboard.set(false);
  }

  private applyQualityReport(report: QualityReport | null): void {
    this.qualityReport.set(report);
    if (!report) {
      this.expandedQualityChecks.set({});
      return;
    }
    const nextOpen: Record<string, boolean> = {};
    for (const check of report.checks ?? []) {
      if (!check.passed) {
        nextOpen[check.id] = true;
      }
    }
    this.expandedQualityChecks.set(nextOpen);
  }

  async runQualityChecks(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.runningQuality()) return;

    this.runningQuality.set(true);
    this.qualityError.set('');
    try {
      const res = await this.api.runQualityChecks(ws.id);
      this.applyQualityReport(res.report);
      if (res.report.passed) {
        this.toast.success(
          `Alle ${res.report.passedChecks}/${res.report.totalChecks} Checks bestanden (${this.formatDurationSec(res.report.durationSec)}).`,
        );
      } else {
        this.toast.error(
          `${res.report.failedChecks} von ${res.report.totalChecks} Checks fehlgeschlagen.`,
        );
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Qualitäts-Checks konnten nicht ausgeführt werden.');
      this.qualityError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningQuality.set(false);
    }
  }

  async autofixCheck(check: QualityCheckResult): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.autofixingCheckId()) return;

    this.autofixingCheckId.set(check.id);
    try {
      await this.api.autofixQualityCheck(ws.id, {
        checkId: check.id,
        layerId: check.layerId,
      });
      this.toast.success(
        `KI-Autofix für „${check.layerName} · ${check.name}“ gestartet — weiter zur Mission Control.`,
      );
      void this.state.refreshWorkspaces();
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, `KI-Autofix für „${check.name}“ konnte nicht gestartet werden.`),
      );
    } finally {
      this.autofixingCheckId.set('');
    }
  }

  isQualityCheckOpen(check: QualityCheckResult): boolean {
    return Boolean(this.expandedQualityChecks()[check.id]);
  }

  setQualityCheckOpen(checkId: string, open: boolean): void {
    this.expandedQualityChecks.update((prev) => ({ ...prev, [checkId]: open }));
  }

  async optimizeAll(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.optimizingAll()) return;

    this.optimizingAll.set(true);
    this.auditError.set('');
    try {
      const report = await this.api.optimizeWorkspaceAll(ws.id, {
        rebuildGraph: true,
      });
      this.lastOptimizeResult.set(report);
      const delta = report.averageScoreAfter - report.averageScoreBefore;
      const deltaText = delta > 0 ? ` (+${delta} Punkte)` : '';
      this.toast.success(
        `Alle Repos optimiert: ${report.averageScoreAfter}\u00a0% (Note ${report.gradeAfter})${deltaText}`,
      );
      await this.loadWorkspaceCockpit(ws.id);
      void this.state.refreshWorkspaces();
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Multi-Repo-Optimierung fehlgeschlagen.');
      this.auditError.set(msg);
      this.toast.error(msg);
    } finally {
      this.optimizingAll.set(false);
    }
  }

  async optimizeLayer(entry: LayerAuditEntry): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.optimizingLayerId()) return;

    const hasExplicitLayer = Boolean(ws.layers?.some((l) => l.id === entry.layerId));
    this.optimizingLayerId.set(entry.layerId);
    try {
      const res = await this.api.optimizeRepo(ws.id, {
        layer: hasExplicitLayer ? entry.layerId : undefined,
        rebuildGraph: true,
      });
      this.toast.success(
        `${entry.layerName} optimiert: ${res.audit.score}\u00a0% (Note ${res.audit.grade})`,
      );
      await this.loadWorkspaceCockpit(ws.id);
      void this.state.refreshWorkspaces();
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, `${entry.layerName} konnte nicht optimiert werden.`),
      );
    } finally {
      this.optimizingLayerId.set('');
    }
  }

  async quickHandoff(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.creatingHandoff()) return;

    const trigger = this.pressure()?.recommendHandoff ? 'context_threshold' : 'manual';
    this.creatingHandoff.set(true);
    try {
      const res = await this.api.createHandoff(ws.id, { trigger });
      this.lastHandoff.set(res.handoff);
      this.toast.success(
        `Handoff erstellt (~${this.formatNumber(res.handoff.savedTokensEstimate)} Tokens eingespart)`,
      );
      await this.loadWorkspaceCockpit(ws.id);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Handoff konnte nicht erstellt werden.'));
    } finally {
      this.creatingHandoff.set(false);
    }
  }

  async copyCliCommand(command: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(command);
      this.copiedCommand.set(command);
      if (this.copiedResetTimer) {
        clearTimeout(this.copiedResetTimer);
      }
      this.copiedResetTimer = setTimeout(() => {
        if (this.copiedCommand() === command) {
          this.copiedCommand.set('');
        }
      }, 2000);
      this.toast.success(`Befehl „${command}“ kopiert`);
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  // --- Team-Blueprint (Export & Import) ---

  async exportBlueprint(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.exportingBlueprint()) return;

    this.exportingBlueprint.set(true);
    this.blueprintExportError.set('');
    try {
      const bundle = await this.api.exportWorkspaceSnapshot(ws.id);
      const prettyJson = JSON.stringify(bundle, null, 2);
      this.exportedBundle.set(bundle);
      this.exportedBlueprintJson.set(prettyJson);
      this.exportPreviewOpen.set(false);

      const filename = `${this.slugifyFilename(bundle.workspaceName || ws.name)}-blueprint.json`;
      const blob = new Blob([prettyJson], { type: 'application/json;charset=utf-8' });
      const blobUrl = URL.createObjectURL(blob);
      const anchor = document.createElement('a');
      anchor.href = blobUrl;
      anchor.download = filename;
      anchor.rel = 'noopener';
      document.body.appendChild(anchor);
      anchor.click();
      document.body.removeChild(anchor);
      setTimeout(() => URL.revokeObjectURL(blobUrl), 1000);

      this.toast.success(`Secret-freies Team-Blueprint „${filename}“ heruntergeladen.`);
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Team-Blueprint konnte nicht exportiert werden.');
      this.blueprintExportError.set(msg);
      this.toast.error(msg);
    } finally {
      this.exportingBlueprint.set(false);
    }
  }

  async copyExportedBlueprint(): Promise<void> {
    const json = this.exportedBlueprintJson();
    if (!json) return;
    try {
      await navigator.clipboard.writeText(json);
      this.toast.success('Team-Blueprint JSON in die Zwischenablage kopiert.');
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  onBlueprintFileSelected(event: Event): void {
    const input = event.target as HTMLInputElement | null;
    const file = input?.files?.[0];
    if (!file) return;

    this.importFileName.set(file.name);
    this.blueprintImportError.set('');
    this.importResult.set(null);

    const reader = new FileReader();
    reader.onload = () => {
      const content = typeof reader.result === 'string' ? reader.result : '';
      this.importJsonText.set(content);
      this.toast.info(`Datei „${file.name}“ geladen — bereit für Trockenlauf oder Import.`);
    };
    reader.onerror = () => {
      this.blueprintImportError.set(`Datei „${file.name}“ konnte nicht gelesen werden.`);
    };
    reader.readAsText(file);
    input.value = '';
  }

  onImportJsonTextChange(value: string): void {
    this.importJsonText.set(value);
    if (!value.trim()) {
      this.importFileName.set('');
    }
    this.blueprintImportError.set('');
  }

  clearBlueprintImport(): void {
    this.importJsonText.set('');
    this.importFileName.set('');
    this.blueprintImportError.set('');
    this.importResult.set(null);
  }

  async runBlueprintImport(dryRun: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.importingBlueprint()) return;

    const raw = this.importJsonText().trim();
    if (!raw) {
      this.blueprintImportError.set('Bitte lade eine Blueprint-JSON-Datei oder füge JSON ein.');
      return;
    }

    let bundle: WorkspaceBundle;
    try {
      const parsed = JSON.parse(raw) as unknown;
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        throw new Error('Ungültiges JSON-Objekt.');
      }
      bundle = parsed as WorkspaceBundle;
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Ungültiges JSON-Format im Team-Blueprint.');
      this.blueprintImportError.set(`JSON konnte nicht geparst werden: ${msg}`);
      this.toast.error('Ungültiges Team-Blueprint JSON.');
      return;
    }

    this.importingBlueprint.set(true);
    this.importingDryRun.set(dryRun);
    this.blueprintImportError.set('');
    try {
      const result = await this.api.importWorkspaceSnapshot(ws.id, {
        bundle,
        importPolicy: this.importPolicy(),
        importMemory: this.importMemory(),
        importServices: this.importServices(),
        importApiRequests: this.importApiRequests(),
        dryRun,
      });
      this.importResult.set(result);
      if (dryRun) {
        this.toast.info(result.message || 'Trockenlauf abgeschlossen — prüfe die Vorschau.');
      } else {
        this.toast.success(result.message || 'Team-Blueprint erfolgreich importiert.');
        await this.refreshCockpit();
      }
    } catch (err: unknown) {
      const msg = this.extractError(
        err,
        dryRun
          ? 'Trockenlauf für Team-Blueprint fehlgeschlagen.'
          : 'Import des Team-Blueprints fehlgeschlagen.',
      );
      this.blueprintImportError.set(msg);
      this.toast.error(msg);
    } finally {
      this.importingBlueprint.set(false);
    }
  }

  private slugifyFilename(name: string): string {
    const slug = (name || '')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '');
    return slug || 'workspace';
  }

  readinessBadgeStatus(score: number): ZBadgeStatus {
    if (score >= 80) return 'success';
    if (score >= 60) return 'info';
    if (score >= 40) return 'warning';
    return 'danger';
  }

  readinessAlertStatus(score: number): ZAlertStatus {
    return score < 60 ? 'warning' : 'info';
  }

  pressureBadgeStatus(level: ContextPressure['level']): ZBadgeStatus {
    if (level === 'healthy') return 'success';
    if (level === 'warning') return 'warning';
    return 'danger';
  }

  pressureAlertStatus(level: ContextPressure['level']): ZAlertStatus {
    return level === 'critical' ? 'danger' : 'warning';
  }

  pressureLevelLabel(level: ContextPressure['level']): string {
    if (level === 'healthy') return 'Gesund';
    if (level === 'warning') return 'Erhöht';
    return 'Kritisch';
  }

  formatNumber(value: number | undefined | null): string {
    if (value === undefined || value === null || Number.isNaN(value)) return '0';
    return this.numberFmt.format(Math.round(value));
  }

  formatPercent(value: number | undefined | null): string {
    if (value === undefined || value === null || Number.isNaN(value)) return '0';
    return this.decimalFmt.format(value);
  }

  formatHours(hours: number): string {
    if (hours < 1) {
      const mins = Math.max(1, Math.round(hours * 60));
      return `${mins}\u00a0Min.`;
    }
    return `${this.decimalFmt.format(hours)}\u00a0Std.`;
  }

  formatDurationSec(seconds: number | undefined | null): string {
    if (seconds === undefined || seconds === null || !Number.isFinite(seconds) || seconds < 0) {
      return '0\u00a0s';
    }
    if (seconds < 60) {
      return `${this.decimalFmt.format(seconds)}\u00a0s`;
    }
    const mins = Math.floor(seconds / 60);
    const rem = Math.round(seconds % 60);
    return rem > 0 ? `${mins}\u00a0m\u00a0${rem}\u00a0s` : `${mins}\u00a0m`;
  }

  formatTimestamp(ts: string | undefined | null): string {
    if (!ts) return '—';
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) return ts;
    return d.toLocaleString('de-DE', {
      day: '2-digit',
      month: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  }

  clampPercent(value: number): number {
    return Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
  }

  private extractError(err: unknown, fallback: string): string {
    if (typeof err === 'object' && err !== null) {
      const e = err as { error?: { error?: string; message?: string } | string; message?: string };
      if (typeof e.error === 'string' && e.error.trim()) return e.error.trim();
      if (typeof e.error === 'object' && e.error !== null) {
        if (typeof e.error.error === 'string' && e.error.error.trim()) return e.error.error.trim();
        if (typeof e.error.message === 'string' && e.error.message.trim()) return e.error.message.trim();
      }
      if (typeof e.message === 'string' && e.message.trim()) return e.message.trim();
    }
    return fallback;
  }
}
