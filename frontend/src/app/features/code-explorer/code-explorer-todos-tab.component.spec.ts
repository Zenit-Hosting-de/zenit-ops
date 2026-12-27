import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CodeTodoItem, LayerConfig } from '../../core/models';
import { CodeExplorerTodosTabComponent } from './code-explorer-todos-tab.component';
import { todoIdentity } from './code-explorer-ui.util';
import type { TodoCounts, TodoKindFilter } from './code-explorer-ui.util';

interface TodosTabInputs {
  workspaceName: string;
  layers: readonly LayerConfig[];
  selectedTodoLayer: string;
  todoKindFilter: TodoKindFilter;
  scanningTodos: boolean;
  todosScanned: boolean;
  todoError: string;
  todos: readonly CodeTodoItem[];
  filteredTodos: readonly CodeTodoItem[];
  todoCounts: TodoCounts;
  creatingTaskKey: string;
  fixingTodoKey: string;
  createdTaskKeys: Readonly<Record<string, boolean>>;
}

const SAMPLE_LAYERS: readonly LayerConfig[] = [
  {
    id: 'backend-api',
    name: 'Backend API',
    role: 'backend',
    path: '/repo/backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  },
  {
    id: 'docs',
    name: 'Docs',
    path: '/repo/docs',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  },
];

const SAMPLE_TODOS: readonly CodeTodoItem[] = [
  {
    layerId: 'backend-api',
    layerName: 'Backend API',
    file: 'server.go',
    line: 42,
    kind: 'BUG',
    text: 'Fix nil dereference',
  },
  {
    layerId: 'frontend-app',
    layerName: 'Frontend',
    file: 'app.ts',
    line: 17,
    kind: 'FIXME',
    text: 'Tighten timeout',
  },
  {
    layerId: 'daemon-worker',
    layerName: '',
    file: 'worker.go',
    line: 88,
    kind: 'HACK',
    text: 'Temporary fallback',
  },
  {
    layerId: '',
    layerName: '',
    file: 'README.md',
    line: 12,
    kind: 'TODO',
    text: 'Document setup steps',
  },
];

const ZERO_COUNTS: TodoCounts = { BUG: 0, FIXME: 0, HACK: 0, TODO: 0 };

const SAMPLE_COUNTS: TodoCounts = { BUG: 1, FIXME: 1, HACK: 1, TODO: 1 };

function makeDefaultInputs(): TodosTabInputs {
  return {
    workspaceName: 'Zenit Ops',
    layers: SAMPLE_LAYERS,
    selectedTodoLayer: '',
    todoKindFilter: 'ALL',
    scanningTodos: false,
    todosScanned: false,
    todoError: '',
    todos: [],
    filteredTodos: [],
    todoCounts: ZERO_COUNTS,
    creatingTaskKey: '',
    fixingTodoKey: '',
    createdTaskKeys: {},
  };
}

function setSelectValue(select: HTMLSelectElement, value: string): void {
  select.value = value;
  select.dispatchEvent(new Event('change'));
}

describe('CodeExplorerTodosTabComponent', () => {
  let fixture: ComponentFixture<CodeExplorerTodosTabComponent>;
  let component: CodeExplorerTodosTabComponent;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const getAll = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  const getRequiredEl = <T extends HTMLElement>(selector: string): T => {
    const el = getEl<T>(selector);
    if (!el) {
      throw new Error(`Expected element matching "${selector}" to exist`);
    }
    return el;
  };

  const applyInputs = (overrides: Partial<TodosTabInputs> = {}): void => {
    const merged: TodosTabInputs = { ...makeDefaultInputs(), ...overrides };
    fixture.componentRef.setInput('workspaceName', merged.workspaceName);
    fixture.componentRef.setInput('layers', merged.layers);
    fixture.componentRef.setInput('selectedTodoLayer', merged.selectedTodoLayer);
    fixture.componentRef.setInput('todoKindFilter', merged.todoKindFilter);
    fixture.componentRef.setInput('scanningTodos', merged.scanningTodos);
    fixture.componentRef.setInput('todosScanned', merged.todosScanned);
    fixture.componentRef.setInput('todoError', merged.todoError);
    fixture.componentRef.setInput('todos', merged.todos);
    fixture.componentRef.setInput('filteredTodos', merged.filteredTodos);
    fixture.componentRef.setInput('todoCounts', merged.todoCounts);
    fixture.componentRef.setInput('creatingTaskKey', merged.creatingTaskKey);
    fixture.componentRef.setInput('fixingTodoKey', merged.fixingTodoKey);
    fixture.componentRef.setInput('createdTaskKeys', merged.createdTaskKeys);
    fixture.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [CodeExplorerTodosTabComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(CodeExplorerTodosTabComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    vi.restoreAllMocks();
    fixture.destroy();
  });

  describe('header, summary badges, and category filtering', () => {
    it('renders panel title, summary count badges, repo options, and category options', () => {
      applyInputs({
        todos: SAMPLE_TODOS,
        filteredTodos: SAMPLE_TODOS,
        todoCounts: { BUG: 2, FIXME: 3, HACK: 4, TODO: 5 },
        todosScanned: true,
      });

      expect(component).toBeTruthy();
      expect(getEl('.z-panel__title')?.textContent?.trim()).toBe(
        'TODO / FIXME Radar über alle Repos',
      );

      const summaryBadges = getAll<HTMLElement>('.z-stack > .z-cluster z-badge');
      expect(summaryBadges).toHaveLength(5);
      expect(summaryBadges.map((badge) => badge.textContent?.trim())).toEqual([
        'BUG: 2',
        'FIXME: 3',
        'HACK: 4',
        'TODO: 5',
        'Gesamt: 4',
      ]);
      expect(summaryBadges[0].classList.contains('z-badge--danger')).toBe(true);
      expect(summaryBadges[1].classList.contains('z-badge--danger')).toBe(true);
      expect(summaryBadges[2].classList.contains('z-badge--warning')).toBe(true);
      expect(summaryBadges[3].classList.contains('z-badge--info')).toBe(true);
      expect(summaryBadges[4].classList.contains('z-badge--danger')).toBe(false);
      expect(summaryBadges[4].classList.contains('z-badge--info')).toBe(false);

      const repoSelect = getRequiredEl<HTMLSelectElement>(
        'select[aria-label="Repo-Filter für TODO-Scan"]',
      );
      expect(Array.from(repoSelect.options).map((option) => option.value)).toEqual([
        '',
        'backend-api',
        'docs',
      ]);
      expect(
        Array.from(repoSelect.options).map((option) => option.textContent?.trim()),
      ).toEqual(['Alle Repos', 'Backend API (backend)', 'Docs']);

      const kindSelect = getRequiredEl<HTMLSelectElement>(
        'select[aria-label="Marker-Typ filtern"]',
      );
      expect(Array.from(kindSelect.options).map((option) => option.value)).toEqual([
        'ALL',
        'BUG',
        'FIXME',
        'HACK',
        'TODO',
      ]);
      expect(
        Array.from(kindSelect.options).map((option) => option.textContent?.trim()),
      ).toEqual(['Alle Typen', 'Nur BUG', 'Nur FIXME', 'Nur HACK', 'Nur TODO']);
    });

    it('syncs selected filter inputs and emits repo and normalized category filter changes', async () => {
      applyInputs({
        selectedTodoLayer: 'backend-api',
        todoKindFilter: 'FIXME',
      });
      await fixture.whenStable();

      const repoSelect = getRequiredEl<HTMLSelectElement>(
        'select[aria-label="Repo-Filter für TODO-Scan"]',
      );
      const kindSelect = getRequiredEl<HTMLSelectElement>(
        'select[aria-label="Marker-Typ filtern"]',
      );

      expect(repoSelect.value).toBe('backend-api');
      expect(kindSelect.value).toBe('FIXME');

      const emittedLayers: string[] = [];
      const emittedKinds: TodoKindFilter[] = [];
      const layerSub = component.selectedTodoLayerChange.subscribe((value: string) =>
        emittedLayers.push(value),
      );
      const kindSub = component.todoKindFilterChange.subscribe((value: TodoKindFilter) =>
        emittedKinds.push(value),
      );

      try {
        setSelectValue(repoSelect, 'docs');
        setSelectValue(repoSelect, '');
        setSelectValue(kindSelect, 'BUG');
        setSelectValue(kindSelect, 'HACK');
        setSelectValue(kindSelect, 'TODO');
        setSelectValue(kindSelect, 'ALL');
        component.onKindFilterChange('UNKNOWN');

        expect(emittedLayers).toEqual(['docs', '']);
        expect(emittedKinds).toEqual(['BUG', 'HACK', 'TODO', 'ALL', 'ALL']);
      } finally {
        layerSub.unsubscribe();
        kindSub.unsubscribe();
      }
    });

    it('emits scanTodos when clicking the scan button and reflects loading state', () => {
      applyInputs({ scanningTodos: false, todosScanned: false });

      const scanSpy = vi.fn<() => void>();
      const sub = component.scanTodos.subscribe(scanSpy);

      try {
        const scanButton = getRequiredEl<HTMLButtonElement>('button[zBtn="primary"]');
        expect(scanButton.textContent?.trim()).toContain('Alle Repos scannen');
        expect(scanButton.getAttribute('aria-busy')).toBeNull();
        expect(scanButton.querySelector('z-spinner')).toBeNull();

        scanButton.click();
        expect(scanSpy).toHaveBeenCalledTimes(1);

        applyInputs({ scanningTodos: true, todosScanned: false });
        expect(scanButton.getAttribute('aria-busy')).toBe('true');
        expect(scanButton.getAttribute('aria-disabled')).toBe('true');
        expect(scanButton.querySelector('z-spinner')).not.toBeNull();

        scanButton.click();
        expect(scanSpy).toHaveBeenCalledTimes(1);
      } finally {
        sub.unsubscribe();
      }
    });
  });

  describe('empty, loading, and error alert states', () => {
    it('shows initial prompt message before any scan has run', () => {
      applyInputs({ scanningTodos: false, todosScanned: false, todos: [], filteredTodos: [] });

      expect(getEl('z-alert')).toBeNull();
      const emptyCell = getRequiredEl<HTMLTableCellElement>('tbody tr td');
      expect(emptyCell.getAttribute('colspan')).toBe('5');
      expect(emptyCell.textContent?.trim()).toBe(
        'Klicke auf „Alle Repos scannen“, um offene Code-Marker zu erfassen.',
      );
    });

    it('shows scanning message only while scanning without completed results', () => {
      applyInputs({ scanningTodos: true, todosScanned: false, todos: [], filteredTodos: [] });

      const cell = getRequiredEl<HTMLTableCellElement>('tbody tr td');
      expect(cell.getAttribute('colspan')).toBe('5');
      expect(cell.textContent?.trim()).toBe(
        'Scanne Repositories nach TODO-, FIXME-, HACK- und BUG-Markern…',
      );

      applyInputs({
        scanningTodos: true,
        todosScanned: true,
        todos: SAMPLE_TODOS,
        filteredTodos: SAMPLE_TODOS,
        todoCounts: SAMPLE_COUNTS,
      });

      expect(getAll<HTMLTableRowElement>('tbody tr')).toHaveLength(SAMPLE_TODOS.length);
      expect(root().textContent).not.toContain('Scanne Repositories nach TODO-');
    });

    it('shows no-markers-found state after scanning returns zero todos', () => {
      applyInputs({ scanningTodos: false, todosScanned: true, todos: [], filteredTodos: [] });

      const cell = getRequiredEl<HTMLTableCellElement>('tbody tr td');
      expect(cell.getAttribute('colspan')).toBe('5');
      expect(cell.textContent?.trim()).toBe(
        'Keine TODO-, FIXME-, HACK- oder BUG-Marker gefunden.',
      );
    });

    it('shows active kind filter empty state when todos exist but filteredTodos is empty', () => {
      applyInputs({
        todosScanned: true,
        todoKindFilter: 'HACK',
        todos: SAMPLE_TODOS,
        filteredTodos: [],
        todoCounts: SAMPLE_COUNTS,
      });

      const cell = getRequiredEl<HTMLTableCellElement>('tbody tr td');
      expect(cell.getAttribute('colspan')).toBe('5');
      expect(cell.textContent?.trim()).toBe('Keine Marker für den aktiven Typ-Filter „HACK“.');
    });

    it('renders and clears the danger error alert with role="alert"', () => {
      applyInputs({ todoError: '' });
      expect(getEl('z-alert')).toBeNull();

      applyInputs({ todoError: 'Scan-Dienst nicht erreichbar' });
      const alert = getRequiredEl<HTMLElement>('z-alert[role="alert"]');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'TODO-Scan fehlgeschlagen',
      );
      expect(alert.querySelector('.z-alert__body')?.textContent?.trim()).toBe(
        'Scan-Dienst nicht erreichbar',
      );

      applyInputs({ todoError: '' });
      expect(getEl('z-alert')).toBeNull();
    });
  });

  describe('table rendering and accessibility headers', () => {
    it('renders table headers with scope="col" and displays todo rows with badges and fallbacks', () => {
      applyInputs({
        workspaceName: 'Zenit Ops',
        todosScanned: true,
        todos: SAMPLE_TODOS,
        filteredTodos: SAMPLE_TODOS,
        todoCounts: SAMPLE_COUNTS,
      });

      expect(getEl('z-table-container')).not.toBeNull();
      expect(getEl('table[zTable]')).not.toBeNull();

      const headers = getAll<HTMLTableCellElement>('thead th');
      expect(headers).toHaveLength(5);
      expect(headers.every((th) => th.getAttribute('scope') === 'col')).toBe(true);
      expect(headers.map((th) => th.textContent?.trim())).toEqual([
        'Marker',
        'Repo / Layer',
        'Datei : Zeile',
        'Hinweis',
        'Aktionen',
      ]);

      const rows = getAll<HTMLTableRowElement>('tbody tr');
      expect(rows).toHaveLength(4);

      const expectedRows: readonly {
        kind: string;
        kindClass: string;
        layerLabel: string;
        layerClass: string | null;
        location: string;
        text: string;
      }[] = [
        {
          kind: 'BUG',
          kindClass: 'z-badge--danger',
          layerLabel: 'Backend API',
          layerClass: 'z-badge--info',
          location: 'server.go:42',
          text: 'Fix nil dereference',
        },
        {
          kind: 'FIXME',
          kindClass: 'z-badge--danger',
          layerLabel: 'Frontend',
          layerClass: 'z-badge--success',
          location: 'app.ts:17',
          text: 'Tighten timeout',
        },
        {
          kind: 'HACK',
          kindClass: 'z-badge--warning',
          layerLabel: 'daemon-worker',
          layerClass: 'z-badge--warning',
          location: 'worker.go:88',
          text: 'Temporary fallback',
        },
        {
          kind: 'TODO',
          kindClass: 'z-badge--info',
          layerLabel: 'Zenit Ops',
          layerClass: null,
          location: 'README.md:12',
          text: 'Document setup steps',
        },
      ];

      rows.forEach((row, index) => {
        const expected = expectedRows[index];
        const cells = Array.from(row.querySelectorAll<HTMLTableCellElement>('td'));
        expect(cells).toHaveLength(5);

        const kindBadge = cells[0].querySelector('z-badge');
        expect(kindBadge?.textContent?.trim()).toBe(expected.kind);
        expect(kindBadge?.classList.contains(expected.kindClass)).toBe(true);

        const layerBadge = cells[1].querySelector('z-badge');
        expect(layerBadge?.textContent?.trim()).toBe(expected.layerLabel);
        if (expected.layerClass) {
          expect(layerBadge?.classList.contains(expected.layerClass)).toBe(true);
        } else {
          expect(layerBadge?.classList.contains('z-badge--info')).toBe(false);
          expect(layerBadge?.classList.contains('z-badge--success')).toBe(false);
          expect(layerBadge?.classList.contains('z-badge--warning')).toBe(false);
          expect(layerBadge?.classList.contains('z-badge--danger')).toBe(false);
        }

        expect(cells[2].classList.contains('z-mono')).toBe(true);
        expect(cells[2].classList.contains('caption')).toBe(true);
        expect(cells[2].textContent?.trim()).toBe(expected.location);

        const textSpan = cells[3].querySelector('span.body-sm.ce-todo-text');
        expect(textSpan?.textContent?.trim()).toBe(expected.text);
      });
    });
  });

  describe('create-task and fix action outputs', () => {
    it('emits createTaskFromTodo and fixTodoImmediately for the clicked row with aria labels', () => {
      const targetTodo = SAMPLE_TODOS[0];
      const otherTodo = SAMPLE_TODOS[1];
      applyInputs({
        todosScanned: true,
        todos: [targetTodo, otherTodo],
        filteredTodos: [targetTodo, otherTodo],
        todoCounts: { BUG: 1, FIXME: 1, HACK: 0, TODO: 0 },
      });

      const createdEvents: CodeTodoItem[] = [];
      const fixEvents: CodeTodoItem[] = [];
      const createSub = component.createTaskFromTodo.subscribe((todo: CodeTodoItem) =>
        createdEvents.push(todo),
      );
      const fixSub = component.fixTodoImmediately.subscribe((todo: CodeTodoItem) =>
        fixEvents.push(todo),
      );

      try {
        const createButton = getRequiredEl<HTMLButtonElement>(
          'button[aria-label="Als Task anlegen: server.go:42"]',
        );
        const fixButton = getRequiredEl<HTMLButtonElement>(
          'button[aria-label="Sofort fixen: app.ts:17"]',
        );

        createButton.click();
        fixButton.click();

        expect(createdEvents).toEqual([targetTodo]);
        expect(fixEvents).toEqual([otherTodo]);
      } finally {
        createSub.unsubscribe();
        fixSub.unsubscribe();
      }
    });

    it('replaces the create button with a success badge when task is already created', () => {
      const createdTodo = SAMPLE_TODOS[0];
      const pendingTodo = SAMPLE_TODOS[1];
      const createdKey = todoIdentity(createdTodo);

      applyInputs({
        todosScanned: true,
        todos: [createdTodo, pendingTodo],
        filteredTodos: [createdTodo, pendingTodo],
        todoCounts: { BUG: 1, FIXME: 1, HACK: 0, TODO: 0 },
        createdTaskKeys: { [createdKey]: true },
      });

      expect(component.isTaskCreated(createdTodo)).toBe(true);
      expect(component.isTaskCreated(pendingTodo)).toBe(false);

      const rows = getAll<HTMLTableRowElement>('tbody tr');
      const createdBadge = rows[0].querySelector('td:last-child z-badge');
      expect(createdBadge?.textContent?.trim()).toBe('Task angelegt');
      expect(createdBadge?.classList.contains('z-badge--success')).toBe(true);
      expect(getEl('button[aria-label="Als Task anlegen: server.go:42"]')).toBeNull();
      expect(getEl('button[aria-label="Sofort fixen: server.go:42"]')).not.toBeNull();
      expect(getEl('button[aria-label="Als Task anlegen: app.ts:17"]')).not.toBeNull();
    });

    it('marks only the matching row action buttons as loading and swallows clicks while busy', () => {
      const firstTodo = SAMPLE_TODOS[0];
      const secondTodo = SAMPLE_TODOS[1];

      applyInputs({
        todosScanned: true,
        todos: [firstTodo, secondTodo],
        filteredTodos: [firstTodo, secondTodo],
        todoCounts: { BUG: 1, FIXME: 1, HACK: 0, TODO: 0 },
        creatingTaskKey: todoIdentity(firstTodo),
        fixingTodoKey: todoIdentity(secondTodo),
      });

      const createdEvents: CodeTodoItem[] = [];
      const fixEvents: CodeTodoItem[] = [];
      const createSub = component.createTaskFromTodo.subscribe((todo: CodeTodoItem) =>
        createdEvents.push(todo),
      );
      const fixSub = component.fixTodoImmediately.subscribe((todo: CodeTodoItem) =>
        fixEvents.push(todo),
      );

      try {
        const firstCreateBtn = getRequiredEl<HTMLButtonElement>(
          'button[aria-label="Als Task anlegen: server.go:42"]',
        );
        const firstFixBtn = getRequiredEl<HTMLButtonElement>(
          'button[aria-label="Sofort fixen: server.go:42"]',
        );
        const secondCreateBtn = getRequiredEl<HTMLButtonElement>(
          'button[aria-label="Als Task anlegen: app.ts:17"]',
        );
        const secondFixBtn = getRequiredEl<HTMLButtonElement>(
          'button[aria-label="Sofort fixen: app.ts:17"]',
        );

        expect(firstCreateBtn.getAttribute('aria-busy')).toBe('true');
        expect(firstCreateBtn.getAttribute('aria-disabled')).toBe('true');
        expect(firstCreateBtn.querySelector('z-spinner')).not.toBeNull();

        expect(firstFixBtn.getAttribute('aria-busy')).toBeNull();
        expect(secondCreateBtn.getAttribute('aria-busy')).toBeNull();

        expect(secondFixBtn.getAttribute('aria-busy')).toBe('true');
        expect(secondFixBtn.getAttribute('aria-disabled')).toBe('true');
        expect(secondFixBtn.querySelector('z-spinner')).not.toBeNull();

        firstCreateBtn.click();
        secondFixBtn.click();
        expect(createdEvents).toEqual([]);
        expect(fixEvents).toEqual([]);

        secondCreateBtn.click();
        firstFixBtn.click();
        expect(createdEvents).toEqual([secondTodo]);
        expect(fixEvents).toEqual([firstTodo]);
      } finally {
        createSub.unsubscribe();
        fixSub.unsubscribe();
      }
    });
  });
});
