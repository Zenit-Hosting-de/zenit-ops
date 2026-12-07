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
  ZAlertAction,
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
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  DeepBrowserNetworkError,
  DeepBrowserTestRunResult,
  DevOpsDeepApiService,
} from '../../core/devops-deep-api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  BrowserAuditFinding,
  BrowserConsoleEntry,
  BrowserDOMSnapshot,
  BrowserInteractiveElement,
  BrowserNavigateResult,
  BrowserPageAuditReport,
  BrowserStatusInfo,
  BrowserTestScenario,
  BrowserTestStep,
  ModelOption,
} from '../../core/models';

type BrowserHubTab = 'live' | 'tests' | 'audit' | 'qa-agent';
type DevToolsSubTab = 'dom' | 'console' | 'network';
type AuditSeverityFilter = 'all' | 'critical' | 'warning' | 'info';
type ViewportPresetId = 'desktop' | 'tablet' | 'mobile';
type BrowserStepAction = BrowserTestStep['action'];

interface ViewportPreset {
  id: ViewportPresetId;
  label: string;
  width: number;
  height: number;
}

interface StepActionMeta {
  action: BrowserStepAction;
  label: string;
  targetPlaceholder: string;
  valuePlaceholder: string;
  needsTarget: boolean;
  needsValue: boolean;
}

interface MCPBrowserToolDoc {
  name: string;
  summary: string;
}

const MAIN_TAB_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'live', label: 'Live-Browser & DevTools' },
  { value: 'tests', label: 'E2E Browser-Tests' },
  { value: 'audit', label: 'A11y & Perf Audit' },
  { value: 'qa-agent', label: 'Autonomer Browser-Test-Agent (qa-browser)' },
];

const QUICK_URLS: readonly string[] = [
  'http://127.0.0.1:3333',
  'http://127.0.0.1:4200',
  'http://127.0.0.1:3000',
  'http://127.0.0.1:8080',
];

const VIEWPORT_PRESETS: readonly ViewportPreset[] = [
  { id: 'desktop', label: 'Desktop 1440×900', width: 1440, height: 900 },
  { id: 'tablet', label: 'Tablet 768×1024', width: 768, height: 1024 },
  { id: 'mobile', label: 'Mobile 390×844', width: 390, height: 844 },
];

const STEP_ACTION_META: readonly StepActionMeta[] = [
  {
    action: 'navigate',
    label: 'navigate — Seite öffnen',
    targetPlaceholder: 'Pfad oder URL, z. B. / oder /login',
    valuePlaceholder: 'Optional',
    needsTarget: true,
    needsValue: false,
  },
  {
    action: 'wait',
    label: 'wait — Warten (ms oder Selektor)',
    targetPlaceholder: 'Optional: CSS-Selektor',
    valuePlaceholder: 'Wartezeit in ms, z. B. 800',
    needsTarget: false,
    needsValue: true,
  },
  {
    action: 'click',
    label: 'click — Element klicken',
    targetPlaceholder: 'CSS-Selektor oder Text, z. B. button[type="submit"]',
    valuePlaceholder: 'Optional',
    needsTarget: true,
    needsValue: false,
  },
  {
    action: 'type',
    label: 'type — Text eingeben',
    targetPlaceholder: 'CSS-Selektor, z. B. input[name="email"]',
    valuePlaceholder: 'Einzugebender Text',
    needsTarget: true,
    needsValue: true,
  },
  {
    action: 'assert_text',
    label: 'assert_text — Text prüfen',
    targetPlaceholder: 'Optional: CSS-Selektor (leer = gesamte Seite)',
    valuePlaceholder: 'Erwarteter Text auf der Seite',
    needsTarget: false,
    needsValue: true,
  },
  {
    action: 'assert_selector',
    label: 'assert_selector — Element prüfen',
    targetPlaceholder: 'CSS-Selektor, z. B. main, [data-testid="dashboard"]',
    valuePlaceholder: 'Optional',
    needsTarget: true,
    needsValue: false,
  },
  {
    action: 'assert_no_console_errors',
    label: 'assert_no_console_errors — Keine Console-Fehler',
    targetPlaceholder: 'Keine Angabe nötig',
    valuePlaceholder: 'Keine Angabe nötig',
    needsTarget: false,
    needsValue: false,
  },
  {
    action: 'assert_no_network_errors',
    label: 'assert_no_network_errors — Keine 4xx/5xx-Fehler',
    targetPlaceholder: 'Keine Angabe nötig',
    valuePlaceholder: 'Keine Angabe nötig',
    needsTarget: false,
    needsValue: false,
  },
  {
    action: 'screenshot',
    label: 'screenshot — Screenshot aufnehmen',
    targetPlaceholder: 'Optional: Bezeichnung',
    valuePlaceholder: 'Optional: full',
    needsTarget: false,
    needsValue: false,
  },
  {
    action: 'eval',
    label: 'eval — JavaScript ausführen',
    targetPlaceholder: 'Optional',
    valuePlaceholder: 'JS-Ausdruck, z. B. document.title',
    needsTarget: false,
    needsValue: true,
  },
  {
    action: 'viewport',
    label: 'viewport — Viewport ändern',
    targetPlaceholder: 'Breite×Höhe, z. B. 390x844',
    valuePlaceholder: 'Optional: 390x844',
    needsTarget: true,
    needsValue: false,
  },
];

const QA_FOCUS_CHIPS: readonly string[] = [
  'Login & Hauptnavigation prüfen',
  'Alle Formulare & Validierungen testen',
  'Responsive Layout Desktop + Mobile prüfen',
  'API- & Console-Fehler jagen und fixen',
];

const MCP_BROWSER_TOOLS: readonly MCPBrowserToolDoc[] = [
  { name: 'zenit_browser_navigate', summary: 'URL laden & Viewport steuern' },
  { name: 'zenit_browser_dom', summary: 'Interaktive Elemente & Seitenstruktur lesen' },
  { name: 'zenit_browser_click', summary: 'Elemente per Selektor oder Text klicken' },
  { name: 'zenit_browser_type', summary: 'Formularfelder befüllen' },
  { name: 'zenit_browser_eval', summary: 'JavaScript live im Seitenkontext ausführen' },
  { name: 'zenit_browser_screenshot', summary: 'Sichtbereich oder Full-Page erfassen' },
  { name: 'zenit_browser_console', summary: 'Console-Logs & JS-Exceptions auslesen' },
  { name: 'zenit_browser_network', summary: '4xx/5xx & fehlgeschlagene Requests prüfen' },
  { name: 'zenit_browser_test', summary: 'Mehrstufige E2E-Szenarien automatisch ausführen' },
  { name: 'zenit_browser_audit', summary: 'Barrierefreiheit (A11y), Performance & DOM-Hygiene (Note A–F) prüfen' },
];

const ANTIGRAVITY_FALLBACK_MODELS: readonly ModelOption[] = [
  { id: 'gemini-4-neon', label: 'Gemini 4 Neon', tier: 'Planner' },
  { id: 'gemini-4-hydrogen', label: 'Gemini 4 Hydrogen', tier: 'Fast 4x' },
];

const EFFORT_OPTIONS: readonly { value: string; label: string }[] = [
  { value: '', label: 'Provider-Standard' },
  { value: 'low', label: 'Niedrig (low)' },
  { value: 'medium', label: 'Mittel (medium)' },
  { value: 'high', label: 'Hoch (high)' },
  { value: 'max', label: 'Maximal (max)' },
];

