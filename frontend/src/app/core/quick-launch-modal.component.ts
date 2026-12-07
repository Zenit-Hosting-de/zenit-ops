import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZBadge,
  ZButton,
  ZDialog,
  ZField,
  ZIcon,
  ZInput,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from './api.service';
import { LayerConfig, SavedTemplate, TaskPriority, Workspace } from './models';
import { WorkstationStateService } from './stream.service';
import { extractError } from './utils/error.util';

export type QuickLaunchTab = 'pipeline' | 'prompt' | 'task';

const TAB_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'pipeline', label: 'Pipeline starten' },
  { value: 'prompt', label: 'Agent-Prompt' },
  { value: 'task', label: 'Quick-Task' },
];

const PRIORITY_OPTIONS: readonly { value: TaskPriority; label: string }[] = [
  { value: 'low', label: 'Niedrig' },
  { value: 'medium', label: 'Normal' },
  { value: 'high', label: 'Hoch' },
  { value: 'critical', label: 'Kritisch' },
];

@Component({
  selector: 'app-quick-launch-modal',
  standalone: true,
  imports: [ZBadge, ZButton, ZField, ZIcon, ZInput, ZSegment, ZSelect, ZToggle],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    '(document:keydown)': 'onDocumentKeydown($event)',
  },
  styles: [
    `
      .ql-backdrop {
        position: fixed;
        inset: 0;
        z-index: var(--z-overlay);
        display: flex;
        align-items: flex-start;
        justify-content: center;
        padding: var(--space-7) var(--space-4) var(--space-4);
        background: var(--scrim);
      }

      .ql-dialog {
        width: 100%;
        max-width: calc(var(--space-9) * 6.8);
        display: grid;
        grid-template-rows: auto minmax(0, 1fr) auto;
        max-height: 84vh;
        background: var(--surface);
        border: 1px solid var(--border-control);
        border-radius: var(--radius-md);
        box-shadow: var(--shadow-overlay);
        color: var(--text);
        overflow: hidden;
      }

      .ql-header {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
        padding: var(--space-3) var(--space-4);
        background: var(--surface-raised);
        border-bottom: 1px solid var(--border);
      }

      .ql-header__lead {
        display: flex;
        align-items: center;
        gap: var(--space-3);
        min-width: 0;
      }

      .ql-header__icon {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        width: var(--control-md);
        height: var(--control-md);
        border-radius: var(--radius-sm);
        background: var(--accent-subtle);
        color: var(--accent-text);
        flex-shrink: 0;
      }

      .ql-header__titles {
        display: grid;
        gap: 2px;
        min-width: 0;
      }

      .ql-title {
        margin: 0;
        color: var(--text);
      }

      .ql-subtitle {
        margin: 0;
        color: var(--text-muted);
      }

      .ql-body {
        overflow-y: auto;
        padding: var(--space-4);
        display: grid;
        gap: var(--space-4);
        align-content: start;
      }

      .ql-top-controls {
        display: grid;
        gap: var(--space-3);
      }

      .ql-row-2 {
        display: grid;
        gap: var(--space-3);
        grid-template-columns: minmax(0, 1fr);
      }

      @media (min-width: 600px) {
        .ql-row-2 {
          grid-template-columns: repeat(2, minmax(0, 1fr));
        }
      }

      .ql-textarea {
        min-height: calc(var(--space-9) * 1.25);
        resize: vertical;
      }

      .ql-textarea--compact {
        min-height: calc(var(--space-8) * 1.25);
        resize: vertical;
      }

      .ql-chips-block {
        display: grid;
        gap: var(--space-2);
      }

      .ql-chips-header {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .ql-save-tpl-row {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        padding: var(--space-2);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
      }

      .ql-save-tpl-input {
        flex: 1 1 180px;
        min-width: 0;
      }

      .ql-chips {
        display: flex;
        flex-wrap: wrap;
        gap: var(--space-2);
      }

      .ql-chip-wrap {
        display: inline-flex;
        align-items: stretch;
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
        background: var(--surface-raised);
        overflow: hidden;
        transition: border-color 120ms ease;
      }

      .ql-chip-wrap:hover {
        border-color: var(--border-control);
      }

      .ql-chip {
        display: inline-flex;
        align-items: center;
        gap: var(--space-1);
        padding: var(--space-1) var(--space-2);
        border: 0;
        background: transparent;
        color: var(--text-muted);
        cursor: pointer;
        font-family: var(--font-body);
        transition: background-color 120ms ease, color 120ms ease;
      }

      .ql-chip:hover {
        background: var(--surface-hover);
        color: var(--text);
      }

      .ql-chip:focus-visible,
      .ql-chip-del:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: -2px;
      }

      .ql-chip-del {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        padding: 0 var(--space-2);
        border: 0;
        border-left: 1px solid var(--border);
        background: transparent;
        color: var(--text-subtle);
        cursor: pointer;
        font-size: 13px;
        line-height: 1;
        transition: background-color 120ms ease, color 120ms ease;
      }

      .ql-chip-del:hover:not(:disabled) {
        background: var(--danger-subtle);
        color: var(--danger);
      }

      .ql-chip-del:disabled {
        opacity: 0.5;
        cursor: wait;
      }

      .ql-toggles {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-4);
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
      }

      .ql-toggle-item {
        display: inline-flex;
        align-items: center;
        gap: var(--space-2);
      }

      .ql-provider-strip {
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

      .ql-notice {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
        padding: var(--space-3);
        background: var(--warning-subtle);
        border: 1px solid var(--border);
        border-left: 3px solid var(--warning);
        border-radius: var(--radius-sm);
      }

      .ql-error {
        padding: var(--space-2) var(--space-3);
        background: var(--danger-subtle);
        border: 1px solid var(--border);
        border-left: 3px solid var(--danger);
        border-radius: var(--radius-sm);
        color: var(--text);
      }

      .ql-footer {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
        padding: var(--space-3) var(--space-4);
        background: var(--bg);
        border-top: 1px solid var(--border);
      }

      .ql-footer__hint {
        display: inline-flex;
        align-items: center;
        gap: var(--space-2);
        color: var(--text-subtle);
      }

      .ql-footer__actions {
        display: inline-flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
      }

      .ql-kbd {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        padding: 0 var(--space-2);
        min-height: var(--space-4);
        border: 1px solid var(--border-control);
        border-radius: var(--radius-sm);
        background: var(--surface-raised);
        color: var(--text-muted);
        font-family: var(--font-mono);
      }
    `,
  ],
  template: `
    @if (isOpen()) {
      <div class="ql-backdrop" role="presentation" (click)="onBackdropClick($event)">
        <div
          class="ql-dialog"
          role="dialog"
          aria-modal="true"
          aria-labelledby="ql-dialog-title"
          (click)="$event.stopPropagation()"
        >
          <header class="ql-header">
            <div class="ql-header__lead">
              <span class="ql-header__icon" aria-hidden="true">
                <z-icon name="rocket_launch" size="md" />
              </span>
              <div class="ql-header__titles">
                <h2 id="ql-dialog-title" class="title-sm ql-title">Schnellstart</h2>
                <p class="caption ql-subtitle">
                  Pipeline, Agent-Prompt oder Quick-Task direkt von überall starten.
                </p>
              </div>
            </div>
            <button
              zBtn="ghost"
              size="sm"
              type="button"
              aria-label="Schnellstart schließen"
              (click)="close()"
            >
              <z-icon name="close" size="sm" />
            </button>
          </header>

          <div class="ql-body">
            <div class="ql-top-controls">
              <z-segment
                [options]="tabOptions"
                [value]="activeTab()"
                (valueChange)="onTabChange($event)"
                ariaLabel="Schnellstart-Aktion wählen"
              />

              @if (state.workspaces().length === 0) {
                <div class="ql-notice">
                  <span class="body-sm">
                    Noch kein Workspace eingerichtet. Lege zuerst ein Projekt an.
                  </span>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="goToSetup()"
                  >
                    <z-icon name="add_circle" size="sm" />
                    Projekt einrichten
                  </button>
                </div>
              } @else {
                <div class="ql-row-2">
                  <z-field label="Workspace" for="ql-workspace">
                    <z-select size="sm">
                      <select
                        id="ql-workspace"
                        [value]="selectedWsId()"
                        (change)="onWorkspaceChange($event)"
                      >
                        @for (ws of state.workspaces(); track ws.id) {
                          <option [value]="ws.id" [selected]="ws.id === selectedWsId()">
                            {{ ws.name }}{{ ws.group ? ' · ' + ws.group : '' }}
                          </option>
                        }
                      </select>
                    </z-select>
                  </z-field>

                  @if (activeTab() === 'pipeline') {
                    <z-field
                      label="Start-Ebene"
                      for="ql-start-layer"
                      [hint]="
                        selectedLayerIsHub()
                          ? 'Steuerer-Hub erkannt — verteilt Subtasks automatisch an passende Repos.'
                          : workspaceLayers().length > 0
                            ? 'Einstiegs-Ebene für diesen Pipeline-Lauf.'
                            : 'Für Pipelines mindestens eine Ebene konfigurieren.'
                      "
                    >
                      <z-select size="sm">
                        <select
                          id="ql-start-layer"
                          [value]="startLayer()"
                          [disabled]="workspaceLayers().length === 0"
                          (change)="onStartLayerChange($event)"
                        >
                          @if (workspaceLayers().length === 0) {
                            <option value="">Keine Ebenen konfiguriert</option>
                          } @else {
                            @for (layer of workspaceLayers(); track layer.id) {
                              <option [value]="layer.id" [selected]="layer.id === startLayer()">
                                {{ layer.name || layer.id }}{{ isOrchestratorLayer(layer) ? ' (Steuerer-Hub)' : '' }}
                              </option>
                            }
                          }
                        </select>
                      </z-select>
                    </z-field>
                  } @else if (activeTab() === 'prompt') {
                    <div class="ql-provider-strip">
                      <div>
                        <div class="caption z-subtle">Aktiver AI-Provider</div>
                        <div class="body-sm z-mono">{{ state.activeProvider() }}</div>
                      </div>
                      <z-badge status="info" [dot]="true">Einzel-Agent</z-badge>
                    </div>
                  } @else {
                    <z-field label="Priorität" for="ql-task-priority">
                      <z-select size="sm">
                        <select
                          id="ql-task-priority"
                          [value]="taskPriority()"
                          (change)="onTaskPriorityChange($event)"
                        >
                          @for (p of priorityOptions; track p.value) {
                            <option [value]="p.value" [selected]="p.value === taskPriority()">
                              {{ p.label }}
                            </option>
                          }
                        </select>
                      </z-select>
                    </z-field>
                  }
                </div>
              }
            </div>

            <div class="ql-chips-block">
              <div class="ql-chips-header">
                <span class="caption z-subtle">Gespeicherte Vorlagen</span>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="toggleSaveTemplate()"
                >
                  <z-icon name="bookmark_add" size="sm" />
                  Als Vorlage speichern
                </button>
              </div>

              @if (saveTemplateOpen()) {
                <div class="ql-save-tpl-row">
                  <input
                    zInput
                    type="text"
                    class="ql-save-tpl-input"
                    aria-label="Vorlagenname"
                    placeholder="Name der Vorlage…"
                    [value]="templateName()"
                    (input)="onTemplateNameInput($event)"
                    (keydown.enter)="saveCurrentAsTemplate()"
                  />
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="savingTemplate()"
                    [disabled]="!canSaveTemplate()"
                    (click)="saveCurrentAsTemplate()"
                  >
                    <z-icon name="save" size="sm" />
                    Speichern
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="closeSaveTemplate()"
                  >
                    Abbrechen
                  </button>
                </div>
              }

              @if (visibleTemplates().length > 0) {
                <div class="ql-chips">
                  @for (tpl of visibleTemplates(); track tpl.id) {
                    <span class="ql-chip-wrap">
                      <button
                        type="button"
                        class="ql-chip caption"
                        [title]="tpl.description || tpl.title"
                        (click)="applyTemplate(tpl)"
                      >
                        <z-icon name="bookmark" size="sm" />
                        <span>{{ tpl.title }}</span>
                      </button>
                      @if (!tpl.builtin) {
                        <button
                          type="button"
                          class="ql-chip-del caption"
                          [disabled]="deletingTemplateId() === tpl.id"
                          [attr.aria-label]="'Vorlage ' + tpl.title + ' löschen'"
                          title="Vorlage löschen"
                          (click)="deleteTemplate($event, tpl)"
                        >
                          ×
                        </button>
                      }
                    </span>
                  }
                </div>
              }
            </div>

            @if (activeTab() === 'pipeline') {
              @if (state.workspaces().length > 0 && workspaceLayers().length === 0) {
                <div class="ql-notice">
                  <span class="body-sm">
                    Dieser Workspace hat noch keine Pipeline-Ebenen. Konfiguriere Ebenen unter „Pipelines“ oder starte einen Agent-Prompt.
                  </span>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="openPipelinesConfig()"
                  >
                    <z-icon name="alt_route" size="sm" />
                    Ebenen einrichten
                  </button>
                </div>
              }

              <z-field
                label="Aufgabe / Ticket"
                for="ql-pipeline-ticket"
                hint="Beschreibe das gewünschte Feature, den Bugfix oder das Refactoring über alle betroffenen Ebenen."
              >
                <textarea
                  #pipelineInput
                  zInput
                  id="ql-pipeline-ticket"
                  class="ql-textarea"
                  placeholder="z. B. Neuen Endpunkt für Audit-Logs im Backend ergänzen und Filter-Ansicht im Frontend anbinden…"
                  [value]="ticket()"
                  (input)="onTicketInput($event)"
                ></textarea>
              </z-field>

              <div class="ql-toggles">
                <div class="ql-toggle-item">
                  <z-toggle
                    [checked]="autoPlan()"
                    (checkedChange)="autoPlan.set($event)"
                    ariaLabel="Auto-Plan vor Start ausführen"
                  />
                  <div>
                    <div class="body-sm">Auto-Plan</div>
                    <div class="caption z-subtle">Zerlegt das Ticket vorab in gezielte Ebenen-Aufgaben</div>
                  </div>
                </div>

                <div class="ql-toggle-item">
                  <z-toggle
                    [checked]="useWorktrees()"
                    (checkedChange)="useWorktrees.set($event)"
                    ariaLabel="Isolierte Git Worktrees verwenden"
                  />
                  <div>
                    <div class="body-sm">Git Worktrees</div>
                    <div class="caption z-subtle">Arbeitet sauber auf isolierten Branches</div>
                  </div>
                </div>
              </div>
            } @else if (activeTab() === 'prompt') {
              <z-field
                label="Agent-Prompt"
                for="ql-prompt-input"
                hint="Startet sofort einen einzelnen Agent-Job im gewählten Workspace und öffnet Mission Control."
              >
                <textarea
                  #promptInput
                  zInput
                  id="ql-prompt-input"
                  class="ql-textarea"
                  placeholder="z. B. Analysiere die Fehlerbehandlung im API-Client und ergänze fehlende Unit-Tests…"
                  [value]="promptText()"
                  (input)="onPromptInput($event)"
                ></textarea>
              </z-field>
            } @else {
              <z-field label="Titel" for="ql-task-title">
                <input
                  #taskTitleInput
                  zInput
                  id="ql-task-title"
                  type="text"
                  placeholder="Kurzer, präziser Aufgabentitel…"
                  [value]="taskTitle()"
                  (input)="onTaskTitleInput($event)"
                />
              </z-field>

              @if (workspaceLayers().length > 0) {
                <z-field label="Ziel-Ebene (optional)" for="ql-task-layer">
                  <z-select size="sm">
                    <select
                      id="ql-task-layer"
                      [value]="taskTargetLayer()"
                      (change)="onTaskLayerChange($event)"
                    >
                      <option value="">Keine bestimmte Ebene</option>
                      @for (layer of workspaceLayers(); track layer.id) {
                        <option [value]="layer.id" [selected]="layer.id === taskTargetLayer()">
                          {{ layer.name || layer.id }}
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>
              }

              <z-field label="Beschreibung (optional)" for="ql-task-desc">
                <textarea
                  zInput
                  id="ql-task-desc"
                  class="ql-textarea--compact"
                  placeholder="Akzeptanzkriterien, Kontext oder relevante Dateien…"
                  [value]="taskDescription()"
                  (input)="onTaskDescInput($event)"
                ></textarea>
              </z-field>
            }

            @if (errorMsg()) {
              <div class="ql-error body-sm" role="alert">{{ errorMsg() }}</div>
            }
          </div>

          <footer class="ql-footer">
            <span class="ql-footer__hint caption">
              <kbd class="ql-kbd mono-sm">{{ submitShortcutHint }}</kbd>
              <span>Starten</span>
              <kbd class="ql-kbd mono-sm">Esc</kbd>
              <span>Schließen</span>
            </span>

            <div class="ql-footer__actions">
              <button zBtn="ghost" size="sm" type="button" (click)="close()">
                Abbrechen
              </button>
              @if (activeTab() === 'task') {
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [disabled]="!canSubmit() || submitting()"
                  (click)="submitTask(true)"
                >
                  <z-icon name="view_kanban" size="sm" />
                  Anlegen &amp; Board öffnen
                </button>
              }
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="submitting()"
                [disabled]="!canSubmit()"
                (click)="submit()"
              >
                <z-icon [name]="submitIcon()" size="sm" />
                {{ submitLabel() }}
              </button>
            </div>
          </footer>
        </div>
      </div>
    }
  `,
})
export class QuickLaunchModalComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly router = inject(Router);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  private readonly pipelineInput = viewChild<ElementRef<HTMLTextAreaElement>>('pipelineInput');
  private readonly promptInput = viewChild<ElementRef<HTMLTextAreaElement>>('promptInput');
  private readonly taskTitleInput = viewChild<ElementRef<HTMLInputElement>>('taskTitleInput');

  readonly opened = output<void>();

  readonly tabOptions = TAB_OPTIONS;
  readonly priorityOptions = PRIORITY_OPTIONS;
  readonly isMac =
    typeof navigator !== 'undefined' && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  readonly submitShortcutHint = this.isMac ? '⌘↵' : 'Ctrl+↵';

  readonly isOpen = signal<boolean>(false);
  readonly activeTab = signal<QuickLaunchTab>('pipeline');
  readonly selectedWsId = signal<string>('');
  readonly startLayer = signal<string>('');
  readonly ticket = signal<string>('');
  readonly autoPlan = signal<boolean>(true);
  readonly useWorktrees = signal<boolean>(true);
  readonly promptText = signal<string>('');
  readonly taskTitle = signal<string>('');
  readonly taskDescription = signal<string>('');
  readonly taskPriority = signal<TaskPriority>('medium');
  readonly taskTargetLayer = signal<string>('');
  readonly templates = signal<SavedTemplate[]>([]);
  readonly saveTemplateOpen = signal<boolean>(false);
  readonly templateName = signal<string>('');
  readonly savingTemplate = signal<boolean>(false);
  readonly deletingTemplateId = signal<string>('');
  readonly submitting = signal<boolean>(false);
  readonly errorMsg = signal<string>('');

  readonly activeWorkspace = computed<Workspace | null>(() => {
    const id = this.selectedWsId();
    const list = this.state.workspaces();
    if (!list.length) return null;
    return list.find((w) => w.id === id) ?? this.state.selectedWorkspace() ?? list[0];
  });

  readonly workspaceLayers = computed<LayerConfig[]>(() => this.activeWorkspace()?.layers ?? []);

  readonly selectedLayerIsHub = computed<boolean>(() => {
    const id = this.startLayer();
    const layer = this.workspaceLayers().find((l) => l.id === id);
    return layer ? this.isOrchestratorLayer(layer) : false;
  });

  readonly visibleTemplates = computed<SavedTemplate[]>(() => {
    const tab = this.activeTab();
    return this.templates()
      .filter((tpl) => {
        const kind = (tpl.kind || '').toLowerCase();
        if (!kind) return true;
        if (tab === 'pipeline') return kind === 'pipeline_preset' || kind === 'pipeline' || kind === 'prompt';
        if (tab === 'prompt') return kind === 'prompt' || kind === 'snippet';
        return kind === 'prompt' || kind === 'snippet' || kind === 'task';
      })
      .sort((a, b) => {
        if (tab === 'pipeline') {
          const aScore = a.kind === 'pipeline_preset' ? 0 : 1;
          const bScore = b.kind === 'pipeline_preset' ? 0 : 1;
          return aScore - bScore;
        }
        return 0;
      })
      .slice(0, 8);
  });

  readonly currentTemplatePrompt = computed<string>(() => {
    switch (this.activeTab()) {
      case 'pipeline':
        return this.ticket().trim();
      case 'prompt':
        return this.promptText().trim();
      case 'task':
        return this.taskDescription().trim() || this.taskTitle().trim();
    }
  });

  readonly canSaveTemplate = computed<boolean>(
    () =>
      !this.savingTemplate() &&
      this.templateName().trim().length > 0 &&
      this.currentTemplatePrompt().length > 0,
  );

  readonly canSubmit = computed<boolean>(() => {
    const ws = this.activeWorkspace();
    if (!ws || this.submitting()) return false;
    switch (this.activeTab()) {
      case 'pipeline':
        return this.ticket().trim().length > 0 && this.startLayer().trim().length > 0;
      case 'prompt':
        return this.promptText().trim().length > 0;
      case 'task':
        return this.taskTitle().trim().length > 0;
    }
  });

  readonly submitLabel = computed<string>(() => {
    switch (this.activeTab()) {
      case 'pipeline':
        return 'Pipeline starten';
      case 'prompt':
        return 'Agent starten';
      case 'task':
        return 'Task anlegen';
    }
  });

  readonly submitIcon = computed<string>(() => {
    switch (this.activeTab()) {
      case 'pipeline':
        return 'alt_route';
      case 'prompt':
        return 'play_arrow';
      case 'task':
        return 'add';
    }
  });

  private templateLoadSeq = 0;

  constructor() {
    effect(() => {
      if (!this.isOpen()) return;
      const tab = this.activeTab();
      queueMicrotask(() => {
        if (tab === 'pipeline') {
          this.pipelineInput()?.nativeElement.focus();
        } else if (tab === 'prompt') {
          this.promptInput()?.nativeElement.focus();
        } else {
          this.taskTitleInput()?.nativeElement.focus();
        }
      });
    });
  }

  open(tab?: QuickLaunchTab): void {
    this.opened.emit();
    if (tab) {
      this.activeTab.set(tab);
    }
    this.errorMsg.set('');
    this.saveTemplateOpen.set(false);
    this.templateName.set('');
    const wsId = this.state.selectedWorkspaceIdResolved();
    this.selectedWsId.set(wsId);
    this.syncDefaultsForWorkspace(wsId);
    this.isOpen.set(true);
    void this.loadTemplates(wsId);
  }

  close(): void {
    this.isOpen.set(false);
    this.errorMsg.set('');
    this.saveTemplateOpen.set(false);
    this.templateName.set('');
  }

  toggle(): void {
    if (this.isOpen()) {
      this.close();
    } else {
      this.open();
    }
  }

  onBackdropClick(event: MouseEvent): void {
    if (event.target === event.currentTarget) {
      this.close();
    }
  }

  onDocumentKeydown(event: KeyboardEvent): void {
    // A confirm dialog above the modal already handled (and prevented) this key.
    if (!this.isOpen() || event.defaultPrevented) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      this.close();
      return;
    }
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (this.canSubmit()) {
        void this.submit();
      }
    }
  }

  onTabChange(value: string): void {
    if (value === 'pipeline' || value === 'prompt' || value === 'task') {
      this.activeTab.set(value);
      this.errorMsg.set('');
    }
  }

  onWorkspaceChange(event: Event): void {
    const id = (event.target as HTMLSelectElement).value;
    this.selectedWsId.set(id);
    this.syncDefaultsForWorkspace(id);
    this.errorMsg.set('');
    void this.loadTemplates(id);
  }

  onStartLayerChange(event: Event): void {
    this.startLayer.set((event.target as HTMLSelectElement).value);
  }

  onTicketInput(event: Event): void {
    this.ticket.set((event.target as HTMLTextAreaElement).value);
    if (this.errorMsg()) this.errorMsg.set('');
  }

  onPromptInput(event: Event): void {
    this.promptText.set((event.target as HTMLTextAreaElement).value);
    if (this.errorMsg()) this.errorMsg.set('');
  }

  onTaskTitleInput(event: Event): void {
    this.taskTitle.set((event.target as HTMLInputElement).value);
    if (this.errorMsg()) this.errorMsg.set('');
  }

  onTaskDescInput(event: Event): void {
    this.taskDescription.set((event.target as HTMLTextAreaElement).value);
  }

  onTaskPriorityChange(event: Event): void {
    this.taskPriority.set((event.target as HTMLSelectElement).value as TaskPriority);
  }

  onTaskLayerChange(event: Event): void {
    this.taskTargetLayer.set((event.target as HTMLSelectElement).value);
  }

  isOrchestratorLayer(layer: LayerConfig): boolean {
    const role = (layer.role ?? '').trim().toLowerCase();
    const id = (layer.id ?? '').trim().toLowerCase();
    return role === 'orchestrator' || role === 'hub' || role === 'controller' || id === 'steuerer';
  }

  applyTemplate(tpl: SavedTemplate): void {
    const text = (tpl.prompt || '').trim();
    const tab = this.activeTab();
    const pipeCfg = tpl.pipelineConfig;
    if (tab === 'pipeline') {
      if (text) this.ticket.set(text);
      if (pipeCfg?.startLayer && this.workspaceLayers().some((l) => l.id === pipeCfg.startLayer)) {
        this.startLayer.set(pipeCfg.startLayer);
      }
      if (pipeCfg?.autoPlan !== undefined) {
        this.autoPlan.set(Boolean(pipeCfg.autoPlan));
      }
    } else if (tab === 'prompt') {
      if (text) this.promptText.set(text);
    } else {
      this.taskTitle.set((tpl.title || '').trim());
      if (text) this.taskDescription.set(text);
      if (pipeCfg?.startLayer && this.workspaceLayers().some((l) => l.id === pipeCfg.startLayer)) {
        this.taskTargetLayer.set(pipeCfg.startLayer);
      }
    }
    this.errorMsg.set('');
  }

  toggleSaveTemplate(): void {
    if (this.saveTemplateOpen()) {
      this.closeSaveTemplate();
      return;
    }
    this.saveTemplateOpen.set(true);
    if (!this.templateName().trim() && this.activeTab() === 'task' && this.taskTitle().trim()) {
      this.templateName.set(this.taskTitle().trim());
    }
  }

  closeSaveTemplate(): void {
    this.saveTemplateOpen.set(false);
    this.templateName.set('');
  }

  onTemplateNameInput(event: Event): void {
    this.templateName.set((event.target as HTMLInputElement).value);
    if (this.errorMsg()) this.errorMsg.set('');
  }

  async saveCurrentAsTemplate(): Promise<void> {
    const title = this.templateName().trim();
    const prompt = this.currentTemplatePrompt();
    if (!title || this.savingTemplate()) return;
    if (!prompt) {
      this.errorMsg.set('Bitte zuerst einen Text oder Prompt eingeben, bevor die Vorlage gespeichert wird.');
      return;
    }

    const tab = this.activeTab();
    const kind = tab === 'pipeline' ? 'pipeline_preset' : tab === 'prompt' ? 'prompt' : 'snippet';
    const wsId = this.selectedWsId().trim() || undefined;

    this.savingTemplate.set(true);
    this.errorMsg.set('');
    try {
      const res = await this.api.saveTemplate({
        kind,
        title,
        description: tab === 'task' ? this.taskTitle().trim() || undefined : undefined,
        prompt,
        workspaceId: wsId,
        pipelineConfig:
          tab === 'pipeline'
            ? {
                startLayer: this.startLayer().trim() || undefined,
                autoPlan: this.autoPlan(),
              }
            : undefined,
      });
      if (res?.template) {
        this.templates.update((list) => [
          res.template,
          ...list.filter((item) => item.id !== res.template.id),
        ]);
      }
      this.closeSaveTemplate();
      this.toast.success(`Vorlage „${title}“ gespeichert.`);
    } catch (err: unknown) {
      const msg = extractError(err, 'Vorlage konnte nicht gespeichert werden.');
      this.errorMsg.set(msg);
      this.toast.error(msg);
    } finally {
      this.savingTemplate.set(false);
    }
  }

  async deleteTemplate(event: MouseEvent, tpl: SavedTemplate): Promise<void> {
    event.stopPropagation();
    event.preventDefault();
    if (tpl.builtin || this.deletingTemplateId()) return;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Vorlage „${tpl.title}“ löschen?`,
        body: 'Die gespeicherte Vorlage wird dauerhaft entfernt.',
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingTemplateId.set(tpl.id);
    try {
      await this.api.deleteTemplate(tpl.id);
      this.templates.update((list) => list.filter((item) => item.id !== tpl.id));
      this.toast.success(`Vorlage „${tpl.title}“ gelöscht.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Vorlage konnte nicht gelöscht werden.'));
    } finally {
      this.deletingTemplateId.set('');
    }
  }

  goToSetup(): void {
    this.close();
    void this.router.navigateByUrl('/setup');
  }

  openPipelinesConfig(): void {
    const ws = this.activeWorkspace();
    if (ws && ws.id !== this.state.selectedWorkspaceIdResolved()) {
      this.state.selectWorkspace(ws.id);
    }
    this.close();
    void this.router.navigateByUrl('/pipelines');
  }

  async submit(): Promise<void> {
    switch (this.activeTab()) {
      case 'pipeline':
        await this.submitPipeline();
        break;
      case 'prompt':
        await this.submitPrompt();
        break;
      case 'task':
        await this.submitTask(false);
        break;
    }
  }

  async submitTask(navigateToBoard: boolean): Promise<void> {
    const ws = this.activeWorkspace();
    const title = this.taskTitle().trim();
    if (!ws || !title || this.submitting()) return;

    this.submitting.set(true);
    this.errorMsg.set('');
    try {
      const targetLayer = this.taskTargetLayer().trim() || undefined;
      const description = this.taskDescription().trim() || undefined;
      await this.api.createTask(ws.id, {
        title,
        description,
        priority: this.taskPriority(),
        targetLayer,
      });
      if (ws.id !== this.state.selectedWorkspaceIdResolved()) {
        this.state.selectWorkspace(ws.id);
      }
      this.taskTitle.set('');
      this.taskDescription.set('');
      this.close();
      if (navigateToBoard) {
        this.toast.success(`Task „${title}“ angelegt`);
        void this.router.navigateByUrl('/tasks');
      } else {
        this.toast.success(`Task „${title}“ angelegt`, {
          actionLabel: 'Zum Board',
          action: () => void this.router.navigateByUrl('/tasks'),
        });
      }
    } catch (err: unknown) {
      this.errorMsg.set(extractError(err, 'Task konnte nicht angelegt werden.'));
    } finally {
      this.submitting.set(false);
    }
  }

  private async submitPipeline(): Promise<void> {
    const ws = this.activeWorkspace();
    const ticketText = this.ticket().trim();
    const layerId = this.startLayer().trim();
    if (!ws || !ticketText || !layerId || this.submitting()) return;

    this.submitting.set(true);
    this.errorMsg.set('');
    try {
      const res = await this.api.startPipeline(ws.id, {
        startLayer: layerId,
        ticket: ticketText,
        autoRetry: true,
        useWorktrees: this.useWorktrees(),
        autoPlan: this.autoPlan(),
      });
      if (ws.id !== this.state.selectedWorkspaceIdResolved()) {
        this.state.selectWorkspace(ws.id);
      }
      if (res.run) {
        this.state.upsertPipelineRun(res.run);
      }
      this.ticket.set('');
      this.close();
      this.toast.success(`Pipeline in „${ws.name}“ gestartet`);
      void this.router.navigateByUrl('/pipelines');
    } catch (err: unknown) {
      this.errorMsg.set(extractError(err, 'Pipeline konnte nicht gestartet werden.'));
    } finally {
      this.submitting.set(false);
    }
  }

  private async submitPrompt(): Promise<void> {
    const ws = this.activeWorkspace();
    const prompt = this.promptText().trim();
    if (!ws || !prompt || this.submitting()) return;

    this.submitting.set(true);
    this.errorMsg.set('');
    try {
      await this.api.runPrompt(ws.id, {
        prompt,
        provider: this.state.activeProvider(),
        mode: 'master',
      });
      if (ws.id !== this.state.selectedWorkspaceIdResolved()) {
        this.state.selectWorkspace(ws.id);
      }
      void this.state.refreshWorkspaces();
      this.promptText.set('');
      this.close();
      this.toast.success(`Agent-Job in „${ws.name}“ gestartet`);
      void this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.errorMsg.set(extractError(err, 'Agent-Prompt konnte nicht gestartet werden.'));
    } finally {
      this.submitting.set(false);
    }
  }

  private syncDefaultsForWorkspace(wsId: string): void {
    const ws = this.state.workspaces().find((w) => w.id === wsId) ?? this.state.selectedWorkspace();
    const layers = ws?.layers ?? [];
    if (layers.length === 0) {
      this.startLayer.set('');
      this.taskTargetLayer.set('');
      return;
    }
    const hub = layers.find((l) => this.isOrchestratorLayer(l));
    this.startLayer.set(hub ? hub.id : layers[0].id);
    if (this.taskTargetLayer() && !layers.some((l) => l.id === this.taskTargetLayer())) {
      this.taskTargetLayer.set('');
    }
  }

  private async loadTemplates(wsId: string): Promise<void> {
    const seq = ++this.templateLoadSeq;
    try {
      const res = await this.api.listTemplates(wsId || undefined);
      if (seq !== this.templateLoadSeq) return;
      this.templates.set(Array.isArray(res?.templates) ? res.templates : []);
    } catch {
      if (seq !== this.templateLoadSeq) return;
      this.templates.set([]);
    }
  }
}
