import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  AgentFile,
  AutomationRunLog,
  ProjectScript,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import { AutomationTaskCardComponent } from './automation-task-card.component';
import { formatDurationSec, formatTimestamp, historySummary } from './automations-ui.util';
import type { AutomationPatchPayload, ExtendedScheduledTask } from './automations-ui.util';

interface CardInputs {
  task?: ExtendedScheduledTask;
  workspace?: Workspace;
  schedules?: readonly ExtendedScheduledTask[];
  projectScripts?: readonly ProjectScript[];
  subagents?: readonly AgentFile[];
  providers?: readonly ProviderStatus[];
  activeProvider?: string;
  editing?: boolean;
  savingEdit?: boolean;
  editError?: string;
  toggling?: boolean;
  running?: boolean;
  deleting?: boolean;
  testingWebhook?: boolean;
  historyOpen?: boolean;
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repo/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-01T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    layers: [
      {
        id: 'backend',
        name: 'Backend API',
        path: '/repo/zenit-ops/backend',
        triggers: ['api'],
        canRequest: [],
        requireApproval: false,
        maxHops: 2,
      },
    ],
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeTask(overrides: Partial<ExtendedScheduledTask> = {}): ExtendedScheduledTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    name: 'Graph Refresh',
    kind: 'graph_refresh',
    intervalMinutes: 60,
    enabled: true,
    runCount: 2,
    createdAt: '2026-12-01T10:00:00Z',
    ...overrides,
  };
}

function makeScript(overrides: Partial<ProjectScript> = {}): ProjectScript {
  return {
    id: 'npm:test',
    layerId: 'backend',
    layerName: 'Backend',
    repoPath: '/repo/zenit-ops',
    source: 'npm',
    name: 'test',
    command: 'npm test',
    ...overrides,
  };
}

function makeAgent(overrides: Partial<AgentFile> = {}): AgentFile {
  return {
    name: 'qa-bot.md',
    path: '.agent/agents/qa-bot.md',
    content: '# QA Bot',
    spec: {
      id: 'qa-bot',
      title: 'QA Bot',
    },
    ...overrides,
  };
}

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'antigravity',
    name: 'Antigravity',
    binary: 'agy',
    found: true,
    flags: [],
    models: [
      {
        id: 'gemini-4-hydrogen',
        label: 'Gemini 4 Hydrogen',
        tier: 'Fast 4x',
      },
    ],
    ...overrides,
  };
}

function makeLog(overrides: Partial<AutomationRunLog> = {}): AutomationRunLog {
  return {
    timestamp: '2026-12-10T12:00:00Z',
    ok: true,
    summary: 'Lauf abgeschlossen',
    durationSec: 12.5,
    ...overrides,
  };
}

function normalizedText(el: Element | null): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

function requireElement<T extends Element>(el: T | null | undefined, description: string): T {
  expect(el, description).not.toBeNull();
  expect(el, description).toBeDefined();
  if (!el) {
    throw new Error(`Expected element to exist: ${description}`);
  }
  return el;
}

function requireButtonByLabel(root: ParentNode, ariaLabel: string): HTMLButtonElement {
  const button = root.querySelector<HTMLButtonElement>(`button[aria-label="${ariaLabel}"]`);
  return requireElement(button, `button[aria-label="${ariaLabel}"]`);
}

function waitForToggleEvent(details: HTMLDetailsElement): Promise<void> {
  return new Promise<void>((resolve) => {
    details.addEventListener('toggle', () => resolve(), { once: true });
  });
}

async function clickSummaryAndWaitForToggle(details: HTMLDetailsElement): Promise<void> {
  const summary = requireElement(details.querySelector<HTMLElement>('summary'), 'disclosure summary');
  const toggleFired = waitForToggleEvent(details);
  summary.click();
  await toggleFired;
}

