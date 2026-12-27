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
import { MemoryEntry, MemoryEntryType } from '../../core/models';
import {
  MEMORY_TYPE_OPTIONS,
  buildBlueprintFilename,
  buildMemoryHeaderSub,
  countPinnedEntries,
  extractMemoryErrorMessage,
  formatMemoryDate,
  formatTagsText,
  isEntryFormSaveShortcut,
  isMetaFormSaveShortcut,
  memoryTypeBadgeStatus,
  memoryTypeLabel,
  parseBlueprintJson,
  replaceMemoryEntrySorted,
  sortMemoryEntries,
  splitCsvTags,
} from './memory-ui.util';

@Component({
  selector: 'app-memory',
  standalone: true,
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
  templateUrl: './memory.component.html',
  styleUrl: './memory.component.css',
})
export class MemoryComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  private readonly workspaceId = computed(() => this.state.selectedWorkspace()?.id ?? '');

  readonly memoryTypeOptions = MEMORY_TYPE_OPTIONS;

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

  readonly pinnedCount = computed(() => countPinnedEntries(this.entries()));

  readonly headerSub = computed(() => {
    const ws = this.state.selectedWorkspace();
    return buildMemoryHeaderSub(ws?.name, this.entries().length, this.pinnedCount());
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

  private entriesReqSeq = 0;

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      untracked(() => {
        const ws = this.state.selectedWorkspace();
        this.entriesReqSeq++;
        if (!wsId || !ws) {
          this.entries.set([]);
          this.loadingEntries.set(false);
          this.exportedBlueprintJson.set('');
          return;
        }
        this.syncMetaForm(ws.description ?? '', ws.group ?? '', ws.tags ?? [], Boolean(ws.pinned));
        this.exportedBlueprintJson.set('');
        this.resetEntryForm();
        void this.loadEntries(wsId);
      });
    });
  }

  private syncMetaForm(description: string, group: string, tags: string[], pinned: boolean): void {
    this.metaDescription = description;
    this.metaGroup = group;
    this.metaTagsText = formatTagsText(tags);
    this.metaPinned = pinned;
  }

  async loadEntries(explicitWorkspaceId?: string): Promise<void> {
    const wsId = explicitWorkspaceId ?? this.workspaceId();
    if (!wsId) return;
    const seq = ++this.entriesReqSeq;
    this.loadingEntries.set(true);
    try {
      const q = this.searchQuery.trim();
      const res = q
        ? await this.api.searchLTM(wsId, q, this.filterType)
        : await this.api.listLTM(wsId, this.filterType);
      if (seq !== this.entriesReqSeq || this.workspaceId() !== wsId) {
        return;
      }
      this.entries.set(sortMemoryEntries(res.entries ?? []));
    } catch {
      if (seq !== this.entriesReqSeq || this.workspaceId() !== wsId) {
        return;
      }
      this.toast.error('Langzeit-Wissen konnte nicht geladen werden.');
    } finally {
      if (seq === this.entriesReqSeq && this.workspaceId() === wsId) {
        this.loadingEntries.set(false);
      }
    }
  }

  clearFilters(): void {
    this.searchQuery = '';
    this.filterType = '';
    void this.loadEntries();
  }

  async extractFromLatestPipeline(wsId: string): Promise<void> {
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
      this.toast.error(extractMemoryErrorMessage(err, 'Extraktion aus Pipeline fehlgeschlagen.'));
    } finally {
      this.extracting.set(false);
    }
  }

  startEdit(entry: MemoryEntry): void {
    this.editingEntryId.set(entry.id);
    this.formType = entry.type;
    this.formTitle = entry.title;
    this.formContent = entry.content;
    this.formTagsText = formatTagsText(entry.tags);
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
    if (!wsId) return;
    const title = this.formTitle.trim();
    const content = this.formContent.trim();
    if (!title || !content) {
      this.toast.error('Bitte Titel und Inhalt angeben.');
      return;
    }

    const tags = splitCsvTags(this.formTagsText);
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
      this.toast.error(extractMemoryErrorMessage(err, 'Eintrag konnte nicht gespeichert werden.'));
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
      this.entries.update((list) => replaceMemoryEntrySorted(list, updated));
      this.toast.success(updated.pinned ? 'Eintrag im Prompt angepinnt.' : 'Eintrag vom Prompt gelöst.');
    } catch {
      this.toast.error('Pin-Status konnte nicht geändert werden.');
    } finally {
      this.busyEntryId.set('');
    }
  }

  onEntryFormKeydown(event: KeyboardEvent): void {
    if (isEntryFormSaveShortcut(event)) {
      event.preventDefault();
      if (!this.savingEntry()) {
        void this.saveEntry();
      }
    }
  }

  onMetaFormKeydown(event: KeyboardEvent): void {
    if (isMetaFormSaveShortcut(event)) {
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
    if (!wsId) return;
    this.savingMeta.set(true);
    try {
      const updated = await this.api.updateProjectMeta(wsId, {
        description: this.metaDescription.trim(),
        group: this.metaGroup.trim() || 'Default',
        tags: splitCsvTags(this.metaTagsText),
        pinned: this.metaPinned,
      });
      this.syncMetaForm(
        updated.description ?? '',
        updated.group ?? '',
        updated.tags ?? [],
        Boolean(updated.pinned),
      );
      await this.state.refreshWorkspaces();
      this.toast.success('Projekt-Metadaten dauerhaft gespeichert.');
    } catch (err: unknown) {
      this.toast.error(
        extractMemoryErrorMessage(err, 'Projekt-Metadaten konnten nicht gespeichert werden.'),
      );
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
      const formatted = JSON.stringify(blueprint, null, 2);
      this.exportedBlueprintJson.set(formatted);

      if (triggerDownload) {
        const filename = buildBlueprintFilename(ws.name, ws.id);
        const blob = new Blob([formatted], { type: 'application/json;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        const anchor = document.createElement('a');
        anchor.href = url;
        anchor.download = filename;
        document.body.appendChild(anchor);
        anchor.click();
        anchor.remove();
        URL.revokeObjectURL(url);
        this.toast.success(`Blueprint ${filename} exportiert.`);
      } else {
        this.toast.info('Blueprint-Vorschau geladen.');
      }
    } catch (err: unknown) {
      this.toast.error(extractMemoryErrorMessage(err, 'Blueprint konnte nicht exportiert werden.'));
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
    const result = parseBlueprintJson(this.importJsonText());
    if (!result.ok) {
      this.toast.error(result.error);
      return;
    }

    this.importing.set(true);
    try {
      const res = await this.api.importProjectBlueprint(result.blueprint);
      this.importJsonText.set('');
      await this.state.refreshWorkspaces();
      if (res.workspace?.id) {
        this.state.selectWorkspace(res.workspace.id);
      }
      this.toast.success(
        `Projekt „${res.workspace.name}“ importiert (${res.importedMemories} Wissens-Einträge übernommen).`,
      );
    } catch (err: unknown) {
      this.toast.error(extractMemoryErrorMessage(err, 'Blueprint-Import fehlgeschlagen.'));
    } finally {
      this.importing.set(false);
    }
  }

  typeLabel(type: MemoryEntryType): string {
    return memoryTypeLabel(type);
  }

  typeBadgeStatus(type: MemoryEntryType): ZBadgeStatus {
    return memoryTypeBadgeStatus(type);
  }

  formatDate(iso: string): string {
    return formatMemoryDate(iso);
  }
}
