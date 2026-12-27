import { CdkDrag, CdkDropList, CdkDropListGroup } from '@angular/cdk/drag-drop';
import type { CdkDragDrop } from '@angular/cdk/drag-drop';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Goal } from '../../core/autopilot.models';
import type { LayerConfig, TaskStatus } from '../../core/models';
import { TaskKanbanBoardComponent } from './task-kanban-board.component';
import { KANBAN_COLUMNS } from './tasks-ui.util';
import type { ExtendedProjectTask } from './tasks-ui.util';

interface BoardInputs {
  columnsTasks: Record<TaskStatus, ExtendedProjectTask[]>;
  layers: readonly LayerConfig[];
  goals: readonly Goal[];
  hasActiveFilters: boolean;
  busyTaskId: string;
  editingTaskId: string;
  triagingTaskId: string;
  fixingTaskId: string;
  launchingTaskId: string;
  launchMode: 'pipeline' | 'agent' | '';
}

function makeColumns(
  overrides: Partial<Record<TaskStatus, ExtendedProjectTask[]>> = {},
): Record<TaskStatus, ExtendedProjectTask[]> {
  return {
    backlog: [],
    in_progress: [],
    review: [],
    done: [],
    ...overrides,
  };
}

function makeTask(overrides: Partial<ExtendedProjectTask> = {}): ExtendedProjectTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    title: 'Fix login redirect',
    description: 'Redirect fails after token refresh',
    category: 'bug',
    status: 'backlog',
    priority: 'medium',
    tags: ['auth'],
    createdAt: '2026-12-20T10:00:00.000Z',
    updatedAt: '2026-12-21T10:00:00.000Z',
    ...overrides,
  };
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend API',
    path: '/repo/backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 3,
    ...overrides,
  };
}

function makeGoal(overrides: Partial<Goal> = {}): Goal {
  return {
    id: 'goal-1234567890',
    workspaceId: 'ws-1',
    title: 'Ship self-improvement studio',
    description: 'Deliver the studio',
    status: 'active',
    priority: 'high',
    createdAt: '2026-12-20T10:00:00.000Z',
    updatedAt: '2026-12-21T10:00:00.000Z',
    ...overrides,
  };
}

function normalizedText(el: Element | null | undefined): string {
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
  return requireElement(
    root.querySelector<HTMLButtonElement>(`button[aria-label="${ariaLabel}"]`),
    `button[aria-label="${ariaLabel}"]`,
  );
}

function requireArticle(root: ParentNode, title: string): HTMLElement {
  return requireElement(
    root.querySelector<HTMLElement>(`article.task-card[aria-label="${title}"]`),
    `article.task-card[aria-label="${title}"]`,
  );
}

function getBadges(container: ParentNode): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>('z-badge'));
}

function findBadge(container: ParentNode, text: string): HTMLElement | undefined {
  return getBadges(container).find((badge) => normalizedText(badge) === text);
}

function hasAnyColorBadgeModifier(badge: HTMLElement): boolean {
  return (
    badge.classList.contains('z-badge--success') ||
    badge.classList.contains('z-badge--warning') ||
    badge.classList.contains('z-badge--danger') ||
    badge.classList.contains('z-badge--info')
  );
}

