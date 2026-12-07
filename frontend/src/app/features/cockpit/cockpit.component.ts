import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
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
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZSkeleton,
  ZTable,
  ZTableContainer,
  ZDialog,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { SelfDevApiService } from '../../core/selfdev-api.service';
import { SelfDevStatus } from '../../core/selfdev.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  AgentBriefReport,
  ContextPressure,
  DetectedSolutionGroup,
  DirEntry,
  DoctorReport,
  HandoffRecord,
  LayerAuditEntry,
  LayerConfig,
  PipelineRun,
  ProjectTask,
  QualityCheckResult,
  QualityReport,
  Workspace,
  WorkspaceAuditReport,
  WorkspaceBundle,
  WorkspaceBundleImportResult,
  WorkspaceOptimizeReport,
} from '../../core/models';

type CockpitQuickMode = 'pipeline' | 'prompt' | 'task';

const QUICK_MODE_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'pipeline', label: 'Pipeline' },
  { value: 'prompt', label: 'Agent-Prompt' },
  { value: 'task', label: 'Quick-Task' },
];

interface SpecialistShortcut {
  id: 'security-auditor' | 'code-quality' | 'performance-analyst' | 'ui-ux-reviewer' | 'api-architect';
  title: string;
  tagline: string;
  icon: string;
  badge: string;
  badgeStatus: ZBadgeStatus;
  defaultPrompt: string;
}

