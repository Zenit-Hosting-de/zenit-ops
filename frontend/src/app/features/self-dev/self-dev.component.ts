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
import { RouterLink } from '@angular/router';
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
  ZSkeleton,
  ZSpinner,
  ZToast,
} from 'zenit-ui';
import { BusEvent, ModelOption, Workspace } from '../../core/models';
import { SelfDevApiService } from '../../core/selfdev-api.service';
import {
  SelfDevAutoLoopRequest,
  SelfDevBrowserSummary,
  SelfDevPromoteRequest,
  SelfDevRun,
  SelfDevRunKind,
  SelfDevRunStatus,
  SelfDevStatus,
  SelfDevStep,
  SelfDevStepPhase,
  SelfDevStepStatus,
  SelfDevVerifyRequest,
} from '../../core/selfdev.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';

type SelfDevTab = 'loop' | 'controls' | 'history';
type VerifyPresetId = 'full' | 'full-browser' | 'fast' | 'css';

interface TaskPreset {
  id: string;
  label: string;
  icon: string;
  prompt: string;
}

const VIEW_TAB_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'loop', label: 'Autonomer Loop' },
  { value: 'controls', label: 'Dev-Stack, Verify & Promote' },
  { value: 'history', label: 'Verlauf & Toolchain' },
];

const TASK_PRESETS: readonly TaskPreset[] = [
  {
    id: 'ui-a11y',
    label: 'UI-Feinschliff & A11y',
    icon: 'palette',
    prompt:
      'Prüfe die betroffene Ansicht auf visuelle Klarheit, Kontraste, Tastaturbedienbarkeit, ARIA-Labels und strikte zenit-ui Token-Konformität. Verbessere erkannte Schwachstellen und verifiziere alles per CSS-Audit, Angular-Build und Live-Browser-E2E.',
  },
  {
    id: 'bugfix-test',
    label: 'Bugfix mit Regressionstest',
    icon: 'bug_report',
    prompt:
      'Analysiere die Ursache des Fehlers sauber im Go-Backend und/oder Angular-Frontend, implementiere einen minimal-invasiven Fix und ergänze gezielte Regressionstests inkl. Race-Prüfung (go test -count=1 -race ./...).',
  },
  {
    id: 'fullstack-feature',
    label: 'Neues Fullstack-Feature',
    icon: 'auto_awesome',
    prompt:
      'Implementiere das gewünschte Feature Ende-zu-Ende: typsichere Go-REST/Event-Handler, Angular-22-Standalone-UI mit Signals und zenit-ui Komponenten, Unit-Tests sowie vollständige 6-Gates-Verifikation.',
  },
  {
    id: 'perf-graph',
    label: 'Performance & Graph-Optimierung',
    icon: 'speed',
    prompt:
      'Identifiziere Latenz-, Speicher- oder Rendering-Engpässe im CodeGraph, Runner oder Frontend, optimiere kritische Pfade ohne Verhaltensbruch und bestätige Stabilität und Race-Freiheit über die gesamte Test-Suite.',
  },
];

const MAX_ITERATION_CHOICES: readonly { value: number; label: string }[] = [
  { value: 1, label: '1 Runde (ohne Auto-Fix)' },
  { value: 2, label: '2 Runden' },
  { value: 3, label: '3 Runden (Empfohlen)' },
  { value: 4, label: '4 Runden' },
  { value: 5, label: '5 Runden (Intensiv)' },
];

const MAX_AGENT_STREAM_CHARS = 200_000;

