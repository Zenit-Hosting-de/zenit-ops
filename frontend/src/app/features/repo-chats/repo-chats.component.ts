import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZDialog,
  ZDisclosure,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZInput,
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
import { ApiService } from '../../core/api.service';
import {
  BusEvent,
  ModelOption,
  RepoChatMessage,
  RepoChatQuestion,
  RepoChatQuestionAnswer,
  RepoChatQuestionOption,
  RepoChatSession,
  RepoChatTerminalResult,
  RepoChatToolCall,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';

type RepoChatViewMode = 'split' | 'focus';

interface QuestionDraft {
  selectedLabels: string[];
  customText: string;
}

interface PreparedBatchAnswerItem {
  layerId: string;
  repoName: string;
  answers: RepoChatQuestionAnswer[];
}

const VIEW_MODE_STORAGE_KEY = 'zenit.repoChats.viewMode.v1';

const VIEW_MODE_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'split', label: 'Split-Ansicht' },
  { value: 'focus', label: 'Einzel-Fokus' },
];

const ROLE_LABELS: Readonly<Record<string, string>> = {
  backend: 'Backend',
  frontend: 'Frontend',
  daemon: 'Daemon',
  agent: 'Daemon',
  'ui-lib': 'UI-Lib',
  uilib: 'UI-Lib',
  library: 'UI-Lib',
  lib: 'UI-Lib',
  shared: 'Shared',
  cli: 'CLI',
  worker: 'Worker',
  infra: 'Infra',
  devops: 'DevOps',
  mobile: 'Mobile',
  docs: 'Docs',
  orchestrator: 'Steuerer',
  steuerer: 'Steuerer',
  hub: 'Steuerer',
  root: 'Workspace',
};