interface QuickNavTile {
  id: string;
  icon: string;
  title: string;
  description: string;
  route: string;
  queryParams?: Record<string, string>;
  badge?: string;
  badgeStatus?: ZBadgeStatus;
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

const SPECIALIST_AUDITS: readonly SpecialistShortcut[] = [
  {
    id: 'security-auditor',
    title: 'Security-Auditor',
    tagline: 'OWASP Top 10, Secrets, Auth & Injection',
    icon: 'shield',
    badge: 'AppSec',
    badgeStatus: 'danger',
    defaultPrompt:
      'Führe eine vollständige Sicherheitsanalyse (OWASP Top 10, Secrets, Auth/Session, CORS/CSRF/SSRF, Path-Traversal & Injection) für diesen Workspace durch. Liefere priorisierte Findings (CRITICAL/HIGH/MEDIUM/LOW) mit Datei:Zeile und Fix-Vorschlag.',
  },
  {
    id: 'code-quality',
    title: 'Code-Qualität',
    tagline: 'Komplexität, Clones, Zyklen & Error-Handling',
    icon: 'verified',
    badge: 'Quality',
    badgeStatus: 'info',
    defaultPrompt:
      'Analysiere Code-Qualität, zyklomatische Komplexität, Duplikate/Clones, Architektur-Zyklen, Dead Code und Fehlerbehandlung in diesem Workspace. Liefere konkrete Refactoring-Prioritäten mit Datei:Zeile.',
  },
  {
    id: 'performance-analyst',
    title: 'Performance',
    tagline: 'Hotspots, Latenz, Memory & Bundle-Größe',
    icon: 'speed',
    badge: 'Perf',
    badgeStatus: 'warning',
    defaultPrompt:
      'Identifiziere Performance-Engpässe, N+1-Abfragen, unnötige Re-Renders, Speicher-Hotspots und Build-/Bundle-Bremsen. Liefere messbare Optimierungsvorschläge mit Datei:Zeile.',
  },
  {
    id: 'ui-ux-reviewer',
    title: 'UI/UX-Review',
    tagline: 'A11y, Kontrast, Layout & Design-Konsistenz',
    icon: 'palette',
    badge: 'UI/UX',
    badgeStatus: 'success',
    defaultPrompt:
      'Prüfe die Benutzeroberfläche auf Barrierefreiheit (A11y), Responsive-Verhalten, klare visuelle Hierarchie, Design-Token-Konsistenz und Bedienbarkeit. Nenne konkrete UI-Verbesserungen mit Datei:Zeile.',
  },
  {
    id: 'api-architect',
    title: 'API-Architekt',
    tagline: 'Endpoints, Contract-Drift & Schema-Hygiene',
    icon: 'api',
    badge: 'API',
    badgeStatus: 'info',
    defaultPrompt:
      'Prüfe alle Backend-Routen, Frontend-API-Aufrufe, Contract-Drift, Fehlercodes, Validierung und Rückwärtskompatibilität. Liefere konkrete Schnittstellen-Findings mit Datei:Zeile.',
  },
];

const COMPACT_NAV_TILES: readonly QuickNavTile[] = [
  {
    id: 'mission-control',
    icon: 'hub',
    title: 'Mission Control',
    description: 'Live-Agenten-Chat, Stream & Job-Steuerung',
    route: '/mission-control',
    badge: 'Live',
    badgeStatus: 'info',
  },
  {
    id: 'pipelines',
    icon: 'alt_route',
    title: 'Multi-Repo Pipelines',
    description: 'Koordinierte Layer-Runs & Linked PRs',
    route: '/pipelines',
    badge: 'Flow',
    badgeStatus: 'info',
  },
  {
    id: 'env-setup',
    icon: 'auto_awesome',
    title: 'KI-Umgebung & MCPs',
    description: 'Stack-Erkennung & Auto-MCP-Provisionierung',
    route: '/env-setup',
    badge: 'Auto-MCP',
    badgeStatus: 'success',
  },
  {
    id: 'tasks',
    icon: 'view_kanban',
    title: 'Task-Board',
    description: 'Sprint-Queue mit 1-Klick-Agentenstart',
    route: '/tasks',
    badge: 'Kanban',
    badgeStatus: 'neutral',
  },
];

const DAILY_LOOP_STEPS: readonly DailyLoopStep[] = [
  {
    step: '1',
    title: 'Repo optimieren',
    detail: 'Code Knowledge Graph, .agentignore, Contracts & .agent/HANDOFF.md mit 1 Klick aufbauen.',
  },
  {
    step: '2',
    title: 'Spezialist / Pipeline starten',
    detail: 'Gezielt im Subagent-Studio, Mission-Control-Chat oder als Multi-Repo-Pipeline umsetzen.',
  },
  {
    step: '3',
    title: 'Kontext-Wächter & Handoff',
    detail: 'Bei hohem Kontext-Druck per 1 Klick komprimieren und ohne Qualitätsverlust frisch weiterarbeiten.',
  },
  {
    step: '4',
    title: 'Quality Gate & Linked PRs',
    detail: 'Tests & Builds je Repository prüfen und Änderungen direkt im Git Studio oder als PR abschließen.',
  },
];

const CLI_COMMANDS: readonly CliCommandItem[] = [
  {
    command: 'zenit-ops doctor',
    description: 'Prüft Provider-CLIs, Git, Daemon-Status und Projekt-Gesundheit',
  },
  {
    command: 'zenit-ops optimize . --hook',
    description: 'Richtet AI-Readiness, Graph, .agentignore und Git-Hook lokal ein',
  },
  {
    command: 'zenit-ops graph .',
    description: 'Baut den Code Knowledge Graph für das aktuelle Repository neu auf',
  },
  {
    command: 'zenit-ops handoff .',
    description: 'Erzeugt ein frisches .agent/HANDOFF.md für kompakte Sessions',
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
    ZSegment,
    ZSelect,
    ZSkeleton,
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

    /* Compact KPI Strip */
    .cp-kpi-strip {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .cp-kpi-strip z-metric {
      padding: var(--space-2) var(--space-3);
    }

    .cp-kpi-strip__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .cp-collapsed-summary {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .cp-alerts-stack {
      display: grid;
      gap: var(--space-3);
    }

    /* Quick Specialist Audit Bar */
    .cp-specialist-bar {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
    }

    .cp-specialist-card {
      display: grid;
      grid-template-rows: auto 1fr auto;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      transition: background-color 120ms ease, border-color 120ms ease;
      min-width: 0;
    }

    .cp-specialist-card:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .cp-specialist-card__head {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .cp-specialist-card__icon {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 30px;
      height: 30px;
      border-radius: var(--radius-sm);
      background: var(--surface);
      border: 1px solid var(--border);
      color: var(--accent-text);
      flex-shrink: 0;
    }

    .cp-specialist-card__body {
      display: grid;
      gap: 2px;
      align-content: start;
    }

    .cp-specialist-card__actions {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    /* Live Agent Brief Card */
    .cp-brief-meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .cp-brief-chips {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
    }

    .cp-brief-chip {
      display: inline-flex;
      align-items: center;
      padding: 2px var(--space-2);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text-muted);
      font-family: var(--font-mono);
      font-size: 11px;
      max-width: 100%;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    .cp-brief-pre {
      margin: 0;
      padding: var(--space-3);
      max-height: 290px;
      overflow: auto;
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      white-space: pre-wrap;
      word-break: break-word;
    }

    .cp-brief-warnings {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--warning-subtle);
      border: 1px solid var(--border);
      border-left: 3px solid var(--warning);
      border-radius: var(--radius-sm);
    }

    /* Featured Architecture & Graph Shortcut Cards */
    .cp-arch-shortcuts {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 900px) {
      .cp-arch-shortcuts {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }

      .cp-arch-shortcuts > .cp-mini-grid {
        grid-column: 1 / -1;
      }
    }

    .cp-feature-link {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
      color: var(--text);
      text-decoration: none;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .cp-feature-link__end {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      flex-shrink: 0;
      white-space: nowrap;
    }

    .cp-feature-link:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
      border-left-color: var(--accent);
      text-decoration: none;
    }

    .cp-feature-link__lead {
      display: flex;
      align-items: flex-start;
      gap: var(--space-3);
      min-width: 0;
    }

    .cp-feature-link__icon {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: var(--control-sm);
      height: var(--control-sm);
      border-radius: var(--radius-sm);
      background: var(--accent-subtle);
      color: var(--accent-text);
      flex-shrink: 0;
    }

    .cp-feature-link__text {
      display: grid;
      gap: 2px;
      min-width: 0;
    }

    .cp-mini-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
    }

    .cp-mini-tile {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      color: var(--text);
      text-decoration: none;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .cp-mini-tile:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
      text-decoration: none;
    }

    .cp-mini-tile__head {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    /* Readiness & Quality */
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

    .cp-secondary-stack {
      display: grid;
      gap: var(--space-3);
    }

    .cp-express-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
      margin-top: var(--space-3);
      text-align: left;
    }

    .cp-express-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
      align-content: space-between;
    }

    .cp-readiness-strip {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--warning);
      border-radius: var(--radius-md);
    }

    .cp-quick-launcher {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .cp-quick-launcher__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .cp-quick-launcher__lead {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .cp-quick-launcher__target {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .cp-quick-launcher__select {
      min-width: calc(var(--space-9) * 2);
    }

    .cp-quick-launcher__row {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 720px) {
      .cp-quick-launcher__row {
        grid-template-columns: minmax(0, 1fr) auto;
        align-items: end;
      }
    }

    .cp-quick-launcher__textarea {
      min-height: calc(var(--control-md) * 1.5);
      resize: vertical;
    }

    .cp-quick-launcher__foot {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .cp-active-strip {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--info);
      border-radius: var(--radius-md);
    }

    .cp-skeleton-stack {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-1) 0;
    }

    .cp-skeleton-row {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(3, minmax(0, 1fr));
      padding: var(--space-2) 0;
      border-bottom: 1px solid var(--border);
    }

    .cp-selfdev-meta {
      margin-top: var(--space-1);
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

        <a zBtn="primary" size="sm" routerLink="/setup">
          <z-icon name="add_circle" size="sm" />
          Projekt
        </a>
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-panel title="Schnellstart — in 1 Klick einsatzbereit" headingLevel="2">
          @if (welcomeGroups().length > 0) {
            <div class="z-stack" style="margin-bottom: var(--space-4);">
              <div class="z-cluster">
                <z-badge status="info" [dot]="true">AUTO-ERKANNT</z-badge>
                <span class="title-sm">Erkannte Multi-Repo-Ordner sofort als Steuerer-Hub einrichten</span>
              </div>
              <div class="cp-express-grid">
                @for (grp of welcomeGroups(); track grp.parentPath) {
                  <article class="cp-express-card">
                    <div class="z-stack" style="gap: var(--space-1);">
                      <div class="ops-pipe-node__head">
                        <span class="title-sm">{{ grp.name }}</span>
                        <z-badge status="info">{{ grp.repos.length }} Repos</z-badge>
                      </div>
                      <span class="caption z-mono z-subtle">{{ grp.parentPath }}</span>
                      <div class="z-cluster">
                        @for (r of grp.repos; track r.path) {
                          <z-badge status="neutral">{{ r.name }} · {{ r.suggestedRole || 'repo' }}</z-badge>
                        }
                      </div>
                    </div>
                    <div class="z-cluster">
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        [loading]="expressSettingUp() === grp.parentPath"
                        (click)="quickSetupGroupFromWelcome(grp)"
                      >
                        <z-icon name="bolt" size="sm" />
                        Sofort als Steuerer-Hub einrichten
                      </button>
                    </div>
                  </article>
                }
              </div>
            </div>
          }

          <z-empty-state title="Noch kein Projekt eingerichtet">
            Verbinde dein erstes lokales Repository oder ein Multi-Repo-Projekt (Steuerer-Hub), um Code Knowledge Graph, Auto-MCP, Spezialisten-Audits und parallele Pipelines per 1-Klick zu nutzen.

            <a zBtn="primary" size="sm" routerLink="/setup" zEmptyAction>
              <z-icon name="rocket_launch" size="sm" />
              Projekt-Assistent öffnen
            </a>
          </z-empty-state>

          <div class="cp-welcome-steps">
            <div class="cp-welcome-step">
              <div class="cp-loop-title">
                <span class="cp-step-num caption">1</span>
                <span class="title-sm">Repos automatisch erkennen</span>
              </div>
              <p class="body-sm cp-muted-p">
                Ordner mit mehreren Git-Repos werden automatisch gruppiert und direkt mit Rollen (Backend, Frontend, Daemon, UI-Lib) erkannt.
              </p>
            </div>
            <div class="cp-welcome-step">
              <div class="cp-loop-title">
                <span class="cp-step-num caption">2</span>
                <span class="title-sm">1-Klick Komplett-Setup</span>
              </div>
              <p class="body-sm cp-muted-p">
                Zenit Ops richtet Steuerer-Hub, .agent/ Standard, Code-Graph, Auto-MCP und empfohlene Spezialisten parallel ein.
              </p>
            </div>
            <div class="cp-welcome-step">
              <div class="cp-loop-title">
                <span class="cp-step-num caption">3</span>
                <span class="title-sm">Direkt losarbeiten</span>
              </div>
              <p class="body-sm cp-muted-p">
                Starte Tickets über den Steuerer-Hub, Spezialisten-Audits oder den Live-Chat mit voller Telemetrie.
              </p>
            </div>
          </div>
        </z-panel>
      } @else {
        @let ws = state.selectedWorkspace()!;

        @if (setupGaps().length > 0 && !dismissedSetupStrip()) {
          <section class="cp-readiness-strip" role="region" aria-label="Einrichtungs-Checkliste">
            <div class="z-stack" style="gap: var(--space-1); flex: 1; min-width: 240px;">
              <div class="z-cluster">
                <z-badge status="warning" [dot]="true">EINRICHTUNG VERVOLLSTÄNDIGEN</z-badge>
                <span class="title-sm">{{ setupGaps().length }} Schnell-Optimierung(en) verfügbar</span>
              </div>
              <div class="z-cluster">
                @for (gap of setupGaps(); track gap.id) {
                  <z-badge status="neutral">{{ gap.label }}</z-badge>
                }
              </div>
            </div>
            <div class="z-cluster">
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="autoCompletingSetup()"
                (click)="quickAutoCompleteSetup()"
              >
                <z-icon name="bolt" size="sm" />
                1-Klick Komplett-Setup
              </button>
              @if (needsSteuererHubHint()) {
                <a zBtn="secondary" size="sm" routerLink="/pipelines">
                  <z-icon name="hub" size="sm" />
                  Steuerer-Hub aktivieren
                </a>
              }
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="dismissedSetupStrip.set(true)"
              >
                Ausblenden
              </button>
            </div>
          </section>
        }

        @if (selfDevStatus(); as sd) {
          @if (sd.isZenitOpsRepo) {
            <z-alert
              status="info"
              icon="auto_fix_high"
              title="Zenit Ops Self-Hosting erkannt"
            >
              <div class="cp-selfdev-meta">
                <div class="z-cluster">
                  <z-badge status="neutral">{{ selfDevVersionBadge(sd) }}</z-badge>
                  <z-badge
                    [status]="
                      sd.devStack.backendHealthy && sd.devStack.frontendHealthy
                        ? 'success'
                        : sd.devStack.backendRunning || sd.devStack.frontendRunning
                          ? 'warning'
                          : 'neutral'
                    "
                    [dot]="true"
                  >
                    Dev-Stack :3334/:4200
                    {{
                      sd.devStack.backendHealthy && sd.devStack.frontendHealthy
                        ? 'bereit'
                        : sd.devStack.backendRunning || sd.devStack.frontendRunning
                          ? 'startet'
                          : 'inaktiv'
                    }}
                  </z-badge>
                  <z-badge [status]="sd.harnessReady ? 'success' : 'warning'" [dot]="true">
                    {{ sd.harnessReady ? 'Harness bereit' : 'Harness unvollständig' }}
                  </z-badge>
                  @if (sd.hasBackup) {
                    <z-badge status="info">*.prev Backup bereit</z-badge>
                  }
                </div>
              </div>
              <div class="z-cluster" zAlertAction>
                <a zBtn="primary" size="sm" routerLink="/self-dev">
                  <z-icon name="auto_fix_high" size="sm" />
                  Self-Improvement Studio öffnen
                </a>
                @if (!isSelfDevStackRunning(sd)) {
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="startingSelfDevStack()"
                    [disabled]="startingSelfDevStack()"
                    (click)="startSelfDevStackFromCockpit()"
                  >
                    <z-icon name="play_arrow" size="sm" />
                    Dev-Stack starten
                  </button>
                }
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="startingSelfDevVerify()"
                  [disabled]="startingSelfDevVerify() || sd.activeRun?.status === 'RUNNING'"
                  (click)="startSelfDevVerifyFromCockpit()"
                >
                  <z-icon name="verified" size="sm" />
                  6-Gate Verify starten
                </button>
              </div>
            </z-alert>
          }
        }

        <!-- 1. Compact KPI Strip -->
        <section class="cp-kpi-strip" aria-label="Projekt-Kennzahlen">
          <div class="cp-kpi-strip__head">
            <div class="z-cluster">
              <span class="title-sm">{{ ws.name }}</span>
              <z-badge [status]="ws.runtime.status === 'RUNNING' ? 'info' : ws.runtime.status === 'BLOCKED' ? 'danger' : 'success'" [dot]="true">
                {{ ws.runtime.status }}
              </z-badge>
            </div>
            <div class="z-cluster">
              <a zBtn="ghost" size="sm" routerLink="/agents">
                <z-icon name="smart_toy" size="sm" />
                Subagent-Studio
              </a>
              <a zBtn="ghost" size="sm" routerLink="/graph">
                <z-icon name="account_tree" size="sm" />
                Graph &amp; Handoff
              </a>
            </div>
          </div>

          <z-metrics>
            <z-metric
              label="AI-Readiness"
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
              label="Offene Tasks"
              [value]="'' + openTasksCount()"
              [sub]="tasksSub()"
            />
          </z-metrics>
        </section>

        <!-- 1b. Inline Quick-Action Composer -->
        <section class="cp-quick-launcher" aria-label="Schnellstart für Pipeline, Agent-Prompt oder Quick-Task">
          <div class="cp-quick-launcher__head">
            <div class="cp-quick-launcher__lead">
              <div class="z-cluster">
                <z-icon name="bolt" size="sm" />
                <span class="title-sm">Schnellstart</span>
              </div>
              <z-segment
                ariaLabel="Schnellstart-Modus"
                [options]="quickModeOptions"
                [value]="quickMode()"
                (valueChange)="onQuickModeChange($event)"
              />
            </div>

            <div class="cp-quick-launcher__target">
              @if (isQuickHubSelected() && quickMode() !== 'task') {
                <z-badge status="info" [dot]="true">Steuerer-Hub</z-badge>
              }
              @if (workspaceLayers().length > 0) {
                <div class="cp-quick-launcher__select">
                  <z-select size="sm">
                    <select
                      aria-label="Ziel-Layer oder Steuerer auswählen"
                      [ngModel]="quickLayerId()"
                      (ngModelChange)="quickLayerId.set($event)"
                    >
                      @if (quickMode() !== 'pipeline') {
                        <option value="">Master-Orchestrator ({{ ws.name }})</option>
                      }
                      @for (layer of workspaceLayers(); track layer.id) {
                        <option [value]="layer.id">
                          {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                        </option>
                      }
                    </select>
                  </z-select>
                </div>
              }
            </div>
          </div>

          @if (quickMode() === 'pipeline' && workspaceLayers().length === 0) {
            <div class="cp-quick-launcher__foot">
              <span class="body-sm cp-muted-p">
                Für Multi-Repo-Pipelines sind noch keine Layer konfiguriert — wechsle auf „Agent-Prompt“ oder richte Layer ein.
              </span>
              <a zBtn="secondary" size="sm" routerLink="/pipelines">
                <z-icon name="alt_route" size="sm" />
                Layer konfigurieren
              </a>
            </div>
          } @else {
            <div class="cp-quick-launcher__row">
              <textarea
                zInput
                rows="2"
                class="cp-quick-launcher__textarea"
                aria-label="Auftrag, Ticket oder Quick-Task eingeben"
                [placeholder]="quickComposerPlaceholder()"
                [ngModel]="quickInput()"
                (ngModelChange)="quickInput.set($event)"
                (keydown)="onQuickComposerKeydown($event)"
              ></textarea>
              <div class="z-cluster">
                <button
                  zBtn="primary"
                  type="button"
                  [loading]="submittingQuick()"
                  [disabled]="!canSubmitQuick()"
                  (click)="submitQuickAction()"
                >
                  <z-icon [name]="quickSubmitIcon()" size="sm" />
                  {{ quickSubmitLabel() }}
                </button>
              </div>
            </div>

            <div class="cp-quick-launcher__foot">
              <span class="caption z-subtle">
                Strg+Enter zum {{ quickMode() === 'task' ? 'Anlegen' : 'Starten' }} · {{ quickTargetHint() }}
              </span>
              @if (quickError(); as qErr) {
                <span class="caption" style="color: var(--danger);">{{ qErr }}</span>
              }
            </div>
          }
        </section>

        <!-- 1c. Active Pipelines & Master Job Live Strip -->
        @if (ws.runtime.activeJob || ws.runtime.queue.length > 0 || activeRunningPipelines().length > 0) {
          <section class="cp-active-strip" role="status" aria-label="Aktive Jobs und Pipelines">
            <div class="z-cluster">
              <z-badge status="info" [dot]="true">AKTIV</z-badge>
              @if (ws.runtime.activeJob; as job) {
                <span class="body-sm">
                  <strong>{{ job.agentName || 'master' }}</strong>
                  <span class="z-mono z-muted"> · {{ job.provider }}</span>
                </span>
              }
              @if (ws.runtime.queue.length > 0) {
                <z-badge status="neutral">{{ ws.runtime.queue.length }} in Queue</z-badge>
              }
              @for (run of activeRunningPipelines().slice(0, 2); track run.id) {
                <z-badge [status]="run.status === 'AWAITING_APPROVAL' ? 'warning' : 'info'" [dot]="true">
                  Pipeline {{ run.id }} · {{ run.status }}
                </z-badge>
              }
            </div>
            <div class="z-cluster">
              @if (activeRunningPipelines().length > 0) {
                <a zBtn="secondary" size="sm" routerLink="/pipelines">
                  <z-icon name="alt_route" size="sm" />
                  Pipelines öffnen
                </a>
              }
              @if (ws.runtime.activeJob || ws.runtime.queue.length > 0) {
                <a zBtn="secondary" size="sm" routerLink="/mission-control">
                  <z-icon name="hub" size="sm" />
                  Live-Stream
                </a>
              }
            </div>
          </section>
        }

        <!-- 2. Proactive Alerts (only shown when actionable) -->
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
                [title]="'AI-Readiness bei ' + a.averageScore + '\u00a0% (Note ' + a.grade + ') — Potenzial in ' + (a.totalRepos - a.readyRepos) + ' ' + (a.totalRepos - a.readyRepos === 1 ? 'Repo' : 'Repos')"
                icon="auto_fix_high"
              >
                Erstellt automatisch Code Knowledge Graph, .agentignore, .agent/HANDOFF.md und Contracts über alle Layer — .env und .git/ bleiben geschützt.
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  zAlertAction
                  [loading]="optimizingAll()"
                  (click)="optimizeAll()"
                >
                  Alle Repos jetzt optimieren
                </button>
              </z-alert>
            }

            @if (pressure()?.recommendHandoff && pressure(); as p) {
              <z-alert
                [status]="pressureAlertStatus(p.level)"
                [title]="'Kontext-Fenster bei ' + formatPercent(p.percentUsed) + '\u00a0% — frisches Handoff empfohlen'"
                icon="warning"
              >
                {{ p.message }} Komprimiere den aktuellen Stand jetzt als Handoff für eine frische, schnelle Session.
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  zAlertAction
                  [loading]="creatingHandoff()"
                  (click)="quickHandoff()"
                >
                  Handoff erstellen
                </button>
              </z-alert>
            }

            @if (lastHandoff(); as h) {
              <z-alert
                status="success"
                [title]="'Handoff gespeichert: ' + (h.title || 'Aktueller Projektstand')"
                icon="check_circle"
              >
                Kompaktes .agent/HANDOFF.md erstellt (~{{ formatNumber(h.tokenEstimate) }} Tokens, ca. {{ formatNumber(h.savedTokensEstimate) }} Tokens eingespart).
                <a zBtn="secondary" size="sm" routerLink="/graph" zAlertAction>
                  Im Handoff-Hub öffnen
                </a>
              </z-alert>
            }
          </div>
        }

        <!-- 3. Quick Specialist Audit Bar -->
        <z-panel title="Quick Specialist Audit Bar" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="info">1-Klick Spezialisten</z-badge>
            <a zBtn="ghost" size="sm" routerLink="/agents">
              Alle 12 im Studio
              <z-icon name="arrow_forward" size="sm" />
            </a>
          </div>

          <div class="cp-specialist-bar">
            @for (spec of specialistAudits; track spec.id) {
              <article class="cp-specialist-card">
                <div class="cp-specialist-card__head">
                  <span class="cp-specialist-card__icon" aria-hidden="true">
                    <z-icon [name]="spec.icon" size="sm" />
                  </span>
                  <z-badge [status]="spec.badgeStatus">{{ spec.badge }}</z-badge>
                </div>

                <div class="cp-specialist-card__body">
                  <span class="title-sm">{{ spec.title }}</span>
                  <span class="caption z-muted">{{ spec.tagline }}</span>
                </div>

                <div class="cp-specialist-card__actions">
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="launchingSpecialistId() === spec.id"
                    [disabled]="launchingSpecialistId() !== ''"
                    (click)="launchSpecialistAudit(spec)"
                  >
                    <z-icon name="play_arrow" size="sm" />
                    Starten
                  </button>
                  <a
                    zBtn="ghost"
                    size="sm"
                    [routerLink]="['/agents']"
                    [queryParams]="{ agent: spec.id }"
                  >
                    Studio
                  </a>
                </div>
              </article>
            }
          </div>
        </z-panel>

        <!-- 4. Core Intelligence: Live Agent Brief + Architecture & Quick Shortcuts -->
        <z-panel title="Live Agent Brief" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (agentBrief(); as brief) {
                <z-badge [status]="readinessBadgeStatus(brief.healthScore)">
                  Note {{ brief.healthGrade }} · {{ brief.healthScore }}&nbsp;%
                </z-badge>
                <z-badge status="neutral">~{{ formatNumber(brief.estimatedTokens) }} Tok</z-badge>
              }
              @if (showAgentBrief() && agentBrief()?.briefMarkdown) {
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="copyAgentBrief()"
                >
                  <z-icon [name]="briefCopied() ? 'check_circle' : 'content_copy'" size="sm" />
                  {{ briefCopied() ? 'Kopiert' : 'Kopieren' }}
                </button>
              }
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                [attr.aria-expanded]="showAgentBrief()"
                (click)="showAgentBrief.set(!showAgentBrief())"
              >
                <z-icon [name]="showAgentBrief() ? 'expand_less' : 'expand_more'" size="sm" />
                {{ showAgentBrief() ? 'Einklappen' : 'Anzeigen' }}
              </button>
            </div>

            @if (!showAgentBrief()) {
              <div class="cp-collapsed-summary">
                <span class="body-sm cp-muted-p">{{ agentBriefSummary() }}</span>
                <div class="z-cluster">
                  @if (agentBrief()?.briefMarkdown) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="copyAgentBrief()"
                    >
                      <z-icon [name]="briefCopied() ? 'check_circle' : 'content_copy'" size="sm" />
                      {{ briefCopied() ? 'Kopiert' : 'Kopieren' }}
                    </button>
                  }
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [loading]="loadingBrief()"
                    (click)="refreshAgentBrief()"
                    title="Agent Brief neu laden"
                  >
                    <z-icon name="refresh" size="sm" />
                  </button>
                </div>
              </div>
            } @else if (loadingBrief() && !agentBrief()) {
              <div class="cp-skeleton-stack" role="status" aria-busy="true" aria-label="Live Agent Brief wird geladen">
                <div class="z-cluster">
                  <z-skeleton width="76px" />
                  <z-skeleton width="88px" />
                  <z-skeleton width="96px" />
                </div>
                <z-skeleton width="58%" />
                <z-skeleton width="94%" />
                <z-skeleton width="82%" />
                <z-skeleton width="68%" />
              </div>
            } @else if (agentBrief(); as brief) {
              <div class="z-stack">
                <div class="cp-brief-meta">
                  <z-badge status="neutral">{{ formatNumber(brief.totalFiles) }} Dateien</z-badge>
                  <z-badge status="neutral">{{ formatNumber(brief.totalNodes) }} Knoten</z-badge>
                  <z-badge status="neutral">{{ formatNumber(brief.totalEdges) }} Kanten</z-badge>
                  <z-badge [status]="brief.cycleCount > 0 ? 'warning' : 'success'">
                    {{ brief.cycleCount }} Zyklen
                  </z-badge>
                  <z-badge [status]="brief.contractCoverage >= 80 ? 'success' : 'info'">
                    API-Coverage {{ brief.contractCoverage }}&nbsp;%
                  </z-badge>
                </div>

                @if (brief.topGodNodes.length > 0) {
                  <div class="cp-brief-chips">
                    <span class="caption z-subtle">Top-Hubs:</span>
                    @for (node of brief.topGodNodes.slice(0, 5); track node) {
                      <span class="cp-brief-chip">{{ node }}</span>
                    }
                  </div>
                }

                @if (brief.activeWarnings.length > 0) {
                  <div class="cp-brief-warnings">
                    @for (warn of brief.activeWarnings.slice(0, 3); track warn) {
                      <span class="caption">{{ warn }}</span>
                    }
                  </div>
                }

                <pre class="cp-brief-pre mono-sm">{{ brief.briefMarkdown }}</pre>
              </div>
            } @else {
              <z-empty-state title="Noch kein Agent Brief verfügbar">
                {{ briefError() || 'Baue den Code Knowledge Graph, um einen kompakten ~600-Token-Orientierungs-Brief für alle KI-Agenten zu erzeugen.' }}
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  zEmptyAction
                  [loading]="buildingGraph()"
                  (click)="buildGraphForBrief()"
                >
                  <z-icon name="account_tree" size="sm" />
                  Code-Graph jetzt bauen
                </button>
              </z-empty-state>
            }
          </z-panel>

          <!-- Right: Architektur-Karten & Schnellzugriffe -->
          <z-panel title="Architektur &amp; Schnellzugriffe" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <a zBtn="ghost" size="sm" routerLink="/graph">Alle Graph-Ansichten</a>
            </div>

            <div class="cp-arch-shortcuts">
              <a
                class="cp-feature-link"
                [routerLink]="['/graph']"
                [queryParams]="{ tab: 'api' }"
              >
                <div class="cp-feature-link__lead">
                  <span class="cp-feature-link__icon" aria-hidden="true">
                    <z-icon name="cable" size="sm" />
                  </span>
                  <div class="cp-feature-link__text">
                    <span class="title-sm">API-Verbindungen &amp; Contract-Drift</span>
                    <span class="caption z-muted">
                      Frontend-Calls ↔ Backend-Routes abgleichen, gebrochene Endpoints &amp; ungenutzte Routen prüfen.
                    </span>
                  </div>
                </div>
                <div class="cp-feature-link__end">
                  @if (agentBrief(); as brief) {
                    <z-badge [status]="brief.contractCoverage >= 80 ? 'success' : 'warning'">
                      {{ brief.contractCoverage }}&nbsp;%
                    </z-badge>
                  } @else {
                    <z-badge status="info">API-Map</z-badge>
                  }
                  <z-icon name="arrow_forward" size="sm" />
                </div>
              </a>

              <a
                class="cp-feature-link"
                [routerLink]="['/graph']"
                [queryParams]="{ tab: 'multi-project' }"
              >
                <div class="cp-feature-link__lead">
                  <span class="cp-feature-link__icon" aria-hidden="true">
                    <z-icon name="hub" size="sm" />
                  </span>
                  <div class="cp-feature-link__text">
                    <span class="title-sm">Multi-Projekt-Graph</span>
                    <span class="caption z-muted">
                      Übergreifende Architektur- und Abhängigkeitskarte über alle Workspaces &amp; Layer hinweg.
                    </span>
                  </div>
                </div>
                <div class="cp-feature-link__end">
                  <z-badge status="info">
                    {{ state.workspaces().length }}
                    {{ state.workspaces().length === 1 ? 'Projekt' : 'Projekte' }}
                  </z-badge>
                  <z-icon name="arrow_forward" size="sm" />
                </div>
              </a>

              <div class="cp-mini-grid">
                @for (tile of compactNavTiles; track tile.id) {
                  <a
                    class="cp-mini-tile"
                    [routerLink]="[tile.route]"
                    [queryParams]="tile.queryParams ?? null"
                  >
                    <div class="cp-mini-tile__head">
                      <z-icon [name]="tile.icon" size="sm" />
                      @if (tile.badge) {
                        <z-badge [status]="tile.badgeStatus ?? 'neutral'">{{ tile.badge }}</z-badge>
                      }
                    </div>
                    <span class="body-sm" style="font-weight: 600;">{{ tile.title }}</span>
                    <span class="caption z-muted">{{ tile.description }}</span>
                  </a>
                }
              </div>
            </div>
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
          } @else if (loadingDashboard()) {
            <div class="cp-skeleton-stack" role="status" aria-busy="true" aria-label="Multi-Repo AI-Readiness wird geladen">
              <div class="cp-skeleton-row">
                <z-skeleton width="65%" />
                <z-skeleton width="50%" />
                <z-skeleton width="78%" />
              </div>
              <div class="cp-skeleton-row">
                <z-skeleton width="72%" />
                <z-skeleton width="44%" />
                <z-skeleton width="64%" />
              </div>
              <div class="cp-skeleton-row">
                <z-skeleton width="56%" />
                <z-skeleton width="58%" />
                <z-skeleton width="70%" />
              </div>
            </div>
          } @else {
            <p class="body-sm cp-muted-p">
              Noch keine Audit-Daten geladen. Klicke oben auf „Aktualisieren“.
            </p>
          }
        </z-panel>

        <!-- 6. Collapsible Secondary Tools: Quality Checks, Team-Blueprint, Daily Loop & CLI (collapsed by default) -->
        <z-panel title="Diagnose, Team-Blueprint &amp; CLI-Werkzeuge" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge [status]="diagnosticsBadgeStatus()" [dot]="true">
              {{ diagnosticsHeaderSummary() }}
            </z-badge>
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="runningQuality()"
              [disabled]="runningQuality()"
              (click)="runQualityChecks()"
            >
              <z-icon name="fact_check" size="sm" />
              Checks starten
            </button>
            <button
              zBtn="ghost"
              size="sm"
              type="button"
              [attr.aria-expanded]="showDiagnostics()"
              (click)="showDiagnostics.set(!showDiagnostics())"
            >
              <z-icon [name]="showDiagnostics() ? 'expand_less' : 'expand_more'" size="sm" />
              {{ showDiagnostics() ? 'Einklappen' : 'Öffnen' }}
            </button>
          </div>

          @if (!showDiagnostics()) {
            <div class="cp-collapsed-summary">
              <span class="body-sm cp-muted-p">{{ diagnosticsCollapsedSummary() }}</span>
              @if (doctorReport(); as doc) {
                <a
                  zBtn="ghost"
                  size="sm"
                  routerLink="/providers"
                  [title]="'System-Doctor: ' + doc.summary.pass + ' OK, ' + doc.summary.warn + ' Warnungen, ' + doc.summary.fail + ' Fehler'"
                >
                  <z-badge [status]="doctorPillStatus()" [dot]="true">
                    {{ doctorPillLabel() }}
                  </z-badge>
                </a>
              }
            </div>
          } @else {
            <div class="cp-secondary-stack">
            <z-disclosure
              title="Qualitäts-Check (Tests &amp; Builds über alle Repos)"
              [summary]="qualityDisclosureSummary()"
              [open]="qualityDisclosureOpen()"
              (openChange)="qualityDisclosureOpen.set($event)"
            >
              <div class="z-stack" style="padding-top: var(--space-3);">
                @if (qualityError(); as qErr) {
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
                  <p class="body-sm cp-muted-p">
                    Noch kein Qualitäts-Check ausgeführt. Starte oben „Qualitäts-Checks starten“, um Tests &amp; Builds über alle Layer zu prüfen.
                  </p>
                }
              </div>
            </z-disclosure>

            <z-disclosure
              title="Team-Blueprint (Export &amp; Import)"
              summary="Secret-freies JSON-Bundle für Policies, ADRs, Services &amp; API-Requests"
              [open]="blueprintDisclosureOpen()"
              (openChange)="blueprintDisclosureOpen.set($event)"
            >
              <div class="z-stack" style="padding-top: var(--space-3);">
                <p class="body-sm cp-muted-p">
                  Teile dein Workspace-Setup sauber im Team oder als Backup — garantiert <strong>ohne</strong> Tokens, API-Keys, Passwörter, SSH-Schlüssel oder <code class="mono-sm">.env</code>-Werte.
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
                      Erzeugt einen portablen Snapshot für <code class="mono-sm">{{ ws.name }}</code> als
                      <code class="mono-sm">{{ blueprintDownloadFilename() }}</code>.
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
                      for="cp-blueprint-json"
                      hint="Vor dem Anwenden kannst du jederzeit einen risikofreien Trockenlauf starten."
                    >
                      <textarea
                        zInput
                        id="cp-blueprint-json"
                        rows="5"
                        class="mono-sm"
                        placeholder='{"schemaVersion": "zenit-ops-blueprint/v1", ...}'
                        [ngModel]="importJsonText()"
                        (ngModelChange)="onImportJsonTextChange($event)"
                      ></textarea>
                    </z-field>

                    <div class="cp-blueprint-checks" role="group" aria-label="Zu importierende Bestandteile">
                      <z-checkbox [checked]="importPolicy()" (checkedChange)="importPolicy.set($event)">
                        Policies
                      </z-checkbox>
                      <z-checkbox [checked]="importMemory()" (checkedChange)="importMemory.set($event)">
                        Memory-ADRs
                      </z-checkbox>
                      <z-checkbox [checked]="importServices()" (checkedChange)="importServices.set($event)">
                        Services
                      </z-checkbox>
                      <z-checkbox [checked]="importApiRequests()" (checkedChange)="importApiRequests.set($event)">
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
            </z-disclosure>

            <z-disclosure
              title="Schnellstart-Guide (4-Schritte Daily Loop) &amp; CLI-Befehle"
              summary="doctor · optimize · graph · handoff"
              [open]="cliDisclosureOpen()"
              (openChange)="cliDisclosureOpen.set($event)"
            >
              <div style="padding-top: var(--space-3);">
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
              </div>
            </z-disclosure>
          </div>
          }
        </z-panel>
      }
    </div>
  `,
})
export class CockpitComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly selfDevApi = inject(SelfDevApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly quickModeOptions = QUICK_MODE_OPTIONS;
  readonly specialistAudits = SPECIALIST_AUDITS;
  readonly compactNavTiles = COMPACT_NAV_TILES;
  readonly dailyLoopSteps = DAILY_LOOP_STEPS;
  readonly cliCommands = CLI_COMMANDS;

  readonly doctorReport = signal<DoctorReport | null>(null);
  readonly selfDevStatus = signal<SelfDevStatus | null>(null);
  readonly startingSelfDevStack = signal<boolean>(false);
  readonly startingSelfDevVerify = signal<boolean>(false);
  readonly auditAll = signal<WorkspaceAuditReport | null>(null);
  readonly pressure = signal<ContextPressure | null>(null);
  readonly tasks = signal<ProjectTask[]>([]);
  readonly fetchedPipelines = signal<PipelineRun[]>([]);
  readonly qualityReport = signal<QualityReport | null>(null);
  readonly agentBrief = signal<AgentBriefReport | null>(null);
  readonly lastOptimizeResult = signal<WorkspaceOptimizeReport | null>(null);
  readonly lastHandoff = signal<HandoffRecord | null>(null);

  // Inline Quick-Action Composer state
  readonly quickMode = signal<CockpitQuickMode>('pipeline');
  readonly quickLayerId = signal<string>('');
  readonly quickInput = signal<string>('');
  readonly submittingQuick = signal<boolean>(false);
  readonly quickError = signal<string>('');

  readonly loadingDashboard = signal<boolean>(false);
  readonly loadingBrief = signal<boolean>(false);
  readonly buildingGraph = signal<boolean>(false);
  readonly briefError = signal<string>('');
  readonly briefCopied = signal<boolean>(false);
  readonly launchingSpecialistId = signal<string>('');
  readonly optimizingAll = signal<boolean>(false);
  readonly optimizingLayerId = signal<string>('');
  readonly creatingHandoff = signal<boolean>(false);
  readonly runningQuality = signal<boolean>(false);
  readonly autofixingCheckId = signal<string>('');
  readonly auditError = signal<string>('');
  readonly qualityError = signal<string>('');
  readonly expandedQualityChecks = signal<Record<string, boolean>>({});
  readonly showAgentBrief = signal<boolean>(false);
  readonly showDiagnostics = signal<boolean>(false);
  readonly qualityDisclosureOpen = signal<boolean>(false);
  readonly blueprintDisclosureOpen = signal<boolean>(false);
  readonly cliDisclosureOpen = signal<boolean>(false);
  readonly copiedCommand = signal<string>('');

  // Express Onboarding & Setup Readiness state
  readonly welcomeGroups = signal<DetectedSolutionGroup[]>([]);
  readonly expressSettingUp = signal<string>('');
  readonly dismissedSetupStrip = signal<boolean>(false);
  readonly autoCompletingSetup = signal<boolean>(false);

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
  private briefCopyTimer: ReturnType<typeof setTimeout> | null = null;
  private lastWorkspaceId: string | null = null;

  readonly workspaceLayers = computed<LayerConfig[]>(() => {
    return this.state.selectedWorkspace()?.layers ?? [];
  });

  readonly doctorIssueCount = computed<number>(() => {
    const doc = this.doctorReport();
    if (!doc) return 0;
    return (doc.summary?.fail ?? 0) + (doc.summary?.warn ?? 0);
  });

  readonly doctorPillStatus = computed<ZBadgeStatus>(() => {
    const doc = this.doctorReport();
    if (!doc) return 'neutral';
    if ((doc.summary?.fail ?? 0) > 0) return 'danger';
    if (!doc.ok || (doc.summary?.warn ?? 0) > 0) return 'warning';
    return 'success';
  });

  readonly doctorPillLabel = computed<string>(() => {
    const doc = this.doctorReport();
    if (!doc) return 'System';
    const issues = this.doctorIssueCount();
    if (doc.ok && issues === 0) return 'System OK';
    return `${issues} ${issues === 1 ? 'System-Hinweis' : 'System-Hinweise'}`;
  });

  readonly isQuickHubSelected = computed<boolean>(() => {
    const id = this.quickLayerId();
    if (!id) return false;
    const found = this.workspaceLayers().find((l) => l.id === id);
    return found ? this.isOrchestratorLayer(found) : false;
  });

  readonly canSubmitQuick = computed<boolean>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.submittingQuick()) return false;
    if (!this.quickInput().trim()) return false;
    if (this.quickMode() === 'pipeline') {
      return Boolean(this.quickLayerId().trim());
    }
    return true;
  });

  readonly quickComposerPlaceholder = computed<string>(() => {
    switch (this.quickMode()) {
      case 'pipeline':
        return this.isQuickHubSelected()
          ? 'Ticket oder Cross-Repo-Feature für den Steuerer-Hub beschreiben (Strg+Enter zum Starten)…'
          : 'Ticket oder Aufgabe für die Pipeline beschreiben (Strg+Enter zum Starten)…';
      case 'prompt':
        return 'Direkte Anweisung an den Agenten oder Steuerer eingeben (Strg+Enter zum Starten)…';
      case 'task':
        return 'Aufgabe fürs Sprint-Board — Zeile 1 = Titel, weitere Zeilen = Beschreibung (Strg+Enter)…';
    }
  });

  readonly quickSubmitLabel = computed<string>(() => {
    return this.quickMode() === 'task' ? 'Anlegen' : 'Starten';
  });

  readonly quickSubmitIcon = computed<string>(() => {
    switch (this.quickMode()) {
      case 'pipeline':
        return 'alt_route';
      case 'task':
        return 'add_task';
      default:
        return 'play_arrow';
    }
  });

  readonly quickTargetHint = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    const layer = this.workspaceLayers().find((l) => l.id === this.quickLayerId());
    if (this.quickMode() === 'task') {
      return layer ? `Task-Board · Layer ${layer.name}` : 'Task-Board · Gesamt-Projekt';
    }
    if (layer) {
      return this.isOrchestratorLayer(layer)
        ? `Steuerer-Hub (${layer.name}) plant & delegiert`
        : `Ziel: ${layer.name}`;
    }
    return `Master-Orchestrator (${ws?.name ?? 'Workspace'})`;
  });

  readonly activeRunningPipelines = computed<PipelineRun[]>(() => {
    const merged = new Map<string, PipelineRun>();
    for (const run of this.fetchedPipelines()) {
      merged.set(run.id, run);
    }
    for (const run of this.state.activePipelineRuns()) {
      merged.set(run.id, run);
    }
    return Array.from(merged.values()).filter((r) => {
      const s = String(r.status ?? '').toUpperCase();
      return s === 'RUNNING' || s === 'AWAITING_APPROVAL' || s === 'QUEUED';
    });
  });

  readonly qualityDisclosureSummary = computed<string>(() => {
    const qr = this.qualityReport();
    if (!qr) return 'Tests & Builds je Repository auf Knopfdruck ausführen';
    const statusLabel = qr.passed ? 'Bestanden' : 'Fehlgeschlagen';
    return `${statusLabel} · ${qr.passedChecks}/${qr.totalChecks} Checks (${this.formatDurationSec(qr.durationSec)})`;
  });

  readonly agentBriefSummary = computed<string>(() => {
    const brief = this.agentBrief();
    if (!brief) {
      if (this.loadingBrief()) return 'Live Agent Brief wird geladen…';
      return 'Noch kein Code-Graph-Brief — zum Anzeigen oder Bauen aufklappen.';
    }
    return `${this.formatNumber(brief.totalFiles)} Dateien · ${this.formatNumber(brief.totalNodes)} Knoten · ${brief.cycleCount} Zyklen · API-Coverage ${brief.contractCoverage}\u00a0%`;
  });

  readonly diagnosticsBadgeStatus = computed<ZBadgeStatus>(() => {
    const qr = this.qualityReport();
    if (qr) {
      return qr.passed ? 'success' : 'danger';
    }
    const doc = this.doctorReport();
    if (doc) {
      return this.doctorPillStatus();
    }
    return 'neutral';
  });

  readonly diagnosticsHeaderSummary = computed<string>(() => {
    const qr = this.qualityReport();
    const docIssues = this.doctorIssueCount();
    if (qr) {
      const hintSuffix = docIssues > 0 ? ` · ${docIssues} Hinweise` : '';
      return `Diagnose: ${qr.passedChecks}/${qr.totalChecks} OK${hintSuffix}`;
    }
    const doc = this.doctorReport();
    if (doc) {
      const total = (doc.summary?.pass ?? 0) + (doc.summary?.warn ?? 0) + (doc.summary?.fail ?? 0);
      return `Diagnose: ${doc.summary?.pass ?? 0}/${total} OK · ${docIssues} Hinweise`;
    }
    return 'Diagnose: Bereit';
  });

  readonly diagnosticsCollapsedSummary = computed<string>(() => {
    const qr = this.qualityReport();
    if (qr) {
      return `${this.qualityDisclosureSummary()} · Team-Blueprint & CLI-Werkzeuge`;
    }
    return 'Qualitäts-Checks, Team-Blueprint (Export/Import) & CLI-Werkzeuge eingeklappt.';
  });

  readonly needsSteuererHubHint = computed<boolean>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) return false;
    const layers = ws.layers ?? [];
    if (layers.length < 2) return false;
    return !layers.some((l) => this.isOrchestratorLayer(l));
  });

  readonly setupGaps = computed<Array<{ id: string; label: string }>>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) return [];
    const gaps: Array<{ id: string; label: string }> = [];
    if (!ws.hasAgentDir) {
      gaps.push({ id: 'agent-dir', label: '.agent/ Standard fehlt' });
    }
    const a = this.auditAll();
    if (a !== null && a.averageScore < 75) {
      gaps.push({ id: 'readiness', label: `AI-Readiness ${a.averageScore}/100` });
    }
    if (this.needsSteuererHubHint()) {
      gaps.push({ id: 'hub', label: 'Steuerer-Hub noch nicht aktiv' });
    }
    return gaps;
  });

  readonly headerSubtitle = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      return 'Dein ruhiger Startpunkt für Spezialisten-Audits, Live Agent Brief, Pipelines & Kontext-Hygiene.';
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
    void this.loadSystemDoctor();

    this.destroyRef.onDestroy(() => {
      if (this.copiedResetTimer) {
        clearTimeout(this.copiedResetTimer);
        this.copiedResetTimer = null;
      }
      if (this.briefCopyTimer) {
        clearTimeout(this.briefCopyTimer);
        this.briefCopyTimer = null;
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.onWorkspaceChanged(wsId);
      });
    });

    effect(() => {
      const layers = this.workspaceLayers();
      untracked(() => {
        const current = this.quickLayerId();
        if (current && !layers.some((l) => l.id === current)) {
          this.quickLayerId.set(this.defaultQuickLayerId(layers));
        } else if (!current && this.quickMode() === 'pipeline' && layers.length > 0) {
          this.quickLayerId.set(this.defaultQuickLayerId(layers));
        }
      });
    });
  }

  private isOrchestratorLayer(layer: LayerConfig): boolean {
    const role = (layer.role ?? '').trim().toLowerCase();
    const id = (layer.id ?? '').trim().toLowerCase();
    return role === 'orchestrator' || role === 'hub' || role === 'controller' || id === 'steuerer';
  }

  private defaultQuickLayerId(layers: LayerConfig[]): string {
    if (layers.length === 0) return '';
    const hub = layers.find((l) => this.isOrchestratorLayer(l));
    if (hub) return hub.id;
    const backend = layers.find((l) => (l.role ?? '').trim().toLowerCase() === 'backend');
    if (backend) return backend.id;
    return layers[0].id;
  }

  private syncQuickLauncherForWorkspace(ws: Workspace | null): void {
    const layers = ws?.layers ?? [];
    this.quickError.set('');
    if (layers.length > 0) {
      this.quickMode.set('pipeline');
      this.quickLayerId.set(this.defaultQuickLayerId(layers));
    } else {
      this.quickMode.set('prompt');
      this.quickLayerId.set('');
    }
  }

  onQuickModeChange(value: string): void {
    if (value !== 'pipeline' && value !== 'prompt' && value !== 'task') return;
    this.quickMode.set(value);
    this.quickError.set('');
    const layers = this.workspaceLayers();
    if (value === 'pipeline' && !this.quickLayerId() && layers.length > 0) {
      this.quickLayerId.set(this.defaultQuickLayerId(layers));
    } else if (value === 'prompt' && !this.quickLayerId() && layers.length > 0) {
      const hub = layers.find((l) => this.isOrchestratorLayer(l));
      if (hub) {
        this.quickLayerId.set(hub.id);
      }
    }
  }

  onQuickComposerKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (this.canSubmitQuick()) {
        void this.submitQuickAction();
      }
    }
  }

  async submitQuickAction(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const text = this.quickInput().trim();
    if (!ws || !text || this.submittingQuick()) return;

    const mode = this.quickMode();
    const layerId = this.quickLayerId().trim();

    this.submittingQuick.set(true);
    this.quickError.set('');
    try {
      if (mode === 'pipeline') {
        if (!layerId) {
          this.quickError.set('Bitte zuerst einen Start-Layer auswählen.');
          return;
        }
        const selectedLayer = this.workspaceLayers().find((l) => l.id === layerId);
        const isHub = selectedLayer ? this.isOrchestratorLayer(selectedLayer) : false;
        const res = await this.api.startPipeline(ws.id, {
          startLayer: layerId,
          ticket: text,
          autoRetry: true,
          useWorktrees: true,
          autoPlan: isHub,
        });
        if (res.run) {
          this.state.upsertPipelineRun(res.run);
          this.fetchedPipelines.update((list) => [res.run, ...list.filter((r) => r.id !== res.run.id)]);
        }
        this.quickInput.set('');
        this.toast.success(
          isHub
            ? `Steuerer-Hub Pipeline ${res.run.id} gestartet!`
            : `Pipeline ${res.run.id} gestartet!`,
        );
        await this.router.navigateByUrl('/pipelines');
      } else if (mode === 'prompt') {
        const selectedLayer = layerId
          ? this.workspaceLayers().find((l) => l.id === layerId)
          : undefined;
        const provider = selectedLayer?.provider || ws.defaultProvider || this.state.activeProvider();
        if (selectedLayer) {
          await this.api.runLayerJob(ws.id, selectedLayer.id, {
            provider,
            mode: 'chat',
            prompt: text,
          });
          this.toast.success(`Auftrag an „${selectedLayer.name}“ gestartet.`);
        } else {
          await this.api.runPrompt(ws.id, {
            prompt: text,
            provider,
            mode: 'master',
          });
          this.toast.success(`Agent-Job in „${ws.name}“ gestartet.`);
        }
        this.quickInput.set('');
        void this.state.refreshWorkspaces();
        await this.router.navigateByUrl('/mission-control');
      } else {
        const lines = text.split('\n');
        const title = lines[0].trim();
        const description = lines.slice(1).join('\n').trim() || undefined;
        const created = await this.api.createTask(ws.id, {
          title,
          description,
          priority: 'medium',
          targetLayer: layerId || undefined,
        });
        if (created) {
          this.tasks.update((list) => [created, ...list.filter((t) => t.id !== created.id)]);
        }
        this.quickInput.set('');
        this.toast.success(`Task „${title}“ angelegt.`, {
          actionLabel: 'Zum Board',
          action: () => void this.router.navigateByUrl('/tasks'),
        });
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Schnellstart-Aktion fehlgeschlagen.');
      this.quickError.set(msg);
      this.toast.error(msg);
    } finally {
      this.submittingQuick.set(false);
    }
  }

  private async loadSystemDoctor(): Promise<void> {
    try {
      const report = await this.api.getSystemDoctor();
      this.doctorReport.set(report);
    } catch {
      // Non-blocking status pill: ignore transient doctor errors
    }
  }

  private onWorkspaceChanged(wsId: string): void {
    this.auditError.set('');
    this.qualityError.set('');
    this.briefError.set('');
    this.quickError.set('');
    this.lastOptimizeResult.set(null);
    this.lastHandoff.set(null);
    this.expandedQualityChecks.set({});
    this.showAgentBrief.set(false);
    this.showDiagnostics.set(false);
    this.qualityDisclosureOpen.set(false);
    this.exportedBundle.set(null);
    this.exportedBlueprintJson.set('');
    this.exportPreviewOpen.set(false);
    this.blueprintExportError.set('');
    this.blueprintImportError.set('');
    this.importResult.set(null);
    this.dismissedSetupStrip.set(false);
    this.fetchedPipelines.set([]);
    this.selfDevStatus.set(null);

    this.syncQuickLauncherForWorkspace(this.state.selectedWorkspace());

    if (!wsId) {
      this.loadSeq += 1;
      this.auditAll.set(null);
      this.pressure.set(null);
      this.tasks.set([]);
      this.qualityReport.set(null);
      this.agentBrief.set(null);
      void this.loadWelcomeDiscovery();
      return;
    }

    void this.loadWorkspaceCockpit(wsId);
  }

  private async loadWelcomeDiscovery(): Promise<void> {
    try {
      const res = await this.api.scanLocalRepos();
      this.welcomeGroups.set(res.solutionGroups ?? []);
    } catch {
      this.welcomeGroups.set([]);
    }
  }

  private detectedMCPTargetClients(): string[] {
    const clients = ['agents', 'cursor'];
    for (const p of this.state.providers()) {
      if (!p.found) continue;
      if (p.id === 'antigravity' && !clients.includes('antigravity')) clients.push('antigravity');
      if (p.id === 'gemini-cli' && !clients.includes('gemini_cli')) clients.push('gemini_cli');
      if (p.id === 'codex' && !clients.includes('codex')) clients.push('codex');
    }
    return clients;
  }

  async quickSetupGroupFromWelcome(grp: DetectedSolutionGroup): Promise<void> {
    if (this.expressSettingUp()) return;
    this.expressSettingUp.set(grp.parentPath);
    try {
      const provs = this.state.providers();
      const preferred =
        provs.find((p) => p.id === 'antigravity' && p.found)?.id ??
        provs.find((p) => p.found)?.id ??
        this.state.activeProvider() ??
        'antigravity';
      const isAgy = preferred === 'antigravity';
      const usedIds = new Set<string>();
      const makeId = (entry: DirEntry): string => {
        const role = (entry.suggestedRole ?? 'service').toLowerCase();
        if (role === 'daemon' && !usedIds.has('daemon') && entry.name.toLowerCase().includes('daemon')) {
          usedIds.add('daemon');
          return 'daemon';
        }
        const base = entry.name.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-|-$/g, '') || role;
        let cand = base;
        let n = 2;
        while (usedIds.has(cand)) cand = `${base}-${n++}`;
        usedIds.add(cand);
        return cand;
      };

      const spokeMeta = grp.repos.map((r) => ({
        entry: r,
        id: makeId(r),
        role: (r.suggestedRole ?? 'service').toLowerCase(),
      }));
      const uiIds = spokeMeta.filter((s) => s.role === 'ui-lib').map((s) => s.id);
      const spokeIds = spokeMeta.map((s) => s.id);

      const layers: LayerConfig[] = [
        {
          id: 'steuerer',
          name: 'Hub Orchestrator',
          role: 'orchestrator',
          agentProfile: 'architect',
          access: 'read-only',
          path: grp.parentPath,
          provider: preferred,
          model: isAgy ? 'gemini-4-neon' : '',
          effort: isAgy ? 'high' : '',
          retryModel: isAgy ? 'gemini-4-neon-xhigh' : '',
          useWorktree: false,
          triggers: spokeIds,
          canRequest: spokeIds,
          requireApproval: false,
          maxHops: 6,
        },
        ...spokeMeta.map((s): LayerConfig => {
          const isPlanner = s.role === 'backend' || s.role === 'ui-lib';
          const hook =
            s.role === 'ui-lib'
              ? 'npm run build:lib'
              : s.role === 'frontend'
                ? 'npm run build'
                : s.entry.techStack.includes('Go')
                  ? 'go test ./...'
                  : '';
          return {
            id: s.id,
            name: s.entry.name,
            role: s.role,
            access: 'worktree-write',
            path: s.entry.path,
            provider: preferred,
            model: isAgy ? (isPlanner ? 'gemini-4-neon' : 'gemini-4-hydrogen') : '',
            effort: isAgy ? 'high' : '',
            retryModel: isAgy ? (isPlanner ? 'gemini-4-neon-xhigh' : 'gemini-4-neon') : '',
            postHook: hook,
            contractFile: s.role === 'ui-lib' ? 'README.md' : 'CONTRACTS.md',
            useWorktree: true,
            triggers: [],
            canRequest: s.role === 'frontend' && uiIds.length > 0 ? [...uiIds, 'steuerer'] : ['steuerer'],
            requireApproval: s.role === 'ui-lib',
            autoBranchPrefix: 'feat/agent-',
            maxHops: 6,
          };
        }),
      ];

      const res = await this.api.createSolution({
        name: grp.name,
        group: 'Produkte',
        defaultProvider: preferred,
        setupHarnessAll: true,
        installRecommendedSubagents: true,
        layers,
      });
      const wsId = res.workspace.id;

      await Promise.allSettled([
        this.api.optimizeWorkspaceAll(wsId, { rebuildGraph: true, installGitHook: false }),
        this.api.applyEnvArch(wsId, {
          targetClients: this.detectedMCPTargetClients(),
          buildCodeGraph: false,
          seedMemory: true,
          applyPolicyPreset: true,
        }),
      ]);

      await this.state.refreshWorkspaces();
      this.state.selectWorkspace(wsId);
      this.toast.success(`Steuerer-Hub „${grp.name}“ (${grp.repos.length} Repos) komplett eingerichtet!`);
      await this.router.navigateByUrl('/pipelines');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Express-Setup fehlgeschlagen.'));
    } finally {
      this.expressSettingUp.set('');
    }
  }

  async quickAutoCompleteSetup(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.autoCompletingSetup()) return;
    this.autoCompletingSetup.set(true);
    try {
      await Promise.allSettled([
        this.api.optimizeWorkspaceAll(ws.id, { rebuildGraph: true, installGitHook: false }),
        this.api.applyEnvArch(ws.id, {
          targetClients: this.detectedMCPTargetClients(),
          buildCodeGraph: false,
          seedMemory: true,
          applyPolicyPreset: true,
        }),
        this.api.installSubagentTemplates(ws.id, { templateIds: ['recommended'], overwrite: false }),
      ]);
      await this.refreshCockpit();
      this.toast.success('Komplett-Setup abgeschlossen: .agent/, CodeGraph, MCP-Clients & Spezialisten bereit.');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Komplett-Setup fehlgeschlagen.'));
    } finally {
      this.autoCompletingSetup.set(false);
    }
  }

  async refreshCockpit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    await Promise.all([
      this.state.refreshWorkspaces(),
      this.state.refreshTelemetry(),
      this.loadSystemDoctor(),
      ws ? this.loadWorkspaceCockpit(ws.id) : this.loadWelcomeDiscovery(),
    ]);
  }

  private async loadWorkspaceCockpit(workspaceId: string): Promise<void> {
    // Post-action reloads (optimize, handoff) must not pull a previous workspace into the current view.
    if (workspaceId !== this.state.selectedWorkspaceIdResolved()) return;
    const seq = ++this.loadSeq;
    this.loadingDashboard.set(true);
    this.loadingBrief.set(true);
    this.auditError.set('');
    this.briefError.set('');

    void this.loadSelfDevStatus(workspaceId, seq);

    const [auditRes, pressureRes, tasksRes, qualityRes, briefRes, pipeRes] = await Promise.allSettled([
      this.api.auditWorkspaceAll(workspaceId),
      this.api.getContextPressure(workspaceId),
      this.api.listTasks(workspaceId),
      this.api.getLatestQuality(workspaceId),
      this.api.getGraphBrief(workspaceId, { maxTokens: 800 }),
      this.api.listPipelineRuns(workspaceId),
    ]);

    if (seq !== this.loadSeq) {
      return;
    }

    if (auditRes.status === 'fulfilled') {
      this.auditAll.set(auditRes.value);
    } else {
      this.auditAll.set(null);
      this.auditError.set(
        extractError(auditRes.reason, 'Multi-Repo AI-Readiness konnte nicht geladen werden.'),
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

    if (briefRes.status === 'fulfilled') {
      this.agentBrief.set(briefRes.value);
    } else {
      this.agentBrief.set(null);
      this.briefError.set(
        extractError(briefRes.reason, 'Noch kein Code Knowledge Graph für diesen Workspace vorhanden.'),
      );
    }

    if (pipeRes.status === 'fulfilled') {
      this.fetchedPipelines.set(pipeRes.value.runs ?? []);
    } else {
      this.fetchedPipelines.set([]);
    }

    this.loadingBrief.set(false);
    this.loadingDashboard.set(false);
  }

  private async loadSelfDevStatus(workspaceId: string, seq: number): Promise<void> {
    try {
      const status = await this.selfDevApi.getStatus(workspaceId);
      if (seq !== this.loadSeq) return;
      this.selfDevStatus.set(status);
    } catch {
      if (seq !== this.loadSeq) return;
      this.selfDevStatus.set(null);
    }
  }

  selfDevVersionBadge(sd: SelfDevStatus): string {
    const parts: string[] = [];
    if (sd.gitBranch?.trim()) {
      parts.push(sd.gitBranch.trim());
    }
    const rawVer = (sd.currentVersion ?? '').trim();
    if (rawVer) {
      parts.push(rawVer.startsWith('v') || rawVer === 'dev' ? rawVer : `v${rawVer}`);
    }
    return parts.length > 0 ? parts.join(' · ') : 'zenit-ops';
  }

  isSelfDevStackRunning(sd: SelfDevStatus): boolean {
    return Boolean(sd.devStack?.backendRunning && sd.devStack?.frontendRunning);
  }

  async startSelfDevStackFromCockpit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.startingSelfDevStack()) return;

    this.startingSelfDevStack.set(true);
    try {
      const res = await this.selfDevApi.startDevStack(ws.id);
      if (res.status && ws.id === this.state.selectedWorkspaceIdResolved()) {
        this.selfDevStatus.set(res.status);
      }
      const started = res.started ?? [];
      this.toast.success(
        started.length > 0
          ? `Dev-Stack gestartet: ${started.join(', ')}`
          : 'Isolierter Dev-Stack (:3334 / :4200) läuft bereits.',
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Dev-Stack konnte nicht gestartet werden.'));
    } finally {
      this.startingSelfDevStack.set(false);
    }
  }

  async startSelfDevVerifyFromCockpit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.startingSelfDevVerify()) return;

    this.startingSelfDevVerify.set(true);
    try {
      await this.selfDevApi.startVerify(ws.id, { withBrowser: false });
      this.toast.info('6-Gate Verifikation gestartet — öffne Self-Improvement Studio.');
      await this.router.navigateByUrl('/self-dev');
    } catch (err: unknown) {
      this.toast.error(extractError(err, '6-Gate Verifikation konnte nicht gestartet werden.'));
    } finally {
      this.startingSelfDevVerify.set(false);
    }
  }

  async refreshAgentBrief(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.loadingBrief()) return;

    this.loadingBrief.set(true);
    this.briefError.set('');
    try {
      const brief = await this.api.getGraphBrief(ws.id, { maxTokens: 800 });
      if (ws.id !== this.state.selectedWorkspaceIdResolved()) return;
      this.agentBrief.set(brief);
    } catch (err: unknown) {
      if (ws.id !== this.state.selectedWorkspaceIdResolved()) return;
      this.agentBrief.set(null);
      this.briefError.set(extractError(err, 'Agent Brief konnte nicht geladen werden.'));
    } finally {
      this.loadingBrief.set(false);
    }
  }

  async buildGraphForBrief(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.buildingGraph()) return;

    this.buildingGraph.set(true);
    this.briefError.set('');
    try {
      await this.api.buildCodeGraph(ws.id);
      await this.refreshAgentBrief();
      this.toast.success('Code Knowledge Graph & Agent Brief erstellt.');
    } catch (err: unknown) {
      const msg = extractError(err, 'Code Knowledge Graph konnte nicht gebaut werden.');
      this.briefError.set(msg);
      this.toast.error(msg);
    } finally {
      this.buildingGraph.set(false);
    }
  }

  async copyAgentBrief(): Promise<void> {
    const md = this.agentBrief()?.briefMarkdown;
    if (!md) return;
    try {
      await navigator.clipboard.writeText(md);
      this.briefCopied.set(true);
      if (this.briefCopyTimer) {
        clearTimeout(this.briefCopyTimer);
      }
      this.briefCopyTimer = setTimeout(() => {
        this.briefCopied.set(false);
      }, 2000);
      this.toast.success('Agent Brief (Markdown) in die Zwischenablage kopiert.');
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  async launchSpecialistAudit(spec: SpecialistShortcut): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.launchingSpecialistId()) return;

    this.launchingSpecialistId.set(spec.id);
    try {
      try {
        await this.api.installSubagentTemplates(ws.id, {
          templateId: spec.id,
          overwrite: false,
        });
      } catch {
        // Already installed (409) or workspace already has a customized persona — proceed to spawn.
      }

      await this.api.spawnSubagent(ws.id, {
        subagent: spec.id,
        prompt: spec.defaultPrompt,
        access: 'read-only',
      });
      this.toast.success(`${spec.title} gestartet — öffne Subagent-Studio.`);
      void this.state.refreshWorkspaces();
      await this.router.navigate(['/agents'], { queryParams: { tab: 'swarm', agent: spec.id } });
    } catch (err: unknown) {
      this.toast.error(extractError(err, `${spec.title} konnte nicht gestartet werden.`));
    } finally {
      this.launchingSpecialistId.set('');
    }
  }

  private applyQualityReport(report: QualityReport | null, autoExpand = false): void {
    this.qualityReport.set(report);
    if (!report) {
      this.expandedQualityChecks.set({});
      return;
    }
    this.expandedQualityChecks.set({});
    if (autoExpand) {
      this.showDiagnostics.set(true);
      this.qualityDisclosureOpen.set(true);
    }
  }

  async runQualityChecks(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.runningQuality()) return;

    this.showDiagnostics.set(true);
    this.qualityDisclosureOpen.set(true);
    this.runningQuality.set(true);
    this.qualityError.set('');
    try {
      const res = await this.api.runQualityChecks(ws.id);
      if (ws.id !== this.state.selectedWorkspaceIdResolved()) return;
      this.applyQualityReport(res.report, true);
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
      const msg = extractError(err, 'Qualitäts-Checks konnten nicht ausgeführt werden.');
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
        extractError(err, `KI-Autofix für „${check.name}“ konnte nicht gestartet werden.`),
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
      if (ws.id === this.state.selectedWorkspaceIdResolved()) this.lastOptimizeResult.set(report);
      const delta = report.averageScoreAfter - report.averageScoreBefore;
      const deltaText = delta > 0 ? ` (+${delta} Punkte)` : '';
      this.toast.success(
        `Alle Repos optimiert: ${report.averageScoreAfter}\u00a0% (Note ${report.gradeAfter})${deltaText}`,
      );
      await this.loadWorkspaceCockpit(ws.id);
      void this.state.refreshWorkspaces();
    } catch (err: unknown) {
      const msg = extractError(err, 'Multi-Repo-Optimierung fehlgeschlagen.');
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
        extractError(err, `${entry.layerName} konnte nicht optimiert werden.`),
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
      if (ws.id === this.state.selectedWorkspaceIdResolved()) this.lastHandoff.set(res.handoff);
      this.toast.success(
        `Handoff erstellt (~${this.formatNumber(res.handoff.savedTokensEstimate)} Tokens eingespart)`,
      );
      await this.loadWorkspaceCockpit(ws.id);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Handoff konnte nicht erstellt werden.'));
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
      if (ws.id === this.state.selectedWorkspaceIdResolved()) {
        this.exportedBundle.set(bundle);
        this.exportedBlueprintJson.set(prettyJson);
        this.exportPreviewOpen.set(false);
      }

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
      const msg = extractError(err, 'Team-Blueprint konnte nicht exportiert werden.');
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
      const msg = extractError(err, 'Ungültiges JSON-Format im Team-Blueprint.');
      this.blueprintImportError.set(`JSON konnte nicht geparst werden: ${msg}`);
      this.toast.error('Ungültiges Team-Blueprint JSON.');
      return;
    }

    const request = {
      bundle,
      importPolicy: this.importPolicy(),
      importMemory: this.importMemory(),
      importServices: this.importServices(),
      importApiRequests: this.importApiRequests(),
    };

    if (!dryRun) {
      // The confirmation must list the commands/hooks the import would activate, even without a prior preview.
      let warnings: string[] = [];
      this.importingBlueprint.set(true);
      this.importingDryRun.set(false);
      try {
        warnings = (await this.api.importWorkspaceSnapshot(ws.id, { ...request, dryRun: true })).warnings ?? [];
      } catch (err: unknown) {
        this.blueprintImportError.set(extractError(err, 'Trockenlauf für Team-Blueprint fehlgeschlagen.'));
        return;
      } finally {
        this.importingBlueprint.set(false);
      }
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Team-Blueprint in „${ws.name}“ importieren?`,
          body:
            'Die ausgewählten Bestandteile (Policies, Memory-ADRs, Services, API-Requests) und Workspace-Metadaten dieses Workspaces werden mit dem Blueprint überschrieben bzw. ergänzt.' +
            (warnings.length ? ` Hinweise: ${warnings.map((w) => `• ${w}`).join(' ')}` : ''),
          confirmLabel: 'Importieren',
          cancelLabel: 'Abbrechen',
          danger: true,
        }),
      );
      if (!confirmed || ws.id !== this.state.selectedWorkspaceIdResolved()) return;
    }

    this.importingBlueprint.set(true);
    this.importingDryRun.set(dryRun);
    this.blueprintImportError.set('');
    try {
      const result = await this.api.importWorkspaceSnapshot(ws.id, { ...request, dryRun });
      if (ws.id === this.state.selectedWorkspaceIdResolved()) this.importResult.set(result);
      if (dryRun) {
        this.toast.info(result.message || 'Trockenlauf abgeschlossen — prüfe die Vorschau.');
      } else {
        this.toast.success(result.message || 'Team-Blueprint erfolgreich importiert.');
        await this.refreshCockpit();
      }
    } catch (err: unknown) {
      const msg = extractError(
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
}