@Component({
  selector: 'app-self-dev',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZMetrics,
    ZMetric,
    ZSegment,
    ZButton,
    ZBadge,
    ZIcon,
    ZInput,
    ZField,
    ZSelect,
    ZCheckbox,
    ZDisclosure,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    ZSkeleton,
    ZSpinner,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ops-page sd-page">
      <z-page-header
        title="Self-Improvement Studio"
        sub="Isolierte Go/Angular-Weiterentwicklung (:3334/:4200), 6 Compiler-Gates, Live-Browser-E2E &amp; Rollback-sicheres Self-Promote"
      >
        <a zBtn="ghost" size="sm" routerLink="/services">
          <z-icon name="dns" size="sm" />
          Services
        </a>
        <a zBtn="ghost" size="sm" routerLink="/browser">
          <z-icon name="language" size="sm" />
          Browser-QA
        </a>
        @if (state.selectedWorkspace()) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="loading()"
            (click)="refreshStatus(false)"
          >
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        }
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-empty-state title="Kein Workspace ausgewählt">
          Wähle oben einen Workspace aus oder richte zuerst das lokale
          <span class="z-mono">zenit-ops</span> Repository ein, um das Self-Improvement Studio zu
          nutzen.
          <a zBtn="primary" routerLink="/setup" zEmptyAction>zenit-ops Repo hinzufügen</a>
        </z-empty-state>
      } @else if (loading() && !status()) {
        <z-panel title="Self-Dev-Umgebung wird analysiert" [busy]="true">
          <div class="sd-skeleton-stack">
            <z-skeleton width="38%" />
            <div class="sd-skeleton-grid">
              <z-skeleton width="100%" />
              <z-skeleton width="100%" />
              <z-skeleton width="100%" />
              <z-skeleton width="100%" />
            </div>
            <z-skeleton width="72%" />
            <z-skeleton width="100%" />
          </div>
        </z-panel>
      } @else if (loadError() && !status()) {
        <z-alert status="danger" icon="error" title="Self-Dev-Status konnte nicht geladen werden">
          {{ loadError() }}
          <button zAlertAction zBtn="secondary" size="sm" type="button" (click)="refreshStatus(false)">
            Erneut versuchen
          </button>
        </z-alert>
      } @else if (status(); as s) {
        @if (loadError()) {
          <z-alert status="warning" icon="warning" title="Letzte Aktualisierung fehlgeschlagen">
            {{ loadError() }}
            <button zAlertAction zBtn="secondary" size="sm" type="button" (click)="refreshStatus(false)">
              Erneut laden
            </button>
          </z-alert>
        }

        @if (!s.isZenitOpsRepo) {
          <z-empty-state title="Aktueller Workspace ist kein zenit-ops Repository">
            Der ausgewählte Workspace
            <strong>{{ state.selectedWorkspace()?.name }}</strong>
            (<span class="z-mono">{{ s.repoPath || state.selectedWorkspace()?.path }}</span>)
            enthält nicht das Zenit-Ops-Quellcode-Repository. Wechsle auf deinen
            <span class="z-mono">zenit-ops</span> Workspace oder füge das Repository im Assistenten
            hinzu.
            <div class="z-cluster" zEmptyAction>
              @if (zenitOpsCandidateWorkspace(); as candidate) {
                <button
                  zBtn="primary"
                  type="button"
                  (click)="switchToWorkspace(candidate)"
                >
                  <z-icon name="swap_horiz" size="sm" />
                  Zu zenit-ops Workspace wechseln ({{ candidate.name }})
                </button>
              }
              <a
                [zBtn]="zenitOpsCandidateWorkspace() ? 'secondary' : 'primary'"
                routerLink="/setup"
              >
                <z-icon name="add" size="sm" />
                zenit-ops Repo hinzufügen
              </a>
            </div>
          </z-empty-state>
        } @else {
          @if (restartBannerActive()) {
            <z-alert
              status="info"
              icon="restart_alt"
              [title]="'Neustart auf :' + (s.prod.port || 3333) + ' geplant — neue Binary übernimmt'"
            >
              Die aktualisierte Zenit-Ops-Binary wurde installiert und ein sicherer Daemon-Neustart
              ausgelöst.
              @if (reconnectSecondsLeft() > 0) {
                Automatische Aktualisierung in
                <strong class="z-mono">{{ reconnectSecondsLeft() }} s</strong>.
              } @else {
                Prüfe Verbindung oder lade die Oberfläche neu, sobald die neue Instanz antwortet.
              }
              <div class="z-cluster" zAlertAction>
                <button zBtn="primary" size="sm" type="button" (click)="reloadPage()">
                  <z-icon name="refresh" size="sm" />
                  Jetzt neu laden
                </button>
                @if (reconnectSecondsLeft() > 0) {
                  <button zBtn="ghost" size="sm" type="button" (click)="stopReconnectTimer()">
                    Countdown stoppen
                  </button>
                }
              </div>
            </z-alert>
          }

          @if (readyToPromoteRun(); as readyRun) {
            <z-alert
              status="success"
              icon="verified"
              title="Alle Compiler- &amp; Qualitäts-Gates grün — bereit für sicheres Self-Promote"
            >
              {{ readyRun.summary || 'Alle Verifikationsschritte bestanden.' }}
              @if (formatStepRatio(readyRun)) {
                ({{ formatStepRatio(readyRun) }} Schritte
                @if (readyRun.durationSec) {
                  · {{ formatDuration(readyRun.durationSec) }}
                })
              }
              <button
                zAlertAction
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="startingPromote()"
                [disabled]="isAnyRunActive() || startingPromote()"
                (click)="promoteReadyRun()"
              >
                <z-icon name="rocket_launch" size="sm" />
                Jetzt sicher auf :{{ s.prod.port || 3333 }} promoten
              </button>
            </z-alert>
          }

          <!-- KPI Metrics Row -->
          <z-panel flush>
            <z-metrics>
              <z-metric
                label="Self-Hosting &amp; Git"
                [value]="formatVersion(s.currentVersion)"
                [sub]="gitMetricSub(s)"
              />
              <z-metric
                label="Isolierter Dev-Stack"
                [value]="devStackMetricValue(s)"
                [sub]="devStackMetricSub(s)"
              />
              <z-metric
                label="Letzte Verifikation"
                [value]="lastRunMetricValue()"
                [sub]="lastRunMetricSub()"
              />
              <z-metric
                label="Produktiv-Binary &amp; Backup"
                [value]="s.hasBackup ? 'Rollback bereit' : 'Kein Backup'"
                [sub]="prodMetricSub(s)"
              />
            </z-metrics>
          </z-panel>

          <!-- View Switcher Bar -->
          <div class="sd-toolbar">
            <z-segment
              [options]="viewTabOptions"
              [value]="activeTab()"
              (valueChange)="setActiveTab($event)"
              ariaLabel="Bereiche im Self-Improvement Studio"
            />

            <div class="z-cluster">
              @if (activeRun(); as live) {
                <z-badge status="info" dot>
                  {{ runKindLabel(live.kind) }} läuft
                  @if (live.iteration && live.maxIterations) {
                    · Runde {{ live.iteration }}/{{ live.maxIterations }}
                  }
                </z-badge>
              } @else if (!s.harnessReady) {
                <z-badge status="warning" dot>
                  .agent/-Harness unvollständig ({{ (s.missingHarnessFiles ?? []).length }})
                </z-badge>
              } @else {
                <z-badge status="success" dot>Harness &amp; Sandbox bereit</z-badge>
              }

              @if (displayedRun()) {
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="toggleWideRunView()"
                  [title]="wideRunView() ? 'Geteilte Studio-Ansicht aktivieren' : 'Live-Lauf in voller Breite anzeigen'"
                >
                  <z-icon [name]="wideRunView() ? 'view_sidebar' : 'open_in_full'" size="sm" />
                  {{ wideRunView() ? 'Geteilte Ansicht' : 'Breite Ansicht' }}
                </button>
              }
            </div>
          </div>

          <!-- Studio Workspace Grid: Active Tab + Prominent Live-Run Progress Panel -->
          <div
            class="sd-studio-grid"
            [class.sd-studio-grid--split]="displayedRun() !== null && !wideRunView()"
          >
            <div class="sd-main-col">
              <!-- TAB 1: AUTONOMER SELF-IMPROVE-LOOP -->
              @if (activeTab() === 'loop') {
                <z-panel title="Autonomer Self-Improve-Loop" [headingLevel]="2">
                  <div class="z-cluster" zPanelActions>
                    <z-badge status="neutral">Isoliert auf :3334 / :4200</z-badge>
                    @if (s.gitDirty) {
                      <z-badge status="warning" dot>{{ changedFilesCount(s) }} lokal geändert</z-badge>
                    } @else {
                      <z-badge status="success" dot>Working Tree sauber</z-badge>
                    }
                  </div>

                  <div class="sd-form-stack">
                    <div class="sd-preset-section">
                      <span class="caption z-muted">Schnell-Vorlagen</span>
                      <div class="sd-preset-row" role="group" aria-label="Aufgaben-Vorlagen">
                        @for (preset of taskPresets; track preset.id) {
                          <button
                            type="button"
                            class="sd-preset-chip"
                            [class.sd-preset-chip--active]="selectedPresetId() === preset.id"
                            (click)="applyTaskPreset(preset)"
                          >
                            <z-icon [name]="preset.icon" size="sm" />
                            <span class="body-sm">{{ preset.label }}</span>
                          </button>
                        }
                      </div>
                    </div>

                    <z-field
                      label="Verbesserungsauftrag für Zenit Ops"
                      for="sd-loop-task"
                      [hint]="
                        'Beschreibe das Ziel möglichst konkret. Der Agent ändert Code, führt die 6 Compiler-Gates aus und repariert Fehler iterativ (' +
                        submitHint +
                        ' zum Starten).'
                      "
                    >
                      <textarea
                        zInput
                        id="sd-loop-task"
                        rows="4"
                        class="sd-task-textarea"
                        placeholder="z. B. Ergänze eine Export-Funktion im Cockpit, prüfe alle zenit-ui Tokens und schreibe Go-Race-Tests…"
                        [ngModel]="loopTask()"
                        (ngModelChange)="onLoopTaskChange($event)"
                        (keydown)="onTaskKeydown($event)"
                      ></textarea>
                    </z-field>

                    <div class="ops-form-row">
                      <z-field label="KI-Provider" for="sd-loop-provider">
                        <z-select>
                          <select
                            id="sd-loop-provider"
                            [ngModel]="loopProvider()"
                            (ngModelChange)="onLoopProviderChange($event)"
                          >
                            <option value="">Standard ({{ defaultProviderLabel() }})</option>
                            @for (p of availableProviders(); track p.id) {
                              <option [value]="p.id">
                                {{ p.found ? '✓ ' : '✗ ' }}{{ p.name || p.id }}
                              </option>
                            }
                          </select>
                        </z-select>
                      </z-field>

                      <z-field
                        label="Modell (optional)"
                        for="sd-loop-model"
                        hint="Leer lassen für Provider-Standard."
                      >
                        <input
                          zInput
                          id="sd-loop-model"
                          list="sd-loop-model-suggestions"
                          placeholder="Standard-Modell"
                          [ngModel]="loopModel()"
                          (ngModelChange)="loopModel.set($event)"
                        />
                        <datalist id="sd-loop-model-suggestions">
                          @for (m of selectedProviderModels(); track m.id) {
                            <option [value]="m.id">{{ m.label || m.id }}</option>
                          }
                        </datalist>
                      </z-field>

                      <z-field
                        label="Max. Auto-Fix-Runden"
                        for="sd-loop-max-iterations"
                        hint="Bei Fehlern wird die exakte Gate-Ausgabe zurückgespielt."
                      >
                        <z-select>
                          <select
                            id="sd-loop-max-iterations"
                            [ngModel]="loopMaxIterations()"
                            (ngModelChange)="setLoopMaxIterations($event)"
                          >
                            @for (opt of maxIterationChoices; track opt.value) {
                              <option [value]="opt.value">{{ opt.label }}</option>
                            }
                          </select>
                        </z-select>
                      </z-field>
                    </div>

                    <div class="sd-checks-box">
                      <z-checkbox
                        [checked]="loopFastVerify()"
                        (checkedChange)="loopFastVerify.set($event)"
                      >
                        Schnelle Zwischen-Tests (final immer <span class="z-mono">-race</span>)
                      </z-checkbox>

                      <z-checkbox
                        [checked]="loopWithBrowser()"
                        (checkedChange)="loopWithBrowser.set($event)"
                      >
                        Live-Browser-E2E &amp; A11y-Audit nach Build
                      </z-checkbox>

                      <div class="sd-autopromote-group">
                        <z-checkbox
                          [checked]="loopAutoPromote()"
                          (checkedChange)="loopAutoPromote.set($event)"
                        >
                          Bei 100 % Grün automatisch promoten
                        </z-checkbox>
                        <p
                          class="caption sd-autopromote-note"
                          [class.sd-autopromote-note--warn]="loopAutoPromote()"
                        >
                          @if (loopAutoPromote()) {
                            Achtung: Installiert bei 100 % bestandenen Gates automatisch die neue
                            Binary auf :{{ s.prod.port || 3333 }} inkl. Backup (*.prev),
                            Healthcheck &amp; automatischem Rollback bei Fehler.
                          } @else {
                            Empfohlen: Aus lassen — bei grünem Ergebnis erscheint ein 1-Klick-Banner
                            zum manuellen Promoten.
                          }
                        </p>
                      </div>
                    </div>

                    <div class="sd-action-bar">
                      <div class="z-cluster">
                        <button
                          zBtn="primary"
                          type="button"
                          [loading]="startingAutoLoop()"
                          [disabled]="!canStartAutoLoop()"
                          (click)="startAutoLoop()"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          Autonomen Loop starten
                        </button>

                        @if (isAnyRunActive()) {
                          <button
                            zBtn="danger"
                            type="button"
                            [loading]="cancelingRun()"
                            [disabled]="cancelingRun()"
                            (click)="cancelActiveRun()"
                          >
                            <z-icon name="stop_circle" size="sm" />
                            Abbrechen
                          </button>
                        }
                      </div>

                      <span class="caption z-subtle mono-sm">{{ submitHint }}</span>
                    </div>
                  </div>
                </z-panel>
              }

              <!-- TAB 2: 1-KLICK DEV-STACK, VERIFY & SAFE SELF-PROMOTE -->
              @if (activeTab() === 'controls') {
                <div class="z-stack">
                  <!-- Isolierter Dev-Stack Panel -->
                  <z-panel title="Isolierter Dev-Stack (:3334 + :4200)" [headingLevel]="2">
                    <div class="z-cluster" zPanelActions>
                      <z-badge
                        [status]="
                          s.devStack.backendHealthy && s.devStack.frontendHealthy
                            ? 'success'
                            : isDevStackAnyRunning(s)
                              ? 'warning'
                              : 'neutral'
                        "
                        dot
                      >
                        {{ devStackMetricValue(s) }}
                      </z-badge>
                    </div>

                    <div class="sd-form-stack">
                      <p class="body-sm z-muted sd-no-margin">
                        Läuft vollständig getrennt von deiner produktiven Instanz
                        (<span class="z-mono">:{{ s.prod.port || 3333 }}</span>) im eigenen
                        Datenverzeichnis <span class="z-mono">.zenit-dev-home</span>.
                      </p>

                      <div class="ops-grid-equal">
                        <div class="sd-service-card">
                          <div class="sd-service-card__head">
                            <span class="title-sm z-mono">zenit-dev-backend</span>
                            <z-badge
                              [status]="
                                serviceBadgeStatus(
                                  s.devStack.backendRunning,
                                  s.devStack.backendHealthy
                                )
                              "
                              dot
                            >
                              {{
                                serviceBadgeLabel(
                                  s.devStack.backendRunning,
                                  s.devStack.backendHealthy
                                )
                              }}
                            </z-badge>
                          </div>
                          <span class="mono-sm z-muted">{{ devBackendUrl(s) }}</span>
                          <span class="caption z-subtle">
                            ZENIT_OPS_HOME=.zenit-dev-home · Go API &amp; WS/SSE
                          </span>
                        </div>

                        <div class="sd-service-card">
                          <div class="sd-service-card__head">
                            <span class="title-sm z-mono">zenit-dev-frontend</span>
                            <z-badge
                              [status]="
                                serviceBadgeStatus(
                                  s.devStack.frontendRunning,
                                  s.devStack.frontendHealthy
                                )
                              "
                              dot
                            >
                              {{
                                serviceBadgeLabel(
                                  s.devStack.frontendRunning,
                                  s.devStack.frontendHealthy
                                )
                              }}
                            </z-badge>
                          </div>
                          <span class="mono-sm z-muted">{{ devFrontendUrl(s) }}</span>
                          <span class="caption z-subtle">
                            Angular Live-Reload-Proxy → :3334
                          </span>
                        </div>
                      </div>

                      <div class="z-cluster">
                        <button
                          [zBtn]="isDevStackAnyRunning(s) ? 'secondary' : 'primary'"
                          type="button"
                          [loading]="startingDevStack()"
                          [disabled]="startingDevStack() || stoppingDevStack()"
                          (click)="startDevStack()"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          Dev-Stack starten
                        </button>

                        <button
                          zBtn="secondary"
                          type="button"
                          [loading]="stoppingDevStack()"
                          [disabled]="!isDevStackAnyRunning(s) || startingDevStack() || stoppingDevStack()"
                          (click)="stopDevStack()"
                        >
                          <z-icon name="stop" size="sm" />
                          Dev-Stack stoppen
                        </button>

                        <a
                          zBtn="secondary"
                          [href]="devFrontendUrl(s)"
                          target="_blank"
                          rel="noopener"
                        >
                          <z-icon name="open_in_new" size="sm" />
                          Dev-UI (:4200) öffnen
                        </a>

                        <a zBtn="ghost" size="sm" routerLink="/browser">
                          <z-icon name="language" size="sm" />
                          Browser-QA
                        </a>

                        <a zBtn="ghost" size="sm" routerLink="/services">
                          <z-icon name="dns" size="sm" />
                          Services
                        </a>
                      </div>
                    </div>
                  </z-panel>

                  <!-- Compiler- & CI-Verifikation Panel -->
                  <z-panel title="Compiler- &amp; CI-Verifikation (6 Gates)" [headingLevel]="2">
                    <div class="z-cluster" zPanelActions>
                      <z-badge status="neutral">CI-Parität</z-badge>
                    </div>

                    <div class="sd-form-stack">
                      <p class="body-sm z-muted sd-no-margin">
                        Prüft lokal exakt dieselben Gates wie die CI-Pipeline: zenit-ui CSS-Audit,
                        <span class="z-mono">ngc</span>, Angular-Production-Build + Embed,
                        <span class="z-mono">go vet</span>,
                        <span class="z-mono">go test -count=1 -race</span> und Single-Binary-Compile.
                      </p>

                      <div class="sd-verify-grid">
                        <button
                          zBtn="primary"
                          type="button"
                          [loading]="startingVerifyPreset() === 'full'"
                          [disabled]="isAnyRunActive() || startingVerifyPreset() !== null"
                          (click)="startVerify('full', {})"
                        >
                          <z-icon name="verified" size="sm" />
                          Voll-Verifikation (6 Gates, -race)
                        </button>

                        <button
                          zBtn="secondary"
                          type="button"
                          [loading]="startingVerifyPreset() === 'full-browser'"
                          [disabled]="isAnyRunActive() || startingVerifyPreset() !== null"
                          (click)="startVerify('full-browser', { withBrowser: true })"
                        >
                          <z-icon name="travel_explore" size="sm" />
                          Voll-Verifikation + Browser-E2E
                        </button>

                        <button
                          zBtn="secondary"
                          type="button"
                          [loading]="startingVerifyPreset() === 'fast'"
                          [disabled]="isAnyRunActive() || startingVerifyPreset() !== null"
                          (click)="startVerify('fast', { fast: true })"
                        >
                          <z-icon name="bolt" size="sm" />
                          Schnell-Verify (ohne -race)
                        </button>

                        <button
                          zBtn="secondary"
                          type="button"
                          [loading]="startingVerifyPreset() === 'css'"
                          [disabled]="isAnyRunActive() || startingVerifyPreset() !== null"
                          (click)="startVerify('css', { cssOnly: true })"
                        >
                          <z-icon name="style" size="sm" />
                          Nur CSS &amp; zenit-ui Audit
                        </button>
                      </div>
                    </div>
                  </z-panel>

                  <!-- Safe Self-Promote & Rollback Panel -->
                  <z-panel title="Safe Self-Promote &amp; Rollback" [headingLevel]="2">
                    <div class="z-cluster" zPanelActions>
                      <z-badge
                        [status]="s.prod.healthy ? 'success' : s.prod.running ? 'warning' : 'neutral'"
                        dot
                      >
                        :{{ s.prod.port || 3333 }}
                        {{ s.prod.healthy ? 'gesund' : s.prod.running ? 'läuft' : 'inaktiv' }}
                      </z-badge>
                      @if (s.hasBackup) {
                        <z-badge status="info">*.prev Backup aktiv</z-badge>
                      }
                    </div>

                    <div class="sd-form-stack">
                      <div class="sd-meta-grid">
                        <div class="sd-meta-item">
                          <span class="caption z-subtle">Ziel-Binary</span>
                          <span class="mono-sm sd-break">
                            {{ s.targetBinary || 'Automatisch (aktive Installation)' }}
                          </span>
                        </div>
                        <div class="sd-meta-item">
                          <span class="caption z-subtle">Backup-Binary (*.prev)</span>
                          <span class="mono-sm sd-break">
                            {{ s.backupBinary || 'Wird beim Promote angelegt' }}
                          </span>
                        </div>
                        <div class="sd-meta-item">
                          <span class="caption z-subtle">Produktiv-Daemon</span>
                          <span class="mono-sm">
                            Port :{{ s.prod.port || 3333 }}
                            @if (s.prod.mode) {
                              · {{ s.prod.mode }}
                            }
                            @if (s.prod.pid) {
                              · PID {{ s.prod.pid }}
                            }
                          </span>
                        </div>
                        <div class="sd-meta-item">
                          <span class="caption z-subtle">Laufende Executable</span>
                          <span class="mono-sm sd-break">
                            {{ s.runningExecutable || 'Nicht erkannt' }}
                          </span>
                        </div>
                      </div>

                      <div class="ops-form-row">
                        <z-field
                          label="Ziel-Port (Healthcheck &amp; Neustart)"
                          for="sd-promote-port"
                          hint="Standard: 3333"
                        >
                          <input
                            zInput
                            mono
                            id="sd-promote-port"
                            type="number"
                            min="1024"
                            max="65535"
                            [ngModel]="promotePort()"
                            (ngModelChange)="onPromotePortChange($event)"
                          />
                        </z-field>
                      </div>

                      <div class="sd-checks-box">
                        <z-checkbox
                          [checked]="promoteSkipVerify()"
                          (checkedChange)="promoteSkipVerify.set($event)"
                        >
                          Verifikation vor Promote überspringen (nur wenn gerade grün)
                        </z-checkbox>

                        <z-checkbox
                          [checked]="promoteNoRestart()"
                          (checkedChange)="promoteNoRestart.set($event)"
                        >
                          Ohne automatischen Daemon-Neustart installieren
                        </z-checkbox>

                        <z-checkbox
                          [checked]="promoteWithBrowser()"
                          (checkedChange)="promoteWithBrowser.set($event)"
                        >
                          Browser-E2E vor Promote prüfen
                        </z-checkbox>
                      </div>

                      <div class="z-cluster">
                        <button
                          zBtn="primary"
                          type="button"
                          [loading]="startingPromote()"
                          [disabled]="isAnyRunActive() || startingPromote() || startingRollback()"
                          (click)="confirmAndPromote(false)"
                        >
                          <z-icon name="rocket_launch" size="sm" />
                          Sicher auf :{{ promotePortNumber() }} promoten
                        </button>

                        <button
                          zBtn="danger"
                          type="button"
                          [loading]="startingRollback()"
                          [disabled]="
                            !s.hasBackup ||
                            isAnyRunActive() ||
                            startingRollback() ||
                            startingPromote()
                          "
                          (click)="confirmAndRollback()"
                        >
                          <z-icon name="history" size="sm" />
                          Rollback auf *.prev
                        </button>
                      </div>
                    </div>
                  </z-panel>
                </div>
              }

              <!-- TAB 3: VERLAUF & TOOLCHAIN / .agent/-HARNESS -->
              @if (activeTab() === 'history') {
                <div class="z-stack">
                  <z-panel title="Toolchain &amp; .agent/-Harness" [headingLevel]="2">
                    <div class="z-cluster" zPanelActions>
                      <z-badge [status]="s.harnessReady ? 'success' : 'warning'" dot>
                        {{ s.harnessReady ? 'Harness vollständig' : 'Dateien fehlen' }}
                      </z-badge>
                    </div>

                    <div class="sd-form-stack">
                      <div class="sd-toolchain-grid">
                        <div class="sd-tool-card">
                          <div class="sd-tool-card__head">
                            <span class="title-sm">Go</span>
                            <z-badge [status]="s.toolchain.goFound ? 'success' : 'danger'" dot>
                              {{ s.toolchain.goFound ? 'Bereit' : 'Fehlt' }}
                            </z-badge>
                          </div>
                          <span class="mono-sm z-muted">
                            {{ s.toolchain.goVersion || 'Nicht gefunden' }}
                          </span>
                        </div>

                        <div class="sd-tool-card">
                          <div class="sd-tool-card__head">
                            <span class="title-sm">Node.js</span>
                            <z-badge [status]="s.toolchain.nodeFound ? 'success' : 'danger'" dot>
                              {{ s.toolchain.nodeFound ? 'Bereit' : 'Fehlt' }}
                            </z-badge>
                          </div>
                          <span class="mono-sm z-muted">
                            {{ s.toolchain.nodeVersion || 'Nicht gefunden' }}
                          </span>
                        </div>

                        <div class="sd-tool-card">
                          <div class="sd-tool-card__head">
                            <span class="title-sm">npm</span>
                            <z-badge [status]="s.toolchain.npmFound ? 'success' : 'danger'" dot>
                              {{ s.toolchain.npmFound ? 'Bereit' : 'Fehlt' }}
                            </z-badge>
                          </div>
                          <span class="mono-sm z-muted">
                            {{ s.toolchain.npmVersion || 'Nicht gefunden' }}
                          </span>
                        </div>

                        <div class="sd-tool-card">
                          <div class="sd-tool-card__head">
                            <span class="title-sm">frontend/node_modules</span>
                            <z-badge [status]="s.toolchain.hasNodeModules ? 'success' : 'warning'" dot>
                              {{ s.toolchain.hasNodeModules ? 'Installiert' : 'Fehlt' }}
                            </z-badge>
                          </div>
                          <span class="caption z-muted">
                            {{
                              s.toolchain.hasNodeModules
                                ? 'Angular & zenit-ui einsatzbereit'
                                : 'Wird bei Verify automatisch via npm ci installiert'
                            }}
                          </span>
                        </div>

                        <div class="sd-tool-card">
                          <div class="sd-tool-card__head">
                            <span class="title-sm">Chrome / Chromium</span>
                            <z-badge [status]="s.toolchain.hasChrome ? 'success' : 'warning'" dot>
                              {{ s.toolchain.hasChrome ? 'Gefunden' : 'Optional' }}
                            </z-badge>
                          </div>
                          <span class="mono-sm z-muted sd-break">
                            {{ s.toolchain.chromePath || 'Kein Headless-Browser erkannt' }}
                          </span>
                        </div>

                        <div class="sd-tool-card">
                          <div class="sd-tool-card__head">
                            <span class="title-sm">.agent/-Harness</span>
                            <z-badge [status]="s.harnessReady ? 'success' : 'warning'" dot>
                              {{ s.harnessReady ? 'Bereit' : 'Unvollständig' }}
                            </z-badge>
                          </div>
                          <span class="caption z-muted">
                            AGENTS.md, quality.json, services.json &amp; Regeln
                          </span>
                        </div>
                      </div>

                      @if ((s.missingHarnessFiles ?? []).length > 0) {
                        <z-alert
                          status="warning"
                          icon="folder_off"
                          title="Fehlende .agent/-Harness-Dateien"
                        >
                          <div class="z-cluster">
                            @for (file of s.missingHarnessFiles ?? []; track file) {
                              <code class="mono-sm sd-inline-code">{{ file }}</code>
                            }
                          </div>
                        </z-alert>
                      }
                    </div>
                  </z-panel>

                  <z-panel title="Letzte Self-Dev-Läufe" [headingLevel]="2">
                    <div class="z-cluster" zPanelActions>
                      <z-badge status="neutral">{{ allRuns().length }} Läufe</z-badge>
                    </div>

                    @if (allRuns().length === 0) {
                      <z-empty-state title="Noch keine Self-Dev-Läufe aufgezeichnet">
                        Starte einen autonomen Loop oder eine Compiler-Verifikation, um Schritte,
                        Logs und Browser-Scores hier nachzuverfolgen.
                      </z-empty-state>
                    } @else {
                      <div class="sd-history-list">
                        @for (item of allRuns(); track item.id) {
                          <button
                            type="button"
                            class="sd-history-card"
                            [class.sd-history-card--selected]="displayedRun()?.id === item.id"
                            [class.sd-history-card--running]="item.status === 'RUNNING'"
                            [class.sd-history-card--failed]="item.status === 'FAILED'"
                            [class.sd-history-card--success]="
                              item.status === 'PASSED' || item.status === 'READY_TO_PROMOTE'
                            "
                            (click)="selectRun(item)"
                          >
                            <div class="sd-history-card__top">
                              <div class="z-cluster">
                                <z-badge status="neutral">{{ runKindLabel(item.kind) }}</z-badge>
                                <z-badge [status]="runStatusBadge(item.status)" dot>
                                  {{ runStatusLabel(item.status) }}
                                </z-badge>
                                @if (item.iteration && item.maxIterations) {
                                  <z-badge status="info">
                                    Runde {{ item.iteration }}/{{ item.maxIterations }}
                                  </z-badge>
                                }
                              </div>
                              <span class="caption z-subtle mono-sm">
                                {{ formatTimestamp(item.startedAt) }}
                              </span>
                            </div>

                            @if (item.task || item.summary || item.error) {
                              <p class="body-sm sd-history-card__text">
                                {{ item.task || item.summary || item.error }}
                              </p>
                            }

                            <div class="sd-history-card__meta">
                              <span class="caption z-muted mono-sm">
                                {{ formatStepRatio(item) }} Schritte
                              </span>
                              @if (item.durationSec) {
                                <span class="caption z-muted mono-sm">
                                  {{ formatDuration(item.durationSec) }}
                                </span>
                              }
                              @if ((item.browserResults ?? []).length > 0) {
                                <span class="caption z-muted">
                                  Browser: {{ browserAvgScoreLabel(item.browserResults ?? []) }}
                                </span>
                              }
                              @if (item.provider) {
                                <span class="caption z-subtle mono-sm">{{ item.provider }}</span>
                              }
                            </div>
                          </button>
                        }
                      </div>
                    }
                  </z-panel>
                </div>
              }
            </div>

            <!-- PROMINENT / STICKY LIVE-RUN PROGRESS PANEL -->
            @if (displayedRun(); as run) {
              <aside
                class="sd-run-col"
                [class.sd-run-col--sticky]="!wideRunView()"
                aria-label="Details zum aktiven oder ausgewählten Self-Dev-Lauf"
              >
                <z-panel
                  [title]="runPanelTitle(run)"
                  [headingLevel]="2"
                  [busy]="loadingRunDetail()"
                >
                  <div class="z-cluster" zPanelActions>
                    <z-badge [status]="runStatusBadge(run.status)" dot>
                      {{ runStatusLabel(run.status) }}
                    </z-badge>

                    @if (run.iteration && run.maxIterations) {
                      <z-badge status="info">
                        Runde {{ run.iteration }}/{{ run.maxIterations }}
                      </z-badge>
                    }

                    @if (activeRun() && activeRun()!.id !== run.id) {
                      <button zBtn="secondary" size="sm" type="button" (click)="focusActiveRun()">
                        <z-icon name="sensors" size="sm" />
                        Zum Live-Lauf
                      </button>
                    }

                    @if (run.status === 'RUNNING') {
                      <button
                        zBtn="danger"
                        size="sm"
                        type="button"
                        [loading]="cancelingRun()"
                        [disabled]="cancelingRun()"
                        (click)="cancelRunById(run.id)"
                      >
                        <z-icon name="stop_circle" size="sm" />
                        Abbrechen
                      </button>
                    }
                  </div>

                  <div class="sd-run-body">
                    <!-- Run Metadata Strip -->
                    <div class="sd-run-meta">
                      <span class="mono-sm z-subtle">ID: {{ shortId(run.id) }}</span>
                      @if (run.provider) {
                        <span class="mono-sm z-muted">
                          {{ run.provider }}{{ run.model ? ' / ' + run.model : '' }}
                        </span>
                      }
                      <span class="mono-sm z-muted">{{ formatStepRatio(run) }} Schritte</span>
                      @if (run.durationSec) {
                        <span class="mono-sm z-muted">{{ formatDuration(run.durationSec) }}</span>
                      } @else if (run.status === 'RUNNING') {
                        <span class="caption z-muted">Gestartet {{ formatTimestamp(run.startedAt) }}</span>
                      }
                    </div>

                    @if (run.task) {
                      <div class="sd-task-quote">
                        <span class="caption z-subtle">Auftrag</span>
                        <p class="body-sm sd-no-margin">{{ run.task }}</p>
                      </div>
                    }

                    @if (run.error) {
                      <z-alert status="danger" icon="error" title="Lauf mit Fehler beendet">
                        {{ run.error }}
                      </z-alert>
                    } @else if (run.summary) {
                      <p class="body-sm z-muted sd-no-margin">{{ run.summary }}</p>
                    }

                    <!-- Ready-to-Promote Inline CTA inside Run Panel -->
                    @if (run.status === 'READY_TO_PROMOTE') {
                      <div class="sd-promote-callout">
                        <div class="sd-promote-callout__text">
                          <span class="title-sm">Bereit für sicheres Self-Promote</span>
                          <span class="caption z-muted">
                            Alle Gates wurden erfolgreich verifiziert. Installiert atomar inkl.
                            Backup (*.prev) &amp; Healthcheck.
                          </span>
                        </div>
                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [loading]="startingPromote()"
                          [disabled]="isAnyRunActive() || startingPromote()"
                          (click)="promoteReadyRun()"
                        >
                          <z-icon name="rocket_launch" size="sm" />
                          Jetzt auf :{{ s.prod.port || 3333 }} promoten
                        </button>
                      </div>
                    }

                    <!-- Live Stepper -->
                    <section class="sd-section" aria-label="Ausführungsschritte">
                      <div class="sd-section__head">
                        <span class="title-sm">Schritte &amp; Gates</span>
                        <span class="caption z-subtle mono-sm">
                          {{ formatStepRatio(run) }}
                        </span>
                      </div>

                      @if ((run.steps ?? []).length === 0) {
                        <div class="sd-step-empty">
                          @if (run.status === 'RUNNING') {
                            <z-spinner label="Schritte werden vorbereitet" />
                            <span class="body-sm z-muted">Lauf wird initialisiert…</span>
                          } @else {
                            <span class="body-sm z-muted">Keine Einzelschritte protokolliert.</span>
                          }
                        </div>
                      } @else {
                        <ol class="sd-stepper">
                          @for (step of run.steps ?? []; track stepTrackKey(step, $index)) {
                            <li
                              class="sd-step"
                              [class.sd-step--running]="step.status === 'running'"
                              [class.sd-step--passed]="step.status === 'passed'"
                              [class.sd-step--failed]="step.status === 'failed'"
                              [class.sd-step--skipped]="step.status === 'skipped'"
                            >
                              <div class="sd-step__row">
                                <span class="sd-step__icon" aria-hidden="true">
                                  @if (step.status === 'running') {
                                    <z-spinner />
                                  } @else {
                                    <z-icon
                                      [name]="stepStatusIcon(step.status)"
                                      size="sm"
                                      [class]="stepStatusIconClass(step.status)"
                                    />
                                  }
                                </span>

                                <div class="sd-step__content">
                                  <div class="sd-step__top">
                                    <span class="title-sm sd-step__name">{{ step.name }}</span>
                                    <div class="z-cluster">
                                      <z-badge [status]="phaseBadgeStatus(step.phase)">
                                        {{ phaseLabel(step.phase) }}
                                      </z-badge>
                                      @if (step.iteration) {
                                        <z-badge status="neutral">Runde {{ step.iteration }}</z-badge>
                                      }
                                      @if (step.status === 'failed' && step.exitCode !== undefined) {
                                        <z-badge status="danger">Exit {{ step.exitCode }}</z-badge>
                                      }
                                      @if (step.durationSec !== undefined && step.durationSec > 0) {
                                        <span class="mono-sm z-subtle">
                                          {{ formatDuration(step.durationSec) }}
                                        </span>
                                      }
                                    </div>
                                  </div>

                                  @if (step.command) {
                                    <code class="mono-sm z-subtle sd-step__cmd">
                                      {{ step.command }}
                                    </code>
                                  }

                                  @if (step.output && step.output.trim().length > 0) {
                                    <z-disclosure
                                      title="Protokoll-Ausgabe"
                                      [summary]="lineCountLabel(step.output)"
                                      [open]="step.status === 'failed'"
                                    >
                                      <div class="sd-log-wrap">
                                        <div class="sd-log-actions">
                                          <button
                                            zBtn="ghost"
                                            size="sm"
                                            type="button"
                                            (click)="copyText(step.output, 'Schritt-Ausgabe kopiert')"
                                          >
                                            <z-icon name="content_copy" size="sm" />
                                            Kopieren
                                          </button>
                                        </div>
                                        <pre class="sd-log-pre mono-sm">{{ step.output }}</pre>
                                      </div>
                                    </z-disclosure>
                                  }
                                </div>
                              </div>
                            </li>
                          }
                        </ol>
                      }
                    </section>

                    <!-- Live Streaming Agent Output -->
                    @if (shouldShowAgentStream(run)) {
                      <section class="sd-section" aria-label="KI-Agent Live-Ausgabe">
                        <div class="sd-section__head">
                          <div class="z-cluster">
                            <span class="title-sm">KI-Agent Live-Ausgabe</span>
                            @if (isAgentStepRunning(run)) {
                              <z-badge status="info" dot>Streaming</z-badge>
                            }
                          </div>
                          @if (effectiveAgentOutput(run)) {
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="copyText(effectiveAgentOutput(run), 'Agent-Ausgabe kopiert')"
                            >
                              <z-icon name="content_copy" size="sm" />
                              Kopieren
                            </button>
                          }
                        </div>

                        <pre class="sd-agent-stream mono-sm">{{
                          effectiveAgentOutput(run) || 'Warte auf Ausgabe des KI-Agenten…'
                        }}</pre>
                      </section>
                    }

                    <!-- Browser Audit Score Cards -->
                    @if ((run.browserResults ?? []).length > 0) {
                      <section class="sd-section" aria-label="Browser-Audit Ergebnisse">
                        <div class="sd-section__head">
                          <span class="title-sm">Browser-E2E &amp; A11y-Audit</span>
                          <span class="caption z-muted">
                            {{ browserAvgScoreLabel(run.browserResults ?? []) }}
                          </span>
                        </div>

                        <div class="sd-browser-grid">
                          @for (b of run.browserResults ?? []; track b.route + ':' + b.url) {
                            <div
                              class="sd-browser-card"
                              [class.sd-browser-card--pass]="b.passed"
                              [class.sd-browser-card--fail]="!b.passed"
                            >
                              <div class="sd-browser-card__head">
                                <span class="title-sm z-mono sd-break">{{ b.route || b.url }}</span>
                                <z-badge [status]="b.passed ? 'success' : 'danger'" dot>
                                  {{ b.passed ? 'Grün' : 'Fehler' }}
                                </z-badge>
                              </div>

                              <div class="sd-browser-card__scores">
                                <span class="sd-score-value z-mono">{{ b.score }}/100</span>
                                <z-badge [status]="gradeBadgeStatus(b.grade, b.passed)">
                                  Note {{ b.grade || '–' }}
                                </z-badge>
                              </div>

                              <div class="sd-browser-card__errors">
                                <span
                                  class="caption z-mono"
                                  [class.sd-err-bad]="b.consoleErrors > 0"
                                  [class.sd-err-ok]="b.consoleErrors === 0"
                                >
                                  {{ b.consoleErrors }} Konsole
                                </span>
                                <span
                                  class="caption z-mono"
                                  [class.sd-err-bad]="b.networkErrors > 0"
                                  [class.sd-err-ok]="b.networkErrors === 0"
                                >
                                  {{ b.networkErrors }} Netzwerk
                                </span>
                              </div>

                              @if (b.summary) {
                                <p class="caption z-muted sd-no-margin">{{ b.summary }}</p>
                              }

                              @if (b.url) {
                                <a
                                  class="caption sd-ext-link"
                                  [href]="b.url"
                                  target="_blank"
                                  rel="noopener"
                                >
                                  {{ b.url }}
                                </a>
                              }
                            </div>
                          }
                        </div>
                      </section>
                    }

                    <!-- Promote / Rollback Artifact Details -->
                    @if (
                      run.promotedBinary ||
                      run.backupBinary ||
                      run.rolledBack ||
                      run.healthOk !== undefined
                    ) {
                      <section class="sd-section" aria-label="Promote- und Backup-Details">
                        <span class="title-sm">Installation &amp; Sicherheit</span>
                        <div class="sd-artifact-box">
                          <div class="z-cluster">
                            @if (run.healthOk === true) {
                              <z-badge status="success" dot>Healthcheck bestanden</z-badge>
                            } @else if (run.healthOk === false) {
                              <z-badge status="danger" dot>Healthcheck fehlgeschlagen</z-badge>
                            }
                            @if (run.rolledBack) {
                              <z-badge status="warning" dot>Rollback durchgeführt</z-badge>
                            }
                            @if (run.restartScheduled) {
                              <z-badge status="info" dot>Daemon-Neustart ausgelöst</z-badge>
                            }
                          </div>
                          @if (run.promotedBinary) {
                            <div class="caption z-muted sd-break">
                              Installiert: <span class="z-mono">{{ run.promotedBinary }}</span>
                            </div>
                          }
                          @if (run.backupBinary) {
                            <div class="caption z-muted sd-break">
                              Backup: <span class="z-mono">{{ run.backupBinary }}</span>
                            </div>
                          }
                        </div>
                      </section>
                    }

                    <!-- Runner Log Tail -->
                    @if (logTailLineCount(run.logTail) > 0) {
                      <z-disclosure
                        title="Runner-Protokoll (letzte Zeilen)"
                        [summary]="logTailLineCount(run.logTail) + ' Zeilen'"
                      >
                        <pre class="sd-log-pre mono-sm">{{ formatLogTail(run.logTail) }}</pre>
                      </z-disclosure>
                    }
                  </div>
                </z-panel>
              </aside>
            }
          </div>
        }
      }
    </div>
  `,
  styles: [
    `
      :host {
        display: block;
      }

      .sd-page {
        min-width: 0;
      }

      .sd-no-margin {
        margin: 0;
      }

      .sd-break {
        overflow-wrap: anywhere;
      }

      .sd-skeleton-stack {
        display: grid;
        gap: var(--space-3);
      }

      .sd-skeleton-grid {
        display: grid;
        gap: var(--space-3);
        grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
      }

      .sd-toolbar {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
      }

      .sd-studio-grid {
        display: grid;
        gap: var(--space-5);
        grid-template-columns: minmax(0, 1fr);
        align-items: start;
      }

      @media (min-width: 1180px) {
        .sd-studio-grid--split {
          grid-template-columns: minmax(0, 1.05fr) minmax(0, 1fr);
        }
      }

      .sd-main-col,
      .sd-run-col {
        min-width: 0;
      }

      @media (min-width: 1180px) {
        .sd-run-col--sticky {
          position: sticky;
          top: calc(var(--header) + var(--space-4));
        }
      }

      .sd-form-stack {
        display: grid;
        gap: var(--space-4);
        min-width: 0;
      }

      .sd-preset-section {
        display: grid;
        gap: var(--space-2);
      }

      .sd-preset-row {
        display: flex;
        flex-wrap: wrap;
        gap: var(--space-2);
      }

      .sd-preset-chip {
        display: inline-flex;
        align-items: center;
        gap: var(--space-2);
        padding: var(--space-1) var(--space-3);
        border-radius: var(--radius-full);
        border: 1px solid var(--border-control);
        background: var(--surface-raised);
        color: var(--text);
        cursor: pointer;
        transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
      }

      .sd-preset-chip:hover {
        background: var(--surface-hover);
        border-color: var(--accent);
      }

      .sd-preset-chip:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: 2px;
      }

      .sd-preset-chip--active {
        background: var(--accent-subtle);
        border-color: var(--accent);
        color: var(--accent-text);
      }

      .sd-task-textarea {
        width: 100%;
        resize: vertical;
        min-height: 112px;
      }

      .sd-checks-box {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
      }

      .sd-autopromote-group {
        display: grid;
        gap: var(--space-1);
        padding-top: var(--space-1);
        border-top: 1px solid var(--border);
      }

      .sd-autopromote-note {
        margin: 0;
        color: var(--text-subtle);
        padding-left: var(--space-6);
      }

      .sd-autopromote-note--warn {
        color: var(--text);
        background: var(--warning-subtle);
        border-left: 3px solid var(--warning);
        border-radius: var(--radius-sm);
        padding: var(--space-2) var(--space-3);
      }

      .sd-action-bar {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
      }

      .sd-service-card {
        display: grid;
        gap: var(--space-1);
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
        min-width: 0;
      }

      .sd-service-card__head {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .sd-verify-grid {
        display: grid;
        gap: var(--space-2);
        grid-template-columns: minmax(0, 1fr);
      }

      @media (min-width: 640px) {
        .sd-verify-grid {
          grid-template-columns: repeat(2, minmax(0, 1fr));
        }
      }

      .sd-meta-grid {
        display: grid;
        gap: var(--space-2);
        grid-template-columns: minmax(0, 1fr);
      }

      @media (min-width: 640px) {
        .sd-meta-grid {
          grid-template-columns: repeat(2, minmax(0, 1fr));
        }
      }

      .sd-meta-item {
        display: grid;
        gap: 2px;
        padding: var(--space-2) var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
        min-width: 0;
      }

      .sd-toolchain-grid {
        display: grid;
        gap: var(--space-2);
        grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
      }

      .sd-tool-card {
        display: grid;
        gap: var(--space-1);
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
        min-width: 0;
      }

      .sd-tool-card__head {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .sd-inline-code {
        padding: 2px var(--space-2);
        border-radius: var(--radius-sm);
        background: var(--bg);
        border: 1px solid var(--border);
      }

      .sd-history-list {
        display: grid;
        gap: var(--space-2);
      }

      .sd-history-card {
        display: grid;
        gap: var(--space-2);
        width: 100%;
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-left: 3px solid var(--border-control);
        border-radius: var(--radius-md);
        color: var(--text);
        text-align: left;
        cursor: pointer;
        min-width: 0;
        transition: background-color 120ms ease, border-color 120ms ease;
      }

      .sd-history-card:hover {
        background: var(--surface-hover);
        border-color: var(--border-control);
      }

      .sd-history-card:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: 2px;
      }

      .sd-history-card--running {
        border-left-color: var(--info);
      }

      .sd-history-card--success {
        border-left-color: var(--success);
      }

      .sd-history-card--failed {
        border-left-color: var(--danger);
      }

      .sd-history-card--selected {
        background: var(--accent-subtle);
        border-color: var(--accent);
        border-left-color: var(--accent);
      }

      .sd-history-card__top {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .sd-history-card__text {
        margin: 0;
        color: var(--text);
        display: -webkit-box;
        -webkit-line-clamp: 2;
        -webkit-box-orient: vertical;
        overflow: hidden;
      }

      .sd-history-card__meta {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-3);
      }

      .sd-run-body {
        display: grid;
        gap: var(--space-4);
        min-width: 0;
      }

      .sd-run-meta {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-3);
        padding-bottom: var(--space-2);
        border-bottom: 1px solid var(--border);
      }

      .sd-task-quote {
        display: grid;
        gap: 2px;
        padding: var(--space-2) var(--space-3);
        background: var(--surface-raised);
        border-left: 3px solid var(--accent);
        border-radius: var(--radius-sm);
      }

      .sd-promote-callout {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
        padding: var(--space-3);
        background: var(--success-subtle);
        border: 1px solid var(--border);
        border-left: 4px solid var(--success);
        border-radius: var(--radius-md);
      }

      .sd-promote-callout__text {
        display: grid;
        gap: 2px;
        min-width: 0;
        flex: 1 1 200px;
      }

      .sd-section {
        display: grid;
        gap: var(--space-2);
        min-width: 0;
      }

      .sd-section__head {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .sd-step-empty {
        display: flex;
        align-items: center;
        gap: var(--space-2);
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
      }

      .sd-stepper {
        list-style: none;
        margin: 0;
        padding: 0;
        display: grid;
        gap: var(--space-2);
      }

      .sd-step {
        padding: var(--space-2) var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-left: 3px solid var(--border-control);
        border-radius: var(--radius-sm);
        min-width: 0;
      }

      .sd-step--running {
        border-left-color: var(--info);
        background: var(--info-subtle);
      }

      .sd-step--passed {
        border-left-color: var(--success);
      }

      .sd-step--failed {
        border-left-color: var(--danger);
        background: var(--danger-subtle);
      }

      .sd-step--skipped {
        border-left-color: var(--border);
      }

      .sd-step__row {
        display: flex;
        align-items: flex-start;
        gap: var(--space-2);
        min-width: 0;
      }

      .sd-step__icon {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        width: 20px;
        height: 20px;
        flex-shrink: 0;
        margin-top: 2px;
      }

      .sd-icon--success {
        color: var(--success);
      }

      .sd-icon--danger {
        color: var(--danger);
      }

      .sd-icon--muted {
        color: var(--text-subtle);
      }

      .sd-step__content {
        display: grid;
        gap: var(--space-1);
        flex: 1 1 auto;
        min-width: 0;
      }

      .sd-step__top {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .sd-step__name {
        color: var(--text);
        overflow-wrap: anywhere;
      }

      .sd-step__cmd {
        display: block;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
      }

      .sd-log-wrap {
        display: grid;
        gap: var(--space-1);
      }

      .sd-log-actions {
        display: flex;
        justify-content: flex-end;
      }

      .sd-log-pre {
        margin: 0;
        padding: var(--space-3);
        background: var(--bg);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
        max-height: calc(var(--space-9) * 3.8);
        overflow: auto;
        white-space: pre-wrap;
        word-break: break-word;
        color: var(--text);
      }

      .sd-agent-stream {
        margin: 0;
        padding: var(--space-3);
        background: var(--bg);
        border: 1px solid var(--border);
        border-left: 3px solid var(--accent);
        border-radius: var(--radius-md);
        min-height: calc(var(--space-9) * 1.6);
        max-height: calc(var(--space-9) * 4.5);
        overflow: auto;
        white-space: pre-wrap;
        word-break: break-word;
        color: var(--text);
      }

      .sd-browser-grid {
        display: grid;
        gap: var(--space-2);
        grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
      }

      .sd-browser-card {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-left: 3px solid var(--border-control);
        border-radius: var(--radius-md);
        min-width: 0;
      }

      .sd-browser-card--pass {
        border-left-color: var(--success);
      }

      .sd-browser-card--fail {
        border-left-color: var(--danger);
      }

      .sd-browser-card__head {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .sd-browser-card__scores {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .sd-score-value {
        font-family: var(--font-display);
        font-size: 20px;
        font-weight: 700;
        color: var(--text);
      }

      .sd-browser-card__errors {
        display: flex;
        flex-wrap: wrap;
        gap: var(--space-3);
      }

      .sd-err-ok {
        color: var(--success);
      }

      .sd-err-bad {
        color: var(--danger);
      }

      .sd-ext-link {
        color: var(--accent-text);
        overflow-wrap: anywhere;
      }

      .sd-artifact-box {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
      }
    `,
  ],
})
export class SelfDevComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(SelfDevApiService);
  private readonly dialog = inject(ZDialog);
  private readonly toast = inject(ZToast);
  private readonly destroyRef = inject(DestroyRef);

  readonly viewTabOptions = VIEW_TAB_OPTIONS;
  readonly taskPresets = TASK_PRESETS;
  readonly maxIterationChoices = MAX_ITERATION_CHOICES;

  readonly isMac =
    typeof navigator !== 'undefined' &&
    /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  readonly submitHint = this.isMac ? '⌘+Enter' : 'Strg+Enter';

  // Core data & loading signals
  readonly status = signal<SelfDevStatus | null>(null);
  readonly loading = signal<boolean>(false);
  readonly loadError = signal<string>('');
  readonly activeTab = signal<SelfDevTab>('loop');
  readonly wideRunView = signal<boolean>(false);

  // Selected & live runs
  readonly selectedRunId = signal<string>('');
  readonly detailedRunById = signal<Record<string, SelfDevRun>>({});
  readonly loadingRunDetail = signal<boolean>(false);
  readonly liveAgentStreamByRun = signal<Record<string, string>>({});

  // Tab 1: Auto-loop form signals
  readonly loopTask = signal<string>('');
  readonly selectedPresetId = signal<string>('');
  readonly loopProvider = signal<string>('');
  readonly loopModel = signal<string>('');
  readonly loopMaxIterations = signal<number>(3);
  readonly loopFastVerify = signal<boolean>(true);
  readonly loopWithBrowser = signal<boolean>(true);
  readonly loopAutoPromote = signal<boolean>(false);

  // Tab 2: Promote form signals
  readonly promotePort = signal<string>('3333');
  readonly promoteSkipVerify = signal<boolean>(false);
  readonly promoteNoRestart = signal<boolean>(false);
  readonly promoteWithBrowser = signal<boolean>(false);

  // Action busy flags
  readonly startingAutoLoop = signal<boolean>(false);
  readonly startingDevStack = signal<boolean>(false);
  readonly stoppingDevStack = signal<boolean>(false);
  readonly startingVerifyPreset = signal<VerifyPresetId | null>(null);
  readonly startingPromote = signal<boolean>(false);
  readonly startingRollback = signal<boolean>(false);
  readonly cancelingRun = signal<boolean>(false);

  // Restart countdown signals
  readonly restartBannerRunId = signal<string>('');
  readonly reconnectSecondsLeft = signal<number>(0);

  // Derived signals
  readonly availableProviders = computed(() => {
    const list = this.state.providers();
    const installed = list.filter((p) => p.found);
    return installed.length > 0 ? installed : list;
  });

  readonly effectiveProviderId = computed<string>(() => {
    const chosen = this.loopProvider().trim();
    if (chosen) return chosen;
    return (
      this.state.activeProvider().trim() ||
      this.state.selectedWorkspace()?.defaultProvider?.trim() ||
      ''
    );
  });

  readonly defaultProviderLabel = computed<string>(() => {
    const id =
      this.state.activeProvider().trim() ||
      this.state.selectedWorkspace()?.defaultProvider?.trim() ||
      'Standard';
    const match = this.state.providers().find((p) => p.id === id);
    return match?.name || id;
  });

  readonly selectedProviderModels = computed<ModelOption[]>(() => {
    const id = this.effectiveProviderId();
    const provider = this.state.providers().find((p) => p.id === id);
    return provider?.models ?? [];
  });

  readonly zenitOpsCandidateWorkspace = computed<Workspace | null>(() => {
    const currentId = this.state.selectedWorkspaceIdResolved();
    const list = this.state.workspaces();
    const matchesZenitOps = (ws: Workspace): boolean => {
      const hay = [
        ws.name,
        ws.path,
        ...(ws.layers ?? []).flatMap((l) => [l.name, l.path]),
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes('zenit-ops');
    };
    return list.find((w) => w.id !== currentId && matchesZenitOps(w)) ?? null;
  });

  readonly activeRun = computed<SelfDevRun | null>(() => {
    const s = this.status();
    if (!s?.activeRun) return null;
    return s.activeRun.status === 'RUNNING' ? s.activeRun : null;
  });

  readonly isAnyRunActive = computed<boolean>(() => this.activeRun() !== null);

  readonly allRuns = computed<SelfDevRun[]>(() => {
    const s = this.status();
    if (!s) return [];
    const byId = new Map<string, SelfDevRun>();
    const detailed = this.detailedRunById();

    const add = (run: SelfDevRun | null | undefined): void => {
      if (!run?.id) return;
      const existing = byId.get(run.id);
      const merged = this.preferRicherRun(existing, run);
      const detail = detailed[run.id];
      byId.set(run.id, this.preferRicherRun(merged, detail));
    };

    add(s.activeRun);
    add(s.lastRun);
    for (const r of s.recentRuns ?? []) {
      add(r);
    }

    return Array.from(byId.values()).sort((a, b) => {
      const ta = Date.parse(a.startedAt || '') || 0;
      const tb = Date.parse(b.startedAt || '') || 0;
      return tb - ta;
    });
  });

  readonly displayedRun = computed<SelfDevRun | null>(() => {
    const runs = this.allRuns();
    if (runs.length === 0) return null;
    const targetId = this.selectedRunId().trim();
    if (targetId) {
      const exact = runs.find((r) => r.id === targetId);
      if (exact) return exact;
    }
    const active = this.activeRun();
    if (active) {
      return runs.find((r) => r.id === active.id) ?? active;
    }
    const lastId = this.status()?.lastRun?.id;
    if (lastId) {
      const foundLast = runs.find((r) => r.id === lastId);
      if (foundLast) return foundLast;
    }
    return runs[0];
  });

  readonly readyToPromoteRun = computed<SelfDevRun | null>(() => {
    const current = this.displayedRun();
    if (current?.status === 'READY_TO_PROMOTE') return current;
    const last = this.status()?.lastRun;
    if (last?.status === 'READY_TO_PROMOTE') return last;
    return null;
  });

  readonly restartBannerActive = computed<boolean>(() => {
    const run = this.displayedRun();
    if (run?.restartScheduled) return true;
    const last = this.status()?.lastRun;
    if (last?.restartScheduled) return true;
    return this.restartBannerRunId().length > 0;
  });

  readonly promotePortNumber = computed<number>(() => {
    const parsed = Number.parseInt(this.promotePort(), 10);
    if (Number.isFinite(parsed) && parsed >= 1 && parsed <= 65535) {
      return parsed;
    }
    return this.status()?.prod?.port || 3333;
  });

  readonly canStartAutoLoop = computed<boolean>(
    () =>
      !this.startingAutoLoop() &&
      !this.isAnyRunActive() &&
      this.loopTask().trim().length > 0 &&
      Boolean(this.state.selectedWorkspaceIdResolved()) &&
      Boolean(this.status()?.isZenitOpsRepo),
  );

  private activeWorkspaceId = '';
  private loadSeq = 0;
  private promotePortDirty = false;
  private readonly processedEventIds = new Set<string>();
  private readonly notifiedFinishedRunIds = new Set<string>();
  private reconnectTimer: ReturnType<typeof setInterval> | null = null;
  private fallbackPollTimer: ReturnType<typeof setInterval> | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.stopReconnectTimer();
      this.stopFallbackPoll();
    });

    // Reload status whenever the active workspace changes (with sequence guard).
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (wsId === this.activeWorkspaceId && this.status() !== null) {
          return;
        }
        this.activeWorkspaceId = wsId;
        this.loadSeq += 1;
        this.processedEventIds.clear();
        this.notifiedFinishedRunIds.clear();
        this.promotePortDirty = false;
        this.promoteSkipVerify.set(false);
        this.loopAutoPromote.set(false);
        this.selectedRunId.set('');
        this.detailedRunById.set({});
        this.liveAgentStreamByRun.set({});
        this.restartBannerRunId.set('');
        this.stopReconnectTimer();
        this.stopFallbackPoll();
        this.loadError.set('');

        if (!wsId) {
          this.status.set(null);
          return;
        }

        for (const ev of this.state.activeEvents()) {
          if (ev.id) this.processedEventIds.add(ev.id);
        }
        const latest = this.state.lastEvent();
        if (latest?.id) this.processedEventIds.add(latest.id);

        this.status.set(null);
        void this.loadStatus(wsId, false);
      });
    });

    // React to live self-dev BusEvents in real time.
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const lastEv = this.state.lastEvent();
      const activeEvents = this.state.activeEvents();
      if (!wsId) return;

      untracked(() => {
        if (wsId !== this.activeWorkspaceId) return;

        const candidates: BusEvent[] = [];
        for (const ev of activeEvents) {
          candidates.push(ev);
        }
        if (lastEv && (!lastEv.id || !candidates.some((c) => c.id === lastEv.id))) {
          candidates.push(lastEv);
        }

        for (const ev of candidates) {
          if (ev.id && this.processedEventIds.has(ev.id)) continue;
          if (ev.id) this.processedEventIds.add(ev.id);

          if (ev.workspaceId && ev.workspaceId !== wsId) continue;
          if (ev.data?.['selfDev'] !== true) continue;

          this.handleSelfDevEvent(wsId, ev);
        }

        if (this.processedEventIds.size > 1500) {
          const keep = new Set(activeEvents.map((e) => e.id).filter(Boolean));
          if (lastEv?.id) keep.add(lastEv.id);
          this.processedEventIds.clear();
          for (const id of keep) {
            this.processedEventIds.add(id);
          }
        }
      });
    });

    // Light fallback polling ONLY while a run is active and WS/SSE stream is disconnected.
    effect(() => {
      const running = this.isAnyRunActive();
      const connected = this.state.wsConnected();
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (running && !connected && wsId) {
          this.startFallbackPoll(wsId);
        } else {
          this.stopFallbackPoll();
        }
      });
    });
  }

  setActiveTab(value: string): void {
    if (value === 'loop' || value === 'controls' || value === 'history') {
      this.activeTab.set(value);
    }
  }

  toggleWideRunView(): void {
    this.wideRunView.update((v) => !v);
  }

  switchToWorkspace(ws: Workspace): void {
    this.state.selectWorkspace(ws.id);
    this.toast.info(`Workspace gewechselt zu „${ws.name}“`);
  }

  applyTaskPreset(preset: TaskPreset): void {
    this.selectedPresetId.set(preset.id);
    this.loopTask.set(preset.prompt);
  }

  onLoopTaskChange(value: string): void {
    this.loopTask.set(value);
    const matching = this.taskPresets.find((p) => p.prompt === value);
    this.selectedPresetId.set(matching ? matching.id : '');
  }

  onLoopProviderChange(value: string): void {
    this.loopProvider.set(value);
    this.loopModel.set('');
  }

  setLoopMaxIterations(raw: unknown): void {
    const n = Number.parseInt(String(raw ?? '3'), 10);
    if (Number.isFinite(n)) {
      this.loopMaxIterations.set(Math.min(5, Math.max(1, n)));
    }
  }

  onPromotePortChange(raw: unknown): void {
    this.promotePortDirty = true;
    this.promotePort.set(String(raw ?? ''));
  }

  onTaskKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (this.canStartAutoLoop()) {
        void this.startAutoLoop();
      }
    }
  }

  async refreshStatus(quiet = false): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId) return;
    await this.loadStatus(wsId, quiet);
  }

  private async loadStatus(wsId: string, quiet: boolean): Promise<void> {
    const seq = ++this.loadSeq;
    if (!quiet) {
      this.loading.set(true);
    }
    try {
      const next = await this.api.getStatus(wsId);
      if (seq !== this.loadSeq || wsId !== this.activeWorkspaceId) {
        return;
      }
      this.applyStatusSnapshot(next);
      this.loadError.set('');
    } catch (err: unknown) {
      if (seq !== this.loadSeq || wsId !== this.activeWorkspaceId) {
        return;
      }
      const msg = extractError(err, 'Self-Dev-Status konnte nicht abgerufen werden');
      this.loadError.set(msg);
      if (!quiet) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.loadSeq && !quiet) {
        this.loading.set(false);
      }
    }
  }

  private applyStatusSnapshot(next: SelfDevStatus): void {
    this.status.set(next);

    if (!this.promotePortDirty && next.prod?.port) {
      this.promotePort.set(String(next.prod.port));
    }

    // Seed detailed map with runs carrying full steps so updates preserve details.
    const nextDetailed: Record<string, SelfDevRun> = { ...this.detailedRunById() };
    const candidates = [next.activeRun, next.lastRun, ...(next.recentRuns ?? [])];
    for (const run of candidates) {
      if (run?.id) {
        nextDetailed[run.id] = this.preferRicherRun(nextDetailed[run.id], run);
      }
    }
    this.detailedRunById.set(nextDetailed);

    if (next.activeRun?.status === 'RUNNING') {
      if (!this.selectedRunId()) {
        this.selectedRunId.set(next.activeRun.id);
      }
    } else if (!this.selectedRunId() && next.lastRun?.id) {
      this.selectedRunId.set(next.lastRun.id);
    }

    if (next.lastRun?.restartScheduled && next.lastRun.id !== this.restartBannerRunId()) {
      this.restartBannerRunId.set(next.lastRun.id);
      this.startReconnectTimer();
    }
  }

  private handleSelfDevEvent(wsId: string, ev: BusEvent): void {
    const data = ev.data ?? {};
    const kind = typeof data['kind'] === 'string' ? data['kind'] : '';
    const rawRun = data['run'];

    if (rawRun && typeof rawRun === 'object') {
      const run = rawRun as SelfDevRun;
      if (run.id) {
        this.upsertRun(run);
      }
    }

    if (kind === 'agent_delta' && typeof data['delta'] === 'string' && data['delta'].length > 0) {
      const runId =
        (typeof data['runId'] === 'string' && data['runId']) ||
        ev.runId ||
        this.activeRun()?.id ||
        this.selectedRunId();
      if (runId) {
        this.appendAgentDelta(runId, data['delta']);
      }
    }

    if (kind === 'done') {
      const finishedRun =
        rawRun && typeof rawRun === 'object' ? (rawRun as SelfDevRun) : this.displayedRun();
      if (finishedRun?.id && !this.notifiedFinishedRunIds.has(finishedRun.id)) {
        this.notifiedFinishedRunIds.add(finishedRun.id);
        this.notifyRunFinished(finishedRun);
      }
      if (finishedRun?.restartScheduled) {
        this.restartBannerRunId.set(finishedRun.id);
        this.startReconnectTimer();
      }
      void this.loadStatus(wsId, true);
    }
  }

  private upsertRun(run: SelfDevRun): void {
    const prevActiveId = this.activeRun()?.id ?? '';
    const wasFollowingActive = !this.selectedRunId() || this.selectedRunId() === prevActiveId;

    this.detailedRunById.update((map) => ({
      ...map,
      [run.id]: this.preferRicherRun(map[run.id], run),
    }));

    this.status.update((cur) => {
      if (!cur) return cur;
      const existingRecent = cur.recentRuns ?? [];
      const idx = existingRecent.findIndex((r) => r.id === run.id);
      const nextRecent =
        idx >= 0
          ? existingRecent.map((r, i) => (i === idx ? run : r))
          : [run, ...existingRecent].slice(0, 30);

      const nextActive =
        run.status === 'RUNNING'
          ? run
          : cur.activeRun?.id === run.id
            ? null
            : cur.activeRun;

      const nextLast = run.status !== 'RUNNING' ? run : cur.lastRun;

      return {
        ...cur,
        activeRun: nextActive,
        lastRun: nextLast,
        recentRuns: nextRecent,
      };
    });

    if (run.status === 'RUNNING' && wasFollowingActive) {
      this.selectedRunId.set(run.id);
    } else if (!this.selectedRunId()) {
      this.selectedRunId.set(run.id);
    }
  }

  private appendAgentDelta(runId: string, delta: string): void {
    this.liveAgentStreamByRun.update((map) => {
      const prev = map[runId] ?? '';
      let next = prev + delta;
      if (next.length > MAX_AGENT_STREAM_CHARS) {
        next = next.slice(next.length - MAX_AGENT_STREAM_CHARS);
      }
      return { ...map, [runId]: next };
    });
  }

  private notifyRunFinished(run: SelfDevRun): void {
    const label = this.runKindLabel(run.kind);
    switch (run.status) {
      case 'READY_TO_PROMOTE':
        this.toast.success(`${label} erfolgreich — bereit zum sicheren Promoten`);
        break;
      case 'PASSED':
        this.toast.success(run.summary || `${label} erfolgreich abgeschlossen`);
        break;
      case 'FAILED':
        this.toast.error(run.error || `${label} fehlgeschlagen`);
        break;
      case 'CANCELED':
        this.toast.info(`${label} abgebrochen`);
        break;
      default:
        break;
    }
  }

  async startDevStack(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.startingDevStack()) return;
    this.startingDevStack.set(true);
    try {
      const res = await this.api.startDevStack(wsId);
      if (res.status && wsId === this.activeWorkspaceId) {
        this.applyStatusSnapshot(res.status);
      }
      const started = res.started ?? [];
      this.toast.success(
        started.length > 0
          ? `Dev-Stack gestartet: ${started.join(', ')}`
          : 'Isolierter Dev-Stack (:3334 / :4200) läuft bereits',
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Dev-Stack konnte nicht gestartet werden'));
    } finally {
      this.startingDevStack.set(false);
    }
  }

  async stopDevStack(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.stoppingDevStack()) return;
    this.stoppingDevStack.set(true);
    try {
      const res = await this.api.stopDevStack(wsId);
      if (res.status && wsId === this.activeWorkspaceId) {
        this.applyStatusSnapshot(res.status);
      }
      const stopped = res.stopped ?? [];
      this.toast.info(
        stopped.length > 0
          ? `Dev-Stack gestoppt: ${stopped.join(', ')}`
          : 'Keine laufenden Dev-Stack-Services aktiv',
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Dev-Stack konnte nicht gestoppt werden'));
    } finally {
      this.stoppingDevStack.set(false);
    }
  }

  async startAutoLoop(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const task = this.loopTask().trim();
    if (!wsId || !task || this.startingAutoLoop() || this.isAnyRunActive()) return;

    if (this.loopAutoPromote()) {
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: 'Autonomen Loop mit Auto-Promote starten?',
          body:
            'Wenn alle Compiler-, Test- und Browser-Gates 100 % grün sind, wird die neue Binary automatisch auf :' +
            String(this.status()?.prod?.port || 3333) +
            ' installiert und der Daemon neu gestartet (mit *.prev Backup & automatischem Rollback bei Fehler).',
          confirmLabel: 'Mit Auto-Promote starten',
          cancelLabel: 'Abbrechen',
        }),
      );
      if (!confirmed) return;
    }

    const req: SelfDevAutoLoopRequest = {
      task,
      provider: this.effectiveProviderId() || undefined,
      model: this.loopModel().trim() || undefined,
      maxIterations: this.loopMaxIterations(),
      fastVerify: this.loopFastVerify(),
      withBrowser: this.loopWithBrowser(),
      autoPromote: this.loopAutoPromote(),
      port: this.status()?.prod?.port || 3333,
    };

    this.startingAutoLoop.set(true);
    try {
      const res = await this.api.startAutoImprove(wsId, req);
      if (res.run && wsId === this.activeWorkspaceId) {
        this.liveAgentStreamByRun.update((map) => ({ ...map, [res.run.id]: '' }));
        this.upsertRun(res.run);
        this.selectedRunId.set(res.run.id);
      }
      this.toast.info('Autonomer Self-Improve-Loop gestartet');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Autonomer Loop konnte nicht gestartet werden'));
    } finally {
      this.startingAutoLoop.set(false);
    }
  }

  async startVerify(preset: VerifyPresetId, req: SelfDevVerifyRequest): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.startingVerifyPreset() !== null || this.isAnyRunActive()) return;

    this.startingVerifyPreset.set(preset);
    try {
      const res = await this.api.startVerify(wsId, req);
      if (res.run && wsId === this.activeWorkspaceId) {
        this.upsertRun(res.run);
        this.selectedRunId.set(res.run.id);
      }
      this.toast.info('Verifikation gestartet');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Verifikation konnte nicht gestartet werden'));
    } finally {
      this.startingVerifyPreset.set(null);
    }
  }

  async promoteReadyRun(): Promise<void> {
    await this.confirmAndPromote(true);
  }

  async confirmAndPromote(fromReadyBanner: boolean): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const s = this.status();
    if (!wsId || !s || this.startingPromote() || this.isAnyRunActive()) return;

    const port = fromReadyBanner ? s.prod?.port || 3333 : this.promotePortNumber();
    const skipVerify = fromReadyBanner ? true : this.promoteSkipVerify();
    const noRestart = fromReadyBanner ? false : this.promoteNoRestart();
    const withBrowser = fromReadyBanner ? false : this.promoteWithBrowser();

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Neue Binary sicher auf :${port} promoten?`,
        body: (skipVerify && !fromReadyBanner ? 'Verifikation wird übersprungen. ' : '') + (noRestart
          ? `Die aktuelle Binary wird als *.prev gesichert und die neue Single-Binary ohne automatischen Daemon-Neustart installiert.`
          : `Die aktuelle Binary wird als *.prev gesichert, atomar ersetzt und der Dienst auf :${port} neu gestartet. Bei fehlgeschlagenem /api/health-Check erfolgt ein automatisches Rollback auf *.prev.`),
        confirmLabel: `Auf :${port} promoten`,
        cancelLabel: 'Abbrechen',
      }),
    );
    if (!confirmed) return;

    const req: SelfDevPromoteRequest = {
      targetBinary: s.targetBinary || undefined,
      port,
      skipVerify,
      withBrowser,
      noRestart,
    };

    this.startingPromote.set(true);
    try {
      const res = await this.api.startPromote(wsId, req);
      if (res.run && wsId === this.activeWorkspaceId) {
        this.upsertRun(res.run);
        this.selectedRunId.set(res.run.id);
        if (res.run.restartScheduled) {
          this.restartBannerRunId.set(res.run.id);
          this.startReconnectTimer();
        }
      }
      this.toast.info(`Self-Promote auf :${port} gestartet`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Self-Promote konnte nicht gestartet werden'));
    } finally {
      this.startingPromote.set(false);
    }
  }

  async confirmAndRollback(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const s = this.status();
    if (!wsId || !s?.hasBackup || this.startingRollback() || this.isAnyRunActive()) return;

    const port = this.promotePortNumber();
    const noRestart = this.promoteNoRestart();

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: 'Rollback auf vorherige Binary (*.prev) durchführen?',
        body: `Die gesicherte Backup-Binary (${s.backupBinary || '*.prev'}) wird wiederhergestellt${
          noRestart
            ? ' (ohne automatischen Neustart).'
            : ` und der Dienst auf :${port} neu gestartet.`
        }`,
        confirmLabel: 'Rollback ausführen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.startingRollback.set(true);
    try {
      const res = await this.api.rollback(wsId, {
        targetBinary: s.targetBinary || undefined,
        port,
        noRestart,
      });
      if (res.run && wsId === this.activeWorkspaceId) {
        this.upsertRun(res.run);
        this.selectedRunId.set(res.run.id);
        if (res.run.restartScheduled) {
          this.restartBannerRunId.set(res.run.id);
          this.startReconnectTimer();
        }
      }
      this.toast.info('Rollback auf *.prev ausgelöst');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Rollback konnte nicht ausgeführt werden'));
    } finally {
      this.startingRollback.set(false);
    }
  }

  async cancelActiveRun(): Promise<void> {
    const run = this.activeRun();
    if (!run) return;
    await this.cancelRunById(run.id);
  }

  async cancelRunById(runId: string): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || !runId || this.cancelingRun()) return;

    this.cancelingRun.set(true);
    try {
      const res = await this.api.cancelRun(wsId, runId);
      if (res.run && wsId === this.activeWorkspaceId) {
        this.upsertRun(res.run);
      }
      this.toast.info(res.canceled ? 'Lauf abgebrochen' : 'Abbruch angefordert');
      void this.loadStatus(wsId, true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Lauf konnte nicht abgebrochen werden'));
    } finally {
      this.cancelingRun.set(false);
    }
  }

  focusActiveRun(): void {
    const live = this.activeRun();
    if (live) {
      this.selectedRunId.set(live.id);
    }
  }

  async selectRun(run: SelfDevRun): Promise<void> {
    this.selectedRunId.set(run.id);
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId) return;

    this.loadingRunDetail.set(true);
    try {
      const res = await this.api.getRun(wsId, run.id);
      if (res.run && wsId === this.activeWorkspaceId) {
        this.upsertRun(res.run);
      }
    } catch {
      // Keep cached run snapshot if detail request fails
    } finally {
      this.loadingRunDetail.set(false);
    }
  }

  reloadPage(): void {
    this.stopReconnectTimer();
    if (typeof window !== 'undefined') {
      window.location.reload();
    }
  }

  stopReconnectTimer(): void {
    if (this.reconnectTimer) {
      clearInterval(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.reconnectSecondsLeft.set(0);
  }

  private startReconnectTimer(): void {
    this.stopReconnectTimer();
    this.reconnectSecondsLeft.set(8);
    this.reconnectTimer = setInterval(() => {
      const remaining = this.reconnectSecondsLeft() - 1;
      if (remaining <= 0) {
        this.stopReconnectTimer();
        void this.probeHealthAndRefresh();
      } else {
        this.reconnectSecondsLeft.set(remaining);
      }
    }, 1000);
  }

  private async probeHealthAndRefresh(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId) return;
    try {
      await this.loadStatus(wsId, true);
    } catch {
      // User can still reload manually via the banner action
    }
  }

  private startFallbackPoll(wsId: string): void {
    if (this.fallbackPollTimer) return;
    this.fallbackPollTimer = setInterval(() => {
      if (this.activeWorkspaceId !== wsId || !this.isAnyRunActive()) {
        this.stopFallbackPoll();
        return;
      }
      void this.loadStatus(wsId, true);
    }, 4000);
  }

  private stopFallbackPoll(): void {
    if (this.fallbackPollTimer) {
      clearInterval(this.fallbackPollTimer);
      this.fallbackPollTimer = null;
    }
  }

  private preferRicherRun(a?: SelfDevRun, b?: SelfDevRun): SelfDevRun {
    if (!a) return b as SelfDevRun;
    if (!b) return a;
    // Prefer terminal status over RUNNING when both refer to the same run.
    if (a.status === 'RUNNING' && b.status !== 'RUNNING') return b;
    if (b.status === 'RUNNING' && a.status !== 'RUNNING') return a;

    const stepsA = a.steps?.length ?? 0;
    const stepsB = b.steps?.length ?? 0;
    if (stepsB > stepsA) return b;
    if (stepsA > stepsB) return a;

    const outA = (a.steps ?? []).reduce((n, st) => n + (st.output?.length ?? 0), 0) + (a.agentOutput?.length ?? 0);
    const outB = (b.steps ?? []).reduce((n, st) => n + (st.output?.length ?? 0), 0) + (b.agentOutput?.length ?? 0);
    return outB >= outA ? b : a;
  }

  async copyText(text: string, successMessage: string): Promise<void> {
    if (!text) return;
    try {
      if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        this.toast.success(successMessage);
        return;
      }
    } catch {
      // ignore clipboard errors
    }
    this.toast.warning('Zwischenablage im Browser nicht verfügbar');
  }

  // Presentation helpers
  formatVersion(version?: string): string {
    const clean = (version ?? '').trim();
    if (!clean) return '–';
    return clean.startsWith('v') ? clean : `v${clean}`;
  }

  changedFilesCount(s: SelfDevStatus): number {
    if (Array.isArray(s.changedFiles)) {
      return s.changedFiles.length;
    }
    return typeof s.changedFiles === 'number' ? s.changedFiles : 0;
  }

  gitMetricSub(s: SelfDevStatus): string {
    const branch = s.gitBranch || 'detached';
    const commit = s.gitCommit ? ` (${s.gitCommit.slice(0, 7)})` : '';
    const count = this.changedFilesCount(s);
    const state = s.gitDirty
      ? `${count} ${count === 1 ? 'Datei geändert' : 'Dateien geändert'}`
      : 'sauber';
    return `${branch}${commit} · ${state}`;
  }

  isDevStackAnyRunning(s: SelfDevStatus): boolean {
    return Boolean(s.devStack.backendRunning || s.devStack.frontendRunning);
  }

  devBackendUrl(s: SelfDevStatus): string {
    return s.devStack.backendUrl || 'http://127.0.0.1:3334';
  }

  devFrontendUrl(s: SelfDevStatus): string {
    return s.devStack.frontendUrl || 'http://127.0.0.1:4200';
  }

  devStackMetricValue(s: SelfDevStatus): string {
    const up =
      (s.devStack.backendRunning ? 1 : 0) + (s.devStack.frontendRunning ? 1 : 0);
    if (up === 2 && s.devStack.backendHealthy && s.devStack.frontendHealthy) {
      return 'Online (2/2)';
    }
    if (up === 2) return 'Startet (2/2)';
    if (up === 1) return 'Teilweise (1/2)';
    return 'Gestoppt';
  }

  devStackMetricSub(s: SelfDevStatus): string {
    const be = s.devStack.backendHealthy
      ? 'gesund'
      : s.devStack.backendRunning
        ? 'läuft'
        : 'aus';
    const fe = s.devStack.frontendHealthy
      ? 'gesund'
      : s.devStack.frontendRunning
        ? 'läuft'
        : 'aus';
    return `:3334 ${be} · :4200 ${fe}`;
  }

  lastRunMetricValue(): string {
    const run = this.activeRun() ?? this.status()?.lastRun ?? null;
    if (!run) return 'Ausstehend';
    const steps = run.steps ?? [];
    if (steps.length > 0) {
      const passed = steps.filter((st) => st.status === 'passed').length;
      return `${passed}/${steps.length} Gates`;
    }
    return this.runStatusLabel(run.status);
  }

  lastRunMetricSub(): string {
    const run = this.activeRun() ?? this.status()?.lastRun ?? null;
    if (!run) return 'Noch keine Verifikation ausgeführt';
    const parts = [this.runKindLabel(run.kind), this.runStatusLabel(run.status)];
    if (run.durationSec && run.durationSec > 0) {
      parts.push(this.formatDuration(run.durationSec));
    }
    return parts.join(' · ');
  }

  prodMetricSub(s: SelfDevStatus): string {
    const port = s.prod?.port || 3333;
    const state = s.prod?.healthy ? 'gesund' : s.prod?.running ? 'läuft' : 'inaktiv';
    const backup = s.hasBackup ? '*.prev vorhanden' : 'noch kein *.prev';
    return `:${port} ${state} · ${backup}`;
  }

  serviceBadgeStatus(running: boolean, healthy: boolean): ZBadgeStatus {
    if (healthy) return 'success';
    if (running) return 'warning';
    return 'neutral';
  }

  serviceBadgeLabel(running: boolean, healthy: boolean): string {
    if (healthy) return 'Gesund';
    if (running) return 'Läuft';
    return 'Gestoppt';
  }

  runPanelTitle(run: SelfDevRun): string {
    const kind = this.runKindLabel(run.kind);
    return run.status === 'RUNNING' ? `Live-Lauf: ${kind}` : `Lauf-Details: ${kind}`;
  }

  runKindLabel(kind: SelfDevRunKind): string {
    switch (kind) {
      case 'auto-loop':
        return 'Autonomer Loop';
      case 'verify':
        return 'Verifikation';
      case 'promote':
        return 'Self-Promote';
      case 'rollback':
        return 'Rollback';
      default:
        return kind;
    }
  }

  runStatusLabel(status: SelfDevRunStatus): string {
    switch (status) {
      case 'RUNNING':
        return 'Läuft';
      case 'PASSED':
        return 'Bestanden';
      case 'READY_TO_PROMOTE':
        return 'Bereit für Promote';
      case 'FAILED':
        return 'Fehlgeschlagen';
      case 'CANCELED':
        return 'Abgebrochen';
      default:
        return status;
    }
  }

  runStatusBadge(status: SelfDevRunStatus): ZBadgeStatus {
    switch (status) {
      case 'RUNNING':
        return 'info';
      case 'PASSED':
      case 'READY_TO_PROMOTE':
        return 'success';
      case 'FAILED':
        return 'danger';
      case 'CANCELED':
        return 'warning';
      default:
        return 'neutral';
    }
  }

  phaseLabel(phase: SelfDevStepPhase): string {
    switch (phase) {
      case 'agent':
        return 'Agent';
      case 'verify':
        return 'Verify';
      case 'browser':
        return 'Browser';
      case 'promote':
        return 'Promote';
      case 'rollback':
        return 'Rollback';
      default:
        return phase;
    }
  }

  phaseBadgeStatus(phase: SelfDevStepPhase): ZBadgeStatus {
    switch (phase) {
      case 'agent':
        return 'info';
      case 'browser':
        return 'info';
      case 'promote':
        return 'success';
      case 'rollback':
        return 'warning';
      case 'verify':
      default:
        return 'neutral';
    }
  }

  stepStatusIcon(status: SelfDevStepStatus): string {
    switch (status) {
      case 'passed':
        return 'check_circle';
      case 'failed':
        return 'cancel';
      case 'skipped':
        return 'skip_next';
      case 'pending':
      default:
        return 'schedule';
    }
  }

  stepStatusIconClass(status: SelfDevStepStatus): string {
    switch (status) {
      case 'passed':
        return 'sd-icon--success';
      case 'failed':
        return 'sd-icon--danger';
      default:
        return 'sd-icon--muted';
    }
  }

  stepTrackKey(step: SelfDevStep, index: number): string {
    return step.id ? `${step.id}:${step.iteration ?? 0}:${index}` : `step:${index}`;
  }

  formatStepRatio(run: SelfDevRun): string {
    const steps = run.steps ?? [];
    if (steps.length === 0) return '0/0';
    const passed = steps.filter((st) => st.status === 'passed').length;
    return `${passed}/${steps.length}`;
  }

  effectiveAgentOutput(run: SelfDevRun): string {
    const live = this.liveAgentStreamByRun()[run.id] ?? '';
    const stored = run.agentOutput ?? '';
    return live.length >= stored.length ? live : stored;
  }

  isAgentStepRunning(run: SelfDevRun): boolean {
    if (run.status !== 'RUNNING') return false;
    return (run.steps ?? []).some((st) => st.phase === 'agent' && st.status === 'running');
  }

  shouldShowAgentStream(run: SelfDevRun): boolean {
    return (
      this.effectiveAgentOutput(run).trim().length > 0 ||
      this.isAgentStepRunning(run)
    );
  }

  gradeBadgeStatus(grade: string, passed: boolean): ZBadgeStatus {
    if (!passed) return 'danger';
    const g = (grade || '').trim().toUpperCase();
    if (g.startsWith('A') || g.startsWith('B')) return 'success';
    if (g.startsWith('C')) return 'warning';
    return 'danger';
  }

  browserAvgScoreLabel(results: SelfDevBrowserSummary[]): string {
    if (results.length === 0) return '–';
    const avg = Math.round(
      results.reduce((sum, item) => sum + (item.score || 0), 0) / results.length,
    );
    const passed = results.filter((r) => r.passed).length;
    return `Ø ${avg}/100 (${passed}/${results.length} grün)`;
  }

  lineCountLabel(text: string): string {
    const lines = text.split('\n').length;
    return lines === 1 ? '1 Zeile' : `${lines} Zeilen`;
  }

  shortId(id: string): string {
    if (!id) return '–';
    return id.length > 14 ? id.slice(0, 14) : id;
  }

  formatDuration(sec?: number): string {
    if (sec === undefined || sec === null || !Number.isFinite(sec) || sec <= 0) {
      return '–';
    }
    if (sec < 60) {
      return `${sec.toFixed(sec < 10 ? 1 : 0).replace('.', ',')} s`;
    }
    const mins = Math.floor(sec / 60);
    const rem = Math.round(sec % 60);
    return `${mins} m ${rem} s`;
  }

  formatLogTail(logTail?: string[] | string | null): string {
    if (!logTail) return '';
    return Array.isArray(logTail) ? logTail.join('\n') : String(logTail);
  }

  logTailLineCount(logTail?: string[] | string | null): number {
    if (!logTail) return 0;
    if (Array.isArray(logTail)) return logTail.length;
    const trimmed = String(logTail).trim();
    return trimmed ? trimmed.split('\n').length : 0;
  }

  formatTimestamp(iso?: string): string {
    if (!iso) return '–';
    const ts = Date.parse(iso);
    if (!Number.isFinite(ts)) return iso;
    try {
      return new Intl.DateTimeFormat('de-DE', {
        day: '2-digit',
        month: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
      }).format(new Date(ts));
    } catch {
      return iso;
    }
  }
}
