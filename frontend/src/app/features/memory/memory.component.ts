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
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTabGroup,
  ZTabPanel,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { MemoryEntry, MemoryEntryType, ProjectBlueprint } from '../../core/models';

const MEMORY_TYPE_LABELS: Record<MemoryEntryType, string> = {
  adr: 'ADR',
  convention: 'Konvention',
  gotcha: 'Gotcha',
  api_contract: 'API-Contract',
  infra: 'Infrastruktur',
  snippet: 'Snippet',
};

@Component({
  selector: 'app-memory',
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
    ZToggle,
    ZTabGroup,
    ZTabPanel,
    ZAlert,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    `
      .mem-toolbar {
        display: grid;
        gap: var(--space-3);
        grid-template-columns: minmax(0, 1fr);
        align-items: end;
      }

      @media (min-width: 720px) {
        .mem-toolbar {
          grid-template-columns: minmax(0, 1.8fr) minmax(0, 1fr) auto;
        }
      }

      .mem-list {
        display: grid;
        gap: var(--space-3);
      }

      .mem-card {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-4);
        background: var(--surface);
        border: 1px solid var(--border);
        border-left: 3px solid var(--border-control);
        border-radius: var(--radius-md);
        min-width: 0;
      }

      .mem-card--pinned {
        background: var(--surface-raised);
        border-left-color: var(--accent);
      }

      .mem-card__head {
        display: flex;
        flex-wrap: wrap;
        align-items: flex-start;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .mem-card__content {
        margin: 0;
        white-space: pre-wrap;
        word-break: break-word;
        color: var(--text);
      }

      .mem-card__foot {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        padding-top: var(--space-2);
        border-top: 1px solid var(--border);
      }

      .mem-hidden-file {
        display: none;
      }
    `,
  ],
  template: `
    <z-page-header
      title="Langzeit-Speicher &amp; Dauerhafte Projekte"
      [sub]="headerSub()"
    >
      @if (state.selectedWorkspace(); as ws) {
        <button
          zBtn="secondary"
          size="sm"
          [loading]="extracting()"
          (click)="extractFromLatestPipeline(ws.id)"
        >
          <z-icon name="auto_fix_high" size="sm" />
          Aus letzter Pipeline extrahieren
        </button>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <div class="z-stack">
        <z-empty-state title="Kein Projekt ausgewählt">
          Wähle links ein Projekt aus, richte ein neues Projekt ein oder importiere unten einen gespeicherten Projekt-Blueprint.
          <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
        </z-empty-state>

        <z-panel title="Projekt-Blueprint importieren">
          <div class="z-stack">
            <div class="z-cluster">
              <input
                #emptyFileInput
                type="file"
                accept=".json,application/json"
                class="mem-hidden-file"
                (change)="onBlueprintFileSelected($event)"
              />
              <button zBtn="secondary" size="sm" type="button" (click)="emptyFileInput.click()">
                <z-icon name="upload" size="sm" />
                Blueprint-Datei laden (.json)
              </button>
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="importing()"
                (click)="importBlueprint()"
              >
                Projekt aus Blueprint importieren
              </button>
            </div>
            <z-field label="Blueprint JSON (.zenit-project.json)" for="bp-import-empty">
              <textarea
                zInput
                id="bp-import-empty"
                class="ops-editor"
                name="importJsonEmpty"
                [ngModel]="importJsonText()"
                (ngModelChange)="importJsonText.set($event)"
                placeholder='{ "schemaVersion": "1", "workspace": { "name": "..." } }'
              ></textarea>
            </z-field>
          </div>
        </z-panel>
      </div>
    } @else {
      @let ws = state.selectedWorkspace()!;
      <z-tab-group ariaLabel="Langzeit-Speicher Bereiche" [(value)]="activeTab">
        <!-- TAB 1: Long-Term Knowledge (ADRs, Conventions & Learnings) -->
        <z-tab-panel value="ltm" label="Langzeit-Wissen (ADRs, Konventionen &amp; Learnings)">
          <div class="z-stack" style="padding-top: var(--space-4);">
            <z-alert status="info" title="Strukturiertes Langzeit-Gedächtnis für alle Agenten">
              Angepinnte Einträge werden automatisch in jeden Agent- und Pipeline-Prompt injiziert,
              damit ADRs, API-Contracts, Konventionen und bekannte Fallstricke dauerhaft erhalten bleiben.
            </z-alert>

            <z-panel title="Wissen durchsuchen &amp; filtern">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">{{ entries().length }} Einträge</z-badge>
                <z-badge status="info">{{ pinnedCount() }} angepinnt</z-badge>
                <button zBtn="ghost" size="sm" type="button" [loading]="loadingEntries()" (click)="loadEntries()">
                  <z-icon name="refresh" size="sm" />
                  Aktualisieren
                </button>
              </div>

              <form class="mem-toolbar" (ngSubmit)="loadEntries()">
                <z-field label="Volltext-Suche" for="ltm-search">
                  <input
                    zInput
                    id="ltm-search"
                    name="searchQuery"
                    [(ngModel)]="searchQuery"
                    placeholder="Nach Titel, Inhalt, Tag oder Quelle suchen..."
                  />
                </z-field>

                <z-field label="Typ filtern" for="ltm-type-filter">
                  <z-select>
                    <select
                      id="ltm-type-filter"
                      name="filterType"
                      [(ngModel)]="filterType"
                      (ngModelChange)="loadEntries()"
                    >
                      <option value="">Alle Typen</option>
                      <option value="adr">ADR (Architektur-Entscheidung)</option>
                      <option value="convention">Konvention</option>
                      <option value="gotcha">Gotcha / Falle</option>
                      <option value="api_contract">API-Contract</option>
                      <option value="infra">Infrastruktur</option>
                      <option value="snippet">Snippet</option>
                    </select>
                  </z-select>
                </z-field>

                <div class="z-cluster">
                  <button zBtn="primary" size="sm" type="submit" [loading]="loadingEntries()">
                    <z-icon name="search" size="sm" />
                    Suchen
                  </button>
                  @if (searchQuery || filterType) {
                    <button zBtn="ghost" size="sm" type="button" (click)="clearFilters()">
                      Zurücksetzen
                    </button>
                  }
                </div>
              </form>
            </z-panel>

            <div class="ops-grid-2">
              <!-- Memory Entries List -->
              <z-panel [title]="'Gespeicherte Einträge (' + entries().length + ')'">
                @if (entries().length === 0) {
                  <z-empty-state title="Noch keine Wissens-Einträge gefunden">
                    Erfasse rechts neue ADRs, Konventionen oder Gotchas — oder extrahiere Learnings direkt aus der letzten Pipeline.
                  </z-empty-state>
                } @else {
                  <div class="mem-list">
                    @for (entry of entries(); track entry.id) {
                      <article class="mem-card" [class.mem-card--pinned]="entry.pinned">
                        <div class="mem-card__head">
                          <div class="z-stack" style="gap: var(--space-1); flex: 1; min-width: 0;">
                            <div class="z-cluster">
                              <z-badge [status]="typeBadgeStatus(entry.type)">
                                {{ typeLabel(entry.type) }}
                              </z-badge>
                              @if (entry.pinned) {
                                <z-badge status="success" [dot]="true">Angepinnt</z-badge>
                              }
                              <span class="title-sm">{{ entry.title }}</span>
                            </div>
                            <div class="z-cluster caption z-subtle">
                              @if (entry.source) {
                                <span class="z-mono">Quelle: {{ entry.source }}</span>
                              }
                              <span>Aktualisiert: {{ formatDate(entry.updatedAt || entry.createdAt) }}</span>
                            </div>
                          </div>
                        </div>

                        @if (entry.type === 'snippet') {
                          <pre class="ops-code-box mono-sm">{{ entry.content }}</pre>
                        } @else {
                          <p class="body-sm mem-card__content">{{ entry.content }}</p>
                        }

                        <div class="mem-card__foot">
                          <div class="z-cluster">
                            @for (tag of entry.tags; track tag) {
                              <z-badge status="neutral">{{ tag }}</z-badge>
                            }
                          </div>
                          <div class="z-cluster">
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              [loading]="busyEntryId() === entry.id"
                              (click)="togglePin(entry)"
                            >
                              <z-icon name="push_pin" size="sm" />
                              {{ entry.pinned ? 'Lösen' : 'Anpinnen' }}
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="startEdit(entry)"
                            >
                              <z-icon name="edit" size="sm" />
                              Bearbeiten
                            </button>
                            <button
                              zBtn="danger"
                              size="sm"
                              type="button"
                              [loading]="busyEntryId() === entry.id"
                              (click)="deleteEntry(entry)"
                            >
                              <z-icon name="delete" size="sm" />
                              Löschen
                            </button>
                          </div>
                        </div>
                      </article>
                    }
                  </div>
                }
              </z-panel>

              <!-- Add / Edit Entry Form -->
              <z-panel [title]="editingEntryId() ? 'Eintrag bearbeiten' : 'Neuen Wissens-Eintrag anlegen'">
                @if (editingEntryId()) {
                  <button zBtn="ghost" size="sm" zPanelActions type="button" (click)="resetEntryForm()">
                    Abbrechen
                  </button>
                }

                <form class="z-stack" (ngSubmit)="saveEntry()" (keydown)="onEntryFormKeydown($event)">
                  <z-field label="Typ" for="ltm-form-type">
                    <z-select>
                      <select id="ltm-form-type" name="entryType" [(ngModel)]="formType">
                        <option value="adr">ADR (Architektur-Entscheidung)</option>
                        <option value="convention">Konvention</option>
                        <option value="gotcha">Gotcha / Falle</option>
                        <option value="api_contract">API-Contract</option>
                        <option value="infra">Infrastruktur</option>
                        <option value="snippet">Snippet</option>
                      </select>
                    </z-select>
                  </z-field>

                  <z-field label="Titel" for="ltm-form-title">
                    <input
                      zInput
                      id="ltm-form-title"
                      name="entryTitle"
                      [(ngModel)]="formTitle"
                      placeholder="z. B. Auth-Tokens nur per HttpOnly-Cookie"
                    />
                  </z-field>

                  <z-field label="Inhalt / Details" for="ltm-form-content" hint="Strg+S / Cmd+S oder Strg+Enter zum Speichern">
                    <textarea
                      zInput
                      id="ltm-form-content"
                      name="entryContent"
                      rows="6"
                      [(ngModel)]="formContent"
                      placeholder="Beschreibe Entscheidung, Begründung, Contract oder Workaround klar und prägnant..."
                    ></textarea>
                  </z-field>

                  <z-field label="Tags (kommagetrennt)" for="ltm-form-tags">
                    <input
                      zInput
                      id="ltm-form-tags"
                      name="entryTags"
                      [(ngModel)]="formTagsText"
                      placeholder="backend, security, api"
                    />
                  </z-field>

                  <div class="z-cluster">
                    <z-toggle
                      [(checked)]="formPinned"
                      ariaLabel="Immer im Prompt anpinnen"
                    />
                    <span class="body-sm">Immer im Prompt anpinnen (<code>pinned</code>)</span>
                  </div>

                  <div class="z-cluster">
                    <button zBtn="primary" type="submit" [loading]="savingEntry()" title="Speichern (Strg+S / Strg+Enter)">
                      <z-icon [name]="editingEntryId() ? 'save' : 'add'" size="sm" />
                      {{ editingEntryId() ? 'Änderungen speichern' : 'Eintrag anlegen' }}
                    </button>
                    @if (editingEntryId()) {
                      <button zBtn="ghost" type="button" (click)="resetEntryForm()">
                        Verwerfen
                      </button>
                    }
                  </div>
                </form>
              </z-panel>
            </div>
          </div>
        </z-tab-panel>

        <!-- TAB 2: Durable Project Meta & Blueprints -->
        <z-tab-panel value="blueprints" label="Projekt dauerhaft sichern &amp; Blueprints">
          <div class="z-stack" style="padding-top: var(--space-4);">
            <div class="ops-grid-equal">
              <!-- Durable Project Metadata -->
              <z-panel [title]="'Projekt-Metadaten — ' + ws.name">
                <form class="z-stack" (ngSubmit)="saveProjectMeta()" (keydown)="onMetaFormKeydown($event)">
                  <z-field label="Beschreibung" for="meta-desc">
                    <textarea
                      zInput
                      id="meta-desc"
                      name="metaDescription"
                      rows="3"
                      [(ngModel)]="metaDescription"
                      placeholder="Kurzbeschreibung des Projekts, Zweck und wichtigste Architektur-Notizen..."
                    ></textarea>
                  </z-field>

                  <div class="ops-form-row">
                    <z-field label="Gruppe" for="meta-group">
                      <input
                        zInput
                        id="meta-group"
                        name="metaGroup"
                        [(ngModel)]="metaGroup"
                        placeholder="z. B. Core, Kunden, Infra"
                      />
                    </z-field>

                    <z-field label="Tags (kommagetrennt)" for="meta-tags">
                      <input
                        zInput
                        id="meta-tags"
                        name="metaTags"
                        [(ngModel)]="metaTagsText"
                        placeholder="go, angular, multi-repo"
                      />
                    </z-field>
                  </div>

                  <div class="z-cluster">
                    <z-toggle
                      [(checked)]="metaPinned"
                      ariaLabel="Projekt dauerhaft anpinnen"
                    />
                    <span class="body-sm">Projekt dauerhaft oben anpinnen</span>
                  </div>

                  <div>
                    <button zBtn="primary" size="sm" type="submit" [loading]="savingMeta()" title="Speichern (Strg+S / Cmd+S)">
                      <z-icon name="save" size="sm" />
                      Projekt-Metadaten speichern
                    </button>
                  </div>
                </form>
              </z-panel>

              <!-- 1-Click Blueprint Export -->
              <z-panel title="1-Klick Blueprint exportieren">
                <div class="z-stack">
                  <p class="body-sm z-muted" style="margin: 0;">
                    Exportiert das komplette Projekt inklusive Multi-Repo-Layern, Policies, Metadaten
                    und allem Langzeit-Wissen als portierbare
                    <span class="z-mono">.zenit-project.json</span>-Datei.
                  </p>

                  <div class="z-cluster">
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="exporting()"
                      (click)="exportBlueprint(true)"
                    >
                      <z-icon name="download" size="sm" />
                      1-Klick Blueprint exportieren
                    </button>
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="exporting()"
                      (click)="exportBlueprint(false)"
                    >
                      JSON-Vorschau laden
                    </button>
                    @if (exportedBlueprintJson()) {
                      <button zBtn="ghost" size="sm" type="button" (click)="copyBlueprintJson()">
                        <z-icon name="content_copy" size="sm" />
                        Kopieren
                      </button>
                    }
                  </div>

                  @if (exportedBlueprintJson()) {
                    <pre class="ops-code-box mono-sm">{{ exportedBlueprintJson() }}</pre>
                  } @else {
                    <p class="caption z-subtle" style="margin: 0;">
                      Klicke auf „1-Klick Blueprint exportieren“, um die Datei herunterzuladen und das JSON hier als Vorschau anzuzeigen.
                    </p>
                  }
                </div>
              </z-panel>
            </div>

            <!-- Blueprint Import -->
            <z-panel title="Projekt-Blueprint importieren">
              <div class="z-cluster" zPanelActions>
                <input
                  #blueprintFileInput
                  type="file"
                  accept=".json,application/json"
                  class="mem-hidden-file"
                  (change)="onBlueprintFileSelected($event)"
                />
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="blueprintFileInput.click()"
                >
                  <z-icon name="upload" size="sm" />
                  .json-Datei wählen
                </button>
              </div>

              <div class="z-stack">
                <p class="body-sm z-muted" style="margin: 0;">
                  Füge das JSON einer <span class="z-mono">.zenit-project.json</span>-Datei ein oder lade sie oben hoch,
                  um ein Multi-Repo-Projekt samt aller Layer, Policies und Langzeit-Wissen mit 1 Klick wiederherzustellen.
                </p>

                <z-field label="Blueprint JSON" for="bp-import-json">
                  <textarea
                    zInput
                    id="bp-import-json"
                    class="ops-editor"
                    name="importJsonText"
                    [ngModel]="importJsonText()"
                    (ngModelChange)="importJsonText.set($event)"
                    placeholder='{ "schemaVersion": "1", "workspace": { "name": "Mein Projekt", "layers": [] }, "memoryEntries": [] }'
                  ></textarea>
                </z-field>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="importing()"
                    (click)="importBlueprint()"
                  >
                    <z-icon name="upload" size="sm" />
                    Projekt-Blueprint importieren
                  </button>
                  @if (importJsonText().trim()) {
                    <button zBtn="ghost" size="sm" type="button" (click)="importJsonText.set('')">
                      Feld leeren
                    </button>
                  }
                </div>
              </div>
            </z-panel>
          </div>
        </z-tab-panel>
      </z-tab-group>
    }
  `,
})
export class MemoryComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  private readonly workspaceId = computed(() => this.state.selectedWorkspace()?.id ?? '');

  activeTab = 'ltm';

  readonly entries = signal<MemoryEntry[]>([]);
  readonly loadingEntries = signal(false);
  readonly savingEntry = signal(false);
  readonly extracting = signal(false);
  readonly busyEntryId = signal<string>('');
  readonly editingEntryId = signal<string>('');

  readonly savingMeta = signal(false);
  readonly exporting = signal(false);
  readonly importing = signal(false);
  readonly exportedBlueprintJson = signal<string>('');

  readonly pinnedCount = computed(() => this.entries().filter((e) => e.pinned).length);

  readonly headerSub = computed(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      return 'Strukturiertes Langzeit-Wissen (ADRs, Konventionen, Gotchas) und portierbare Projekt-Blueprints';
    }
    return `Langzeit-Gedächtnis & dauerhafte Blueprints für ${ws.name} (${this.entries().length} Einträge, ${this.pinnedCount()} angepinnt)`;
  });

  // Search & filter state
  searchQuery = '';
  filterType: '' | MemoryEntryType = '';

  // Add/Edit Memory Entry form state
  formType: MemoryEntryType = 'adr';
  formTitle = '';
  formContent = '';
  formTagsText = '';
  formPinned = true;

  // Durable Project Meta form state
  metaDescription = '';
  metaGroup = '';
  metaTagsText = '';
  metaPinned = false;

  // Blueprint import state
  readonly importJsonText = signal<string>('');

  private loadSeq = 0;

  private readonly dateFormatter = new Intl.DateTimeFormat('de-DE', {
    dateStyle: 'short',
    timeStyle: 'short',
  });

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const ws = untracked(() => this.state.selectedWorkspace());
      if (!wsId || !ws) {
        this.entries.set([]);
        this.exportedBlueprintJson.set('');
        return;
      }
      this.syncMetaForm(ws.description ?? '', ws.group ?? '', ws.tags ?? [], Boolean(ws.pinned));
      this.exportedBlueprintJson.set('');
      this.entries.set([]);
      this.resetEntryForm();
      void this.loadEntries(wsId);
    });
  }

  private syncMetaForm(description: string, group: string, tags: string[], pinned: boolean): void {
    this.metaDescription = description;
    this.metaGroup = group;
    this.metaTagsText = tags.join(', ');
    this.metaPinned = pinned;
  }

  async loadEntries(explicitWorkspaceId?: string): Promise<void> {
    const wsId = explicitWorkspaceId ?? this.workspaceId();
    if (!wsId) return;
    const seq = ++this.loadSeq;
    this.loadingEntries.set(true);
    try {
      const q = this.searchQuery.trim();
      const res = q
        ? await this.api.searchLTM(wsId, q, this.filterType)
        : await this.api.listLTM(wsId, this.filterType);
      if (seq !== this.loadSeq || this.workspaceId() !== wsId) return;
      const sorted = [...(res.entries ?? [])].sort((a, b) => {
        if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
        return (b.updatedAt || b.createdAt).localeCompare(a.updatedAt || a.createdAt);
      });
      this.entries.set(sorted);
    } catch {
      if (seq === this.loadSeq) this.toast.error('Langzeit-Wissen konnte nicht geladen werden.');
    } finally {
      if (seq === this.loadSeq) this.loadingEntries.set(false);
    }
  }

  clearFilters(): void {
    this.searchQuery = '';
    this.filterType = '';
    void this.loadEntries();
  }

  async extractFromLatestPipeline(wsId: string): Promise<void> {
    if (this.extracting()) return;
    this.extracting.set(true);
    try {
      const res = await this.api.extractLTM(wsId);
      await this.loadEntries(wsId);
      if (res.count > 0) {
        this.toast.success(`${res.count} neue Wissens-Einträge aus der letzten Pipeline extrahiert.`);
      } else {
        this.toast.info('Keine neuen Einträge in der letzten Pipeline gefunden.');
      }
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Extraktion aus Pipeline fehlgeschlagen.'));
    } finally {
      this.extracting.set(false);
    }
  }

  startEdit(entry: MemoryEntry): void {
    this.editingEntryId.set(entry.id);
    this.formType = entry.type;
    this.formTitle = entry.title;
    this.formContent = entry.content;
    this.formTagsText = (entry.tags ?? []).join(', ');
    this.formPinned = entry.pinned;
  }

  resetEntryForm(): void {
    this.editingEntryId.set('');
    this.formType = 'adr';
    this.formTitle = '';
    this.formContent = '';
    this.formTagsText = '';
    this.formPinned = true;
  }

  async saveEntry(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.savingEntry()) return;
    const title = this.formTitle.trim();
    const content = this.formContent.trim();
    if (!title || !content) {
      this.toast.error('Bitte Titel und Inhalt angeben.');
      return;
    }

    const tags = this.splitCSV(this.formTagsText);
    this.savingEntry.set(true);
    try {
      const editId = this.editingEntryId();
      if (editId) {
        await this.api.updateLTM(wsId, editId, {
          type: this.formType,
          title,
          content,
          tags,
          pinned: this.formPinned,
        });
        this.toast.success('Wissens-Eintrag aktualisiert.');
      } else {
        await this.api.createLTM(wsId, {
          type: this.formType,
          title,
          content,
          tags,
          pinned: this.formPinned,
          source: 'manual',
        });
        this.toast.success('Neuer Wissens-Eintrag gespeichert.');
      }
      this.resetEntryForm();
      await this.loadEntries(wsId);
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Eintrag konnte nicht gespeichert werden.'));
    } finally {
      this.savingEntry.set(false);
    }
  }

  async togglePin(entry: MemoryEntry): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.busyEntryId.set(entry.id);
    try {
      const updated = await this.api.updateLTM(wsId, entry.id, { pinned: !entry.pinned });
      this.entries.update((list) =>
        list
          .map((item) => (item.id === updated.id ? updated : item))
          .sort((a, b) => {
            if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
            return (b.updatedAt || b.createdAt).localeCompare(a.updatedAt || a.createdAt);
          }),
      );
      this.toast.success(updated.pinned ? 'Eintrag im Prompt angepinnt.' : 'Eintrag vom Prompt gelöst.');
    } catch {
      this.toast.error('Pin-Status konnte nicht geändert werden.');
    } finally {
      this.busyEntryId.set('');
    }
  }

  onEntryFormKeydown(event: KeyboardEvent): void {
    if (!(event.ctrlKey || event.metaKey)) return;
    const key = event.key.toLowerCase();
    if (key === 's' || event.key === 'Enter') {
      event.preventDefault();
      if (!this.savingEntry()) {
        void this.saveEntry();
      }
    }
  }

  onMetaFormKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      if (!this.savingMeta()) {
        void this.saveProjectMeta();
      }
    }
  }

  async deleteEntry(entry: MemoryEntry): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Wissens-Eintrag „${entry.title}“ löschen?`,
        body: `Der ${this.typeLabel(entry.type)}-Eintrag wird dauerhaft aus dem Langzeit-Gedächtnis dieses Projekts entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.busyEntryId.set(entry.id);
    try {
      await this.api.deleteLTM(wsId, entry.id);
      if (this.editingEntryId() === entry.id) {
        this.resetEntryForm();
      }
      this.entries.update((list) => list.filter((item) => item.id !== entry.id));
      this.toast.show(`Eintrag „${entry.title}“ gelöscht.`);
    } catch {
      this.toast.error('Eintrag konnte nicht gelöscht werden.');
    } finally {
      this.busyEntryId.set('');
    }
  }

  async saveProjectMeta(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.savingMeta()) return;
    this.savingMeta.set(true);
    try {
      const updated = await this.api.updateProjectMeta(wsId, {
        description: this.metaDescription.trim(),
        group: this.metaGroup.trim() || 'Default',
        tags: this.splitCSV(this.metaTagsText),
        pinned: this.metaPinned,
      });
      // Still refresh after a switch: the form of the saved workspace is re-synced from the workspace list.
      if (this.workspaceId() === wsId) {
        this.syncMetaForm(
          updated.description ?? '',
          updated.group ?? '',
          updated.tags ?? [],
          Boolean(updated.pinned),
        );
      }
      await this.state.refreshWorkspaces();
      this.toast.success('Projekt-Metadaten dauerhaft gespeichert.');
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Projekt-Metadaten konnten nicht gespeichert werden.'));
    } finally {
      this.savingMeta.set(false);
    }
  }

  async exportBlueprint(triggerDownload: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.exporting.set(true);
    try {
      const blueprint = await this.api.exportProjectBlueprint(ws.id);
      if (this.workspaceId() !== ws.id) return;
      const formatted = JSON.stringify(blueprint, null, 2);
      this.exportedBlueprintJson.set(formatted);

      if (triggerDownload) {
        const slug = ws.name
          .toLowerCase()
          .replace(/[^a-z0-9]+/g, '-')
          .replace(/^-|-$/g, '') || ws.id;
        const blob = new Blob([formatted], { type: 'application/json;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        const anchor = document.createElement('a');
        anchor.href = url;
        anchor.download = `${slug}.zenit-project.json`;
        document.body.appendChild(anchor);
        anchor.click();
        anchor.remove();
        URL.revokeObjectURL(url);
        this.toast.success(`Blueprint ${slug}.zenit-project.json exportiert.`);
      } else {
        this.toast.info('Blueprint-Vorschau geladen.');
      }
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Blueprint konnte nicht exportiert werden.'));
    } finally {
      this.exporting.set(false);
    }
  }

  async copyBlueprintJson(): Promise<void> {
    const json = this.exportedBlueprintJson();
    if (!json) return;
    try {
      await navigator.clipboard.writeText(json);
      this.toast.success('Blueprint-JSON in die Zwischenablage kopiert.');
    } catch {
      this.toast.error('Kopieren in die Zwischenablage nicht möglich.');
    }
  }

  onBlueprintFileSelected(event: Event): void {
    const input = event.target as HTMLInputElement | null;
    const file = input?.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === 'string') {
        this.importJsonText.set(reader.result);
        this.toast.info(`Datei „${file.name}“ geladen — bereit zum Import.`);
      }
    };
    reader.onerror = () => {
      this.toast.error('Datei konnte nicht gelesen werden.');
    };
    reader.readAsText(file);
    if (input) {
      input.value = '';
    }
  }

  async importBlueprint(): Promise<void> {
    const raw = this.importJsonText().trim();
    if (!raw) {
      this.toast.error('Bitte zuerst ein Blueprint-JSON einfügen oder eine .json-Datei wählen.');
      return;
    }

    let parsed: ProjectBlueprint;
    try {
      parsed = JSON.parse(raw) as ProjectBlueprint;
    } catch {
      this.toast.error('Ungültiges JSON-Format im Blueprint.');
      return;
    }

    if (!parsed || typeof parsed !== 'object' || !parsed.workspace?.name) {
      this.toast.error('Blueprint muss ein gültiges "workspace"-Objekt mit "name" enthalten.');
      return;
    }

    if (this.importing()) return;
    this.importing.set(true);
    try {
      const res = await this.api.importProjectBlueprint(parsed);
      this.importJsonText.set('');
      await this.state.refreshWorkspaces();
      if (res.workspace?.id) {
        this.state.selectWorkspace(res.workspace.id);
      }
      this.toast.success(
        `Projekt „${res.workspace.name}“ importiert (${res.importedMemories} Wissens-Einträge übernommen).`,
      );
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Blueprint-Import fehlgeschlagen.'));
    } finally {
      this.importing.set(false);
    }
  }

  typeLabel(type: MemoryEntryType): string {
    return MEMORY_TYPE_LABELS[type] ?? type;
  }

  typeBadgeStatus(type: MemoryEntryType): ZBadgeStatus {
    switch (type) {
      case 'adr':
      case 'api_contract':
        return 'info';
      case 'convention':
        return 'success';
      case 'gotcha':
        return 'warning';
      case 'infra':
      case 'snippet':
      default:
        return 'neutral';
    }
  }

  formatDate(iso: string): string {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return this.dateFormatter.format(d);
  }

  private splitCSV(raw: string): string[] {
    return raw
      .split(',')
      .map((s) => s.trim())
      .filter((s) => s.length > 0);
  }

  private extractErrorMessage(err: unknown, fallback: string): string {
    const msg = (err as { error?: { error?: string } })?.error?.error;
    return msg || fallback;
  }
}