describe('AutomationTaskCardComponent', () => {
  let fixture: ComponentFixture<AutomationTaskCardComponent>;
  let component: AutomationTaskCardComponent;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const setInputs = (inputs: CardInputs): void => {
    for (const [key, value] of Object.entries(inputs)) {
      if (value !== undefined) {
        fixture.componentRef.setInput(key, value);
      }
    }
    fixture.detectChanges();
  };

  const renderCard = (overrides: CardInputs = {}): void => {
    const task = overrides.task ?? makeTask();
    setInputs({
      task,
      workspace: overrides.workspace ?? makeWorkspace(),
      schedules: overrides.schedules ?? [task],
      projectScripts: overrides.projectScripts ?? [],
      subagents: overrides.subagents ?? [],
      providers: overrides.providers ?? [],
      activeProvider: overrides.activeProvider ?? '',
      editing: overrides.editing ?? false,
      savingEdit: overrides.savingEdit ?? false,
      editError: overrides.editError ?? '',
      toggling: overrides.toggling ?? false,
      running: overrides.running ?? false,
      deleting: overrides.deleting ?? false,
      testingWebhook: overrides.testingWebhook ?? false,
      historyOpen: overrides.historyOpen ?? false,
    });
  };

  const getBadges = (container: ParentNode = root()): HTMLElement[] =>
    Array.from(container.querySelectorAll<HTMLElement>('z-badge'));

  const findBadge = (container: ParentNode, text: string): HTMLElement | undefined =>
    getBadges(container).find((badge) => normalizedText(badge) === text);

  const getToggle = (): HTMLInputElement =>
    requireElement(root().querySelector<HTMLInputElement>('z-toggle input[role="switch"]'), 'toggle switch');

  const getDetails = (): HTMLDetailsElement =>
    requireElement(root().querySelector<HTMLDetailsElement>('details.z-disclosure'), 'history disclosure');

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [AutomationTaskCardComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(AutomationTaskCardComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture.destroy();
    vi.restoreAllMocks();
  });

  describe('metadata, status badges, and optional sections', () => {
    it('renders base task metadata and hides optional badges and boxes when unset', () => {
      renderCard({
        task: makeTask({
          name: 'Nightly Graph Sync',
          kind: 'graph_refresh',
          intervalMinutes: 60,
          runCount: 4,
          nextRunAt: '2026-12-10T14:00:00Z',
        }),
      });

      expect(component).toBeTruthy();
      const card = requireElement(root().querySelector<HTMLElement>('article.auto-card'), 'card article');
      expect(card.classList.contains('auto-card--editing')).toBe(false);
      expect(card.classList.contains('auto-card--ok')).toBe(false);
      expect(card.classList.contains('auto-card--error')).toBe(false);
      expect(card.classList.contains('auto-card--running')).toBe(false);
      expect(card.classList.contains('auto-card--paused')).toBe(false);

      expect(normalizedText(root().querySelector('.auto-card__title-group .title-sm'))).toBe(
        'Nightly Graph Sync',
      );

      const kindBadge = requireElement(findBadge(root(), 'Graph-Refresh'), 'kind badge');
      expect(kindBadge.classList.contains('z-badge--info')).toBe(true);

      const intervalBadge = requireElement(findBadge(root(), 'alle 60 Min'), 'interval badge');
      expect(intervalBadge.classList.contains('z-badge--info')).toBe(false);

      const statusBadge = requireElement(findBadge(root(), 'Ausstehend'), 'status badge');
      expect(statusBadge.querySelector('.z-badge__dot')).not.toBeNull();
      expect(statusBadge.classList.contains('z-badge--success')).toBe(false);
      expect(statusBadge.classList.contains('z-badge--danger')).toBe(false);
      expect(statusBadge.classList.contains('z-badge--info')).toBe(false);

      const metaText = normalizedText(root().querySelector('.auto-meta-row'));
      expect(metaText).toContain('4× ausgeführt');
      expect(metaText).toContain('Letzter Lauf: —');
      expect(metaText).toContain(`Nächster Lauf: ${formatTimestamp('2026-12-10T14:00:00Z')}`);

      expect(root().querySelector('.auto-flow-chain')).toBeNull();
      expect(root().querySelector('.auto-summary-box')).toBeNull();
      expect(root().querySelector('.auto-prompt-box')).toBeNull();
      expect(root().querySelector('app-automation-edit-form')).toBeNull();
    });

    it('renders cron, timeout, layer, script, subagent, AI, error summary, and prompt boxes', () => {
      const task = makeTask({
        name: 'Security Prompt',
        kind: 'custom_prompt',
        cronExpr: '0 9 * * 1-5',
        timeoutMinutes: 15,
        lastStatus: 'error',
        lastRunAt: '2026-12-10T09:00:00Z',
        lastSummary: 'Exit code 1 during audit',
        layerId: 'backend',
        scriptId: 'npm:test',
        subagent: 'qa-bot',
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'medium',
        prompt: 'Check auth guards',
      });

      renderCard({
        task,
        projectScripts: [makeScript()],
        subagents: [makeAgent()],
        providers: [makeProvider()],
      });

      const card = requireElement(root().querySelector<HTMLElement>('article.auto-card'), 'card article');
      expect(card.classList.contains('auto-card--error')).toBe(true);

      const cronBadge = requireElement(findBadge(root(), 'Cron: 0 9 * * 1-5'), 'cron badge');
      expect(cronBadge.classList.contains('z-badge--info')).toBe(true);
      expect(findBadge(root(), 'alle 60 Min')).toBeUndefined();

      expect(findBadge(root(), 'Timeout: 15 Min')).toBeDefined();
      const statusBadge = requireElement(findBadge(root(), 'Fehler'), 'error status badge');
      expect(statusBadge.classList.contains('z-badge--danger')).toBe(true);
      expect(statusBadge.querySelector('.z-badge__dot')).not.toBeNull();

      expect(findBadge(root(), 'Ebene: Backend API')).toBeDefined();
      const scriptBadge = requireElement(findBadge(root(), 'Skript: Backend · test'), 'script badge');
      expect(scriptBadge.classList.contains('z-badge--success')).toBe(true);
      const subagentBadge = requireElement(findBadge(root(), 'Subagent: qa-bot'), 'subagent badge');
      expect(subagentBadge.classList.contains('z-badge--info')).toBe(true);
      const aiBadge = requireElement(
        findBadge(root(), 'antigravity · gemini-4-hydrogen · medium'),
        'AI badge',
      );
      expect(aiBadge.classList.contains('z-badge--info')).toBe(true);

      const summaryBox = requireElement(root().querySelector('.auto-summary-box'), 'summary box');
      expect(summaryBox.classList.contains('auto-summary-box--error')).toBe(true);
      expect(normalizedText(summaryBox)).toBe('Exit code 1 during audit');

      const promptBox = requireElement(root().querySelector('.auto-prompt-box'), 'prompt box');
      expect(normalizedText(promptBox)).toBe('Prompt: Check auth guards');

      expect(normalizedText(root().querySelector('.auto-meta-row'))).toContain(
        `Letzter Lauf: ${formatTimestamp('2026-12-10T09:00:00Z')}`,
      );
    });

    it('renders pipeline ticket label, ok/running modifiers, and hides AI badge outside custom_prompt', () => {
      renderCard({
        task: makeTask({
          kind: 'pipeline',
          lastStatus: 'ok',
          lastSummary: 'Pipeline finished cleanly',
          layerId: 'unknown-layer',
          scriptId: 'unknown-script',
          provider: 'antigravity',
          model: 'gemini-4-hydrogen',
          effort: 'high',
          prompt: 'TICKET-42 deploy check',
        }),
      });

      const card = requireElement(root().querySelector<HTMLElement>('article.auto-card'), 'card article');
      expect(card.classList.contains('auto-card--ok')).toBe(true);
      expect(findBadge(root(), 'OK')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadge(root(), 'Ebene: unknown-layer')).toBeDefined();
      expect(findBadge(root(), 'Skript: unknown-script')).toBeDefined();
      expect(findBadge(root(), 'antigravity · gemini-4-hydrogen · high')).toBeUndefined();

      const summaryBox = requireElement(root().querySelector('.auto-summary-box'), 'summary box');
      expect(summaryBox.classList.contains('auto-summary-box--error')).toBe(false);
      expect(normalizedText(root().querySelector('.auto-prompt-box'))).toBe(
        'Pipeline-Ticket: TICKET-42 deploy check',
      );

      setInputs({
        task: makeTask({
          kind: 'ssh_check',
          lastStatus: 'running',
          prompt: 'zenitd-dev | systemctl is-active zenitd',
        }),
      });

      expect(card.classList.contains('auto-card--running')).toBe(true);
      expect(findBadge(root(), 'Läuft')?.classList.contains('z-badge--info')).toBe(true);
      expect(root().querySelector('.auto-prompt-box')).toBeNull();
    });
  });

  describe('enabled/disabled state and toggle', () => {
    it('renders active vs paused card state, toggle attributes, and next-run label', () => {
      const nextRunAt = '2026-12-10T15:30:00Z';
      renderCard({
        task: makeTask({
          name: 'Build Watch',
          enabled: true,
          nextRunAt,
        }),
      });

      const card = requireElement(root().querySelector<HTMLElement>('article.auto-card'), 'card article');
      const toggle = getToggle();
      expect(card.classList.contains('auto-card--paused')).toBe(false);
      expect(toggle.checked).toBe(true);
      expect(toggle.disabled).toBe(false);
      expect(toggle.getAttribute('aria-label')).toBe(
        'Automation Build Watch aktivieren oder pausieren',
      );
      expect(normalizedText(root().querySelector('.auto-toggle-wrap'))).toBe('Aktiv');
      expect(normalizedText(root().querySelector('.auto-meta-row'))).toContain(
        `Nächster Lauf: ${formatTimestamp(nextRunAt)}`,
      );

      setInputs({
        task: makeTask({
          name: 'Build Watch',
          enabled: false,
          nextRunAt,
        }),
      });

      expect(card.classList.contains('auto-card--paused')).toBe(true);
      expect(toggle.checked).toBe(false);
      expect(normalizedText(root().querySelector('.auto-toggle-wrap'))).toBe('Pausiert');
      expect(normalizedText(root().querySelector('.auto-meta-row'))).toContain(
        'Nächster Lauf: Pausiert',
      );

      setInputs({
        task: makeTask({
          name: 'Build Watch',
          enabled: false,
          triggerEvent: 'deploy.succeeded',
          nextRunAt,
        }),
      });

      expect(normalizedText(root().querySelector('.auto-meta-row'))).toContain(
        'Nächster Lauf: Event-basiert (Deploy OK)',
      );
    });

    it('emits toggleEnabled on user click for both enabled and paused tasks', () => {
      const emitted: boolean[] = [];
      component.toggleEnabled.subscribe((value: boolean) => emitted.push(value));

      renderCard({ task: makeTask({ enabled: true }) });
      const toggle = getToggle();
      toggle.click();
      fixture.detectChanges();

      expect(emitted).toEqual([false]);

      toggle.click();
      fixture.detectChanges();

      expect(emitted).toEqual([false, true]);
    });

    it('disables the toggle and suppresses toggleEnabled while toggling is true', () => {
      const emitted: boolean[] = [];
      component.toggleEnabled.subscribe((value: boolean) => emitted.push(value));

      renderCard({ task: makeTask({ enabled: true }), toggling: true });
      const toggle = getToggle();
      expect(toggle.disabled).toBe(true);

      toggle.click();
      fixture.detectChanges();

      expect(emitted).toEqual([]);
      expect(toggle.checked).toBe(true);
    });
  });

  describe('workflow chain group rendering', () => {
    it('renders the event-driven workflow chain group with resolved task names and webhook mode', () => {
      const mainTask = makeTask({
        id: 't-main',
        name: 'Deploy Trigger',
        kind: 'deploy',
        triggerEvent: 'deploy.succeeded',
        onSuccessTaskId: 't-ok',
        onFailureTaskId: 't-fail',
        notifyWebhookUrl: 'https://hooks.example.test/ops',
        notifyOn: 'always',
      });
      const successTask = makeTask({ id: 't-ok', name: 'Smoke Checks', kind: 'quality_gate' });
      const failureTask = makeTask({ id: 't-fail', name: 'Incident Hook', kind: 'webhook' });

      renderCard({
        task: mainTask,
        schedules: [mainTask, successTask, failureTask],
      });

      const chain = requireElement(
        root().querySelector<HTMLElement>('.auto-flow-chain[role="group"][aria-label="Workflow-Verkettung"]'),
        'workflow chain group',
      );
      const badges = getBadges(chain);
      expect(badges.map((b) => normalizedText(b))).toEqual([
        'Trigger: Deploy OK',
        'Auto-Deploy',
        'OK → Smoke Checks',
        'Fehler → Incident Hook',
        'Webhook (always)',
      ]);
      expect(badges[0].classList.contains('z-badge--warning')).toBe(true);
      expect(badges[1].classList.contains('z-badge--warning')).toBe(true);
      expect(badges[2].classList.contains('z-badge--success')).toBe(true);
      expect(badges[3].classList.contains('z-badge--danger')).toBe(true);
      expect(badges[4].classList.contains('z-badge--info')).toBe(true);
      expect(chain.querySelectorAll('.auto-flow-arrow')).toHaveLength(4);
      expect(
        Array.from(chain.querySelectorAll('.auto-flow-arrow')).every(
          (arrow) => arrow.getAttribute('aria-hidden') === 'true',
        ),
      ).toBe(true);
    });

    it('renders schedule/cron trigger fallbacks, unresolved target IDs, and default webhook notifyOn', () => {
      renderCard({
        task: makeTask({
          id: 't-cron',
          kind: 'quality_gate',
          cronExpr: '*/30 * * * *',
          onSuccessTaskId: 'missing-ok-id',
          onFailureTaskId: 'missing-fail-id',
          notifyWebhookUrl: 'https://hooks.example.test/alerts',
        }),
        schedules: [],
      });

      const chain = requireElement(
        root().querySelector<HTMLElement>('.auto-flow-chain[role="group"][aria-label="Workflow-Verkettung"]'),
        'workflow chain group',
      );
      const badges = getBadges(chain);
      expect(badges.map((b) => normalizedText(b))).toEqual([
        'Trigger: */30 * * * *',
        'Qualitäts-Gate',
        'OK → missing-ok-id',
        'Fehler → missing-fail-id',
        'Webhook (error)',
      ]);
      expect(badges[0].classList.contains('z-badge--warning')).toBe(false);
      expect(badges[1].classList.contains('z-badge--success')).toBe(true);

      setInputs({
        task: makeTask({
          id: 't-interval',
          kind: 'repo_audit',
          intervalMinutes: 45,
          onSuccessTaskId: 't-next',
        }),
        schedules: [makeTask({ id: 't-next', name: 'Follow-Up' })],
      });

      const intervalBadges = getBadges(
        requireElement(root().querySelector('.auto-flow-chain'), 'updated workflow chain'),
      );
      expect(intervalBadges.map((b) => normalizedText(b))).toEqual([
        'Trigger: alle 45m',
        'Repo-Audit',
        'OK → Follow-Up',
      ]);
    });
  });

  describe('history disclosure toggle and run logs', () => {
    it('renders empty history disclosure closed by default', () => {
      renderCard({ task: makeTask({ history: [] }) });

      const details = getDetails();
      expect(details.open).toBe(false);
      expect(normalizedText(details.querySelector('summary'))).toContain('Verlauf (0)');
      expect(normalizedText(details.querySelector('summary small'))).toBe(
        'Keine Läufe protokolliert',
      );
      expect(normalizedText(details.querySelector('.auto-muted-p'))).toBe(
        'Noch keine Ausführungen protokolliert.',
      );
      expect(details.querySelector('.auto-history-list')).toBeNull();
    });

    it('sorts history logs newest-first with status badges, durations, and empty summary fallback', () => {
      const oldest = makeLog({
        timestamp: '2026-12-08T08:00:00Z',
        ok: true,
        summary: 'Erster Lauf',
        durationSec: 4,
      });
      const latest = makeLog({
        timestamp: '2026-12-10T10:30:00Z',
        ok: false,
        summary: '',
        durationSec: 125,
      });
      const middle = makeLog({
        timestamp: '2026-12-09T09:15:00Z',
        ok: true,
        summary: 'Zweiter Lauf',
        durationSec: 12.5,
      });
      const task = makeTask({ history: [oldest, latest, middle] });

      renderCard({ task, historyOpen: true });

      const details = getDetails();
      expect(details.open).toBe(true);
      expect(normalizedText(details.querySelector('summary'))).toContain('Verlauf (3)');
      expect(normalizedText(details.querySelector('summary small'))).toBe(historySummary(task));

      const rows = Array.from(details.querySelectorAll<HTMLElement>('.auto-history-row'));
      expect(rows).toHaveLength(3);

      expect(rows[0].classList.contains('auto-history-row--error')).toBe(true);
      const latestBadge = requireElement(rows[0].querySelector('z-badge'), 'latest badge');
      expect(latestBadge.classList.contains('z-badge--danger')).toBe(true);
      expect(latestBadge.querySelector('.z-badge__dot')).not.toBeNull();
      expect(normalizedText(latestBadge)).toBe('Fehler');
      expect(normalizedText(rows[0])).toContain(formatTimestamp(latest.timestamp));
      expect(rows[0].querySelector('.z-subtle')?.textContent?.trim()).toBe(
        formatDurationSec(latest.durationSec),
      );
      expect(normalizedText(rows[0].querySelector('.auto-history-summary'))).toBe(
        '(Keine Zusammenfassung)',
      );

      expect(rows[1].classList.contains('auto-history-row--error')).toBe(false);
      expect(rows[1].querySelector('z-badge')?.classList.contains('z-badge--success')).toBe(true);
      expect(normalizedText(rows[1].querySelector('.auto-history-summary'))).toBe('Zweiter Lauf');
      expect(rows[1].querySelector('.z-subtle')?.textContent?.trim()).toBe(
        formatDurationSec(middle.durationSec),
      );

      expect(rows[2].classList.contains('auto-history-row--error')).toBe(false);
      expect(normalizedText(rows[2].querySelector('.auto-history-summary'))).toBe('Erster Lauf');
      expect(rows[2].querySelector('.z-subtle')?.textContent?.trim()).toBe(
        formatDurationSec(oldest.durationSec),
      );
    });

    it('emits historyOpenChange on summary click and syncs controlled historyOpen without spurious emits', async () => {
      const emitted: boolean[] = [];
      component.historyOpenChange.subscribe((open: boolean) => {
        emitted.push(open);
        fixture.componentRef.setInput('historyOpen', open);
        fixture.detectChanges();
      });

      renderCard({ task: makeTask({ history: [makeLog()] }), historyOpen: false });
      const details = getDetails();
      expect(details.open).toBe(false);

      await clickSummaryAndWaitForToggle(details);
      expect(details.open).toBe(true);
      expect(emitted).toEqual([true]);

      await clickSummaryAndWaitForToggle(details);
      expect(details.open).toBe(false);
      expect(emitted).toEqual([true, false]);

      emitted.length = 0;
      const openToggle = waitForToggleEvent(details);
      setInputs({ historyOpen: true });
      expect(details.open).toBe(true);
      await openToggle;

      const closeToggle = waitForToggleEvent(details);
      setInputs({ historyOpen: false });
      expect(details.open).toBe(false);
      await closeToggle;

      expect(emitted).toEqual([]);
    });
  });

  describe('edit, runNow, and delete outputs', () => {
    it('emits startEdit when closed, cancelEdit when editing, and forwards edit form outputs', async () => {
      const task = makeTask({
        id: 'task-1',
        name: 'Graph Refresh',
        notifyWebhookUrl: 'https://hooks.example.test/ops',
        notifyOn: 'error',
      });
      const startEditSpy = vi.fn<() => void>();
      const cancelEditSpy = vi.fn<() => void>();
      const savedPayloads: AutomationPatchPayload[] = [];
      const validationErrors: string[] = [];
      const webhookTests: { url: string; name: string }[] = [];

      component.startEdit.subscribe(startEditSpy);
      component.cancelEdit.subscribe(cancelEditSpy);
      component.saveEdit.subscribe((payload: AutomationPatchPayload) => savedPayloads.push(payload));
      component.editValidationError.subscribe((message: string) => validationErrors.push(message));
      component.testWebhook.subscribe((payload: { url: string; name: string }) =>
        webhookTests.push(payload),
      );

      renderCard({ task, editing: false });
      const editBtn = requireButtonByLabel(root(), 'Bearbeiten: Graph Refresh');
      expect(normalizedText(editBtn)).toContain('Bearbeiten');
      expect(root().querySelector('app-automation-edit-form')).toBeNull();

      editBtn.click();
      fixture.detectChanges();
      expect(startEditSpy).toHaveBeenCalledTimes(1);
      expect(cancelEditSpy).not.toHaveBeenCalled();

      setInputs({ editing: true });
      const card = requireElement(root().querySelector<HTMLElement>('article.auto-card'), 'card article');
      expect(card.classList.contains('auto-card--editing')).toBe(true);
      expect(root().querySelector('app-automation-edit-form')).not.toBeNull();

      const closeBtn = requireButtonByLabel(root(), 'Schließen: Graph Refresh');
      expect(normalizedText(closeBtn)).toContain('Schließen');
      closeBtn.click();
      fixture.detectChanges();
      expect(cancelEditSpy).toHaveBeenCalledTimes(1);

      const formCancelBtn = requireElement(
        Array.from(root().querySelectorAll<HTMLButtonElement>('app-automation-edit-form button')).find(
          (btn) => normalizedText(btn) === 'Abbrechen',
        ) ?? null,
        'edit form cancel button',
      );
      formCancelBtn.click();
      fixture.detectChanges();
      expect(cancelEditSpy).toHaveBeenCalledTimes(2);

      const form = requireElement(
        root().querySelector<HTMLFormElement>('app-automation-edit-form form'),
        'edit form',
      );
      const nameInput = requireElement(
        form.querySelector<HTMLInputElement>('input[id="edit-name-task-1"]'),
        'edit name input',
      );

      await fixture.whenStable();
      nameInput.value = '';
      nameInput.dispatchEvent(new Event('input'));
      fixture.detectChanges();
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
      fixture.detectChanges();

      expect(validationErrors).toEqual(['Bitte gib einen Namen für die Automation ein.']);
      expect(savedPayloads).toEqual([]);

      nameInput.value = 'Renamed Refresh';
      nameInput.dispatchEvent(new Event('input'));
      fixture.detectChanges();
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
      fixture.detectChanges();

      expect(validationErrors).toEqual(['Bitte gib einen Namen für die Automation ein.', '']);
      expect(savedPayloads).toEqual([
        {
          name: 'Renamed Refresh',
          intervalMinutes: 60,
          cronExpr: '',
          timeoutMinutes: 0,
          enabled: true,
          layerId: '',
          prompt: '',
          scriptId: '',
          subagent: '',
          provider: '',
          model: '',
          effort: '',
          triggerEvent: '',
          onSuccessTaskId: '',
          onFailureTaskId: '',
          notifyWebhookUrl: 'https://hooks.example.test/ops',
          notifyOn: 'error',
        },
      ]);

      const testWebhookBtn = requireButtonByLabel(
        root(),
        'Testen: Alert-Webhook für Renamed Refresh',
      );
      testWebhookBtn.click();
      fixture.detectChanges();

      expect(webhookTests).toEqual([
        {
          url: 'https://hooks.example.test/ops',
          name: 'Renamed Refresh',
        },
      ]);
    });

    it('emits runNow when idle and disables the button while running or lastStatus is running', () => {
      const runNowSpy = vi.fn<() => void>();
      component.runNow.subscribe(runNowSpy);

      renderCard({ task: makeTask({ name: 'Deploy Check' }), running: false });
      const runBtn = requireButtonByLabel(root(), 'Jetzt ausführen: Deploy Check');
      expect(runBtn.disabled).toBe(false);
      expect(runBtn.getAttribute('aria-busy')).toBeNull();

      runBtn.click();
      expect(runNowSpy).toHaveBeenCalledTimes(1);

      setInputs({ running: true });
      expect(runBtn.disabled).toBe(true);
      expect(runBtn.getAttribute('aria-busy')).toBe('true');
      runBtn.click();
      expect(runNowSpy).toHaveBeenCalledTimes(1);

      setInputs({
        running: false,
        task: makeTask({ name: 'Deploy Check', lastStatus: 'running' }),
      });
      expect(runBtn.disabled).toBe(true);
      expect(runBtn.getAttribute('aria-busy')).toBeNull();
      runBtn.click();
      expect(runNowSpy).toHaveBeenCalledTimes(1);
    });

    it('emits deleteTask when idle and disables the button while deleting', () => {
      const deleteSpy = vi.fn<() => void>();
      component.deleteTask.subscribe(deleteSpy);

      renderCard({ task: makeTask({ name: 'Old Audit' }), deleting: false });
      const deleteBtn = requireButtonByLabel(root(), 'Löschen: Old Audit');
      expect(deleteBtn.disabled).toBe(false);
      expect(deleteBtn.getAttribute('aria-busy')).toBeNull();

      deleteBtn.click();
      expect(deleteSpy).toHaveBeenCalledTimes(1);

      setInputs({ deleting: true });
      expect(deleteBtn.disabled).toBe(true);
      expect(deleteBtn.getAttribute('aria-busy')).toBe('true');
      deleteBtn.click();
      expect(deleteSpy).toHaveBeenCalledTimes(1);
    });
  });
});
