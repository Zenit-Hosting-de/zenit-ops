import { A11yModule } from '@angular/cdk/a11y';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { Router } from '@angular/router';
import {
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZSegment,
  ZSelect,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from './api.service';
import type { LayerConfig, SavedTemplate, TaskPriority, Workspace } from './models';
import {
  QUICK_LAUNCH_PRIORITY_OPTIONS,
  QUICK_LAUNCH_TAB_OPTIONS,
  buildSaveTemplatePayload,
  canSubmitQuickLaunch,
  computeTemplatePatch,
  detectMacPlatform,
  filterVisibleTemplates,
  getCurrentTemplatePrompt,
  getQuickLaunchSubmitIcon,
  getQuickLaunchSubmitLabel,
  getSubmitShortcutHint,
  isOrchestratorLayer,
  isQuickLaunchTab,
  resolveActiveWorkspace,
  resolveWorkspaceDefaults,
  upsertTemplateList,
} from './quick-launch-modal.util';
import type { QuickLaunchTab } from './quick-launch-modal.util';
import { WorkstationStateService } from './stream.service';
import { extractError } from './utils/error.util';

export type { QuickLaunchTab } from './quick-launch-modal.util';

@Component({
  selector: 'app-quick-launch-modal',
  standalone: true,
  imports: [A11yModule, ZBadge, ZButton, ZField, ZIcon, ZInput, ZSegment, ZSelect, ZToggle],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    '(document:keydown)': 'onDocumentKeydown($event)',
  },
  templateUrl: './quick-launch-modal.component.html',
  styleUrl: './quick-launch-modal.component.css',
})
export class QuickLaunchModalComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly router = inject(Router);
  private readonly toast = inject(ZToast);
  private readonly destroyRef = inject(DestroyRef);
  private readonly elementRef = inject<ElementRef<HTMLElement>>(ElementRef);

  private readonly pipelineInput = viewChild<ElementRef<HTMLTextAreaElement>>('pipelineInput');
  private readonly promptInput = viewChild<ElementRef<HTMLTextAreaElement>>('promptInput');
  private readonly taskTitleInput = viewChild<ElementRef<HTMLInputElement>>('taskTitleInput');

  readonly opened = output<void>();

  readonly tabOptions = QUICK_LAUNCH_TAB_OPTIONS;
  readonly priorityOptions = QUICK_LAUNCH_PRIORITY_OPTIONS;
  readonly isMac = detectMacPlatform();
  readonly submitShortcutHint = getSubmitShortcutHint(this.isMac);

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

  readonly activeWorkspace = computed<Workspace | null>(() =>
    resolveActiveWorkspace(
      this.state.workspaces(),
      this.selectedWsId(),
      this.state.selectedWorkspace(),
    ),
  );

  readonly workspaceLayers = computed<LayerConfig[]>(() => this.activeWorkspace()?.layers ?? []);

  readonly selectedLayerIsHub = computed<boolean>(() => {
    const id = this.startLayer();
    const layer = this.workspaceLayers().find((l) => l.id === id);
    return layer ? this.isOrchestratorLayer(layer) : false;
  });

  readonly visibleTemplates = computed<SavedTemplate[]>(() =>
    filterVisibleTemplates(this.templates(), this.activeTab()),
  );

  readonly currentTemplatePrompt = computed<string>(() =>
    getCurrentTemplatePrompt(this.activeTab(), {
      ticket: this.ticket(),
      promptText: this.promptText(),
      taskTitle: this.taskTitle(),
      taskDescription: this.taskDescription(),
    }),
  );

  readonly canSaveTemplate = computed<boolean>(
    () =>
      !this.savingTemplate() &&
      this.templateName().trim().length > 0 &&
      this.currentTemplatePrompt().length > 0,
  );

  readonly canSubmit = computed<boolean>(() =>
    canSubmitQuickLaunch(this.activeTab(), {
      hasWorkspace: Boolean(this.activeWorkspace()),
      submitting: this.submitting(),
      ticket: this.ticket(),
      startLayer: this.startLayer(),
      promptText: this.promptText(),
      taskTitle: this.taskTitle(),
    }),
  );

  readonly submitLabel = computed<string>(() => getQuickLaunchSubmitLabel(this.activeTab()));

  readonly submitIcon = computed<string>(() => getQuickLaunchSubmitIcon(this.activeTab()));

  private templateLoadSeq = 0;
  private openerElement: HTMLElement | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.openerElement = null;
    });

    effect(() => {
      if (!this.isOpen()) return;
      const tab = this.activeTab();
      queueMicrotask(() => {
        if (!this.isOpen() || this.activeTab() !== tab) return;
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
    const wasOpen = this.isOpen();
    this.opened.emit();
    if (!wasOpen) {
      this.captureOpenerFocus();
    }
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
    this.closeInternal(true);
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
    if (!this.isOpen()) return;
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
    if (isQuickLaunchTab(value)) {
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
    return isOrchestratorLayer(layer);
  }

  applyTemplate(tpl: SavedTemplate): void {
    const patch = computeTemplatePatch(this.activeTab(), tpl, this.workspaceLayers());
    if (patch.ticket !== undefined) this.ticket.set(patch.ticket);
    if (patch.startLayer !== undefined) this.startLayer.set(patch.startLayer);
    if (patch.autoPlan !== undefined) this.autoPlan.set(patch.autoPlan);
    if (patch.promptText !== undefined) this.promptText.set(patch.promptText);
    if (patch.taskTitle !== undefined) this.taskTitle.set(patch.taskTitle);
    if (patch.taskDescription !== undefined) this.taskDescription.set(patch.taskDescription);
    if (patch.taskTargetLayer !== undefined) this.taskTargetLayer.set(patch.taskTargetLayer);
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
      this.errorMsg.set(
        'Bitte zuerst einen Text oder Prompt eingeben, bevor die Vorlage gespeichert wird.',
      );
      return;
    }

    this.savingTemplate.set(true);
    this.errorMsg.set('');
    try {
      const payload = buildSaveTemplatePayload({
        tab: this.activeTab(),
        title,
        prompt,
        selectedWsId: this.selectedWsId(),
        taskTitle: this.taskTitle(),
        startLayer: this.startLayer(),
        autoPlan: this.autoPlan(),
      });
      const res = await this.api.saveTemplate(payload);
      if (res?.template) {
        this.templates.update((list) => upsertTemplateList(list, res.template));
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
    const ws =
      this.state.workspaces().find((w) => w.id === wsId) ?? this.state.selectedWorkspace();
    const defaults = resolveWorkspaceDefaults(ws?.layers ?? [], this.taskTargetLayer());
    this.startLayer.set(defaults.startLayer);
    this.taskTargetLayer.set(defaults.taskTargetLayer);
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

  private captureOpenerFocus(): void {
    if (typeof document === 'undefined') return;
    const active = document.activeElement;
    if (
      active instanceof HTMLElement &&
      active !== document.body &&
      active !== document.documentElement &&
      !this.elementRef.nativeElement.contains(active)
    ) {
      this.openerElement = active;
    } else {
      this.openerElement = null;
    }
  }

  private closeInternal(restoreFocus: boolean): void {
    const wasOpen = this.isOpen();
    this.isOpen.set(false);
    this.errorMsg.set('');
    this.saveTemplateOpen.set(false);
    this.templateName.set('');
    if (!wasOpen) return;
    const opener = this.openerElement;
    this.openerElement = null;
    if (!restoreFocus || typeof document === 'undefined') {
      return;
    }
    if (
      opener &&
      opener.isConnected &&
      typeof opener.focus === 'function' &&
      !this.elementRef.nativeElement.contains(opener)
    ) {
      opener.focus();
      return;
    }
    const active = document.activeElement;
    if (
      !active ||
      active === document.body ||
      active === document.documentElement ||
      this.elementRef.nativeElement.contains(active)
    ) {
      const fallback = document.getElementById('inhalt');
      if (fallback instanceof HTMLElement && typeof fallback.focus === 'function') {
        fallback.focus();
      }
    }
  }
}