describe('TaskKanbanBoardComponent', () => {
  let fixture: ComponentFixture<TaskKanbanBoardComponent> | undefined;
  let component: TaskKanbanBoardComponent;

  const getFixture = (): ComponentFixture<TaskKanbanBoardComponent> => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture;
  };

  const getRoot = (): HTMLElement => getFixture().nativeElement as HTMLElement;

  const renderBoard = (overrides: Partial<BoardInputs> = {}): HTMLElement => {
    const activeFixture = getFixture();
    const merged: BoardInputs = {
      columnsTasks: makeColumns(),
      layers: [],
      goals: [],
      hasActiveFilters: false,
      busyTaskId: '',
      editingTaskId: '',
      triagingTaskId: '',
      fixingTaskId: '',
      launchingTaskId: '',
      launchMode: '',
      ...overrides,
    };

    activeFixture.componentRef.setInput('columnsTasks', merged.columnsTasks);
    activeFixture.componentRef.setInput('layers', merged.layers);
    activeFixture.componentRef.setInput('goals', merged.goals);
    activeFixture.componentRef.setInput('hasActiveFilters', merged.hasActiveFilters);
    activeFixture.componentRef.setInput('busyTaskId', merged.busyTaskId);
    activeFixture.componentRef.setInput('editingTaskId', merged.editingTaskId);
    activeFixture.componentRef.setInput('triagingTaskId', merged.triagingTaskId);
    activeFixture.componentRef.setInput('fixingTaskId', merged.fixingTaskId);
    activeFixture.componentRef.setInput('launchingTaskId', merged.launchingTaskId);
    activeFixture.componentRef.setInput('launchMode', merged.launchMode);
    activeFixture.detectChanges();
    return getRoot();
  };

  const updateInputs = (overrides: Partial<BoardInputs>): void => {
    const activeFixture = getFixture();
    if (overrides.columnsTasks !== undefined) {
      activeFixture.componentRef.setInput('columnsTasks', overrides.columnsTasks);
    }
    if (overrides.layers !== undefined) {
      activeFixture.componentRef.setInput('layers', overrides.layers);
    }
    if (overrides.goals !== undefined) {
      activeFixture.componentRef.setInput('goals', overrides.goals);
    }
    if (overrides.hasActiveFilters !== undefined) {
      activeFixture.componentRef.setInput('hasActiveFilters', overrides.hasActiveFilters);
    }
    if (overrides.busyTaskId !== undefined) {
      activeFixture.componentRef.setInput('busyTaskId', overrides.busyTaskId);
    }
    if (overrides.editingTaskId !== undefined) {
      activeFixture.componentRef.setInput('editingTaskId', overrides.editingTaskId);
    }
    if (overrides.triagingTaskId !== undefined) {
      activeFixture.componentRef.setInput('triagingTaskId', overrides.triagingTaskId);
    }
    if (overrides.fixingTaskId !== undefined) {
      activeFixture.componentRef.setInput('fixingTaskId', overrides.fixingTaskId);
    }
    if (overrides.launchingTaskId !== undefined) {
      activeFixture.componentRef.setInput('launchingTaskId', overrides.launchingTaskId);
    }
    if (overrides.launchMode !== undefined) {
      activeFixture.componentRef.setInput('launchMode', overrides.launchMode);
    }
    activeFixture.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [TaskKanbanBoardComponent],
      providers: [provideRouter([])],
    }).compileComponents();

    fixture = TestBed.createComponent(TaskKanbanBoardComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    vi.restoreAllMocks();
    TestBed.resetTestingModule();
  });

  describe('columns, count badges, and empty states', () => {
    it('renders four labeled columns with workflow count badges and unfiltered empty states', () => {
      const root = renderBoard({ columnsTasks: makeColumns(), hasActiveFilters: false });

      expect(component).toBeTruthy();
      const board = requireElement(
        root.querySelector<HTMLElement>('section.task-board[aria-label="Aufgaben und Tickets Board"]'),
        'kanban board section',
      );
      expect(getFixture().debugElement.query(By.directive(CdkDropListGroup))).not.toBeNull();

      const cols = Array.from(board.querySelectorAll<HTMLElement>('.task-col'));
      expect(cols).toHaveLength(KANBAN_COLUMNS.length);

      cols.forEach((colEl, index) => {
        const expected = KANBAN_COLUMNS[index];
        const heading = requireElement(
          colEl.querySelector<HTMLElement>('.task-col__head [role="heading"][aria-level="2"]'),
          `column heading ${expected.label}`,
        );
        expect(normalizedText(heading)).toBe(expected.label);

        const countBadge = requireElement(
          colEl.querySelector<HTMLElement>('.task-col__head z-badge'),
          `count badge ${expected.label}`,
        );
        expect(normalizedText(countBadge)).toBe('0');
        if (expected.badgeStatus === 'neutral') {
          expect(hasAnyColorBadgeModifier(countBadge)).toBe(false);
        } else {
          expect(countBadge.classList.contains(`z-badge--${expected.badgeStatus}`)).toBe(true);
        }

        expect(normalizedText(colEl.querySelector('.task-col__empty'))).toBe(
          `Keine Tickets in „${expected.label}“ — Karte hier ablegen.`,
        );
        expect(colEl.querySelectorAll('article.task-card')).toHaveLength(0);
      });
    });

    it('switches empty-state copy when hasActiveFilters toggles between true and false', () => {
      const root = renderBoard({ columnsTasks: makeColumns(), hasActiveFilters: true });

      const emptyMessages = (): string[] =>
        Array.from(root.querySelectorAll<HTMLElement>('.task-col__empty')).map((el) =>
          normalizedText(el),
        );

      expect(emptyMessages()).toEqual(
        KANBAN_COLUMNS.map((col) => `Keine passenden Tickets in „${col.label}“.`),
      );

      updateInputs({ hasActiveFilters: false });

      expect(emptyMessages()).toEqual(
        KANBAN_COLUMNS.map((col) => `Keine Tickets in „${col.label}“ — Karte hier ablegen.`),
      );
    });

    it('renders mixed empty and populated columns with accurate counts and card order', () => {
      const root = renderBoard({
        columnsTasks: makeColumns({
          backlog: [
            makeTask({ id: 't-1', title: 'First backlog task', status: 'backlog' }),
            makeTask({ id: 't-2', title: 'Second backlog task', status: 'backlog' }),
          ],
          review: [makeTask({ id: 't-3', title: 'Review API contract', status: 'review' })],
        }),
        hasActiveFilters: true,
      });

      const cols = Array.from(root.querySelectorAll<HTMLElement>('.task-col'));
      expect(cols).toHaveLength(4);

      expect(normalizedText(cols[0].querySelector('.task-col__head z-badge'))).toBe('2');
      expect(cols[0].querySelector('.task-col__empty')).toBeNull();
      expect(
        Array.from(cols[0].querySelectorAll<HTMLElement>('article.task-card')).map((card) =>
          card.getAttribute('aria-label'),
        ),
      ).toEqual(['First backlog task', 'Second backlog task']);

      expect(normalizedText(cols[1].querySelector('.task-col__head z-badge'))).toBe('0');
      expect(normalizedText(cols[1].querySelector('.task-col__empty'))).toBe(
        'Keine passenden Tickets in „In Arbeit“.',
      );

      expect(normalizedText(cols[2].querySelector('.task-col__head z-badge'))).toBe('1');
      expect(cols[2].querySelector('.task-col__empty')).toBeNull();
      expect(
        Array.from(cols[2].querySelectorAll<HTMLElement>('article.task-card')).map((card) =>
          card.getAttribute('aria-label'),
        ),
      ).toEqual(['Review API contract']);

      expect(normalizedText(cols[3].querySelector('.task-col__head z-badge'))).toBe('0');
      expect(normalizedText(cols[3].querySelector('.task-col__empty'))).toBe(
        'Keine passenden Tickets in „Erledigt“.',
      );
    });
  });

  describe('priority classes, editing state, and drag-and-drop', () => {
    it('applies priority modifiers and highlights only the card matching editingTaskId', () => {
      const root = renderBoard({
        columnsTasks: makeColumns({
          backlog: [
            makeTask({ id: 'p-crit', title: 'Critical outage', priority: 'critical' }),
            makeTask({ id: 'p-high', title: 'High latency', priority: 'high' }),
          ],
          in_progress: [
            makeTask({
              id: 'p-med',
              title: 'Medium polish',
              status: 'in_progress',
              priority: 'medium',
            }),
          ],
          done: [
            makeTask({
              id: 'p-low',
              title: 'Low chore',
              status: 'done',
              priority: 'low',
            }),
          ],
        }),
        editingTaskId: 'p-high',
      });

      const criticalCard = requireArticle(root, 'Critical outage');
      const highCard = requireArticle(root, 'High latency');
      const mediumCard = requireArticle(root, 'Medium polish');
      const lowCard = requireArticle(root, 'Low chore');

      expect(criticalCard.classList.contains('task-card--critical')).toBe(true);
      expect(highCard.classList.contains('task-card--high')).toBe(true);
      expect(mediumCard.classList.contains('task-card--medium')).toBe(true);
      expect(lowCard.classList.contains('task-card--low')).toBe(true);

      expect(criticalCard.classList.contains('task-card--editing')).toBe(false);
      expect(highCard.classList.contains('task-card--editing')).toBe(true);
      expect(mediumCard.classList.contains('task-card--editing')).toBe(false);
      expect(lowCard.classList.contains('task-card--editing')).toBe(false);

      updateInputs({ editingTaskId: 'p-low' });
      expect(highCard.classList.contains('task-card--editing')).toBe(false);
      expect(lowCard.classList.contains('task-card--editing')).toBe(true);

      updateInputs({ editingTaskId: '' });
      expect(lowCard.classList.contains('task-card--editing')).toBe(false);
    });

    it('binds drop list statuses, drag data, disabled busy cards, and emits taskDrop payloads', () => {
      const firstTask = makeTask({ id: 'drag-1', title: 'Drag first', status: 'backlog' });
      const secondTask = makeTask({ id: 'drag-2', title: 'Drag second', status: 'backlog' });
      const emitted: CdkDragDrop<TaskStatus, TaskStatus, ExtendedProjectTask>[] = [];
      component.taskDrop.subscribe(
        (event: CdkDragDrop<TaskStatus, TaskStatus, ExtendedProjectTask>) => emitted.push(event),
      );

      renderBoard({
        columnsTasks: makeColumns({ backlog: [firstTask, secondTask] }),
        busyTaskId: 'drag-2',
      });

      const activeFixture = getFixture();
      const dropLists: CdkDropList<TaskStatus>[] = activeFixture.debugElement
        .queryAll(By.directive(CdkDropList))
        .map((de) => de.injector.get<CdkDropList<TaskStatus>>(CdkDropList));
      expect(dropLists.map((list) => list.data)).toEqual([
        'backlog',
        'in_progress',
        'review',
        'done',
      ]);

      const drags: CdkDrag<ExtendedProjectTask>[] = activeFixture.debugElement
        .queryAll(By.directive(CdkDrag))
        .map((de) => de.injector.get<CdkDrag<ExtendedProjectTask>>(CdkDrag));
      expect(drags).toHaveLength(2);
      expect(drags[0].data).toBe(firstTask);
      expect(drags[0].disabled).toBe(false);
      expect(drags[0].element.nativeElement.classList.contains('cdk-drag-disabled')).toBe(false);

      expect(drags[1].data).toBe(secondTask);
      expect(drags[1].disabled).toBe(true);
      expect(drags[1].element.nativeElement.classList.contains('cdk-drag-disabled')).toBe(true);

      const crossColumnDrop: CdkDragDrop<TaskStatus, TaskStatus, ExtendedProjectTask> = {
        previousIndex: 0,
        currentIndex: 0,
        item: drags[0],
        container: dropLists[2],
        previousContainer: dropLists[0],
        isPointerOverContainer: true,
        distance: { x: 320, y: 12 },
        dropPoint: { x: 400, y: 180 },
        event: new MouseEvent('mouseup'),
      };
      dropLists[2].dropped.emit(crossColumnDrop);

      const reorderDrop: CdkDragDrop<TaskStatus, TaskStatus, ExtendedProjectTask> = {
        previousIndex: 0,
        currentIndex: 1,
        item: drags[0],
        container: dropLists[0],
        previousContainer: dropLists[0],
        isPointerOverContainer: true,
        distance: { x: 0, y: 140 },
        dropPoint: { x: 100, y: 260 },
        event: new MouseEvent('mouseup'),
      };
      dropLists[0].dropped.emit(reorderDrop);
      activeFixture.detectChanges();

      expect(emitted).toEqual([crossColumnDrop, reorderDrop]);
      expect(emitted[0].item.data.id).toBe('drag-1');
      expect(emitted[0].previousContainer.data).toBe('backlog');
      expect(emitted[0].container.data).toBe('review');
      expect(emitted[1].previousIndex).toBe(0);
      expect(emitted[1].currentIndex).toBe(1);
    });
  });

  describe('card metadata badges, triage findings, and links', () => {
    it('renders priority, category, layer, goal, dependency, branch, tag, and forge issue badges', () => {
      const root = renderBoard({
        layers: [makeLayer({ id: 'api', name: 'API Gateway' })],
        goals: [
          makeGoal({ id: 'g-short', title: 'Auth Harden' }),
          makeGoal({ id: 'g-long', title: 'A very long goal title exceeding twenty-six chars' }),
        ],
        columnsTasks: makeColumns({
          backlog: [
            makeTask({
              id: 'meta-full',
              title: 'Full metadata ticket',
              description: 'Verify every badge renders',
              category: 'incident',
              priority: 'critical',
              targetLayer: 'api',
              goalId: 'g-short',
              dependsOn: ['dep-1', 'dep-2'],
              branch: 'fix/auth-redirect',
              forgeIssueUrl: 'https://github.com/org/repo/issues/42',
              tags: ['oauth', 'urgent'],
            }),
            makeTask({
              id: 'meta-fallback',
              title: 'Fallback metadata ticket',
              description: '',
              category: 'feature',
              priority: 'low',
              targetLayer: undefined,
              goalId: 'g-long',
              dependsOn: ['dep-1'],
              forgeIssueUrl: 'javascript:alert(1)',
              githubIssue: 12,
              tags: [],
            }),
            makeTask({
              id: 'meta-missing-refs',
              title: 'Unknown refs ticket',
              category: 'support',
              priority: 'high',
              targetLayer: 'custom-layer',
              goalId: 'missing-goal-id',
              forgeIssueUrl: 'https://gitlab.example.com/org/repo/-/work_items/9',
              tags: [],
            }),
          ],
        }),
      });

      const fullCard = requireArticle(root, 'Full metadata ticket');
      expect(normalizedText(fullCard.querySelector('.task-card__title'))).toBe(
        'Full metadata ticket',
      );
      expect(normalizedText(fullCard.querySelector('.task-card__desc'))).toBe(
        'Verify every badge renders',
      );
      expect(requireElement(findBadge(fullCard, 'Kritisch'), 'critical badge').classList.contains('z-badge--danger')).toBe(true);
      expect(requireElement(findBadge(fullCard, 'Incident'), 'incident badge').classList.contains('z-badge--danger')).toBe(true);
      expect(requireElement(findBadge(fullCard, 'API Gateway'), 'layer badge').classList.contains('z-badge--info')).toBe(true);
      expect(requireElement(findBadge(fullCard, '2 Abhängigkeiten'), 'plural deps').classList.contains('z-badge--warning')).toBe(true);
      expect(findBadge(fullCard, 'fix/auth-redirect')).toBeDefined();
      expect(findBadge(fullCard, 'oauth')).toBeDefined();
      expect(findBadge(fullCard, 'urgent')).toBeDefined();

      const goalLink = requireElement(
        fullCard.querySelector<HTMLAnchorElement>('a.task-badge-link[href="/goals"]'),
        'goal router link',
      );
      expect(normalizedText(goalLink)).toBe('Goal: Auth Harden');

      const githubLink = requireElement(
        fullCard.querySelector<HTMLAnchorElement>(
          'a.task-badge-link[href="https://github.com/org/repo/issues/42"]',
        ),
        'GitHub issue link',
      );
      expect(githubLink.getAttribute('target')).toBe('_blank');
      expect(githubLink.getAttribute('rel')).toBe('noopener noreferrer');
      expect(githubLink.getAttribute('aria-label')).toBe('GitHub #42 (öffnet in neuem Tab)');
      expect(normalizedText(githubLink)).toBe('GitHub #42 ↗');

      const fallbackCard = requireArticle(root, 'Fallback metadata ticket');
      expect(fallbackCard.querySelector('.task-card__desc')).toBeNull();
      expect(hasAnyColorBadgeModifier(requireElement(findBadge(fallbackCard, 'Niedrig'), 'low badge'))).toBe(false);
      expect(requireElement(findBadge(fallbackCard, 'Feature'), 'feature badge').classList.contains('z-badge--info')).toBe(true);
      expect(hasAnyColorBadgeModifier(requireElement(findBadge(fallbackCard, 'Gesamt-Projekt'), 'root layer badge'))).toBe(false);
      expect(normalizedText(fallbackCard.querySelector('a[href="/goals"]'))).toBe(
        'Goal: A very long goal title ex…',
      );
      expect(findBadge(fallbackCard, '1 Abhängigkeit')).toBeDefined();
      expect(fallbackCard.querySelector('a[href^="javascript:"]')).toBeNull();
      const issueFallbackBadge = requireElement(
        findBadge(fallbackCard, 'Issue #12'),
        'github issue fallback badge',
      );
      expect(hasAnyColorBadgeModifier(issueFallbackBadge)).toBe(false);

      const unknownRefsCard = requireArticle(root, 'Unknown refs ticket');
      expect(requireElement(findBadge(unknownRefsCard, 'Hoch'), 'high badge').classList.contains('z-badge--warning')).toBe(true);
      expect(requireElement(findBadge(unknownRefsCard, 'Support'), 'support badge').classList.contains('z-badge--warning')).toBe(true);
      expect(requireElement(findBadge(unknownRefsCard, 'custom-layer'), 'raw layer badge').classList.contains('z-badge--info')).toBe(true);
      expect(normalizedText(unknownRefsCard.querySelector('a[href="/goals"]'))).toBe(
        'Goal: missing-',
      );
      expect(
        normalizedText(
          unknownRefsCard.querySelector(
            'a[href="https://gitlab.example.com/org/repo/-/work_items/9"]',
          ),
        ),
      ).toBe('GitLab #9 ↗');
    });

    it('renders triage status badges, finding boxes, affected file overflow, and hides empty triage', () => {
      const root = renderBoard({
        columnsTasks: makeColumns({
          backlog: [
            makeTask({
              id: 'tr-none',
              title: 'No triage',
              triageStatus: undefined,
            }),
            makeTask({
              id: 'tr-pending',
              title: 'Pending triage',
              triageStatus: 'pending',
              triageAffectedFiles: [],
            }),
          ],
          in_progress: [
            makeTask({
              id: 'tr-running',
              title: 'Running triage',
              status: 'in_progress',
              triageStatus: 'running',
            }),
          ],
          review: [
            makeTask({
              id: 'tr-done',
              title: 'Done triage',
              status: 'review',
              triageStatus: 'done',
              triageSummary: 'Redirect loop on expired JWT',
              triageRootCause: 'Missing refresh guard',
              triageFixPlan: 'Clear session before redirect',
              triageAffectedFiles: ['a.ts', 'b.ts', 'c.ts', 'd.ts', 'e.ts'],
            }),
          ],
          done: [
            makeTask({
              id: 'tr-failed',
              title: 'Failed triage',
              status: 'done',
              triageStatus: 'failed',
              triageError: 'Provider timed out',
            }),
          ],
        }),
      });

      const noneCard = requireArticle(root, 'No triage');
      expect(noneCard.querySelector('.task-triage-box')).toBeNull();
      expect(findBadge(noneCard, 'KI prüft…')).toBeUndefined();
      expect(findBadge(noneCard, 'KI-Befund bereit')).toBeUndefined();
      expect(findBadge(noneCard, 'Triage-Fehler')).toBeUndefined();
      expect(findBadge(noneCard, 'Triage ausstehend')).toBeUndefined();

      const pendingCard = requireArticle(root, 'Pending triage');
      const pendingBadge = requireElement(
        findBadge(pendingCard, 'Triage ausstehend'),
        'pending triage badge',
      );
      expect(hasAnyColorBadgeModifier(pendingBadge)).toBe(false);
      expect(pendingBadge.querySelector('.z-badge__dot')).toBeNull();
      expect(pendingCard.querySelector('.task-triage-box')).toBeNull();

      const runningCard = requireArticle(root, 'Running triage');
      const runningBadge = requireElement(
        findBadge(runningCard, 'KI prüft…'),
        'running triage badge',
      );
      expect(runningBadge.classList.contains('z-badge--info')).toBe(true);
      expect(runningBadge.querySelector('.z-badge__dot')).not.toBeNull();
      expect(runningCard.querySelector('.task-triage-box')).toBeNull();

      const doneCard = requireArticle(root, 'Done triage');
      const doneBadge = requireElement(
        findBadge(doneCard, 'KI-Befund bereit'),
        'done triage badge',
      );
      expect(doneBadge.classList.contains('z-badge--success')).toBe(true);
      expect(doneBadge.querySelector('.z-badge__dot')).toBeNull();

      const doneBox = requireElement(doneCard.querySelector('.task-triage-box'), 'done triage box');
      expect(doneBox.classList.contains('task-triage-box--done')).toBe(true);
      expect(normalizedText(doneBox)).toContain('Ist-Zustand: Redirect loop on expired JWT');
      expect(normalizedText(doneBox)).toContain('Ursache: Missing refresh guard');
      expect(normalizedText(doneBox)).toContain('Fix-Vorschlag: Clear session before redirect');
      const fileBadges = getBadges(
        requireElement(doneBox.querySelector('.task-triage-box__files'), 'affected files'),
      ).map((badge) => normalizedText(badge));
      expect(fileBadges).toEqual(['a.ts', 'b.ts', 'c.ts', '+2 Dateien']);

      const failedCard = requireArticle(root, 'Failed triage');
      const failedBadge = requireElement(
        findBadge(failedCard, 'Triage-Fehler'),
        'failed triage badge',
      );
      expect(failedBadge.classList.contains('z-badge--danger')).toBe(true);
      const failedBox = requireElement(
        failedCard.querySelector('.task-triage-box'),
        'failed triage box',
      );
      expect(failedBox.classList.contains('task-triage-box--failed')).toBe(true);
      expect(normalizedText(failedBox.querySelector('[role="alert"]'))).toBe(
        'Triage-Fehler: Provider timed out',
      );
    });

    it('renders safe job, pipeline, and PR/MR execution links while skipping unsafe PR URLs', () => {
      const root = renderBoard({
        columnsTasks: makeColumns({
          backlog: [
            makeTask({
              id: 'exec-links',
              title: 'Linked execution card',
              jobId: 'job-1234567890',
              pipelineRunId: 'run-abcdef123456',
              prUrls: [
                'https://github.com/org/repo/pull/77',
                'javascript:alert(1)',
                'https://gitlab.example.com/org/repo/-/merge_requests/15',
                'https://example.com/custom-review',
              ],
            }),
            makeTask({
              id: 'exec-empty',
              title: 'Plain card',
              jobId: undefined,
              pipelineRunId: undefined,
              prUrls: [],
            }),
          ],
        }),
      });

      const linkedCard = requireArticle(root, 'Linked execution card');
      const jobLink = requireElement(
        linkedCard.querySelector<HTMLAnchorElement>('a[href="/mission-control"]'),
        'job link',
      );
      expect(normalizedText(jobLink)).toBe('Job job-1234 ↗');
      expect(jobLink.querySelector('z-badge')?.classList.contains('z-badge--info')).toBe(true);

      const pipelineLink = requireElement(
        linkedCard.querySelector<HTMLAnchorElement>(
          'a[href="/pipelines?runId=run-abcdef123456"]',
        ),
        'pipeline link',
      );
      expect(normalizedText(pipelineLink)).toBe('Pipeline run-abcd ↗');
      expect(pipelineLink.querySelector('z-badge')?.classList.contains('z-badge--info')).toBe(true);

      const ghPrLink = requireElement(
        linkedCard.querySelector<HTMLAnchorElement>(
          'a[href="https://github.com/org/repo/pull/77"]',
        ),
        'GitHub PR link',
      );
      expect(ghPrLink.getAttribute('target')).toBe('_blank');
      expect(ghPrLink.getAttribute('rel')).toBe('noopener noreferrer');
      expect(ghPrLink.getAttribute('aria-label')).toBe('PR #77 (öffnet in neuem Tab)');
      expect(normalizedText(ghPrLink)).toBe('PR #77 ↗');
      expect(ghPrLink.querySelector('z-badge')?.classList.contains('z-badge--success')).toBe(true);

      const glMrLink = requireElement(
        linkedCard.querySelector<HTMLAnchorElement>(
          'a[href="https://gitlab.example.com/org/repo/-/merge_requests/15"]',
        ),
        'GitLab MR link',
      );
      expect(glMrLink.getAttribute('aria-label')).toBe('MR !15 (öffnet in neuem Tab)');
      expect(normalizedText(glMrLink)).toBe('MR !15 ↗');

      const fallbackPrLink = requireElement(
        linkedCard.querySelector<HTMLAnchorElement>('a[href="https://example.com/custom-review"]'),
        'custom PR link',
      );
      expect(normalizedText(fallbackPrLink)).toBe('PR 4 ↗');
      expect(linkedCard.querySelector('a[href^="javascript:"]')).toBeNull();

      const plainCard = requireArticle(root, 'Plain card');
      expect(plainCard.querySelector('a[href="/mission-control"]')).toBeNull();
      expect(plainCard.querySelector('a[href^="/pipelines"]')).toBeNull();
    });
  });

  describe('auto-triage toggle, status move buttons, and action outputs', () => {
    it('emits toggleAutoTriage on switch change and disables the switch while busy', () => {
      const task = makeTask({ id: 'toggle-1', title: 'Auto triage task', autoTriage: false });
      const emitted: { task: ExtendedProjectTask; enabled: boolean }[] = [];
      component.toggleAutoTriage.subscribe((event) => emitted.push(event));

      const root = renderBoard({ columnsTasks: makeColumns({ backlog: [task] }) });
      const toggle = requireElement(
        root.querySelector<HTMLInputElement>(
          'z-toggle input[role="switch"][aria-label="Auto-Triage für Auto triage task"]',
        ),
        'auto-triage toggle',
      );
      expect(toggle.checked).toBe(false);
      expect(toggle.disabled).toBe(false);

      toggle.click();
      getFixture().detectChanges();
      expect(emitted).toEqual([{ task, enabled: true }]);

      toggle.click();
      getFixture().detectChanges();
      expect(emitted).toEqual([
        { task, enabled: true },
        { task, enabled: false },
      ]);

      updateInputs({ busyTaskId: 'toggle-1' });
      expect(toggle.disabled).toBe(true);
      toggle.click();
      getFixture().detectChanges();
      expect(emitted).toHaveLength(2);
    });

    it('renders status-specific quick move buttons and emits moveTask payloads', () => {
      const backlogTask = makeTask({ id: 'm-1', title: 'Backlog item', status: 'backlog' });
      const progressTask = makeTask({ id: 'm-2', title: 'Active item', status: 'in_progress' });
      const reviewTask = makeTask({ id: 'm-3', title: 'Review item', status: 'review' });
      const doneTask = makeTask({ id: 'm-4', title: 'Done item', status: 'done' });
      const emitted: { task: ExtendedProjectTask; status: TaskStatus }[] = [];
      component.moveTask.subscribe((event) => emitted.push(event));

      const root = renderBoard({
        columnsTasks: makeColumns({
          backlog: [backlogTask],
          in_progress: [progressTask],
          review: [reviewTask],
          done: [doneTask],
        }),
      });

      const backlogCard = requireArticle(root, 'Backlog item');
      requireButtonByLabel(backlogCard, 'In Arbeit: Backlog item').click();
      requireButtonByLabel(backlogCard, 'Erledigt: Backlog item').click();
      expect(backlogCard.querySelector('button[aria-label="Backlog: Backlog item"]')).toBeNull();
      expect(backlogCard.querySelector('button[aria-label="Review: Backlog item"]')).toBeNull();

      const progressCard = requireArticle(root, 'Active item');
      requireButtonByLabel(progressCard, 'Backlog: Active item').click();
      requireButtonByLabel(progressCard, 'Review: Active item').click();
      requireButtonByLabel(progressCard, 'Erledigt: Active item').click();

      const reviewCard = requireArticle(root, 'Review item');
      requireButtonByLabel(reviewCard, 'In Arbeit: Review item').click();
      requireButtonByLabel(reviewCard, 'Erledigt: Review item').click();
      expect(reviewCard.querySelector('button[aria-label="Backlog: Review item"]')).toBeNull();

      const doneCard = requireArticle(root, 'Done item');
      requireButtonByLabel(doneCard, 'Review: Done item').click();
      requireButtonByLabel(doneCard, 'Backlog: Done item').click();
      expect(doneCard.querySelector('button[aria-label="In Arbeit: Done item"]')).toBeNull();

      expect(emitted).toEqual([
        { task: backlogTask, status: 'in_progress' },
        { task: backlogTask, status: 'done' },
        { task: progressTask, status: 'backlog' },
        { task: progressTask, status: 'review' },
        { task: progressTask, status: 'done' },
        { task: reviewTask, status: 'in_progress' },
        { task: reviewTask, status: 'done' },
        { task: doneTask, status: 'review' },
        { task: doneTask, status: 'backlog' },
      ]);
    });

    it('forwards fix, triage, agent launch, edit, and delete actions to board outputs', () => {
      const task = makeTask({ id: 'act-1', title: 'Actionable ticket', status: 'backlog' });
      const onFix = vi.fn<(t: ExtendedProjectTask) => void>();
      const onTriage = vi.fn<(t: ExtendedProjectTask) => void>();
      const onLaunch = vi.fn<(ev: { task: ExtendedProjectTask; mode: 'pipeline' | 'agent' }) => void>();
      const onEdit = vi.fn<(t: ExtendedProjectTask) => void>();
      const onDelete = vi.fn<(t: ExtendedProjectTask) => void>();

      component.fixTask.subscribe(onFix);
      component.triageTask.subscribe(onTriage);
      component.launchTask.subscribe(onLaunch);
      component.editTask.subscribe(onEdit);
      component.deleteTask.subscribe(onDelete);

      const root = renderBoard({ columnsTasks: makeColumns({ backlog: [task] }) });
      const card = requireArticle(root, 'Actionable ticket');

      const fixBtn = requireButtonByLabel(card, 'Fix starten: Actionable ticket');
      const triageBtn = requireButtonByLabel(card, 'KI prüfen: Actionable ticket');
      const agentBtn = requireButtonByLabel(card, 'Agent: Actionable ticket');
      const editBtn = requireButtonByLabel(card, 'Bearbeiten: Actionable ticket');
      const deleteBtn = requireButtonByLabel(card, 'Löschen: Actionable ticket');

      expect(normalizedText(fixBtn)).toContain('Fix starten');
      expect(normalizedText(triageBtn)).toContain('KI prüfen');
      expect(normalizedText(agentBtn)).toContain('Agent');
      expect(normalizedText(editBtn)).toContain('Bearbeiten');
      expect(normalizedText(deleteBtn)).toContain('Löschen');

      fixBtn.click();
      triageBtn.click();
      agentBtn.click();
      editBtn.click();
      deleteBtn.click();

      expect(onFix).toHaveBeenCalledTimes(1);
      expect(onFix).toHaveBeenCalledWith(task);
      expect(onTriage).toHaveBeenCalledTimes(1);
      expect(onTriage).toHaveBeenCalledWith(task);
      expect(onLaunch).toHaveBeenCalledTimes(1);
      expect(onLaunch).toHaveBeenCalledWith({ task, mode: 'agent' });
      expect(onEdit).toHaveBeenCalledTimes(1);
      expect(onEdit).toHaveBeenCalledWith(task);
      expect(onDelete).toHaveBeenCalledTimes(1);
      expect(onDelete).toHaveBeenCalledWith(task);
    });

    it('reflects loading guards on fix, triage, and agent buttons and swallows loading clicks', () => {
      const task = makeTask({
        id: 'load-1',
        title: 'Loading ticket',
        status: 'backlog',
        triageStatus: 'done',
      });
      const onFix = vi.fn<(t: ExtendedProjectTask) => void>();
      const onTriage = vi.fn<(t: ExtendedProjectTask) => void>();
      const onLaunch = vi.fn<(ev: { task: ExtendedProjectTask; mode: 'pipeline' | 'agent' }) => void>();
      component.fixTask.subscribe(onFix);
      component.triageTask.subscribe(onTriage);
      component.launchTask.subscribe(onLaunch);

      const root = renderBoard({
        columnsTasks: makeColumns({ backlog: [task] }),
        fixingTaskId: 'load-1',
        triagingTaskId: 'load-1',
        launchingTaskId: 'load-1',
        launchMode: 'agent',
      });

      const fixBtn = requireButtonByLabel(root, 'Fix starten: Loading ticket');
      const triageBtn = requireButtonByLabel(root, 'KI prüfen: Loading ticket');
      const agentBtn = requireButtonByLabel(root, 'Agent: Loading ticket');

      for (const btn of [fixBtn, triageBtn, agentBtn]) {
        expect(btn.disabled).toBe(false);
        expect(btn.getAttribute('aria-busy')).toBe('true');
        expect(btn.getAttribute('aria-disabled')).toBe('true');
        expect(btn.querySelector('z-spinner')).not.toBeNull();
        btn.click();
      }
      expect(onFix).not.toHaveBeenCalled();
      expect(onTriage).not.toHaveBeenCalled();
      expect(onLaunch).not.toHaveBeenCalled();

      updateInputs({
        fixingTaskId: '',
        triagingTaskId: '',
        launchingTaskId: 'load-1',
        launchMode: 'pipeline',
        columnsTasks: makeColumns({
          backlog: [makeTask({ id: 'load-1', title: 'Loading ticket', triageStatus: 'running' })],
        }),
      });

      expect(fixBtn.getAttribute('aria-busy')).toBeNull();
      expect(triageBtn.getAttribute('aria-busy')).toBe('true');
      expect(triageBtn.querySelector('z-spinner')).not.toBeNull();
      expect(agentBtn.getAttribute('aria-busy')).toBeNull();
      expect(agentBtn.querySelector('z-spinner')).toBeNull();
    });

    it('natively disables move and action buttons only for the busy task', () => {
      const busyTask = makeTask({ id: 'busy-1', title: 'Busy ticket', status: 'backlog' });
      const idleTask = makeTask({ id: 'idle-1', title: 'Idle ticket', status: 'backlog' });
      const onMove = vi.fn<(ev: { task: ExtendedProjectTask; status: TaskStatus }) => void>();
      const onDelete = vi.fn<(t: ExtendedProjectTask) => void>();
      component.moveTask.subscribe(onMove);
      component.deleteTask.subscribe(onDelete);

      const root = renderBoard({
        columnsTasks: makeColumns({ backlog: [busyTask, idleTask] }),
        busyTaskId: 'busy-1',
        fixingTaskId: 'busy-1',
      });

      const busyCard = requireArticle(root, 'Busy ticket');
      const busyButtons = Array.from(busyCard.querySelectorAll<HTMLButtonElement>('button'));
      expect(busyButtons).toHaveLength(7);
      expect(busyButtons.every((btn) => btn.disabled)).toBe(true);

      const busyFixBtn = requireButtonByLabel(busyCard, 'Fix starten: Busy ticket');
      expect(busyFixBtn.getAttribute('aria-busy')).toBe('true');
      expect(busyFixBtn.getAttribute('aria-disabled')).toBeNull();

      requireButtonByLabel(busyCard, 'In Arbeit: Busy ticket').click();
      requireButtonByLabel(busyCard, 'Löschen: Busy ticket').click();
      expect(onMove).not.toHaveBeenCalled();
      expect(onDelete).not.toHaveBeenCalled();

      const idleCard = requireArticle(root, 'Idle ticket');
      const idleButtons = Array.from(idleCard.querySelectorAll<HTMLButtonElement>('button'));
      expect(idleButtons).toHaveLength(7);
      expect(idleButtons.every((btn) => !btn.disabled)).toBe(true);

      requireButtonByLabel(idleCard, 'In Arbeit: Idle ticket').click();
      requireButtonByLabel(idleCard, 'Löschen: Idle ticket').click();
      expect(onMove).toHaveBeenCalledWith({ task: idleTask, status: 'in_progress' });
      expect(onDelete).toHaveBeenCalledWith(idleTask);
    });
  });
});