@Component({
  selector: 'app-repo-chats',
  standalone: true,
  imports: [
    NgTemplateOutlet,
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZIcon,
    ZInput,
    ZSelect,
    ZSegment,
    ZSkeleton,
    ZSpinner,
    ZDisclosure,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Repo-Chats"
      sub="Persistente KI-Chats pro Repository — direkt im Browser oder im lokalen Terminal fortsetzen"
    >
      @if (sessions().length > 1) {
        <z-segment
          [options]="viewModeOptions"
          [value]="viewMode()"
          (valueChange)="setViewMode($event)"
          ariaLabel="Ansichtsmodus der Repo-Chats"
        />
      }

      @if (state.selectedWorkspace()) {
        @if (sessions().length > 1) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="openingAllTerminals()"
            [disabled]="sessions().length === 0 || openingAllTerminals()"
            (click)="openAllInTerminals()"
            title="Ausgewählte (oder alle Code-)Repos direkt im lokalen Terminal öffnen"
          >
            <z-icon name="terminal" size="sm" />
            Alle im Terminal öffnen
          </button>
        }

        @if (runningCount() > 0) {
          <button
            zBtn="danger"
            size="sm"
            type="button"
            [loading]="stoppingAll()"
            (click)="stopAll()"
            title="Alle laufenden Repo-Chats sofort stoppen"
          >
            <z-icon name="stop_circle" size="sm" />
            Alle stoppen ({{ runningCount() }})
          </button>
        }

        <button
          zBtn="ghost"
          size="sm"
          type="button"
          [loading]="loading()"
          (click)="refresh()"
          title="Repo-Chats aktualisieren"
        >
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Kein Workspace ausgewählt">
        Wähle oben einen Workspace aus oder richte zuerst ein Projekt mit Repositories ein, um direkt pro Repo zu chatten.
        <a zBtn="secondary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
      </z-empty-state>
    } @else {
      @if (loadError()) {
        <z-alert status="danger" title="Repo-Chats konnten nicht geladen werden" icon="error">
          {{ loadError() }}
          <button zAlertAction zBtn="secondary" size="sm" type="button" (click)="refresh()">
            Erneut versuchen
          </button>
        </z-alert>
      }

      @if (terminalFallbackResults().length > 0) {
        <section class="rc-fallback-banner" role="region" aria-label="Kopierbare Terminal-Befehle">
          <div class="rc-fallback-banner__head">
            <div class="rc-fallback-banner__lead">
              <z-icon name="terminal" size="sm" />
              <span class="title-sm">Terminal-Befehle zum direkten Fortsetzen</span>
              <z-badge status="info">{{ terminalFallbackResults().length }}</z-badge>
            </div>
            <button
              zBtn="ghost"
              size="sm"
              [iconOnly]="true"
              type="button"
              aria-label="Hinweis schließen"
              (click)="dismissTerminalFallbacks()"
            >
              <z-icon name="close" size="sm" />
            </button>
          </div>
          <p class="caption rc-muted">
            Kein lokales Terminal-Fenster automatisch startbar — Befehl wurde in die Zwischenablage kopiert oder kann hier pro Repo direkt kopiert werden:
          </p>
          <div class="rc-fallback-list">
            @for (item of terminalFallbackResults(); track item.layerId) {
              <div class="rc-fallback-row">
                <div class="rc-fallback-row__info">
                  <span class="body-sm rc-strong">{{ item.repoName }}</span>
                  @if (item.error) {
                    <span class="caption rc-muted">{{ item.error }}</span>
                  }
                  <code class="rc-cmd-code mono-sm">{{ item.command }}</code>
                </div>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="copyText(item.command, 'Befehl für „' + item.repoName + '“ kopiert')"
                >
                  <z-icon name="content_copy" size="sm" />
                  Kopieren
                </button>
              </div>
            }
          </div>
        </section>
      }

      @if (loading() && sessions().length === 0) {
        <z-panel title="Repo-Chats werden geladen" [busy]="true">
          <div class="rc-skeleton-stack">
            <z-skeleton width="42%" />
            <z-skeleton width="100%" />
            <div class="rc-split-grid">
              <div class="rc-skeleton-card">
                <z-skeleton width="55%" />
                <z-skeleton width="100%" />
                <z-skeleton width="85%" />
                <z-skeleton width="70%" />
              </div>
              <div class="rc-skeleton-card">
                <z-skeleton width="50%" />
                <z-skeleton width="100%" />
                <z-skeleton width="80%" />
                <z-skeleton width="65%" />
              </div>
            </div>
          </div>
        </z-panel>
      } @else if (sessions().length === 0 && !loadError()) {
        <z-empty-state title="Noch keine Repositories in diesem Workspace">
          Füge im Workspace-Setup mindestens ein Repository oder Layer hinzu, damit für jedes Repo ein eigener persistenter Chat bereitsteht.
          <a zBtn="secondary" routerLink="/repos" zEmptyAction>Workspaces &amp; Repos öffnen</a>
        </z-empty-state>
      } @else {
        @if (sessions().length > 1) {
          <!-- Top Multi-Repo Broadcast Composer (only shown when multiple repos exist) -->
          <z-panel title="An mehrere Repos gleichzeitig schreiben" [headingLevel]="2">
          <div class="z-cluster" zPanelActions>
            <z-badge [status]="selectedLayerIds().length > 0 ? 'info' : 'neutral'">
              {{ selectedLayerIds().length }} / {{ sessions().length }} ausgewählt
            </z-badge>
            <button zBtn="ghost" size="sm" type="button" (click)="selectCodeRepos()">
              Alle Code-Repos
            </button>
            @if (hasReadOnlyRepo()) {
              <button zBtn="ghost" size="sm" type="button" (click)="selectAllRepos()">
                Alle inkl. Steuerer
              </button>
            }
            <button
              zBtn="ghost"
              size="sm"
              type="button"
              [disabled]="selectedLayerIds().length === 0"
              (click)="clearSelection()"
            >
              Auswahl leeren
            </button>
          </div>

          <div class="rc-composer">
            <div class="rc-chip-row" role="group" aria-label="Ziel-Repositories für die Nachricht">
              @for (s of sessions(); track s.layerId) {
                <button
                  type="button"
                  class="rc-repo-chip"
                  [class.rc-repo-chip--selected]="isLayerSelected(s.layerId)"
                  [class.rc-repo-chip--running]="s.status === 'RUNNING'"
                  [class.rc-repo-chip--readonly]="s.readOnly"
                  [attr.aria-pressed]="isLayerSelected(s.layerId)"
                  [attr.aria-label]="repoChipAriaLabel(s)"
                  (click)="toggleLayerSelection(s.layerId)"
                >
                  <span class="rc-repo-chip__check" aria-hidden="true">
                    @if (isLayerSelected(s.layerId)) {
                      <z-icon name="check" size="sm" />
                    }
                  </span>
                  @if (s.status === 'RUNNING') {
                    <span class="rc-live-dot rc-live-dot--running" aria-hidden="true" title="Chat läuft"></span>
                  } @else if (s.status === 'ERROR') {
                    <span class="rc-live-dot rc-live-dot--error" aria-hidden="true" title="Fehler"></span>
                  } @else if (pendingQuestionsFor(s).length > 0) {
                    <span
                      class="rc-live-dot rc-live-dot--questions"
                      aria-hidden="true"
                      [title]="pendingQuestionsFor(s).length + ' offene Rückfrage(n)'"
                    ></span>
                  }
                  <span class="rc-repo-chip__name body-sm">{{ s.repoName }}</span>
                  <span class="rc-repo-chip__role caption">{{ roleLabel(s) }}</span>
                  @if (pendingQuestionsFor(s).length > 0 && s.status !== 'RUNNING') {
                    <span
                      class="rc-repo-chip__qcount mono-sm"
                      [title]="pendingQuestionsFor(s).length + ' offene Rückfrage(n)'"
                    >
                      ?{{ pendingQuestionsFor(s).length }}
                    </span>
                  }
                  @if (s.messages.length > 0) {
                    <span class="rc-repo-chip__count mono-sm">{{ s.messages.length }}</span>
                  }
                </button>
              }
            </div>

            <textarea
              #broadcastInput
              zInput
              rows="3"
              class="rc-composer__textarea"
              aria-label="Nachricht an ausgewählte Repositories"
              [placeholder]="
                'Nachricht eingeben — wird direkt in jeden ausgewählten Repo-Chat geschrieben… (' +
                submitHint +
                ' zum Senden)'
              "
              [ngModel]="broadcastText()"
              (ngModelChange)="broadcastText.set($event)"
              (keydown)="onBroadcastKeydown($event)"
            ></textarea>

            <div class="rc-composer__footer">
              <div class="rc-composer__options">
                <z-select size="sm" class="rc-select-compact">
                  <select
                    aria-label="Provider für Repo-Chats"
                    [ngModel]="selectedProvider()"
                    (ngModelChange)="onProviderOverrideChange($event)"
                  >
                    <option value="">Workspace-Standard ({{ defaultProviderLabel() }})</option>
                    @for (p of availableProviders(); track p.id) {
                      <option [value]="p.id">
                        {{ p.found ? '✓ ' : '✗ ' }}{{ p.name || p.id }}
                      </option>
                    }
                  </select>
                </z-select>

                @if (selectedProviderModels().length > 0) {
                  <z-select size="sm" class="rc-select-compact">
                    <select
                      aria-label="Modell (optional)"
                      [ngModel]="selectedModel()"
                      (ngModelChange)="selectedModel.set($event)"
                    >
                      <option value="">Standard-Modell</option>
                      @for (m of selectedProviderModels(); track m.id) {
                        <option [value]="m.id">{{ m.label || m.id }}</option>
                      }
                    </select>
                  </z-select>
                } @else {
                  <input
                    zInput
                    size="sm"
                    class="rc-model-input"
                    aria-label="Modell (optional)"
                    placeholder="Modell (optional)"
                    [ngModel]="selectedModel()"
                    (ngModelChange)="selectedModel.set($event)"
                  />
                }
              </div>

              <div class="rc-composer__submit">
                <span class="caption rc-subtle mono-sm">{{ submitHint }}</span>
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="sendingBroadcast()"
                  [disabled]="!canSendBroadcast()"
                  (click)="sendBroadcast()"
                >
                  <z-icon name="send" size="sm" />
                  An {{ selectedLayerIds().length }}
                  {{ selectedLayerIds().length === 1 ? 'Repo' : 'Repos' }} senden
                </button>
              </div>
            </div>
          </div>
        </z-panel>
        } @else {
          <!-- Compact Single-Repo Provider & Model Bar -->
          <div class="rc-single-toolbar">
            <span class="caption z-muted">KI-Konfiguration</span>
            <div class="rc-composer__options">
              <z-select size="sm" class="rc-select-compact">
                <select
                  aria-label="Provider für Repo-Chat"
                  [ngModel]="selectedProvider()"
                  (ngModelChange)="onProviderOverrideChange($event)"
                >
                  <option value="">Workspace-Standard ({{ defaultProviderLabel() }})</option>
                  @for (p of availableProviders(); track p.id) {
                    <option [value]="p.id">
                      {{ p.found ? '✓ ' : '✗ ' }}{{ p.name || p.id }}
                    </option>
                  }
                </select>
              </z-select>

              @if (selectedProviderModels().length > 0) {
                <z-select size="sm" class="rc-select-compact">
                  <select
                    aria-label="Modell (optional)"
                    [ngModel]="selectedModel()"
                    (ngModelChange)="selectedModel.set($event)"
                  >
                    <option value="">Standard-Modell</option>
                    @for (m of selectedProviderModels(); track m.id) {
                      <option [value]="m.id">{{ m.label || m.id }}</option>
                    }
                  </select>
                </z-select>
              } @else {
                <input
                  zInput
                  size="sm"
                  class="rc-model-input"
                  aria-label="Modell (optional)"
                  placeholder="Modell (optional)"
                  [ngModel]="selectedModel()"
                  (ngModelChange)="selectedModel.set($event)"
                />
              }
            </div>
          </div>
        }

        <!-- Consolidated Pending Questions Panel across all Repos -->
        @if (totalPendingQuestions() > 0) {
          <section
            class="rc-qa-hub"
            role="region"
            aria-label="Offene Rückfragen aus deinen Repos"
          >
            <header class="rc-qa-hub__header">
              <div class="rc-qa-hub__lead">
                <z-icon name="help_outline" size="sm" class="rc-qa-hub__icon" />
                <h2 class="title-sm rc-qa-hub__title">
                  Offene Rückfragen aus deinen Repos ({{ totalPendingQuestions() }})
                </h2>
                <z-badge status="warning" [dot]="true">
                  {{ totalPendingQuestions() }}
                  {{ totalPendingQuestions() === 1 ? 'offene Frage' : 'offene Fragen' }}
                  in {{ sessionsWithPendingQuestions().length }}
                  {{ sessionsWithPendingQuestions().length === 1 ? 'Repo' : 'Repos' }}
                </z-badge>
              </div>

              <div class="rc-qa-hub__actions">
                @if (hasAnyRecommendedOption()) {
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [disabled]="submittingBatchAnswers()"
                    (click)="selectAllRecommended()"
                    title="Alle empfohlenen Antwortoptionen vorauswählen"
                  >
                    <z-icon name="auto_awesome" size="sm" />
                    Empfohlene wählen
                  </button>
                }
                @if (preparedBatchItems().length > 0) {
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="submittingBatchAnswers()"
                    [disabled]="!canSubmitBatchAnswers()"
                    (click)="submitBatchAnswers()"
                  >
                    <z-icon name="send" size="sm" />
                    Alle vorbereiteten Antworten senden ({{ preparedBatchItems().length }}
                    {{ preparedBatchItems().length === 1 ? 'Repo' : 'Repos' }})
                  </button>
                }
              </div>
            </header>

            <div
              class="rc-qa-hub__grid"
              [class.rc-qa-hub__grid--single]="sessionsWithPendingQuestions().length === 1"
            >
              @for (qSession of sessionsWithPendingQuestions(); track qSession.layerId) {
                <article class="rc-qa-repo-card">
                  <div class="rc-qa-repo-card__head">
                    <div class="rc-qa-repo-card__title-group">
                      <span class="title-sm rc-qa-repo-card__name">{{ qSession.repoName }}</span>
                      <z-badge status="neutral">{{ roleLabel(qSession) }}</z-badge>
                      <z-badge status="warning">
                        {{ pendingQuestionsFor(qSession).length }}
                        {{ pendingQuestionsFor(qSession).length === 1 ? 'Frage' : 'Fragen' }}
                      </z-badge>
                    </div>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="openRepoChatFromQuestions(qSession.layerId)"
                      [title]="qSession.repoName + ' im Chat öffnen'"
                    >
                      <z-icon name="forum" size="sm" />
                      Im Chat öffnen
                    </button>
                  </div>

                  <ng-container
                    [ngTemplateOutlet]="questionListTpl"
                    [ngTemplateOutletContext]="{ $implicit: qSession, compact: false }"
                  />

                  <footer class="rc-qa-repo-card__foot">
                    <span class="caption rc-muted">
                      @if (answeredCountForLayer(qSession) > 0) {
                        {{ answeredCountForLayer(qSession) }} / {{ pendingQuestionsFor(qSession).length }} vorbereitet
                      } @else {
                        Option anklicken oder eigene Antwort tippen
                      }
                    </span>
                    <div class="rc-qa-repo-card__foot-actions">
                      @if (answeredCountForLayer(qSession) > 0) {
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="isAnsweringLayer(qSession.layerId) || submittingBatchAnswers()"
                          (click)="clearQuestionDraftsForLayer(qSession.layerId)"
                        >
                          Auswahl leeren
                        </button>
                      }
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        [loading]="isAnsweringLayer(qSession.layerId)"
                        [disabled]="!canSubmitLayerAnswers(qSession)"
                        (click)="submitLayerAnswers(qSession)"
                      >
                        <z-icon name="send" size="sm" />
                        {{ pendingQuestionsFor(qSession).length === 1 ? 'Antwort' : 'Antworten' }}
                        an {{ qSession.repoName }} senden
                      </button>
                    </div>
                  </footer>
                </article>
              }
            </div>
          </section>
        }

        <!-- Chat Views -->
        @if (viewMode() === 'split') {
          <div
            class="rc-split-grid"
            [class.rc-split-grid--single]="sessions().length === 1"
          >
            @for (session of sessions(); track session.layerId) {
              <ng-container
                [ngTemplateOutlet]="chatCardTpl"
                [ngTemplateOutletContext]="{ $implicit: session, focused: false }"
              />
            }
          </div>
        } @else {
          <div class="rc-focus-wrap">
            <nav class="rc-focus-tabs" role="tablist" aria-label="Repository-Chats">
              @for (s of sessions(); track s.layerId; let idx = $index) {
                <button
                  type="button"
                  role="tab"
                  [id]="'rc-tab-' + s.layerId"
                  [attr.aria-controls]="'rc-panel-' + s.layerId"
                  class="rc-focus-tab"
                  [class.rc-focus-tab--active]="focusedSession()?.layerId === s.layerId"
                  [attr.aria-selected]="focusedSession()?.layerId === s.layerId"
                  [tabindex]="focusedSession()?.layerId === s.layerId ? 0 : -1"
                  (click)="selectFocusedLayer(s.layerId)"
                  (keydown)="onFocusTabKeydown($event, idx)"
                >
                  @if (s.status === 'RUNNING') {
                    <span class="rc-live-dot rc-live-dot--running" aria-hidden="true" title="RUNNING"></span>
                  } @else if (pendingQuestionsFor(s).length > 0) {
                    <span class="rc-live-dot rc-live-dot--questions" aria-hidden="true" title="Offene Rückfragen"></span>
                  } @else if (s.providerSessionId) {
                    <span class="rc-live-dot rc-live-dot--session" aria-hidden="true" title="Session fortsetzbar"></span>
                  }
                  <span class="body-sm rc-focus-tab__name">{{ s.repoName }}</span>
                  <span class="caption rc-muted">{{ roleLabel(s) }}</span>
                  @if (s.status === 'RUNNING') {
                    <z-badge status="info" [dot]="true">RUNNING</z-badge>
                  } @else if (s.status === 'ERROR') {
                    <z-badge status="danger" [dot]="true">ERROR</z-badge>
                  } @else if (pendingQuestionsFor(s).length > 0) {
                    <z-badge status="warning" [dot]="true">
                      {{ pendingQuestionsFor(s).length }}
                      {{ pendingQuestionsFor(s).length === 1 ? 'Frage' : 'Fragen' }}
                    </z-badge>
                  }
                  <span class="rc-focus-tab__count mono-sm">{{ s.messages.length }}</span>
                </button>
              }
            </nav>

            @if (focusedSession(); as activeSession) {
              <ng-container
                [ngTemplateOutlet]="chatCardTpl"
                [ngTemplateOutletContext]="{ $implicit: activeSession, focused: true }"
              />
            }
          </div>
        }
      }
    }

    <!-- Shared Interactive Question List Template (used in Top Hub & Inline Chat Card) -->
    <ng-template #questionListTpl let-session let-compact="compact">
      <div class="rc-q-list" [class.rc-q-list--compact]="compact">
        @for (q of pendingQuestionsFor(session); track q.id; let qIdx = $index) {
          <div
            class="rc-q-item"
            [class.rc-q-item--answered]="hasQuestionDraft(session.layerId, q.id)"
          >
            <div class="rc-q-item__head">
              <div class="rc-q-item__meta">
                @if (pendingQuestionsFor(session).length > 1) {
                  <span class="rc-q-item__num mono-sm">{{ qIdx + 1 }}.</span>
                }
                @if (q.header) {
                  <z-badge status="neutral">{{ q.header }}</z-badge>
                }
                <z-badge [status]="q.source === 'tool' ? 'info' : 'neutral'">
                  {{ questionSourceLabel(q.source) }}
                </z-badge>
                @if (q.multiSelect) {
                  <z-badge status="info">Mehrfachauswahl</z-badge>
                }
              </div>
              <p class="rc-q-item__prompt body-sm rc-strong">{{ q.question }}</p>
            </div>

            @if (q.options.length > 0) {
              <div
                class="rc-q-options"
                [class.rc-q-options--compact]="compact"
                role="group"
                [attr.aria-label]="'Antwortoptionen für: ' + q.question"
              >
                @for (opt of q.options; track opt.id || opt.label) {
                  <button
                    type="button"
                    class="rc-q-option"
                    [class.rc-q-option--selected]="isOptionSelected(session.layerId, q.id, opt.label)"
                    [class.rc-q-option--recommended]="!!opt.recommended"
                    [attr.aria-pressed]="isOptionSelected(session.layerId, q.id, opt.label)"
                    [disabled]="isAnsweringLayer(session.layerId) || submittingBatchAnswers()"
                    (click)="toggleQuestionOption(session.layerId, q, opt)"
                  >
                    <span
                      class="rc-q-option__indicator"
                      [class.rc-q-option__indicator--multi]="!!q.multiSelect"
                      aria-hidden="true"
                    >
                      @if (isOptionSelected(session.layerId, q.id, opt.label)) {
                        <z-icon name="check" size="sm" />
                      }
                    </span>
                    <span class="rc-q-option__content">
                      <span class="rc-q-option__title-row">
                        <span class="body-sm rc-q-option__label">{{ opt.label }}</span>
                        @if (opt.recommended) {
                          <z-badge status="success">Empfohlen</z-badge>
                        }
                      </span>
                      @if (opt.description) {
                        <span class="caption rc-q-option__desc">{{ opt.description }}</span>
                      }
                    </span>
                  </button>
                }
              </div>
            }

            <div class="rc-q-custom">
              <input
                zInput
                size="sm"
                type="text"
                class="rc-q-custom__input"
                [attr.aria-label]="'Eigene Antwort zu: ' + q.question"
                [placeholder]="
                  q.options.length > 0
                    ? 'Eigene Antwort schreiben… (Enter sendet sofort)'
                    : 'Antwort schreiben… (Enter sendet sofort)'
                "
                [disabled]="isAnsweringLayer(session.layerId) || submittingBatchAnswers()"
                [ngModel]="getQuestionDraft(session.layerId, q.id).customText"
                (ngModelChange)="setQuestionCustomText(session.layerId, q.id, $event)"
                (keydown.enter)="onQuestionCustomEnter($event, session)"
              />
            </div>
          </div>
        }
      </div>
    </ng-template>

    <!-- Shared Repo Chat Card Template (used in Split & Focus views) -->
    <ng-template #chatCardTpl let-session let-focused="focused">
      <article
        class="rc-card"
        [attr.role]="focused ? 'tabpanel' : null"
        [attr.id]="focused ? 'rc-panel-' + session.layerId : null"
        [attr.aria-labelledby]="focused ? 'rc-tab-' + session.layerId : null"
        [attr.data-card-layer-id]="session.layerId"
        [class.rc-card--focused]="focused"
        [class.rc-card--running]="session.status === 'RUNNING'"
        [class.rc-card--error]="session.status === 'ERROR'"
        [class.rc-card--questions]="
          session.status !== 'RUNNING' &&
          session.status !== 'ERROR' &&
          pendingQuestionsFor(session).length > 0
        "
      >
        <header class="rc-card__header">
          <div class="rc-card__head-top">
            <div class="rc-card__title-group">
              <h2 class="title-sm rc-card__title">{{ session.repoName }}</h2>
              <z-badge status="neutral">{{ roleLabel(session) }}</z-badge>
              <z-badge [status]="statusBadge(session.status)" [dot]="true">
                {{ session.status }}
              </z-badge>
              @if (pendingQuestionsFor(session).length > 0) {
                <z-badge status="warning" [dot]="true">
                  {{ pendingQuestionsFor(session).length }}
                  {{ pendingQuestionsFor(session).length === 1 ? 'Frage' : 'Fragen' }}
                </z-badge>
              }
              @if (session.providerSessionId) {
                <z-badge
                  status="success"
                  [title]="'Fortlaufende CLI-Session: ' + session.providerSessionId"
                >
                  Session fortsetzbar
                </z-badge>
              }
            </div>

            <div class="rc-card__actions">
              @if (!focused && sessions().length > 1) {
                <button
                  zBtn="ghost"
                  size="sm"
                  [iconOnly]="true"
                  type="button"
                  (click)="focusRepo(session.layerId)"
                  [title]="session.repoName + ' im Einzel-Fokus öffnen'"
                  [attr.aria-label]="session.repoName + ' im Einzel-Fokus öffnen'"
                >
                  <z-icon name="fullscreen" size="sm" />
                </button>
              }
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="isTerminalLaunching(session.layerId)"
                (click)="openInTerminal(session)"
                [title]="'Chat in lokalem Terminal öffnen (' + session.repoPath + ')'"
                [attr.aria-label]="'Chat für ' + session.repoName + ' im lokalen Terminal öffnen'"
              >
                <z-icon name="terminal" size="sm" />
                Terminal
              </button>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="copyResumeCommand(session)"
                [title]="'Befehl kopieren: ' + session.resumeCommand"
                [attr.aria-label]="'Resume-Befehl für ' + session.repoName + ' kopieren'"
              >
                <z-icon name="content_copy" size="sm" />
                Befehl kopieren
              </button>
              @if (session.status === 'RUNNING') {
                <button
                  zBtn="danger"
                  size="sm"
                  type="button"
                  [loading]="isStoppingLayer(session.layerId)"
                  (click)="stopSession(session)"
                  title="Laufende Antwort stoppen"
                  [attr.aria-label]="'Laufende Antwort für ' + session.repoName + ' stoppen'"
                >
                  <z-icon name="stop" size="sm" />
                  Stop
                </button>
              }
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                [loading]="isResettingLayer(session.layerId)"
                [disabled]="session.status === 'RUNNING'"
                (click)="resetSession(session)"
                title="Neuen Chat für dieses Repo starten"
                [attr.aria-label]="'Neuen Chat für ' + session.repoName + ' starten'"
              >
                <z-icon name="restart_alt" size="sm" />
                Neu
              </button>
            </div>
          </div>

          <div class="rc-card__meta caption">
            <span class="rc-card__path mono-sm" [title]="session.repoPath">{{ session.repoPath }}</span>
            <span class="rc-card__meta-right mono-sm">
              <span>{{ session.provider }}{{ session.model ? ' · ' + session.model : '' }}</span>
              @if (session.providerSessionId) {
                <span class="rc-subtle" [title]="session.providerSessionId">
                  · {{ shortSessionId(session.providerSessionId) }}
                </span>
              }
              @if ((session.totalTokens ?? 0) > 0 || (session.totalCostUsd ?? 0) > 0) {
                <span>
                  · {{ formatTokens(session.totalTokens ?? 0) }}&nbsp;Tok
                  @if ((session.totalCostUsd ?? 0) > 0) {
                    · {{ formatCost(session.totalCostUsd ?? 0) }}
                  }
                </span>
              }
            </span>
          </div>
        </header>

        @if (session.status === 'ERROR' && session.lastError) {
          <div class="rc-card__error-strip body-sm" role="alert">
            <z-icon name="error" size="sm" />
            <span>{{ session.lastError }}</span>
          </div>
        }

        <div class="rc-thread-wrap">
          <div
            class="rc-messages"
            [class.rc-messages--focused]="focused"
            [attr.data-layer-id]="session.layerId"
            role="log"
            tabindex="0"
            [attr.aria-label]="'Chat-Verlauf für ' + session.repoName"
            aria-live="polite"
            (scroll)="onThreadScroll($event, session.layerId)"
          >
            @if (session.messages.length === 0) {
              <div class="rc-empty-thread">
                <z-icon name="forum" size="md" class="rc-empty-thread__icon" />
                <p class="body-sm rc-muted">
                  @if (sessions().length > 1) {
                    Noch keine Nachrichten in „{{ session.repoName }}“ — schreibe unten direkt in diesen Chat oder nutze die Leiste oben für alle Repos.
                  } @else {
                    Noch keine Nachrichten in „{{ session.repoName }}“ — schreibe unten direkt deine Frage oder Aufgabe.
                  }
                </p>
              </div>
            } @else {
              @for (msg of session.messages; track msg.id; let isLast = $last) {
                <div
                  class="rc-msg-row"
                  [class.rc-msg-row--user]="msg.role === 'user'"
                  [class.rc-msg-row--assistant]="msg.role === 'assistant'"
                  [class.rc-msg-row--system]="msg.role === 'system'"
                >
                  <div
                    class="rc-bubble"
                    [class.rc-bubble--user]="msg.role === 'user'"
                    [class.rc-bubble--assistant]="msg.role === 'assistant'"
                    [class.rc-bubble--system]="msg.role === 'system'"
                  >
                    <div class="rc-bubble__head caption">
                      <span class="rc-strong">
                        @if (msg.role === 'user') {
                          Du
                        } @else if (msg.role === 'system') {
                          System
                        } @else {
                          {{ msg.provider || session.provider }}
                          @if (msg.model) {
                            <span class="rc-muted mono-sm"> · {{ msg.model }}</span>
                          }
                        }
                      </span>
                      <span class="rc-subtle mono-sm">{{ formatTime(msg.createdAt) }}</span>
                    </div>

                    @if (msg.toolCalls && msg.toolCalls.length > 0) {
                      <div class="rc-tools-box">
                        <z-disclosure
                          [title]="
                            msg.toolCalls.length +
                            (msg.toolCalls.length === 1 ? ' Tool-Aufruf' : ' Tool-Aufrufe')
                          "
                          [summary]="toolCallSummary(msg.toolCalls)"
                        >
                          <div class="rc-tool-pills">
                            @for (tc of msg.toolCalls; track $index) {
                              <div class="rc-tool-pill caption">
                                <z-icon name="build" size="sm" />
                                <span class="mono-sm rc-strong">{{ tc.name }}</span>
                                @if (tc.detail) {
                                  <span class="rc-muted rc-tool-pill__detail">{{ tc.detail }}</span>
                                }
                                @if (tc.status) {
                                  <z-badge [status]="toolStatusBadge(tc.status)">{{ tc.status }}</z-badge>
                                }
                                <span class="rc-subtle mono-sm">{{ formatTime(tc.timestamp) }}</span>
                              </div>
                            }
                          </div>
                        </z-disclosure>
                      </div>
                    }

                    @if (msg.content) {
                      <div class="rc-bubble__body body-sm">{{ msg.content }}@if (isStreamingMessage(session, msg, isLast)) {<span class="rc-cursor" aria-hidden="true"></span>}</div>
                    } @else if (isStreamingMessage(session, msg, isLast)) {
                      <div class="rc-streaming-placeholder caption">
                        <z-spinner />
                        <span>{{ session.repoName }} denkt &amp; schreibt…</span>
                      </div>
                    }

                    @if (answeredQuestionsFor(msg).length > 0) {
                      <div class="rc-answered-strip">
                        @for (aq of answeredQuestionsFor(msg); track aq.id) {
                          <div class="rc-answered-item caption">
                            <z-icon name="check_circle" size="sm" class="rc-answered-item__icon" />
                            <span class="rc-answered-item__text">
                              <span class="rc-muted">Beantwortet</span>
                              @if (aq.header) {
                                <span class="rc-muted"> · {{ aq.header }}:</span>
                              } @else if (aq.question) {
                                <span class="rc-muted"> · {{ truncateText(aq.question, 64) }}:</span>
                              } @else {
                                <span class="rc-muted">:</span>
                              }
                              <span class="rc-strong"> {{ aq.answerText || 'Erledigt' }}</span>
                            </span>
                          </div>
                        }
                      </div>
                    }

                    @if (msg.error) {
                      <div class="rc-msg-error body-sm" role="alert">
                        <z-icon name="error" size="sm" />
                        <span>{{ msg.error }}</span>
                      </div>
                    }

                    @if (hasMessageFooter(msg)) {
                      <footer class="rc-bubble__foot caption mono-sm rc-subtle">
                        @if (msg.durationSec !== undefined && msg.durationSec > 0) {
                          <span>{{ formatDuration(msg.durationSec) }}</span>
                        }
                        @if (msg.tokens !== undefined && msg.tokens > 0) {
                          <span>{{ formatTokens(msg.tokens) }}&nbsp;Tok</span>
                        }
                        @if (msg.costUsd !== undefined && msg.costUsd > 0) {
                          <span>{{ formatCost(msg.costUsd) }}</span>
                        }
                      </footer>
                    }
                  </div>
                </div>
              }
            }

            @if (session.status !== 'RUNNING' && pendingQuestionsFor(session).length > 0) {
              <section
                class="rc-inline-qa"
                role="region"
                [attr.aria-label]="'Rückfragen aus ' + session.repoName"
              >
                <div class="rc-inline-qa__head">
                  <div class="rc-inline-qa__lead">
                    <z-icon name="help_outline" size="sm" class="rc-inline-qa__icon" />
                    <span class="body-sm rc-strong">Rückfragen aus diesem Chat</span>
                    <z-badge status="warning">
                      {{ pendingQuestionsFor(session).length }}
                    </z-badge>
                  </div>
                  @if (answeredCountForLayer(session) > 0) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      [disabled]="isAnsweringLayer(session.layerId) || submittingBatchAnswers()"
                      (click)="clearQuestionDraftsForLayer(session.layerId)"
                    >
                      Auswahl leeren
                    </button>
                  }
                </div>

                <ng-container
                  [ngTemplateOutlet]="questionListTpl"
                  [ngTemplateOutletContext]="{ $implicit: session, compact: true }"
                />

                <div class="rc-inline-qa__foot">
                  <span class="caption rc-muted">
                    @if (answeredCountForLayer(session) > 0) {
                      {{ answeredCountForLayer(session) }} / {{ pendingQuestionsFor(session).length }} vorbereitet
                    } @else {
                      Option wählen oder eigene Antwort tippen
                    }
                  </span>
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="isAnsweringLayer(session.layerId)"
                    [disabled]="!canSubmitLayerAnswers(session)"
                    (click)="submitLayerAnswers(session)"
                  >
                    <z-icon name="send" size="sm" />
                    {{ pendingQuestionsFor(session).length === 1 ? 'Antwort' : 'Antworten' }}
                    an {{ session.repoName }} senden
                  </button>
                </div>
              </section>
            }
          </div>

          @if (isScrolledUp(session.layerId) && session.messages.length > 0) {
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              class="rc-scroll-btn"
              [attr.aria-label]="'Im Chat-Verlauf von ' + session.repoName + ' ganz nach unten scrollen'"
              (click)="jumpToBottom(session.layerId)"
            >
              <z-icon name="vertical_align_bottom" size="sm" />
              Nach unten
            </button>
          }
        </div>

        @if (cardFallbackCommand(session.layerId); as fb) {
          <div class="rc-card-fallback">
            <div class="rc-card-fallback__row">
              <span class="caption rc-muted">Terminal-Befehl kopierbereit:</span>
              <div class="z-cluster">
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="copyText(fb.command, 'Befehl für „' + session.repoName + '“ kopiert')"
                >
                  <z-icon name="content_copy" size="sm" />
                  Kopieren
                </button>
                <button
                  zBtn="ghost"
                  size="sm"
                  [iconOnly]="true"
                  type="button"
                  aria-label="Befehlszeile ausblenden"
                  (click)="dismissCardFallback(session.layerId)"
                >
                  <z-icon name="close" size="sm" />
                </button>
              </div>
            </div>
            <code class="rc-cmd-code mono-sm">{{ fb.command }}</code>
          </div>
        }

        <footer class="rc-reply-bar">
          <textarea
            zInput
            size="sm"
            rows="2"
            class="rc-reply-bar__input"
            [attr.aria-label]="'Direkte Nachricht an ' + session.repoName"
            [placeholder]="'Direkt an ' + session.repoName + ' schreiben… (' + submitHint + ')'"
            [ngModel]="getDirectDraft(session.layerId)"
            (ngModelChange)="setDirectDraft(session.layerId, $event)"
            (keydown)="onDirectKeydown($event, session)"
          ></textarea>
          <button
            zBtn="primary"
            size="sm"
            type="button"
            class="rc-reply-bar__btn"
            [loading]="isSendingLayer(session.layerId)"
            [disabled]="!canSendDirect(session)"
            (click)="sendDirect(session)"
            [title]="'Nachricht direkt an ' + session.repoName + ' senden (' + submitHint + ')'"
            [attr.aria-label]="'Nachricht direkt an ' + session.repoName + ' senden'"
          >
            <z-icon name="send" size="sm" />
            Senden
          </button>
        </footer>
      </article>
    </ng-template>
  `,
  styles: [
    `
      :host {
        display: grid;
        gap: var(--space-4);
        min-width: 0;
      }

      .rc-muted {
        color: var(--text-muted);
      }

      .rc-subtle {
        color: var(--text-subtle);
      }

      .rc-strong {
        font-weight: 600;
        color: var(--text);
      }

      /* Multi-Repo Broadcast Composer */
      .rc-composer {
        display: grid;
        gap: var(--space-3);
      }

      .rc-chip-row {
        display: flex;
        flex-wrap: wrap;
        gap: var(--space-2);
      }

      .rc-repo-chip {
        display: inline-flex;
        align-items: center;
        gap: var(--space-2);
        padding: var(--space-1) var(--space-3);
        border: 1px solid var(--border);
        border-radius: var(--radius-full);
        background: var(--surface-raised);
        color: var(--text);
        cursor: pointer;
        transition: background-color 120ms ease, border-color 120ms ease;
      }

      .rc-repo-chip:hover {
        background: var(--surface-hover);
        border-color: var(--border-control);
      }

      .rc-repo-chip:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: 2px;
      }

      .rc-repo-chip--selected {
        background: var(--accent-subtle);
        border-color: var(--accent);
      }

      .rc-repo-chip--running {
        border-color: var(--info);
      }

      .rc-repo-chip--readonly {
        border-style: dashed;
      }

      .rc-repo-chip__check {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        width: 16px;
        height: 16px;
        border-radius: var(--radius-full);
        border: 1px solid var(--border-control);
        background: var(--surface);
        color: var(--on-accent);
        flex-shrink: 0;
      }

      .rc-repo-chip--selected .rc-repo-chip__check {
        background: var(--accent);
        border-color: var(--accent);
      }

      .rc-repo-chip__name {
        font-weight: 500;
      }

      .rc-repo-chip__role {
        color: var(--text-muted);
      }

      .rc-repo-chip__count {
        padding: 0 var(--space-1);
        border-radius: var(--radius-sm);
        background: var(--surface);
        border: 1px solid var(--border);
        color: var(--text-muted);
      }

      .rc-repo-chip__qcount {
        padding: 0 var(--space-1);
        border-radius: var(--radius-sm);
        background: var(--warning-subtle);
        border: 1px solid var(--warning);
        color: var(--text);
        font-weight: 600;
      }

      .rc-live-dot {
        width: 8px;
        height: 8px;
        border-radius: var(--radius-full);
        flex-shrink: 0;
      }

      .rc-live-dot--running {
        background: var(--info);
        animation: rc-pulse 1.2s ease-in-out infinite;
      }

      .rc-live-dot--error {
        background: var(--danger);
      }

      .rc-live-dot--questions {
        background: var(--warning);
      }

      .rc-live-dot--session {
        background: var(--success);
      }

      @keyframes rc-pulse {
        0%,
        100% {
          opacity: 1;
        }
        50% {
          opacity: 0.35;
        }
      }

      .rc-composer__textarea {
        width: 100%;
        min-height: 76px;
        resize: vertical;
        font-family: var(--font-body);
      }

      .rc-composer__footer {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
      }

      .rc-composer__options {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        flex: 1 1 260px;
        min-width: 0;
      }

      .rc-single-toolbar {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-3);
        background: var(--surface);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
      }

      .rc-select-compact {
        min-width: 170px;
        max-width: 280px;
      }

      .rc-model-input {
        width: 190px;
        max-width: 100%;
      }

      .rc-composer__submit {
        display: inline-flex;
        align-items: center;
        gap: var(--space-3);
        margin-left: auto;
      }

      /* Consolidated Open Questions Hub */
      .rc-qa-hub {
        display: grid;
        gap: var(--space-3);
        padding: var(--space-4);
        background: var(--surface);
        border: 1px solid var(--border);
        border-left: 3px solid var(--warning);
        border-radius: var(--radius-md);
        min-width: 0;
      }

      .rc-qa-hub__header {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
      }

      .rc-qa-hub__lead {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        min-width: 0;
      }

      .rc-qa-hub__icon {
        color: var(--warning);
        flex-shrink: 0;
      }

      .rc-qa-hub__title {
        margin: 0;
        color: var(--text);
      }

      .rc-qa-hub__actions {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
      }

      .rc-qa-hub__grid {
        display: grid;
        gap: var(--space-3);
        grid-template-columns: minmax(0, 1fr);
        align-items: start;
      }

      @media (min-width: 960px) {
        .rc-qa-hub__grid {
          grid-template-columns: repeat(2, minmax(0, 1fr));
        }

        .rc-qa-hub__grid--single {
          grid-template-columns: minmax(0, 1fr);
        }
      }

      .rc-qa-repo-card {
        display: grid;
        gap: var(--space-3);
        padding: var(--space-3) var(--space-4);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
        min-width: 0;
      }

      .rc-qa-repo-card__head {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        padding-bottom: var(--space-2);
        border-bottom: 1px solid var(--border);
      }

      .rc-qa-repo-card__title-group {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        min-width: 0;
      }

      .rc-qa-repo-card__name {
        color: var(--text);
      }

      .rc-qa-repo-card__foot {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        padding-top: var(--space-2);
        border-top: 1px solid var(--border);
      }

      .rc-qa-repo-card__foot-actions {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        margin-left: auto;
      }

      /* Interactive Question Items & Clickable Options */
      .rc-q-list {
        display: grid;
        gap: var(--space-3);
        min-width: 0;
      }

      .rc-q-list--compact {
        gap: var(--space-2);
      }

      .rc-q-item {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-3);
        background: var(--surface);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
        min-width: 0;
        transition: border-color 120ms ease;
      }

      .rc-q-item--answered {
        border-color: var(--accent);
      }

      .rc-q-item__head {
        display: grid;
        gap: var(--space-1);
      }

      .rc-q-item__meta {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-1);
      }

      .rc-q-item__num {
        color: var(--text-muted);
        font-weight: 600;
        margin-right: var(--space-1);
      }

      .rc-q-item__prompt {
        margin: 0;
        line-height: 1.45;
        word-break: break-word;
      }

      .rc-q-options {
        display: grid;
        gap: var(--space-2);
        grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
      }

      .rc-q-options--compact {
        grid-template-columns: minmax(0, 1fr);
      }

      .rc-q-option {
        display: flex;
        align-items: flex-start;
        gap: var(--space-2);
        width: 100%;
        padding: var(--space-2) var(--space-3);
        border: 1px solid var(--border-control);
        border-radius: var(--radius-sm);
        background: var(--surface-raised);
        color: var(--text);
        text-align: left;
        cursor: pointer;
        transition: background-color 120ms ease, border-color 120ms ease;
      }

      .rc-q-option:hover:not(:disabled) {
        background: var(--surface-hover);
        border-color: var(--accent);
      }

      .rc-q-option:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: 2px;
      }

      .rc-q-option:disabled {
        opacity: 0.6;
        cursor: not-allowed;
      }

      .rc-q-option--recommended {
        border-color: var(--success);
      }

      .rc-q-option--selected {
        background: var(--accent-subtle);
        border-color: var(--accent);
      }

      .rc-q-option__indicator {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        width: 18px;
        height: 18px;
        margin-top: 1px;
        border-radius: var(--radius-full);
        border: 1px solid var(--border-control);
        background: var(--surface);
        color: var(--on-accent);
        flex-shrink: 0;
      }

      .rc-q-option__indicator--multi {
        border-radius: var(--radius-sm);
      }

      .rc-q-option--selected .rc-q-option__indicator {
        background: var(--accent);
        border-color: var(--accent);
      }

      .rc-q-option__content {
        display: grid;
        gap: var(--space-1);
        min-width: 0;
        flex: 1 1 auto;
      }

      .rc-q-option__title-row {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
      }

      .rc-q-option__label {
        font-weight: 500;
        color: var(--text);
        word-break: break-word;
      }

      .rc-q-option__desc {
        color: var(--text-muted);
        line-height: 1.4;
        word-break: break-word;
      }

      .rc-q-custom {
        display: flex;
        min-width: 0;
      }

      .rc-q-custom__input {
        width: 100%;
        min-width: 0;
      }

      /* Answered Questions Summary Strip inside Assistant Bubbles */
      .rc-answered-strip {
        display: grid;
        gap: var(--space-1);
        padding: var(--space-2);
        background: var(--surface);
        border: 1px solid var(--border);
        border-left: 3px solid var(--success);
        border-radius: var(--radius-sm);
      }

      .rc-answered-item {
        display: flex;
        align-items: flex-start;
        gap: var(--space-2);
        min-width: 0;
      }

      .rc-answered-item__icon {
        color: var(--success);
        flex-shrink: 0;
      }

      .rc-answered-item__text {
        min-width: 0;
        word-break: break-word;
      }

      /* Inline Highlighted Question Block inside Repo Chat Thread */
      .rc-inline-qa {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-3);
        background: var(--warning-subtle);
        border: 1px solid var(--border);
        border-left: 3px solid var(--warning);
        border-radius: var(--radius-md);
        min-width: 0;
      }

      .rc-inline-qa__head {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .rc-inline-qa__lead {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
      }

      .rc-inline-qa__icon {
        color: var(--warning);
        flex-shrink: 0;
      }

      .rc-inline-qa__foot {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        padding-top: var(--space-1);
      }

      /* Split & Focus Layouts */
      .rc-split-grid {
        display: grid;
        gap: var(--space-4);
        grid-template-columns: minmax(0, 1fr);
        align-items: stretch;
      }

      @media (min-width: 960px) {
        .rc-split-grid {
          grid-template-columns: repeat(2, minmax(0, 1fr));
        }

        .rc-split-grid--single {
          grid-template-columns: minmax(0, 1fr);
        }
      }

      .rc-focus-wrap {
        display: grid;
        gap: var(--space-3);
        min-width: 0;
      }

      .rc-focus-tabs {
        display: flex;
        align-items: center;
        gap: var(--space-2);
        overflow-x: auto;
        padding-bottom: var(--space-1);
      }

      .rc-focus-tab {
        display: inline-flex;
        align-items: center;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-3);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
        background: var(--surface);
        color: var(--text);
        white-space: nowrap;
        cursor: pointer;
        flex-shrink: 0;
        transition: background-color 120ms ease, border-color 120ms ease;
      }

      .rc-focus-tab:hover {
        background: var(--surface-hover);
        border-color: var(--border-control);
      }

      .rc-focus-tab:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: 2px;
      }

      .rc-focus-tab--active {
        background: var(--accent-subtle);
        border-color: var(--accent);
      }

      .rc-focus-tab__name {
        font-weight: 600;
      }

      .rc-focus-tab__count {
        padding: 0 var(--space-1);
        border-radius: var(--radius-sm);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        color: var(--text-muted);
      }

      /* Repo Chat Card */
      .rc-card {
        display: flex;
        flex-direction: column;
        background: var(--surface);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
        overflow: hidden;
        min-width: 0;
      }

      .rc-card--running {
        border-color: var(--info);
      }

      .rc-card--error {
        border-color: var(--danger);
      }

      .rc-card--questions {
        border-color: var(--warning);
      }

      .rc-card__header {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-3) var(--space-4);
        background: var(--surface-raised);
        border-bottom: 1px solid var(--border);
      }

      .rc-card__head-top {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .rc-card__title-group {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        min-width: 0;
      }

      .rc-card__title {
        margin: 0;
        color: var(--text);
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
      }

      .rc-card__actions {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-1);
      }

      .rc-card__meta {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        color: var(--text-muted);
      }

      .rc-card__path {
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
        max-width: 100%;
      }

      .rc-card__meta-right {
        display: inline-flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-1);
      }

      .rc-card__error-strip {
        display: flex;
        align-items: flex-start;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-4);
        background: var(--danger-subtle);
        border-bottom: 1px solid var(--border);
        border-left: 3px solid var(--danger);
        color: var(--text);
      }

      /* Message Thread */
      .rc-thread-wrap {
        position: relative;
        flex: 1 1 auto;
        min-height: 0;
        display: flex;
        flex-direction: column;
      }

      .rc-messages {
        display: flex;
        flex-direction: column;
        flex: 1 1 auto;
        gap: var(--space-3);
        min-height: 180px;
        max-height: 380px;
        overflow-y: auto;
        padding: var(--space-3) var(--space-4);
        background: var(--bg);
        scrollbar-width: thin;
      }

      .rc-messages:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: -2px;
      }

      .rc-messages--focused {
        height: 56vh;
        min-height: 260px;
        max-height: 620px;
      }

      .rc-empty-thread {
        margin: auto;
        display: grid;
        justify-items: center;
        gap: var(--space-2);
        max-width: 380px;
        padding: var(--space-5) var(--space-3);
        text-align: center;
      }

      .rc-empty-thread p {
        margin: 0;
      }

      .rc-empty-thread__icon {
        color: var(--text-subtle);
      }

      .rc-msg-row {
        display: flex;
        width: 100%;
      }

      .rc-msg-row--user {
        justify-content: flex-end;
      }

      .rc-msg-row--assistant {
        justify-content: flex-start;
      }

      .rc-msg-row--system {
        justify-content: center;
      }

      .rc-bubble {
        display: grid;
        gap: var(--space-2);
        max-width: 88%;
        min-width: 0;
        padding: var(--space-3);
        border-radius: var(--radius-md);
        color: var(--text);
      }

      .rc-bubble--user {
        background: var(--accent-subtle);
        border: 1px solid var(--border-control);
      }

      .rc-bubble--assistant {
        background: var(--surface-raised);
        border: 1px solid var(--border);
        width: 100%;
        max-width: 94%;
      }

      .rc-bubble--system {
        background: var(--surface);
        border: 1px dashed var(--border);
        max-width: 96%;
      }

      .rc-bubble__head {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .rc-bubble__body {
        margin: 0;
        white-space: pre-wrap;
        word-break: break-word;
        line-height: 1.5;
        color: var(--text);
      }

      .rc-bubble__foot {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-3);
        padding-top: var(--space-1);
        border-top: 1px solid var(--border);
      }

      .rc-cursor {
        display: inline-block;
        width: 7px;
        height: 1em;
        margin-left: 2px;
        vertical-align: text-bottom;
        background: var(--accent);
        border-radius: 1px;
        animation: rc-blink 1s step-end infinite;
      }

      @keyframes rc-blink {
        0%,
        100% {
          opacity: 1;
        }
        50% {
          opacity: 0;
        }
      }

      .rc-streaming-placeholder {
        display: inline-flex;
        align-items: center;
        gap: var(--space-2);
        color: var(--text-muted);
      }

      .rc-msg-error {
        display: flex;
        align-items: flex-start;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-3);
        border-radius: var(--radius-sm);
        background: var(--danger-subtle);
        border: 1px solid var(--border);
        border-left: 3px solid var(--danger);
        color: var(--text);
      }

      /* Tool Calls inside assistant bubble */
      .rc-tools-box {
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
        background: var(--surface);
        padding: var(--space-1) var(--space-2);
      }

      .rc-tool-pills {
        display: grid;
        gap: var(--space-1);
        padding-top: var(--space-2);
      }

      .rc-tool-pill {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        padding: var(--space-1) var(--space-2);
        border-radius: var(--radius-sm);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        color: var(--text);
      }

      .rc-tool-pill__detail {
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
        max-width: 320px;
      }

      .rc-scroll-btn {
        position: absolute;
        right: var(--space-3);
        bottom: var(--space-3);
        box-shadow: var(--shadow-overlay);
      }

      /* Terminal Fallback Command Strips */
      .rc-fallback-banner {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-3) var(--space-4);
        background: var(--info-subtle);
        border: 1px solid var(--border);
        border-left: 3px solid var(--info);
        border-radius: var(--radius-md);
      }

      .rc-fallback-banner p {
        margin: 0;
      }

      .rc-fallback-banner__head {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .rc-fallback-banner__lead {
        display: flex;
        align-items: center;
        gap: var(--space-2);
      }

      .rc-fallback-list {
        display: grid;
        gap: var(--space-2);
      }

      .rc-fallback-row {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-3);
        background: var(--surface);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
      }

      .rc-fallback-row__info {
        display: grid;
        gap: var(--space-1);
        min-width: 0;
        flex: 1 1 260px;
      }

      .rc-card-fallback {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-3);
        background: var(--info-subtle);
        border-top: 1px solid var(--border);
      }

      .rc-card-fallback__row {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .rc-cmd-code {
        display: block;
        padding: var(--space-2);
        background: var(--bg);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
        color: var(--text);
        font-family: var(--font-mono);
        overflow-x: auto;
        white-space: pre-wrap;
        word-break: break-all;
      }

      /* Per-Repo Direct Reply Bar */
      .rc-reply-bar {
        display: flex;
        align-items: flex-end;
        gap: var(--space-2);
        padding: var(--space-3);
        background: var(--surface-raised);
        border-top: 1px solid var(--border);
      }

      .rc-reply-bar__input {
        flex: 1 1 auto;
        min-width: 0;
        min-height: 44px;
        max-height: 140px;
        resize: vertical;
        font-family: var(--font-body);
      }

      .rc-reply-bar__btn {
        flex-shrink: 0;
      }

      /* Skeleton Loader */
      .rc-skeleton-stack {
        display: grid;
        gap: var(--space-3);
      }

      .rc-skeleton-card {
        display: grid;
        gap: var(--space-3);
        padding: var(--space-4);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
      }
      @media (prefers-reduced-motion: reduce) {
        .rc-live-dot--running,
        .rc-cursor {
          animation: none;
        }
      }
    `,
  ],
})
export class RepoChatsComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly dialog = inject(ZDialog);
  private readonly toast = inject(ZToast);
  private readonly route = inject(ActivatedRoute);
  private readonly hostEl: ElementRef<HTMLElement> = inject(ElementRef);
  private readonly destroyRef = inject(DestroyRef);

  private readonly broadcastInput = viewChild<ElementRef<HTMLTextAreaElement>>('broadcastInput');

  readonly viewModeOptions = VIEW_MODE_OPTIONS;
  readonly isMac =
    typeof navigator !== 'undefined' &&
    /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  readonly submitHint = this.isMac ? '⌘+Enter' : 'Strg+Enter';

  readonly viewMode = signal<RepoChatViewMode>(this.readStoredViewMode());
  readonly sessions = signal<RepoChatSession[]>([]);
  readonly loading = signal<boolean>(false);
  readonly loadError = signal<string>('');
  readonly selectedLayerIds = signal<string[]>([]);
  readonly focusedLayerId = signal<string>('');

  readonly broadcastText = signal<string>('');
  readonly selectedProvider = signal<string>('');
  readonly selectedModel = signal<string>('');
  readonly sendingBroadcast = signal<boolean>(false);
  readonly openingAllTerminals = signal<boolean>(false);
  readonly stoppingAll = signal<boolean>(false);

  readonly directDrafts = signal<Record<string, string>>({});
  readonly questionDrafts = signal<Record<string, QuestionDraft>>({});
  readonly sendingLayers = signal<Record<string, boolean>>({});
  readonly answeringLayers = signal<Record<string, boolean>>({});
  readonly submittingBatchAnswers = signal<boolean>(false);
  readonly stoppingLayers = signal<Record<string, boolean>>({});
  readonly resettingLayers = signal<Record<string, boolean>>({});
  readonly terminalLaunchingLayers = signal<Record<string, boolean>>({});
  readonly scrolledUpLayers = signal<Record<string, boolean>>({});
  readonly cardFallbacks = signal<Record<string, RepoChatTerminalResult>>({});
  readonly terminalFallbackResults = signal<RepoChatTerminalResult[]>([]);

  readonly runningCount = computed<number>(
    () => this.sessions().filter((s) => s.status === 'RUNNING').length,
  );

  readonly sessionsWithPendingQuestions = computed<RepoChatSession[]>(() =>
    this.sessions().filter(
      (s) => s.status !== 'RUNNING' && this.pendingQuestionsFor(s).length > 0,
    ),
  );

  readonly totalPendingQuestions = computed<number>(() =>
    this.sessionsWithPendingQuestions().reduce(
      (sum, s) => sum + this.pendingQuestionsFor(s).length,
      0,
    ),
  );

  readonly hasAnyRecommendedOption = computed<boolean>(() =>
    this.sessionsWithPendingQuestions().some((s) =>
      this.pendingQuestionsFor(s).some((q) => q.options.some((opt) => Boolean(opt.recommended))),
    ),
  );

  readonly preparedBatchItems = computed<PreparedBatchAnswerItem[]>(() => {
    const items: PreparedBatchAnswerItem[] = [];
    for (const session of this.sessionsWithPendingQuestions()) {
      if (this.isAnsweringLayer(session.layerId)) continue;
      const answers = this.buildLayerAnswers(session);
      if (answers.length > 0) {
        items.push({
          layerId: session.layerId,
          repoName: session.repoName,
          answers,
        });
      }
    }
    return items;
  });

  readonly canSubmitBatchAnswers = computed<boolean>(
    () =>
      !this.submittingBatchAnswers() &&
      this.preparedBatchItems().length > 0 &&
      Boolean(this.state.selectedWorkspaceIdResolved()),
  );

  readonly hasReadOnlyRepo = computed<boolean>(() =>
    this.sessions().some((s) => Boolean(s.readOnly)),
  );

  readonly focusedSession = computed<RepoChatSession | null>(() => {
    const list = this.sessions();
    if (list.length === 0) return null;
    const target = this.focusedLayerId();
    return list.find((s) => s.layerId === target) ?? list[0];
  });

  readonly availableProviders = computed(() => {
    const list = this.state.providers();
    const installed = list.filter((p) => p.found);
    return installed.length > 0 ? installed : list;
  });

  readonly defaultProviderLabel = computed<string>(() => {
    const wsProvider =
      this.state.selectedWorkspace()?.defaultProvider || this.state.activeProvider() || 'Standard';
    const match = this.state.providers().find((p) => p.id === wsProvider);
    return match?.name || wsProvider;
  });

  readonly selectedProviderModels = computed<ModelOption[]>(() => {
    const chosenId =
      this.selectedProvider().trim() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider();
    const provider = this.state.providers().find((p) => p.id === chosenId);
    return provider?.models ?? [];
  });

  readonly canSendBroadcast = computed<boolean>(
    () =>
      !this.sendingBroadcast() &&
      this.broadcastText().trim().length > 0 &&
      this.selectedLayerIds().length > 0 &&
      Boolean(this.state.selectedWorkspaceIdResolved()),
  );

  private activeWorkspaceId = '';
  private loadSeq = 0;
  private readonly processedEventIds = new Set<string>();
  private readonly pinnedBottom = new Map<string, boolean>();
  private shouldFocusComposer = false;

  private readonly numberFormatter = new Intl.NumberFormat('de-DE');
  private readonly costFormatter = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 4,
  });

  constructor() {
    const qpSub = this.route.queryParamMap.subscribe((params) => {
      if (params.get('compose') === '1') {
        this.shouldFocusComposer = true;
        this.focusBroadcastInputSoon();
      }
      const layer = params.get('layer')?.trim();
      if (layer) {
        this.focusedLayerId.set(layer);
        this.viewMode.set('focus');
      }
    });
    this.destroyRef.onDestroy(() => qpSub.unsubscribe());

    // Reload repo chat sessions whenever the active workspace changes.
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (wsId === this.activeWorkspaceId && this.sessions().length > 0) {
          return;
        }
        this.activeWorkspaceId = wsId;
        this.processedEventIds.clear();
        this.pinnedBottom.clear();
        this.scrolledUpLayers.set({});
        this.questionDrafts.set({});
        this.answeringLayers.set({});
        this.submittingBatchAnswers.set(false);
        this.cardFallbacks.set({});
        this.terminalFallbackResults.set([]);
        this.loadError.set('');

        if (!wsId) {
          this.sessions.set([]);
          this.selectedLayerIds.set([]);
          this.focusedLayerId.set('');
          return;
        }

        // Mark already-buffered workspace events as seen so historical deltas are not replayed.
        for (const ev of this.state.activeEvents()) {
          if (ev.id) this.processedEventIds.add(ev.id);
        }
        void this.loadSessions(wsId, true);
      });
    });

    // React to live WebSocket/SSE repo-chat events in real time.
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const events = this.state.activeEvents();
      if (!wsId || events.length === 0) return;

      untracked(() => {
        if (wsId !== this.activeWorkspaceId) return;

        for (const ev of events) {
          if (ev.id && this.processedEventIds.has(ev.id)) continue;
          if (ev.id) this.processedEventIds.add(ev.id);

          if (ev.workspaceId && ev.workspaceId !== wsId) continue;
          if (ev.data?.['repoChat'] !== true) continue;

          this.applyRepoChatEvent(wsId, ev);
        }

        if (this.processedEventIds.size > 1200) {
          const currentIds = new Set(events.map((e) => e.id).filter(Boolean));
          this.processedEventIds.clear();
          for (const id of currentIds) {
            this.processedEventIds.add(id);
          }
        }
      });
    });
  }

  setViewMode(mode: string): void {
    const next: RepoChatViewMode = mode === 'focus' ? 'focus' : 'split';
    this.viewMode.set(next);
    this.persistViewMode(next);
    if (next === 'focus' && !this.focusedLayerId()) {
      const first = this.sessions()[0];
      if (first) this.focusedLayerId.set(first.layerId);
    }
    this.scrollAllPinnedSoon();
  }

  focusRepo(layerId: string): void {
    this.focusedLayerId.set(layerId);
    this.setViewMode('focus');
    this.scrollLayerToBottomSoon(layerId, true);
  }

  selectFocusedLayer(layerId: string): void {
    this.focusedLayerId.set(layerId);
    this.scrollLayerToBottomSoon(layerId, true);
  }

  onFocusTabKeydown(event: KeyboardEvent, index: number): void {
    const list = this.sessions();
    const total = list.length;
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
    const nextSession = list[nextIdx];
    this.selectFocusedLayer(nextSession.layerId);
    queueMicrotask(() => {
      const root = this.hostEl.nativeElement;
      const tab = root.querySelector<HTMLElement>(`#rc-tab-${CSS.escape(nextSession.layerId)}`);
      tab?.focus();
    });
  }

  repoChipAriaLabel(session: RepoChatSession): string {
    const parts: string[] = [session.repoName, this.roleLabel(session)];
    if (session.status === 'RUNNING') {
      parts.push('läuft');
    } else if (session.status === 'ERROR') {
      parts.push('Fehler');
    }
    const qCount = this.pendingQuestionsFor(session).length;
    if (qCount > 0 && session.status !== 'RUNNING') {
      parts.push(qCount === 1 ? '1 offene Rückfrage' : `${qCount} offene Rückfragen`);
    }
    if (session.messages.length > 0) {
      parts.push(
        session.messages.length === 1
          ? '1 Nachricht'
          : `${session.messages.length} Nachrichten`,
      );
    }
    return parts.join(', ');
  }

  openRepoChatFromQuestions(layerId: string): void {
    if (this.viewMode() === 'focus') {
      this.selectFocusedLayer(layerId);
      return;
    }
    queueMicrotask(() => {
      const root = this.hostEl.nativeElement;
      const cards = root.querySelectorAll<HTMLElement>('.rc-card');
      for (const card of cards) {
        if (card.dataset['cardLayerId'] === layerId) {
          card.scrollIntoView({ behavior: 'smooth', block: 'center' });
          break;
        }
      }
      this.scrollLayerToBottomSoon(layerId, true);
    });
  }

  pendingQuestionsFor(session: RepoChatSession): RepoChatQuestion[] {
    const list = session.pendingQuestions ?? [];
    return list.filter((q) => !q.answered);
  }

  answeredQuestionsFor(msg: RepoChatMessage): RepoChatQuestion[] {
    const list = msg.questions ?? [];
    return list.filter((q) => Boolean(q.answered));
  }

  questionSourceLabel(source?: string): string {
    const normalized = (source || '').trim().toLowerCase();
    if (normalized === 'tool') return 'Interaktiv';
    if (normalized === 'markdown') return 'Erkannt';
    return source?.trim() || 'Erkannt';
  }

  getQuestionDraft(layerId: string, questionId: string): QuestionDraft {
    return (
      this.questionDrafts()[this.questionDraftKey(layerId, questionId)] ?? {
        selectedLabels: [],
        customText: '',
      }
    );
  }

  isOptionSelected(layerId: string, questionId: string, label: string): boolean {
    return this.getQuestionDraft(layerId, questionId).selectedLabels.includes(label);
  }

  hasQuestionDraft(layerId: string, questionId: string): boolean {
    const draft = this.getQuestionDraft(layerId, questionId);
    return draft.selectedLabels.length > 0 || draft.customText.trim().length > 0;
  }

  toggleQuestionOption(
    layerId: string,
    question: RepoChatQuestion,
    option: RepoChatQuestionOption,
  ): void {
    const key = this.questionDraftKey(layerId, question.id);
    this.questionDrafts.update((map) => {
      const prev = map[key] ?? { selectedLabels: [], customText: '' };
      let nextLabels: string[];
      if (question.multiSelect) {
        nextLabels = prev.selectedLabels.includes(option.label)
          ? prev.selectedLabels.filter((l) => l !== option.label)
          : [...prev.selectedLabels, option.label];
      } else {
        const alreadyOnlySelected =
          prev.selectedLabels.length === 1 && prev.selectedLabels[0] === option.label;
        nextLabels = alreadyOnlySelected ? [] : [option.label];
      }
      if (nextLabels.length === 0 && !prev.customText.trim()) {
        if (!(key in map)) return map;
        const copy = { ...map };
        delete copy[key];
        return copy;
      }
      return {
        ...map,
        [key]: { ...prev, selectedLabels: nextLabels },
      };
    });
  }

  setQuestionCustomText(layerId: string, questionId: string, value: string): void {
    const key = this.questionDraftKey(layerId, questionId);
    this.questionDrafts.update((map) => {
      const prev = map[key] ?? { selectedLabels: [], customText: '' };
      if (prev.selectedLabels.length === 0 && !value) {
        if (!(key in map)) return map;
        const copy = { ...map };
        delete copy[key];
        return copy;
      }
      return {
        ...map,
        [key]: { ...prev, customText: value },
      };
    });
  }

  clearQuestionDraftsForLayer(layerId: string): void {
    const prefix = `${layerId}:`;
    this.questionDrafts.update((map) => {
      let changed = false;
      const next: Record<string, QuestionDraft> = {};
      for (const [key, val] of Object.entries(map)) {
        if (key.startsWith(prefix)) {
          changed = true;
        } else {
          next[key] = val;
        }
      }
      return changed ? next : map;
    });
  }

  selectAllRecommended(): void {
    this.questionDrafts.update((map) => {
      const next: Record<string, QuestionDraft> = { ...map };
      for (const session of this.sessionsWithPendingQuestions()) {
        for (const q of this.pendingQuestionsFor(session)) {
          const recommended = q.options.filter((opt) => Boolean(opt.recommended));
          if (recommended.length === 0) continue;
          const key = this.questionDraftKey(session.layerId, q.id);
          const prev = next[key] ?? { selectedLabels: [], customText: '' };
          const labels = q.multiSelect
            ? recommended.map((o) => o.label)
            : [recommended[0].label];
          next[key] = { ...prev, selectedLabels: labels };
        }
      }
      return next;
    });
  }

  answeredCountForLayer(session: RepoChatSession): number {
    return this.buildLayerAnswers(session).length;
  }

  isAnsweringLayer(layerId: string): boolean {
    return Boolean(this.answeringLayers()[layerId]);
  }

  canSubmitLayerAnswers(session: RepoChatSession): boolean {
    return (
      session.status !== 'RUNNING' &&
      !this.isAnsweringLayer(session.layerId) &&
      !this.submittingBatchAnswers() &&
      Boolean(this.state.selectedWorkspaceIdResolved()) &&
      this.buildLayerAnswers(session).length > 0
    );
  }

  onQuestionCustomEnter(event: Event, session: RepoChatSession): void {
    const kb = event as KeyboardEvent;
    if (kb.isComposing || kb.shiftKey) return;
    event.preventDefault();
    if (this.canSubmitLayerAnswers(session)) {
      void this.submitLayerAnswers(session);
    }
  }

  async submitLayerAnswers(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const answers = this.buildLayerAnswers(session);
    if (
      !wsId ||
      answers.length === 0 ||
      session.status === 'RUNNING' ||
      this.isAnsweringLayer(session.layerId) ||
      this.submittingBatchAnswers()
    ) {
      return;
    }

    this.setLayerFlag(this.answeringLayers, session.layerId, true);
    try {
      const body: {
        answers: RepoChatQuestionAnswer[];
        provider?: string;
        model?: string;
      } = { answers };
      const provider = this.selectedProvider().trim();
      const model = this.selectedModel().trim();
      if (provider) body.provider = provider;
      if (model) body.model = model;

      const res = await this.api.answerRepoChatQuestions(wsId, session.layerId, body);
      if (wsId !== this.activeWorkspaceId) return;
      this.clearQuestionDraftsForLayer(session.layerId);
      if (res.session) {
        this.upsertSession(res.session, false);
      }
      this.pinnedBottom.set(session.layerId, true);
      this.setScrolledUp(session.layerId, false);
      this.scrollLayerToBottomSoon(session.layerId, true);
      this.toast.success(
        answers.length === 1
          ? `Antwort an „${session.repoName}“ gesendet`
          : `${answers.length} Antworten an „${session.repoName}“ gesendet`,
      );
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Antworten an „${session.repoName}“ konnten nicht gesendet werden`),
      );
    } finally {
      this.setLayerFlag(this.answeringLayers, session.layerId, false);
    }
  }

  async submitBatchAnswers(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const prepared = this.preparedBatchItems();
    if (!wsId || prepared.length === 0 || this.submittingBatchAnswers()) return;

    this.submittingBatchAnswers.set(true);
    try {
      const body: {
        items: Array<{ layerId: string; answers: RepoChatQuestionAnswer[] }>;
        provider?: string;
        model?: string;
      } = {
        items: prepared.map((item) => ({
          layerId: item.layerId,
          answers: item.answers,
        })),
      };
      const provider = this.selectedProvider().trim();
      const model = this.selectedModel().trim();
      if (provider) body.provider = provider;
      if (model) body.model = model;

      const res = await this.api.answerRepoChatQuestionsBatch(wsId, body);
      if (wsId !== this.activeWorkspaceId) return;
      const startedLayers =
        Array.isArray(res.startedLayers) && res.startedLayers.length > 0
          ? res.startedLayers
          : prepared.map((item) => item.layerId);

      for (const layerId of startedLayers) {
        this.clearQuestionDraftsForLayer(layerId);
        this.pinnedBottom.set(layerId, true);
        this.setScrolledUp(layerId, false);
        this.scrollLayerToBottomSoon(layerId, true);
      }

      if (Array.isArray(res.sessions) && res.sessions.length > 0) {
        this.upsertSessions(res.sessions, false);
      }

      const count = startedLayers.length;
      this.toast.success(
        count === 1
          ? 'Antworten an 1 Repo gesendet'
          : `Antworten an ${count} Repos gesendet`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Antworten konnten nicht gesendet werden'));
    } finally {
      this.submittingBatchAnswers.set(false);
    }
  }

  truncateText(value: string, maxLen: number): string {
    const clean = (value || '').trim();
    if (clean.length <= maxLen) return clean;
    return `${clean.slice(0, Math.max(1, maxLen - 1))}…`;
  }

  async refresh(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId) return;
    await this.loadSessions(wsId, false);
  }

  isLayerSelected(layerId: string): boolean {
    return this.selectedLayerIds().includes(layerId);
  }

  toggleLayerSelection(layerId: string): void {
    this.selectedLayerIds.update((list) =>
      list.includes(layerId) ? list.filter((id) => id !== layerId) : [...list, layerId],
    );
  }

  selectCodeRepos(): void {
    const list = this.sessions();
    const concrete = list.filter((s) => !s.readOnly).map((s) => s.layerId);
    this.selectedLayerIds.set(concrete.length > 0 ? concrete : list.map((s) => s.layerId));
  }

  selectAllRepos(): void {
    this.selectedLayerIds.set(this.sessions().map((s) => s.layerId));
  }

  clearSelection(): void {
    this.selectedLayerIds.set([]);
  }

  onProviderOverrideChange(providerId: string): void {
    this.selectedProvider.set(providerId);
    this.selectedModel.set('');
  }

  onBroadcastKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (this.canSendBroadcast()) {
        void this.sendBroadcast();
      }
    }
  }

  async sendBroadcast(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const message = this.broadcastText().trim();
    const layerIds = this.selectedLayerIds();
    if (!wsId || !message || layerIds.length === 0 || this.sendingBroadcast()) {
      return;
    }

    this.sendingBroadcast.set(true);
    try {
      const payload = this.buildSendPayload(message, layerIds);
      const res = await this.api.sendRepoChatMessage(wsId, payload);
      // Clear even after a switch, or the already-sent text is one click away from going to the new workspace.
      this.broadcastText.set('');
      if (wsId !== this.activeWorkspaceId) return;

      if (Array.isArray(res.sessions) && res.sessions.length > 0) {
        this.mergeServerSessions(res.sessions);
      }

      const started = res.startedLayers?.length ?? layerIds.length;
      for (const id of layerIds) {
        this.clearQuestionDraftsForLayer(id);
        this.pinnedBottom.set(id, true);
        this.setScrolledUp(id, false);
        this.scrollLayerToBottomSoon(id, true);
      }

      this.toast.success(
        started === 1
          ? 'Nachricht an 1 Repo-Chat gesendet'
          : `Nachricht an ${started} Repo-Chats gesendet`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Nachricht konnte nicht an die Repo-Chats gesendet werden'));
    } finally {
      this.sendingBroadcast.set(false);
    }
  }

  getDirectDraft(layerId: string): string {
    return this.directDrafts()[layerId] ?? '';
  }

  setDirectDraft(layerId: string, value: string): void {
    this.directDrafts.update((map) => ({ ...map, [layerId]: value }));
  }

  isSendingLayer(layerId: string): boolean {
    return Boolean(this.sendingLayers()[layerId]);
  }

  canSendDirect(session: RepoChatSession): boolean {
    return (
      !this.isSendingLayer(session.layerId) &&
      this.getDirectDraft(session.layerId).trim().length > 0 &&
      Boolean(this.state.selectedWorkspaceIdResolved())
    );
  }

  onDirectKeydown(event: KeyboardEvent, session: RepoChatSession): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (this.canSendDirect(session)) {
        void this.sendDirect(session);
      }
    }
  }

  async sendDirect(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const message = this.getDirectDraft(session.layerId).trim();
    if (!wsId || !message || this.isSendingLayer(session.layerId)) return;

    this.setLayerFlag(this.sendingLayers, session.layerId, true);
    try {
      const payload = this.buildSendPayload(message, [session.layerId]);
      const res = await this.api.sendRepoChatMessage(wsId, payload);
      if (wsId !== this.activeWorkspaceId) return;
      this.setDirectDraft(session.layerId, '');
      this.clearQuestionDraftsForLayer(session.layerId);
      if (Array.isArray(res.sessions) && res.sessions.length > 0) {
        this.mergeServerSessions(res.sessions);
      }
      this.pinnedBottom.set(session.layerId, true);
      this.setScrolledUp(session.layerId, false);
      this.scrollLayerToBottomSoon(session.layerId, true);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Nachricht an „${session.repoName}“ konnte nicht gesendet werden`),
      );
    } finally {
      this.setLayerFlag(this.sendingLayers, session.layerId, false);
    }
  }

  isStoppingLayer(layerId: string): boolean {
    return Boolean(this.stoppingLayers()[layerId]);
  }

  async stopSession(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.isStoppingLayer(session.layerId)) return;

    this.setLayerFlag(this.stoppingLayers, session.layerId, true);
    try {
      const res = await this.api.stopRepoChat(wsId, session.layerId);
      if (wsId !== this.activeWorkspaceId) return;
      if (res.session) {
        this.upsertSession(res.session);
      }
      this.toast.info(`Chat für „${session.repoName}“ gestoppt`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Chat für „${session.repoName}“ konnte nicht gestoppt werden`));
    } finally {
      this.setLayerFlag(this.stoppingLayers, session.layerId, false);
    }
  }

  async stopAll(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.stoppingAll()) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Alle ${this.runningCount()} laufenden Repo-Chats stoppen?`,
        body: 'Die laufenden Antworten werden in allen Repos sofort abgebrochen.',
        confirmLabel: 'Alle stoppen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.stoppingAll.set(true);
    try {
      const res = await this.api.stopAllRepoChats(wsId);
      if (wsId !== this.activeWorkspaceId) return;
      if (Array.isArray(res.sessions) && res.sessions.length > 0) {
        this.mergeServerSessions(res.sessions);
      }
      this.toast.info(
        res.stopped === 1 ? '1 laufender Repo-Chat gestoppt' : `${res.stopped} laufende Repo-Chats gestoppt`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Laufende Repo-Chats konnten nicht gestoppt werden'));
    } finally {
      this.stoppingAll.set(false);
    }
  }

  isResettingLayer(layerId: string): boolean {
    return Boolean(this.resettingLayers()[layerId]);
  }

  async resetSession(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.isResettingLayer(session.layerId)) return;

    if (session.messages.length > 0) {
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Chat für „${session.repoName}“ zurücksetzen?`,
          body: 'Der bisherige Gesprächsverlauf und die verknüpfte CLI-Session werden zurückgesetzt. Die nächste Nachricht startet eine frische Session.',
          confirmLabel: 'Zurücksetzen',
          cancelLabel: 'Abbrechen',
          danger: true,
        }),
      );
      if (!confirmed) return;
    }

    this.setLayerFlag(this.resettingLayers, session.layerId, true);
    try {
      const res = await this.api.resetRepoChat(wsId, session.layerId);
      if (wsId !== this.activeWorkspaceId) return;
      if (res.session) {
        this.upsertSession(res.session);
      }
      this.clearQuestionDraftsForLayer(session.layerId);
      this.dismissCardFallback(session.layerId);
      this.toast.success(`Neuer Chat für „${session.repoName}“ gestartet`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Chat für „${session.repoName}“ konnte nicht zurückgesetzt werden`),
      );
    } finally {
      this.setLayerFlag(this.resettingLayers, session.layerId, false);
    }
  }

  isTerminalLaunching(layerId: string): boolean {
    return Boolean(this.terminalLaunchingLayers()[layerId]);
  }

  async openInTerminal(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.isTerminalLaunching(session.layerId)) return;

    this.setLayerFlag(this.terminalLaunchingLayers, session.layerId, true);
    try {
      const body = this.buildTerminalBody();
      const res = await this.api.openRepoChatTerminal(wsId, session.layerId, body);
      if (wsId !== this.activeWorkspaceId) return;
      if (res.launched) {
        this.dismissCardFallback(session.layerId);
        const termName = res.terminal ? ` (${res.terminal})` : '';
        this.toast.success(`Terminal${termName} für „${session.repoName}“ geöffnet`);
      } else {
        const cmd = res.command || session.resumeCommand;
        this.cardFallbacks.update((map) => ({
          ...map,
          [session.layerId]: { ...res, command: cmd },
        }));
        const copied = await this.writeClipboard(cmd);
        this.toast.info(
          copied
            ? `Kein lokales Terminal verfügbar — Resume-Befehl für „${session.repoName}“ in Zwischenablage kopiert`
            : `Kein lokales Terminal verfügbar — Befehl wird im Chat-Panel angezeigt`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Terminal für „${session.repoName}“ konnte nicht geöffnet werden`),
      );
    } finally {
      this.setLayerFlag(this.terminalLaunchingLayers, session.layerId, false);
    }
  }

  async openAllInTerminals(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.openingAllTerminals()) return;

    const selected = this.selectedLayerIds();
    const concrete = this.sessions()
      .filter((s) => !s.readOnly)
      .map((s) => s.layerId);
    const targetLayers =
      selected.length > 0
        ? selected
        : concrete.length > 0
          ? concrete
          : this.sessions().map((s) => s.layerId);

    if (targetLayers.length === 0) return;

    this.openingAllTerminals.set(true);
    try {
      const res = await this.api.openRepoChatTerminals(wsId, {
        layerIds: targetLayers,
        ...this.buildTerminalBody(),
      });
      if (wsId !== this.activeWorkspaceId) return;
      const results = res.results ?? [];
      const launched = res.launchedCount ?? results.filter((r) => r.launched).length;
      const notLaunched = results.filter((r) => !r.launched);

      if (notLaunched.length > 0) {
        this.terminalFallbackResults.set(notLaunched);
        const combined = notLaunched.map((r) => r.command).filter(Boolean).join('\n');
        const copied = combined ? await this.writeClipboard(combined) : false;
        if (launched > 0) {
          this.toast.warning(
            `${launched} Terminal(s) geöffnet · ${notLaunched.length} als Befehl bereitgestellt`,
          );
        } else {
          this.toast.info(
            copied
              ? `${notLaunched.length} Terminal-Befehl(e) in Zwischenablage kopiert`
              : `${notLaunched.length} Terminal-Befehl(e) zum Kopieren bereitgestellt`,
          );
        }
      } else {
        this.terminalFallbackResults.set([]);
        this.toast.success(
          launched === 1
            ? '1 Terminal-Fenster geöffnet'
            : `${launched} Terminal-Fenster geöffnet`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Terminals konnten nicht geöffnet werden'));
    } finally {
      this.openingAllTerminals.set(false);
    }
  }

  async copyResumeCommand(session: RepoChatSession): Promise<void> {
    const cmd = session.resumeCommand?.trim();
    if (!cmd) {
      this.toast.warning(`Kein Resume-Befehl für „${session.repoName}“ vorhanden`);
      return;
    }
    await this.copyText(cmd, `Befehl für „${session.repoName}“ kopiert`);
  }

  async copyText(text: string, successMessage: string): Promise<void> {
    const ok = await this.writeClipboard(text);
    if (ok) {
      this.toast.success(successMessage);
    } else {
      this.toast.error('Zwischenablage nicht verfügbar — bitte Befehl manuell markieren');
    }
  }

  cardFallbackCommand(layerId: string): RepoChatTerminalResult | null {
    return this.cardFallbacks()[layerId] ?? null;
  }

  dismissCardFallback(layerId: string): void {
    this.cardFallbacks.update((map) => {
      if (!(layerId in map)) return map;
      const next = { ...map };
      delete next[layerId];
      return next;
    });
  }

  dismissTerminalFallbacks(): void {
    this.terminalFallbackResults.set([]);
  }

  onThreadScroll(event: Event, layerId: string): void {
    const el = event.target as HTMLElement | null;
    if (!el) return;
    const distanceToBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const pinned = distanceToBottom <= 48;
    this.pinnedBottom.set(layerId, pinned);
    this.setScrolledUp(layerId, !pinned);
  }

  isScrolledUp(layerId: string): boolean {
    return Boolean(this.scrolledUpLayers()[layerId]);
  }

  jumpToBottom(layerId: string): void {
    this.pinnedBottom.set(layerId, true);
    this.setScrolledUp(layerId, false);
    this.scrollLayerToBottomSoon(layerId, true);
  }

  roleLabel(session: RepoChatSession): string {
    const raw = (session.role || '').trim();
    const mapped = ROLE_LABELS[raw.toLowerCase()] ?? (raw || 'Repo');
    if (session.readOnly) {
      return mapped.toLowerCase().includes('read-only') ? mapped : `${mapped} · Read-Only`;
    }
    return mapped;
  }

  statusBadge(status: RepoChatSession['status']): ZBadgeStatus {
    switch (status) {
      case 'RUNNING':
        return 'info';
      case 'ERROR':
        return 'danger';
      default:
        return 'neutral';
    }
  }

  toolStatusBadge(status?: string): ZBadgeStatus {
    const s = (status || '').toLowerCase();
    if (s === 'ok' || s === 'done' || s === 'success' || s === 'completed') return 'success';
    if (s === 'error' || s === 'failed') return 'danger';
    if (s === 'running' || s === 'pending') return 'info';
    return 'neutral';
  }

  shortSessionId(id: string): string {
    const clean = id.trim();
    return clean.length > 10 ? `${clean.slice(0, 10)}…` : clean;
  }

  toolCallSummary(calls: RepoChatToolCall[]): string {
    const names = Array.from(new Set(calls.map((c) => c.name).filter(Boolean)));
    if (names.length <= 3) return names.join(', ');
    return `${names.slice(0, 3).join(', ')} +${names.length - 3}`;
  }

  isStreamingMessage(session: RepoChatSession, msg: RepoChatMessage, isLast: boolean): boolean {
    if (session.status !== 'RUNNING' || msg.role !== 'assistant') return false;
    if (session.activeMessageId) {
      return msg.id === session.activeMessageId;
    }
    return isLast;
  }

  hasMessageFooter(msg: RepoChatMessage): boolean {
    return (
      msg.role === 'assistant' &&
      ((msg.durationSec !== undefined && msg.durationSec > 0) ||
        (msg.tokens !== undefined && msg.tokens > 0) ||
        (msg.costUsd !== undefined && msg.costUsd > 0))
    );
  }

  formatTokens(n: number): string {
    return this.numberFormatter.format(Math.round(n));
  }

  formatCost(usd: number): string {
    return `$${this.costFormatter.format(usd)}`;
  }

  formatDuration(sec: number): string {
    if (sec < 60) {
      return `${sec.toFixed(sec < 10 ? 1 : 0).replace('.', ',')} s`;
    }
    const mins = Math.floor(sec / 60);
    const rem = Math.round(sec % 60);
    return `${mins}m ${rem}s`;
  }

  formatTime(iso?: string): string {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    return d.toLocaleTimeString('de-DE', {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  }

  private async loadSessions(wsId: string, resetSelection: boolean): Promise<void> {
    const seq = ++this.loadSeq;
    this.loading.set(true);
    this.loadError.set('');

    try {
      const res = await this.api.listRepoChats(wsId);
      if (seq !== this.loadSeq || wsId !== this.activeWorkspaceId) return;

      const list = (res.sessions ?? []).map((s) => this.normalizeSession(s));
      if (resetSelection) {
        this.sessions.set(list);
      } else {
        this.mergeServerSessions(list);
      }

      const validIds = new Set(list.map((s) => s.layerId));
      const currentSelected = this.selectedLayerIds().filter((id) => validIds.has(id));
      if (resetSelection || currentSelected.length === 0) {
        const concrete = list.filter((s) => !s.readOnly).map((s) => s.layerId);
        this.selectedLayerIds.set(concrete.length > 0 ? concrete : list.map((s) => s.layerId));
      } else {
        this.selectedLayerIds.set(currentSelected);
      }

      const currentFocus = this.focusedLayerId();
      if (!currentFocus || !validIds.has(currentFocus)) {
        const firstConcrete = list.find((s) => !s.readOnly) ?? list[0];
        this.focusedLayerId.set(firstConcrete?.layerId ?? '');
      }

      for (const s of list) {
        if (!this.pinnedBottom.has(s.layerId)) {
          this.pinnedBottom.set(s.layerId, true);
        }
      }

      this.scrollAllPinnedSoon();
      if (this.shouldFocusComposer) {
        this.shouldFocusComposer = false;
        this.focusBroadcastInputSoon();
      }
    } catch (err: unknown) {
      if (seq !== this.loadSeq || wsId !== this.activeWorkspaceId) return;
      this.loadError.set(extractError(err, 'Repo-Chats konnten nicht geladen werden.'));
    } finally {
      if (seq === this.loadSeq) {
        this.loading.set(false);
      }
    }
  }

  private applyRepoChatEvent(wsId: string, ev: BusEvent): void {
    const data = ev.data ?? {};
    const kind = typeof data['kind'] === 'string' ? data['kind'] : '';
    const sessionObj = data['session'] as RepoChatSession | undefined;
    const layerId =
      (typeof data['layerId'] === 'string' ? data['layerId'] : '') || sessionObj?.layerId || '';

    if (kind === 'questions') {
      if (sessionObj && sessionObj.layerId) {
        this.upsertSession(this.normalizeSession(sessionObj), true);
        this.scrollLayerToBottomSoon(sessionObj.layerId, true);
        return;
      }
      const rawQuestions = data['questions'] as RepoChatQuestion[] | undefined;
      if (layerId && Array.isArray(rawQuestions)) {
        const normalizedQuestions = this.normalizeQuestions(rawQuestions);
        this.sessions.update((list) =>
          list.map((s) =>
            s.layerId === layerId ? { ...s, pendingQuestions: normalizedQuestions } : s,
          ),
        );
        this.scrollLayerToBottomSoon(layerId, true);
        return;
      }
      void this.loadSessions(wsId, false);
      return;
    }

    if (kind === 'start' || kind === 'done' || kind === 'error' || kind === 'reset' || kind === 'stop') {
      if (kind === 'reset' && layerId) {
        this.clearQuestionDraftsForLayer(layerId);
      }
      if (sessionObj && sessionObj.layerId) {
        const normalized = this.normalizeSession(sessionObj);
        this.upsertSession(normalized, kind !== 'start');
        const hasNewQuestions = kind === 'done' && this.pendingQuestionsFor(normalized).length > 0;
        this.scrollLayerToBottomSoon(sessionObj.layerId, hasNewQuestions);
        return;
      }
      if (kind === 'done' || kind === 'error' || kind === 'reset') {
        void this.loadSessions(wsId, false);
      }
      return;
    }

    if (kind === 'delta' && layerId) {
      const delta =
        typeof data['delta'] === 'string'
          ? data['delta']
          : typeof ev.message === 'string'
            ? ev.message
            : '';
      const fullContent = typeof data['content'] === 'string' ? data['content'] : undefined;
      if (!delta && !fullContent) return;
      const messageId = typeof data['messageId'] === 'string' ? data['messageId'] : '';
      const providerSessionId =
        typeof data['providerSessionId'] === 'string' ? data['providerSessionId'] : '';
      const resumeCommand =
        typeof data['resumeCommand'] === 'string' ? data['resumeCommand'] : '';
      this.appendDelta(layerId, delta, fullContent, messageId, providerSessionId, resumeCommand, ev);
      this.scrollLayerToBottomSoon(layerId);
      return;
    }

    if (kind === 'tool' && layerId) {
      const rawTool = data['toolCall'] as Partial<RepoChatToolCall> | undefined;
      const name =
        (typeof rawTool?.name === 'string' && rawTool.name) ||
        (typeof data['tool'] === 'string' && data['tool']) ||
        (typeof data['name'] === 'string' && data['name']) ||
        'tool';
      const detail =
        typeof rawTool?.detail === 'string'
          ? rawTool.detail
          : typeof data['detail'] === 'string'
            ? data['detail']
            : ev.message || undefined;
      const status =
        typeof rawTool?.status === 'string'
          ? rawTool.status
          : typeof data['status'] === 'string'
            ? data['status']
            : undefined;
      const timestamp =
        typeof rawTool?.timestamp === 'string' && rawTool.timestamp
          ? rawTool.timestamp
          : ev.timestamp || new Date().toISOString();
      const messageId = typeof data['messageId'] === 'string' ? data['messageId'] : '';

      if (sessionObj && sessionObj.layerId) {
        this.upsertSession(this.normalizeSession(sessionObj), false);
      }
      this.appendToolCall(layerId, { name, detail, status, timestamp }, messageId, ev);
      this.scrollLayerToBottomSoon(layerId);
    }
  }

  private appendDelta(
    layerId: string,
    delta: string,
    fullContent: string | undefined,
    messageId: string,
    providerSessionId: string,
    resumeCommand: string,
    ev: BusEvent,
  ): void {
    this.sessions.update((list) =>
      list.map((session) => {
        if (session.layerId !== layerId) return session;
        const messages = [...session.messages];
        const targetId = messageId || session.activeMessageId || '';
        let idx = targetId ? messages.findIndex((m) => m.id === targetId) : -1;
        if (idx === -1 && messages.length > 0 && messages[messages.length - 1].role === 'assistant') {
          idx = messages.length - 1;
        }

        const nextProviderSessionId = providerSessionId || session.providerSessionId;
        const nextResumeCommand = resumeCommand || session.resumeCommand;

        if (idx === -1) {
          const newId = targetId || `live-${ev.id || Date.now()}`;
          messages.push({
            id: newId,
            role: 'assistant',
            content: fullContent ?? delta,
            provider: ev.provider || session.provider,
            model: session.model,
            createdAt: ev.timestamp || new Date().toISOString(),
          });
          return {
            ...session,
            status: 'RUNNING',
            activeMessageId: newId,
            providerSessionId: nextProviderSessionId,
            resumeCommand: nextResumeCommand,
            messages,
            updatedAt: ev.timestamp || session.updatedAt,
          };
        }

        const existing = messages[idx];
        const nextContent =
          fullContent !== undefined && fullContent.length >= existing.content.length
            ? fullContent
            : `${existing.content}${delta}`;
        messages[idx] = {
          ...existing,
          content: nextContent,
        };
        return {
          ...session,
          status: 'RUNNING',
          activeMessageId: existing.id,
          providerSessionId: nextProviderSessionId,
          resumeCommand: nextResumeCommand,
          messages,
          updatedAt: ev.timestamp || session.updatedAt,
        };
      }),
    );
  }

  private appendToolCall(
    layerId: string,
    toolCall: RepoChatToolCall,
    messageId: string,
    ev: BusEvent,
  ): void {
    this.sessions.update((list) =>
      list.map((session) => {
        if (session.layerId !== layerId) return session;
        const messages = [...session.messages];
        const targetId = messageId || session.activeMessageId || '';
        let idx = targetId ? messages.findIndex((m) => m.id === targetId) : -1;
        if (idx === -1 && messages.length > 0 && messages[messages.length - 1].role === 'assistant') {
          idx = messages.length - 1;
        }

        if (idx === -1) {
          const newId = targetId || `live-${ev.id || Date.now()}`;
          messages.push({
            id: newId,
            role: 'assistant',
            content: '',
            toolCalls: [toolCall],
            provider: ev.provider || session.provider,
            model: session.model,
            createdAt: ev.timestamp || new Date().toISOString(),
          });
          return {
            ...session,
            status: 'RUNNING',
            activeMessageId: newId,
            messages,
            updatedAt: ev.timestamp || session.updatedAt,
          };
        }

        const existing = messages[idx];
        const prevCalls = existing.toolCalls ?? [];
        const duplicate = prevCalls.some(
          (c) =>
            c.name === toolCall.name &&
            c.detail === toolCall.detail &&
            c.timestamp === toolCall.timestamp,
        );
        if (duplicate) return session;

        messages[idx] = {
          ...existing,
          toolCalls: [...prevCalls, toolCall],
        };
        return {
          ...session,
          status: 'RUNNING',
          activeMessageId: existing.id,
          messages,
          updatedAt: ev.timestamp || session.updatedAt,
        };
      }),
    );
  }

  private upsertSession(incoming: RepoChatSession, authoritative = true): void {
    const normalized = this.normalizeSession(incoming);
    this.sessions.update((list) => {
      const idx = list.findIndex((s) => s.layerId === normalized.layerId);
      if (idx === -1) {
        return [...list, normalized];
      }
      const merged = authoritative
        ? normalized
        : this.mergeSingleSession(list[idx], normalized);
      return list.map((s, i) => (i === idx ? merged : s));
    });
  }

  private upsertSessions(incoming: RepoChatSession[], authoritative = false): void {
    const normalizedList = incoming.map((s) => this.normalizeSession(s));
    const incomingByLayer = new Map(normalizedList.map((s) => [s.layerId, s]));
    this.sessions.update((current) => {
      const next = current.map((cur) => {
        const inc = incomingByLayer.get(cur.layerId);
        if (!inc) return cur;
        incomingByLayer.delete(cur.layerId);
        return authoritative ? inc : this.mergeSingleSession(cur, inc);
      });
      for (const extra of incomingByLayer.values()) {
        next.push(extra);
      }
      return next;
    });
  }

  private mergeServerSessions(incoming: RepoChatSession[]): void {
    const normalizedList = incoming.map((s) => this.normalizeSession(s));
    this.sessions.update((current) => {
      const currentByLayer = new Map(current.map((s) => [s.layerId, s]));
      return normalizedList.map((inc) => {
        const cur = currentByLayer.get(inc.layerId);
        return cur ? this.mergeSingleSession(cur, inc) : inc;
      });
    });
  }

  /**
   * Preserves already-streamed live deltas when an HTTP response arrives slightly
   * after the first WebSocket chunks for the same active message.
   */
  private mergeSingleSession(cur: RepoChatSession, inc: RepoChatSession): RepoChatSession {
    if (
      cur.status === 'RUNNING' &&
      inc.status === 'RUNNING' &&
      cur.activeMessageId &&
      cur.activeMessageId === inc.activeMessageId
    ) {
      const curMsg = cur.messages.find((m) => m.id === cur.activeMessageId);
      const incMsg = inc.messages.find((m) => m.id === inc.activeMessageId);
      if (curMsg && incMsg) {
        const curLen = curMsg.content.length;
        const incLen = incMsg.content.length;
        const curTools = curMsg.toolCalls ?? [];
        const incTools = incMsg.toolCalls ?? [];
        if (curLen > incLen || curTools.length > incTools.length) {
          return {
            ...inc,
            messages: inc.messages.map((m) =>
              m.id === inc.activeMessageId
                ? {
                    ...m,
                    content: curLen > incLen ? curMsg.content : m.content,
                    toolCalls: curTools.length > incTools.length ? curTools : m.toolCalls,
                  }
                : m,
            ),
          };
        }
      }
    }

    // If a WS done/error event already completed this exact turn before the POST /send response returned.
    if (
      cur.status !== 'RUNNING' &&
      inc.status === 'RUNNING' &&
      cur.updatedAt &&
      inc.updatedAt &&
      Date.parse(cur.updatedAt) > Date.parse(inc.updatedAt) &&
      cur.messages.length >= inc.messages.length
    ) {
      return cur;
    }

    return inc;
  }

  private normalizeSession(s: RepoChatSession): RepoChatSession {
    const rawMessages = Array.isArray(s.messages) ? s.messages : [];
    const messages = rawMessages.map((msg) =>
      Array.isArray(msg.questions)
        ? { ...msg, questions: this.normalizeQuestions(msg.questions) }
        : msg,
    );
    return {
      ...s,
      messages,
      pendingQuestions: this.normalizeQuestions(s.pendingQuestions),
      resumeCommand: s.resumeCommand ?? '',
    };
  }

  private normalizeQuestions(list?: RepoChatQuestion[] | null): RepoChatQuestion[] {
    if (!Array.isArray(list)) return [];
    return list.map((q, idx) => ({
      ...q,
      id: q.id?.trim() || `q-${idx}`,
      options: Array.isArray(q.options)
        ? q.options.map((opt, optIdx) => ({
            ...opt,
            id: opt.id?.trim() || `opt-${idx}-${optIdx}`,
          }))
        : [],
    }));
  }

  private questionDraftKey(layerId: string, questionId: string): string {
    return `${layerId}:${questionId}`;
  }

  private buildLayerAnswers(session: RepoChatSession): RepoChatQuestionAnswer[] {
    const out: RepoChatQuestionAnswer[] = [];
    for (const q of this.pendingQuestionsFor(session)) {
      const draft = this.getQuestionDraft(session.layerId, q.id);
      const selectedLabels = draft.selectedLabels.map((l) => l.trim()).filter(Boolean);
      const customText = draft.customText.trim();
      if (selectedLabels.length === 0 && !customText) continue;
      const answer: RepoChatQuestionAnswer = {
        questionId: q.id,
        question: q.question,
      };
      if (selectedLabels.length > 0) answer.selectedLabels = selectedLabels;
      if (customText) answer.customText = customText;
      out.push(answer);
    }
    return out;
  }

  private buildSendPayload(
    message: string,
    layerIds: string[],
  ): {
    layerIds: string[];
    message: string;
    provider?: string;
    model?: string;
  } {
    const body: {
      layerIds: string[];
      message: string;
      provider?: string;
      model?: string;
    } = {
      layerIds,
      message,
    };
    const provider = this.selectedProvider().trim();
    const model = this.selectedModel().trim();
    if (provider) body.provider = provider;
    if (model) body.model = model;
    return body;
  }

  private buildTerminalBody(): { provider?: string; model?: string } {
    const body: { provider?: string; model?: string } = {};
    const provider = this.selectedProvider().trim();
    const model = this.selectedModel().trim();
    if (provider) body.provider = provider;
    if (model) body.model = model;
    return body;
  }

  private setLayerFlag(
    sig: ReturnType<typeof signal<Record<string, boolean>>>,
    layerId: string,
    value: boolean,
  ): void {
    sig.update((map) => {
      if (value) {
        return { ...map, [layerId]: true };
      }
      if (!(layerId in map)) return map;
      const next = { ...map };
      delete next[layerId];
      return next;
    });
  }

  private setScrolledUp(layerId: string, scrolledUp: boolean): void {
    this.scrolledUpLayers.update((map) => {
      if (Boolean(map[layerId]) === scrolledUp) return map;
      return { ...map, [layerId]: scrolledUp };
    });
  }

  private scrollLayerToBottomSoon(layerId: string, force = false): void {
    if (!force && this.pinnedBottom.get(layerId) === false) return;
    queueMicrotask(() => {
      const root = this.hostEl.nativeElement;
      const containers = root.querySelectorAll<HTMLElement>('.rc-messages');
      for (const el of containers) {
        if (el.dataset['layerId'] === layerId) {
          el.scrollTop = el.scrollHeight;
        }
      }
    });
  }

  private scrollAllPinnedSoon(): void {
    queueMicrotask(() => {
      const root = this.hostEl.nativeElement;
      const containers = root.querySelectorAll<HTMLElement>('.rc-messages');
      for (const el of containers) {
        const layerId = el.dataset['layerId'] ?? '';
        if (!layerId || this.pinnedBottom.get(layerId) !== false) {
          el.scrollTop = el.scrollHeight;
        }
      }
    });
  }

  private focusBroadcastInputSoon(): void {
    queueMicrotask(() => {
      const el = this.broadcastInput()?.nativeElement;
      if (el) {
        el.focus();
        el.scrollIntoView({ block: 'nearest' });
      }
    });
  }

  private async writeClipboard(text: string): Promise<boolean> {
    if (!text) return false;
    try {
      if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        return true;
      }
    } catch {
      // Fallback below
    }
    try {
      if (typeof document === 'undefined') return false;
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      const ok = document.execCommand('copy');
      document.body.removeChild(ta);
      return ok;
    } catch {
      return false;
    }
  }

  private readStoredViewMode(): RepoChatViewMode {
    try {
      return localStorage.getItem(VIEW_MODE_STORAGE_KEY) === 'focus' ? 'focus' : 'split';
    } catch {
      return 'split';
    }
  }

  private persistViewMode(mode: RepoChatViewMode): void {
    try {
      localStorage.setItem(VIEW_MODE_STORAGE_KEY, mode);
    } catch {
      // ignore storage restrictions
    }
  }
}