@Component({
  selector: 'app-browser',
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
    ZEmptyState,
    ZEmptyAction,
    ZField,
    ZInput,
    ZSelect,
    ZCheckbox,
    ZIcon,
    ZAlert,
    ZAlertAction,
    ZSegment,
    ZDisclosure,
    ZTableContainer,
    ZTable,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .br-status-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .br-status-bar__group {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
    }

    .br-tab-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .br-url-bar {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 860px) {
      .br-url-bar {
        grid-template-columns: minmax(0, 1fr) minmax(190px, 230px) auto;
      }
    }

    .br-chip-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .br-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: var(--space-1) var(--space-2);
      border-radius: var(--radius-sm);
      border: 1px solid var(--border);
      background: var(--surface-raised);
      color: var(--text-muted);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
    }

    .br-chip:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
      color: var(--text);
    }

    .br-chip--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--text);
    }

    .br-action-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 1040px) {
      .br-action-grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .br-action-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }

    .br-split {
      display: grid;
      gap: var(--space-5);
      grid-template-columns: minmax(0, 1fr);
      align-items: start;
    }

    @media (min-width: 1100px) {
      .br-split {
        grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr);
      }
    }

    .br-shot-frame {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      overflow: hidden;
    }

    .br-shot-img {
      display: block;
      width: 100%;
      height: auto;
      max-height: calc(var(--space-9) * 6.5);
      object-fit: contain;
      border-radius: var(--radius-sm);
      background: var(--surface);
      border: 1px solid var(--border);
    }

    .br-shot-meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-2);
      color: var(--text-muted);
    }

    .br-inspector-list {
      display: grid;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 5.2);
      overflow-y: auto;
      padding-right: var(--space-1);
    }

    .br-dom-row {
      display: grid;
      gap: var(--space-1);
      width: 100%;
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      text-align: left;
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .br-dom-row:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .br-dom-row--selected {
      background: var(--accent-subtle);
      border-color: var(--accent);
    }

    .br-dom-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .br-dom-selector {
      color: var(--info);
      word-break: break-all;
    }

    .br-log-row {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .br-log-row--danger {
      border-left-color: var(--danger);
      background: var(--danger-subtle);
    }

    .br-log-row--warning {
      border-left-color: var(--warning);
      background: var(--warning-subtle);
    }

    .br-log-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .br-log-text {
      margin: 0;
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .br-eval-box {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .br-preset-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(270px, 1fr));
    }

    .br-preset-card {
      display: grid;
      grid-template-rows: auto 1fr auto;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .br-preset-card:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .br-preset-head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .br-preset-actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .br-step-list {
      display: grid;
      gap: var(--space-2);
    }

    .br-step-row {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .br-step-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .br-step-fields {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 860px) {
      .br-step-fields {
        grid-template-columns: minmax(200px, 1.1fr) minmax(0, 1.1fr) minmax(0, 1fr) 110px;
      }
    }

    .br-run-list {
      display: grid;
      gap: var(--space-4);
    }

    .br-run-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 4px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .br-run-card--passed {
      border-left-color: var(--success);
    }

    .br-run-card--failed {
      border-left-color: var(--danger);
    }

    .br-run-head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .br-run-fix-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--danger-subtle);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .br-thumb-wrap {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      gap: var(--space-3);
    }

    .br-thumb-img {
      display: block;
      width: calc(var(--space-9) * 2.4);
      max-width: 100%;
      height: auto;
      border-radius: var(--radius-sm);
      border: 1px solid var(--border);
      background: var(--bg);
      cursor: pointer;
    }

    .br-thumb-img--expanded {
      width: 100%;
      max-height: calc(var(--space-9) * 5.8);
      object-fit: contain;
    }

    .br-mcp-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fit, minmax(230px, 1fr));
    }

    .br-mcp-card {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .br-qa-footer {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding-top: var(--space-3);
      border-top: 1px solid var(--border);
    }

    .br-muted-p {
      margin: 0;
      color: var(--text-muted);
    }

    .br-truncate {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      max-width: 100%;
    }

    .br-audit-bar {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 820px) {
      .br-audit-bar {
        grid-template-columns: minmax(0, 1fr) auto;
      }
    }

    .br-audit-hero {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-4);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .br-audit-grade {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: calc(var(--space-8) + var(--space-2));
      height: calc(var(--space-8) + var(--space-2));
      border-radius: var(--radius-md);
      border: 2px solid var(--border-control);
      background: var(--surface);
      color: var(--text);
      font-weight: 700;
      line-height: 1;
      flex-shrink: 0;
    }

    .br-audit-grade--success {
      border-color: var(--success);
      background: var(--success-subtle);
      color: var(--success);
    }

    .br-audit-grade--info {
      border-color: var(--info);
      background: var(--accent-subtle);
      color: var(--info);
    }

    .br-audit-grade--warning {
      border-color: var(--warning);
      background: var(--warning-subtle);
      color: var(--warning);
    }

    .br-audit-grade--danger {
      border-color: var(--danger);
      background: var(--danger-subtle);
      color: var(--danger);
    }

    .br-audit-kpi-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
    }

    .br-audit-kpi {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .br-audit-kpi--warn {
      border-left: 3px solid var(--warning);
    }

    .br-audit-kpi--danger {
      border-left: 3px solid var(--danger);
    }

    .br-audit-kpi__value {
      color: var(--text);
    }

    .br-audit-fix-bar {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .br-audit-fix-row {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 820px) {
      .br-audit-fix-row {
        grid-template-columns: minmax(0, 1fr) auto;
      }
    }

    .br-finding-list {
      display: grid;
      gap: var(--space-2);
    }

    .br-finding-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--info);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .br-finding-card--critical {
      border-left-color: var(--danger);
      background: var(--danger-subtle);
    }

    .br-finding-card--warning {
      border-left-color: var(--warning);
      background: var(--warning-subtle);
    }

    .br-finding-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .br-finding-selector {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .br-preset-card--active {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .br-net-body-box {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
    }

    .br-net-body-pre {
      max-height: 240px;
      overflow-y: auto;
      white-space: pre-wrap;
      word-break: break-word;
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Browser &amp; QA-Test-Agent"
        sub="Integrierter Headless-Chromium (CDP) für Entwicklung, MCP-Browser-Tools, E2E-Tests &amp; autonome UI-Test-Agenten"
      >
        <button
          zBtn="secondary"
          size="sm"
          type="button"
          [loading]="loadingStatus()"
          (click)="refreshStatus()"
        >
          <z-icon name="refresh" size="sm" />
          Status aktualisieren
        </button>
        <button
          zBtn="secondary"
          size="sm"
          type="button"
          [disabled]="!status()?.available"
          [loading]="takingScreenshot()"
          (click)="takeScreenshot()"
        >
          <z-icon name="photo_camera" size="sm" />
          Screenshot
        </button>
        <button
          zBtn="danger"
          size="sm"
          type="button"
          [disabled]="!status()?.running"
          [loading]="closingSession()"
          (click)="closeSession()"
        >
          <z-icon name="close" size="sm" />
          Session beenden
        </button>
      </z-page-header>

      <!-- Live Status Bar -->
      <section class="br-status-bar" aria-label="Browser-Status und Diagnose-Kennzahlen">
        <div class="br-status-bar__group">
          @if (status(); as st) {
            <z-badge [status]="st.available ? 'success' : 'danger'" [dot]="true">
              {{ st.available ? 'Browser erkannt' : 'Kein Browser erkannt' }}
            </z-badge>
            <z-badge [status]="st.running ? 'info' : 'neutral'" [dot]="true">
              {{ st.running ? 'Session aktiv' : 'Session inaktiv' }}
            </z-badge>
            <z-badge [status]="consoleErrorCount() > 0 ? 'danger' : 'success'">
              Console-Fehler: {{ consoleErrorCount() }}
            </z-badge>
            <z-badge [status]="networkErrorCount() > 0 ? 'danger' : 'success'">
              Netzwerk-Fehler: {{ networkErrorCount() }}
            </z-badge>
            @if (st.running && st.viewportWidth > 0 && st.viewportHeight > 0) {
              <z-badge status="neutral">
                {{ st.viewportWidth }}×{{ st.viewportHeight }}
              </z-badge>
            }
          } @else {
            <z-badge status="neutral">Browser-Status wird geprüft…</z-badge>
          }
        </div>

        <div class="br-status-bar__group">
          @if (status()?.binaryPath; as binPath) {
            <span class="caption z-mono z-muted br-truncate" [title]="binPath">{{ binPath }}</span>
          }
          @if (state.selectedWorkspace(); as ws) {
            <z-badge status="neutral">Projekt: {{ ws.name }}</z-badge>
          }
        </div>
      </section>

      <!-- Missing Chromium Warning -->
      @if (status() && !status()!.available) {
        <z-alert
          status="warning"
          title="Kein Chromium-, Chrome- oder Edge-Browser gefunden"
          icon="warning"
        >
          Zenit Ops erkennt Google Chrome, Chromium, Brave und Microsoft Edge automatisch in Standard-Pfaden.
          Falls kein Browser gefunden wird, installiere Chromium oder setze vor dem Start die Umgebungsvariable
          <code class="mono-sm">ZENIT_BROWSER_BIN</code> (z.&nbsp;B.
          <code class="mono-sm">ZENIT_BROWSER_BIN=/usr/bin/chromium</code>).
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            zAlertAction
            [loading]="loadingStatus()"
            (click)="refreshStatus()"
          >
            Erneut prüfen
          </button>
        </z-alert>
      }

      @if (statusError(); as sErr) {
        <z-alert status="danger" title="Browser-Backend nicht erreichbar" icon="error">
          {{ sErr }}
        </z-alert>
      }

      <!-- 3 Main Tabs -->
      <div class="br-tab-row">
        <z-segment
          ariaLabel="Browser-Bereiche"
          [options]="mainTabOptions"
          [value]="activeTab()"
          (valueChange)="onMainTabChange($event)"
        />
        @if (lastNav(); as nav) {
          <div class="z-cluster">
            <z-badge [status]="nav.status >= 400 || nav.status === 0 ? 'danger' : 'success'">
              HTTP {{ nav.status || '—' }}
            </z-badge>
            <span class="caption z-mono z-muted">{{ nav.durationMs }}&nbsp;ms</span>
          </div>
        }
      </div>

      <!-- ================================================================= -->
      <!-- TAB 1: LIVE-BROWSER & DEVTOOLS                                     -->
      <!-- ================================================================= -->
      @if (activeTab() === 'live') {
        <div class="z-stack">
          <!-- Adressleiste & Viewport-Steuerung -->
          <z-panel title="Adressleiste &amp; Viewport-Steuerung" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (status()?.currentUrl; as curUrl) {
                <span class="caption z-mono z-muted br-truncate" [title]="curUrl">{{ curUrl }}</span>
              }
            </div>

            <div class="z-stack">
              <div class="br-url-bar">
                <z-field label="Ziel-URL">
                  <input
                    zInput
                    type="url"
                    placeholder="http://127.0.0.1:4200"
                    [ngModel]="targetUrl()"
                    (ngModelChange)="onTargetUrlChange($event)"
                    (keydown.enter)="navigate()"
                  />
                </z-field>

                <z-field label="Viewport">
                  <z-select>
                    <select
                      aria-label="Viewport-Größe wählen"
                      [ngModel]="viewportPreset()"
                      (ngModelChange)="onViewportPresetChange($event)"
                    >
                      @for (vp of viewportPresets; track vp.id) {
                        <option [value]="vp.id">{{ vp.label }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <button
                  zBtn="primary"
                  type="button"
                  [disabled]="!status()?.available || !targetUrl().trim()"
                  [loading]="navigating()"
                  (click)="navigate()"
                >
                  <z-icon name="open_in_browser" size="sm" />
                  Öffnen
                </button>
              </div>

              <div class="br-chip-row" role="group" aria-label="Schnellzugriff lokale URLs">
                <span class="caption z-muted">Schnell-URLs:</span>
                @for (quickUrl of quickUrls; track quickUrl) {
                  <button
                    type="button"
                    class="br-chip mono-sm"
                    [class.br-chip--active]="targetUrl().trim() === quickUrl"
                    (click)="selectQuickUrl(quickUrl)"
                  >
                    {{ quickUrl }}
                  </button>
                }
              </div>
            </div>
          </z-panel>

          <!-- Interaktive Steuerung (Klick / Eingabe / JS-Eval) -->
          <z-panel title="Interaktive Steuerung (Klick, Eingabe &amp; JS-Eval)" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <span class="caption z-muted">
                Tipp: Klicke rechts auf ein DOM-Element, um dessen Selektor direkt zu übernehmen.
              </span>
            </div>

            <div class="z-stack">
              <div class="br-action-grid">
                <!-- Click -->
                <div class="br-action-box">
                  <z-field label="CSS-Selektor oder Text">
                    <input
                      zInput
                      type="text"
                      placeholder='z. B. button[type="submit"] oder Anmelden'
                      [ngModel]="actionSelector()"
                      (ngModelChange)="actionSelector.set($event)"
                      (keydown.enter)="clickElement()"
                    />
                  </z-field>
                  <div class="z-cluster">
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [disabled]="!status()?.running || !actionSelector().trim()"
                      [loading]="clicking()"
                      (click)="clickElement()"
                    >
                      <z-icon name="touch_app" size="sm" />
                      Klicken
                    </button>
                  </div>
                </div>

                <!-- Type -->
                <div class="br-action-box">
                  <z-field label="Text in gewählten Selektor tippen">
                    <input
                      zInput
                      type="text"
                      placeholder="Text eingeben…"
                      [ngModel]="typeText()"
                      (ngModelChange)="typeText.set($event)"
                      (keydown.enter)="typeIntoElement()"
                    />
                  </z-field>
                  <div class="z-cluster">
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [disabled]="!status()?.running || !actionSelector().trim()"
                      [loading]="typing()"
                      (click)="typeIntoElement()"
                    >
                      <z-icon name="keyboard" size="sm" />
                      Tippen
                    </button>
                    <z-checkbox
                      [checked]="clearBeforeType()"
                      (checkedChange)="clearBeforeType.set($event)"
                    >
                      Feld leeren
                    </z-checkbox>
                  </div>
                </div>

                <!-- JS Eval -->
                <div class="br-action-box">
                  <z-field label="JavaScript-Ausdruck (Eval)">
                    <input
                      zInput
                      type="text"
                      placeholder="z. B. document.title"
                      [ngModel]="evalExpression()"
                      (ngModelChange)="evalExpression.set($event)"
                      (keydown.enter)="runEval()"
                    />
                  </z-field>
                  <div class="z-cluster">
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [disabled]="!status()?.running || !evalExpression().trim()"
                      [loading]="evaluating()"
                      (click)="runEval()"
                    >
                      <z-icon name="terminal" size="sm" />
                      Eval
                    </button>
                    @if (evalResultText()) {
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="evalResultText.set('')"
                      >
                        Ausgabe leeren
                      </button>
                    }
                  </div>
                </div>
              </div>

              @if (evalResultText(); as evalOut) {
                <div class="br-eval-box">
                  <div class="br-dom-row__head">
                    <span class="title-sm">JS-Eval Ergebnis (JSON)</span>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="copyToClipboard(evalOut, 'Eval-Ergebnis')"
                    >
                      <z-icon name="content_copy" size="sm" />
                      Kopieren
                    </button>
                  </div>
                  <pre class="ops-code-box mono-sm">{{ evalOut }}</pre>
                </div>
              }
            </div>
          </z-panel>

          <!-- Split View: Live-Vorschau + Live DevTools Inspector -->
          <div class="br-split">
            <!-- Left: Live-Vorschau -->
            <z-panel title="Live-Vorschau" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-checkbox
                  [checked]="fullPageScreenshot()"
                  (checkedChange)="fullPageScreenshot.set($event)"
                >
                  Full-Page
                </z-checkbox>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [disabled]="!status()?.available"
                  [loading]="takingScreenshot()"
                  (click)="takeScreenshot()"
                >
                  <z-icon name="photo_camera" size="sm" />
                  Aufnehmen
                </button>
              </div>

              @if (screenshotUrl(); as shot) {
                <div class="br-shot-frame">
                  <img
                    [src]="shot"
                    alt="Live Browser Vorschau"
                    class="br-shot-img"
                  />
                  <div class="br-shot-meta caption">
                    <span class="br-truncate">
                      {{ dom()?.title || status()?.title || 'Geladene Seite' }}
                    </span>
                    <span class="z-mono">
                      {{ activeViewport().width }}×{{ activeViewport().height }}
                      @if (fullPageScreenshot()) {
                        · Full-Page
                      }
                    </span>
                  </div>
                </div>
              } @else {
                <z-empty-state title="Noch keine Live-Vorschau">
                  Öffne eine lokale oder entfernte URL oben in der Adressleiste, um die Seite live in Headless-Chromium zu rendern und mit DOM, Console &amp; Netzwerk zu inspizieren.
                  <button
                    zBtn="primary"
                    type="button"
                    zEmptyAction
                    [disabled]="!status()?.available || !targetUrl().trim()"
                    [loading]="navigating()"
                    (click)="navigate()"
                  >
                    Seite jetzt öffnen
                  </button>
                </z-empty-state>
              }
            </z-panel>

            <!-- Right: Live DevTools Inspector -->
            <z-panel title="Live DevTools Inspector" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [disabled]="!status()?.running"
                  [loading]="loadingInspector()"
                  (click)="refreshInspector()"
                >
                  <z-icon name="refresh" size="sm" />
                  Aktualisieren
                </button>
              </div>

              <div class="z-stack">
                <z-segment
                  ariaLabel="DevTools-Ansicht wählen"
                  [options]="devToolsTabOptions()"
                  [value]="devToolsTab()"
                  (valueChange)="onDevToolsTabChange($event)"
                />

                <!-- Sub-view 1: Interaktive Elemente (DOM) -->
                @if (devToolsTab() === 'dom') {
                  <div class="z-stack">
                    <div class="ops-inline-input">
                      <input
                        zInput
                        type="search"
                        aria-label="DOM-Elemente filtern"
                        placeholder="Elemente nach Tag, Text oder Selektor filtern…"
                        [ngModel]="domFilter()"
                        (ngModelChange)="domFilter.set($event)"
                      />
                      @if (domFilter()) {
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="domFilter.set('')"
                        >
                          Zurücksetzen
                        </button>
                      }
                    </div>

                    @if (filteredDomElements().length === 0) {
                      <z-empty-state title="Keine interaktiven Elemente">
                        @if (!status()?.running) {
                          Öffne zuerst eine Seite, um Buttons, Links, Formulare und Selektoren auszulesen.
                        } @else if (domFilter().trim()) {
                          Keine Elemente entsprechen dem Filter „{{ domFilter().trim() }}“.
                        } @else {
                          Auf der aktuellen Seite wurden keine interaktiven Elemente erkannt.
                        }
                      </z-empty-state>
                    } @else {
                      <div class="br-inspector-list">
                        @for (el of filteredDomElements(); track el.selector + '-' + $index) {
                          <button
                            type="button"
                            class="br-dom-row"
                            [class.br-dom-row--selected]="actionSelector() === el.selector"
                            (click)="pickDomSelector(el)"
                          >
                            <div class="br-dom-row__head">
                              <div class="z-cluster">
                                <z-badge status="info">{{ el.tag }}</z-badge>
                                @if (el.type) {
                                  <z-badge status="neutral">{{ el.type }}</z-badge>
                                } @else if (el.role) {
                                  <z-badge status="neutral">{{ el.role }}</z-badge>
                                }
                              </div>
                              <span class="caption z-muted">Klicken zum Übernehmen</span>
                            </div>

                            @if (domElementLabel(el); as lbl) {
                              <span class="body-sm">{{ lbl }}</span>
                            }

                            <code class="mono-sm br-dom-selector">{{ el.selector }}</code>
                          </button>
                        }
                      </div>
                    }

                    @if (dom(); as snap) {
                      <z-disclosure
                        title="Seiten-Textvorschau &amp; Überschriften"
                        [summary]="snap.headings.length + ' Überschriften · ' + snap.elementCount + ' Elemente'"
                      >
                        <div class="z-stack">
                          @if (snap.headings.length > 0) {
                            <div class="z-cluster">
                              @for (heading of snap.headings; track $index) {
                                <z-badge status="neutral">{{ heading }}</z-badge>
                              }
                            </div>
                          }
                          @if (snap.textPreview) {
                            <pre class="ops-code-box mono-sm">{{ snap.textPreview }}</pre>
                          }
                        </div>
                      </z-disclosure>
                    }
                  </div>
                }

                <!-- Sub-view 2: Console & JS-Fehler -->
                @if (devToolsTab() === 'console') {
                  @if (consoleLogs().length === 0) {
                    <z-empty-state title="Keine Console-Meldungen">
                      Bisher wurden keine Console-Logs oder JavaScript-Fehler in der laufenden Browser-Session aufgezeichnet.
                    </z-empty-state>
                  } @else {
                    <div class="br-inspector-list">
                      @for (entry of consoleLogs(); track entry.timestamp + '-' + $index) {
                        <div
                          class="br-log-row"
                          [class.br-log-row--danger]="isConsoleError(entry.level)"
                          [class.br-log-row--warning]="isConsoleWarning(entry.level)"
                        >
                          <div class="br-log-row__head">
                            <z-badge [status]="consoleLevelStatus(entry.level)">
                              {{ entry.level }}
                            </z-badge>
                            <span class="caption z-mono z-muted">
                              {{ formatTime(entry.timestamp) }}
                            </span>
                          </div>
                          <p class="br-log-text mono-sm">{{ entry.text }}</p>
                          @if (entry.url) {
                            <span class="caption z-mono z-muted br-truncate" [title]="entry.url">
                              {{ entry.url }}{{ entry.line ? ':' + entry.line : '' }}
                            </span>
                          }
                        </div>
                      }
                    </div>
                  }
                }

                <!-- Sub-view 3: Netzwerk-Fehler (4xx/5xx) -->
                @if (devToolsTab() === 'network') {
                  @if (networkErrors().length === 0) {
                    <z-empty-state title="Keine Netzwerk-Fehler (4xx/5xx)">
                      Alle bisher geladenen Requests waren fehlerfrei oder es wurde noch keine Seite geladen.
                    </z-empty-state>
                  } @else {
                    <div class="br-inspector-list">
                      @for (net of networkErrors(); track net.timestamp + '-' + net.url + '-' + $index) {
                        <div
                          class="br-log-row"
                          [class.br-log-row--danger]="!net.status || net.status >= 500"
                          [class.br-log-row--warning]="!!net.status && net.status >= 400 && net.status < 500"
                        >
                          <div class="br-log-row__head">
                            <div class="z-cluster">
                              <z-badge status="neutral">{{ net.method || 'GET' }}</z-badge>
                              <z-badge [status]="networkStatusBadge(net.status)">
                                {{ net.status ? 'HTTP ' + net.status : 'Fehlgeschlagen' }}
                              </z-badge>
                              @if (net.resourceType) {
                                <span class="caption z-muted">{{ net.resourceType }}</span>
                              }
                            </div>
                            <span class="caption z-mono z-muted">
                              {{ formatTime(net.timestamp) }}
                            </span>
                          </div>
                          <span class="mono-sm br-log-text">{{ net.url }}</span>
                          @if (net.errorText) {
                            <span class="caption z-muted">{{ net.errorText }}</span>
                          }
                          @if (networkResponseBody(net); as respBody) {
                            <z-disclosure
                              title="Response-Body (HTTP {{ net.status || 'Fehler' }})"
                              [summary]="formatBodySize(respBody)"
                            >
                              <div class="br-net-body-box">
                                <div class="br-log-row__head">
                                  <span class="caption z-muted">Erfasste Antwort (bis 4 KB)</span>
                                  <button
                                    zBtn="ghost"
                                    size="sm"
                                    type="button"
                                    (click)="copyToClipboard(formatResponseBodyPreview(respBody), 'Response-Body')"
                                  >
                                    <z-icon name="content_copy" size="sm" />
                                    Kopieren
                                  </button>
                                </div>
                                <pre class="ops-code-box mono-sm br-net-body-pre">{{ formatResponseBodyPreview(respBody) }}</pre>
                              </div>
                            </z-disclosure>
                          }
                        </div>
                      }
                    </div>
                  }
                }
              </div>
            </z-panel>
          </div>
        </div>
      }

      <!-- ================================================================= -->
      <!-- TAB 2: E2E BROWSER-TESTS                                           -->
      <!-- ================================================================= -->
      @if (activeTab() === 'tests') {
        <div class="z-stack">
          @if (!state.selectedWorkspace()) {
            <z-alert
              status="info"
              title="Projekt auswählen, um E2E-Tests auszuführen und zu speichern"
              icon="info"
            >
              Du kannst Test-Vorlagen bereits ansehen und bearbeiten. Um Testläufe auszuführen und im Projektverlauf zu sichern, wähle links ein Projekt aus.
              <a zBtn="secondary" size="sm" routerLink="/setup" zAlertAction>Projekt einrichten</a>
            </z-alert>
          }

          <!-- Gespeicherte E2E-Szenarien (persistent per Workspace) -->
          <z-panel
            [title]="'Gespeicherte E2E-Szenarien (' + savedScenarios().length + ')'"
            headingLevel="2"
          >
            <div class="z-cluster" zPanelActions>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                [disabled]="!state.selectedWorkspace()"
                [loading]="loadingSavedScenarios()"
                (click)="refreshSavedScenarios()"
              >
                <z-icon name="refresh" size="sm" />
                Aktualisieren
              </button>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [disabled]="!state.selectedWorkspace() || scenarioSteps().length === 0 || savingScenario()"
                [loading]="savingScenario()"
                (click)="saveEditorScenario()"
              >
                <z-icon name="bookmark_add" size="sm" />
                Szenario speichern
              </button>
            </div>

            @if (!state.selectedWorkspace()) {
              <p class="body-sm br-muted-p">
                Wähle links ein Projekt aus, um benutzerdefinierte E2E-Szenarien dauerhaft zu speichern und beim nächsten Besuch sofort wiederzuverwenden.
              </p>
            } @else if (savedScenarios().length === 0 && !loadingSavedScenarios()) {
              <z-empty-state title="Noch keine gespeicherten E2E-Szenarien">
                Bearbeite unten eigene E2E-Schritte und klicke auf „Szenario speichern“, um sie dauerhaft im Workspace zu sichern (überlebt Neuladen / F5).
                <button
                  zBtn="primary"
                  type="button"
                  zEmptyAction
                  [disabled]="scenarioSteps().length === 0 || savingScenario()"
                  [loading]="savingScenario()"
                  (click)="saveEditorScenario()"
                >
                  Aktuelles Szenario speichern
                </button>
              </z-empty-state>
            } @else {
              <div class="br-preset-grid">
                @for (sc of savedScenarios(); track sc.id) {
                  <article
                    class="br-preset-card"
                    [class.br-preset-card--active]="activeScenarioId() === sc.id"
                  >
                    <div class="br-preset-head">
                      <div class="z-cluster">
                        <h3 class="title-sm" style="margin: 0;">{{ sc.name }}</h3>
                        @if (activeScenarioId() === sc.id) {
                          <z-badge status="info" [dot]="true">Im Editor</z-badge>
                        }
                      </div>
                      <z-badge status="info">{{ sc.steps.length }} Schritte</z-badge>
                    </div>

                    <div class="z-stack">
                      @if (sc.description) {
                        <p class="body-sm br-muted-p">{{ sc.description }}</p>
                      }
                      <span class="caption z-mono z-muted br-truncate" [title]="sc.baseUrl">
                        {{ sc.baseUrl }}
                      </span>
                      <div class="z-cluster">
                        @if (sc.viewportWidth && sc.viewportHeight) {
                          <z-badge status="neutral">
                            {{ sc.viewportWidth }}×{{ sc.viewportHeight }}
                          </z-badge>
                        }
                        @for (step of sc.steps.slice(0, 4); track $index) {
                          <z-badge status="neutral">{{ step.action }}</z-badge>
                        }
                        @if (sc.steps.length > 4) {
                          <span class="caption z-muted">+{{ sc.steps.length - 4 }} weitere</span>
                        }
                      </div>
                    </div>

                    <div class="br-preset-actions">
                      <div class="z-cluster">
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          (click)="loadSavedScenarioIntoEditor(sc)"
                        >
                          <z-icon name="edit" size="sm" />
                          Laden
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          aria-label="Gespeichertes Szenario löschen"
                          [loading]="deletingScenarioId() === sc.id"
                          [disabled]="deletingScenarioId() === sc.id"
                          (click)="deleteSavedScenario(sc)"
                        >
                          <z-icon name="delete" size="sm" />
                          Löschen
                        </button>
                      </div>
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        [disabled]="!state.selectedWorkspace() || !status()?.available || runningTest()"
                        [loading]="runningPresetId() === sc.id"
                        (click)="runPresetDirectly(sc)"
                      >
                        <z-icon name="play_arrow" size="sm" />
                        Starten
                      </button>
                    </div>
                  </article>
                }
              </div>
            }
          </z-panel>

          <!-- 1-Klick Test-Vorlagen -->
          <z-panel title="1-Klick Test-Vorlagen" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <span class="caption z-mono z-muted">Basis-URL: {{ scenarioBaseUrl() || targetUrl() }}</span>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                [loading]="loadingPresets()"
                (click)="loadPresets(scenarioBaseUrl() || targetUrl())"
              >
                <z-icon name="refresh" size="sm" />
                Vorlagen aktualisieren
              </button>
            </div>

            @if (presets().length === 0 && !loadingPresets()) {
              <z-empty-state title="Keine Test-Vorlagen geladen">
                Klicke auf „Vorlagen aktualisieren“, um die integrierten E2E-Szenarien (Smoke-Test, Responsive Check, UI-Health-Check) abzurufen.
              </z-empty-state>
            } @else {
              <div class="br-preset-grid">
                @for (preset of presets(); track preset.id) {
                  <article class="br-preset-card">
                    <div class="br-preset-head">
                      <h3 class="title-sm" style="margin: 0;">{{ preset.name }}</h3>
                      <z-badge status="info">{{ preset.steps.length }} Schritte</z-badge>
                    </div>

                    <div class="z-stack">
                      @if (preset.description) {
                        <p class="body-sm br-muted-p">{{ preset.description }}</p>
                      }
                      <div class="z-cluster">
                        @if (preset.viewportWidth && preset.viewportHeight) {
                          <z-badge status="neutral">
                            {{ preset.viewportWidth }}×{{ preset.viewportHeight }}
                          </z-badge>
                        }
                        @for (step of preset.steps.slice(0, 4); track $index) {
                          <z-badge status="neutral">{{ step.action }}</z-badge>
                        }
                        @if (preset.steps.length > 4) {
                          <span class="caption z-muted">+{{ preset.steps.length - 4 }} weitere</span>
                        }
                      </div>
                    </div>

                    <div class="br-preset-actions">
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="loadPresetIntoEditor(preset)"
                      >
                        <z-icon name="playlist_add" size="sm" />
                        Szenario laden
                      </button>
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        [disabled]="!state.selectedWorkspace() || !status()?.available || runningTest()"
                        [loading]="runningPresetId() === preset.id"
                        (click)="runPresetDirectly(preset)"
                      >
                        <z-icon name="play_arrow" size="sm" />
                        Direkt starten
                      </button>
                    </div>
                  </article>
                }
              </div>
            }
          </z-panel>

          <!-- Szenario-Editor & Ausführen -->
          <z-panel title="Szenario-Editor &amp; Ausführen" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (activeScenarioId()) {
                <z-badge status="info" [dot]="true">Gespeichert</z-badge>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="startNewScenario()"
                >
                  <z-icon name="note_add" size="sm" />
                  Neu
                </button>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [loading]="deletingScenarioId() === activeScenarioId()"
                  [disabled]="deletingScenarioId() === activeScenarioId()"
                  (click)="deleteActiveScenario()"
                >
                  <z-icon name="delete" size="sm" />
                  Löschen
                </button>
              }
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [disabled]="!state.selectedWorkspace() || scenarioSteps().length === 0 || savingScenario()"
                [loading]="savingScenario()"
                (click)="saveEditorScenario()"
              >
                <z-icon name="save" size="sm" />
                Szenario speichern
              </button>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                (click)="addStep()"
              >
                <z-icon name="add" size="sm" />
                Schritt hinzufügen
              </button>
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [disabled]="!state.selectedWorkspace() || !status()?.available || scenarioSteps().length === 0"
                [loading]="runningTest() && !runningPresetId()"
                (click)="runEditorScenario()"
              >
                <z-icon name="science" size="sm" />
                E2E Browser-Test starten
              </button>
            </div>

            <div class="z-stack">
              <div class="ops-form-row">
                <z-field label="Szenario-Name">
                  <input
                    zInput
                    type="text"
                    placeholder="z. B. Smoke-Test &amp; Zero-Error Audit"
                    [ngModel]="scenarioName()"
                    (ngModelChange)="scenarioName.set($event)"
                  />
                </z-field>

                <z-field label="Base-URL">
                  <input
                    zInput
                    type="url"
                    placeholder="http://127.0.0.1:4200"
                    [ngModel]="scenarioBaseUrl()"
                    (ngModelChange)="scenarioBaseUrl.set($event)"
                  />
                </z-field>

                <z-field label="Viewport Breite (px)">
                  <input
                    zInput
                    type="number"
                    min="320"
                    max="3840"
                    [ngModel]="scenarioViewportWidth()"
                    (ngModelChange)="scenarioViewportWidth.set(toPositiveInt($event, 1440))"
                  />
                </z-field>

                <z-field label="Viewport Höhe (px)">
                  <input
                    zInput
                    type="number"
                    min="320"
                    max="2160"
                    [ngModel]="scenarioViewportHeight()"
                    (ngModelChange)="scenarioViewportHeight.set(toPositiveInt($event, 900))"
                  />
                </z-field>
              </div>

              <z-field label="Beschreibung (optional)">
                <input
                  zInput
                  size="sm"
                  type="text"
                  placeholder="Kurze Notiz zum Ablauf dieses E2E-Szenarios…"
                  [ngModel]="scenarioDescription()"
                  (ngModelChange)="scenarioDescription.set($event)"
                />
              </z-field>

              @if (scenarioSteps().length === 0) {
                <z-empty-state title="Noch keine Test-Schritte definiert">
                  Lade eine der 1-Klick-Vorlagen oben oder füge deinen ersten E2E-Schritt hinzu.
                  <button zBtn="primary" type="button" zEmptyAction (click)="addStep()">
                    Schritt hinzufügen
                  </button>
                </z-empty-state>
              } @else {
                <div class="br-step-list">
                  @for (step of scenarioSteps(); track $index; let i = $index) {
                    @let meta = stepMeta(step.action);
                    <div class="br-step-row">
                      <div class="br-step-row__head">
                        <div class="z-cluster">
                          <z-badge status="neutral">Schritt {{ i + 1 }}</z-badge>
                          <span class="caption z-mono z-muted">{{ step.action }}</span>
                        </div>
                        <div class="z-cluster">
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            [disabled]="i === 0"
                            aria-label="Schritt nach oben verschieben"
                            (click)="moveStep(i, -1)"
                          >
                            <z-icon name="arrow_upward" size="sm" />
                          </button>
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            [disabled]="i === scenarioSteps().length - 1"
                            aria-label="Schritt nach unten verschieben"
                            (click)="moveStep(i, 1)"
                          >
                            <z-icon name="arrow_downward" size="sm" />
                          </button>
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            aria-label="Schritt entfernen"
                            (click)="removeStep(i)"
                          >
                            <z-icon name="delete" size="sm" />
                          </button>
                        </div>
                      </div>

                      <div class="br-step-fields">
                        <z-field label="Aktion">
                          <z-select size="sm">
                            <select
                              [attr.aria-label]="'Aktion für Schritt ' + (i + 1)"
                              [ngModel]="step.action"
                              (ngModelChange)="updateStep(i, { action: $event })"
                            >
                              @for (opt of stepActionMeta; track opt.action) {
                                <option [value]="opt.action">{{ opt.label }}</option>
                              }
                            </select>
                          </z-select>
                        </z-field>

                        <z-field label="Ziel (target)">
                          <input
                            zInput
                            type="text"
                            [placeholder]="meta.targetPlaceholder"
                            [ngModel]="step.target ?? ''"
                            (ngModelChange)="updateStep(i, { target: $event })"
                          />
                        </z-field>

                        <z-field label="Wert (value)">
                          <input
                            zInput
                            type="text"
                            [placeholder]="meta.valuePlaceholder"
                            [ngModel]="step.value ?? ''"
                            (ngModelChange)="updateStep(i, { value: $event })"
                          />
                        </z-field>

                        <z-field label="Timeout (ms)">
                          <input
                            zInput
                            type="number"
                            min="0"
                            placeholder="5000"
                            [ngModel]="step.timeoutMs ?? ''"
                            (ngModelChange)="updateStepTimeout(i, $event)"
                          />
                        </z-field>
                      </div>
                    </div>
                  }
                </div>
              }
            </div>
          </z-panel>

          <!-- Test-Ergebnisse & Verlauf -->
          <z-panel
            [title]="'Test-Ergebnisse & Verlauf (' + testRuns().length + ')'"
            headingLevel="2"
          >
            <div class="z-cluster" zPanelActions>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                [disabled]="!state.selectedWorkspace()"
                [loading]="loadingTestRuns()"
                (click)="refreshTestRuns()"
              >
                <z-icon name="refresh" size="sm" />
                Verlauf laden
              </button>
            </div>

            @if (testRuns().length === 0) {
              <z-empty-state title="Noch keine Browser-Testläufe">
                Starte eine der 1-Klick-Vorlagen oder dein eigenes Szenario, um Schritt-für-Schritt-Ergebnisse, Screenshots sowie Console- &amp; Netzwerk-Audits hier zu verfolgen.
              </z-empty-state>
            } @else {
              <div class="br-run-list">
                @for (run of testRuns(); track run.id; let runIdx = $index) {
                  <article
                    class="br-run-card"
                    [class.br-run-card--passed]="run.passed"
                    [class.br-run-card--failed]="!run.passed"
                  >
                    <div class="br-run-head">
                      <div class="z-stack">
                        <div class="z-cluster">
                          <z-badge [status]="run.passed ? 'success' : 'danger'" [dot]="true">
                            {{ run.passed ? 'Bestanden' : 'Fehlgeschlagen' }}
                          </z-badge>
                          <span class="title-sm">{{ run.scenarioName }}</span>
                        </div>
                        <span class="caption z-mono z-muted">
                          {{ run.baseUrl }} · {{ formatTimestamp(run.createdAt) }}
                        </span>
                      </div>

                      <div class="z-cluster">
                        <z-badge [status]="run.failedSteps > 0 ? 'danger' : 'success'">
                          {{ run.passedSteps }} / {{ run.totalSteps }} Schritte
                        </z-badge>
                        <z-badge status="neutral">
                          {{ formatDurationSec(run.durationSec) }}
                        </z-badge>
                        <z-badge [status]="(run.consoleErrors?.length ?? 0) > 0 ? 'danger' : 'neutral'">
                          Console: {{ run.consoleErrors?.length ?? 0 }}
                        </z-badge>
                        <z-badge [status]="(run.networkErrors?.length ?? 0) > 0 ? 'danger' : 'neutral'">
                          Netzwerk: {{ run.networkErrors?.length ?? 0 }}
                        </z-badge>
                      </div>
                    </div>

                    @if (!run.passed) {
                      <div class="br-run-fix-bar">
                        <div class="z-stack">
                          <span class="title-sm">E2E-Test fehlgeschlagen — automatische Fehleranalyse verfügbar</span>
                          <span class="caption z-muted">
                            Übergebe fehlgeschlagene Schritte, Console- und Netzwerk-Fehler direkt an den autonomen qa-browser Test-Agent.
                          </span>
                        </div>
                        <div class="z-cluster">
                          <button
                            zBtn="primary"
                            size="sm"
                            type="button"
                            (click)="prepareQaAgentFromFailedRun(run)"
                          >
                            <z-icon name="auto_fix_high" size="sm" />
                            Fehler mit QA-Test-Agent analysieren &amp; fixen
                          </button>
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [disabled]="!state.selectedWorkspace() || launchingQa()"
                            [loading]="launchingFixRunId() === run.id"
                            (click)="launchQaAgentDirectlyForRun(run)"
                          >
                            <z-icon name="rocket_launch" size="sm" />
                            Sofort starten
                          </button>
                        </div>
                      </div>
                    }

                    @if (run.finalScreenshot; as finalShot) {
                      <div class="br-thumb-wrap">
                        <img
                          [src]="finalShot"
                          [alt]="'Abschluss-Screenshot: ' + run.scenarioName"
                          class="br-thumb-img"
                          [class.br-thumb-img--expanded]="isRunScreenshotExpanded(run.id)"
                          (click)="toggleRunScreenshot(run.id)"
                        />
                        <div class="z-stack">
                          <span class="caption z-muted">Abschluss-Screenshot</span>
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            (click)="toggleRunScreenshot(run.id)"
                          >
                            <z-icon name="visibility" size="sm" />
                            {{ isRunScreenshotExpanded(run.id) ? 'Verkleinern' : 'Vergrößern' }}
                          </button>
                        </div>
                      </div>
                    }

                    <z-disclosure
                      title="Schritt-für-Schritt-Protokoll"
                      [summary]="run.passedSteps + ' von ' + run.totalSteps + ' bestanden'"
                      [open]="runIdx === 0"
                    >
                      <z-table-container ariaLabel="E2E-Testschritte">
                        <table zTable>
                          <thead>
                            <tr>
                              <th>Schritt</th>
                              <th>Aktion</th>
                              <th>Ziel / Wert</th>
                              <th>Status</th>
                              <th>Ergebnis</th>
                              <th>Dauer</th>
                            </tr>
                          </thead>
                          <tbody>
                            @for (st of run.steps; track st.index) {
                              <tr>
                                <td class="z-mono">{{ st.index + 1 }}</td>
                                <td class="z-mono">{{ st.action }}</td>
                                <td class="mono-sm z-muted">
                                  {{ formatStepTargetValue(st.target, st.value) }}
                                </td>
                                <td>
                                  <z-badge [status]="st.passed ? 'success' : 'danger'">
                                    {{ st.passed ? 'OK' : 'Fehler' }}
                                  </z-badge>
                                </td>
                                <td class="body-sm">{{ st.message }}</td>
                                <td class="z-mono">{{ st.durationMs }}&nbsp;ms</td>
                              </tr>
                            }
                          </tbody>
                        </table>
                      </z-table-container>
                    </z-disclosure>

                    @if ((run.consoleErrors?.length ?? 0) > 0 || (run.networkErrors?.length ?? 0) > 0) {
                      <z-disclosure
                        title="Aufgezeichnete Console- &amp; Netzwerk-Fehler"
                        [summary]="(run.consoleErrors?.length ?? 0) + ' Console · ' + (run.networkErrors?.length ?? 0) + ' Netzwerk'"
                      >
                        <div class="z-stack">
                          @for (ce of run.consoleErrors ?? []; track $index) {
                            <div class="br-log-row br-log-row--danger">
                              <div class="br-log-row__head">
                                <z-badge status="danger">Console: {{ ce.level }}</z-badge>
                                <span class="caption z-mono z-muted">{{ formatTime(ce.timestamp) }}</span>
                              </div>
                              <p class="br-log-text mono-sm">{{ ce.text }}</p>
                            </div>
                          }
                          @for (ne of run.networkErrors ?? []; track $index) {
                            <div class="br-log-row br-log-row--danger">
                              <div class="br-log-row__head">
                                <div class="z-cluster">
                                  <z-badge status="neutral">{{ ne.method || 'GET' }}</z-badge>
                                  <z-badge status="danger">
                                    {{ ne.status ? 'HTTP ' + ne.status : 'Netzwerkfehler' }}
                                  </z-badge>
                                </div>
                                <span class="caption z-mono z-muted">{{ formatTime(ne.timestamp) }}</span>
                              </div>
                              <p class="br-log-text mono-sm">{{ ne.url }}</p>
                              @if (ne.errorText) {
                                <span class="caption z-muted">{{ ne.errorText }}</span>
                              }
                              @if (networkResponseBody(ne); as respBody) {
                                <z-disclosure
                                  title="Response-Body (HTTP {{ ne.status || 'Fehler' }})"
                                  [summary]="formatBodySize(respBody)"
                                >
                                  <div class="br-net-body-box">
                                    <div class="br-log-row__head">
                                      <span class="caption z-muted">Erfasste Antwort</span>
                                      <button
                                        zBtn="ghost"
                                        size="sm"
                                        type="button"
                                        (click)="copyToClipboard(formatResponseBodyPreview(respBody), 'Response-Body')"
                                      >
                                        <z-icon name="content_copy" size="sm" />
                                        Kopieren
                                      </button>
                                    </div>
                                    <pre class="ops-code-box mono-sm br-net-body-pre">{{ formatResponseBodyPreview(respBody) }}</pre>
                                  </div>
                                </z-disclosure>
                              }
                            </div>
                          }
                        </div>
                      </z-disclosure>
                    }
                  </article>
                }
              </div>
            }
          </z-panel>
        </div>
      }

      <!-- ================================================================= -->
      <!-- TAB 3: A11Y & PERF AUDIT                                           -->
      <!-- ================================================================= -->
      @if (activeTab() === 'audit') {
        <div class="z-stack">
          <z-panel title="A11y, Performance &amp; DOM-Hygiene Audit" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (auditReport(); as rep) {
                <z-badge [status]="auditGradeBadgeStatus(rep.grade)" [dot]="true">
                  Note {{ rep.grade }} · {{ rep.overallScore }}/100
                </z-badge>
                <span class="caption z-mono z-muted">{{ rep.durationMs }}&nbsp;ms</span>
              }
            </div>

            <div class="z-stack">
              <div class="br-audit-bar">
                <z-field
                  label="Ziel-URL für Audit (leer = aktuell geöffnete Browser-Seite)"
                  hint="Prüft Barrierefreiheit (Alt-Texte, Labels, Landmarks, Überschriften), Ladezeiten (TTFB, DOMContentLoaded, Load) und DOM-Hygiene direkt über Headless-Chromium."
                >
                  <input
                    zInput
                    type="url"
                    placeholder="http://127.0.0.1:4200 (oder leer für aktive Seite)"
                    [ngModel]="auditUrl()"
                    (ngModelChange)="auditUrl.set($event)"
                    (keydown.enter)="runPageAudit()"
                  />
                </z-field>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    type="button"
                    [disabled]="!status()?.available || runningAudit()"
                    [loading]="runningAudit()"
                    (click)="runPageAudit()"
                  >
                    <z-icon name="speed" size="sm" />
                    A11y &amp; Perf Audit starten
                  </button>
                  @if (status()?.running && status()?.currentUrl) {
                    <button
                      zBtn="secondary"
                      type="button"
                      [disabled]="runningAudit()"
                      (click)="runPageAudit(true)"
                    >
                      Aktive Seite prüfen
                    </button>
                  }
                </div>
              </div>

              <div class="br-chip-row" role="group" aria-label="Schnellauswahl Audit-URLs">
                <span class="caption z-muted">Schnell-URLs:</span>
                @for (qUrl of quickUrls; track qUrl) {
                  <button
                    type="button"
                    class="br-chip caption z-mono"
                    [class.br-chip--active]="auditUrl().trim() === qUrl"
                    (click)="selectQuickUrl(qUrl)"
                  >
                    {{ qUrl }}
                  </button>
                }
              </div>

              @if (auditError(); as aErr) {
                <z-alert status="danger" title="Audit konnte nicht abgeschlossen werden" icon="error">
                  {{ aErr }}
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    zAlertAction
                    [loading]="runningAudit()"
                    (click)="runPageAudit()"
                  >
                    Erneut prüfen
                  </button>
                </z-alert>
              }
            </div>
          </z-panel>

          @if (auditReport(); as rep) {
            <!-- Score Overview & Grade -->
            <z-panel title="Audit-Ergebnis &amp; Scores" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="rep.hasViewport ? 'success' : 'warning'">
                  {{ rep.hasViewport ? 'Viewport OK' : 'Viewport fehlt' }}
                </z-badge>
                <z-badge [status]="rep.lang ? 'success' : 'warning'">
                  {{ rep.lang ? 'lang="' + rep.lang + '"' : 'lang fehlt' }}
                </z-badge>
                <span class="caption z-mono z-muted">{{ formatTimestamp(rep.auditedAt) }}</span>
              </div>

              <div class="z-stack">
                <div class="br-audit-hero">
                  <div class="z-cluster">
                    <div
                      class="br-audit-grade heading-1"
                      [class.br-audit-grade--success]="auditGradeTone(rep.grade) === 'success'"
                      [class.br-audit-grade--info]="auditGradeTone(rep.grade) === 'info'"
                      [class.br-audit-grade--warning]="auditGradeTone(rep.grade) === 'warning'"
                      [class.br-audit-grade--danger]="auditGradeTone(rep.grade) === 'danger'"
                      [attr.aria-label]="'Gesamtnote ' + rep.grade"
                    >
                      {{ rep.grade }}
                    </div>
                    <div class="z-stack">
                      <span class="title-sm">{{ rep.title || 'Unbenannte Seite' }}</span>
                      <span class="mono-sm z-muted br-truncate" [title]="rep.url">{{ rep.url }}</span>
                      @if (rep.summary) {
                        <p class="body-sm br-muted-p">{{ rep.summary }}</p>
                      }
                    </div>
                  </div>

                  <div class="z-cluster">
                    <z-badge [status]="auditFindingCounts().critical > 0 ? 'danger' : 'success'">
                      {{ auditFindingCounts().critical }} Kritisch
                    </z-badge>
                    <z-badge [status]="auditFindingCounts().warning > 0 ? 'warning' : 'neutral'">
                      {{ auditFindingCounts().warning }} Warnungen
                    </z-badge>
                    <z-badge status="info">
                      {{ auditFindingCounts().info }} Hinweise
                    </z-badge>
                  </div>
                </div>

                <z-metrics>
                  <z-metric
                    label="Gesamt-Score"
                    [value]="'' + rep.overallScore"
                    unit="/100"
                    [percent]="clampPercent(rep.overallScore)"
                    [sub]="'Note ' + rep.grade + ' · ' + rep.findings.length + ' Befunde'"
                  />
                  <z-metric
                    label="Barrierefreiheit (A11y)"
                    [value]="'' + rep.a11yScore"
                    unit="/100"
                    [percent]="clampPercent(rep.a11yScore)"
                    [sub]="rep.metrics.missingAltImages + ' ohne Alt · ' + rep.metrics.unlabeledControls + ' ohne Label'"
                  />
                  <z-metric
                    label="Performance"
                    [value]="'' + rep.perfScore"
                    unit="/100"
                    [percent]="clampPercent(rep.perfScore)"
                    [sub]="'TTFB ' + rep.metrics.ttfbMs + ' ms · Load ' + rep.metrics.loadTimeMs + ' ms'"
                  />
                  <z-metric
                    label="DOM-Hygiene"
                    [value]="'' + rep.hygieneScore"
                    unit="/100"
                    [percent]="clampPercent(rep.hygieneScore)"
                    [sub]="rep.metrics.domNodeCount + ' Knoten · ' + rep.metrics.duplicateIdCount + ' doppelte IDs'"
                  />
                </z-metrics>

                <!-- 1-Click KI-Fix Bar -->
                <div class="br-audit-fix-bar">
                  <div class="br-finding-head">
                    <div class="z-cluster">
                      <z-icon name="auto_fix_high" size="sm" />
                      <span class="title-sm">1-Klick KI-Behebung für Audit-Befunde</span>
                    </div>
                    @if (state.selectedWorkspace(); as ws) {
                      <z-badge status="neutral">Workspace: {{ ws.name }}</z-badge>
                    } @else {
                      <z-badge status="warning">Kein Workspace gewählt</z-badge>
                    }
                  </div>

                  <p class="body-sm br-muted-p">
                    Übergibt den vollständigen A11y-, Performance- &amp; Hygiene-Bericht inklusive aller exakten CSS-Selektoren an einen KI-Agenten in Mission Control.
                  </p>

                  <div class="br-audit-fix-row">
                    <z-field label="Optionaler Fokus-Hinweis für die KI">
                      <input
                        zInput
                        type="text"
                        placeholder="z. B. Erst alle kritischen A11y-Labels und fehlenden Alt-Attribute beheben"
                        [ngModel]="auditFixFocus()"
                        (ngModelChange)="auditFixFocus.set($event)"
                      />
                    </z-field>

                    <div class="z-cluster">
                      <button
                        zBtn="primary"
                        type="button"
                        [disabled]="!state.selectedWorkspace() || fixingAuditWithAI()"
                        [loading]="fixingAuditWithAI()"
                        (click)="fixAuditWithAI()"
                      >
                        <z-icon name="auto_fix_high" size="sm" />
                        Audit-Probleme mit KI beheben
                      </button>
                      <a zBtn="secondary" routerLink="/mission-control">
                        <z-icon name="smart_toy" size="sm" />
                        Mission Control
                      </a>
                    </div>
                  </div>
                </div>
              </div>
            </z-panel>

            <!-- Performance & DOM KPIs -->
            <z-panel title="Performance- &amp; DOM-Kennzahlen" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">{{ rep.metrics.resourceCount }} Ressourcen</z-badge>
                <z-badge status="neutral">{{ rep.metrics.imageCount }} Bilder</z-badge>
                <z-badge status="neutral">{{ rep.metrics.headingCount }} Überschriften ({{ rep.metrics.h1Count }}× H1)</z-badge>
              </div>

              <div class="br-audit-kpi-grid">
                <div
                  class="br-audit-kpi"
                  [class.br-audit-kpi--warn]="rep.metrics.ttfbMs >= 400 && rep.metrics.ttfbMs < 800"
                  [class.br-audit-kpi--danger]="rep.metrics.ttfbMs >= 800"
                >
                  <span class="caption z-muted">TTFB</span>
                  <span class="br-audit-kpi__value mono-lg">{{ rep.metrics.ttfbMs }}&nbsp;ms</span>
                  <span class="caption z-subtle">Time to First Byte</span>
                </div>

                <div
                  class="br-audit-kpi"
                  [class.br-audit-kpi--warn]="rep.metrics.domContentLoadedMs >= 1200 && rep.metrics.domContentLoadedMs < 2500"
                  [class.br-audit-kpi--danger]="rep.metrics.domContentLoadedMs >= 2500"
                >
                  <span class="caption z-muted">DOMContentLoaded</span>
                  <span class="br-audit-kpi__value mono-lg">{{ rep.metrics.domContentLoadedMs }}&nbsp;ms</span>
                  <span class="caption z-subtle">HTML &amp; DOM bereit</span>
                </div>

                <div
                  class="br-audit-kpi"
                  [class.br-audit-kpi--warn]="rep.metrics.loadTimeMs >= 2000 && rep.metrics.loadTimeMs < 4000"
                  [class.br-audit-kpi--danger]="rep.metrics.loadTimeMs >= 4000"
                >
                  <span class="caption z-muted">Load-Zeit</span>
                  <span class="br-audit-kpi__value mono-lg">{{ rep.metrics.loadTimeMs }}&nbsp;ms</span>
                  <span class="caption z-subtle">Vollständiger Seitenaufbau</span>
                </div>

                <div
                  class="br-audit-kpi"
                  [class.br-audit-kpi--warn]="rep.metrics.domNodeCount >= 1200 && rep.metrics.domNodeCount < 2500"
                  [class.br-audit-kpi--danger]="rep.metrics.domNodeCount >= 2500"
                >
                  <span class="caption z-muted">DOM-Knoten</span>
                  <span class="br-audit-kpi__value mono-lg">{{ rep.metrics.domNodeCount }}</span>
                  <span class="caption z-subtle">Zielwert &lt; 1.500</span>
                </div>

                <div
                  class="br-audit-kpi"
                  [class.br-audit-kpi--danger]="rep.metrics.missingAltImages > 0"
                >
                  <span class="caption z-muted">Bilder ohne Alt-Text</span>
                  <span class="br-audit-kpi__value mono-lg">{{ rep.metrics.missingAltImages }}</span>
                  <span class="caption z-subtle">von {{ rep.metrics.imageCount }} Bildern</span>
                </div>

                <div
                  class="br-audit-kpi"
                  [class.br-audit-kpi--danger]="rep.metrics.unlabeledControls > 0"
                >
                  <span class="caption z-muted">Unbeschriftete Controls</span>
                  <span class="br-audit-kpi__value mono-lg">{{ rep.metrics.unlabeledControls }}</span>
                  <span class="caption z-subtle">Inputs / Buttons ohne Label</span>
                </div>

                <div
                  class="br-audit-kpi"
                  [class.br-audit-kpi--warn]="rep.metrics.duplicateIdCount > 0"
                >
                  <span class="caption z-muted">Doppelte IDs</span>
                  <span class="br-audit-kpi__value mono-lg">{{ rep.metrics.duplicateIdCount }}</span>
                  <span class="caption z-subtle">HTML id-Kollisionen</span>
                </div>

                <div
                  class="br-audit-kpi"
                  [class.br-audit-kpi--danger]="rep.metrics.consoleErrors > 0 || rep.metrics.networkErrors > 0"
                >
                  <span class="caption z-muted">Console / Netzwerk</span>
                  <span class="br-audit-kpi__value mono-lg">
                    {{ rep.metrics.consoleErrors }} / {{ rep.metrics.networkErrors }}
                  </span>
                  <span class="caption z-subtle">Laufzeit- &amp; HTTP-Fehler</span>
                </div>
              </div>
            </z-panel>

            <!-- Findings List -->
            <z-panel title="Gefundene Probleme &amp; Empfehlungen" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <div class="br-chip-row" role="group" aria-label="Befunde nach Schweregrad filtern">
                  <button
                    type="button"
                    class="br-chip caption"
                    [class.br-chip--active]="auditSeverityFilter() === 'all'"
                    (click)="auditSeverityFilter.set('all')"
                  >
                    Alle ({{ rep.findings.length }})
                  </button>
                  <button
                    type="button"
                    class="br-chip caption"
                    [class.br-chip--active]="auditSeverityFilter() === 'critical'"
                    (click)="auditSeverityFilter.set('critical')"
                  >
                    Kritisch ({{ auditFindingCounts().critical }})
                  </button>
                  <button
                    type="button"
                    class="br-chip caption"
                    [class.br-chip--active]="auditSeverityFilter() === 'warning'"
                    (click)="auditSeverityFilter.set('warning')"
                  >
                    Warnung ({{ auditFindingCounts().warning }})
                  </button>
                  <button
                    type="button"
                    class="br-chip caption"
                    [class.br-chip--active]="auditSeverityFilter() === 'info'"
                    (click)="auditSeverityFilter.set('info')"
                  >
                    Info ({{ auditFindingCounts().info }})
                  </button>
                </div>
              </div>

              @if (filteredAuditFindings().length === 0) {
                <z-empty-state
                  [title]="rep.findings.length === 0 ? 'Keine Probleme gefunden' : 'Keine Befunde in diesem Filter'"
                >
                  @if (rep.findings.length === 0) {
                    Die geprüfte Seite hat alle Barrierefreiheits-, Performance- und DOM-Hygiene-Checks sauber bestanden.
                  } @else {
                    Für den gewählten Schweregrad liegen keine Befunde vor.
                  }
                </z-empty-state>
              } @else {
                <div class="br-finding-list">
                  @for (f of filteredAuditFindings(); track f.id + ':' + $index) {
                    <article
                      class="br-finding-card"
                      [class.br-finding-card--critical]="f.severity === 'critical'"
                      [class.br-finding-card--warning]="f.severity === 'warning'"
                    >
                      <div class="br-finding-head">
                        <div class="z-cluster">
                          <z-badge [status]="auditSeverityBadgeStatus(f.severity)" [dot]="true">
                            {{ auditSeverityLabel(f.severity) }}
                          </z-badge>
                          <z-badge status="neutral">
                            {{ auditCategoryLabel(f.category) }}
                          </z-badge>
                          @if (f.count && f.count > 1) {
                            <z-badge status="info">{{ f.count }}× betroffen</z-badge>
                          }
                        </div>
                        <span class="caption z-mono z-subtle">{{ f.id }}</span>
                      </div>

                      <div class="z-stack">
                        <span class="title-sm">{{ f.title }}</span>
                        <p class="body-sm br-muted-p">{{ f.detail }}</p>
                      </div>

                      @if (f.selector) {
                        <div class="br-finding-selector">
                          <code class="mono-sm br-dom-selector">{{ f.selector }}</code>
                          <div class="z-cluster">
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="copyToClipboard(f.selector, 'CSS-Selektor')"
                            >
                              <z-icon name="content_copy" size="sm" />
                              Kopieren
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="adoptFindingSelector(f.selector)"
                            >
                              <z-icon name="open_in_browser" size="sm" />
                              Im Live-Browser nutzen
                            </button>
                          </div>
                        </div>
                      }
                    </article>
                  }
                </div>
              }
            </z-panel>
          } @else {
            <z-empty-state title="Noch kein A11y &amp; Perf Audit ausgeführt">
              Starte ein Audit für eine lokale Dev-URL oder die aktive Browser-Seite, um Lighthouse-ähnliche Scores (Note A–F), Ladezeiten, DOM-Metriken und konkrete CSS-Selektor-Befunde zu erhalten.
              <button
                zBtn="primary"
                type="button"
                zEmptyAction
                [disabled]="!status()?.available || runningAudit()"
                [loading]="runningAudit()"
                (click)="runPageAudit()"
              >
                <z-icon name="speed" size="sm" />
                A11y &amp; Perf Audit starten
              </button>
            </z-empty-state>
          }
        </div>
      }

      <!-- ================================================================= -->
      <!-- TAB 4: AUTONOMER BROWSER-TEST-AGENT (qa-browser)                   -->
      <!-- ================================================================= -->
      @if (activeTab() === 'qa-agent') {
        <div class="z-stack">
          <!-- Overview Panel explaining MCP Browser Tools -->
          <z-panel title="Wie der autonome qa-browser Test-Agent arbeitet" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <z-badge status="info">{{ mcpBrowserTools.length }} native MCP-Browser-Tools</z-badge>
              <z-badge status="success">Closed-Loop: Testen → Fixen → Verifizieren</z-badge>
            </div>

            <div class="z-stack">
              <p class="body-sm br-muted-p">
                Der spezialisierte <code class="mono-sm">qa-browser</code>-Agent steuert den integrierten
                Headless-Chromium direkt über die nativen Zenit-MCP-Browser-Tools. Er öffnet deine Web-App,
                navigiert durch Flows, erkennt JavaScript-Console-Fehler, 4xx/5xx-API-Probleme und UI-Regressionen,
                korrigiert die Ursache im Repository und verifiziert den Fix anschließend live im Browser.
              </p>

              <div class="br-mcp-grid">
                @for (tool of mcpBrowserTools; track tool.name) {
                  <div class="br-mcp-card">
                    <code class="mono-sm">{{ tool.name }}</code>
                    <span class="caption z-muted">{{ tool.summary }}</span>
                  </div>
                }
              </div>
            </div>
          </z-panel>

          <!-- Launch Form -->
          @if (!state.selectedWorkspace()) {
            <z-empty-state title="Kein Projekt ausgewählt">
              Wähle links ein Projekt aus, um den autonomen Browser-Test-Agent auf dein Repository und deine laufende Web-App loszulassen.
              <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
            </z-empty-state>
          } @else {
            @let ws = state.selectedWorkspace()!;
            <z-panel title="Autonomen Browser-Test-Agent starten" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">Workspace: {{ ws.name }}</z-badge>
                @if (effectiveQaProvider(); as effProv) {
                  <z-badge status="info">
                    {{ effProv }}{{ qaModel() ? ' · ' + qaModel() : '' }}
                  </z-badge>
                }
              </div>

              <div class="z-stack">
                <div class="ops-form-row">
                  <z-field label="Ziel-URL der Web-App">
                    <input
                      zInput
                      type="url"
                      placeholder="http://127.0.0.1:4200"
                      [ngModel]="qaUrl()"
                      (ngModelChange)="qaUrl.set($event)"
                    />
                  </z-field>

                  @if (workspaceLayers().length > 0) {
                    <z-field label="Ziel-Layer (optional)">
                      <z-select>
                        <select
                          aria-label="Ziel-Layer für den QA-Test-Agent auswählen"
                          [ngModel]="qaLayerId()"
                          (ngModelChange)="qaLayerId.set($event)"
                        >
                          <option value="">Gesamter Workspace ({{ ws.name }})</option>
                          @for (layer of workspaceLayers(); track layer.id) {
                            <option [value]="layer.id">
                              {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                            </option>
                          }
                        </select>
                      </z-select>
                    </z-field>
                  }
                </div>

                <!-- Quick Focus Chips -->
                <div class="z-stack">
                  <div class="br-chip-row" role="group" aria-label="Schnellauswahl Test-Fokus">
                    <span class="caption z-muted">Schnell-Fokus:</span>
                    @for (chip of qaFocusChips; track chip) {
                      <button
                        type="button"
                        class="br-chip caption"
                        [class.br-chip--active]="qaFocus().trim() === chip"
                        (click)="applyFocusChip(chip)"
                      >
                        {{ chip }}
                      </button>
                    }
                  </div>

                  <z-field
                    label="Test-Fokus &amp; Auftrag an den QA-Agent"
                    hint="Beschreibe konkrete User-Flows, Seiten oder bekannte Fehler. Bei Fehlern aus E2E-Tests wird dieser Bereich automatisch vorausgefüllt."
                  >
                    <textarea
                      zInput
                      rows="4"
                      placeholder="z. B. Prüfe alle Hauptseiten, Formulare und API-Aufrufe auf Console- oder Netzwerk-Fehler, behebe gefundene Bugs im Code und verifiziere den Fix im Browser."
                      [ngModel]="qaFocus()"
                      (ngModelChange)="qaFocus.set($event)"
                    ></textarea>
                  </z-field>
                </div>

                <!-- Provider / Model / Effort Override -->
                <div class="ops-form-row">
                  <z-field label="KI-Provider">
                    <z-select>
                      <select
                        aria-label="KI-Provider für den QA-Agent auswählen"
                        [ngModel]="qaProvider()"
                        (ngModelChange)="onQaProviderChange($event)"
                      >
                        <option value="">
                          Workspace-Standard ({{ ws.defaultProvider || state.activeProvider() }})
                        </option>
                        @for (prov of state.providers(); track prov.id) {
                          <option [value]="prov.id">
                            {{ prov.name }}{{ prov.found ? '' : ' (nicht erkannt)' }}
                          </option>
                        }
                      </select>
                    </z-select>
                  </z-field>

                  <z-field label="Modell (optional)">
                    @if (qaAvailableModels().length > 0) {
                      <z-select>
                        <select
                          aria-label="Modell für den QA-Agent auswählen"
                          [ngModel]="qaModel()"
                          (ngModelChange)="qaModel.set($event)"
                        >
                          <option value="">Provider-Standard</option>
                          @for (model of qaAvailableModels(); track model.id) {
                            <option [value]="model.id">
                              {{ model.label }}{{ model.tier ? ' · ' + model.tier : '' }}
                            </option>
                          }
                          @if (qaModel() && !qaModelInList()) {
                            <option [value]="qaModel()">{{ qaModel() }}</option>
                          }
                        </select>
                      </z-select>
                    } @else {
                      <input
                        zInput
                        type="text"
                        placeholder="z. B. gemini-4-neon"
                        [ngModel]="qaModel()"
                        (ngModelChange)="qaModel.set($event)"
                      />
                    }
                  </z-field>

                  <z-field label="Reasoning-Aufwand (Effort)">
                    <z-select>
                      <select
                        aria-label="Effort-Stufe auswählen"
                        [ngModel]="qaEffort()"
                        (ngModelChange)="qaEffort.set($event)"
                      >
                        @for (eff of effortOptions; track eff.value) {
                          <option [value]="eff.value">{{ eff.label }}</option>
                        }
                      </select>
                    </z-select>
                  </z-field>
                </div>

                <div class="br-qa-footer">
                  <z-checkbox
                    [checked]="qaRunSmokeFirst()"
                    (checkedChange)="qaRunSmokeFirst.set($event)"
                  >
                    Vorab automatisch Smoke-Test im Browser ausführen (Ergebnis geht direkt an den Agent)
                  </z-checkbox>

                  <button
                    zBtn="primary"
                    type="button"
                    [disabled]="!qaUrl().trim() || launchingQa()"
                    [loading]="launchingQa()"
                    (click)="launchQaAgent()"
                  >
                    <z-icon name="smart_toy" size="sm" />
                    Autonomen Browser-Test-Agent starten
                  </button>
                </div>
              </div>
            </z-panel>
          }
        </div>
      }
    </div>
  `,
})
export class BrowserComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);

  readonly mainTabOptions = MAIN_TAB_OPTIONS;
  readonly quickUrls = QUICK_URLS;
  readonly viewportPresets = VIEWPORT_PRESETS;
  readonly stepActionMeta = STEP_ACTION_META;
  readonly qaFocusChips = QA_FOCUS_CHIPS;
  readonly mcpBrowserTools = MCP_BROWSER_TOOLS;
  readonly effortOptions = EFFORT_OPTIONS;

  // Navigation & tab state
  readonly activeTab = signal<BrowserHubTab>('live');
  readonly devToolsTab = signal<DevToolsSubTab>('dom');

  // Browser status & live devtools state
  readonly status = signal<BrowserStatusInfo | null>(null);
  readonly statusError = signal<string>('');
  readonly loadingStatus = signal<boolean>(false);
  readonly closingSession = signal<boolean>(false);

  readonly targetUrl = signal<string>('http://127.0.0.1:4200');
  readonly viewportPreset = signal<ViewportPresetId>('desktop');
  readonly navigating = signal<boolean>(false);
  readonly takingScreenshot = signal<boolean>(false);
  readonly fullPageScreenshot = signal<boolean>(false);
  readonly loadingInspector = signal<boolean>(false);

  readonly lastNav = signal<BrowserNavigateResult | null>(null);
  readonly screenshotUrl = signal<string>('');
  readonly dom = signal<BrowserDOMSnapshot | null>(null);
  readonly domFilter = signal<string>('');
  readonly consoleLogs = signal<BrowserConsoleEntry[]>([]);
  readonly networkErrors = signal<DeepBrowserNetworkError[]>([]);

  // Interactive controls
  readonly actionSelector = signal<string>('');
  readonly typeText = signal<string>('');
  readonly clearBeforeType = signal<boolean>(true);
  readonly evalExpression = signal<string>('document.title');
  readonly evalResultText = signal<string>('');
  readonly clicking = signal<boolean>(false);
  readonly typing = signal<boolean>(false);
  readonly evaluating = signal<boolean>(false);

  // E2E Test Studio state
  readonly presets = signal<BrowserTestScenario[]>([]);
  readonly loadingPresets = signal<boolean>(false);
  readonly savedScenarios = signal<BrowserTestScenario[]>([]);
  readonly loadingSavedScenarios = signal<boolean>(false);
  readonly savingScenario = signal<boolean>(false);
  readonly deletingScenarioId = signal<string>('');
  readonly activeScenarioId = signal<string>('');
  readonly testRuns = signal<DeepBrowserTestRunResult[]>([]);
  readonly loadingTestRuns = signal<boolean>(false);
  readonly runningTest = signal<boolean>(false);
  readonly runningPresetId = signal<string>('');
  readonly expandedScreenshots = signal<Record<string, boolean>>({});

  readonly scenarioName = signal<string>('Smoke-Test & Zero-Error Audit');
  readonly scenarioDescription = signal<string>('');
  readonly scenarioBaseUrl = signal<string>('http://127.0.0.1:4200');
  readonly scenarioViewportWidth = signal<number>(1440);
  readonly scenarioViewportHeight = signal<number>(900);
  readonly scenarioSteps = signal<BrowserTestStep[]>([
    { action: 'navigate', target: '/' },
    { action: 'wait', value: '800' },
    { action: 'assert_no_console_errors' },
    { action: 'assert_no_network_errors' },
    { action: 'screenshot' },
  ]);

  // A11y & Perf Audit state
  readonly auditUrl = signal<string>('http://127.0.0.1:4200');
  readonly auditReport = signal<BrowserPageAuditReport | null>(null);
  readonly runningAudit = signal<boolean>(false);
  readonly auditError = signal<string>('');
  readonly auditSeverityFilter = signal<AuditSeverityFilter>('all');
  readonly auditFixFocus = signal<string>('');
  readonly fixingAuditWithAI = signal<boolean>(false);

  // Autonomous QA Browser Test-Agent state
  readonly qaUrl = signal<string>('http://127.0.0.1:4200');
  readonly qaLayerId = signal<string>('');
  readonly qaFocus = signal<string>('');
  readonly qaProvider = signal<string>('');
  readonly qaModel = signal<string>('');
  readonly qaEffort = signal<string>('');
  readonly qaRunSmokeFirst = signal<boolean>(true);
  readonly launchingQa = signal<boolean>(false);
  readonly launchingFixRunId = signal<string>('');

  private qaDefaultsApplied = false;
  private runsLoadSeq = 0;
  private scenariosLoadSeq = 0;

  readonly activeViewport = computed<ViewportPreset>(() => {
    const id = this.viewportPreset();
    return VIEWPORT_PRESETS.find((v) => v.id === id) ?? VIEWPORT_PRESETS[0];
  });

  readonly consoleErrorCount = computed<number>(() => {
    const logs = this.consoleLogs();
    if (logs.length > 0) {
      return logs.filter((entry) => this.isConsoleError(entry.level)).length;
    }
    return this.status()?.consoleErrors ?? 0;
  });

  readonly networkErrorCount = computed<number>(() => {
    const net = this.networkErrors();
    if (net.length > 0) return net.length;
    return this.status()?.networkErrors ?? 0;
  });

  readonly devToolsTabOptions = computed<readonly ZSegmentOption[]>(() => [
    {
      value: 'dom',
      label: `Interaktive Elemente (${this.dom()?.elements?.length ?? 0})`,
    },
    {
      value: 'console',
      label: `Console & JS-Fehler (${this.consoleLogs().length})`,
    },
    {
      value: 'network',
      label: `Netzwerk-Fehler (${this.networkErrors().length})`,
    },
  ]);

  readonly filteredDomElements = computed<BrowserInteractiveElement[]>(() => {
    const items = this.dom()?.elements ?? [];
    const q = this.domFilter().trim().toLowerCase();
    if (!q) return items;
    return items.filter((el) => {
      const hay = [
        el.tag,
        el.role,
        el.type,
        el.text,
        el.placeholder,
        el.ariaLabel,
        el.name,
        el.href,
        el.selector,
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  });

  readonly auditFindingCounts = computed<{ critical: number; warning: number; info: number }>(() => {
    const findings = this.auditReport()?.findings ?? [];
    let critical = 0;
    let warning = 0;
    let info = 0;
    for (const f of findings) {
      const sev = (f.severity || '').toLowerCase();
      if (sev === 'critical') critical++;
      else if (sev === 'warning') warning++;
      else info++;
    }
    return { critical, warning, info };
  });

  readonly filteredAuditFindings = computed<BrowserAuditFinding[]>(() => {
    const findings = this.auditReport()?.findings ?? [];
    const filter = this.auditSeverityFilter();
    const filtered =
      filter === 'all'
        ? findings
        : findings.filter((f) => (f.severity || '').toLowerCase() === filter);
    const rank = (sev: string): number => {
      const s = (sev || '').toLowerCase();
      if (s === 'critical') return 0;
      if (s === 'warning') return 1;
      return 2;
    };
    return [...filtered].sort((a, b) => rank(a.severity) - rank(b.severity));
  });

  readonly workspaceLayers = computed(() => this.state.selectedWorkspace()?.layers ?? []);

  readonly effectiveQaProvider = computed<string>(() => {
    const explicit = this.qaProvider().trim();
    if (explicit) return explicit;
    return (
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider() ||
      ''
    );
  });

  readonly qaAvailableModels = computed<ModelOption[]>(() => {
    const provId = this.effectiveQaProvider();
    if (!provId) return [];
    const provider = this.state.providers().find((p) => p.id === provId);
    if (provider?.models && provider.models.length > 0) {
      return provider.models;
    }
    if (provId === 'antigravity') {
      return [...ANTIGRAVITY_FALLBACK_MODELS];
    }
    return [];
  });

  readonly qaModelInList = computed<boolean>(() => {
    const current = this.qaModel().trim();
    return !current || this.qaAvailableModels().some((m) => m.id === current);
  });

  private readonly durationFmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 1,
    maximumFractionDigits: 2,
  });

  private lastWorkspaceId: string | null = null;

  constructor() {
    // Initial status & presets load
    void this.refreshStatus();
    void this.loadPresets(this.targetUrl());

    // React to workspace selection changes
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.qaLayerId.set('');
        this.activeScenarioId.set('');
        if (!wsId) {
          this.testRuns.set([]);
          this.savedScenarios.set([]);
          return;
        }
        void this.loadTestRuns(wsId);
        void this.loadSavedScenarios(wsId);
      });
    });

    // Apply clean default QA provider/model (Antigravity gemini-4-neon / high if available)
    effect(() => {
      const providers = this.state.providers();
      if (this.qaDefaultsApplied || providers.length === 0) return;
      untracked(() => {
        const antigravity = providers.find((p) => p.id === 'antigravity' && p.found);
        if (antigravity) {
          this.qaProvider.set('antigravity');
          const hasNeon =
            !antigravity.models?.length ||
            antigravity.models.some((m) => m.id === 'gemini-4-neon');
          this.qaModel.set(hasNeon ? 'gemini-4-neon' : antigravity.models![0].id);
          this.qaEffort.set('high');
        }
        this.qaDefaultsApplied = true;
      });
    });
  }

  // --- Header & Status Actions ---

  async refreshStatus(): Promise<void> {
    this.loadingStatus.set(true);
    this.statusError.set('');
    try {
      const st = await this.api.getBrowserStatus();
      this.status.set(st);
      if (st.lastScreenshot && !this.screenshotUrl()) {
        this.screenshotUrl.set(st.lastScreenshot);
      }
      if (st.currentUrl && !this.lastNav()) {
        this.targetUrl.set(st.currentUrl);
        this.auditUrl.set(st.currentUrl);
      }
      if (st.running) {
        await this.refreshInspector();
      }
    } catch (err: unknown) {
      this.statusError.set(
        extractError(err, 'Browser-Status konnte nicht abgerufen werden.'),
      );
    } finally {
      this.loadingStatus.set(false);
    }
  }

  async takeScreenshot(): Promise<void> {
    if (this.takingScreenshot()) return;
    this.takingScreenshot.set(true);
    try {
      const res = await this.api.browserScreenshot(this.fullPageScreenshot());
      if (res.dataUrl) {
        this.screenshotUrl.set(res.dataUrl);
      }
      this.toast.success(
        this.fullPageScreenshot()
          ? 'Full-Page Screenshot aktualisiert.'
          : 'Screenshot aktualisiert.',
      );
      void this.refreshStatusQuiet();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Screenshot konnte nicht aufgenommen werden.'),
      );
    } finally {
      this.takingScreenshot.set(false);
    }
  }

  async closeSession(): Promise<void> {
    if (this.closingSession()) return;
    this.closingSession.set(true);
    try {
      await this.api.browserClose();
      this.screenshotUrl.set('');
      this.dom.set(null);
      this.consoleLogs.set([]);
      this.networkErrors.set([]);
      this.lastNav.set(null);
      this.evalResultText.set('');
      this.toast.success('Browser-Session beendet.');
      await this.refreshStatus();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Browser-Session konnte nicht beendet werden.'),
      );
    } finally {
      this.closingSession.set(false);
    }
  }

  private async refreshStatusQuiet(): Promise<void> {
    try {
      const st = await this.api.getBrowserStatus();
      this.status.set(st);
    } catch {
      // ignore transient status poll error
    }
  }

  // --- Tabs ---

  onMainTabChange(value: string): void {
    if (value === 'live' || value === 'tests' || value === 'audit' || value === 'qa-agent') {
      this.activeTab.set(value);
      if (value === 'tests' && this.presets().length === 0) {
        void this.loadPresets(this.scenarioBaseUrl() || this.targetUrl());
      }
    }
  }

  onDevToolsTabChange(value: string): void {
    if (value === 'dom' || value === 'console' || value === 'network') {
      this.devToolsTab.set(value);
    }
  }

  // --- Tab 1: Live Browser & DevTools ---

  onTargetUrlChange(url: string): void {
    this.targetUrl.set(url);
  }

  selectQuickUrl(url: string): void {
    this.targetUrl.set(url);
    this.scenarioBaseUrl.set(url);
    this.auditUrl.set(url);
    this.qaUrl.set(url);
  }

  onViewportPresetChange(value: string): void {
    if (value === 'desktop' || value === 'tablet' || value === 'mobile') {
      this.viewportPreset.set(value);
    }
  }

  async navigate(): Promise<void> {
    const url = this.targetUrl().trim();
    if (!url || this.navigating()) return;

    const vp = this.activeViewport();
    this.navigating.set(true);
    try {
      const res = await this.api.browserNavigate({
        url,
        viewportWidth: vp.width,
        viewportHeight: vp.height,
      });
      this.lastNav.set(res);
      if (res.screenshot) {
        this.screenshotUrl.set(res.screenshot);
      }
      this.scenarioBaseUrl.set(url);
      this.auditUrl.set(url);
      this.qaUrl.set(url);

      await Promise.all([this.refreshInspector(), this.refreshStatusQuiet()]);
      if (!res.screenshot) {
        await this.captureScreenshotSilently();
      }
      this.toast.success(`Seite geladen: ${res.title || res.url}`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `URL „${url}“ konnte nicht geöffnet werden.`),
      );
    } finally {
      this.navigating.set(false);
    }
  }

  async refreshInspector(): Promise<void> {
    this.loadingInspector.set(true);
    try {
      const [domSnap, logs] = await Promise.all([
        this.api.browserDOM(4000).catch(() => null),
        this.api.browserLogs().catch(() => null),
      ]);
      if (domSnap) {
        this.dom.set(domSnap);
      }
      if (logs) {
        this.consoleLogs.set(logs.console ?? []);
        this.networkErrors.set(logs.networkErrors ?? []);
      }
    } finally {
      this.loadingInspector.set(false);
    }
  }

  private async captureScreenshotSilently(): Promise<void> {
    try {
      const shot = await this.api.browserScreenshot(this.fullPageScreenshot());
      if (shot.dataUrl) {
        this.screenshotUrl.set(shot.dataUrl);
      }
    } catch {
      // ignore if browser closed
    }
  }

  pickDomSelector(el: BrowserInteractiveElement): void {
    this.actionSelector.set(el.selector);
    this.toast.info(`Selektor übernommen: ${el.selector}`);
  }

  domElementLabel(el: BrowserInteractiveElement): string {
    return (
      el.text?.trim() ||
      el.ariaLabel?.trim() ||
      el.placeholder?.trim() ||
      el.name?.trim() ||
      el.href?.trim() ||
      ''
    );
  }

  async clickElement(): Promise<void> {
    const selector = this.actionSelector().trim();
    if (!selector || this.clicking()) return;

    this.clicking.set(true);
    try {
      const res = await this.api.browserClick(selector);
      if (res.screenshot) {
        this.screenshotUrl.set(res.screenshot);
      } else {
        await this.captureScreenshotSilently();
      }
      await Promise.all([this.refreshInspector(), this.refreshStatusQuiet()]);
      this.toast.success(`Geklickt: ${res.clicked || selector}`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Klick auf „${selector}“ fehlgeschlagen.`),
      );
    } finally {
      this.clicking.set(false);
    }
  }

  async typeIntoElement(): Promise<void> {
    const selector = this.actionSelector().trim();
    if (!selector || this.typing()) return;

    this.typing.set(true);
    try {
      const res = await this.api.browserType(
        selector,
        this.typeText(),
        this.clearBeforeType(),
      );
      if (res.screenshot) {
        this.screenshotUrl.set(res.screenshot);
      } else {
        await this.captureScreenshotSilently();
      }
      await Promise.all([this.refreshInspector(), this.refreshStatusQuiet()]);
      this.toast.success(`Text in „${selector}“ eingegeben.`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Eingabe in „${selector}“ fehlgeschlagen.`),
      );
    } finally {
      this.typing.set(false);
    }
  }

  async runEval(): Promise<void> {
    const expr = this.evalExpression().trim();
    if (!expr || this.evaluating()) return;

    this.evaluating.set(true);
    try {
      const res = await this.api.browserEval(expr);
      this.evalResultText.set(this.formatJson(res.result));
      await Promise.all([this.refreshInspector(), this.refreshStatusQuiet()]);
      this.toast.success('JavaScript-Ausdruck ausgeführt.');
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'JavaScript-Ausführung fehlgeschlagen.'),
      );
    } finally {
      this.evaluating.set(false);
    }
  }

  // --- Tab 2: E2E Browser-Tests ---

  async loadPresets(baseUrl: string): Promise<void> {
    const url = baseUrl.trim() || 'http://127.0.0.1:4200';
    this.loadingPresets.set(true);
    try {
      const res = await this.api.getBrowserPresets(url);
      this.presets.set(res.scenarios ?? []);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Test-Vorlagen konnten nicht geladen werden.'),
      );
    } finally {
      this.loadingPresets.set(false);
    }
  }

  async refreshTestRuns(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    await this.loadTestRuns(ws.id);
  }

  private async loadTestRuns(workspaceId: string): Promise<void> {
    const seq = ++this.runsLoadSeq;
    this.loadingTestRuns.set(true);
    try {
      const res = await this.api.listBrowserTests(workspaceId, 20);
      if (seq !== this.runsLoadSeq) return;
      this.testRuns.set(res.runs ?? []);
    } catch {
      if (seq === this.runsLoadSeq) {
        this.testRuns.set([]);
      }
    } finally {
      if (seq === this.runsLoadSeq) {
        this.loadingTestRuns.set(false);
      }
    }
  }

  async refreshSavedScenarios(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    await this.loadSavedScenarios(ws.id);
  }

  private async loadSavedScenarios(workspaceId: string): Promise<void> {
    const seq = ++this.scenariosLoadSeq;
    this.loadingSavedScenarios.set(true);
    try {
      const res = await this.deepApi.listScenarios(workspaceId);
      if (seq !== this.scenariosLoadSeq) return;
      const list = res.scenarios ?? [];
      this.savedScenarios.set(list);
      const activeId = this.activeScenarioId();
      if (activeId && !list.some((s) => s.id === activeId)) {
        this.activeScenarioId.set('');
      }
    } catch {
      if (seq === this.scenariosLoadSeq) {
        this.savedScenarios.set([]);
      }
    } finally {
      if (seq === this.scenariosLoadSeq) {
        this.loadingSavedScenarios.set(false);
      }
    }
  }

  loadSavedScenarioIntoEditor(sc: BrowserTestScenario): void {
    this.activeScenarioId.set(sc.id);
    this.scenarioName.set(sc.name);
    this.scenarioDescription.set(sc.description ?? '');
    this.scenarioBaseUrl.set(sc.baseUrl || this.targetUrl());
    this.scenarioViewportWidth.set(sc.viewportWidth || 1440);
    this.scenarioViewportHeight.set(sc.viewportHeight || 900);
    this.scenarioSteps.set((sc.steps ?? []).map((s) => ({ ...s })));
    this.toast.info(`Gespeichertes Szenario „${sc.name}“ geladen.`);
  }

  startNewScenario(): void {
    this.activeScenarioId.set('');
    this.scenarioName.set('Neues E2E-Szenario');
    this.scenarioDescription.set('');
  }

  async saveEditorScenario(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.savingScenario()) return;

    const steps = this.scenarioSteps();
    if (steps.length === 0) {
      this.toast.warning('Bitte mindestens einen Test-Schritt hinzufügen.');
      return;
    }

    const baseUrl = this.scenarioBaseUrl().trim() || this.targetUrl().trim();
    if (!baseUrl) {
      this.toast.warning('Bitte eine gültige Base-URL angeben.');
      return;
    }

    const name = this.scenarioName().trim() || 'Benutzerdefinierter E2E-Test';
    this.savingScenario.set(true);
    try {
      const res = await this.deepApi.saveScenario(ws.id, {
        id: this.activeScenarioId() || undefined,
        name,
        description: this.scenarioDescription().trim() || undefined,
        baseUrl,
        viewportWidth: this.scenarioViewportWidth(),
        viewportHeight: this.scenarioViewportHeight(),
        steps: steps.map((s) => ({
          action: s.action,
          ...(s.target?.trim() ? { target: s.target.trim() } : {}),
          ...(s.value?.trim() ? { value: s.value.trim() } : {}),
          ...(s.timeoutMs && s.timeoutMs > 0 ? { timeoutMs: s.timeoutMs } : {}),
        })),
      });
      const saved = res.scenario;
      this.toast.success(`Szenario „${saved.name}“ dauerhaft gespeichert.`);
      // Workspace switched during save: don't bind A's scenario id to B's editor/list.
      if (this.state.selectedWorkspaceIdResolved() !== ws.id) return;
      this.activeScenarioId.set(saved.id);
      this.scenarioName.set(saved.name);
      this.savedScenarios.update((list) => {
        const exists = list.some((s) => s.id === saved.id);
        return exists
          ? list.map((s) => (s.id === saved.id ? saved : s))
          : [saved, ...list];
      });
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'E2E-Szenario konnte nicht gespeichert werden.'));
    } finally {
      this.savingScenario.set(false);
    }
  }

  async deleteSavedScenario(sc: BrowserTestScenario): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.deletingScenarioId()) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Szenario „${sc.name}“ löschen?`,
        body: 'Das gespeicherte E2E-Szenario wird dauerhaft aus dem Workspace entfernt.',
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingScenarioId.set(sc.id);
    try {
      await this.deepApi.deleteScenario(ws.id, sc.id);
      this.savedScenarios.update((list) => list.filter((s) => s.id !== sc.id));
      if (this.activeScenarioId() === sc.id) {
        this.activeScenarioId.set('');
      }
      this.toast.success(`Szenario „${sc.name}“ gelöscht.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Szenario „${sc.name}“ konnte nicht gelöscht werden.`));
    } finally {
      this.deletingScenarioId.set('');
    }
  }

  async deleteActiveScenario(): Promise<void> {
    const id = this.activeScenarioId();
    if (!id) return;
    const found = this.savedScenarios().find((s) => s.id === id);
    if (found) {
      await this.deleteSavedScenario(found);
    }
  }

  loadPresetIntoEditor(preset: BrowserTestScenario): void {
    this.activeScenarioId.set('');
    this.scenarioName.set(preset.name);
    this.scenarioDescription.set(preset.description ?? '');
    this.scenarioBaseUrl.set(preset.baseUrl || this.targetUrl());
    this.scenarioViewportWidth.set(preset.viewportWidth || 1440);
    this.scenarioViewportHeight.set(preset.viewportHeight || 900);
    this.scenarioSteps.set(preset.steps.map((s) => ({ ...s })));
    this.toast.info(`Szenario „${preset.name}“ in den Editor geladen.`);
  }

  async runPresetDirectly(preset: BrowserTestScenario): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.runningTest()) return;

    const scenario: BrowserTestScenario = {
      ...preset,
      baseUrl: preset.baseUrl?.trim() || this.scenarioBaseUrl().trim() || this.targetUrl().trim(),
      steps: preset.steps.map((s) => ({ ...s })),
    };

    this.runningPresetId.set(preset.id);
    await this.executeTestScenario(ws.id, scenario);
    this.runningPresetId.set('');
  }

  async runEditorScenario(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.runningTest()) return;

    const baseUrl = this.scenarioBaseUrl().trim() || this.targetUrl().trim();
    if (!baseUrl) {
      this.toast.warning('Bitte eine gültige Base-URL angeben.');
      return;
    }

    const steps = this.scenarioSteps();
    if (steps.length === 0) {
      this.toast.warning('Bitte mindestens einen Test-Schritt hinzufügen.');
      return;
    }

    const scenario: BrowserTestScenario = {
      id: this.activeScenarioId() || `custom-${Date.now()}`,
      name: this.scenarioName().trim() || 'Benutzerdefinierter E2E-Test',
      description: this.scenarioDescription().trim() || undefined,
      baseUrl,
      viewportWidth: this.scenarioViewportWidth(),
      viewportHeight: this.scenarioViewportHeight(),
      steps: steps.map((s) => ({
        action: s.action,
        ...(s.target?.trim() ? { target: s.target.trim() } : {}),
        ...(s.value?.trim() ? { value: s.value.trim() } : {}),
        ...(s.timeoutMs && s.timeoutMs > 0 ? { timeoutMs: s.timeoutMs } : {}),
      })),
    };

    await this.executeTestScenario(ws.id, scenario);
  }

  private async executeTestScenario(
    workspaceId: string,
    scenario: BrowserTestScenario,
  ): Promise<void> {
    this.runningTest.set(true);
    try {
      const res = await this.api.runBrowserTest(workspaceId, scenario);
      const run: DeepBrowserTestRunResult = res.run;
      if (this.state.selectedWorkspaceIdResolved() === workspaceId) this.testRuns.update((list) => [run, ...list.filter((r) => r.id !== run.id)]);
      if (run.finalScreenshot) {
        this.screenshotUrl.set(run.finalScreenshot);
      }
      void this.refreshStatusQuiet();
      if (run.passed) {
        this.toast.success(
          `E2E-Test „${run.scenarioName}“ bestanden (${run.passedSteps}/${run.totalSteps} Schritte).`,
        );
      } else {
        this.toast.error(
          `E2E-Test „${run.scenarioName}“ fehlgeschlagen (${run.failedSteps} Fehler).`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'E2E-Testlauf konnte nicht ausgeführt werden.'),
      );
    } finally {
      this.runningTest.set(false);
    }
  }

  addStep(): void {
    this.scenarioSteps.update((list) => [
      ...list,
      { action: 'assert_selector', target: 'main' },
    ]);
  }

  removeStep(index: number): void {
    this.scenarioSteps.update((list) => list.filter((_, i) => i !== index));
  }

  moveStep(index: number, delta: -1 | 1): void {
    this.scenarioSteps.update((list) => {
      const targetIndex = index + delta;
      if (targetIndex < 0 || targetIndex >= list.length) return list;
      const copy = [...list];
      const [moved] = copy.splice(index, 1);
      copy.splice(targetIndex, 0, moved);
      return copy;
    });
  }

  updateStep(index: number, patch: Partial<BrowserTestStep>): void {
    this.scenarioSteps.update((list) =>
      list.map((step, i) => (i === index ? { ...step, ...patch } : step)),
    );
  }

  updateStepTimeout(index: number, raw: string | number): void {
    const parsed = Number(raw);
    const timeoutMs = Number.isFinite(parsed) && parsed > 0 ? Math.floor(parsed) : undefined;
    this.updateStep(index, { timeoutMs });
  }

  stepMeta(action: BrowserStepAction): StepActionMeta {
    return (
      STEP_ACTION_META.find((m) => m.action === action) ?? STEP_ACTION_META[0]
    );
  }

  toggleRunScreenshot(runId: string): void {
    this.expandedScreenshots.update((map) => ({
      ...map,
      [runId]: !map[runId],
    }));
  }

  isRunScreenshotExpanded(runId: string): boolean {
    return !!this.expandedScreenshots()[runId];
  }

  // --- Tab 3: Autonomous Browser QA Test-Agent ---

  prepareQaAgentFromFailedRun(run: DeepBrowserTestRunResult): void {
    this.qaUrl.set(run.baseUrl || this.targetUrl());
    this.qaFocus.set(this.buildFailureFocusPrompt(run));
    this.qaRunSmokeFirst.set(false);
    this.activeTab.set('qa-agent');
    this.toast.info('Fehlerkontext in den QA-Test-Agent übernommen.');
  }

  async launchQaAgentDirectlyForRun(run: DeepBrowserTestRunResult): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.launchingQa()) return;

    this.launchingFixRunId.set(run.id);
    this.qaUrl.set(run.baseUrl || this.targetUrl());
    this.qaFocus.set(this.buildFailureFocusPrompt(run));
    this.qaRunSmokeFirst.set(false);
    try {
      await this.launchQaAgent();
    } finally {
      this.launchingFixRunId.set('');
    }
  }

  private buildFailureFocusPrompt(run: DeepBrowserTestRunResult): string {
    const lines: string[] = [
      `Analysiere und behebe die Fehler aus dem fehlgeschlagenen E2E-Test „${run.scenarioName}“ auf ${run.baseUrl}:`,
    ];
    const failedSteps = (run.steps ?? []).filter((s) => !s.passed);
    if (failedSteps.length > 0) {
      lines.push('Fehlgeschlagene Schritte:');
      for (const st of failedSteps.slice(0, 6)) {
        const detail = this.formatStepTargetValue(st.target, st.value);
        lines.push(`- Schritt ${st.index + 1} (${st.action}${detail !== '—' ? ' ' + detail : ''}): ${st.message}`);
      }
    }
    if (run.consoleErrors && run.consoleErrors.length > 0) {
      lines.push(`Console-Fehler (${run.consoleErrors.length}):`);
      for (const ce of run.consoleErrors.slice(0, 5)) {
        lines.push(`- [${ce.level}] ${ce.text}`);
      }
    }
    if (run.networkErrors && run.networkErrors.length > 0) {
      lines.push(`Netzwerk-Fehler (${run.networkErrors.length}):`);
      for (const ne of run.networkErrors.slice(0, 5)) {
        const bodySnippet = this.networkResponseBody(ne);
        const bodySuffix = bodySnippet
          ? ` — Body: ${bodySnippet.slice(0, 180).replace(/\s+/g, ' ')}`
          : '';
        lines.push(`- ${ne.method || 'GET'} ${ne.status || 'ERR'} ${ne.url}${ne.errorText ? ' (' + ne.errorText + ')' : ''}${bodySuffix}`);
      }
    }
    lines.push('Behebe die Ursache im Code und verifiziere den Fix anschließend erneut live im Browser.');
    return lines.join('\n');
  }

  applyFocusChip(chip: string): void {
    this.qaFocus.set(chip);
  }

  onQaProviderChange(provider: string): void {
    this.qaProvider.set(provider);
    if (provider === 'antigravity') {
      const models = this.qaAvailableModels();
      const hasNeon = models.some((m) => m.id === 'gemini-4-neon');
      this.qaModel.set(hasNeon ? 'gemini-4-neon' : models[0]?.id ?? '');
      if (!this.qaEffort()) {
        this.qaEffort.set('high');
      }
      return;
    }
    const models = this.qaAvailableModels();
    if (this.qaModel() && models.length > 0 && !models.some((m) => m.id === this.qaModel())) {
      this.qaModel.set('');
    }
  }

  async launchQaAgent(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.launchingQa()) return;

    const url = this.qaUrl().trim() || this.targetUrl().trim();
    if (!url) {
      this.toast.warning('Bitte gib die Ziel-URL für den QA-Test-Agent ein.');
      return;
    }

    this.launchingQa.set(true);
    try {
      const res = await this.api.launchBrowserTestAgent(ws.id, {
        url,
        focus: this.qaFocus().trim() || undefined,
        layerId: this.qaLayerId().trim() || undefined,
        provider: this.qaProvider().trim() || undefined,
        model: this.qaModel().trim() || undefined,
        effort: this.qaEffort().trim() || undefined,
        runSmokeFirst: this.qaRunSmokeFirst(),
      });

      if (res.smokeRun && this.state.selectedWorkspaceIdResolved() === ws.id) {
        this.testRuns.update((list) => [
          res.smokeRun!,
          ...list.filter((r) => r.id !== res.smokeRun!.id),
        ]);
      }

      this.toast.success(
        'Autonomer qa-browser Test-Agent gestartet — Live-Verlauf öffnet in Mission Control.',
      );
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'QA-Test-Agent konnte nicht gestartet werden.'),
      );
    } finally {
      this.launchingQa.set(false);
    }
  }

  // --- Tab 3: A11y & Perf Audit ---

  async runPageAudit(useActivePage = false): Promise<void> {
    if (this.runningAudit()) return;

    const target = useActivePage
      ? ''
      : this.auditUrl().trim() || this.targetUrl().trim();

    this.runningAudit.set(true);
    this.auditError.set('');
    try {
      const report = await this.api.runBrowserAudit(target);
      this.auditReport.set(report);
      this.auditSeverityFilter.set('all');
      if (report.url) {
        this.auditUrl.set(report.url);
      }
      await Promise.all([this.refreshStatusQuiet(), this.refreshInspector()]);
      this.toast.success(
        `A11y & Perf Audit abgeschlossen: Note ${report.grade} (${report.overallScore}/100, ${report.findings.length} Befunde).`,
      );
    } catch (err: unknown) {
      const msg = extractError(
        err,
        'A11y & Perf Audit konnte nicht ausgeführt werden.',
      );
      this.auditError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningAudit.set(false);
    }
  }

  async fixAuditWithAI(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const report = this.auditReport();
    if (!ws || !report || this.fixingAuditWithAI()) return;

    this.fixingAuditWithAI.set(true);
    try {
      await this.api.fixBrowserAuditWithAI(ws.id, {
        report,
        focus: this.auditFixFocus().trim() || undefined,
      });
      this.toast.success(
        `KI-Fix für A11y & Perf Audit (${report.findings.length} Befunde) gestartet — weiter zur Mission Control.`,
      );
      void this.state.refreshWorkspaces();
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(
        extractError(
          err,
          'KI-Behebung für den Audit-Bericht konnte nicht gestartet werden.',
        ),
      );
    } finally {
      this.fixingAuditWithAI.set(false);
    }
  }

  adoptFindingSelector(selector: string): void {
    this.actionSelector.set(selector);
    this.activeTab.set('live');
    this.toast.info(`Selektor in den Live-Browser übernommen: ${selector}`);
  }

  auditGradeTone(grade: string): 'success' | 'info' | 'warning' | 'danger' {
    const g = (grade || '').trim().toUpperCase();
    if (g === 'A') return 'success';
    if (g === 'B') return 'info';
    if (g === 'C') return 'warning';
    return 'danger';
  }

  auditGradeBadgeStatus(grade: string): ZBadgeStatus {
    return this.auditGradeTone(grade);
  }

  auditSeverityBadgeStatus(severity: string): ZBadgeStatus {
    const s = (severity || '').toLowerCase();
    if (s === 'critical') return 'danger';
    if (s === 'warning') return 'warning';
    return 'info';
  }

  auditSeverityLabel(severity: string): string {
    const s = (severity || '').toLowerCase();
    if (s === 'critical') return 'Kritisch';
    if (s === 'warning') return 'Warnung';
    return 'Info';
  }

  auditCategoryLabel(category: string): string {
    const c = (category || '').toLowerCase();
    if (c === 'a11y') return 'A11y';
    if (c === 'performance') return 'Performance';
    if (c === 'seo') return 'SEO';
    if (c === 'hygiene') return 'DOM-Hygiene';
    return category || 'Audit';
  }

  clampPercent(value: number): number {
    return Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
  }

  // --- Formatting & Helpers ---

  isConsoleError(level: string): boolean {
    const norm = (level || '').toLowerCase();
    return norm === 'error' || norm === 'exception' || norm === 'assert';
  }

  isConsoleWarning(level: string): boolean {
    const norm = (level || '').toLowerCase();
    return norm === 'warning' || norm === 'warn';
  }

  consoleLevelStatus(level: string): ZBadgeStatus {
    if (this.isConsoleError(level)) return 'danger';
    if (this.isConsoleWarning(level)) return 'warning';
    return 'neutral';
  }

  networkStatusBadge(code?: number): ZBadgeStatus {
    if (!code || code >= 500) return 'danger';
    if (code >= 400) return 'warning';
    return 'neutral';
  }

  networkResponseBody(net: DeepBrowserNetworkError): string {
    return (net.responseBody ?? '').trim();
  }

  formatBodySize(body: string): string {
    const len = body.length;
    if (len < 1024) return `${len} Zeichen`;
    return `${(len / 1024).toFixed(1).replace('.', ',')} KB`;
  }

  formatResponseBodyPreview(raw: string): string {
    const trimmed = (raw ?? '').trim();
    if (!trimmed) return '';
    if (
      (trimmed.startsWith('{') && trimmed.endsWith('}')) ||
      (trimmed.startsWith('[') && trimmed.endsWith(']'))
    ) {
      try {
        return JSON.stringify(JSON.parse(trimmed), null, 2);
      } catch {
        return trimmed;
      }
    }
    return trimmed;
  }

  formatStepTargetValue(target?: string, value?: string): string {
    const parts = [target?.trim(), value?.trim()].filter(Boolean);
    return parts.length > 0 ? parts.join(' → ') : '—';
  }

  formatDurationSec(sec: number): string {
    if (!Number.isFinite(sec)) return '—';
    return `${this.durationFmt.format(sec)}\u00a0s`;
  }

  formatTime(iso: string): string {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleTimeString('de-DE', {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  }

  formatTimestamp(iso: string): string {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString('de-DE', {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  toPositiveInt(val: string | number, fallback: number): number {
    const n = Math.floor(Number(val));
    return Number.isFinite(n) && n > 0 ? n : fallback;
  }

  async copyToClipboard(text: string, label: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  private formatJson(value: unknown): string {
    if (value === undefined) return 'undefined';
    try {
      return JSON.stringify(value, null, 2);
    } catch {
      return String(value);
    }
  }

}
